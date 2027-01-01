package processhost

import (
	"context"
	"encoding/json"
	"slices"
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
	// threads holds each spawned thread seen.
	threads map[string]codexSpawned
	// calls holds what was known when each open collab call started.
	calls map[codexCommand]uint64
	// probing is set while an idle check holds provider control, so that another
	// check does not take it for a turn.
	probing    bool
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

// codexSpawned is one spawned thread: whether it may be working, and the
// activity count at which a turn of it last started and it last stopped.
type codexSpawned struct {
	busy           bool
	started, ended uint64
}

// setThread records whether a spawned thread may be working. A finished one is
// kept until its place is needed.
func (s *codexIdle) setThread(thread string, busy bool) {
	if thread == "" {
		return
	}
	state, known := s.threads[thread]
	if !known && len(s.threads) >= idleTrackedMax {
		for id, other := range s.threads {
			if !other.busy {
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
		s.threads = map[string]codexSpawned{}
	}
	state.busy = busy
	if !busy {
		state.ended = s.activity
	}
	s.threads[thread] = state
}

// startTurn records a spawned thread's turn. Only a turn counts as a start: an
// active status may repeat for a turn already running.
func (s *codexIdle) startTurn(thread string) {
	s.setThread(thread, true)
	if state, known := s.threads[thread]; known {
		state.started = s.activity
		s.threads[thread] = state
	}
}

func (s *codexIdle) startCall(key codexCommand) {
	if len(s.calls) >= idleTrackedMax {
		s.overflow = true
		return
	}
	if s.calls == nil {
		s.calls = map[codexCommand]uint64{}
	}
	s.calls[key] = s.activity
}

// finishedInput reports whether the input a call gave a thread is known to be
// over: a turn of the thread started after the call did, and the thread stopped
// after that. Anything else counts as working.
func (s *codexIdle) finishedInput(key codexCommand, thread string) bool {
	at, seen := s.calls[key]
	state := s.threads[thread]
	return seen && !state.busy && state.started > at && state.ended > state.started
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
			if n.Method == "turn/started" {
				s.startTurn(frame.ThreadID)
			} else {
				s.setThread(frame.ThreadID, false)
			}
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
			switch status.Type {
			case "active":
				busy = true
			case "idle", "notLoaded", "systemError":
			default:
				s.unreadable = true
				return
			}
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
		key := codexCommand{thread, item.ID}
		if !completed {
			c.idle.startCall(key)
			return
		}
		defer delete(c.idle.calls, key)
		if item.Status == "failed" {
			return
		}
		for _, receiver := range item.Receivers {
			switch {
			case item.Tool == "closeAgent":
				c.idle.setThread(receiver, false)
			// A receiver of new input is working from here, unless that input
			// is already known to be over.
			case (item.Tool == "spawnAgent" || item.Tool == "sendInput") && !c.idle.finishedInput(key, receiver):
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
	if p.turn != "" || p.compaction != nil || c.awaitingReply || !probing && !s.probing && len(c.control) > 0 {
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
	for _, state := range s.threads {
		if state.busy {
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
	if binding != c.handle.launch.Binding {
		return IdleReport{}, ErrStale
	}
	return c.handle.adapter.(*codexAdapter).checkIdle(ctx, func() int { return held }, nil, nil), nil
}

// IdleNotified is IdleReport from what the provider already reported: the
// app-server is asked nothing, so an empty report does not say it is idle.
func (c *CodexHandle) IdleNotified(binding Binding, held int) (IdleReport, error) {
	p := c.handle
	if binding != p.launch.Binding {
		return IdleReport{}, ErrStale
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.adapter.(*codexAdapter).idleReportLocked(held, false), nil
}

// Rollout is the file the app-server named for this conversation, without which
// it cannot be resumed.
func (c *CodexHandle) Rollout() string {
	return c.handle.adapter.(*codexAdapter).client.ThreadRollout()
}

// StopIfIdle stops this Codex provider only if nothing has kept it busy for
// after. It holds provider control from the first read of the app-server until
// admission is closed, so input that arrives meanwhile waits and is then
// refused with ErrClaudeGoingToSleep, with nothing written. held is as in
// IdleReport.
func (c *CodexHandle) StopIfIdle(ctx context.Context, binding Binding, held int, after time.Duration) (IdleReport, bool, error) {
	p := c.handle
	if binding != p.launch.Binding {
		return IdleReport{}, false, ErrStale
	}
	a := p.adapter.(*codexAdapter)
	due := func(report IdleReport) bool {
		return !p.sleeping && len(report.Blockers) == 0 && !report.IdleSince.IsZero() && time.Since(report.IdleSince) >= after
	}
	// A provider that is not due is asked nothing.
	p.mu.Lock()
	report := a.idleReportLocked(held, false)
	ask := due(report)
	p.mu.Unlock()
	if !ask {
		return report, false, nil
	}
	stop := false
	report = a.checkIdle(ctx, func() int { return held }, nil, func(report IdleReport) {
		if due(report) {
			p.sleeping, stop = true, true
		}
	})
	if stop {
		p.stopWithIntent(true)
	}
	return report, stop, nil
}

// checkIdle judges what keeps the provider awake, asking the app-server only
// when nothing it reported does. decide, when set, sees a report that both
// reads completed while p.mu and provider control are still held. held is
// called as WaitingMessages is, and accept is as in StopNowIfIdle.
func (a *codexAdapter) checkIdle(ctx context.Context, held func() int, accept []string, decide func(IdleReport)) IdleReport {
	p := a.p
	p.mu.Lock()
	report := a.idleReportLocked(held(), false).accepting(accept)
	seen, thread := a.idle.activity, p.session
	p.mu.Unlock()
	if len(report.Blockers) > 0 {
		return report
	}
	unknown := func(report IdleReport, reason string) IdleReport {
		if !slices.ContainsFunc(report.Blockers, func(b SleepBlocker) bool { return b.Kind == BlockerUnknown }) {
			report.Blockers = append(report.Blockers, SleepBlocker{Kind: BlockerUnknown, Count: 1})
		}
		report.Reason = reason
		return report
	}
	if err := a.lockProbe(ctx); err != nil {
		return unknown(report, IdleReasonControl)
	}
	defer a.unlockProbe()
	commands, goalActive, failed := a.probeIdle(ctx, thread)
	// An answer can overtake the reports sent before it. Read those first.
	if failed == "" && a.flushNotifications(ctx) != nil {
		failed = IdleReasonChanged
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	report = a.idleReportLocked(held(), true).accepting(accept)
	switch {
	case failed != "":
		return unknown(report, failed)
	case a.idle.activity != seen:
		return unknown(report, IdleReasonChanged)
	}
	if commands > 0 {
		report.Blockers = append(report.Blockers, SleepBlocker{Kind: BlockerBackground, Count: commands})
	}
	if goalActive {
		report.Blockers = append(report.Blockers, SleepBlocker{Kind: BlockerWakeup, Count: 1})
	}
	if decide != nil {
		decide(report)
	}
	return report
}

// codexProbeRetry is how often a check asks again for a held control.
const codexProbeRetry = 5 * time.Millisecond

// lockProbe takes provider control for an idle check. Control and the mark that
// a check holds it change under one lock, so that no other check sees the one
// without the other.
func (c *codexAdapter) lockProbe(ctx context.Context) error {
	retry := time.NewTicker(codexProbeRetry)
	defer retry.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		c.p.mu.Lock()
		select {
		case c.control <- struct{}{}:
			c.idle.probing = true
			c.p.mu.Unlock()
			return nil
		default:
		}
		c.p.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.p.done:
			return ErrClosed
		case <-retry.C:
		}
	}
}

func (c *codexAdapter) unlockProbe() {
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	c.idle.probing = false
	c.unlock()
}

// probeIdle reads the commands every loaded thread still runs, and the thread's
// goal. failed names the first read that did not answer.
func (c *codexAdapter) probeIdle(ctx context.Context, thread string) (commands int, goalActive bool, failed string) {
	loaded, err := c.client.AllLoadedThreadIDs(ctx, idleTrackedMax)
	if err != nil {
		return 0, false, IdleReasonThreads
	}
	for _, id := range loaded {
		count, err := c.client.BackgroundTerminalCount(ctx, id)
		if err != nil {
			return 0, false, IdleReasonTerminals
		}
		commands += count
	}
	goal, err := c.client.IdleThreadGoal(ctx, thread)
	if err != nil {
		return 0, false, IdleReasonGoal
	}
	return commands, goal != nil && goal.Status == codexappserver.GoalStatusActive, ""
}
