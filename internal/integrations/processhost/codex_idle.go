package processhost

import (
	"context"
	"encoding/json"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
)

// What keeps a Codex provider awake is judged from two sources: what its
// app-server reported on this connection, and, only when that names nothing, two
// reads of the app-server itself. A provider starts with no spawned thread and
// no command of an earlier process: each one this process runs is reported on
// this connection, so a resumed conversation starts from none.

// Why a Codex report is unknown, as a closed set of fixed words.
const (
	IdleReasonNotReady   = "the provider is not ready"
	IdleReasonUnreadable = "a provider report could not be read"
	IdleReasonTooMany    = "too many commands or spawned threads to follow"
	IdleReasonMessages   = "waiting messages could not be read"
	IdleReasonControl    = "another operation holds the provider"
	IdleReasonThreads    = "loaded threads could not be read"
	IdleReasonTerminals  = "background terminals could not be read"
	IdleReasonGoal       = "the goal could not be read"
	IdleReasonChanged    = "the provider reported activity during the check"
)

type codexCommand struct{ thread, item string }

// codexIdle is guarded by Handle.mu.
type codexIdle struct {
	lastActive time.Time
	// activity counts what was observed, so that a report read across a gap in
	// the lock can tell that something happened in it.
	activity uint64
	commands map[codexCommand]bool
	// threads holds each spawned thread seen and whether it may still be working.
	threads    map[string]bool
	overflow   bool
	unreadable bool
	// sandbox and approval are what the start or resume answer named; current
	// ones are set once the thread's settings are reported as changed.
	sandbox, approval               string
	currentSandbox, currentApproval string
}

func (s *codexIdle) touch() {
	s.lastActive = time.Now()
	s.activity++
}

func (s *codexIdle) setCommand(key codexCommand, open bool) {
	if !open {
		delete(s.commands, key)
		return
	}
	if len(s.commands) >= idleTrackedMax {
		s.overflow = true
		return
	}
	if s.commands == nil {
		s.commands = map[codexCommand]bool{}
	}
	s.commands[key] = true
}

// setThread records whether a spawned thread may be working. A finished one is
// kept, so that a later listing of it does not count it again, until its place
// is needed.
func (s *codexIdle) setThread(thread string, busy bool) {
	if thread == "" {
		return
	}
	if _, known := s.threads[thread]; !known && len(s.threads) >= idleTrackedMax {
		for id, working := range s.threads {
			if !working {
				delete(s.threads, id)
				break
			}
		}
		if len(s.threads) >= idleTrackedMax {
			s.overflow = true
			return
		}
	}
	if s.threads == nil {
		s.threads = map[string]bool{}
	}
	s.threads[thread] = busy
}

// observeIdleLocked reads one frame of any thread, in the order it arrived and
// before it is sorted, queued, or dropped.
func (c *codexAdapter) observeIdleLocked(n codexappserver.Notification) {
	s := &c.idle
	if n.RequestID != "" {
		s.touch()
	}
	switch n.Method {
	case "item/started", "item/completed", "turn/started", "turn/completed", "thread/status/changed",
		"thread/closed", "thread/settings/updated", "thread/goal/updated", "thread/goal/cleared":
	default:
		return
	}
	var frame struct {
		ThreadID       string          `json:"threadId"`
		Item           json.RawMessage `json:"item"`
		Status         json.RawMessage `json:"status"`
		ThreadSettings struct {
			SandboxPolicy  json.RawMessage `json:"sandboxPolicy"`
			ApprovalPolicy json.RawMessage `json:"approvalPolicy"`
		} `json:"threadSettings"`
	}
	if json.Unmarshal(n.Params, &frame) != nil {
		s.unreadable = true
		return
	}
	owned := c.p.session
	if owned == "" {
		owned = c.expected
	}
	foreign := owned != "" && frame.ThreadID != "" && frame.ThreadID != owned
	switch n.Method {
	case "item/started", "item/completed":
		s.touch()
		c.observeIdleItemLocked(frame.ThreadID, frame.Item, n.Method == "item/completed")
	case "turn/started", "turn/completed":
		s.touch()
		if foreign {
			s.setThread(frame.ThreadID, n.Method == "turn/started")
		}
	case "thread/status/changed", "thread/closed":
		if !foreign {
			return
		}
		s.touch()
		busy := false
		if n.Method == "thread/status/changed" {
			var status struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(frame.Status, &status) != nil {
				s.unreadable = true
				return
			}
			busy = status.Type == "active"
		}
		s.setThread(frame.ThreadID, busy)
	case "thread/settings/updated":
		if foreign {
			return
		}
		s.touch()
		s.currentSandbox = codexappserver.CanonicalSetting(frame.ThreadSettings.SandboxPolicy)
		s.currentApproval = codexappserver.CanonicalSetting(frame.ThreadSettings.ApprovalPolicy)
		if s.currentSandbox == "" || s.currentApproval == "" {
			s.unreadable = true
		}
	default:
		s.touch()
	}
}

func (c *codexAdapter) observeIdleItemLocked(thread string, raw json.RawMessage, completed bool) {
	var item struct {
		Type      string   `json:"type"`
		ID        string   `json:"id"`
		Tool      string   `json:"tool"`
		Status    string   `json:"status"`
		Receivers []string `json:"receiverThreadIds"`
	}
	if len(raw) == 0 {
		return
	}
	if json.Unmarshal(raw, &item) != nil {
		c.idle.unreadable = true
		return
	}
	switch item.Type {
	case "commandExecution":
		c.idle.setCommand(codexCommand{thread, item.ID}, !completed)
	case "collabAgentToolCall":
		if !completed || item.Status == "failed" {
			return
		}
		for _, receiver := range item.Receivers {
			_, known := c.idle.threads[receiver]
			switch {
			case item.Tool == "closeAgent":
				c.idle.setThread(receiver, false)
			// A receiver of new input is working from here; one that already
			// reported keeps what it reported.
			case !known && (item.Tool == "spawnAgent" || item.Tool == "sendInput"):
				c.idle.setThread(receiver, true)
			}
		}
	}
}

// idleReportLocked judges what the connection reported. held is as in
// IdleReport; probing is set while the caller itself holds provider control.
func (c *codexAdapter) idleReportLocked(held int, probing bool) IdleReport {
	p, s := c.p, &c.idle
	var report IdleReport
	add := func(kind string, count int) {
		if count > 0 {
			report.Blockers = append(report.Blockers, SleepBlocker{Kind: kind, Count: count})
		}
	}
	if p.turn != "" || p.compaction != nil || c.awaitingReply || !probing && len(c.control) > 0 {
		add(BlockerTurn, 1)
	} else {
		report.IdleSince = s.lastActive
	}
	questions := len(p.requests)
	for _, question := range p.asyncQuestions {
		if !question.Closed {
			questions++
		}
	}
	add(BlockerRequest, questions)
	messages := max(held, 0)
	if p.messageReservation != "" {
		messages++
	}
	add(BlockerMessage, messages)
	working := len(s.commands)
	for _, busy := range s.threads {
		if busy {
			working++
		}
	}
	add(BlockerBackground, working)
	if c.goalActive {
		add(BlockerWakeup, 1)
	}
	// A resume keeps the thread's model and effort, but takes its sandbox from
	// the configuration, and its approval policy too when the launch names one.
	cfg := p.launch.adapter.(CodexConfig)
	if s.currentSandbox != "" && s.currentSandbox != s.sandbox ||
		cfg.Settings.Policy.ApprovalPolicy != "" && s.currentApproval != "" && s.currentApproval != s.approval {
		add(BlockerSettings, 1)
	}
	switch {
	case p.state != "ready":
		report.Reason = IdleReasonNotReady
	case s.unreadable:
		report.Reason = IdleReasonUnreadable
	case s.overflow:
		report.Reason = IdleReasonTooMany
	case held < 0:
		report.Reason = IdleReasonMessages
	}
	if report.Reason != "" {
		add(BlockerUnknown, 1)
	}
	return report
}

// IdleReport says what keeps this Codex provider from being stopped now. held is
// the number of messages waiting for the Agent outside the host, negative when
// that could not be read. The app-server is asked only when nothing it already
// reported keeps the provider awake, within ctx.
func (c *CodexHandle) IdleReport(ctx context.Context, binding Binding, held int) (IdleReport, error) {
	p := c.handle
	if binding != p.launch.Binding {
		return IdleReport{}, ErrStale
	}
	a := p.adapter.(*codexAdapter)
	p.mu.Lock()
	report := a.idleReportLocked(held, false)
	seen, thread := a.idle.activity, p.session
	p.mu.Unlock()
	if len(report.Blockers) > 0 {
		return report, nil
	}
	unknown := func(report IdleReport, reason string) IdleReport {
		report.Blockers = append(report.Blockers, SleepBlocker{Kind: BlockerUnknown, Count: 1})
		report.Reason = reason
		return report
	}
	if err := a.lock(ctx); err != nil {
		return unknown(report, IdleReasonControl), nil
	}
	defer a.unlock()
	commands, goalActive, failed := a.probeIdle(ctx, thread)
	p.mu.Lock()
	defer p.mu.Unlock()
	report = a.idleReportLocked(held, true)
	switch {
	case failed != "":
		return unknown(report, failed), nil
	case a.idle.activity != seen:
		return unknown(report, IdleReasonChanged), nil
	}
	if commands > 0 {
		report.Blockers = append(report.Blockers, SleepBlocker{Kind: BlockerBackground, Count: commands})
	}
	if goalActive {
		report.Blockers = append(report.Blockers, SleepBlocker{Kind: BlockerWakeup, Count: 1})
	}
	return report, nil
}

// probeIdle reads the commands every loaded thread still runs, and the thread's
// goal. failed names the first read that did not answer.
func (c *codexAdapter) probeIdle(ctx context.Context, thread string) (commands int, goalActive bool, failed string) {
	loaded, err := c.client.ListLoadedThreadIDs(ctx)
	if err != nil || len(loaded) > idleTrackedMax {
		return 0, false, IdleReasonThreads
	}
	for _, id := range loaded {
		count, err := c.client.BackgroundTerminalCount(ctx, id)
		if err != nil {
			return 0, false, IdleReasonTerminals
		}
		commands += count
	}
	goal, err := c.client.ThreadGoal(ctx, thread)
	if err != nil {
		return 0, false, IdleReasonGoal
	}
	return commands, goal != nil && goal.Status == codexappserver.GoalStatusActive, ""
}
