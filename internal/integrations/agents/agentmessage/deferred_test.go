package agentmessage

import (
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
)

// An Agent's own notice waits with the retired route on both ends; a release
// that moved only the target would leave a source that no longer exists.
func TestDeferredReaddressMovesAnOwnNoticeSource(t *testing.T) {
	s := NewStore(t.TempDir())
	e := storeEnvelope(1)
	e.Source = e.Target
	if _, _, err := s.PutDeferred(e, "codex-inbox"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Apply(e.MessageRef, coremessage.Event{Kind: coremessage.EventHold, MessageRef: e.MessageRef, ConversationRef: e.ConversationRef, Target: e.Target, Reason: "target-awaiting-resume", ObservedAt: e.AcceptedAt}); err != nil {
		t.Fatal(err)
	}
	next := e.Target
	next.ActivationGeneration = "resumed-generation"
	got, err := s.ReaddressDeferred(e.MessageRef, e.Target, next, "target-awaiting-resume", e.AcceptedAt)
	if err != nil {
		t.Fatal(err)
	}
	if got.Envelope.Source != next || got.Envelope.Target != next {
		t.Fatalf("routes: %+v %+v", got.Envelope.Source, got.Envelope.Target)
	}
}

func TestDeferredReaddressIsNarrowAndAcceptanceOrdered(t *testing.T) {
	s := NewStore(t.TempDir())
	now := time.Now().UTC()
	var envelopes []coremessage.Envelope
	for i := range 3 {
		e := storeEnvelope(i)
		e.AcceptedAt = now
		e.Deadline = now.Add(time.Minute)
		envelopes = append(envelopes, e)
		if _, _, err := s.PutAccepted(e, "codex-inbox"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Apply(e.MessageRef, coremessage.Event{Kind: coremessage.EventHold, MessageRef: e.MessageRef, ConversationRef: e.ConversationRef, Target: e.Target, Reason: "target-awaiting-resume", ObservedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	held, err := s.DeferredFor(envelopes[0].Target.AgentUID, "target-awaiting-resume")
	if err != nil || len(held) != 3 {
		t.Fatal("held", err, len(held))
	}
	for i, r := range held {
		if r.Envelope.MessageRef != envelopes[i].MessageRef {
			t.Fatal("acceptance order changed")
		}
	}
	old := envelopes[0].Target
	for _, change := range []func(*coremessage.Route){func(r *coremessage.Route) { r.AgentUID += "-other" }, func(r *coremessage.Route) { r.PaneUID += "-other" }, func(r *coremessage.Route) { r.Provider = "claude" }, func(r *coremessage.Route) { r.Incarnation += "-other" }} {
		next := old
		change(&next)
		if _, err = s.ReaddressDeferred(envelopes[0].MessageRef, old, next, "target-awaiting-resume", now); err == nil {
			t.Fatal("foreign readdress accepted")
		}
	}
	next := old
	next.ActivationGeneration = "resumed-generation"
	got, err := s.ReaddressDeferred(envelopes[0].MessageRef, old, next, "target-awaiting-resume", now)
	if err != nil {
		t.Fatal(err)
	}
	expected := envelopes[0]
	expected.Target = next
	if got.Envelope != expected {
		t.Fatal("envelope bytes changed beyond generation")
	}
	if _, _, err = s.Apply(got.Envelope.MessageRef, coremessage.Event{Kind: coremessage.EventDeliver, MessageRef: got.Envelope.MessageRef, ConversationRef: got.Envelope.ConversationRef, Target: next, ObservedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReaddressDeferred(got.Envelope.MessageRef, next, old, "target-awaiting-resume", now); err == nil {
		t.Fatal("terminal record moved")
	}
}

func TestHoldUnsubmittedKeepsOrderAndExactRoute(t *testing.T) {
	s := NewStore(t.TempDir())
	now := time.Now().UTC()
	var envelopes []coremessage.Envelope
	for i := range 5 {
		e := storeEnvelope(i)
		e.AcceptedAt, e.Deadline = now, now.Add(time.Hour)
		e.Target.Provider = "claude"
		if i == 2 {
			e.Deadline = now.Add(time.Second)
		}
		if i == 3 {
			e.Target.ActivationGeneration = "another-generation"
		}
		envelopes = append(envelopes, e)
		if _, _, err := s.PutAccepted(e, "claude-coordination"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.MarkHandoff(envelopes[4].MessageRef); err != nil {
		t.Fatal(err)
	}
	later := now.Add(time.Minute)
	for range 2 {
		if err := s.HoldUnsubmitted(envelopes[0].Target, "target-awaiting-resume", later); err != nil {
			t.Fatal(err)
		}
	}
	held, err := s.DeferredFor(envelopes[0].Target.AgentUID, "target-awaiting-resume")
	if err != nil || len(held) != 2 || held[0].Envelope.MessageRef != envelopes[0].MessageRef || held[1].Envelope.MessageRef != envelopes[1].MessageRef {
		t.Fatalf("held = %+v, %v", held, err)
	}
	for i, want := range map[int]coremessage.State{2: coremessage.StateExpired, 3: coremessage.StateAccepted, 4: coremessage.StateAccepted} {
		record, found, err := s.Get(envelopes[i].MessageRef)
		if err != nil || !found || record.Delivery.State != want {
			t.Fatalf("record %d = %v, %v", i, record.Delivery.State, err)
		}
	}
}

// Readdressing may stop part way, so what a claim hands over may name either
// route. A record the provider may have seen never moves.
func TestReleaseDeferredTakesBothRoutesAndSkipsWhatMayBeSent(t *testing.T) {
	s := NewStore(t.TempDir())
	now := time.Now().UTC()
	old := storeEnvelope(0).Target
	old.Provider = "claude"
	next := old
	next.ActivationGeneration = "resumed-generation"
	var envelopes []coremessage.Envelope
	for i := range 5 {
		e := storeEnvelope(i)
		e.AcceptedAt, e.Deadline, e.Target = now, now.Add(time.Hour), old
		if i == 1 {
			e.Target, e.Source = next, next
		}
		if i == 2 {
			e.Deadline = now.Add(time.Second)
		}
		envelopes = append(envelopes, e)
		if _, _, err := s.PutDeferred(e, "claude-coordination"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Apply(e.MessageRef, coremessage.Event{Kind: coremessage.EventHold, MessageRef: e.MessageRef, ConversationRef: e.ConversationRef, Target: e.Target, Reason: "target-awaiting-resume", ObservedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.MarkHandoff(envelopes[3].MessageRef); err != nil {
		t.Fatal(err)
	}
	moved, err := s.ReleaseDeferred(old, next, "target-turn-active", envelopes[4].MessageRef, now.Add(time.Minute))
	if err != nil || moved != 2 {
		t.Fatal(moved, err)
	}
	for i := range envelopes {
		record, _, err := s.Get(envelopes[i].MessageRef)
		if err != nil {
			t.Fatal(err)
		}
		if handed := i < 2; handed != (record.Delivery.Reason == "target-turn-active") || handed && record.Envelope.Target != next {
			t.Fatalf("record %d: %+v %+v", i, record.Delivery, record.Envelope.Target)
		}
	}
	if _, err = s.ReleaseDeferred(old, next, "target-awaiting-resume", "", now); err == nil {
		t.Fatal("a hand over that keeps the claim's reason was accepted")
	}
}

func TestUnsettledCountsLiveUndelivered(t *testing.T) {
	s := NewStore(t.TempDir())
	now := time.Now().UTC()
	var envelopes []coremessage.Envelope
	for i := range 3 {
		e := storeEnvelope(i)
		e.AcceptedAt, e.Deadline = now, now.Add(time.Minute)
		envelopes = append(envelopes, e)
		if _, _, err := s.PutAccepted(e, "codex-inbox"); err != nil {
			t.Fatal(err)
		}
	}
	held, done := envelopes[0], envelopes[1]
	for _, step := range []struct {
		envelope coremessage.Envelope
		kind     coremessage.EventKind
		reason   string
	}{{held, coremessage.EventHold, "target-awaiting-resume"}, {done, coremessage.EventDeliver, ""}} {
		e := step.envelope
		if _, _, err := s.Apply(e.MessageRef, coremessage.Event{Kind: step.kind, MessageRef: e.MessageRef, ConversationRef: e.ConversationRef, Target: e.Target, Reason: step.reason, ObservedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	uid := held.Target.AgentUID
	for at, want := range map[time.Time]int{now: 2, now.Add(time.Hour): 0} {
		if got, err := s.Unsettled(uid, at); err != nil || got != want {
			t.Fatal(got, want, err)
		}
	}
	if got, err := s.Unsettled("other", now); err != nil || got != 0 {
		t.Fatal(got, err)
	}
}

func TestKeepsAwakeCountsBothEndsOfTheRunningGeneration(t *testing.T) {
	s := NewStore(t.TempDir())
	now := time.Now().UTC()
	e := storeEnvelope(0)
	e.AcceptedAt, e.Deadline = now, now.Add(time.Minute)
	if _, _, err := s.PutAccepted(e, "codex-inbox"); err != nil {
		t.Fatal(err)
	}
	from, to := e.Source, e.Target
	for _, tc := range []struct {
		why                   string
		uid, pane, generation string
		at                    time.Time
		want                  int
	}{
		{"sender", from.AgentUID, from.PaneUID, from.ActivationGeneration, now, 1},
		{"sender after the deadline", from.AgentUID, from.PaneUID, from.ActivationGeneration, e.Deadline, 0},
		{"later generation of the sender", from.AgentUID, from.PaneUID, "later", now, 0},
		{"another pane of the sender", from.AgentUID, "another", from.ActivationGeneration, now, 0},
		{"target in any generation", to.AgentUID, to.PaneUID, "later", now, 1},
		{"another Agent", "other", from.PaneUID, from.ActivationGeneration, now, 0},
	} {
		if got, err := s.KeepsAwake(tc.uid, tc.pane, tc.generation, tc.at); err != nil || got != tc.want {
			t.Errorf("%s: %d %v, want %d", tc.why, got, err, tc.want)
		}
	}
	// What is sent does not count as something to take.
	if got, err := s.Unsettled(from.AgentUID, now); err != nil || got != 0 {
		t.Fatal(got, err)
	}
}
