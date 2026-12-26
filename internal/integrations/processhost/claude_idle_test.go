package processhost

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The frames below keep the shapes observed on the installed CLI's stream; they
// carry no conversation text.

const idleSession = "11111111-1111-4111-8111-111111111111"

var idleStart = time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)

type idleFixture struct {
	t   *testing.T
	p   *Handle
	now time.Time
}

func newIdleFixture(t *testing.T) *idleFixture {
	t.Helper()
	f := &idleFixture{t: t, now: idleStart}
	f.p = &Handle{
		host:   &Host{limits: DefaultLimits()},
		launch: Launch{Binding: binding(), Command: Command{Dir: t.TempDir()}},
		state:  "ready", session: idleSession, connection: "connection",
		requests: map[string]Request{}, usedTurns: map[string]bool{}, usedRequests: map[string]bool{},
	}
	f.p.idle.now = func() time.Time { return f.now }
	return f
}

func (f *idleFixture) line(raw string) {
	f.t.Helper()
	if err := f.p.consume([]byte(raw)); err != nil {
		f.t.Fatalf("consume %s: %v", raw, err)
	}
}

func (f *idleFixture) result() {
	f.line(`{"type":"result","subtype":"success","session_id":"` + idleSession + `"}`)
}

func (f *idleFixture) init(model, mode string) {
	f.line(fmt.Sprintf(`{"type":"system","subtype":"init","session_id":%q,"model":%q,"permissionMode":%q}`, idleSession, model, mode))
}

func (f *idleFixture) call(id, name, input string) {
	f.line(fmt.Sprintf(`{"type":"assistant","session_id":%q,"message":{"content":[{"type":"tool_use","id":%q,"name":%q,"input":%s}]}}`, idleSession, id, name, input))
}

func (f *idleFixture) answer(id, structured string) {
	f.line(fmt.Sprintf(`{"type":"user","session_id":%q,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":"x"}]},"tool_use_result":%s}`, idleSession, id, structured))
}

func (f *idleFixture) fail(id string) {
	f.line(fmt.Sprintf(`{"type":"user","session_id":%q,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"is_error":true,"content":"x"}]},"tool_use_result":"Error"}`, idleSession, id))
}

func (f *idleFixture) report(held int) IdleReport {
	f.t.Helper()
	report, err := f.p.IdleReport(binding(), held)
	if err != nil {
		f.t.Fatal(err)
	}
	return report
}

func blockerText(report IdleReport) string {
	var parts []string
	for _, blocker := range report.Blockers {
		parts = append(parts, fmt.Sprintf("%s=%d", blocker.Kind, blocker.Count))
	}
	slices.Sort(parts)
	return strings.Join(parts, " ")
}

// want asserts the blockers of a report once the turn the frames opened closed.
func (f *idleFixture) want(want string) {
	f.t.Helper()
	if got := blockerText(f.report(0)); got != want {
		f.t.Fatalf("blockers = %q, want %q", got, want)
	}
}

func millis(at time.Time) int64 { return at.UnixMilli() }

func TestClaudeIdleTurnRequestAndMessage(t *testing.T) {
	f := newIdleFixture(t)
	f.want("")
	f.line(`{"type":"stream_event","session_id":"` + idleSession + `","event":{"type":"content_block_delta"}}`)
	f.want("turn=1")
	if !f.report(0).IdleSince.IsZero() {
		t.Fatal("a running turn is not idle")
	}
	f.line(`{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{}}}`)
	f.want("request=1 turn=1")
	f.line(`{"type":"control_cancel_request","request_id":"r1"}`)
	f.want("turn=1")
	f.now = idleStart.Add(time.Minute)
	f.result()
	f.want("")
	if got := f.report(0).IdleSince; !got.Equal(f.now) {
		t.Fatalf("idle since %v, want turn end %v", got, f.now)
	}
	// Held messages, a handoff in progress, and an unreadable store.
	if got := blockerText(f.report(2)); got != "message=2" {
		t.Fatal(got)
	}
	f.p.messageReservation = "awaiting-message-handoff"
	f.want("message=1")
	f.p.messageReservation = ""
	f.p.joinedMessages = map[string]claudePeerReservation{"m": {}}
	f.want("message=1")
	f.p.joinedMessages = nil
	f.want("")
	if got := blockerText(f.report(-1)); got != "unknown=1" {
		t.Fatal(got)
	}
	if _, err := f.p.IdleReport(Binding{}, 0); err != ErrStale {
		t.Fatal(err)
	}
}

func TestClaudeIdleBackgroundTasks(t *testing.T) {
	f := newIdleFixture(t)
	f.line(`{"type":"system","subtype":"background_tasks_changed","session_id":"` + idleSession + `","tasks":[{"task_id":"b1","task_type":"local_bash"},{"task_id":"a1","task_type":"local_agent"},{"task_id":"b2","task_type":"local_bash","parent_task_id":"a1"}]}`)
	f.want("background=3")
	f.now = idleStart.Add(time.Minute)
	f.line(`{"type":"system","subtype":"task_notification","session_id":"` + idleSession + `","task_id":"b1","status":"completed"}`)
	if got := f.report(0).IdleSince; !got.Equal(f.now) {
		t.Fatalf("a notification did not move the idle time: %v", got)
	}
	f.line(`{"type":"system","subtype":"background_tasks_changed","session_id":"` + idleSession + `","tasks":[]}`)
	f.want("")
	// A shape that cannot be read is busy until a readable one arrives.
	f.line(`{"type":"system","subtype":"background_tasks_changed","session_id":"` + idleSession + `","tasks":{"count":0}}`)
	f.want("unknown=1")
	f.line(`{"type":"system","subtype":"background_tasks_changed","session_id":"` + idleSession + `"}`)
	f.want("unknown=1")
	f.line(`{"type":"system","subtype":"background_tasks_changed","session_id":"` + idleSession + `","tasks":[]}`)
	f.want("")
}

func TestClaudeIdleScheduleWakeup(t *testing.T) {
	f := newIdleFixture(t)
	first, second := idleStart.Add(10*time.Minute), idleStart.Add(20*time.Minute)
	f.call("t1", "ScheduleWakeup", `{"delaySeconds":600}`)
	f.result()
	f.want("unknown=1") // the call has no result yet
	f.answer("t1", fmt.Sprintf(`{"scheduledFor":%d,"clampedDelaySeconds":600}`, millis(first)))
	f.result()
	f.want("wakeup=1")
	// Past its time without a fire line it is still pending.
	f.now = idleStart.Add(time.Hour)
	f.want("wakeup=1")
	// Scheduling again replaces it; the replaced time's fire line is ignored.
	f.call("t2", "ScheduleWakeup", `{"delaySeconds":1200}`)
	f.answer("t2", fmt.Sprintf(`{"scheduledFor":%d,"cancelledWakeups":1}`, millis(second)))
	f.result()
	f.line(fmt.Sprintf(`{"type":"command_lifecycle","state":"started","wakeup_source":"loop_wakeup","scheduled_for":%d,"session_id":%q}`, millis(first), idleSession))
	f.want("wakeup=1")
	f.line(fmt.Sprintf(`{"type":"command_lifecycle","state":"started","wakeup_source":"loop_wakeup","scheduled_for":%d,"session_id":%q}`, millis(second), idleSession))
	f.want("")
	// Cancelling.
	f.call("t3", "ScheduleWakeup", `{"delaySeconds":60}`)
	f.answer("t3", fmt.Sprintf(`{"scheduledFor":%d}`, millis(second)))
	f.call("t4", "ScheduleWakeup", `{"stop":true}`)
	f.answer("t4", `{"scheduledFor":0,"stopped":true,"cancelledWakeups":1}`)
	f.result()
	f.want("")
	// A failed call schedules nothing.
	f.call("t5", "ScheduleWakeup", `{}`)
	f.fail("t5")
	f.result()
	f.want("")
	// A result without a time is busy until a readable one.
	f.call("t6", "ScheduleWakeup", `{}`)
	f.answer("t6", `{"clampedDelaySeconds":60}`)
	f.result()
	f.want("unknown=1")
	f.call("t7", "ScheduleWakeup", `{"stop":true}`)
	f.answer("t7", `{"scheduledFor":0,"stopped":true}`)
	f.result()
	f.want("")
}

func TestClaudeIdleCron(t *testing.T) {
	f := newIdleFixture(t)
	create := func(call, job string, recurring bool, next time.Time, extra string) {
		f.call(call, "CronCreate", `{"cron":"* * * * *"}`)
		f.answer(call, fmt.Sprintf(`{"id":%q,"recurring":%t,"durable":false,"nextFireAt":%d.95%s}`, job, recurring, millis(next), extra))
		f.result()
	}
	fire := func() {
		f.line(`{"type":"command_lifecycle","state":"started","wakeup_source":"schedule_wakeup","session_id":"` + idleSession + `"}`)
		f.result()
	}
	create("t1", "once", false, idleStart.Add(5*time.Minute), "")
	create("t2", "later", false, idleStart.Add(50*time.Minute), "")
	f.want("cron=2")
	// Past its time, a one-shot counts while a turn runs and until the
	// provider has then been quiet long enough to have fired it.
	f.now = idleStart.Add(10 * time.Minute)
	f.line(`{"type":"stream_event","session_id":"` + idleSession + `","event":{"type":"content_block_delta"}}`)
	f.want("cron=2 turn=1")
	f.result()
	f.want("cron=2")
	f.now = f.now.Add(scheduleSlack + time.Second)
	f.want("cron=1")
	f.call("t3", "CronDelete", `{"id":"later"}`)
	f.answer("t3", `{"id":"later"}`)
	f.result()
	f.want("")
	create("t4", "every", true, idleStart.Add(6*time.Minute), `,"maxAgeMs":3600000`)
	f.now = idleStart.Add(10 * time.Minute)
	fire()
	f.want("cron=1") // a recurring job survives its fire
	f.now = idleStart.Add(2 * time.Hour)
	f.want("") // and expires
	f.call("t5", "CronCreate", `{}`)
	f.answer("t5", `{"id":"x"}`)
	f.result()
	f.want("unknown=1")
}

func TestClaudeIdleSettings(t *testing.T) {
	f := newIdleFixture(t)
	f.init("model-a", "auto")
	f.result()
	f.want("")
	f.line(`{"type":"system","subtype":"status","status":null,"permissionMode":"plan","session_id":"` + idleSession + `"}`)
	f.want("settings=1")
	f.line(`{"type":"system","subtype":"status","status":"requesting","session_id":"` + idleSession + `"}`)
	f.want("settings=1")
	f.init("model-a", "auto")
	f.result()
	f.want("")
	f.init("model-b", "auto")
	f.result()
	f.want("settings=1")
	f.line(`{"type":"system","subtype":"init","session_id":"` + idleSession + `"}`)
	f.result()
	f.want("settings=1 unknown=1")
	f.init("model-a", "auto")
	f.result()
	f.want("")
}

func TestClaudeIdleUnreadableIsBusy(t *testing.T) {
	f := newIdleFixture(t)
	// A dropped line with no readable type may have been anything.
	if err := f.p.consumeDropped(droppedLine{size: f.p.host.limits.FrameBytes}); err != nil {
		t.Fatal(err)
	}
	f.want("unknown=1")

	f = newIdleFixture(t)
	f.p.state = "starting"
	f.want("unknown=1")

	f = newIdleFixture(t)
	durable := filepath.Join(f.p.launch.Command.Dir, ".claude", "scheduled_tasks.json")
	if err := os.MkdirAll(filepath.Dir(durable), 0o700); err != nil {
		t.Fatal(err)
	}
	for content, want := range map[string]string{
		`{"tasks":[]}`:                      "",
		`{"tasks":[{"id":"a"},{"id":"b"}]}`: "cron=2",
		`{"other":1}`:                       "unknown=1",
		`not json`:                          "unknown=1",
	} {
		if err := os.WriteFile(durable, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		f.want(want)
	}
}

func TestClaudeIdleResumedSchedules(t *testing.T) {
	stamp := idleStart.Add(-time.Hour).Format(time.RFC3339)
	entry := func(kind, body string) string {
		return fmt.Sprintf(`{"type":%q,"isSidechain":false,"timestamp":%q,%s}`, kind, stamp, body)
	}
	call := func(id, name, input string) string {
		return entry("assistant", fmt.Sprintf(`"message":{"content":[{"type":"tool_use","id":%q,"name":%q,"input":%s}]}`, id, name, input))
	}
	answer := func(id, result string) string {
		return entry("user", fmt.Sprintf(`"message":{"content":[{"type":"tool_result","tool_use_id":%q,"content":"x"}]},"toolUseResult":%s`, id, result))
	}
	create := func(call_, job string, recurring bool, next time.Time) []string {
		return []string{call(call_, "CronCreate", `{}`), answer(call_, fmt.Sprintf(`{"id":%q,"recurring":%t,"nextFireAt":%d,"maxAgeMs":86400000}`, job, recurring, millis(next)))}
	}
	lines := []string{entry("attachment", `"attachment":{"names":["CronCreate"]}`)}
	lines = append(lines, create("t1", "every", true, idleStart.Add(-30*time.Minute))...)
	lines = append(lines, create("t2", "gone", true, idleStart.Add(time.Minute))...)
	lines = append(lines, call("t3", "CronDelete", `{"id":"gone"}`), answer("t3", `{"id":"gone"}`))
	lines = append(lines, create("t4", "fired", false, idleStart.Add(-time.Minute))...)
	lines = append(lines, call("t5", "ScheduleWakeup", `{}`), answer("t5", fmt.Sprintf(`{"scheduledFor":%d}`, millis(idleStart.Add(time.Hour)))))
	lines = append(lines, call("t6", "ScheduleWakeup", `{}`))

	resumed := func() (*idleFixture, string) {
		f := newIdleFixture(t)
		f.p.launch.resume = &SessionRecord{Session: idleSession}
		return f, filepath.Join(t.TempDir(), idleSession+".jsonl")
	}
	f, path := resumed()
	f.want("unknown=1")
	if err := f.p.ReadResumedSchedules(path); err == nil {
		t.Fatal("missing transcript was read")
	}
	f.want("unknown=1")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.p.ReadResumedSchedules(filepath.Join(filepath.Dir(path), "other.jsonl")); err == nil {
		t.Fatal("another session's transcript was read")
	}
	if err := f.p.ReadResumedSchedules(path); err != nil {
		t.Fatal(err)
	}
	f.want("cron=1")

	// A conversation that never scheduled anything is known to have nothing.
	f, path = resumed()
	if err := os.WriteFile(path, []byte(entry("user", `"message":{"content":"x"}`)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.p.ReadResumedSchedules(path); err != nil {
		t.Fatal(err)
	}
	f.want("")

	// A broken line that names a schedule tool stays unknown.
	f, path = resumed()
	if err := os.WriteFile(path, []byte(`{"name":"CronCreate"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.p.ReadResumedSchedules(path); err != nil {
		t.Fatal(err)
	}
	f.want("unknown=1")
}

// The fire line names no job: another job's fire must not drop a one-shot.
func TestClaudeIdleCronFireNamesNoJob(t *testing.T) {
	f := newIdleFixture(t)
	for _, job := range []struct {
		id        string
		recurring bool
		after     time.Duration
	}{{"every", true, 5 * time.Minute}, {"later", false, 6 * time.Minute}} {
		f.call("create-"+job.id, "CronCreate", `{}`)
		f.answer("create-"+job.id, fmt.Sprintf(`{"id":%q,"recurring":%t,"nextFireAt":%d}`, job.id, job.recurring, millis(f.now.Add(job.after))))
		f.result()
	}
	f.now = idleStart.Add(5 * time.Minute)
	f.line(`{"type":"command_lifecycle","state":"started","wakeup_source":"schedule_wakeup","session_id":"` + idleSession + `"}`)
	f.call("delete", "CronDelete", `{"id":"every"}`)
	f.answer("delete", `{"id":"every"}`)
	f.result()
	f.want("cron=1")
}

func TestClaudeIdleDurableFile(t *testing.T) {
	f := newIdleFixture(t)
	durable := filepath.Join(f.p.launch.Command.Dir, ".claude", "scheduled_tasks.json")
	if err := os.MkdirAll(filepath.Dir(durable), 0o700); err != nil {
		t.Fatal(err)
	}
	save := func(content string) {
		t.Helper()
		if err := os.WriteFile(durable, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, broken := range []string{
		`{"tasks":[]}garbage`,
		`{"tasks":[]}{"tasks":[]}`,
		`{"tasks":[]}` + strings.Repeat(" ", 1<<20),
		`{"tasks":[{}]}`,
	} {
		save(broken)
		f.want("unknown=1")
	}
	// Jobs are one per ID, whether the stream, the file or both named them.
	for _, id := range []string{"session", "shared"} {
		f.call("create-"+id, "CronCreate", `{}`)
		f.answer("create-"+id, fmt.Sprintf(`{"id":%q,"recurring":true,"nextFireAt":%d}`, id, millis(f.now.Add(time.Hour))))
		f.result()
	}
	save(`{"tasks":[{"id":"shared"},{"id":"other"}]}` + "\n")
	f.want("cron=3")
}

// The report carries kinds and counts only.
func TestClaudeIdleReportCarriesNoText(t *testing.T) {
	f := newIdleFixture(t)
	f.line(`{"type":"system","subtype":"background_tasks_changed","session_id":"` + idleSession + `","tasks":[{"description":"do-not-copy"}]}`)
	raw, err := json.Marshal(f.report(0))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "do-not-copy") {
		t.Fatal(string(raw))
	}
}

// Finished one-shots are dropped without anyone asking for a report, so they
// never fill the tracked set and leave it unknown for good.
func TestClaudeIdleCronPrunesWithoutAReport(t *testing.T) {
	f := newIdleFixture(t)
	for i := range idleTrackedMax + 40 {
		next := f.now.Add(time.Minute)
		call := fmt.Sprintf("call-%d", i)
		f.call(call, "CronCreate", `{"cron":"* * * * *"}`)
		f.answer(call, fmt.Sprintf(`{"id":"job-%d","recurring":false,"durable":false,"nextFireAt":%d}`, i, millis(next)))
		f.result()
		f.now = next.Add(scheduleSlack + 2*time.Second)
	}
	f.want("")
	// A one-shot whose time has not come stays.
	f.call("pending", "CronCreate", `{"cron":"* * * * *"}`)
	f.answer("pending", fmt.Sprintf(`{"id":"pending","recurring":false,"durable":false,"nextFireAt":%d}`, millis(f.now.Add(time.Hour))))
	f.result()
	f.want("cron=1")
}

// A frame the provider sends between turns, before the turn it opens, must not
// hide the quiet time that already ruled earlier one-shots out.
func TestClaudeIdleCronPrunesBeforeAProviderFrameEndsTheQuietTime(t *testing.T) {
	for name, frame := range map[string]string{
		"cron fire":         `{"type":"command_lifecycle","state":"started","wakeup_source":"schedule_wakeup","session_id":"` + idleSession + `"}`,
		"task notification": `{"type":"system","subtype":"task_notification","session_id":"` + idleSession + `"}`,
		"background change": `{"type":"system","subtype":"background_tasks_changed","tasks":[],"session_id":"` + idleSession + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newIdleFixture(t)
			for i := range idleTrackedMax + 1 {
				if i != 0 {
					f.line(frame)
				}
				next := f.now.Add(5 * time.Minute)
				call := fmt.Sprintf("call-%d", i)
				f.call(call, "CronCreate", `{"cron":"* * * * *"}`)
				f.answer(call, fmt.Sprintf(`{"id":"job-%d","recurring":false,"durable":false,"nextFireAt":%d}`, i, millis(next)))
				f.result()
				f.now = next
			}
			f.now = f.now.Add(time.Hour)
			f.want("")
		})
	}
}

// One-shots that a resumed conversation already passed do not fill the tracked
// set while its transcript is read.
func TestClaudeIdleResumedDueCronsDoNotFillTheTrackedSet(t *testing.T) {
	f := newIdleFixture(t)
	f.p.launch.resume = &SessionRecord{Session: idleSession}
	var transcript strings.Builder
	line := func(i int, next time.Time) {
		stamp := idleStart.Add(-48 * time.Hour).Format(time.RFC3339)
		fmt.Fprintf(&transcript, `{"type":"assistant","timestamp":%q,"message":{"content":[{"type":"tool_use","id":"call-%d","name":"CronCreate","input":{}}]}}`+"\n", stamp, i)
		fmt.Fprintf(&transcript, `{"type":"user","timestamp":%q,"message":{"content":[{"type":"tool_result","tool_use_id":"call-%d","content":"x"}]},"toolUseResult":{"id":"job-%d","recurring":false,"nextFireAt":%d}}`+"\n", stamp, i, i, millis(next))
	}
	for i := range idleTrackedMax + 40 {
		line(i, idleStart.Add(-time.Hour))
	}
	// A one-shot whose time has not come stays.
	line(idleTrackedMax+40, idleStart.Add(time.Hour))
	path := filepath.Join(t.TempDir(), idleSession+".jsonl")
	if err := os.WriteFile(path, []byte(transcript.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.p.ReadResumedSchedules(path); err != nil {
		t.Fatal(err)
	}
	f.want("cron=1")
}
