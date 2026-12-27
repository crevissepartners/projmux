package processhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
)

// codexFixtureIdle answers the two reads an idle report makes, as the mode
// "codex-idle-<variant>" says.
func codexFixtureIdle(mode, method string, params, id json.RawMessage, out *json.Encoder, emit func(string, any)) bool {
	variant := strings.TrimPrefix(mode, "codex-idle-")
	reply := func(result any) { _ = out.Encode(map[string]any{"id": id, "result": result}) }
	refuse := func() {
		_ = out.Encode(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": "method not found"}})
	}
	var asked struct {
		ThreadID string `json:"threadId"`
		Cursor   string `json:"cursor"`
	}
	_ = json.Unmarshal(params, &asked)
	switch method {
	case "thread/loaded/list":
		if variant == "no-loaded" {
			refuse()
			return true
		}
		var next any
		switch {
		case variant == "looping-loaded":
			next = "page-2"
		case variant == "more-loaded" && asked.Cursor == "":
			next = "page-2"
		case variant == "more-loaded":
			reply(map[string]any{"data": []string{"later"}, "nextCursor": nil})
			return true
		}
		if variant == "no-data" {
			reply(map[string]any{"nextCursor": nil})
			return true
		}
		if variant == "twice-loaded" {
			reply(map[string]any{"data": []string{"thread", "thread"}, "nextCursor": nil})
			return true
		}
		reply(map[string]any{"data": []string{"thread", "child"}, "nextCursor": next})
	case "thread/backgroundTerminals/list":
		if variant == "no-terminals" {
			refuse()
			return true
		}
		data := []any{}
		// Only the spawned thread still runs a command.
		if variant == "terminal" && asked.ThreadID == "child" || asked.ThreadID == "later" {
			data = append(data, map[string]string{"processId": "1"})
		}
		if variant == "activity" {
			emit("item/started", map[string]any{"threadId": "child", "turnId": "t", "item": map[string]string{"id": "i", "type": "reasoning"}})
		}
		reply(map[string]any{"data": data, "nextCursor": nil})
	case "thread/goal/get":
		if variant == "no-goal" {
			refuse()
			return true
		}
		var goal any
		if variant == "goal" || variant == "goal-paused" {
			status := "active"
			if variant == "goal-paused" {
				status = "paused"
			}
			goal = map[string]any{"threadId": "thread", "objective": "keep", "status": status}
		}
		switch variant {
		case "no-goal-field":
			reply(map[string]any{})
			return true
		case "late-activity":
			// The last answer of the check, right behind a report of work.
			emit("turn/started", map[string]any{"threadId": "child", "turn": map[string]string{"id": "late"}})
		case "slow":
			time.Sleep(300 * time.Millisecond)
		}
		reply(map[string]any{"goal": goal})
	default:
		return false
	}
	return true
}

func codexIdleReport(t *testing.T, c *CodexHandle, held int) IdleReport {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	report, err := c.IdleReport(ctx, binding(), held)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func blockerList(kinds ...string) []SleepBlocker {
	var result []SleepBlocker
	for _, kind := range kinds {
		result = append(result, SleepBlocker{Kind: kind, Count: 1})
	}
	return result
}

func TestCodexIdleReportAsksTheAppServer(t *testing.T) {
	for _, tc := range []struct {
		variant, reason string
		want            []SleepBlocker
	}{
		{"quiet", "", nil},
		{"goal-paused", "", nil},
		{"terminal", "", blockerList(BlockerBackground)},
		{"goal", "", blockerList(BlockerWakeup)},
		{"no-loaded", IdleReasonThreads, blockerList(BlockerUnknown)},
		{"more-loaded", "", blockerList(BlockerBackground)},
		{"looping-loaded", IdleReasonThreads, blockerList(BlockerUnknown)},
		{"twice-loaded", IdleReasonThreads, blockerList(BlockerUnknown)},
		{"no-data", IdleReasonThreads, blockerList(BlockerUnknown)},
		{"no-goal-field", IdleReasonGoal, blockerList(BlockerUnknown)},
		{"late-activity", IdleReasonChanged, blockerList(BlockerBackground, BlockerUnknown)},
		{"no-terminals", IdleReasonTerminals, blockerList(BlockerUnknown)},
		{"no-goal", IdleReasonGoal, blockerList(BlockerUnknown)},
		{"activity", IdleReasonChanged, blockerList(BlockerUnknown)},
	} {
		t.Run(tc.variant, func(t *testing.T) {
			t.Parallel()
			c, _, _ := codexStart(t, testHost(t, nil), "codex-idle-"+tc.variant)
			report := codexIdleReport(t, c, 0)
			// What arrived during the check may also be a blocker of its own.
			if !reflect.DeepEqual(report.Blockers, tc.want) || report.Reason != tc.reason || report.IdleSince.IsZero() {
				t.Fatalf("report %+v, want %v %q", report, tc.want, tc.reason)
			}
		})
	}
}

func TestCodexIdleReportFromNotifications(t *testing.T) {
	frame := func(method, params string) codexappserver.Notification {
		return codexappserver.Notification{Method: method, Params: json.RawMessage(params)}
	}
	command := func(method, thread, item string) codexappserver.Notification {
		return frame(method, `{"threadId":"`+thread+`","turnId":"old","item":{"type":"commandExecution","id":"`+item+`"}}`)
	}
	collab := func(tool, receiver string) codexappserver.Notification {
		return frame("item/completed", `{"threadId":"thread","turnId":"old","item":{"type":"collabAgentToolCall","id":"call","tool":"`+tool+`","status":"completed","receiverThreadIds":["`+receiver+`"]}}`)
	}
	calling := func(tool, receiver string) codexappserver.Notification {
		return frame("item/started", `{"threadId":"thread","turnId":"old","item":{"type":"collabAgentToolCall","id":"call","tool":"`+tool+`","status":"inProgress","receiverThreadIds":["`+receiver+`"]}}`)
	}
	childStart := frame("turn/started", `{"threadId":"child","turn":{"id":"c"}}`)
	childEnd := frame("turn/completed", `{"threadId":"child","turn":{"id":"c","status":"failed"}}`)
	status := func(value string) codexappserver.Notification {
		return frame("thread/status/changed", `{"threadId":"child","status":{"type":"`+value+`"}}`)
	}
	settings := func(sandbox, approval string) codexappserver.Notification {
		return frame("thread/settings/updated", `{"threadId":"thread","threadSettings":{"sandboxPolicy":{"type":"`+sandbox+`"},"approvalPolicy":"`+approval+`"}}`)
	}
	for _, tc := range []struct {
		name   string
		frames []codexappserver.Notification
		want   []SleepBlocker
	}{
		{"a command left open by a finished turn", []codexappserver.Notification{command("item/started", "thread", "a")}, blockerList(BlockerBackground)},
		{"its end", []codexappserver.Notification{command("item/started", "thread", "a"), command("item/completed", "thread", "a")}, nil},
		{"the same item of two threads", []codexappserver.Notification{command("item/started", "thread", "a"), command("item/started", "child", "a"), command("item/completed", "thread", "a")}, blockerList(BlockerBackground)},
		{"a spawned thread's turn", []codexappserver.Notification{childStart}, blockerList(BlockerBackground)},
		{"its failed end", []codexappserver.Notification{childStart, childEnd}, nil},
		{"a spawned thread's active status", []codexappserver.Notification{status("active")}, blockerList(BlockerBackground)},
		{"its idle status", []codexappserver.Notification{status("active"), status("idle")}, nil},
		{"a listed receiver not yet heard", []codexappserver.Notification{collab("spawnAgent", "child")}, blockerList(BlockerBackground)},
		{"a running receiver whose earlier turn ends during the call", []codexappserver.Notification{childStart, calling("sendInput", "child"), childEnd, collab("sendInput", "child")}, blockerList(BlockerBackground)},
		{"a running receiver whose new turn also ends during the call", []codexappserver.Notification{childStart, calling("sendInput", "child"), childEnd, childStart, childEnd, collab("sendInput", "child")}, nil},
		{"an active status of the earlier turn is not a new turn", []codexappserver.Notification{childStart, calling("sendInput", "child"), status("active"), childEnd, collab("sendInput", "child")}, blockerList(BlockerBackground)},
		{"a receiver that ended during the call", []codexappserver.Notification{calling("spawnAgent", ""), childStart, childEnd, collab("spawnAgent", "child")}, nil},
		{"new input to a receiver that had ended", []codexappserver.Notification{childStart, childEnd, calling("sendInput", "child"), collab("sendInput", "child")}, blockerList(BlockerBackground)},
		{"a receiver only said to be idle before it starts", []codexappserver.Notification{calling("spawnAgent", ""), status("idle"), collab("spawnAgent", "child")}, blockerList(BlockerBackground)},
		{"an empty status does not end a spawned thread", []codexappserver.Notification{childStart, status("")}, blockerList(BlockerBackground, BlockerUnknown)},
		{"a closed receiver", []codexappserver.Notification{childStart, collab("closeAgent", "child")}, nil},
		{"a wait names no new work", []codexappserver.Notification{collab("wait", "child")}, nil},
		{"a changed sandbox", []codexappserver.Notification{settings("workspaceWrite", "on-request")}, blockerList(BlockerSettings)},
		{"a changed approval policy without a profile's", []codexappserver.Notification{settings("readOnly", "never")}, nil},
		{"an unchanged setting", []codexappserver.Notification{settings("readOnly", "on-request")}, nil},
		{"a goal that continues", []codexappserver.Notification{frame("thread/goal/updated", `{"threadId":"thread","goal":{"objective":"keep","status":"active"}}`)}, blockerList(BlockerWakeup)},
		{"an unreadable settings report", []codexappserver.Notification{frame("thread/settings/updated", `{"threadId":"thread","threadSettings":{}}`)}, blockerList(BlockerUnknown)},
		{"a changed approval policy a profile sends", []codexappserver.Notification{settings("readOnly", "never")}, blockerList(BlockerSettings)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, _, _ := codexStart(t, testHost(t, nil), "codex-idle-quiet")
			adapter := c.handle.adapter.(*codexAdapter)
			c.handle.mu.Lock()
			adapter.idle.sandbox, adapter.idle.approval = `{"type":"readOnly"}`, `"on-request"`
			// Only a launch whose profile names an approval policy sends one.
			config := c.handle.launch.adapter.(CodexConfig)
			config.Settings.Policy.ApprovalPolicy = ""
			if strings.HasSuffix(tc.name, "a profile sends") {
				config.Settings.Policy.ApprovalPolicy = "on-request"
			}
			c.handle.launch.adapter = config
			c.handle.mu.Unlock()
			for _, n := range tc.frames {
				if err := adapter.consume(n); err != nil {
					t.Fatal(err)
				}
			}
			if report := codexIdleReport(t, c, 0); !reflect.DeepEqual(report.Blockers, tc.want) {
				t.Fatalf("blockers %v %q, want %v", report.Blockers, report.Reason, tc.want)
			}
		})
	}
}

// Checks that overlap never take one another for a turn.
func TestCodexIdleReportOverlappingChecks(t *testing.T) {
	c, _, _ := codexStart(t, testHost(t, nil), "codex-idle-quiet")
	reports := make(chan IdleReport)
	const checks, each = 8, 20
	for range checks {
		go func() {
			for range each {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				report, _ := c.IdleReport(ctx, binding(), 0)
				cancel()
				reports <- report
			}
		}()
	}
	for range checks * each {
		if report := <-reports; len(report.Blockers) != 0 {
			t.Errorf("report %+v", report)
		}
	}
}

// A check that is still reading is not a turn to a second one.
func TestCodexIdleReportWhileAnotherReads(t *testing.T) {
	c, _, log := codexStart(t, testHost(t, nil), "codex-idle-slow")
	first := make(chan IdleReport, 1)
	go func() {
		report, _ := c.IdleReport(context.Background(), binding(), 0)
		first <- report
	}()
	deadline := time.Now().Add(5 * time.Second)
	for countMethod(codexWire(t, log), "thread/goal/get") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the first check never read the goal")
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, report := range []IdleReport{codexIdleReport(t, c, 0), <-first} {
		if len(report.Blockers) != 0 || report.IdleSince.IsZero() {
			t.Fatalf("report %+v", report)
		}
	}
}

func codexStopIfIdle(t *testing.T, c *CodexHandle, held int, after time.Duration) (IdleReport, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	report, stopped, err := c.StopIfIdle(ctx, binding(), held, after)
	if err != nil {
		t.Fatal(err)
	}
	return report, stopped
}

// A quiet provider is stopped, and input that arrives from then on is refused
// with nothing written.
func TestCodexStopIfIdleStopsAQuietProvider(t *testing.T) {
	c, _, log := codexStart(t, testHost(t, nil), "codex-idle-quiet")
	authority := codexAuthority(c)
	if report, stopped := codexStopIfIdle(t, c, 0, 0); !stopped || len(report.Blockers) != 0 {
		t.Fatalf("stopped=%t report %+v", stopped, report)
	}
	err := c.Turn(context.Background(), authority, "op-late", "late")
	if !errors.Is(err, ErrBusy) && !errors.Is(err, ErrClosed) {
		t.Fatalf("late input: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.Wait(ctx, binding()); err != nil {
		t.Fatal(err)
	}
	if n := countMethod(codexWire(t, log), "turn/start"); n != 0 {
		t.Fatalf("written %d times", n)
	}
	if _, stopped := codexStopIfIdle(t, c, 0, 0); stopped {
		t.Fatal("stopped twice")
	}
}

// Whatever keeps the provider awake, or makes its report uncertain, leaves it
// running and taking input.
func TestCodexStopIfIdleKeepsAProviderThatIsNotIdle(t *testing.T) {
	for _, tc := range []struct {
		variant string
		held    int
		after   time.Duration
	}{
		{variant: "quiet", after: time.Hour},
		{variant: "quiet", held: 1},
		{variant: "quiet", held: -1},
		{variant: "terminal"},
		{variant: "goal"},
		{variant: "no-loaded"},
		{variant: "no-terminals"},
		{variant: "no-goal"},
		{variant: "activity"},
		{variant: "late-activity"},
	} {
		t.Run(fmt.Sprintf("%s held=%d after=%s", tc.variant, tc.held, tc.after), func(t *testing.T) {
			t.Parallel()
			c, _, _ := codexStart(t, testHost(t, nil), "codex-idle-"+tc.variant)
			if report, stopped := codexStopIfIdle(t, c, tc.held, tc.after); stopped {
				t.Fatalf("stopped on %+v", report)
			}
			snapshot, err := c.Observe(binding())
			if err != nil || snapshot.State != "ready" || snapshot.GoingToSleep() {
				t.Fatal("the provider changed:", snapshot.State, err)
			}
		})
	}
}

// Input that arrives while the last reads are out waits for them, and is then
// refused as going to sleep with nothing written.
func TestCodexStopIfIdleRefusesInputThatWaitedForIt(t *testing.T) {
	c, _, log := codexStart(t, testHost(t, nil), "codex-idle-slow")
	authority := codexAuthority(c)
	stopped := make(chan bool, 1)
	go func() {
		_, done, _ := c.StopIfIdle(context.Background(), binding(), 0, 0)
		stopped <- done
	}()
	deadline := time.Now().Add(5 * time.Second)
	for countMethod(codexWire(t, log), "thread/goal/get") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the goal was never read")
		}
		time.Sleep(5 * time.Millisecond)
	}
	err := c.Turn(context.Background(), authority, "op-waiting", "waiting")
	if !errors.Is(err, ErrClaudeGoingToSleep) || !errors.Is(err, ErrBusy) || strings.Contains(err.Error(), "claude") {
		t.Fatalf("waiting input: %v", err)
	}
	if !<-stopped {
		t.Fatal("not stopped")
	}
	if n := countMethod(codexWire(t, log), "turn/start"); n != 0 {
		t.Fatalf("written %d times", n)
	}
}

// Nothing is asked of an app-server whose own reports already keep it awake.
func TestCodexIdleReportAsksOnlyWhenQuiet(t *testing.T) {
	c, _, log := codexStart(t, testHost(t, nil), "codex-idle-quiet")
	for _, tc := range []struct {
		held   int
		reason string
		want   []SleepBlocker
	}{
		{2, "", []SleepBlocker{{Kind: BlockerMessage, Count: 2}}},
		{-1, IdleReasonMessages, blockerList(BlockerUnknown)},
	} {
		report := codexIdleReport(t, c, tc.held)
		if !reflect.DeepEqual(report.Blockers, tc.want) || report.Reason != tc.reason {
			t.Fatalf("held %d: %+v", tc.held, report)
		}
	}
	if err := c.Turn(context.Background(), codexAuthority(c), "op1", "hold"); err != nil {
		t.Fatal(err)
	}
	if report := codexIdleReport(t, c, 0); !report.IdleSince.IsZero() || len(report.Blockers) == 0 || report.Blockers[0].Kind != BlockerTurn {
		t.Fatalf("open turn: %+v", report)
	}
	if n := countMethod(codexWire(t, log), "thread/loaded/list"); n != 0 {
		t.Fatalf("asked %d times", n)
	}
}
