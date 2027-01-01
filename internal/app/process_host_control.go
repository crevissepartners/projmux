package app

import (
	"context"
	"errors"
	"github.com/crevissepartners/projmux/internal/services/mutations"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"os"
	"regexp"
	"runtime/debug"
	"slices"
	"sync"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/integrations/processquestions"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
)

// The kernel's per-user socket credentials admit short-lived terminal clients.
// Requests carry exact target authority, never claimed caller credentials.
type processForegroundRequest struct {
	Authority                       processhost.Authority
	Action, Operation, Prompt, Turn string
	MessageRef                      string
	Token                           processForegroundToken
	Response                        processhost.Response
	Decision                        codexappserver.ApprovalDecision
	Selections                      map[int]agentquestion.Selection
	// PauseGoal marks a stop as a person's explicit one. A relaunch, a host
	// move, and a delete stop the provider without it and keep its goal. An
	// owner built before the field ignores it.
	PauseGoal bool `json:",omitempty"`
	// Accept names the blockers a stop-if-idle may stop in spite of.
	Accept []string `json:",omitempty"`
}

// processQuestionRequest is a question-only private operation. The opaque ID
// selects the host's pending token; client selections never become argv or logs.
type processQuestionRequest struct {
	// Local only: route an exact ACP token through the same admission as selections.
	agyToken   *processForegroundRequest
	Action     string `json:",omitempty"`
	Binding    processhost.Binding
	QuestionID string
	Selections map[int]agentquestion.Selection
}

// isList reports a request that only reads the pending questions.
func (r processQuestionRequest) isList() bool {
	return r.Action == "" && r.QuestionID == ""
}

// Preserve the exact provider input bytes across JSON transport. RawMessage
// encoding compacts whitespace, which would invalidate the host's exact token.
type processForegroundToken struct {
	processhost.Request
	Input []byte
}

func (t processForegroundToken) request() processhost.Request {
	r := t.Request
	r.Input = t.Input
	return r
}

type processForegroundResult struct {
	Accepted      bool
	InvalidAnswer bool
	// UnreadableSaved marks a refused question list that still carries the
	// questions read without a damaged saved file. An older client reads the
	// refusal as stale.
	UnreadableSaved     bool                            `json:",omitempty"`
	Questions           []ExactProcessQuestion          `json:",omitempty"`
	QuestionReceipt     *processquestions.AnswerReceipt `json:",omitempty"`
	Stale, Busy, Closed bool
	// Unjudged stands beside Stale when the check behind it could not be made:
	// nothing was written and the same request may come again. An older client
	// reads the refusal as stale.
	Unjudged bool `json:",omitempty"`
	// Unsupported names an action this owner does not implement. A client
	// built before it reads the refusal as stale.
	Unsupported  bool                          `json:",omitempty"`
	Observation  *processHostObservation       `json:",omitempty"`
	Receipt      *codexProcessReceipt          `json:",omitempty"`
	UserDelivery *processhost.UserTurnDelivery `json:",omitempty"`
	// Join is set only when a Claude operator input entered an already
	// running turn; Accepted keeps its meaning. BusyReason names a bounded
	// refusal (joined limit, pending answer) without changing Busy.
	Join          *processTurnJoin `json:",omitempty"`
	DeleteRefusal string           `json:",omitempty"`
	BusyReason    string           `json:",omitempty"`
	// NotIdle stands beside Busy when a stop-if-idle stopped nothing.
	NotIdle *processhost.IdleReport `json:",omitempty"`
	// Events answers an events read, which only a client that saw the
	// owner's Reads sends.
	Events *runtimeservice.ProcessHostEvents `json:",omitempty"`
}

// Control protocol v1. An owner reports these in its observation; an answer
// without Protocol comes from an owner built before the protocol had a version
// and is read as protocol 0.
const (
	processHostProtocol = runtimeservice.ProcessHostProtocol
	// processHostOwnerForeground is the owner mode of a host whose lifetime is
	// its foreground creator, resumer, or relauncher.
	processHostOwnerForeground = "foreground"
	processHostOwnerDetached   = "detached"
)

// errProcessHostUnsupportedAction refuses an action the owner does not
// implement, so a newer client is not told its authority went stale.
var errProcessHostUnsupportedAction = errors.New("process-host-unsupported-action")

// The foreground actions each provider host implements, sorted. The same list
// is reported in observation and decides the unsupported-action refusal.
var (
	claudeForegroundActions = []string{"delete-stop", "interrupt", "respond", "stop", processStopIfIdle, "turn"}
	codexForegroundActions  = []string{"approval", "delete-stop", "interrupt", "message", "peer-message", "question", "stop", processStopIfIdle, "turn", "user-deliver", "user-steer", "validate"}
)

func processForegroundSupported(actions []string, action string) error {
	if !slices.Contains(actions, action) {
		return errProcessHostUnsupportedAction
	}
	return nil
}

var processRevisionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// processHostRevision is the owner's own build revision: a 40-hex vcs.revision
// or empty when the binary was built without one.
var processHostRevision = sync.OnceValue(func() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && processRevisionPattern.MatchString(setting.Value) {
			return setting.Value
		}
	}
	return ""
})

// processTurnJoin names the running turn an accepted input joined.
type processTurnJoin struct {
	Turn, Origin string
}

// Named Claude refusals that keep Busy and add an operator-visible reason.
const (
	processBusyJoinLimit        = "joined-input-limit"
	processBusyControlPending   = "control-pending"
	processBusyJoinUnsupported  = "join-unsupported"
	processBusyTurnNotOpen      = "turn-not-open"
	processBusyMessageHandoff   = "message-handoff-pending"
	processBusyHandoffExpired   = "message-handoff-expired"
	processBusyInterruptPending = "interrupt-pending"
	processBusyEventLimit       = "event-limit"
	processBusyGoingToSleep     = "going-to-sleep"
)

var processBusyReasons = []struct {
	err    error
	reason string
}{
	{processhost.ErrClaudeJoinLimit, processBusyJoinLimit},
	{processhost.ErrClaudeControlPending, processBusyControlPending},
	{processhost.ErrClaudeJoinUnsupported, processBusyJoinUnsupported},
	{processhost.ErrClaudeTurnNotOpen, processBusyTurnNotOpen},
	{processhost.ErrClaudeMessageHandoff, processBusyMessageHandoff},
	{processhost.ErrClaudeMessageHandoffExpired, processBusyHandoffExpired},
	{processhost.ErrClaudeInterruptPending, processBusyInterruptPending},
	{processhost.ErrClaudeEventLimit, processBusyEventLimit},
	{processhost.ErrClaudeGoingToSleep, processBusyGoingToSleep},
}

func processBusyReason(err error) string {
	for _, known := range processBusyReasons {
		if errors.Is(err, known.err) {
			return known.reason
		}
	}
	return ""
}

func controlProcessForeground(ctx context.Context, peer coremetadata.ProcessIdentity, request processForegroundRequest, current func(context.Context, processhost.Authority) error, apply func() error) processForegroundResult {
	result := processForegroundResult{Stale: true}
	if !peer.Valid() || int64(peer.OwnerUID) != int64(os.Getuid()) {
		return result
	}
	if ctx.Err() != nil {
		result.Unjudged = true
		return result
	}
	identity, _, err := localipc.Process(peer.PID)
	if err != nil || identity != peer {
		result.Unjudged = err != nil && !errors.Is(err, localipc.ErrProcessAbsent)
		return result
	}
	if err = current(ctx, request.Authority); errors.Is(err, processhost.ErrClaudeGoingToSleep) {
		return processForegroundResult{Busy: true, BusyReason: processBusyReason(err)}
	} else if err != nil {
		result.Unjudged = processhost.Unjudged(err)
		return result
	}
	err = apply()
	var failure *mutations.Failure
	if errors.As(err, &failure) && failure.Code == mutations.CodeAgentProtected {
		return processForegroundResult{DeleteRefusal: err.Error()}
	}
	if errors.Is(err, processhost.ErrInvalidAnswer) {
		return processForegroundResult{InvalidAnswer: true}
	}
	var notIdle *processhost.NotIdleError
	if errors.As(err, &notIdle) {
		return processForegroundResult{Busy: true, NotIdle: &notIdle.Report}
	}
	return processForegroundResult{Accepted: err == nil, Unjudged: errors.Is(err, processhost.ErrNotJudged), Stale: errors.Is(err, processhost.ErrStale), Busy: errors.Is(err, processhost.ErrBusy), Closed: errors.Is(err, processhost.ErrClosed), Unsupported: errors.Is(err, errProcessHostUnsupportedAction)}
}

// applyClaudeForeground records how an accepted operator input entered the
// stream in admission; other actions leave it untouched.
func applyClaudeForeground(ctx context.Context, handle *processhost.Handle, r processForegroundRequest, admission *processhost.TurnAdmission) error {
	if err := processForegroundSupported(claudeForegroundActions, r.Action); err != nil {
		return err
	}
	switch r.Action {
	case "turn":
		value, err := handle.UserInput(ctx, r.Authority, r.Operation, r.Prompt)
		if err == nil && admission != nil {
			*admission = value
		}
		return err
	case "interrupt":
		return handle.Interrupt(ctx, r.Authority, r.Turn)
	case "respond":
		return handle.Respond(ctx, r.Authority, r.Token.request(), r.Response)
	case "stop", "delete-stop":
		return handle.Stop(r.Authority.Binding)
	default:
		return processhost.ErrStale
	}
}

func applyCodexForeground(ctx context.Context, handle *processhost.CodexHandle, r processForegroundRequest) error {
	switch r.Action {
	case "turn":
		return handle.OperatorTurn(ctx, r.Authority, r.Operation, r.Prompt)
	case "interrupt":
		return handle.Interrupt(ctx, r.Authority, r.Turn)
	case "question":
		return handle.RespondQuestion(ctx, r.Authority, r.Token.request(), r.Selections)
	case "approval":
		return handle.RespondApproval(ctx, r.Authority, r.Token.request(), r.Decision)
	case "stop", "delete-stop":
		if r.PauseGoal && r.Action == "stop" {
			handle.PauseGoal(ctx, r.Authority)
		}
		return handle.Stop(r.Authority.Binding)
	default:
		return processhost.ErrStale
	}
}

// Both sides verify exact kernel birth identity. Socket inode replacement and
// PID reuse are refusal, never a reason to rediscover another host or replay.
func callProcessForeground(ctx context.Context, socket string, socketIdentity localipc.SocketIdentity, host coremetadata.ProcessIdentity, request any) (processForegroundResult, error) {
	var result processForegroundResult
	err := localipc.ExchangeOwnedJSON(ctx, socket, socketIdentity, host, request, &result)
	switch {
	case errors.Is(err, localipc.ErrPeerUnread):
		err = processhost.ErrNotJudged
	case errors.Is(err, localipc.ErrSocketReplaced):
		err = processhost.ErrStale
	}
	return result, err
}

// Delete Stop is a separate internal admission action: ordinary Stop keeps its
// existing contract. The host takes the Registry lock only around the bounded
// Stop admission, then releases it before its asynchronous Wait writer runs.
type processDeleteAdmissionKey = mutationruntime.ProcessDeleteAdmissionKey
type processDeleteAdmission = mutationruntime.ProcessDeleteAdmission

func admitProcessDeleteStop(path string, request processForegroundRequest, apply func() error) error {
	return mutationruntime.AdmitProcessDeleteStop(path, request.Action, request.Prompt, request.Authority, apply)
}
