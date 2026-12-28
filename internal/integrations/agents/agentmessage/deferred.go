package agentmessage

import (
	"errors"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
)

// DeferredFor preserves store acceptance order, including timestamp ties.
// Operator-dialog holds belong to the existing release consumer alone.
func (s *Store) DeferredFor(uid, reason string) ([]Record, error) {
	var records []Record
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		for _, record := range state.Records {
			if record.Envelope.Target.AgentUID == uid && record.Delivery.State == coremessage.StateHeld && record.Delivery.Reason == reason {
				records = append(records, record)
			}
		}
		return nil
	})
	return records, err
}

// HoldUnsubmitted holds, in acceptance order, every message accepted for the
// exact route that was never handed to a provider, so the claim standing on
// that retired route delivers it. A message past its deadline expires instead.
// The caller holds the target's dispatch lock or has otherwise proved that no
// sender is submitting these records.
func (s *Store) HoldUnsubmitted(route coremessage.Route, reason string, now time.Time) error {
	if !route.Valid() || reason != "target-awaiting-resume" {
		return coremessage.ErrRetryMismatch
	}
	return s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		changed := false
		for i := range state.Records {
			record := &state.Records[i]
			if record.Envelope.Target != route || record.Delivery.State != coremessage.StateAccepted || record.HandoffObserved || record.Delivery.OutcomeUnknown {
				continue
			}
			event := coremessage.Event{Kind: coremessage.EventHold, MessageRef: record.Envelope.MessageRef, ConversationRef: record.Envelope.ConversationRef, Target: route, Reason: reason, ObservedAt: now}
			if !record.Envelope.Deadline.After(now) {
				event.Kind, event.Reason = coremessage.EventExpire, "deadline-expired"
			}
			next, did := coremessage.Reduce(record.Delivery, record.Envelope, event)
			if did {
				record.Delivery, changed = next, true
			}
		}
		if !changed {
			return nil
		}
		return s.writeLocked(state, nil)
	})
}

// ReleaseDeferred hands what a claim still holds to the ordinary release: in one
// write, every unsubmitted deferred hold on old or next is addressed to next
// and held for reason. Both addresses count because readdressing may have
// stopped part way. skip names a record the claim may have submitted, which
// stays where it is. It reports how many records moved.
func (s *Store) ReleaseDeferred(old, next coremessage.Route, reason, skip string, now time.Time) (int, error) {
	if !old.Valid() || !next.Valid() || old.AgentUID != next.AgentUID || old.PaneUID != next.PaneUID || old.Provider != next.Provider || old.Incarnation != next.Incarnation || reason == "target-awaiting-resume" || reason == "" {
		return 0, coremessage.ErrRetryMismatch
	}
	moved := 0
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		for i := range state.Records {
			record := &state.Records[i]
			if record.Envelope.MessageRef == skip || record.Delivery.State != coremessage.StateHeld || record.Delivery.Reason != "target-awaiting-resume" ||
				record.HandoffObserved || !record.Envelope.Deadline.After(now) || !record.Envelope.Target.Same(old) && !record.Envelope.Target.Same(next) {
				continue
			}
			if record.Envelope.Source.Same(old) {
				record.Envelope.Source = next
			}
			record.Envelope.Target, record.Delivery.Reason = next, reason
			moved++
		}
		if moved == 0 {
			return nil
		}
		return s.writeLocked(state, nil)
	})
	if err != nil {
		return 0, err
	}
	return moved, nil
}

// Unsettled counts the messages for an Agent that may still be handed to it:
// accepted or held, and not past their deadline.
func (s *Store) Unsettled(uid string, now time.Time) (int, error) {
	return s.countUnsettled(now, func(envelope coremessage.Envelope) bool { return envelope.Target.AgentUID == uid })
}

// KeepsAwake counts the messages that would be lost if the given generation of
// an Agent went to sleep: those for the Agent, as Unsettled counts them, and
// those this generation sent, which are delivered only while it still runs. A
// message an earlier generation sent gains nothing from this one. Every message
// has a deadline, so none counts for ever.
func (s *Store) KeepsAwake(uid, pane, generation string, now time.Time) (int, error) {
	return s.countUnsettled(now, func(envelope coremessage.Envelope) bool {
		source := envelope.Source
		return envelope.Target.AgentUID == uid ||
			source.AgentUID == uid && source.PaneUID == pane && source.ActivationGeneration == generation
	})
}

func (s *Store) countUnsettled(now time.Time, counts func(coremessage.Envelope) bool) (int, error) {
	count := 0
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		for _, record := range state.Records {
			if counts(record.Envelope) && !record.Delivery.State.Terminal() && record.Envelope.Deadline.After(now) {
				count++
			}
		}
		return nil
	})
	return count, err
}

// ReaddressDeferred is the sole narrow exception to immutable target routes.
// The caller proves the retired binding and same provider conversation against
// its claimed resume result before calling. Only unsubmitted deferred holds can
// move, and only generation changes; every other envelope byte stays fixed. An
// Agent's own notice names that retired route as its source too, so the source
// moves with the target.
func (s *Store) ReaddressDeferred(ref string, old, next coremessage.Route, reason string, now time.Time) (Record, error) {
	var result Record
	if !old.Valid() || !next.Valid() || old.AgentUID != next.AgentUID || old.PaneUID != next.PaneUID || old.Provider != next.Provider || old.Incarnation != next.Incarnation || reason != "target-awaiting-resume" {
		return result, coremessage.ErrRetryMismatch
	}
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		for i := range state.Records {
			record := &state.Records[i]
			if record.Envelope.MessageRef != ref {
				continue
			}
			if !record.Envelope.Target.Same(old) || record.Delivery.State != coremessage.StateHeld || record.Delivery.Reason != reason || record.HandoffObserved {
				return coremessage.ErrRetryMismatch
			}
			if !record.Envelope.Deadline.After(now) {
				return errors.New("deferred message deadline expired")
			}
			if record.Envelope.Source.Same(old) {
				record.Envelope.Source = next
			}
			record.Envelope.Target = next
			result = *record
			return s.writeLocked(state, nil)
		}
		return ErrNotFound
	})
	return result, err
}
