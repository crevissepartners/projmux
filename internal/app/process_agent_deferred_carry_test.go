package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// stuckStore fails the address write of chosen messages and a number of lists.
type stuckStore struct {
	*messagestore.Store
	mu                sync.Mutex
	stuck             map[string]bool
	failLists, listed int
}

// heal lets every record be written again.
func (s *stuckStore) heal() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stuck = nil
}

func (s *stuckStore) ReaddressDeferred(ref string, old, next coremessage.Route, reason string, now time.Time) (messagestore.Record, error) {
	s.mu.Lock()
	stuck := s.stuck[ref]
	s.mu.Unlock()
	if stuck {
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

// carrying starts a takeover that fails to synchronize while the two waiting
// peers cannot be addressed, and returns once its owner waits to try again,
// with the claim moved to the woken generation.
func (f *handoverFixture) carrying(ctx context.Context) (*stuckStore, chan error) {
	f.t.Helper()
	f.woken()
	f.later()
	store := &stuckStore{Store: f.store, stuck: map[string]bool{"waiting-peer": true, "later-peer": true}}
	f.c.messageStore = store
	if f.claim.carryWait == 0 {
		f.claim.carryWait = 10 * time.Millisecond
	}
	f.recordRun(f.result.Binding.Generation, "thread")
	f.failAt("synchronization", errors.New("attention store is broken"))
	first, result := f.first, f.result
	result.Handle = nil
	done := make(chan error, 1)
	path, generation := f.claim.path, result.Binding.Generation
	go func() {
		_, err := f.claim.handover(ctx, &first, result)
		done <- err
	}()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		record, err := readDeferredClaim(path)
		if err == nil && record.Binding.Generation == generation {
			return store, done
		}
		select {
		case err := <-done:
			f.t.Fatal("the owner gave up:", err)
		default:
		}
		if time.Now().After(deadline) {
			f.t.Fatal("the claim never moved to the woken generation")
		}
	}
}

// stoppedByItsOwner records the end of the woken provider as its owner does,
// which makes the owner's claim read as that of a sleeping Agent.
func (f *handoverFixture) stoppedByItsOwner() {
	f.t.Helper()
	loaded, err := f.c.loadRegistry()
	if err != nil {
		f.t.Fatal(err)
	}
	registry := loaded.Clone()
	record, err := readDeferredClaim(f.claim.path)
	if err != nil {
		f.t.Fatal(err)
	}
	b, code := record.Binding, 0
	ending := &coremetadata.TerminationEvidence{Source: coremetadata.TerminationSourceSupervisor, Classification: coremetadata.TerminationNormal, ObservedAt: time.Now(), AgentUID: b.AgentUID, PaneUID: b.PaneUID, Generation: b.Generation, OperationID: b.OperationID, ExitCode: &code}
	for i := range registry.Panes {
		if session := registry.Panes[i].Status.ProcessSession; session != nil {
			registry.Panes[i].Status.LastTermination = ending.Clone()
		}
	}
	child := record.Process
	child.Start += "-provider"
	if err := mutationruntime.WriteProcessRetirement(f.c.messagePaths.registryPath, coremetadata.ProcessActivation{Binding: b, HostProcess: record.Process, Child: child}, ending); err != nil {
		f.t.Fatal(err)
	}
	f.c.loadRegistry = func() (coremetadata.Registry, error) { return registry.Clone(), nil }
	f.c.messagePaths.loadRegistry = f.c.loadRegistry
}

func (f *handoverFixture) ended(done chan error) {
	f.t.Helper()
	select {
	case err := <-done:
		if err == nil {
			f.t.Fatal("the provider was not stopped")
		}
	case <-time.After(20 * time.Second):
		f.t.Fatal("the owner still waits")
	}
}

// What a stopped Codex wake could not address at once is addressed by its owner
// when the store recovers, so the next claim sends it once.
func TestProcessWakeHandoverAddressesWhatCodexHeldOnceTheStoreRecovers(t *testing.T) {
	f := newHandoverFixture(t, aiModeCodex)
	// The claim of an owner that had put its Agent to sleep.
	f.claim.record.Detached = true
	if err := writeDeferredClaim(f.claim.path, f.claim.record); err != nil {
		t.Fatal(err)
	}
	store, done := f.carrying(context.Background())
	// Resume, relaunch and a move to another host all end a sleep this way,
	// and are refused while a message is still to take.
	f.stoppedByItsOwner()
	before, err := readDeferredClaim(f.claim.path)
	if err != nil {
		t.Fatal(err)
	}
	held := f.record("waiting-peer")
	if ended, err := f.c.endSleepClaim(context.Background(), before.Agent, nil); ended || !errors.Is(err, processhost.ErrBusy) {
		t.Fatalf("a resume ended the waiting owner's claim: %v, %v", ended, err)
	}
	if after, err := readDeferredClaim(f.claim.path); err != nil || after != before {
		t.Fatalf("claim: %+v, %v", after, err)
	}
	if got := f.record("waiting-peer"); got.Delivery != held.Delivery || got.Envelope.Target != held.Envelope.Target {
		t.Fatalf("waiting peer: %+v", got.Delivery)
	}
	// The owner stays the claimant: nobody else judges the old address, and
	// stop and delete find a claim of the recorded generation.
	if _, err := f.c.claimDeferredProcessAgent(context.Background(), f.claim.options); err == nil {
		t.Fatal("claimed beside the waiting owner")
	}
	registry, err := f.c.loadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	record, err := readDeferredClaim(f.claim.path)
	if err != nil || !deferredClaimMatches(record, registry, record.Agent) {
		t.Fatal("stop and delete would refuse the claim:", record, err)
	}
	store.heal()
	f.ended(done)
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
}

// The wait to write ends when a stop is asked, when the owner ends, and when
// nothing left can still be delivered. The claim is then closed as usual.
func TestProcessWakeHandoverStopsWaitingToAddress(t *testing.T) {
	for _, how := range []string{"stop asked", "stop asked between distant tries", "owner ends", "deadlines pass"} {
		t.Run(how, func(t *testing.T) {
			f := newHandoverFixture(t, aiModeCodex)
			var later atomic.Int64
			f.c.messageNow = func() time.Time { return time.Now().Add(time.Duration(later.Load())) }
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			// A delete signals nobody: its stop is found before the next try.
			if how == "stop asked between distant tries" {
				f.claim.carryWait = time.Hour
			}
			_, done := f.carrying(ctx)
			switch how {
			case "stop asked", "stop asked between distant tries":
				// What stop and delete write into the claim of a detached owner.
				unlock, err := lockDeferredClaim(f.claim.path)
				if err != nil {
					t.Fatal(err)
				}
				record, err := readDeferredClaim(f.claim.path)
				if err == nil {
					record.StopRequested = true
					err = writeDeferredClaim(f.claim.path, record)
				}
				unlock()
				if err != nil {
					t.Fatal(err)
				}
			case "owner ends":
				cancel()
			case "deadlines pass":
				later.Store(int64(2 * time.Hour))
			}
			f.ended(done)
			if err := f.claim.Close(); err != nil {
				t.Fatal(err)
			}
			if record, err := readDeferredClaim(f.claim.path); err != nil || record.Nonce != "" {
				t.Fatal("the claim file stayed:", record, err)
			}
			if record := f.record("waiting-peer"); record.Delivery.State == coremessage.StateStale {
				t.Fatalf("waiting peer: %+v", record.Delivery)
			}
		})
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
