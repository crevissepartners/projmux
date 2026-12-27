package app

import (
	"bytes"
	"context"
	"errors"
	"testing"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
)

// asleepBehind is the sleep of the fixture's owner after a wake that failed
// with both peers held.
func (f *handoverFixture) asleepBehind() *processAsleep {
	f.t.Helper()
	if err := f.claim.markInflight(""); err != nil {
		f.t.Fatal(err)
	}
	f.claim.slept, f.claim.tried = true, f.claim.heldRefs()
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
