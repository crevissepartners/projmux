package processhost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// ClaudeCommand preserves the resolved policy/settings argv and adds only the
// stream transport. It refuses transport overrides to keep framing unambiguous.
// The environment keeps only the allowlisted inherited variables (providerEnv).
func ClaudeCommand(path, dir string, env, resolvedArgs []string) (Command, error) {
	for _, arg := range resolvedArgs {
		for _, reserved := range []string{"--input-format", "--output-format", "--permission-prompt-tool", "--print", "-p", "--"} {
			if arg == reserved || len(arg) > len(reserved) && arg[:len(reserved)+1] == reserved+"=" {
				return Command{}, fmt.Errorf("reserved stream argument: %s", arg)
			}
		}
	}
	args := append([]string{}, resolvedArgs...)
	args = append(args, "--print", "--verbose", "--input-format", "stream-json", "--output-format", "stream-json", "--include-partial-messages", "--permission-prompt-tool", "stdio")
	return Command{Path: path, Dir: dir, Env: providerEnv(env, claudeEnv), Args: args}, nil
}

// Authority includes the connection/session as observed from this exact handle.
// Before stream init, a first Turn can use the empty session or the exact
// owned-child SessionStart observation. Neither makes the stream ready.
type Authority struct {
	Binding             Binding
	Connection, Session string
}

// Request is a single-writer control token, never a provider-selected policy.
type Request struct {
	ID, Connection, Session, Turn, Kind, Tool string
	Input                                     json.RawMessage
}

func cloneRequest(r Request) Request { r.Input = bytes.Clone(r.Input); return r }

// BindClaudeHook fences a SessionStart observation on the host's owned child.
// The caller must verify the hook peer's kernel parent identity before passing
// pid. This does not promote hook data to stream readiness or commit a session:
// the first system/init must independently agree before the binding is ready.
func (p *Handle) BindClaudeHook(ctx context.Context, binding Binding, pid int, session string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.checkClaudeHookLocked(ctx, binding, pid, session); err != nil {
		return err
	}
	p.hookSession = session
	return nil
}

// CheckClaudeHook only revalidates an already observed SessionStart. It cannot
// create session authority from a lease/helper payload.
func (p *Handle) CheckClaudeHook(ctx context.Context, binding Binding, pid int, session string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.hookSession == "" || p.hookSession != session {
		return ErrStale
	}
	return p.checkClaudeHookLocked(ctx, binding, pid, session)
}

// CheckClaudeHookObserved is CheckClaudeHook without the Registry transaction.
// Only a caller that proved CheckClaudeHook for this binding against a Registry
// it knows is unchanged since may use it. Every handle-held fact is still checked.
func (p *Handle) CheckClaudeHookObserved(ctx context.Context, binding Binding, pid int, session string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.hookSession == "" || p.hookSession != session {
		return ErrStale
	}
	return p.observedClaudeHookLocked(ctx, binding, pid, session)
}

func (p *Handle) checkClaudeHookLocked(ctx context.Context, binding Binding, pid int, session string) error {
	if err := p.observedClaudeHookLocked(ctx, binding, pid, session); err != nil {
		return err
	}
	current, cancel := context.WithTimeout(ctx, p.host.limits.Startup)
	defer cancel()
	if err := p.host.tx.Current(current, binding); err != nil {
		return err
	}
	return current.Err()
}

// MaxClaudeSessionID bounds the session id a Claude process host accepts.
const MaxClaudeSessionID = 256

func (p *Handle) observedClaudeHookLocked(ctx context.Context, binding Binding, pid int, session string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if binding != p.launch.Binding || p.adapter != nil || pid <= 0 || pid != p.pid || session == "" || len(session) > MaxClaudeSessionID ||
		(p.session != "" && p.session != session) || (p.hookSession != "" && p.hookSession != session) ||
		(p.committing != nil && p.committing.session != session) {
		return ErrStale
	}
	if p.state != "starting" && p.state != "ready" {
		return ErrClosed
	}
	return nil
}

// Response discriminates question answers from permission decisions. Deny is
// the only negative response; timeouts/transport loss never synthesize Allow.
type Response struct {
	Answers map[string]string
	Allow   bool
	Deny    string
}

func (p *Handle) admitLocked(ctx context.Context, a Authority) error {
	sessionMatches := a.Session == p.session || (p.adapter == nil && p.state == "starting" && p.session == "" && p.hookSession != "" && a.Session == p.hookSession)
	if a.Binding != p.launch.Binding || a.Connection != p.connection || !sessionMatches {
		return ErrStale
	}
	// Ownership alone still admits a Stop of a provider going to sleep. An
	// ended one is closed like any other, which the owner's last close of
	// its control records expects.
	if p.sleeping && p.state != "exited" && p.state != "unknown" {
		if p.adapter != nil {
			return errCodexGoingToSleep
		}
		return ErrClaudeGoingToSleep
	}
	return p.admitOwnershipLocked(ctx, a.Binding)
}

// Lifecycle admission depends on the owned generation, even before init has
// established a conversation. Turns and answers still require full authority.
func (p *Handle) admitOwnershipLocked(ctx context.Context, binding Binding) error {
	if binding != p.launch.Binding {
		return ErrStale
	}
	// A Stop of a provider going to sleep is still admitted, so that the owner
	// learns of it before it publishes a claim.
	if p.state != "starting" && p.state != "ready" && !(p.sleeping && p.state == "stopping") {
		return ErrClosed
	}
	currentCtx, cancel := context.WithTimeout(ctx, p.host.limits.Startup)
	defer cancel()
	return p.host.tx.Current(currentCtx, p.launch.Binding)
}

// ValidateOwnership validates an exact process lifetime for Stop. It grants
// no session, turn or answer authority.
func (p *Handle) ValidateOwnership(ctx context.Context, binding Binding) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.admitOwnershipLocked(ctx, binding)
}

// ValidateAuthority checks current ownership before a consumer projects a
// pending token into an answer domain. Snapshot presence alone is not admission.
func (p *Handle) ValidateAuthority(ctx context.Context, a Authority) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.admitLocked(ctx, a)
}

// Preserve the existing wire-write diagnostic while retaining cancellation as
// a typed cause for callers. A context deadline is not proof of zero bytes.
type claudeFirstWriteError struct {
	error
	cause error
}

func (e claudeFirstWriteError) Unwrap() []error { return []error{e.error, e.cause} }

// Only the initial Claude user frame releases mu. Its reservation fences all
// other stdin writers while owned-child hooks, stream observations and Stop run.
func (p *Handle) writeLocked(ctx context.Context, frame any) error {
	return p.writeControlLocked(ctx, frame, false)
}

func (p *Handle) writeControlLocked(ctx context.Context, frame any, first bool) error {
	if p.firstInputWriting {
		return ErrBusy
	}
	raw, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	if len(raw)+1 > p.host.limits.FrameBytes {
		return errors.New("control frame exceeds limit")
	}
	deadline := time.Now().Add(p.host.limits.Write)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = p.stdin.SetWriteDeadline(deadline); err != nil {
		return err
	}
	raw = append(raw, '\n')
	var stopCancel func() bool
	var cancelled chan struct{}
	if first {
		p.firstInputWriting = true
		// Every refusal that hands the pipe nothing is behind. A write that
		// starts and fails is not proof that nothing arrived.
		p.resumeInputBegun = true
		p.mu.Unlock()
		cancelled = make(chan struct{})
		stopCancel = context.AfterFunc(ctx, func() {
			_ = p.stdin.SetWriteDeadline(time.Now())
			close(cancelled)
		})
	}
	n, err := p.stdin.Write(raw)
	if first {
		// Finish the callback before another writer can set its own deadline.
		if !stopCancel() {
			<-cancelled
		}
		p.mu.Lock()
		p.firstInputWriting = false
		p.changedLocked()
		if err != nil {
			if cause := ctx.Err(); cause != nil {
				err = claudeFirstWriteError{err, cause}
			} else if d, ok := ctx.Deadline(); ok && !time.Now().Before(d) {
				// The file deadline can fire just before the context timer.
				err = claudeFirstWriteError{err, context.DeadlineExceeded}
			}
		}
	}
	if err != nil || n != len(raw) {
		// A partial write is uncertain and is never retried. An already admitted
		// Stop retains its shutdown intent and actual Wait classification.
		if p.state == "starting" || p.state == "ready" {
			p.failure = "control write failed; outcome unknown"
			p.state = "stopping"
			p.expireLocked()
			p.changedLocked()
			_ = p.lifetime.Close()
		}
		if err == nil {
			err = errors.New("short control write")
		}
	}
	if first && err == nil && p.state != "starting" && p.state != "ready" {
		// Stop or protocol failure won outside mu: no late acceptance can
		// reopen that lifetime, even if the bytes reached the provider.
		return ErrClosed
	}
	return err
}

// A running turn bounds joins without consumption evidence. Operator and native
// peer inputs share this budget; each stdin frame also obeys writeLocked's limit.
const (
	ClaudeJoinedInputs     = 8
	ClaudeJoinedInputBytes = 256 << 10
)

var (
	// ErrClaudeJoinLimit refuses a joined input with zero writes.
	ErrClaudeJoinLimit = fmt.Errorf("claude running turn already holds its joined input limit (%d inputs, %d bytes): %w", ClaudeJoinedInputs, ClaudeJoinedInputBytes, ErrBusy)
	// ErrClaudeControlPending refuses input over an unanswered permission or
	// question with zero writes; answers keep their own exact token.
	ErrClaudeControlPending = fmt.Errorf("claude turn awaits a permission or question answer: %w", ErrBusy)
	// ErrClaudeJoinUnsupported refuses Turn while a turn runs: Turn opens a
	// turn and never joins one; UserInput is the joining path.
	ErrClaudeJoinUnsupported = fmt.Errorf("claude turn running and this input path cannot join it: %w", ErrBusy)
	// ErrClaudeTurnNotOpen refuses input into an admitted turn Claude has not
	// yet visibly opened on the bound session.
	ErrClaudeTurnNotOpen = fmt.Errorf("claude turn admitted but not yet open: %w", ErrBusy)
	// ErrClaudeMessageHandoff refuses input into a peer message turn whose
	// handoff outcome is pending and whose turn Claude has not visibly opened.
	ErrClaudeMessageHandoff = fmt.Errorf("claude turn awaits a peer message handoff: %w", ErrBusy)
	// ErrClaudeMessageHandoffExpired refuses input into a peer message turn
	// whose handoff outcome never arrived and that Claude never visibly
	// opened; admission stays fenced until a result or exit.
	ErrClaudeMessageHandoffExpired = fmt.Errorf("claude turn holds an expired peer message handoff: %w", ErrBusy)
	// ErrClaudeInterruptPending refuses input into a turn being interrupted.
	ErrClaudeInterruptPending = fmt.Errorf("claude turn is being interrupted: %w", ErrBusy)
	// ErrClaudeEventLimit refuses input while the running turn holds the
	// host's critical event limit.
	ErrClaudeEventLimit = fmt.Errorf("claude turn holds its critical event limit: %w", ErrBusy)
	// ErrClaudeGoingToSleep refuses input with zero writes while the owner
	// stops an idle provider. The same input is accepted a moment later by the
	// sleeping Agent, which wakes for it. A Codex provider refuses with an
	// error that also is this one.
	ErrClaudeGoingToSleep = fmt.Errorf("claude provider is going to sleep: %w", ErrBusy)

	errCodexGoingToSleep error = codexGoingToSleep{}
)

// codexGoingToSleep is ErrClaudeGoingToSleep for a Codex provider: the same
// refusal to every caller, with words that name no other provider.
type codexGoingToSleep struct{}

func (codexGoingToSleep) Error() string {
	return "codex provider is going to sleep: " + ErrBusy.Error()
}
func (codexGoingToSleep) Unwrap() error { return ErrBusy }
func (codexGoingToSleep) Is(target error) bool {
	return target == ErrClaudeGoingToSleep
}

type claudePeerReservation struct {
	turn  string
	bytes int
}

type claudeJoinedInput struct {
	bytes   int
	written bool
}

func (p *Handle) trackClaudeJoinLocked(operation string, size int, written bool) {
	if p.joinedBudget == nil {
		p.joinedBudget = make(map[string]claudeJoinedInput)
	}
	p.joinedBudget[operation] = claudeJoinedInput{bytes: size, written: written}
	p.joined = append(p.joined, operation)
	p.joinedBytes += size
}

// A fresh model response start on this session is the observed boundary of the
// next model request, where the CLI folds queued inputs in. Only writes confirmed
// before this boundary count as consumed. Pending/uncertain native handoffs stay
// charged; a late finish must wait for another boundary in its admitted turn.
func (p *Handle) consumeClaudeJoinsLocked(message string) {
	if message == "" || message == p.claudeModelMessage {
		return
	}
	p.claudeModelMessage = message
	var consumed []string
	freed := 0
	p.joined = slices.DeleteFunc(p.joined, func(operation string) bool {
		input := p.joinedBudget[operation]
		if !input.written {
			return false
		}
		consumed = append(consumed, operation)
		freed += input.bytes
		delete(p.joinedBudget, operation)
		return true
	})
	if len(consumed) == 0 {
		return
	}
	p.joinedBytes -= freed
	// Retire only evidence for writes confirmed before this boundary. Pending
	// and uncertain handoffs, requests, and turn transitions remain protected.
	for i := range p.critical {
		event := &p.critical[i]
		if event.Turn != p.turn || event.Request != nil {
			continue
		}
		switch event.Kind {
		case "input-joined", "peer-message-joined", "peer-message-handed-off":
			var input struct {
				Operation string `json:"operation"`
			}
			if json.Unmarshal(event.Raw, &input) == nil && slices.Contains(consumed, input.Operation) {
				event.completedJoinHistory = true
			}
		}
	}
	raw, _ := json.Marshal(map[string]any{"operations": consumed, "bytes": freed, "modelMessage": message})
	p.emitLocked("joined-inputs-consumed", raw, nil)
	if callback := p.launch.JoinConsumed; callback != nil && callback.Notify != nil {
		go callback.Notify(p.launch.Binding)
	}
}

// Turn origins. A provider turn is one Claude opened itself after the session
// was bound; a message turn is a reserved peer handoff.
const (
	TurnOriginHost     = "host"
	TurnOriginMessage  = "message"
	TurnOriginProvider = "provider"
)

// TurnAdmission describes how one accepted user input entered the stream.
// Joined is true when the input was written into an already open turn; Turn
// and Origin then name that running turn rather than the input's operation.
type TurnAdmission struct {
	Joined       bool
	Turn, Origin string
}

// Turn submits exactly one user input that opens a turn. Its return
// acknowledges the wire write, not provider readiness or completion. A
// retained turn ID never writes again.
func (p *Handle) Turn(ctx context.Context, a Authority, turn, prompt string) error {
	_, err := p.submitUserInput(ctx, a, turn, prompt, false)
	return err
}

// UserInput submits one operator input. Without an open turn it opens one like
// Turn. While a turn Claude has visibly opened is running, the input is written
// into that turn and accepted as joined: the CLI folds it in at its next tool
// boundary. That includes a peer message turn whose handoff outcome is late or
// missing: Claude's own frames prove the turn runs. Pending controls, an
// interrupt and the joined limit refuse with zero writes. Every refusal wraps
// ErrBusy with a named reason.
func (p *Handle) UserInput(ctx context.Context, a Authority, operation, prompt string) (TurnAdmission, error) {
	return p.submitUserInput(ctx, a, operation, prompt, true)
}

func (p *Handle) submitUserInput(ctx context.Context, a Authority, operation, prompt string, join bool) (TurnAdmission, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admitLocked(ctx, a); err != nil {
		return TurnAdmission{}, err
	}
	if p.firstInputWriting {
		return TurnAdmission{}, ErrBusy
	}
	_, peerReserved := p.joinedMessages[operation]
	if operation == "" || len(operation) > 256 || p.usedTurns[operation] || peerReserved {
		return TurnAdmission{}, ErrStale
	}
	if p.activeCriticalLocked() >= p.host.limits.Events {
		return TurnAdmission{}, ErrClaudeEventLimit
	}
	frame := map[string]any{"type": "user", "session_id": p.session, "parent_tool_use_id": nil, "message": map[string]any{"role": "user", "content": prompt}}
	if p.turn != "" {
		if err := p.joinRefusalLocked(join); err != nil {
			return TurnAdmission{}, err
		}
		if len(p.requests) > 0 {
			return TurnAdmission{}, ErrClaudeControlPending
		}
		if len(p.joined) >= ClaudeJoinedInputs || p.joinedBytes+len(prompt) > ClaudeJoinedInputBytes {
			return TurnAdmission{}, ErrClaudeJoinLimit
		}
		p.fenceOperationLocked(operation)
		if err := p.writeLocked(ctx, frame); err != nil {
			if p.state != "stopping" {
				p.forgetUnwrittenTurnLocked(operation)
			}
			return TurnAdmission{}, err
		}
		p.trackClaudeJoinLocked(operation, len(prompt), true)
		raw, _ := json.Marshal(map[string]any{"operation": operation, "origin": p.turnOrigin, "index": len(p.joined)})
		p.emitLocked("input-joined", raw, nil)
		return TurnAdmission{Joined: true, Turn: p.turn, Origin: p.turnOrigin}, nil
	}
	carried := p.carriedJoined
	p.beginTurnLocked(operation, TurnOriginHost)
	if err := p.writeControlLocked(ctx, frame, p.session == ""); err != nil {
		if (p.state == "starting" || p.state == "ready") && p.turn == operation {
			p.endTurnLocked()
			p.carriedJoined = carried
			p.forgetUnwrittenTurnLocked(operation)
		}
		return TurnAdmission{}, err
	}
	// A host turn after a closed turn proves nothing about earlier joined
	// inputs; only a provider-opened turn can carry their attribution.
	p.carriedJoined = nil
	if p.session == "" {
		go p.awaitInitialization()
	}
	p.emitTurnLocked("turn-submitted", nil, nil, operation)
	return TurnAdmission{Turn: operation, Origin: TurnOriginHost}, nil
}

// joinRefusalLocked names why input cannot join the running turn. A message
// turn's reservation fences joins only until Claude visibly opens the turn;
// the reservation itself still fences peer admission until a result.
func (p *Handle) joinRefusalLocked(join bool) error {
	if !join {
		return ErrClaudeJoinUnsupported
	}
	if !p.turnOpen || p.session == "" {
		switch p.messageReservation {
		case "":
			return ErrClaudeTurnNotOpen
		case "expired":
			return ErrClaudeMessageHandoffExpired
		default:
			return ErrClaudeMessageHandoff
		}
	}
	if p.interrupt != "" {
		return ErrClaudeInterruptPending
	}
	return nil
}

// beginTurnLocked owns admission for a turn that the provider has not yet
// visibly opened. Provider frames set turnOpen.
func (p *Handle) beginTurnLocked(turn, origin string) {
	p.turn, p.turnOrigin, p.turnOpen = turn, origin, false
	// The quiet time ends here, although the turn is already recorded.
	p.idle.touch(false)
	p.joined, p.joinedBytes, p.unattributed = nil, 0, nil
	p.joinedBudget, p.claudeModelMessage = nil, ""
	p.rememberTurnLocked(turn)
	p.changedLocked()
}

// endTurnLocked clears turn admission. Inputs joined to the closed turn are
// written; whether the CLI folded them in or queued them is unproven, so they
// carry to the next provider-opened turn.
func (p *Handle) endTurnLocked() {
	if p.unwrittenTurn != "" {
		p.forgetUnwrittenTurnLocked(p.unwrittenTurn)
		p.unwrittenTurn = ""
	}
	p.carriedJoined = p.joined
	p.turn, p.turnOrigin, p.turnOpen = "", "", false
	p.idle.touch(true) // the end of a turn, not of a quiet time
	p.joined, p.joinedBytes, p.unattributed = nil, 0, nil
	p.joinedBudget, p.claudeModelMessage = nil, ""
	p.changedLocked()
}

// openProviderTurnLocked admits a turn Claude started itself on the bound
// session: a background task notification, a cross-session message or a
// scheduled wake. Earlier joined inputs the CLI may have queued past their
// turn's result cannot be told apart from such a turn, so they are recorded
// as written with unknown result attribution, never resent.
func (p *Handle) openProviderTurnLocked() {
	p.providerTurns++
	turn := fmt.Sprintf("provider-%s-%d", p.connection, p.providerTurns)
	for p.usedTurns[turn] {
		p.providerTurns++
		turn = fmt.Sprintf("provider-%s-%d", p.connection, p.providerTurns)
	}
	carried := p.carriedJoined
	p.carriedJoined = nil
	p.beginTurnLocked(turn, TurnOriginProvider)
	p.turnOpen = true
	p.unattributed = carried
	attribution := map[string]any{"attribution": "provider"}
	if len(carried) > 0 {
		attribution = map[string]any{"attribution": "unknown", "joinedInputs": carried}
	}
	raw, _ := json.Marshal(attribution)
	p.emitLocked("provider-turn-started", raw, nil)
}

// providerTurnFrameLocked marks the current turn visibly open, or opens a
// provider turn when Claude emits turn frames with no admitted turn on the
// bound session. Before the session is bound there is no ownership proof.
func (p *Handle) providerTurnFrameLocked() {
	if p.turn != "" {
		p.turnOpen = true
		return
	}
	if p.session != "" {
		p.openProviderTurnLocked()
	}
}

// Unjudged reports a refusal that judged nothing: it says so, or a check failed
// for another reason than what this package refuses by name.
func Unjudged(err error) bool {
	return errors.Is(err, ErrNotJudged) ||
		err != nil && !errors.Is(err, ErrStale) && !errors.Is(err, ErrClosed) && !errors.Is(err, ErrBusy)
}

// ErrClaudeTurnActive proves reservation refused before any provider write.
var ErrClaudeTurnActive = fmt.Errorf("claude turn active: %w", ErrBusy)

// ReserveClaudeMessage admits endpoint input under the same mutex as Turn.
// Only the host's verified helper boundary may call it. No provider write is
// performed here; the reservation remains visible if that boundary disappears.
func (p *Handle) ReserveClaudeMessage(ctx context.Context, a Authority, turn string) error {
	_, err := p.reserveClaudeMessage(ctx, a, turn, 0, false)
	return err
}

// ReserveClaudePeerMessage admits a native peer write. Unlike the turn-opening
// ReserveClaudeMessage primitive, it can join a visibly open bound turn. The
// serialized content bytes share the operator input budget; nothing is written
// to provider stdin here. A busy refusal proves zero native writes.
func (p *Handle) ReserveClaudePeerMessage(ctx context.Context, a Authority, operation string, contentBytes int) (TurnAdmission, error) {
	return p.reserveClaudeMessage(ctx, a, operation, contentBytes, true)
}

func (p *Handle) reserveClaudeMessage(ctx context.Context, a Authority, turn string, contentBytes int, join bool) (TurnAdmission, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admitLocked(ctx, a); err != nil {
		return TurnAdmission{}, err
	}
	if p.firstInputWriting {
		return TurnAdmission{}, ErrBusy
	}
	if turn != "" && turn == p.unwrittenTurn {
		// The turn that Claude opened under this message's operation is its
		// own. The message was not written, and may come again once it ends.
		return TurnAdmission{}, ErrClaudeTurnActive
	}
	_, reserved := p.joinedMessages[turn]
	if p.adapter != nil || turn == "" || len(turn) > 256 || p.usedTurns[turn] || reserved {
		return TurnAdmission{}, ErrStale
	}
	if contentBytes < 0 {
		return TurnAdmission{}, ErrStale
	}
	if p.turn != "" {
		if !join || p.joinRefusalLocked(true) != nil || p.messageReservation != "" || len(p.requests) > 0 || len(p.joined) >= ClaudeJoinedInputs || contentBytes > ClaudeJoinedInputBytes-p.joinedBytes || len(p.joinedMessages) >= ClaudeJoinedInputs {
			return TurnAdmission{}, ErrClaudeTurnActive
		}
		if p.activeCriticalLocked() >= p.host.limits.Events {
			return TurnAdmission{}, ErrClaudeTurnActive
		}
		p.fenceOperationLocked(turn)
		if p.joinedMessages == nil {
			p.joinedMessages = make(map[string]claudePeerReservation)
		}
		p.joinedMessages[turn] = claudePeerReservation{turn: p.turn, bytes: contentBytes}
		p.trackClaudeJoinLocked(turn, contentBytes, false)
		raw, _ := json.Marshal(map[string]any{"operation": turn, "origin": p.turnOrigin, "index": len(p.joined)})
		p.emitLocked("peer-message-joined", raw, nil)
		return TurnAdmission{Joined: true, Turn: p.turn, Origin: p.turnOrigin}, nil
	}
	if p.activeCriticalLocked() >= p.host.limits.Events {
		return TurnAdmission{}, ErrClaudeEventLimit
	}
	p.beginTurnLocked(turn, TurnOriginMessage)
	p.carriedJoined = nil
	p.messageReservation = "awaiting-message-handoff"
	p.messageOutcomeRecorded = false
	p.unsettledMessage = turn
	p.startMessageReservationTimerLocked(turn)
	p.emitLocked("message-reserved", nil, nil)
	return TurnAdmission{Turn: turn, Origin: TurnOriginMessage}, nil
}

// FinishClaudeMessage records a proven write outcome, never provider completion.
// A definite zero-write releases the reservation and the operation ID, so that
// the same message can be brought again; a turn Claude has visibly opened stays admitted as a provider turn
// until its actual result. Uncertain delivery expires visibly but keeps turn admission fenced
// until an actual result or exit; expiry never infers provider completion.
//
// The reservation was admitted on a whole check. Ending it grants nothing, so an
// ownership check that could not be made does not keep it.
func (p *Handle) FinishClaudeMessage(ctx context.Context, a Authority, turn string, written, uncertain bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admitLocked(ctx, a); err != nil && !Unjudged(err) {
		return err
	}
	_, joinedReservation := p.joinedMessages[turn]
	if (!p.usedTurns[turn] && !joinedReservation) || turn == "" || written && uncertain {
		return ErrStale
	}
	if reservation, found := p.joinedMessages[turn]; found {
		delete(p.joinedMessages, turn)
		kind := "peer-message-handed-off"
		if uncertain {
			kind = "peer-message-handoff-unknown"
		}
		if written && p.turn == reservation.turn {
			if input, found := p.joinedBudget[turn]; found {
				input.written = true
				p.joinedBudget[turn] = input
			}
		}
		if !written && !uncertain {
			kind = "peer-message-prewrite-refused"
			p.joined = slices.DeleteFunc(p.joined, func(op string) bool { return op == turn })
			p.carriedJoined = slices.DeleteFunc(p.carriedJoined, func(op string) bool { return op == turn })
			p.unattributed = slices.DeleteFunc(p.unattributed, func(op string) bool { return op == turn })
			p.forgetUnwrittenTurnLocked(turn)
			if p.turn == reservation.turn {
				p.joinedBytes -= reservation.bytes
				delete(p.joinedBudget, turn)
			}
		}
		raw, _ := json.Marshal(map[string]any{"operation": turn, "admittedTurn": reservation.turn})
		p.emitTurnLocked(kind, raw, nil, reservation.turn)
		return nil
	}
	// The stream can complete before the helper reports its write outcome.
	unsettled := p.unsettledMessage == turn
	if unsettled {
		p.unsettledMessage = ""
	}
	if p.turn != turn || p.messageOutcomeRecorded {
		if unsettled && p.turn != turn && !written && !uncertain {
			// The turn that ended was Claude's own.
			p.forgetUnwrittenTurnLocked(turn)
		}
		return nil
	}
	if p.messageReservation == "" {
		return ErrStale
	}
	p.messageOutcomeRecorded = true
	if written {
		if p.messageReservation != "expired" {
			p.clearMessageReservationLocked()
		}
		p.emitLocked("message-handed-off", nil, nil)
	} else if uncertain {
		// A late handoff outcome cannot undo the expiry fence.
		if p.messageReservation != "expired" {
			p.messageReservation = "awaiting-message-handoff"
		}
		p.emitLocked("message-handoff-unknown", nil, nil)
	} else {
		p.emitLocked("message-prewrite-refused", nil, nil)
		if p.messageReservation != "expired" {
			p.clearMessageReservationLocked()
			if p.turnOpen {
				// Claude's frames opened a turn the peer message never entered:
				// it is Claude's own. Keep it, with its joined inputs, pending
				// controls and interrupt, until its actual result.
				p.turnOrigin = TurnOriginProvider
				p.unwrittenTurn = turn
				raw, _ := json.Marshal(map[string]any{"attribution": "provider", "refusedMessage": turn})
				p.emitLocked("provider-turn-started", raw, nil)
			} else {
				p.endTurnLocked()
				p.forgetUnwrittenTurnLocked(turn)
			}
		}
	}
	return nil
}

// Timer identity fences callbacks already waiting on the mutex when a result
// completes the reservation or another reservation replaces it.
func (p *Handle) startMessageReservationTimerLocked(turn string) {
	p.stopMessageReservationTimerLocked()
	var timer *time.Timer
	timer = time.AfterFunc(p.host.limits.MessageReservation, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.messageReservationTimer != timer || p.turn != turn || p.messageReservation != "awaiting-message-handoff" || (p.state != "starting" && p.state != "ready") {
			return
		}
		p.messageReservationTimer = nil
		p.messageReservation = "expired"
		p.emitLocked("message-reservation-expired", nil, nil)
	})
	p.messageReservationTimer = timer
}

func (p *Handle) stopMessageReservationTimerLocked() {
	if p.messageReservationTimer != nil {
		p.messageReservationTimer.Stop()
		p.messageReservationTimer = nil
	}
}

func (p *Handle) clearMessageReservationLocked() {
	p.stopMessageReservationTimerLocked()
	p.messageReservation = ""
	p.changedLocked()
}

// Respond is the only response writer. Hook consumers can observe Request but
// cannot obtain another writable token; duplicate/stale replies write zero bytes.
func (p *Handle) Respond(ctx context.Context, a Authority, token Request, response Response) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admitLocked(ctx, a); err != nil {
		return err
	}
	if p.firstInputWriting {
		return ErrBusy
	}
	pending, ok := p.requests[token.ID]
	if !ok || token.Connection != pending.Connection || token.Session != pending.Session || token.Turn != pending.Turn || token.Kind != pending.Kind || token.Tool != pending.Tool || !bytes.Equal(token.Input, pending.Input) || p.turn != pending.Turn {
		return ErrStale
	}
	var result any
	if pending.Kind == "question" {
		if response.Allow || response.Deny != "" || len(response.Answers) == 0 {
			return errors.New("question requires answers")
		}
		var input map[string]any
		if err := json.Unmarshal(pending.Input, &input); err != nil {
			return err
		}
		input["answers"] = response.Answers
		result = map[string]any{"behavior": "allow", "updatedInput": input}
	} else {
		if len(response.Answers) > 0 || response.Allow && response.Deny != "" || !response.Allow && response.Deny == "" {
			return errors.New("permission requires exactly allow or deny")
		}
		if response.Allow {
			var input any
			if err := json.Unmarshal(pending.Input, &input); err != nil {
				return err
			}
			result = map[string]any{"behavior": "allow", "updatedInput": input}
		} else {
			result = map[string]any{"behavior": "deny", "message": response.Deny}
		}
	}
	// Consume before writing: an uncertain write is never retried.
	delete(p.requests, token.ID)
	if err := p.writeLocked(ctx, map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": token.ID, "response": result}}); err != nil {
		req := cloneRequest(pending)
		p.emitLocked("control-expired", nil, &req)
		return responseLost(err)
	}
	req := cloneRequest(pending)
	p.emitLocked("control-answered", nil, &req)
	return nil
}

// responseLost marks a response that failed after its request was consumed. No
// other one can follow, so the control of a provider that waits for it is over.
// A refusal before that keeps its own cause.
func responseLost(err error) error { return fmt.Errorf("%w: %w", ErrClosed, err) }

// Expire closes a pending token without an allow or any wire write. Policy and
// deadlines belong to the consumer; the host does not invent a timeout policy.
func (p *Handle) Expire(a Authority, token Request) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if a.Binding != p.launch.Binding || a.Connection != p.connection || a.Session != p.session {
		return ErrStale
	}
	pending, ok := p.requests[token.ID]
	if !ok || pending.Turn != token.Turn || pending.Connection != token.Connection {
		return ErrStale
	}
	delete(p.requests, token.ID)
	req := cloneRequest(pending)
	p.emitLocked("control-expired", nil, &req)
	return nil
}

func (p *Handle) Interrupt(ctx context.Context, a Authority, turn string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admitLocked(ctx, a); err != nil {
		return err
	}
	if p.firstInputWriting {
		return ErrBusy
	}
	if turn == "" || turn != p.turn || p.interrupt != "" {
		return ErrStale
	}
	p.interrupt = "interrupt-" + turn
	return p.writeLocked(ctx, map[string]any{"type": "control_request", "request_id": p.interrupt, "request": map[string]any{"subtype": "interrupt"}})
}

func (p *Handle) expireLocked() {
	for _, id := range p.requestIDsLocked() {
		req := cloneRequest(p.requests[id])
		p.emitLocked("control-expired", nil, &req)
		delete(p.requests, id)
	}
}

func (p *Handle) consume(raw []byte) error { return p.consumeFrame(raw, raw) }

// consumeFrame reads the frame in raw; events retain payload.
func (p *Handle) consumeFrame(raw, payload []byte) error {
	var frame struct {
		Type          string          `json:"type"`
		Subtype       string          `json:"subtype"`
		Session       string          `json:"session_id"`
		Status        json.RawMessage `json:"status"`
		RequestID     string          `json:"request_id"`
		Event         json.RawMessage `json:"event"`
		ParentToolUse json.RawMessage `json:"parent_tool_use_id"`
		Request       struct {
			Subtype string          `json:"subtype"`
			Tool    string          `json:"tool_name"`
			Input   json.RawMessage `json:"input"`
		} `json:"request"`
		Response struct {
			Subtype   string `json:"subtype"`
			RequestID string `json:"request_id"`
		} `json:"response"`
	}
	if err := json.Unmarshal(raw, &frame); err != nil {
		return fmt.Errorf("malformed Claude frame: %w", err)
	}
	if frame.Type == "" {
		return errors.New("claude frame missing type")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	// Kept even from a provider that is being stopped: it has the input.
	if frame.Type == "system" && frame.Subtype == "init" && p.resumesClaudeRecord() {
		p.resumeInitSeen = true
	}
	if p.state == "stopping" || p.state == "exited" || p.state == "unknown" {
		return nil
	}
	if frame.Session != "" && p.session != "" && frame.Session != p.session {
		return errors.New("provider session changed")
	}
	p.observeIdleLocked(frame.Type, frame.Subtype, raw)
	switch frame.Type {
	case "system":
		if frame.Subtype != "init" {
			p.observeClaudeCompactionLocked(frame.Subtype, frame.Status)
			p.emitLocked("provider-event", payload, nil)
			return nil
		}
		// After binding, a later init on the same session with no admitted turn
		// is Claude opening a turn itself. Before binding only an owned first
		// input may produce init.
		if frame.Session == "" || p.turn == "" && p.session == "" || (p.hookSession != "" && p.hookSession != frame.Session) {
			return errors.New("init without session or first input")
		}
		if session := p.launch.expectedResumeSession(); session != "" && frame.Session != session {
			return errors.New("claude resume returned a different session")
		}
		if p.session == frame.Session {
			p.providerTurnFrameLocked()
			return nil
		}
		if p.turn == "" {
			return errors.New("init without session or first input")
		}
		// This is the only reader, so output waits in the provider's pipe
		// while the binding is tried again: nothing it asks is taken yet.
		if bound, err := p.commitSessionLocked(p.completionContext, frame.Session, nil); !bound {
			return err
		}
		p.state, p.turnOpen = "ready", true
		p.emitLocked("ready", nil, nil)
	case "control_request":
		if p.session == "" || frame.RequestID == "" {
			return errors.New("unbound control request")
		}
		if frame.Request.Subtype != "can_use_tool" || frame.Request.Tool == "" {
			return errors.New("unsupported control request")
		}
		// A control request that opens a provider turn starts a new request ID
		// scope, so open the turn before the duplicate check: an ID reused from
		// the previous turn is a new request, not a replay.
		p.providerTurnFrameLocked()
		if p.usedRequests[frame.RequestID] {
			return nil
		}
		if len(p.requests) >= p.host.limits.Requests || len(p.usedRequests) >= p.host.limits.Events || p.activeCriticalLocked() >= p.host.limits.Events {
			return errors.New("control request capacity exceeded")
		}
		var input map[string]any
		if err := json.Unmarshal(frame.Request.Input, &input); err != nil || input == nil {
			return errors.New("invalid tool input")
		}
		kind := "permission"
		if frame.Request.Tool == "AskUserQuestion" {
			kind = "question"
		}
		request := Request{ID: frame.RequestID, Connection: p.connection, Session: p.session, Turn: p.turn, Kind: kind, Tool: frame.Request.Tool, Input: bytes.Clone(frame.Request.Input)}
		p.requests[request.ID] = request
		p.usedRequests[request.ID] = true
		req := cloneRequest(request)
		p.emitLocked("control-pending", nil, &req)
	case "control_cancel_request":
		// The provider abandons this exact connection-local request. Cancel is
		// terminal, idempotent and never produces a permission response.
		if frame.RequestID == "" {
			return errors.New("cancel without request identity")
		}
		if request, ok := p.requests[frame.RequestID]; ok {
			delete(p.requests, frame.RequestID)
			req := cloneRequest(request)
			p.emitLocked("control-expired", payload, &req)
		}
	case "control_response":
		if p.interrupt == "" || frame.Response.RequestID != p.interrupt {
			return errors.New("unexpected control response")
		}
		if frame.Response.Subtype != "success" {
			return errors.New("interrupt rejected")
		}
		if !p.interruptAck {
			p.emitLocked("interrupt-ack", nil, nil)
			p.interruptAck = true
		}
	case "result":
		if p.session == "" || frame.Session != p.session {
			return errors.New("unbound turn result")
		}
		p.providerTurnFrameLocked()
		p.expireLocked()
		p.endCompactionLocked()
		if len(p.unattributed) > 0 {
			evidence, _ := json.Marshal(map[string]any{"joinedInputs": p.unattributed})
			p.emitLocked("joined-input-unattributed", evidence, nil)
		}
		if p.turnOrigin == TurnOriginProvider {
			p.emitLocked("provider-turn-ended", nil, nil)
		}
		p.emitLocked("turn-result", payload, nil)
		p.endTurnLocked()
		p.interrupt = ""
		p.clearMessageReservationLocked()
		p.interruptAck = false
		p.trimCriticalLocked()
		if completed := p.launch.TurnCompleted; completed != nil && completed.Notify != nil {
			go completed.Notify(p.launch.Binding)
		}
	case "rate_limit_event":
		p.emitLocked("provider-event", payload, nil)
	case "stream_event", "assistant", "user", "tool_progress", "tool_use_summary":
		p.providerTurnFrameLocked()
		if frame.Type == "stream_event" && frame.Session != "" && frame.Session == p.session &&
			(len(frame.ParentToolUse) == 0 || bytes.Equal(bytes.TrimSpace(frame.ParentToolUse), []byte("null"))) {
			var event struct {
				Type    string `json:"type"`
				Message struct {
					ID string `json:"id"`
				} `json:"message"`
			}
			if json.Unmarshal(frame.Event, &event) == nil && event.Type == "message_start" {
				p.consumeClaudeJoinsLocked(event.Message.ID)
			}
		}
		p.emitLocked("output", payload, nil)
	default:
		p.emitLocked("provider-event", payload, nil)
		return nil
	}
	return nil
}

func (p *Handle) awaitInitialization() {
	timer := time.NewTimer(p.initLimit())
	defer timer.Stop()
	select {
	case <-p.done:
		return
	case <-timer.C:
	}
	p.mu.Lock()
	expired := p.state == "starting" && p.session == "" && p.committing == nil
	p.mu.Unlock()
	if expired {
		p.protocolFailure(errors.New("provider initialization timeout"))
	}
}
