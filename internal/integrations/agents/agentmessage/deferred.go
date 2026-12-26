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

// Unsettled counts the messages for an Agent that may still be handed to it:
// accepted or held, and not past their deadline.
func (s *Store) Unsettled(uid string, now time.Time) (int, error) {
	count := 0
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		for _, record := range state.Records {
			if record.Envelope.Target.AgentUID == uid && !record.Delivery.State.Terminal() && record.Envelope.Deadline.After(now) {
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
