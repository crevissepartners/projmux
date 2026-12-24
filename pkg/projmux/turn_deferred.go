package projmux

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
	runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// startDeferredTurn hands a first input to the claimant of a waiting claim,
// through the record the CLI's `agent turn start` writes. The caller holds the
// claim guard; release drops it. The claim itself is never changed here.
func (c *Client) startDeferredTurn(ctx context.Context, req core.TurnRequest, a metadata.Agent, claim runtime.DeferredClaimRecord, release func()) (core.TurnResult, error) {
	out := core.TurnResult{AgentUID: a.Metadata.UID, PaneUID: a.Status.PaneRef, Mode: "start", Process: true}
	registryPath := store.PathFor(c.paths.StateDir)
	load := store.NewStore(registryPath).LoadReadOnly
	reg, err := load()
	if err != nil {
		return out, turnRefusal(err, out)
	}
	pane, ambiguous := runtime.ProcessAgentPane(reg, a.Metadata.UID)
	if req.Binding != (core.ProcessBinding{}) || req.Generation != "" {
		var binding core.ProcessBinding
		if !ambiguous && pane != nil && pane.Status.ProcessSession != nil {
			if err = unregisterCopy(pane.Status.ProcessSession.Binding, &binding); err != nil {
				return out, err
			}
		}
		if (req.Binding != (core.ProcessBinding{}) && binding != req.Binding) || (req.Generation != "" && binding.Generation != req.Generation) {
			return out, turnRefusal(processhost.ErrStale, out)
		}
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	if strings.TrimSpace(req.Text) == "" || req.Via != "" {
		return out, turnRefusal(&runtime.TurnFailure{Code: "turn-invalid-input", Cause: errors.New("agent turn start requires text and takes no via")}, out)
	}
	input, err := runtime.DeferredUserAdmission{
		RegistryPath: registryPath,
		Load:         load,
		Now:          time.Now,
		// The last step before the record: a caller that left by now leaves none.
		NewOperation: func() (string, error) {
			if cancel := ctx.Err(); cancel != nil {
				return "", cancel
			}
			return store.NewOperationID()
		},
		HeldPeer: func(claim runtime.DeferredClaimRecord) error {
			err := agentmessages.RefuseHeldDeferredPeer(c.paths.StateDir, claim, time.Now())
			// The lookup can outlast the caller. Record nothing for a caller
			// that already left.
			if cancel := ctx.Err(); cancel != nil {
				return cancel
			}
			return err
		},
	}.Accept(a.Metadata.UID, req.Text, claim)
	release()
	if err != nil {
		// A failed write can still have published the record: settle it from
		// what is on disk, as for any other wait that ends.
		if input != nil {
			if current, readErr := runtime.ReadDeferredInput(registryPath, a.Metadata.UID); readErr != nil || (current != nil && current.Operation == input.Operation) {
				return c.recoverDeferredWrite(ctx, out, input, err)
			}
		}
		if cancel := ctx.Err(); cancel != nil && errors.Is(err, cancel) {
			return out, cancel
		}
		code := ""
		switch {
		case errors.Is(err, runtime.ErrDeferredInputTarget), errors.Is(err, runtime.ErrDeferredInputOwner):
			code = string(CodeTurnDeferredNotWaiting)
		case errors.Is(err, runtime.ErrDeferredInputBound), errors.Is(err, runtime.ErrDeferredStateBound):
			code = runtime.ProcessTurnInputTooLarge
		}
		if code != "" {
			err = &runtime.TurnFailure{Code: code, Cause: err}
		}
		return out, turnRefusal(err, out)
	}
	return c.awaitDeferredTurn(ctx, out, input)
}

// awaitDeferredTurn waits for the claimant until the input's own deadline or
// the caller's context, whichever ends first, and answers from the record.
func (c *Client) awaitDeferredTurn(ctx context.Context, out core.TurnResult, input *runtime.DeferredUserInput) (core.TurnResult, error) {
	registryPath := store.PathFor(c.paths.StateDir)
	uncertain := func(reason string) (core.TurnResult, error) {
		out.OutcomeUnknown = true
		return out, &Refusal{Code: CodeTurnTransportUncertain, AgentUID: out.AgentUID, message: fmt.Sprintf("first user input %s (outcomeUnknown=true); inspect Agent before retrying", reason)}
	}
	waiting, cancel := context.WithDeadline(ctx, input.Deadline)
	defer cancel()
	current, ended, err := runtime.AwaitDeferredInput(waiting, registryPath, input)
	if err != nil {
		return uncertain("acknowledgement unreadable: " + err.Error())
	}
	cancelled := ""
	if ended {
		cancelled = "deadline-expired"
		if errors.Is(ctx.Err(), context.Canceled) {
			cancelled = "caller-cancelled"
		}
		// The claimant can settle first, so the record decides, not the cancel.
		cancelErr := runtime.CancelDeferredInput(registryPath, input, cancelled)
		current, err = runtime.ReadDeferredInput(registryPath, input.Binding.AgentUID)
		if err != nil || current == nil || current.Operation != input.Operation || current.Phase != "settled" {
			return uncertain(fmt.Sprintf("cancellation unconfirmed: %v", errors.Join(cancelErr, err)))
		}
	}
	switch {
	case current.Success:
		out.Accepted, out.Operation = true, current.Turn
		out.Generation = c.deferredGeneration(input.Binding.AgentUID, current.Turn)
		return out, nil
	case current.Unknown:
		return uncertain(current.Reason)
	case cancelled != "" && current.Reason == cancelled && ctx.Err() != nil:
		return out, ctx.Err()
	}
	return out, &Refusal{Code: CodeTurnDeferredNotDelivered, AgentUID: out.AgentUID, message: fmt.Sprintf("first user input %s (outcomeUnknown=false); inspect Agent before retrying", current.Reason)}
}

// recoverDeferredWrite ends an input whose record was published by a write
// that then failed. An accepted or unknown outcome stands; an input proven not
// delivered is reported with the write failure as its cause, never as the
// caller's cancellation.
func (c *Client) recoverDeferredWrite(ctx context.Context, out core.TurnResult, input *runtime.DeferredUserInput, failure error) (core.TurnResult, error) {
	ended, cancel := context.WithCancel(ctx)
	cancel()
	result, err := c.awaitDeferredTurn(ended, out, input)
	if err == nil || result.OutcomeUnknown || ctx.Err() != nil {
		return result, err
	}
	return result, &Refusal{Code: CodeTurnDeferredNotDelivered, AgentUID: result.AgentUID, message: fmt.Sprintf("first user input record failed: %v (outcomeUnknown=false); inspect Agent before retrying", failure), cause: failure}
}

// deferredGeneration returns the generation the claimant reserved for the
// accepted turn, or "" when the Registry no longer proves the pair. The input
// stays accepted either way.
func (c *Client) deferredGeneration(uid, turn string) string {
	reg, err := store.NewStore(store.PathFor(c.paths.StateDir)).LoadReadOnly()
	if err != nil {
		return ""
	}
	pane, ambiguous := runtime.ProcessAgentPane(reg, uid)
	if ambiguous || pane == nil || pane.Status.ProcessSession == nil || pane.Status.ProcessSession.Binding.OperationID+"-resume" != turn {
		return ""
	}
	return pane.Status.ProcessSession.Binding.Generation
}
