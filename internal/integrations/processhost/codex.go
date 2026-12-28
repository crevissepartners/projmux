package processhost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
)

// CodexCommand selects a dedicated stdio app-server, never a daemon or proxy.
// Settings and policy overrides remain explicit consumer-supplied arguments.
// The environment keeps only the allowlisted inherited variables (providerEnv).
func CodexCommand(path, dir string, env, resolvedArgs []string) (Command, error) {
	for _, arg := range resolvedArgs {
		for _, reserved := range []string{"app-server", "daemon", "proxy", "--listen", "--stdio", "--code-mode-host", "--"} {
			if arg == reserved || strings.HasPrefix(arg, reserved+"=") {
				return Command{}, fmt.Errorf("reserved app-server argument: %s", arg)
			}
		}
	}
	return Command{Path: path, Dir: dir, Env: providerEnv(env, codexEnv), Args: append([]string{"app-server", "--listen", "stdio://"}, resolvedArgs...)}, nil
}

// CodexConfig uses the existing typed launch vocabulary. Empty settings retain
// provider defaults; requested settings must be witnessed before ready.
type CodexConfig struct {
	Version, DeveloperInstructions string
	Roots                          []string
	Settings                       codexappserver.ThreadSettings
	// GoalNotice hears, without any input text, that a goal was left as it was.
	// It is called while provider control is held and must not call back.
	GoalNotice func(GoalOperation, GoalCause)
	// SubagentRefused hears, without any request content, that a spawned
	// thread's request was refused. It must not call back.
	SubagentRefused func(SubagentRequest)
}

// CodexHandle exposes typed control for only the owned connection. It does not
// expose the Client or its response writer to another consumer.
type CodexHandle struct{ handle *Handle }

// UserTurnMode is the provider operation selected at owned admission.
type UserTurnMode string

const (
	UserTurnStart     UserTurnMode = "start"
	UserTurnSteer     UserTurnMode = "steer"
	PeerHistoryInject UserTurnMode = "inject"
)

// UserTurnDelivery witnesses provider acceptance, not model consumption.
// Operation is the caller's deduplication ID; TurnID is the provider's turn ID.
type UserTurnDelivery struct {
	WriteAttempted bool `json:",omitempty"`
	Mode           UserTurnMode
	Operation      string
	TurnID         string
}

// DeliverUserTurn starts while idle or steers the exact admitted active turn.
// A refused or uncertain steer is never retried as another turn or a start.
func (c *CodexHandle) DeliverUserTurn(ctx context.Context, a Authority, operation, prompt string) (UserTurnDelivery, error) {
	return c.handle.adapter.(*codexAdapter).deliver(ctx, a, operation, prompt, true, false, false)
}

// ValidateUserTurnFrame checks both operator routes before app claim admission.
// It never consumes an operation or mutates the question/turn lifecycle. A
// maximum-width request ID bounds the native client's independently allocated ID.
func (c *CodexHandle) ValidateUserTurnFrame(ctx context.Context, a Authority, operation, prompt string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p := c.handle
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admitLocked(ctx, a); err != nil {
		return err
	}
	settings := p.launch.adapter.(CodexConfig).Settings
	input := []map[string]string{{"type": "text", "text": prompt}}
	for method, params := range map[string]map[string]any{
		"turn/start": {"threadId": a.Session, "input": input, "clientUserMessageId": operation, "model": settings.Model, "effort": settings.Effort},
		"turn/steer": {"threadId": a.Session, "expectedTurnId": p.turn, "input": input},
	} {
		raw, err := json.Marshal(map[string]any{"id": uint64(^uint64(0)), "method": method, "params": params})
		if err != nil || len(raw)+1 > min(p.host.limits.FrameBytes, 1<<20) {
			return agentquestion.ErrCapacity
		}
	}
	return nil
}

// DeliverPeerContext starts while idle or appends untrusted history while active.
// validate rechecks source/target generation and peer authority under the owned
// admission semaphore, before consuming the bounded message operation claim.
func (c *CodexHandle) DeliverPeerContext(ctx context.Context, a Authority, operation, envelope string, validate func(context.Context) error) (UserTurnDelivery, error) {
	return c.handle.adapter.(*codexAdapter).peer(ctx, a, operation, envelope, validate)
}

// A local refusal has no provider turn ID; the consumed operation is its ID.
// Completed provider payloads keep their full turn object and share this shape.
type codexTurnResult struct {
	ThreadID string          `json:"threadId"`
	Turn     codexResultTurn `json:"turn"`
}
type codexResultTurn struct {
	ID     string            `json:"id"`
	Status string            `json:"status"`
	Error  *codexResultError `json:"error,omitempty"`
}
type codexResultError struct {
	Message string `json:"message"`
}

func (h *Host) StartCodex(ctx context.Context, launch Launch, config CodexConfig) (*CodexHandle, error) {
	launch.provider = "codex"
	launch.adapter = config
	p, err := h.Start(ctx, launch)
	if p == nil {
		return nil, err
	}
	return &CodexHandle{handle: p}, err
}
func (c *CodexHandle) Observe(b Binding) (Snapshot, error) { return c.handle.Observe(b) }

// NegotiatedVersion reports only the version witnessed on this owned wire.
// It never probes PATH, a proxy, or another generation.
func (c *CodexHandle) NegotiatedVersion(b Binding) (string, error) {
	if _, err := c.handle.Observe(b); err != nil {
		return "", err
	}
	return c.handle.adapter.(*codexAdapter).client.NegotiatedVersion(), nil
}
func (c *CodexHandle) Events(b Binding, after uint64) ([]Event, Snapshot, error) {
	return c.handle.Events(b, after)
}
func (c *CodexHandle) Stop(b Binding) error { return c.handle.Stop(b) }
func (c *CodexHandle) Changed(b Binding) (<-chan struct{}, error) {
	return c.handle.Changed(b)
}
func (c *CodexHandle) CheckGeneration(ctx context.Context, b Binding) error {
	return c.handle.CheckGeneration(ctx, b)
}
func (c *CodexHandle) Wait(ctx context.Context, b Binding) (Snapshot, error) {
	return c.handle.Wait(ctx, b)
}
func (c *CodexHandle) Turn(ctx context.Context, a Authority, operation, prompt string) error {
	return c.handle.adapter.(*codexAdapter).turn(ctx, a, operation, prompt)
}
func (c *CodexHandle) Interrupt(ctx context.Context, a Authority, turn string) error {
	return c.handle.adapter.(*codexAdapter).interrupt(ctx, a, turn)
}
func (c *CodexHandle) ValidateAuthority(ctx context.Context, a Authority) error {
	return c.handle.ValidateAuthority(ctx, a)
}

func (c *CodexHandle) Expire(a Authority, token Request) error { return c.handle.Expire(a, token) }

// RespondApproval uses the exact decoded envelope and its safe decisions.
func (c *CodexHandle) RespondApproval(ctx context.Context, a Authority, token Request, decision codexappserver.ApprovalDecision) error {
	return c.handle.adapter.(*codexAdapter).respond(ctx, a, token, func(n codexappserver.Notification) (any, error) {
		envelope, ok, err := codexappserver.DecodeApprovalEnvelope(n)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrStale
		}
		return codexappserver.ApprovalResponse(envelope, decision)
	})
}

// RespondQuestion reuses the established question parser and selection rules;
// the array under each exact question ID survives onto the native response.
func (c *CodexHandle) RespondQuestion(ctx context.Context, a Authority, token Request, selections map[int]agentquestion.Selection) error {
	return c.handle.adapter.(*codexAdapter).respond(ctx, a, token, func(n codexappserver.Notification) (any, error) {
		if n.Method != "item/tool/requestUserInput" {
			return nil, ErrStale
		}
		var params struct {
			Questions json.RawMessage `json:"questions"`
		}
		if err := json.Unmarshal(n.Params, &params); err != nil {
			return nil, err
		}
		questions, err := agentquestion.ParseCodexQuestions(params.Questions)
		if err != nil {
			return nil, err
		}
		answers, err := agentquestion.BuildCodexAnswers(questions, selections)
		if err != nil {
			return nil, err
		}
		type answer struct {
			Answers []string `json:"answers"`
		}
		response := struct {
			Answers map[string]answer `json:"answers"`
		}{Answers: make(map[string]answer, len(answers))}
		for id, encoded := range answers {
			var values []string
			if err := json.Unmarshal([]byte(encoded), &values); err != nil {
				return nil, err
			}
			response.Answers[id] = answer{Answers: values}
		}
		return response, nil
	})
}

type codexAdapter struct {
	p      *Handle
	client *codexappserver.Client
	// Typed writes serialize, but the reader must keep draining while an RPC
	// waits. A bounded queue preserves start/interrupt reply ordering.
	control           chan struct{}
	awaitingReply     bool                          // guarded by p.mu
	startedTurn       string                        // guarded by p.mu; last turn/started read
	replyQueue        []codexappserver.Notification // guarded by p.mu
	notificationFence chan chan struct{}
	// FIFO replay horizon: the last Events admitted deliveries, including
	// confirmed refusals. Eviction permits reuse beyond that bounded horizon.
	usedDeliveries map[string]bool // guarded by p.mu
	deliveryOrder  []string        // guarded by p.mu
	providerTurns  []string        // bounded provider turn ID fence, guarded by p.mu
	goalActive     bool            // the last goal status read is active; guarded by p.mu
	goalReports    uint64          // goal notifications applied; guarded by p.mu
	goalMarks      uint64          // reply marks handed out; guarded by p.mu
	goalAwaited    codexGoalReply  // the goal reply still to be applied; guarded by p.mu
	// expected is the thread a resume or transfer names, known before the answer
	// commits it. It only tells a spawned thread's frames apart; guarded by p.mu.
	expected       string
	refusalNotices refusalNotices
	idle           codexIdle // guarded by p.mu
}

func (cfg CodexConfig) clone() adapterConfig { cfg.Roots = slices.Clone(cfg.Roots); return cfg }
func (cfg CodexConfig) newAdapter(p *Handle) providerAdapter {
	return &codexAdapter{p: p, control: make(chan struct{}, 1), notificationFence: make(chan chan struct{}), usedDeliveries: make(map[string]bool)}
}

func (c *codexAdapter) attach(stream io.ReadWriteCloser) {
	c.client = codexappserver.NewProcessClient(stream, c.p.host.limits.Events)
}

// emitTurnResultLocked publishes the provider's end of the current turn.
func (c *codexAdapter) emitTurnResultLocked(params []byte) {
	event := c.p.nextEventLocked("turn-result", params, nil, c.p.turn)
	event.GoalContinues = c.goalContinuesLocked(params)
	c.p.publishLocked(event)
}

func (c *codexAdapter) lock(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case c.control <- struct{}{}:
		err := ctx.Err()
		if err == nil {
			err = c.goingToSleep()
		}
		if err != nil {
			c.unlock()
		}
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-c.p.done:
		if err := c.goingToSleep(); err != nil {
			return err
		}
		return ErrClosed
	}
}

// goingToSleep refuses whoever waited for control while StopIfIdle held it: the
// stopped provider may be gone before the waiter looks.
func (c *codexAdapter) goingToSleep() error {
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	if c.p.sleeping {
		return errCodexGoingToSleep
	}
	return nil
}
func (c *codexAdapter) unlock() { <-c.control }
func (c *codexAdapter) initialize(startup context.Context) error {
	ctx, cancel := context.WithTimeout(startup, c.p.host.limits.Startup)
	defer cancel()
	if err := c.lock(ctx); err != nil {
		return err
	}
	defer c.unlock()
	cfg := c.p.launch.adapter.(CodexConfig)
	if _, err := c.client.InitializeExperimental(ctx, cfg.Version); err != nil {
		return err
	}
	// Resume can open a goal turn before its RPC reply. Keep those frames in
	// wire order until the returned thread has been committed to this generation.
	c.p.mu.Lock()
	c.awaitingReply = true
	c.p.mu.Unlock()
	var thread codexappserver.ThreadBinding
	var err error
	expected := ""
	if transfer := c.p.launch.codexTransfer; transfer != nil {
		if c.p.launch.resume != nil {
			return ErrResumeRefused
		}
		if err := transfer.Verify(ctx, transfer.Source, c.p.launch.Binding); err != nil {
			return err
		}
		expected = transfer.Source.Thread
		c.expectThread(expected)
		thread, err = c.client.ResumeThreadWithSettings(ctx, expected, c.p.launch.Command.Dir, cfg.Roots, cfg.Settings)
	} else if record := c.p.launch.resume; record != nil {
		expected = record.Session
		c.expectThread(expected)
		thread, err = c.client.ResumeThreadWithSettings(ctx, record.Session, c.p.launch.Command.Dir, cfg.Roots, cfg.Settings)
	} else {
		thread, err = c.client.StartThreadWithSettings(ctx, c.p.launch.Command.Dir, cfg.Roots, cfg.DeveloperInstructions, cfg.Settings)
	}
	if err != nil {
		return err
	}
	if expected != "" && thread.ThreadID != expected {
		return fmt.Errorf("%w: returned thread differs from source", ErrResumeRefused)
	}
	// RPC replies and notifications have separate consumers. Before exposing
	// ready, join the notification reader so every frame preceding the reply
	// has reached replyQueue, even when this goroutine runs first.
	if err = c.flushNotifications(ctx); err != nil {
		return err
	}
	p := c.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state != "starting" {
		return ErrClosed
	}
	// The handshake budget is Codex's, not the Registry's. A resumed goal can
	// run a turn meanwhile, whose frames consume keeps.
	bound, err := p.commitSessionLocked(startup, thread.ThreadID)
	if err != nil {
		return err
	}
	if !bound {
		return ErrClosed
	}
	p.state = "ready"
	c.idle.sandbox, c.idle.approval = c.client.ThreadPermissions()
	c.idle.touch()
	p.emitLocked("ready", nil, nil)
	c.awaitingReply = false
	return c.drainReplyLocked()
}
func (c *codexAdapter) turn(ctx context.Context, a Authority, operation, prompt string) error {
	_, err := c.deliver(ctx, a, operation, prompt, false, false, false)
	return err
}

func (c *codexAdapter) deliver(ctx context.Context, a Authority, operation, prompt string, allowSteer, steerOnly, goalInput bool) (UserTurnDelivery, error) {
	ctx, cancel := context.WithTimeout(ctx, c.p.host.limits.Startup)
	defer cancel()
	if err := c.lock(ctx); err != nil {
		return UserTurnDelivery{}, err
	}
	defer c.unlock()
	p := c.p
	if err := (&CodexHandle{handle: p}).ValidateUserTurnFrame(ctx, a, operation, prompt); err != nil {
		return UserTurnDelivery{}, err
	}
	p.mu.Lock()
	if err := p.admitLocked(ctx, a); err != nil {
		p.mu.Unlock()
		return UserTurnDelivery{}, err
	}
	if operation == "" || len(operation) > 256 || p.usedTurns[operation] || c.usedDeliveries[operation] {
		p.mu.Unlock()
		return UserTurnDelivery{}, ErrStale
	}
	mode, turn := UserTurnStart, p.turn
	if steerOnly && turn == "" {
		p.mu.Unlock()
		return UserTurnDelivery{}, ErrBusy
	}
	if turn != "" {
		if !allowSteer {
			p.mu.Unlock()
			return UserTurnDelivery{}, ErrBusy
		}
		mode = UserTurnSteer
	} else if p.activeCriticalLocked() >= p.host.limits.Events {
		p.mu.Unlock()
		return UserTurnDelivery{}, ErrBusy
	}
	if allowSteer && strings.TrimSpace(prompt) == "" {
		p.mu.Unlock()
		return UserTurnDelivery{}, ErrStale
	}
	// Consume before writing, independently of request-ID fencing. Starting
	// retains the existing turn fence; steering must never clear usedRequests.
	for len(c.deliveryOrder) >= p.host.limits.Events {
		delete(c.usedDeliveries, c.deliveryOrder[0])
		c.deliveryOrder = c.deliveryOrder[1:]
	}
	c.usedDeliveries[operation] = true
	c.deliveryOrder = append(c.deliveryOrder, operation)
	if mode == UserTurnStart {
		p.rememberTurnLocked(operation)
	}
	c.awaitingReply = true
	p.mu.Unlock()
	var err error
	if mode == UserTurnSteer {
		_, err = c.client.SteerExactTurn(ctx, a.Session, turn, prompt)
	} else {
		settings := p.launch.adapter.(CodexConfig).Settings
		turn, err = c.client.StartTurnWithOptions(ctx, a.Session, prompt, operation, settings.Model, settings.Effort)
	}
	if err != nil {
		if codexappserver.IsResponseError(err) {
			p.mu.Lock()
			c.awaitingReply = false
			if mode == UserTurnStart {
				raw, _ := json.Marshal(codexTurnResult{ThreadID: a.Session, Turn: codexResultTurn{ID: operation, Status: "failed", Error: &codexResultError{Message: "server-refused"}}})
				p.emitLocked("turn-result", raw, nil)
			}
			queueErr := c.drainReplyLocked()
			p.mu.Unlock()
			if queueErr != nil {
				p.protocolFailure(queueErr)
			}
		} else {
			p.protocolFailure(err)
		}
		return UserTurnDelivery{WriteAttempted: true}, err
	}
	p.mu.Lock()
	if p.state != "ready" {
		p.mu.Unlock()
		return UserTurnDelivery{WriteAttempted: true}, ErrClosed
	}
	if mode == UserTurnStart {
		p.endCompactionLocked()
		p.turn = turn
		c.rememberProviderTurnLocked(turn)
		p.emitLocked("turn-submitted", nil, nil)
	}
	c.awaitingReply = false
	err = c.drainReplyLocked()
	p.mu.Unlock()
	if err != nil {
		p.protocolFailure(err)
		return UserTurnDelivery{WriteAttempted: true}, err
	}
	if goalInput {
		c.registerGoalLocked(ctx, a.Session, prompt)
	}
	return UserTurnDelivery{Mode: mode, Operation: operation, TurnID: turn, WriteAttempted: true}, nil
}

// CheckTime bounds the checks before a write to half of the time that ctx has
// left, so that a check that ran out can still be answered in time.
func CheckTime(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, time.Until(deadline)/2)
}

// notWritten marks a peer message that was refused before its write by a check
// that judged nothing.
func notWritten(err error) error {
	if Unjudged(err) {
		return fmt.Errorf("%w: %w", ErrNotJudged, err)
	}
	return err
}

func (c *codexAdapter) peer(ctx context.Context, a Authority, operation, prompt string, validate func(context.Context) error) (UserTurnDelivery, error) {
	ctx, cancel := context.WithTimeout(ctx, c.p.host.limits.Startup)
	defer cancel()
	before, done := CheckTime(ctx)
	defer done()
	if err := c.lock(before); err != nil {
		return UserTurnDelivery{}, notWritten(err)
	}
	defer c.unlock()
	if !codexappserver.PeerInjectionSupported(c.client.NegotiatedVersion()) {
		return UserTurnDelivery{}, codexappserver.ErrUnsupported
	}
	// Drain preceding notifications before selecting idle versus active. The
	// control semaphore orders peer and operator writes, while the reader runs.
	if err := c.flushNotifications(before); err != nil {
		return UserTurnDelivery{}, notWritten(err)
	}
	p := c.p
	p.mu.Lock()
	if err := p.admitLocked(ctx, a); err != nil {
		p.mu.Unlock()
		return UserTurnDelivery{}, notWritten(err)
	}
	p.mu.Unlock()
	// Route validation can inspect this same handle. Never call it under p.mu.
	if validate == nil {
		return UserTurnDelivery{}, ErrStale
	}
	if err := validate(before); err != nil {
		return UserTurnDelivery{}, notWritten(err)
	}
	p.mu.Lock()
	if err := p.admitLocked(ctx, a); err != nil {
		p.mu.Unlock()
		return UserTurnDelivery{}, notWritten(err)
	}
	if operation == "" || len(operation) > 256 || p.usedTurns[operation] || c.usedDeliveries[operation] {
		p.mu.Unlock()
		return UserTurnDelivery{}, ErrStale
	}
	mode, turn := UserTurnStart, p.turn
	if turn != "" {
		mode = PeerHistoryInject
	} else if p.activeCriticalLocked() >= p.host.limits.Events {
		p.mu.Unlock()
		return UserTurnDelivery{}, ErrBusy
	}
	if strings.TrimSpace(prompt) == "" {
		p.mu.Unlock()
		return UserTurnDelivery{}, ErrStale
	}
	// Consume before writing, independently of request-ID fencing. Starting
	// retains the existing turn fence; steering must never clear usedRequests.
	for len(c.deliveryOrder) >= p.host.limits.Events {
		delete(c.usedDeliveries, c.deliveryOrder[0])
		c.deliveryOrder = c.deliveryOrder[1:]
	}
	c.usedDeliveries[operation] = true
	c.deliveryOrder = append(c.deliveryOrder, operation)
	if mode == UserTurnStart {
		p.rememberTurnLocked(operation)
	}
	c.awaitingReply = true
	p.mu.Unlock()
	var err error
	if mode == PeerHistoryInject {
		err = c.client.InjectPeerContext(ctx, a.Session, prompt)
	} else {
		settings := p.launch.adapter.(CodexConfig).Settings
		turn, err = c.client.StartTurnWithOptions(ctx, a.Session, prompt, operation, settings.Model, settings.Effort)
	}
	if err != nil {
		if codexappserver.IsResponseError(err) {
			p.mu.Lock()
			c.awaitingReply = false
			if mode == UserTurnStart {
				raw, _ := json.Marshal(codexTurnResult{ThreadID: a.Session, Turn: codexResultTurn{ID: operation, Status: "failed", Error: &codexResultError{Message: "server-refused"}}})
				p.emitLocked("turn-result", raw, nil)
			}
			queueErr := c.drainReplyLocked()
			p.mu.Unlock()
			if queueErr != nil {
				p.protocolFailure(queueErr)
			}
		} else {
			p.protocolFailure(err)
		}
		return UserTurnDelivery{}, err
	}
	p.mu.Lock()
	if p.state != "ready" {
		p.mu.Unlock()
		return UserTurnDelivery{}, ErrClosed
	}
	if mode == UserTurnStart {
		p.endCompactionLocked()
		p.turn = turn
		c.rememberProviderTurnLocked(turn)
		p.emitLocked("turn-submitted", nil, nil)
	}
	c.awaitingReply = false
	err = c.drainReplyLocked()
	p.mu.Unlock()
	if err != nil {
		p.protocolFailure(err)
		return UserTurnDelivery{}, err
	}
	return UserTurnDelivery{Mode: mode, Operation: operation, TurnID: turn}, nil
}

// drainReplyLocked preserves wire order while the command semaphore still
// blocks another turn admission. The reader never waits on that semaphore.
func (c *codexAdapter) drainReplyLocked() error {
	queued := c.replyQueue
	c.replyQueue = nil
	for _, n := range queued {
		if err := c.consumeLocked(n); err != nil {
			return err
		}
	}
	return nil
}
func (c *codexAdapter) interrupt(ctx context.Context, a Authority, turn string) error {
	ctx, cancel := context.WithTimeout(ctx, c.p.host.limits.Startup)
	defer cancel()
	if err := c.lock(ctx); err != nil {
		return err
	}
	defer c.unlock()
	p := c.p
	p.mu.Lock()
	if err := p.admitLocked(ctx, a); err != nil {
		p.mu.Unlock()
		return err
	}
	if turn == "" || turn != p.turn || p.interrupt != "" {
		p.mu.Unlock()
		return ErrStale
	}
	p.interrupt = turn
	c.awaitingReply = true
	p.mu.Unlock()
	if _, err := codexappserver.InterruptExactTurnOn(ctx, c.client, a.Session, turn); err != nil {
		if codexappserver.IsResponseError(err) {
			p.mu.Lock()
			// A confirmed server refusal did not interrupt the turn. A later
			// explicit request may try again; uncertain writes remain fenced.
			p.interrupt = ""
			c.awaitingReply = false
			p.emitLocked("interrupt-refused", nil, nil)
			queueErr := c.drainReplyLocked()
			p.mu.Unlock()
			if queueErr != nil {
				p.protocolFailure(queueErr)
			}
		} else {
			p.protocolFailure(err)
		}
		return err
	}
	p.mu.Lock()
	if p.state != "ready" {
		p.mu.Unlock()
		return ErrClosed
	}
	c.awaitingReply = false
	p.interruptAck = true
	p.emitLocked("interrupt-ack", nil, nil)
	err := c.drainReplyLocked()
	p.mu.Unlock()
	if err != nil {
		p.protocolFailure(err)
		return err
	}
	// An accepted interrupt leaves the goal active, so the next input would
	// start its continuation again. Pause it before other control is admitted.
	c.pauseGoalLocked(ctx, a.Session)
	return nil
}
func (c *codexAdapter) respond(ctx context.Context, a Authority, token Request, build func(codexappserver.Notification) (any, error)) error {
	ctx, cancel := context.WithTimeout(ctx, c.p.host.limits.Startup)
	defer cancel()
	if err := c.lock(ctx); err != nil {
		return err
	}
	defer c.unlock()
	p := c.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admitLocked(ctx, a); err != nil {
		return err
	}
	pending, ok := p.requests[token.ID]
	if !ok || token.Connection != pending.Connection || token.Session != pending.Session || token.Turn != pending.Turn || token.Kind != pending.Kind || token.Tool != pending.Tool || !bytes.Equal(token.Input, pending.Input) || p.turn != pending.Turn {
		return ErrStale
	}
	var n codexappserver.Notification
	if err := json.Unmarshal(pending.Input, &n); err != nil {
		return err
	}
	// RawRequestID is omitted by neither Notification nor this private token.
	result, err := build(n)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	delete(p.requests, token.ID)
	if err = c.client.RespondServerRequest(ctx, n.RawRequestID, result); err != nil {
		req := cloneRequest(pending)
		p.emitLocked("control-expired", nil, &req)
		p.failure = "Codex control response failed; outcome unknown"
		p.state = "stopping"
		p.expireLocked()
		_ = p.stdin.Close()
		_ = p.lifetime.Close()
		return responseLost(err)
	}
	req := cloneRequest(pending)
	p.emitLocked("control-answered", nil, &req)
	return nil
}
func (c *codexAdapter) readOutput() {
	defer c.client.Close()
	reading := true
	for reading {
		select {
		case n, ok := <-c.client.Notifications():
			if !ok {
				reading = false
				break
			}
			if err := c.consume(n); err != nil {
				c.p.protocolFailure(err)
				return
			}
		case fence := <-c.notificationFence:
			closed, err := c.drainNotifications()
			if err != nil {
				c.p.protocolFailure(err)
				return
			}
			close(fence)
			reading = !closed
		}
	}
	// Stream loss is not child exit. Give the independent Wait reader one
	// grace budget, matching the Claude stream contract.
	timer := time.NewTimer(c.p.host.limits.Grace)
	defer timer.Stop()
	select {
	case <-c.p.statusDone:
		return
	case <-timer.C:
	}
	c.p.mu.Lock()
	active := c.p.state == "ready" || c.p.state == "starting"
	c.p.mu.Unlock()
	if active {
		c.p.protocolFailure(errors.New("codex connection lost"))
	}
}

// The client enqueues notifications before publishing the RPC reply. Drain at
// most the bounded channel's capacity: every frame preceding that reply is
// already in this FIFO or consumed by this same reader.
func (c *codexAdapter) drainNotifications() (bool, error) {
	for range c.p.host.limits.Events {
		select {
		case n, ok := <-c.client.Notifications():
			if !ok {
				return true, nil
			}
			if err := c.consume(n); err != nil {
				return false, err
			}
		default:
			return false, nil
		}
	}
	return false, nil
}

func (c *codexAdapter) flushNotifications(ctx context.Context) error {
	fence := make(chan struct{})
	select {
	case c.notificationFence <- fence:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.p.done:
		return ErrClosed
	}
	select {
	case <-fence:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.p.done:
		return ErrClosed
	}
}
func (c *codexAdapter) consume(n codexappserver.Notification) error {
	p := c.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state != "ready" && !(p.state == "starting" && (c.awaitingReply || p.committing != nil)) {
		return nil
	}
	c.observeIdleLocked(n)
	// A spawned thread is settled here, ahead of the bounded reply queue: what
	// it sends must not fill the queue of the conversation.
	if c.foreignThreadLocked(n) {
		if err := c.refuseForeignLocked(n); err != nil {
			return err
		}
		// The goal reply this frame carried still holds its place in wire order.
		if n.Reply == nil {
			return nil
		}
		n = codexappserver.Notification{Reply: n.Reply}
	}
	if c.awaitingReply && p.committing != nil && len(c.replyQueue) >= p.host.limits.Events {
		// The Registry can keep a binding waiting for longer than the short reply
		// queue lasts. The thread is known, so its frames go into the ordinary
		// bounded history from here on. Nobody can answer them before "ready".
		p.session, c.awaitingReply = p.committing.session, false
		if err := c.drainReplyLocked(); err != nil {
			return err
		}
	}
	if c.awaitingReply {
		if len(c.replyQueue) >= p.host.limits.Events {
			return ErrBusy
		}
		c.replyQueue = append(c.replyQueue, n)
		return nil
	}
	return c.consumeLocked(n)
}

// consumeLocked runs in wire order after exact turn admission is known.
func (c *codexAdapter) consumeLocked(n codexappserver.Notification) error {
	p := c.p
	// A goal reply carried by n preceded it on the wire.
	if n.Reply != nil {
		c.applyGoalReplyLocked(*n.Reply)
		if n.Method == "" {
			return nil
		}
	}
	// Frames read before the owned thread was known reach here unsorted.
	if c.foreignThreadLocked(n) {
		return c.refuseForeignLocked(n)
	}
	var identity struct {
		ThreadID   string          `json:"threadId"`
		TurnID     string          `json:"turnId"`
		ItemID     string          `json:"itemId"`
		IsBlocking bool            `json:"isBlocking"`
		Questions  json.RawMessage `json:"questions"`
		Turn       struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if json.Unmarshal(n.Params, &identity) != nil {
		return errors.New("malformed Codex notification")
	}
	if identity.Turn.ID != "" {
		identity.TurnID = identity.Turn.ID
	}
	c.observeGoalLocked(n)
	if n.RequestID != "" {
		if identity.ThreadID != p.session || identity.TurnID == "" || identity.TurnID != p.turn {
			return ErrStale
		}
		kind := "permission"
		if n.Method == "item/tool/requestUserInput" {
			if identity.ItemID == "" || !identity.IsBlocking {
				return errors.New("unsupported Codex question")
			}
			if _, err := agentquestion.ParseCodexQuestions(identity.Questions); err != nil {
				return err
			}
			kind = "question"
		} else if _, ok, err := codexappserver.DecodeApprovalEnvelope(n); err != nil {
			return err
		} else if !ok {
			return errors.New("unsupported Codex server request")
		}
		// Scalar wire kind is part of identity: numeric 1 and string "1" differ.
		key := "number:" + n.RequestID
		if bytes.HasPrefix(bytes.TrimSpace(n.RawRequestID), []byte(`"`)) {
			key = "string:" + n.RequestID
		}
		if p.usedRequests[key] {
			return nil
		}
		if len(p.requests) >= p.host.limits.Requests || len(p.usedRequests) >= p.host.limits.Events || p.activeCriticalLocked() >= p.host.limits.Events {
			return ErrBusy
		}
		raw, _ := json.Marshal(n)
		if len(raw) > p.host.limits.FrameBytes {
			return errors.New("codex token exceeds host limit")
		}
		req := Request{ID: key, Connection: p.connection, Session: p.session, Turn: p.turn, Kind: kind, Tool: n.Method, Input: raw}
		p.requests[key] = req
		p.usedRequests[key] = true
		copy := cloneRequest(req)
		p.emitLocked("control-pending", nil, &copy)
		return nil
	}
	if n.Method == "item/started" || n.Method == "item/completed" {
		if collected, err := c.collectAsyncQuestionLocked(n); collected || err != nil {
			return err
		}
	}
	switch n.Method {
	case "thread/tokenUsage/updated", "thread/goal/updated":
		// Session telemetry may refer to the completed root turn, including
		// immediately after resume. It carries no turn or control authority.
		if identity.ThreadID != p.session {
			return ErrStale
		}
		p.emitLocked("provider-event", n.Params, nil)
	case "turn/started":
		if identity.ThreadID != p.session || identity.TurnID == "" || len(identity.TurnID) > 256 {
			return ErrStale
		}
		if p.turn == identity.TurnID {
			// The notification for a host-submitted turn can precede its reply.
			// Its first one is where that turn starts on the wire: a compaction
			// read before it that does not name the turn belongs to an earlier one.
			if c.startedTurn != p.turn && p.compactionTurn != p.turn {
				p.endCompactionLocked()
			}
			c.startedTurn = p.turn
			p.emitLocked("provider-event", n.Params, nil)
			return nil
		}
		if p.turn != "" || slices.Contains(c.providerTurns, identity.TurnID) {
			return ErrStale
		}
		if p.activeCriticalLocked() >= p.host.limits.Events {
			return ErrBusy
		}
		p.endCompactionLocked()
		p.turn, c.startedTurn = identity.TurnID, identity.TurnID
		c.rememberProviderTurnLocked(p.turn)
		clear(p.usedRequests)
		p.emitLocked("provider-turn-started", n.Params, nil)
	case "turn/completed":
		if identity.ThreadID != p.session || identity.TurnID == "" || identity.TurnID != p.turn {
			return ErrStale
		}
		p.expireLocked()
		p.endCompactionLocked()
		c.emitTurnResultLocked(n.Params)
		p.turn, p.interrupt = "", ""
		p.interruptAck = false
		p.trimCriticalLocked()
	default:
		if identity.TurnID != "" && identity.TurnID != p.turn {
			// Output can outlive the bounded start replay fence. A same-thread
			// notification with a top-level turn ID can be discarded without
			// deciding whether that turn is old or unopened. An approval or
			// question missing its RPC ID is not an output notification.
			if identity.ThreadID != "" && identity.Turn.ID == "" {
				if _, approval, _ := codexappserver.DecodeApprovalEnvelope(n); !approval && n.Method != "item/tool/requestUserInput" {
					return nil
				}
			}
			return ErrStale
		}
		c.observeCompactionLocked(n)
		p.emitLocked("provider-event", n.Params, nil)
	}
	return nil
}

func (c *codexAdapter) rememberProviderTurnLocked(turn string) {
	if len(c.providerTurns) >= c.p.host.limits.Events {
		c.providerTurns = c.providerTurns[1:]
	}
	c.providerTurns = append(c.providerTurns, turn)
}
