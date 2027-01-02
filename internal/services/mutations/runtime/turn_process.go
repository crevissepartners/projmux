package runtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/crevissepartners/projmux/internal/aiprovider"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agentcontrol"
	claude "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"io"
	"strings"
	"time"
)

type ProcessTurnJoin struct{ Turn, Origin string }
type ProcessTurnResponse struct {
	Accepted, Stale, Busy, Closed, Unsupported bool
	DeleteRefusal, BusyReason                  string
	UserDelivery                               *processhost.UserTurnDelivery
	Receipt                                    json.RawMessage
	Join                                       *ProcessTurnJoin
}
type processTurnRequest struct {
	Authority                       processhost.Authority
	Action, Operation, Prompt, Turn string
}
type processTurnEnvelope struct{ Foreground *processTurnRequest }

// CallProcessTurn writes at most one turn frame to the exact owned host. It
// neither starts a child-free claim nor retries uncertain transport outcomes.
// An interrupt, and an input that joins an Antigravity turn, name the turn the
// owner reports running, read just before. A deliver names no turn when that
// Antigravity owner reports that it runs none.
func CallProcessTurn(ctx context.Context, registryPath string, load func() (metadata.Registry, error), reg metadata.Registry, a metadata.Agent, req TurnRequest) (TurnResult, error) {
	out := TurnResult{AgentUID: a.Metadata.UID, PaneUID: a.Status.PaneRef, Process: true, Mode: req.Action}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	pane, ok := processTurnPane(reg, a)
	if !ok {
		return out, processhost.ErrStale
	}
	session := pane.Status.ProcessSession
	b := session.Binding
	out.Generation, out.ThreadID = b.Generation, session.ThreadID
	activation, provider, ok := processTurnActivation(reg, a, b)
	if !ok {
		return out, processhost.ErrStale
	}
	name := "/host.sock"
	if provider == "codex" {
		name = "/codex-host.sock"
	} else if aiprovider.IsACP(provider) {
		name = "/agy-host.sock"
	}
	socket := claude.ActivationLeaseDir(registryPath, pane.Metadata.UID, b.Generation) + name
	identity, err := localipc.InspectOwnedSocket(socket)
	if err != nil {
		return out, fmt.Errorf("process-host-unavailable: %w", err)
	}
	var nonce [processTurnOperationBytes]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return out, err
	}
	out.Operation = processTurnOperationPrefix + hex.EncodeToString(nonce[:])
	request := newProcessTurnEnvelope(b, processTurnSession(provider, session), session.TurnID, processTurnAction(req.Action), out.Operation, req.Text)
	var media io.Reader
	if len(req.Images) > 0 {
		if provider != "antigravity" || !ImageTurnAction(request.Foreground.Action) {
			return out, turnFailure("turn-provider-unsupported", errImageRoute)
		}
		media, err = imageRequest(request, req.Images)
		if err != nil {
			return out, err
		}
		if err = checkImageOwner(ctx, socket, identity, activation.HostProcess, request.Foreground.Authority.Binding); err != nil {
			return out, err
		}
	}
	latest, err := load()
	if err != nil {
		return out, err
	}
	current, currentProvider, ok := latest.CurrentProcessActivation(b)
	if !ok || currentProvider != provider || current != activation {
		return out, processhost.ErrStale
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if req.Action == "interrupt" || provider == "antigravity" && (req.Action == "steer" || req.Action == "deliver") {
		turn, idle := runningProcessTurn(ctx, socket, identity, activation.HostProcess, request.Foreground.Authority.Binding)
		if err = ctx.Err(); err != nil {
			return out, err
		}
		if (turn != "" || idle && req.Action == "deliver") && turn != request.Foreground.Turn {
			request.Foreground.Turn = turn
			// The frame changed, so it is judged and built again before the write.
			if media != nil {
				media, err = imageRequest(request, req.Images)
			} else {
				err = processTurnFrameFits(request)
			}
			if err != nil {
				return out, err
			}
		}
	}
	var response ProcessTurnResponse
	if media != nil {
		err = localipc.ExchangeOwnedStream(ctx, socket, identity, activation.HostProcess, media, &response)
	} else {
		err = localipc.ExchangeOwnedJSON(ctx, socket, identity, activation.HostProcess, request, &response)
	}
	if errors.Is(err, localipc.ErrSocketReplaced) {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		return out, fmt.Errorf("process-host-unavailable: %w", processhost.ErrStale)
	}
	if err != nil {
		out.OutcomeUnknown = true
		return out, fmt.Errorf("process-host-unavailable: %w", err)
	}
	out, err = ProjectProcessTurn(out, req, response, session, request.Foreground.Turn)
	// The command and the SDK print this refusal, so its next step is made here.
	if req.Action == "steer" && errors.Is(err, processhost.ErrBusy) {
		err = fmt.Errorf("%w; next: `projmux agent turn start uid:%s -- <text>`", err, a.Metadata.UID)
	}
	return out, err
}

// processTurnReadLimit bounds the owner read before a turn frame, so that an
// owner that does not answer it still leaves time for the frame itself.
const processTurnReadLimit = 2 * time.Second

// runningProcessTurn asks the exact owner which turn runs now. The owner
// records a turn in the Registry some time after it starts, so until then the
// Registry names no turn or the one before, and it can name a turn that ended.
// idle means the owner answered that it runs no turn. Neither a turn nor idle
// means the owner predates the fields or did not answer: the caller keeps the
// recorded turn, and the owner still refuses any turn but its own.
func runningProcessTurn(ctx context.Context, socket string, identity localipc.SocketIdentity, host metadata.ProcessIdentity, b processhost.Binding) (turn string, idle bool) {
	ctx, cancel := context.WithTimeout(ctx, processTurnReadLimit)
	defer cancel()
	var reply struct {
		Accepted    bool
		Observation struct {
			Binding  processhost.Binding
			Protocol int
			Turn     bool
			TurnID   string
		}
	}
	if err := localipc.ReadOwnedJSON(ctx, socket, identity, host, struct{ Observe processhost.Binding }{b}, &reply); err != nil || !reply.Accepted || reply.Observation.Binding != b {
		return "", false
	}
	view := reply.Observation
	return view.TurnID, view.Protocol >= 1 && !view.Turn && view.TurnID == ""
}

// ProjectProcessTurn reads the owner's response to a frame that named the turn
// named, empty when it named none.
func ProjectProcessTurn(out TurnResult, req TurnRequest, response ProcessTurnResponse, session *metadata.ProcessSessionRecord, named string) (TurnResult, error) {
	if err := ProcessTurnAcceptance(response); err != nil {
		// An all-false response can follow a provider write whose reply was lost.
		// Closed also does not witness whether admission preceded provider exit.
		// Only explicit protected/stale/busy/unsupported refusals prove effect0.
		out.OutcomeUnknown = response.DeleteRefusal == "" && !response.Stale && !response.Busy && !response.Unsupported
		return out, err
	}
	out.Accepted = true
	if req.Action == "deliver" || req.Action == "steer" {
		r := response.UserDelivery
		if r == nil || response.Stale || response.Busy || response.Closed || len(response.Receipt) > 0 && string(response.Receipt) != "null" || (r.Mode != processhost.UserTurnStart && r.Mode != processhost.UserTurnSteer) || out.Operation == "" || r.Operation != out.Operation || strings.TrimSpace(r.TurnID) == "" || strings.TrimSpace(r.TurnID) != r.TurnID || req.Action == "steer" && r.Mode != processhost.UserTurnSteer {
			out.OutcomeUnknown = true
			return out, processhost.ErrStale
		}
		acceptance := "provider"
		if aiprovider.IsACP(session.Provider) {
			expected := named
			if expected == "" {
				expected = out.Operation
			}
			if !r.WriteAttempted || r.TurnID != expected || (named == "") != (r.Mode == processhost.UserTurnStart) || response.Join != nil {
				out.OutcomeUnknown = true
				return out, processhost.ErrStale
			}
			out.ThreadID = session.SessionID
			acceptance = "host"
		}
		out.Mode, out.TurnID = string(r.Mode), r.TurnID
		if r.Mode == processhost.UserTurnSteer {
			out.Acceptance, out.Delivery = acceptance, "unconfirmed"
		}
	} else {
		out.TurnID = out.Operation
	}
	if response.Join != nil {
		out.RunningTurn, out.Origin = response.Join.Turn, response.Join.Origin
		out.Delivery = "joined"
	}
	out.Response = agentResponse(out)
	return out, nil
}
func ProcessTurnAcceptance(result ProcessTurnResponse) error {
	switch {
	case result.DeleteRefusal != "":
		return turnFailure("agent-protected", errors.New(result.DeleteRefusal))
	case result.Accepted:
		return nil
	case result.Busy:
		var advice string
		switch result.BusyReason {
		case "joined-input-limit":
			advice = fmt.Sprintf("the running turn already holds %d joined inputs or %d bytes; wait for its result", processhost.ClaudeJoinedInputs, processhost.ClaudeJoinedInputBytes)
		case "control-pending":
			advice = "answer the pending permission or question first"
		case "join-unsupported":
			advice = "a turn is running and this input path cannot join it; wait for its result"
		case "turn-not-open":
			advice = "the admitted turn has not started yet; retry shortly"
		case "message-handoff-pending":
			advice = "a peer message is being handed to the agent; retry shortly"
		case "message-handoff-expired":
			advice = "a peer message handoff never reported its outcome; input waits for the turn's result or the agent's exit"
		case "interrupt-pending":
			advice = "the running turn is being interrupted; wait for its result"
		case "going-to-sleep":
			advice = "the agent is going to sleep; retry shortly and it wakes for the input"
		case "event-limit":
			advice = "the running turn holds its event limit; wait for its result"
		default:
			return processhost.ErrBusy
		}
		return fmt.Errorf("%w: %s: %s", processhost.ErrBusy, result.BusyReason, advice)
	case result.Closed:
		return processhost.ErrClosed
	case result.Unsupported:
		return fmt.Errorf("%w: the agent's process owner does not implement this action; relaunch the agent to run a current owner", ErrProcessStopUnsupported)
	default:
		return processhost.ErrStale
	}
}

func agentResponse(out TurnResult) agentcontrol.Response {
	return agentcontrol.Response{OK: out.Accepted, ThreadID: out.ThreadID, TurnID: out.TurnID, Acceptance: out.Acceptance, Delivery: out.Delivery}
}
