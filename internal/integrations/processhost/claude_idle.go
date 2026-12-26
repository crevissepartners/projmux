package processhost

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Sleep blockers are what a Claude provider would lose if it were stopped now.
// Reports carry a kind and a count, never command or conversation text. What
// cannot be read is a blocker, not an absence.
const (
	BlockerTurn       = "turn"       // a turn is open or its first input is being written
	BlockerRequest    = "request"    // a permission or question is unanswered
	BlockerMessage    = "message"    // a peer message is being handed over or held
	BlockerBackground = "background" // background Bash, Monitor or subagent tasks
	BlockerWakeup     = "wakeup"     // a ScheduleWakeup that has not fired
	BlockerCron       = "cron"       // scheduled cron jobs
	BlockerSettings   = "settings"   // model or permission mode differ from the launch
	BlockerUnknown    = "unknown"    // something could not be read
)

// SleepBlocker is one kind of blocker and how many of it there are.
type SleepBlocker struct {
	Kind  string
	Count int
}

// IdleReport is the owner's current judgment. IdleSince is zero while a turn
// runs or when no activity has been observed. Reason says, in fixed words, why
// an unknown blocker is there; only Codex gives one.
type IdleReport struct {
	Blockers  []SleepBlocker `json:",omitempty"`
	IdleSince time.Time      `json:",omitzero"`
	Reason    string         `json:",omitempty"`
}

const (
	// scheduleSlack covers the CLI firing a one-shot slightly early.
	scheduleSlack = 90 * time.Second
	// scheduledTasksFile is where the CLI keeps durable cron jobs, relative to
	// the provider working directory.
	scheduledTasksFile = ".claude/scheduled_tasks.json"
	scheduledTasksMax  = 1 << 20
	idleTrackedMax     = 256
)

type claudeCron struct {
	recurring bool
	// next is the first fire time; expires is zero for a job without a limit.
	next, expires time.Time
	// spent marks a job that could no longer fire when a turn opened.
	spent bool
}

// claudeIdle is guarded by Handle.mu.
type claudeIdle struct {
	now        func() time.Time
	lastActive time.Time

	background        int
	backgroundUnknown bool

	wakeup        time.Time
	wakeupUnknown bool

	crons   map[string]claudeCron
	deleted map[string]bool
	// calls maps a schedule tool call awaiting its result to its tool name,
	// and a CronDelete call to the deleted job in callJob.
	calls   map[string]string
	callJob map[string]string
	// cronUnknown and lineUnknown are sticky: nothing later proves them away.
	cronUnknown bool
	lineUnknown bool

	// historyRead reports that a resumed conversation's own schedules were
	// read from its transcript.
	historyRead bool
	// dueBefore is set only while a transcript is read; zero for a live stream.
	dueBefore time.Time

	model, mode         string
	baseModel, baseMode string
	initUnknown         bool
}

func (s *claudeIdle) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// touch records activity. Outside a turn it ends a quiet time, so the jobs that
// quiet time ruled out are marked first.
func (s *claudeIdle) touch(inTurn bool) {
	now := s.clock()
	if !inTurn {
		s.markSpentCrons(now)
	}
	s.lastActive = now
}

type claudeScheduleResult struct {
	ID           *string  `json:"id"`
	Recurring    bool     `json:"recurring"`
	NextFireAt   *float64 `json:"nextFireAt"`
	MaxAgeMs     float64  `json:"maxAgeMs"`
	ScheduledFor *float64 `json:"scheduledFor"`
}

type claudeToolBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Input     json.RawMessage `json:"input"`
}

var scheduleToolNames = [][]byte{[]byte(`"ScheduleWakeup"`), []byte(`"CronCreate"`), []byte(`"CronDelete"`)}

func namesScheduleTool(raw []byte) bool {
	return slices.ContainsFunc(scheduleToolNames, func(name []byte) bool { return bytes.Contains(raw, name) })
}

// answersScheduleCall is a cheap byte test, so that ordinary tool results are
// not decoded a second time.
func (s *claudeIdle) answersScheduleCall(raw []byte) bool {
	if bytes.Contains(raw, []byte(`"scheduledFor"`)) || bytes.Contains(raw, []byte(`"nextFireAt"`)) {
		return true
	}
	for id := range s.calls {
		if bytes.Contains(raw, []byte(id)) {
			return true
		}
	}
	return false
}

// observeIdleLocked reads one provider frame for the facts the report needs.
func (p *Handle) observeIdleLocked(kind, subtype string, raw []byte) {
	s := &p.idle
	switch kind {
	case "system":
		p.observeIdleSystemLocked(subtype, raw)
	case "command_lifecycle":
		s.observeLifecycle(raw, p.idleInTurnLocked())
	case "assistant":
		if namesScheduleTool(raw) {
			s.observeCalls(raw)
		}
	case "user":
		if s.answersScheduleCall(raw) {
			s.observeResults(raw, s.clock())
		}
	}
}

func (p *Handle) idleInTurnLocked() bool { return p.turn != "" || p.firstInputWriting }

func (p *Handle) observeIdleSystemLocked(subtype string, raw []byte) {
	s := &p.idle
	switch subtype {
	case "init", "status":
		var frame struct {
			Model string `json:"model"`
			Mode  string `json:"permissionMode"`
		}
		if json.Unmarshal(raw, &frame) != nil {
			s.initUnknown = true
			return
		}
		if subtype == "status" {
			if frame.Mode != "" {
				s.mode = frame.Mode
			}
			return
		}
		s.initUnknown = frame.Model == "" || frame.Mode == ""
		if s.initUnknown {
			return
		}
		s.model, s.mode = frame.Model, frame.Mode
		if s.baseModel == "" {
			s.baseModel, s.baseMode = frame.Model, frame.Mode
		}
	case "background_tasks_changed":
		var frame struct {
			Tasks *[]json.RawMessage `json:"tasks"`
		}
		s.touch(p.idleInTurnLocked())
		if json.Unmarshal(raw, &frame) != nil || frame.Tasks == nil {
			s.backgroundUnknown = true
			return
		}
		s.background, s.backgroundUnknown = len(*frame.Tasks), false
	case "task_notification":
		s.touch(p.idleInTurnLocked())
	}
}

func (s *claudeIdle) observeLifecycle(raw []byte, inTurn bool) {
	if !bytes.Contains(raw, []byte(`"wakeup_source"`)) {
		return
	}
	var frame struct {
		State        string   `json:"state"`
		Source       string   `json:"wakeup_source"`
		ScheduledFor *float64 `json:"scheduled_for"`
	}
	if json.Unmarshal(raw, &frame) != nil {
		s.lineUnknown = true
		return
	}
	if frame.State != "started" {
		return
	}
	s.touch(inTurn)
	// A cron fire ("schedule_wakeup") names no job, so it retires none; see
	// pendingCron.
	if frame.Source == "loop_wakeup" && frame.ScheduledFor != nil && !s.wakeup.IsZero() && !s.wakeup.After(unixMillis(*frame.ScheduledFor)) {
		s.wakeup = time.Time{}
	}
}

// markSpentCrons notes, as a quiet time ends, the jobs it already ruled out, so
// that finished one-shots do not fill the tracked set while nobody asks for a
// report. A report still judges them as before.
func (s *claudeIdle) markSpentCrons(now time.Time) {
	for id, job := range s.crons {
		if !s.pendingCron(job, now, false) {
			job.spent = true
			s.crons[id] = job
		}
	}
}

// dropSpentCrons makes room in a full tracked set.
func (s *claudeIdle) dropSpentCrons() {
	for id, job := range s.crons {
		if job.spent {
			delete(s.crons, id)
		}
	}
}

// pendingCron says whether a job may still fire. The CLI fires a due job as
// soon as it is between turns, and a one-shot is never later than that. So a
// one-shot is gone once the provider has stayed between turns, past its time,
// for longer than the slack. A fire would have opened a turn.
func (s *claudeIdle) pendingCron(job claudeCron, now time.Time, inTurn bool) bool {
	if !job.expires.IsZero() && now.After(job.expires.Add(scheduleSlack)) {
		return false
	}
	return job.recurring || inTurn || now.Sub(job.next) <= scheduleSlack || now.Sub(s.lastActive) <= scheduleSlack
}

func contentBlocks(raw []byte) (blocks []claudeToolBlock, ok bool) {
	var frame struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(raw, &frame) != nil {
		return nil, false
	}
	content := bytes.TrimSpace(frame.Message.Content)
	if len(content) == 0 || content[0] != '[' {
		return nil, true
	}
	return blocks, json.Unmarshal(content, &blocks) == nil
}

func (s *claudeIdle) observeCalls(raw []byte) {
	blocks, ok := contentBlocks(raw)
	if !ok {
		s.lineUnknown = true
		return
	}
	for _, block := range blocks {
		if block.Type != "tool_use" || block.ID == "" {
			continue
		}
		switch block.Name {
		case "ScheduleWakeup", "CronCreate", "CronDelete":
		default:
			continue
		}
		if len(s.calls) >= idleTrackedMax {
			s.cronUnknown = true
			return
		}
		if s.calls == nil {
			s.calls, s.callJob = map[string]string{}, map[string]string{}
		}
		s.calls[block.ID] = block.Name
		if block.Name == "CronDelete" {
			var input struct {
				ID string `json:"id"`
			}
			// An unreadable input matches no result, which stays unknown.
			if json.Unmarshal(block.Input, &input) == nil {
				s.callJob[block.ID] = input.ID
			}
		}
	}
}

// observeResults reads tool results. The stream spells the structured result
// tool_use_result and the transcript toolUseResult.
func (s *claudeIdle) observeResults(raw []byte, at time.Time) {
	var frame struct {
		Stream     json.RawMessage `json:"tool_use_result"`
		Transcript json.RawMessage `json:"toolUseResult"`
	}
	blocks, ok := contentBlocks(raw)
	if !ok || json.Unmarshal(raw, &frame) != nil {
		s.lineUnknown = true
		return
	}
	structured := frame.Stream
	if len(structured) == 0 {
		structured = frame.Transcript
	}
	var result claudeScheduleResult
	// A result that is not an object, such as an error string, stays empty.
	readable := json.Unmarshal(structured, &result) == nil
	for _, block := range blocks {
		if block.Type != "tool_result" {
			continue
		}
		name, called := s.calls[block.ToolUseID]
		job := s.callJob[block.ToolUseID]
		delete(s.calls, block.ToolUseID)
		delete(s.callJob, block.ToolUseID)
		if block.IsError {
			continue
		}
		// The result shape decides too, so that a call line that was not seen
		// does not hide the schedule it made.
		switch {
		case name == "ScheduleWakeup" || !called && readable && result.ScheduledFor != nil:
			s.applyWakeup(result, readable)
		case name == "CronCreate" || !called && readable && result.NextFireAt != nil:
			s.applyCron(result, readable, at)
		case name == "CronDelete":
			if !readable || result.ID == nil || *result.ID != job {
				s.cronUnknown = true
				continue
			}
			s.deleteCron(job)
		}
	}
}

func (s *claudeIdle) applyWakeup(result claudeScheduleResult, readable bool) {
	if !readable || result.ScheduledFor == nil || *result.ScheduledFor < 0 {
		s.wakeupUnknown = true
		return
	}
	s.wakeupUnknown = false
	if *result.ScheduledFor == 0 {
		s.wakeup = time.Time{}
		return
	}
	s.wakeup = unixMillis(*result.ScheduledFor)
}

func (s *claudeIdle) applyCron(result claudeScheduleResult, readable bool, at time.Time) {
	// In a transcript, a one-shot that is already due has fired, fires as the
	// conversation loads, or is dropped by the CLI: none leaves it pending, so
	// it takes no room in the tracked set.
	if readable && !result.Recurring && result.ID != nil && *result.ID != "" && result.NextFireAt != nil && *result.NextFireAt > 0 &&
		unixMillis(*result.NextFireAt).Before(s.dueBefore) {
		return
	}
	if len(s.crons) >= idleTrackedMax {
		s.dropSpentCrons()
	}
	if !readable || result.ID == nil || *result.ID == "" || result.NextFireAt == nil || *result.NextFireAt <= 0 || len(s.crons) >= idleTrackedMax {
		s.cronUnknown = true
		return
	}
	if s.deleted[*result.ID] {
		return
	}
	job := claudeCron{recurring: result.Recurring, next: unixMillis(*result.NextFireAt)}
	if result.MaxAgeMs > 0 {
		job.expires = at.Add(time.Duration(result.MaxAgeMs) * time.Millisecond)
	}
	if s.crons == nil {
		s.crons = map[string]claudeCron{}
	}
	s.crons[*result.ID] = job
}

func (s *claudeIdle) deleteCron(id string) {
	delete(s.crons, id)
	if s.deleted == nil {
		s.deleted = map[string]bool{}
	}
	if len(s.deleted) < idleTrackedMax {
		s.deleted[id] = true
	}
}

func unixMillis(ms float64) time.Time { return time.UnixMilli(int64(ms)) }

// ReadResumedSchedules reads the cron jobs a resumed conversation created from
// its transcript, which the CLI restores on resume. Until it succeeds the
// report of a resumed provider stays unknown. A wakeup is not restored by the
// CLI, so it is not read. The file is read outside the host lock.
func (p *Handle) ReadResumedSchedules(path string) error {
	p.mu.Lock()
	now := p.idle.clock()
	p.mu.Unlock()
	if filepath.Base(path) != p.launch.expectedResumeSession()+".jsonl" {
		return errors.New("transcript does not belong to the resumed session")
	}
	history, err := readScheduleHistory(path, now)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s := &p.idle
	for id, job := range history.crons {
		if _, live := s.crons[id]; live || s.deleted[id] {
			continue
		}
		if s.crons == nil {
			s.crons = map[string]claudeCron{}
		}
		s.crons[id] = job
	}
	s.cronUnknown = s.cronUnknown || history.cronUnknown || history.lineUnknown || len(history.calls) > 0
	s.historyRead = true
	return nil
}

func readScheduleHistory(path string, now time.Time) (*claudeIdle, error) {
	// #nosec G304 -- the owner supplies the recorded transcript of its own resumed session.
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	history := &claudeIdle{dueBefore: now}
	reader := bufio.NewReaderSize(file, 64<<10)
	for {
		line, err := reader.ReadBytes('\n')
		if namesScheduleTool(line) || history.answersScheduleCall(line) {
			history.observeHistoryLine(line, now)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	// ScheduleWakeup is not restored.
	for id, name := range history.calls {
		if name == "ScheduleWakeup" {
			delete(history.calls, id)
		}
	}
	return history, nil
}

func (s *claudeIdle) observeHistoryLine(line []byte, now time.Time) {
	var frame struct {
		Type      string    `json:"type"`
		Sidechain bool      `json:"isSidechain"`
		At        time.Time `json:"timestamp"`
	}
	if json.Unmarshal(line, &frame) != nil {
		s.lineUnknown = true
		return
	}
	if frame.Sidechain {
		return
	}
	if frame.At.IsZero() {
		frame.At = now
	}
	switch frame.Type {
	case "assistant":
		s.observeCalls(line)
	case "user":
		s.observeResults(line, frame.At)
	}
}

// durableCrons lists the jobs in the CLI's durable schedule file, which this
// session may run whoever created them. It is false when the file cannot be
// read whole or a job has no ID.
func durableCrons(dir string) (map[string]bool, bool) {
	if dir == "" {
		return nil, false
	}
	// #nosec G304 -- a fixed name under the provider's own working directory.
	file, err := os.Open(filepath.Join(dir, filepath.FromSlash(scheduledTasksFile)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, true
	}
	if err != nil {
		return nil, false
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, scheduledTasksMax+1))
	if err != nil || len(content) > scheduledTasksMax {
		return nil, false
	}
	var stored struct {
		Tasks *[]struct {
			ID string `json:"id"`
		} `json:"tasks"`
	}
	// Unmarshal also refuses anything after the first value.
	if json.Unmarshal(content, &stored) != nil || stored.Tasks == nil {
		return nil, false
	}
	jobs, whole := make(map[string]bool, len(*stored.Tasks)), true
	for _, task := range *stored.Tasks {
		if task.ID == "" {
			whole = false
			continue
		}
		jobs[task.ID] = true
	}
	return jobs, whole
}

// IdleReport says what keeps this Claude provider from being stopped now. held
// is the number of messages waiting for the Agent outside the host, negative
// when that could not be read.
func (p *Handle) IdleReport(binding Binding, held int) (IdleReport, error) {
	if binding != p.launch.Binding || p.adapter != nil {
		return IdleReport{}, ErrStale
	}
	durable, durableRead := durableCrons(p.launch.Command.Dir)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.idleReportLocked(held, durable, durableRead), nil
}

// StopIfIdle stops this Claude provider only if nothing has kept it busy for
// after. The report and the closing of admission share one lock, so no input is
// accepted in between: it is refused with ErrClaudeGoingToSleep instead. held
// is as in IdleReport.
func (p *Handle) StopIfIdle(binding Binding, held int, after time.Duration) (IdleReport, bool, error) {
	if binding != p.launch.Binding || p.adapter != nil {
		return IdleReport{}, false, ErrStale
	}
	durable, durableRead := durableCrons(p.launch.Command.Dir)
	p.mu.Lock()
	report := p.idleReportLocked(held, durable, durableRead)
	due := !p.sleeping && len(report.Blockers) == 0 && !report.IdleSince.IsZero() && p.idle.clock().Sub(report.IdleSince) >= after
	if due {
		p.sleeping = true
	}
	p.mu.Unlock()
	if due {
		p.stopWithIntent(true)
	}
	return report, due, nil
}

func (p *Handle) idleReportLocked(held int, durable map[string]bool, durableRead bool) IdleReport {
	s := &p.idle
	now := s.clock()
	busy := p.turn != "" || p.firstInputWriting
	for id, job := range s.crons {
		if !s.pendingCron(job, now, busy) {
			delete(s.crons, id)
		}
	}
	var report IdleReport
	add := func(kind string, count int) {
		if count > 0 {
			report.Blockers = append(report.Blockers, SleepBlocker{Kind: kind, Count: count})
		}
	}
	if busy {
		add(BlockerTurn, 1)
	} else {
		report.IdleSince = s.lastActive
	}
	add(BlockerRequest, len(p.requests))
	messages := len(p.joinedMessages) + max(held, 0)
	if p.messageReservation != "" {
		messages++
	}
	add(BlockerMessage, messages)
	add(BlockerBackground, s.background)
	if !s.wakeup.IsZero() {
		add(BlockerWakeup, 1)
	}
	// The file also holds the durable jobs seen on the stream: one job per ID.
	jobs := len(durable)
	for id := range s.crons {
		if !durable[id] {
			jobs++
		}
	}
	add(BlockerCron, jobs)
	if s.baseModel != "" && (s.model != s.baseModel || s.mode != s.baseMode) {
		add(BlockerSettings, 1)
	}
	resumedUnread := p.launch.expectedResumeSession() != "" && !s.historyRead
	if p.state != "ready" || s.backgroundUnknown || s.wakeupUnknown || s.cronUnknown || s.lineUnknown || s.initUnknown ||
		len(s.calls) > 0 || resumedUnread || !durableRead || held < 0 {
		add(BlockerUnknown, 1)
	}
	return report
}
