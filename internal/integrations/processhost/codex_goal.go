package processhost

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
)

// A Codex goal keeps the thread working after its turn ends. An operator's
// "/goal <objective>" input registers one, and an interrupt or an explicit stop
// pauses it. Peer messages and question answers never reach these paths.

// Goal requests run while the control semaphore is held, so other input,
// approvals, and answers wait behind them. Codex answers them from local state
// in milliseconds; the bounds only cover a server that does not answer, and
// keep the whole operation inside the 5s control-socket exchange that carries
// an operator's input, interrupt, or stop.
//
// A caller's 5s also runs while its request waits behind an earlier one, which
// this owner cannot see. Registration therefore stays well under half of it, so
// an input queued behind an unanswered one still returns its own result. Once a
// bound passes, whether the server applied the request is unknown; it is not
// sent again.
const (
	goalRegisterTimeout = time.Second
	goalConfirmTimeout  = 500 * time.Millisecond
	goalPauseTimeout    = 2 * time.Second
	// goalReplyMargin is kept from the caller's deadline to return its result.
	goalReplyMargin = time.Second
)

// goalObjectiveLimit is Codex's limit in characters. A longer objective is not
// truncated; it stays a plain input.
const goalObjectiveLimit = 4000

// GoalOperation is what a goal notice was about.
type GoalOperation string

// GoalCause is the content-free class of a goal that was left unchanged.
type GoalCause string

const (
	GoalRegister GoalOperation = "register"
	GoalPause    GoalOperation = "pause"

	GoalTooLong GoalCause = "too-long" // over Codex's objective limit
	GoalRefused GoalCause = "refused"  // the server refused the request
	GoalNoReply GoalCause = "no-reply" // no usable answer; outcome unknown
	GoalNoTime  GoalCause = "no-time"  // the caller's deadline left no room
)

// goalObjective reads an operator input as a goal request. The words Codex's
// terminal treats as goal commands, an empty objective, and look-alikes such as
// "/goals" are plain input, without a notice.
func goalObjective(prompt string) (string, bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(prompt), "/goal")
	if first, _ := utf8.DecodeRuneInString(rest); !found || !unicode.IsSpace(first) {
		return "", false
	}
	objective := strings.TrimSpace(rest)
	switch strings.ToLower(objective) {
	case "", "clear", "edit", "pause", "resume":
		return "", false
	}
	return objective, true
}

// OperatorTurn is Turn for a person's or operator's own text.
func (c *CodexHandle) OperatorTurn(ctx context.Context, a Authority, operation, prompt string) error {
	_, err := c.handle.adapter.(*codexAdapter).deliver(ctx, a, operation, prompt, false, false, true)
	return err
}

// OperatorDeliver is DeliverUserTurn for a person's or operator's own text.
func (c *CodexHandle) OperatorDeliver(ctx context.Context, a Authority, operation, prompt string) (UserTurnDelivery, error) {
	return c.handle.adapter.(*codexAdapter).deliver(ctx, a, operation, prompt, true, false, true)
}

// OperatorSteer only delivers a person's or operator's text to the running turn
// selected at owned admission. Idle refusal occurs before consuming the
// operation or writing provider bytes.
func (c *CodexHandle) OperatorSteer(ctx context.Context, a Authority, operation, prompt string) (UserTurnDelivery, error) {
	return c.handle.adapter.(*codexAdapter).deliver(ctx, a, operation, prompt, true, true, true)
}

// PauseGoal pauses an active goal ahead of an explicit stop. It reports nothing
// back: a stop proceeds whatever happens here.
func (c *CodexHandle) PauseGoal(ctx context.Context, a Authority) {
	adapter := c.handle.adapter.(*codexAdapter)
	ctx, cancel := context.WithTimeout(ctx, goalPauseTimeout)
	defer cancel()
	if err := adapter.lock(ctx); err != nil {
		// A stalled earlier write still holds the semaphore.
		if errors.Is(err, context.DeadlineExceeded) {
			adapter.goalNotice(GoalPause, GoalNoTime)
		}
		return
	}
	defer adapter.unlock()
	p := c.handle
	p.mu.Lock()
	err := p.admitLocked(ctx, a)
	p.mu.Unlock()
	if err != nil {
		return
	}
	adapter.pauseGoalLocked(ctx, a.Session)
}

// registerGoalLocked runs under the control semaphore, after the input's turn
// was accepted. It never changes the input's result and never sends the input
// again. A turn that already ended is followed by one Codex opens itself; its
// notifications are consumed in wire order like any provider-started turn.
func (c *codexAdapter) registerGoalLocked(ctx context.Context, thread, prompt string) {
	objective, ok := goalObjective(prompt)
	if !ok {
		return
	}
	if utf8.RuneCountInString(objective) > goalObjectiveLimit {
		c.goalNotice(GoalRegister, GoalTooLong)
		return
	}
	set, cancel, ok := goalContext(ctx, goalRegisterTimeout)
	if !ok {
		c.goalNotice(GoalRegister, GoalNoTime)
		return
	}
	defer cancel()
	reports := c.goalReportCount()
	mark := c.awaitGoalReply(reports, "")
	applied, err := c.client.SetUserThreadGoal(set, thread, objective, mark)
	switch {
	case err == nil:
		c.applyBeforeNextAdmission(ctx, mark, applied)
	case codexappserver.IsResponseError(err):
		c.dropGoalReply()
		c.goalNotice(GoalRegister, GoalRefused)
	default:
		c.dropGoalReply()
		// The server may have applied it. Ask once instead of setting again.
		get, stop, ok := goalContext(ctx, goalConfirmTimeout)
		if !ok {
			c.goalNotice(GoalRegister, GoalNoReply)
			return
		}
		defer stop()
		mark = c.awaitGoalReply(reports, objective)
		goal, getErr := c.client.ConfirmThreadGoal(get, thread, mark)
		// The same words on a paused or finished goal mean the set did not land,
		// or that it has already stopped again; neither is a confirmation.
		if getErr != nil || goal == nil || goal.Objective != objective || goal.Status != codexappserver.GoalStatusActive {
			c.dropGoalReply()
			c.goalNotice(GoalRegister, GoalNoReply)
			return
		}
		c.applyBeforeNextAdmission(ctx, mark, goal)
	}
}

// applyBeforeNextAdmission applies the frames that preceded a goal reply before
// the next admission, while the control semaphore is still held. Among them can
// be the start of a turn the goal opened: a later input must not be admitted as
// if the thread were idle.
//
// A reply still awaited after that has no message behind it applied yet, so
// this is its place too. Applying it here keeps a later registration, with no
// message in between, from replacing it.
func (c *codexAdapter) applyBeforeNextAdmission(ctx context.Context, mark uint64, goal *codexappserver.ThreadGoal) {
	// A failure here is the connection's, which its reader reports. The reply
	// then stays for the next message to carry.
	if c.flushNotifications(ctx) != nil || goal == nil {
		return
	}
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	c.confirmGoalLocked(mark, *goal)
}

// codexGoalReply is what a registration's goal reply is checked against when
// the reader reaches it. The zero value awaits none.
type codexGoalReply struct {
	mark      uint64
	reports   uint64 // goal notifications applied before the set
	objective string // required of the reply's goal; empty for the set's own
}

// awaitGoalReply records, before a request is sent, how its reply is to be
// applied, and returns the mark to send it with.
func (c *codexAdapter) awaitGoalReply(reports uint64, objective string) uint64 {
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	c.goalMarks++
	c.goalAwaited = codexGoalReply{mark: c.goalMarks, reports: reports, objective: objective}
	return c.goalMarks
}

// dropGoalReply forgets a reply that will not be applied, with the objective it
// was to be checked against.
func (c *codexAdapter) dropGoalReply() {
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	c.goalAwaited = codexGoalReply{}
}

// goalReportCount is how many goal notifications have been applied.
func (c *codexAdapter) goalReportCount() uint64 {
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	return c.goalReports
}

// applyGoalReplyLocked applies a goal reply carried by the first message behind
// it on the wire, ahead of that message.
func (c *codexAdapter) applyGoalReplyLocked(marked codexappserver.MarkedReply) {
	var reply struct {
		Goal codexappserver.ThreadGoal `json:"goal"`
	}
	if json.Unmarshal(marked.Result, &reply) == nil {
		c.confirmGoalLocked(marked.Mark, reply.Goal)
	}
}

// confirmGoalLocked marks the goal active for the awaited reply, once, so every
// turn end behind the reply is read with the goal known. It does so when the
// reply shows it so and no notification has reported on the goal since before
// the set. A notification always wins: an earlier one is counted here, and a
// later one is applied after this. A Codex that reports the goal neither active
// nor stopped leaves it marked active.
func (c *codexAdapter) confirmGoalLocked(mark uint64, goal codexappserver.ThreadGoal) {
	awaited := c.goalAwaited
	if mark != awaited.mark {
		return
	}
	c.goalAwaited = codexGoalReply{}
	if c.goalReports != awaited.reports || goal.Status != codexappserver.GoalStatusActive ||
		(awaited.objective != "" && goal.Objective != awaited.objective) {
		return
	}
	c.goalActive = true
}

// observeGoalLocked keeps whether the thread's goal is active, from Codex's own
// notifications. A resumed thread with a goal reports it before its first turn,
// so nothing is persisted. An unreadable status counts as not active.
func (c *codexAdapter) observeGoalLocked(n codexappserver.Notification) {
	switch n.Method {
	case "thread/goal/cleared":
		c.goalReports++
		c.goalActive = false
	case "thread/goal/updated":
		c.goalReports++
		var params struct {
			Goal codexappserver.ThreadGoal `json:"goal"`
		}
		c.goalActive = json.Unmarshal(n.Params, &params) == nil && params.Goal.Status == codexappserver.GoalStatusActive
	}
}

// goalContinuesLocked reports whether the turn ended by params is followed by
// one the goal opens. Codex reports a goal that stops before the end of the turn
// that stopped it. An interrupted or failed turn can end while the goal still
// reads active, so only a completed one counts.
func (c *codexAdapter) goalContinuesLocked(params []byte) bool {
	if !c.goalActive {
		return false
	}
	var done struct {
		Turn codexResultTurn `json:"turn"`
	}
	return json.Unmarshal(params, &done) == nil && done.Turn.Status == "completed"
}

// pauseGoalLocked pauses the thread's goal only while it is active.
func (c *codexAdapter) pauseGoalLocked(ctx context.Context, thread string) {
	bounded, cancel, ok := goalContext(ctx, goalPauseTimeout)
	if !ok {
		c.goalNotice(GoalPause, GoalNoTime)
		return
	}
	defer cancel()
	goal, err := c.client.ThreadGoal(bounded, thread)
	if err == nil && goal != nil && goal.Status == codexappserver.GoalStatusActive {
		err = c.client.PauseThreadGoal(bounded, thread)
	}
	switch {
	case err == nil:
	case codexappserver.IsResponseError(err):
		c.goalNotice(GoalPause, GoalRefused)
	default:
		c.goalNotice(GoalPause, GoalNoReply)
	}
}

// goalContext bounds one goal request by limit and by what the caller's
// deadline leaves after goalReplyMargin.
func goalContext(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc, bool) {
	if deadline, ok := ctx.Deadline(); ok {
		limit = min(limit, time.Until(deadline)-goalReplyMargin)
	}
	if limit <= 0 || ctx.Err() != nil {
		return nil, nil, false
	}
	bounded, cancel := context.WithTimeout(ctx, limit)
	return bounded, cancel, true
}

func (c *codexAdapter) goalNotice(operation GoalOperation, cause GoalCause) {
	if notice := c.p.launch.adapter.(CodexConfig).GoalNotice; notice != nil {
		notice(operation, cause)
	}
}
