package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/notify"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
)

// asleepBehind is the sleep of the fixture's owner after a wake that failed
// with both peers held.
func (f *handoverFixture) asleepBehind() *processAsleep {
	f.t.Helper()
	if err := f.claim.markInflight(""); err != nil {
		f.t.Fatal(err)
	}
	f.claim.slept, f.claim.woke, f.claim.tried = true, true, f.claim.heldRefs()
	return &processAsleep{sleeper: &processIdleSleeper{agents: f.c}, binding: f.result.Binding, registryPath: f.c.messagePaths.registryPath,
		provider: f.claim.record.Provider, recorder: f.result.owner.stopRecorder, stderr: &bytes.Buffer{}}
}

// The claim after a failed wake does not wake for what the wake already met,
// and lets a person's input go ahead of it.
func TestProcessSleepAgainParksWhatTheWakeHeld(t *testing.T) {
	f := newHandoverFixture(t)
	next, err := f.asleepBehind().sleepAgain(context.Background(), f.claim, f.result)
	if err != nil || next == nil {
		t.Fatal("did not sleep again:", err)
	}
	t.Cleanup(func() { _ = next.Close() })
	written, err := readDeferredClaim(next.path)
	if err != nil || !written.Parked || !next.slept || len(next.parked) != 2 || !next.parked["first-peer"] || !next.parked["waiting-peer"] {
		t.Fatalf("claim %+v parks %v: %v", written, next.parked, err)
	}
	if err = f.c.refuseHeldDeferredPeer(written); err != nil {
		t.Fatal("a person's input is refused:", err)
	}
	written.Parked = false
	if err = f.c.refuseHeldDeferredPeer(written); err == nil {
		t.Fatal("an ordinary claim lets an input overtake a held message")
	}
}

// A stop asked during the wake wins: the messages keep their deadline.
func TestProcessSleepAgainFollowsAStop(t *testing.T) {
	f := newHandoverFixture(t)
	asleep := f.asleepBehind()
	record, err := readDeferredClaim(f.claim.path)
	if err != nil {
		t.Fatal(err)
	}
	record.StopRequested = true
	if err = writeDeferredClaim(f.claim.path, record); err != nil {
		t.Fatal(err)
	}
	if next, err := asleep.sleepAgain(context.Background(), f.claim, f.result); next != nil || err != nil {
		t.Fatalf("slept again after a stop: %+v %v", next, err)
	}
	if got := f.record("waiting-peer").Delivery.State; got != coremessage.StateHeld {
		t.Fatal("waiting peer:", got)
	}
}

// Only a conversation that has ended for good fails its messages at once.
func TestProcessSleepAgainEndsMessagesOnlyWithTheConversation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*coremetadata.Agent, *coremetadata.ProcessSessionRecord)
		state  coremessage.State
	}{
		{"not resumable", func(_ *coremetadata.Agent, s *coremetadata.ProcessSessionRecord) {
			s.ResumeState = coremetadata.ProcessResumeUnknown
		}, coremessage.StateFailed},
		{"started by someone else", func(a *coremetadata.Agent, s *coremetadata.ProcessSessionRecord) {
			a.Status.Phase, s.ResumeState = coremetadata.PhasePending, coremetadata.ProcessResumeUnknown
		}, coremessage.StateHeld},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHandoverFixture(t)
			asleep := f.asleepBehind()
			registry, err := f.c.loadRegistry()
			if err != nil {
				t.Fatal(err)
			}
			registry = registry.Clone()
			agent, _ := registry.Agent(f.claim.record.Agent)
			for i := range registry.Panes {
				if session := registry.Panes[i].Status.ProcessSession; session != nil {
					tc.change(agent, session)
				}
			}
			f.c.loadRegistry = func() (coremetadata.Registry, error) { return registry.Clone(), nil }
			if next, err := asleep.sleepAgain(context.Background(), f.claim, f.result); next != nil || err == nil {
				t.Fatalf("slept again: %+v %v", next, err)
			}
			for _, ref := range []string{"first-peer", "waiting-peer"} {
				if got := f.record(ref).Delivery; got.State != tc.state {
					t.Fatalf("%s: %+v", ref, got)
				}
			}
		})
	}
}

// A claim that failed before it woke anything parks nothing: its messages never
// had a wake.
func TestProcessSleepAgainNeedsAWake(t *testing.T) {
	f := newHandoverFixture(t)
	asleep := f.asleepBehind()
	f.claim.woke, f.claim.tried = false, nil
	if next, err := asleep.sleepAgain(context.Background(), f.claim, f.result); next != nil || err == nil {
		t.Fatalf("slept again: %+v %v", next, err)
	}
	if got := f.record("waiting-peer").Delivery.State; got != coremessage.StateHeld {
		t.Fatal("waiting peer:", got)
	}
}

// expiringStore moves the clock past the oldest message's deadline between the
// choice of the first frame and the check that it is still the oldest.
type expiringStore struct {
	*messagestore.Store
	lists  int
	expire func()
}

func (s *expiringStore) DeferredFor(uid, reason string) ([]messagestore.Record, error) {
	if s.lists++; s.lists == 2 {
		s.expire()
	}
	return s.Store.DeferredFor(uid, reason)
}

// When the oldest message expires just as a new one wakes the Agent, the new
// one is chosen and tried itself, and somebody is told when that fails.
func TestProcessWakeChoosesAgainWhenTheOldestExpires(t *testing.T) {
	f := newHandoverFixture(t)
	f.asleepBehind()
	f.claim.woke, f.claim.tried = false, nil
	f.claim.parked = map[string]bool{"first-peer": true, "waiting-peer": true}
	envelope := f.waiting.Envelope
	envelope.MessageRef, envelope.ConversationRef, envelope.Deadline = "fresh-peer", "fresh-conversation", envelope.Deadline.Add(time.Hour)
	envelope.AcceptedAt = time.Now().UTC()
	if _, _, err := f.store.PutDeferred(envelope, "claude-coordination"); err != nil {
		t.Fatal(err)
	}
	now := f.first.Envelope.Deadline.Add(-time.Millisecond)
	f.c.messageNow = func() time.Time { return now }
	f.c.messageStore = &expiringStore{Store: f.store, expire: func() { now = now.Add(2 * time.Millisecond) }}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// The fixture has no provider to start, so the wake it begins fails.
	if _, err := f.claim.WaitPeer(ctx); err == nil || ctx.Err() != nil {
		t.Fatal("the new message woke nothing:", err)
	}
	if !f.claim.woke || len(f.claim.tried) != 1 || !f.claim.tried["fresh-peer"] {
		t.Fatalf("woke %t for %v", f.claim.woke, f.claim.tried)
	}
	if got := f.record("first-peer").Delivery.State; got != coremessage.StateExpired {
		t.Fatal("oldest peer:", got)
	}
	if got := f.record("fresh-peer").Delivery; got.State != coremessage.StateHeld {
		t.Fatalf("new peer: %+v", got)
	}
	notices, err := os.ReadFile(filepath.Join(f.state, notify.NotifyFileName))
	if err != nil || !bytes.Contains(notices, []byte(":wake")) {
		t.Fatalf("nobody was told: %v %s", err, notices)
	}
}

type unlistedStore struct{ *messagestore.Store }

func (unlistedStore) DeferredFor(string, string) ([]messagestore.Record, error) {
	return nil, errors.New("store cannot be read")
}

// Without a list of what the wake met, a new claim could wake for it forever.
func TestProcessSleepAgainNeedsTheHeldList(t *testing.T) {
	f := newHandoverFixture(t)
	asleep := f.asleepBehind()
	f.claim.tried = nil
	f.c.messageStore = unlistedStore{f.store}
	if next, err := asleep.sleepAgain(context.Background(), f.claim, f.result); next != nil || err == nil {
		t.Fatalf("slept again: %+v %v", next, err)
	}
}
