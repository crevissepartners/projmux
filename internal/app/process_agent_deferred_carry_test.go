package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// stuckStore fails the address write of chosen messages and a number of lists.
type stuckStore struct {
	*messagestore.Store
	stuck             map[string]bool
	failLists, listed int
}

func (s *stuckStore) ReaddressDeferred(ref string, old, next coremessage.Route, reason string, now time.Time) (messagestore.Record, error) {
	if s.stuck[ref] {
		return messagestore.Record{}, messagestore.ErrBusy
	}
	return s.Store.ReaddressDeferred(ref, old, next, reason, now)
}

func (s *stuckStore) DeferredFor(uid, reason string) ([]messagestore.Record, error) {
	if s.failLists > 0 {
		s.failLists--
		return nil, messagestore.ErrBusy
	}
	s.listed++
	return s.Store.DeferredFor(uid, reason)
}

func (f *handoverFixture) later() {
	f.t.Helper()
	envelope := f.waiting.Envelope
	envelope.MessageRef, envelope.ConversationRef = "later-peer", "later-peer-conversation"
	if _, _, err := f.store.PutDeferred(envelope, "codex-inbox"); err != nil {
		f.t.Fatal(err)
	}
}

// record makes the Registry name the given generation as the last one of the
// fixture's conversation. With a thread it records a Codex conversation.
func (f *handoverFixture) recordRun(generation, thread string) {
	f.t.Helper()
	loaded, err := f.c.loadRegistry()
	if err != nil {
		f.t.Fatal(err)
	}
	registry := loaded.Clone()
	for i := range registry.Agents {
		if thread != "" && registry.Agents[i].Metadata.UID == f.claim.record.Agent {
			registry.Agents[i].Spec.Provider = aiModeCodex
		}
	}
	for i := range registry.Panes {
		if session := registry.Panes[i].Status.ProcessSession; session != nil {
			if thread != "" {
				registry.Panes[i].Spec.Command = aiModeCodex
				session.Provider, session.SessionID, session.ThreadID = aiModeCodex, "", thread
				session.TurnID, session.Pending = "", nil
			}
			session.Binding.Generation = generation
		}
	}
	if err := registry.Validate(); err != nil {
		f.t.Fatal(err)
	}
	f.c.loadRegistry = func() (coremetadata.Registry, error) { return registry.Clone(), nil }
	f.c.messagePaths.loadRegistry = f.c.loadRegistry
}

// nextClaim ends this claimant and claims the Agent again, as a later
// `agent resume --wait-for-peer` does.
func (f *handoverFixture) nextClaim() (*deferredProcessClaim, error) {
	f.t.Helper()
	if err := f.claim.Close(); err != nil {
		f.t.Fatal(err)
	}
	record, err := readDeferredClaim(f.claim.path)
	if err != nil {
		f.t.Fatal(err)
	}
	if record.Nonce != "" {
		record.Process.Start += "-gone"
		if err = writeDeferredClaim(f.claim.path, record); err != nil {
			f.t.Fatal(err)
		}
	}
	next, err := f.c.claimDeferredProcessAgent(context.Background(), f.claim.options)
	if err == nil {
		f.t.Cleanup(func() { _ = next.Close() })
	}
	return next, err
}

// What a stopped Codex wake could not address is addressed by the next claim of
// the same conversation, so it is sent there once instead of ending as stale.
func TestProcessWakeHandoverKeepsWhatCodexCouldNotAddressForTheNextClaim(t *testing.T) {
	for name, stuck := range map[string][]string{"one": {"waiting-peer"}, "all": {"waiting-peer", "later-peer"}} {
		t.Run(name, func(t *testing.T) {
			f := newHandoverFixture(t, aiModeCodex)
			f.woken()
			f.later()
			store := &stuckStore{Store: f.store, stuck: map[string]bool{}}
			for _, ref := range stuck {
				store.stuck[ref] = true
			}
			f.c.messageStore = store
			f.failAt("synchronization", errors.New("attention store is broken"))
			if err := f.handover(); err == nil {
				t.Fatal("the provider was not stopped")
			}
			// One message that cannot be written does not keep the others behind.
			if !store.stuck["later-peer"] && f.record("later-peer").Envelope.Target.ActivationGeneration != f.result.Binding.Generation {
				t.Fatal("the later peer was left behind:", f.record("later-peer").Envelope.Target)
			}
			f.recordRun(f.result.Binding.Generation, "thread")

			// A claim that still cannot write is refused, and loses nothing.
			if _, err := f.nextClaim(); err == nil {
				t.Fatal("claimed with a message it could not address")
			}
			store.stuck = nil
			next, err := f.nextClaim()
			if err != nil {
				t.Fatal(err)
			}
			route := deferredMessageRoute(next.record)
			for _, ref := range []string{"waiting-peer", "later-peer"} {
				record := f.record(ref)
				if record.Delivery.State != coremessage.StateHeld || record.Envelope.Target != route || record.Envelope.Source != route {
					t.Fatalf("%s: %+v target %+v", ref, record.Delivery, record.Envelope.Target)
				}
			}
			if first := f.record("first-peer"); !first.Delivery.State.Terminal() || first.Envelope.Target == route {
				t.Fatalf("the frame the provider was given can be sent again: %+v", first.Delivery)
			}
		})
	}
}

// Another conversation is never given what an earlier one was waiting for.
func TestProcessNextClaimOfAnotherThreadLeavesEarlierPeers(t *testing.T) {
	f := newHandoverFixture(t, aiModeCodex)
	f.woken()
	f.c.messageStore = &stuckStore{Store: f.store, stuck: map[string]bool{"waiting-peer": true}}
	f.failAt("synchronization", errors.New("attention store is broken"))
	if err := f.handover(); err == nil {
		t.Fatal("the provider was not stopped")
	}
	f.c.messageStore = f.store
	before := f.record("waiting-peer").Envelope.Target
	f.recordRun(f.result.Binding.Generation, "another-thread")
	if _, err := f.nextClaim(); err != nil {
		t.Fatal(err)
	}
	if got := f.record("waiting-peer").Envelope.Target; got != before {
		t.Fatal("addressed to another conversation:", got)
	}
}

// A list that fails once before anything is submitted is read again.
func TestProcessWakeHandoverRetriesTheListBeforeItSubmits(t *testing.T) {
	f := newHandoverFixture(t, aiModeCodex)
	f.woken()
	store := &stuckStore{Store: f.store, failLists: 1}
	f.c.messageStore = store
	f.recordRun(f.claim.record.Binding.Generation, "thread")
	f.c.messageRoute = &traceMessageRouteResolver{route: f.liveCodexRoute()}
	listedBeforeSubmitting := false
	f.claim.fault = func(at string) error {
		if at != "held-release" {
			return nil
		}
		listedBeforeSubmitting = store.listed > 0
		return errors.New("no provider to submit to")
	}
	first := f.first
	_, err := f.claim.handover(context.Background(), &first, f.result)
	if err == nil || !strings.Contains(err.Error(), "held-release") {
		t.Fatal(err)
	}
	if !listedBeforeSubmitting {
		t.Fatal("one failed list stopped the provider:", f.steps())
	}
	if got := f.record("waiting-peer").Envelope.Target.ActivationGeneration; got != f.result.Binding.Generation {
		t.Fatal("waiting peer names generation", got)
	}
}

// liveCodexRoute records the woken generation as running and returns the route
// that a message sender would resolve for it.
func (f *handoverFixture) liveCodexRoute() coremetadata.AgentRouteRef {
	f.t.Helper()
	registry, err := f.c.loadRegistry()
	if err != nil {
		f.t.Fatal(err)
	}
	binding := metadataProcessBinding(f.result.Binding)
	mutator := intmetadata.DefaultMutator()
	child := coremetadata.ProcessIdentity{PID: 100, OwnerUID: 1000, Start: "test:child"}
	host := coremetadata.ProcessIdentity{PID: 99, OwnerUID: 1000, Start: "test:host"}
	activation := coremetadata.ProcessActivation{Binding: binding, Child: child, HostProcess: host}
	// The retired run's record makes way for the woken one.
	for i := range registry.Panes {
		registry.Panes[i].Status.ProcessSession = nil
	}
	for i := range registry.Agents {
		if registry.Agents[i].Metadata.UID == binding.AgentUID {
			registry.Agents[i].Status.Phase = coremetadata.PhasePending
			registry.Agents[i].Status.PaneRef = binding.PaneUID
		}
	}
	if err := mutator.ReserveProcessBinding(&registry, binding); err != nil {
		f.t.Fatal(err)
	}
	if err := mutator.RecordProcessChild(&registry, activation); err != nil {
		f.t.Fatal(err)
	}
	if err := mutator.RecordProcessActivation(&registry, activation, "thread"); err != nil {
		f.t.Fatal(err)
	}
	f.c.loadRegistry = func() (coremetadata.Registry, error) { return registry.Clone(), nil }
	f.c.messagePaths.loadRegistry = f.c.loadRegistry
	evidence := coremetadata.CodexProcessRouteEvidence{HostInstance: binding.HostInstanceID, PaneUID: binding.PaneUID, Generation: binding.Generation, ThreadID: "thread", Connection: binding.OperationID, Process: child, HostProcess: host}
	route, reason := coremetadata.ResolveProcessCodexRoute(registry, binding.AgentUID, evidence, func(coremetadata.CodexProcessRouteEvidence) bool { return true })
	if reason != "" {
		f.t.Fatal(reason)
	}
	return route
}
