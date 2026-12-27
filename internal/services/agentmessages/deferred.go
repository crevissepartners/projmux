package agentmessages

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"os"
	"slices"
	"time"
)

const deferredHoldReason = "target-awaiting-resume"

func deferredCandidate(reg coremetadata.Registry, uid string) bool {
	agent, found := reg.Agent(uid)
	pane, ambiguous := runtime.ProcessAgentPane(reg, uid)
	return !ambiguous && found && pane != nil && pane.Status.ProcessSession != nil && pane.Status.ProcessSession.ResumeState == coremetadata.ProcessResumable && agent.Status.Phase == coremetadata.PhaseOffline && pane.Status.Activation.IsZero() && pane.Status.ProcessSession.Binding.AgentUID == uid && (agent.Status.PaneRef == "" || agent.Status.PaneRef == pane.Metadata.UID)
}

// A retired route identifies the recorded conversation, never live authority.
// It can only enter the deferred store behind an exact live claim.
func deferredMessageRoute(record runtime.DeferredClaimRecord) coremessage.Route {
	material := "codex-session"
	if record.Provider == "claude" {
		material = "claude-session\x00" + record.Session
	}
	digest := sha256.Sum256([]byte(material))
	return coremessage.Route{AgentUID: record.Agent, PaneUID: record.Binding.PaneUID, ActivationGeneration: record.Binding.Generation, Provider: record.Provider, Incarnation: fmt.Sprintf("route-%x", digest[:18])}
}

func deferredClaimMatches(record runtime.DeferredClaimRecord, registry coremetadata.Registry, uid string) bool {
	return runtime.DeferredClaimMatches(record, registry, uid)
}

// settledForSleep answers, under the dispatch lock, for a record that must not
// be pushed: one its target's claim already took over while the sender waited,
// or one whose target went to sleep behind a claim on the route it names. The
// claim delivers a record it holds.
func (s Service) settledForSleep(ctx context.Context, r messagestore.Record, uid string) (messagestore.Record, bool, error) {
	current, found, err := s.Store.Get(r.Envelope.MessageRef)
	if err != nil || !found {
		return r, false, err
	}
	if current.Delivery.State != coremessage.StateAccepted {
		return current, true, nil
	}
	path := runtime.DeferredClaimPath(s.RegistryPath, uid)
	if path == "" || s.LoadRegistry == nil {
		return r, false, nil
	}
	registry, err := s.LoadRegistry()
	if err != nil || !deferredCandidate(registry, uid) {
		return r, false, err
	}
	unlock, err := runtime.LockDeferredClaimContext(ctx, path)
	if err != nil {
		return r, false, err
	}
	defer unlock()
	claim, err := runtime.ReadDeferredClaim(path)
	if err != nil || claim.StopRequested || !runtime.DeferredClaimLive(claim) || !deferredClaimMatches(claim, registry, uid) || deferredMessageRoute(claim) != r.Envelope.Target {
		return r, false, err
	}
	held, _, err := s.Store.Apply(r.Envelope.MessageRef, s.event(r, coremessage.EventHold, deferredHoldReason, false))
	if err != nil {
		return r, false, fmt.Errorf("hold message for the sleeping target: %w", err)
	}
	return held, true, nil
}

// applyUnlessMoved ends a record only while it is still the one that was
// judged. A sleeping owner holds the target's dispatch lock while its records
// move to the waiting claim: a busy lock leaves the record to a later read.
func (s Service) applyUnlessMoved(read messagestore.Record, event coremessage.Event) (messagestore.Record, bool, error) {
	if locker, ok := s.Store.(interface {
		LockTargetDispatch(string, time.Duration) (func(), error)
	}); ok {
		unlock, err := locker.LockTargetDispatch(read.Envelope.Target.AgentUID, time.Millisecond)
		if errors.Is(err, messagestore.ErrBusy) {
			return read, false, nil
		}
		if err != nil {
			return read, false, err
		}
		defer unlock()
	}
	return s.applyUnchanged(read, event)
}

// applyUnchanged applies an event only while the record is still the one that
// was read.
func (s Service) applyUnchanged(read messagestore.Record, event coremessage.Event) (messagestore.Record, bool, error) {
	if unchanged, ok := s.Store.(interface {
		ApplyUnchanged(messagestore.Record, coremessage.Event) (messagestore.Record, bool, error)
	}); ok {
		return unchanged.ApplyUnchanged(read, event)
	}
	return s.Store.Apply(read.Envelope.MessageRef, event)
}

// runsOutsideProvider reports that this sender does not run below the provider
// of the Agent. One below it, as an exit hook is, would wait for a stop that
// ends only when the provider is killed. Ancestors that cannot all be read
// decide for refusing.
func runsOutsideProvider(registry coremetadata.Registry, uid string) bool {
	pane, ambiguous := runtime.ProcessAgentPane(registry, uid)
	if ambiguous || pane == nil {
		return false
	}
	activation := pane.Status.Activation.Process
	if activation == nil {
		return true
	}
	chain, ended, err := localipc.ProcessAncestryEnded(os.Getpid())
	return err == nil && ended && !slices.Contains(chain, activation.Child)
}

// passDispatch waits for the dispatch lock of a headless Claude or Codex target
// and frees it at once. It reports false for any other target, for one whose lock
// was never taken and when the lock could not be had, which keeps the refusal
// the caller already has.
func (s Service) passDispatch(ctx context.Context, registry coremetadata.Registry, target coremetadata.Agent) bool {
	pane, ambiguous := runtime.ProcessAgentPane(registry, target.Metadata.UID)
	if ambiguous || pane == nil || pane.Status.ProcessSession == nil || (target.Spec.Provider != "claude" && target.Spec.Provider != "codex") {
		return false
	}
	locker, ok := s.Store.(interface {
		HasTargetDispatch(string) bool
		LockTargetDispatchContext(context.Context, string, time.Duration) (func(), error)
	})
	if !ok || !locker.HasTargetDispatch(target.Metadata.UID) {
		return false
	}
	unlock, err := locker.LockTargetDispatchContext(ctx, target.Metadata.UID, 30*time.Second)
	if err != nil {
		return false
	}
	unlock()
	return true
}

// handled=false preserves the original route refusal bytes and exit when no
// eligible live claim exists. The guard excludes close and resume reservation
// until both acceptance and hold have been committed. A zero sourceRoute asks
// for an Agent's own notice: the sender is the sleeping target itself and
// speaks with the retired route the live claim records.
func (s Service) SendDeferred(ctx context.Context, registry coremetadata.Registry, source, target coremetadata.Agent, sourceRoute coremetadata.AgentRouteRef, ref, reply, payload string, ttl time.Duration, report func(Receipt, int) error, accepted func(coremetadata.Registry, coremetadata.Agent, coremetadata.AgentRouteRef)) (bool, error) {
	own := sourceRoute.AgentUID == ""
	if own && (source.Metadata.UID != target.Metadata.UID || reply != "") {
		return false, nil
	}
	if !deferredCandidate(registry, target.Metadata.UID) {
		return false, nil
	}
	path := runtime.DeferredClaimPath(s.RegistryPath, target.Metadata.UID)
	if path == "" {
		return false, nil
	}
	unlock, err := runtime.LockDeferredClaimContext(ctx, path)
	if err != nil {
		return true, err
	}
	defer unlock()
	claim, err := runtime.ReadDeferredClaim(path)
	if err != nil {
		return true, err
	}
	if claim.StopRequested || !runtime.DeferredClaimLive(claim) {
		return false, nil
	}
	registry, err = s.LoadRegistry()
	if err != nil {
		return true, err
	}
	if !deferredCandidate(registry, target.Metadata.UID) || !deferredClaimMatches(claim, registry, target.Metadata.UID) {
		return false, nil
	}
	if ref == "" {
		ref = s.NewRef("message")
	}
	now := s.clock()
	from := PublicRoute(sourceRoute)
	if own {
		from = deferredMessageRoute(claim)
	}
	envelope := coremessage.Envelope{Version: coremessage.Version, MessageRef: ref, ConversationRef: conversationRefFor(ref), ReplyTo: reply, Source: from, Target: deferredMessageRoute(claim), Authority: coremessage.PeerAuthority(), Payload: payload, AcceptedAt: now, Deadline: now.Add(ttl)}
	if reply != "" {
		original, found, e := s.Store.Get(reply)
		if e != nil {
			return true, e
		}
		if !found {
			return true, messagestore.ErrNotFound
		}
		envelope.ConversationRef = original.Envelope.ConversationRef
		if sourceRoute.AcceptsIncarnation(original.Envelope.Target.Incarnation) {
			envelope.Source.Incarnation = original.Envelope.Target.Incarnation
		}
		if envelope.Deadline.After(original.Envelope.Deadline) {
			envelope.Deadline = original.Envelope.Deadline
		}
		if e = coremessage.ValidateReply(original.Envelope, envelope); e != nil {
			return true, e
		}
	}
	// A receipt replay never dispatches or extends its original lifetime.
	if existing, found, e := s.Store.Get(ref); e != nil {
		return true, e
	} else if found {
		if existing.Envelope.Target.AgentUID == envelope.Target.AgentUID && existing.Envelope.Target.Provider == envelope.Target.Provider && existing.Envelope.Target.Incarnation == envelope.Target.Incarnation {
			envelope.Target = existing.Envelope.Target
			if own && existing.Envelope.Source.AgentUID == envelope.Source.AgentUID && existing.Envelope.Source.Incarnation == envelope.Source.Incarnation {
				envelope.Source = existing.Envelope.Source
			}
		}
	}
	if err = envelope.Validate(); err != nil {
		return true, err
	}
	if err := ctx.Err(); err != nil {
		return true, err
	}
	adapter := "codex-inbox"
	if target.Spec.Provider == "claude" {
		adapter = "claude-coordination"
	}
	var record messagestore.Record
	var created bool
	if source.Spec.Provider == "claude" && reply != "" {
		explicit, ok := s.Claude.(interface {
			ExplicitReply(context.Context, string, coremetadata.AgentRouteRef, coremessage.Envelope) (string, bool, error)
		})
		if !ok {
			return true, fmt.Errorf("agent message send: exact explicit reply adapter is unavailable")
		}
		var replyRef string
		replyRef, created, err = explicit.ExplicitReply(ctx, s.RegistryPath, sourceRoute, envelope)
		if err == nil {
			record, err = s.acceptedReceipt(envelope, replyRef, "explicit-reply-receipt-unavailable")
		}
	} else {
		store, ok := s.Store.(interface {
			PutDeferred(coremessage.Envelope, string) (messagestore.Record, bool, error)
		})
		if !ok {
			return true, fmt.Errorf("process-host-unavailable: deferred acceptance store unavailable")
		}
		record, created, err = store.PutDeferred(envelope, adapter)
	}
	if err != nil {
		var uncertain *ReplyUncertainError
		if errors.As(err, &uncertain) {
			return true, partialUnknown(envelope, "explicit-reply-outcome-unknown", err)
		}
		return true, err
	}
	if created {
		held, _, applyErr := s.Store.Apply(ref, s.event(record, coremessage.EventHold, deferredHoldReason, false))
		if applyErr != nil {
			// PutDeferred already committed this exact receipt atomically. Preserve
			// its generated ref for SDK recovery without adding CLI output or replay.
			return true, &PartialError{Receipt: ReceiptFor(record), Err: applyErr}
		}
		record = held
	}
	// CLI lineage diagnostics run through its accepted callback.
	if accepted != nil {
		accepted(registry, source, sourceRoute)
	}
	if err = report(ReceiptFor(record), 0); err != nil {
		return true, err
	}
	if agentMessageUndelivered(record.Delivery) {
		return true, fmt.Errorf("agent message send: state=%s reason=%s", record.Delivery.State, record.Delivery.Reason)
	}
	return true, nil
}

// A successful peer or explicit-reply RPC has already accepted the envelope. A later
// read failure cannot erase its generated ref or be treated as pre-acceptance.
func (s Service) acceptedReceipt(envelope coremessage.Envelope, ref, reason string) (messagestore.Record, error) {
	record, found, err := s.Store.Get(ref)
	if err != nil || !found {
		if err == nil {
			err = messagestore.ErrNotFound
		}
		return messagestore.Record{}, partialUnknown(envelope, reason, err)
	}
	return record, nil
}

// RefuseHeldDeferredPeer returns processhost.ErrBusy when a peer message
// already waits for this claim, so a first user input cannot overtake it. The
// message store lock is waited for only up to its bound; a store that stays
// locked is busy too. What a parked claim holds waits for just such an input.
func RefuseHeldDeferredPeer(stateDir string, claim runtime.DeferredClaimRecord, now time.Time) error {
	if claim.Parked {
		return nil
	}
	held, err := messagestore.NewBoundedWaitStore(stateDir).DeferredFor(claim.Agent, deferredHoldReason)
	if errors.Is(err, messagestore.ErrBusy) {
		return fmt.Errorf("deferred message store stayed locked: %w", processhost.ErrBusy)
	}
	if err != nil {
		return err
	}
	for _, record := range held {
		if record.Envelope.Deadline.After(now) && record.Envelope.Target == deferredMessageRoute(claim) {
			return processhost.ErrBusy
		}
	}
	return nil
}
