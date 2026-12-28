package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
)

type idleSleepCall struct {
	held  int
	after time.Duration
}

// idleSleepHandle reports report to each look, answers each StopIfIdle from
// stop and reports the call. A test changes report only between rounds.
type idleSleepHandle struct {
	report processhost.IdleReport
	stop   chan bool
	calls  chan idleSleepCall
}

func (h *idleSleepHandle) IdleReport(processhost.Binding, int) (processhost.IdleReport, error) {
	return h.report, nil
}

func (h *idleSleepHandle) StopIfIdle(_ processhost.Binding, held int, after time.Duration) (processhost.IdleReport, bool, error) {
	h.calls <- idleSleepCall{held, after}
	return processhost.IdleReport{}, <-h.stop, nil
}

// idleSleepFixture drives one idle watch of an Agent that could wake: its
// conversation is confirmed and its transcript is there.
type idleSleepFixture struct {
	t          *testing.T
	sleeper    *processIdleSleeper
	store      agentMessageStore
	paths      config.Paths
	handle     *idleSleepHandle
	registry   coremetadata.Registry
	binding    processhost.Binding
	transcript string
	round      chan time.Time
	waiting    chan time.Duration
	now        time.Time
	step       time.Duration
}

func newIdleSleepFixture(t *testing.T) *idleSleepFixture {
	t.Helper()
	f := &idleSleepFixture{t: t, paths: config.Paths{ConfigDir: t.TempDir(), StateDir: t.TempDir()},
		registry: processResumeQueryFixture(t), round: make(chan time.Time), waiting: make(chan time.Duration), now: time.Now()}
	f.handle = &idleSleepHandle{report: processhost.IdleReport{IdleSince: f.now.Add(-time.Hour)}, stop: make(chan bool, 1), calls: make(chan idleSleepCall, 1)}
	candidate := listResumableProcessAgents(f.registry, processResumeFilter{})[0]
	b := candidate.Record.Binding
	f.binding = processhost.Binding{Host: b.HostInstanceID, Project: b.ProjectUID, Window: b.WindowUID, Agent: b.AgentUID, Pane: b.PaneUID, Generation: b.Generation, Operation: b.OperationID}
	f.transcript = filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(f.transcript, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	agent, _ := f.registry.Agent(f.binding.Agent)
	agent.Status.SessionRef = &coremetadata.AgentSessionRef{Provider: "claude", ObservedAt: f.now, Claude: &coremetadata.ClaudeSessionRef{SessionID: candidate.Record.SessionID, TranscriptPath: f.transcript}}
	f.store = newAgentMessageStore(f.paths.StateDir)
	agents := &agentCommand{messageStore: f.store, controlPaths: func() (config.Paths, error) { return f.paths, nil },
		loadRegistry: func() (coremetadata.Registry, error) { return f.registry.Clone(), nil }}
	f.sleeper = newProcessIdleSleeper(agents)
	f.sleeper.now = func() time.Time { return f.now }
	f.sleeper.wall = func() time.Time { return f.now.Round(0).Add(f.step) }
	f.sleeper.after = func(period time.Duration) <-chan time.Time {
		f.waiting <- period
		return f.round
	}
	return f
}

// tick runs one round and returns the period the next one waits for.
func (f *idleSleepFixture) tick() time.Duration {
	f.t.Helper()
	f.round <- f.now
	select {
	case period := <-f.waiting:
		return period
	case <-time.After(10 * time.Second):
		f.t.Fatal("the watch did not wait for another round")
		return 0
	}
}

func (f *idleSleepFixture) set(after time.Duration) {
	f.t.Helper()
	if err := config.SaveAgentIdleSleepFile(f.paths.AgentIdleSleepFile(), after); err != nil {
		f.t.Fatal(err)
	}
}

func (f *idleSleepFixture) locked(uid string) bool {
	f.t.Helper()
	unlock, err := f.store.(interface {
		LockTargetDispatch(string, time.Duration) (func(), error)
	}).LockTargetDispatch(uid, time.Millisecond)
	if err != nil {
		return true
	}
	unlock()
	return false
}

// notAsked runs one round and requires that it neither asked the provider to
// stop nor kept the dispatch lock.
func (f *idleSleepFixture) notAsked(why string) {
	f.t.Helper()
	f.tick()
	select {
	case call := <-f.handle.calls:
		f.t.Fatalf("%s: asked to stop: %+v", why, call)
	default:
	}
	if f.locked(f.binding.Agent) {
		f.t.Fatalf("%s: kept the dispatch lock", why)
	}
}

func TestProcessIdleWatchFollowsTheSettingAndTheDispatchLock(t *testing.T) {
	f := newIdleSleepFixture(t)
	f.set(0)
	w := f.sleeper.watch(context.Background(), f.handle, f.binding)
	<-f.waiting
	f.notAsked("off")

	// The setting is read again each round, and a sender holding the dispatch
	// lock puts the look off.
	f.set(5 * time.Minute)
	unlock, err := f.store.(interface {
		LockTargetDispatch(string, time.Duration) (func(), error)
	}).LockTargetDispatch(f.binding.Agent, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if period := f.tick(); period != 30*time.Second {
		t.Fatalf("period = %v", period)
	}
	select {
	case call := <-f.handle.calls:
		t.Fatalf("asked to stop under a sender's lock: %+v", call)
	default:
	}
	unlock()

	// A provider that is busy gives the lock back.
	f.handle.stop <- false
	f.tick()
	if call := <-f.handle.calls; call != (idleSleepCall{0, 5 * time.Minute}) {
		t.Fatalf("call = %+v", call)
	}
	if f.locked(f.binding.Agent) {
		t.Fatal("kept the dispatch lock of a running provider")
	}

	// A wall clock jump adds no quiet time.
	f.step = time.Hour
	f.notAsked("clock jump")

	// A stop keeps the lock until it is released, and ends the watch.
	f.handle.stop <- true
	f.round <- f.now
	<-f.handle.calls
	<-w.done
	if !w.join() || !f.locked(f.binding.Agent) {
		t.Fatal("a stopped provider must keep the dispatch lock")
	}
	w.release()
	w.release()
	if f.locked(f.binding.Agent) {
		t.Fatal("release kept the dispatch lock")
	}
}

// A provider is not stopped while it has a reason to stay, or while nothing
// could start it again.
func TestProcessIdleWatchKeepsAProviderThatIsNotDueOrCouldNotWake(t *testing.T) {
	f := newIdleSleepFixture(t)
	f.set(5 * time.Minute)
	w := f.sleeper.watch(context.Background(), f.handle, f.binding)
	<-f.waiting

	due := f.handle.report
	f.handle.report = processhost.IdleReport{IdleSince: f.now.Add(-time.Minute)}
	f.notAsked("not due")
	f.handle.report = processhost.IdleReport{IdleSince: due.IdleSince, Blockers: make([]processhost.SleepBlocker, 1)}
	f.notAsked("blocked")
	f.handle.report = due

	agent, _ := f.registry.Agent(f.binding.Agent)
	confirmed := agent.Status.SessionRef
	agent.Status.SessionRef = nil
	f.notAsked("unconfirmed conversation")
	other := confirmed.Clone()
	other.Claude.SessionID = "another-session"
	agent.Status.SessionRef = other
	f.notAsked("another conversation")
	agent.Status.SessionRef = confirmed
	if err := os.Remove(f.transcript); err != nil {
		t.Fatal(err)
	}
	f.notAsked("transcript gone")
	if w.join() {
		t.Fatal("stopped a provider that could not wake")
	}
}

// codexSleepHandle is idleSleepHandle with the rollout a Codex one names.
type codexSleepHandle struct {
	*idleSleepHandle
	file *string
}

func (h codexSleepHandle) rollout() string { return *h.file }

// A Codex conversation is stopped only while its rollout is there, and only for
// the thread the Agent confirmed.
func TestProcessIdleWatchKeepsACodexProviderWithoutARollout(t *testing.T) {
	f := newIdleSleepFixture(t)
	f.set(5 * time.Minute)
	agent, _ := f.registry.Agent(f.binding.Agent)
	pane, _ := processResumePane(f.registry, f.binding.Agent)
	record := pane.Status.ProcessSession
	record.Provider, record.SessionID, record.ThreadID = "codex", "", "thread"
	for i := range f.registry.Panes {
		if f.registry.Panes[i].Metadata.UID == pane.Metadata.UID {
			f.registry.Panes[i].Status.ProcessSession = record
		}
	}
	confirmed := &coremetadata.AgentSessionRef{Provider: "codex", ObservedAt: f.now, Codex: &coremetadata.CodexSessionRef{ThreadID: "thread"}}
	agent.Spec.Provider, agent.Status.SessionRef = "codex", confirmed
	rollout := ""
	handle := codexSleepHandle{f.handle, &rollout}
	w := f.sleeper.watch(context.Background(), handle, f.binding)
	<-f.waiting

	f.notAsked("no rollout named")
	rollout = filepath.Join(t.TempDir(), "rollout.jsonl")
	f.notAsked("rollout not written yet")
	if err := os.WriteFile(rollout, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := confirmed.Clone()
	other.Codex.ThreadID = "another-thread"
	agent.Status.SessionRef = other
	f.notAsked("another thread")
	agent.Status.SessionRef = confirmed

	f.handle.stop <- true
	f.round <- f.now
	select {
	case <-f.handle.calls:
	case <-time.After(10 * time.Second):
		t.Fatal("a quiet Codex provider that could wake was not stopped")
	}
	if !w.join() {
		t.Fatal("the stop was lost")
	}
	w.release()
}

// A message accepted before the claim stood and one sent right after it are
// held for the claim in their order. A claim a person made takes the second one
// the same way.
func TestProcessSleepClaimHoldsMessagesInAcceptanceOrder(t *testing.T) {
	c, options := deferredClaimFixture(t)
	claim, err := c.claimDeferredProcessAgent(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	defer claim.Close()
	store := c.messageStore.(*messagestore.Store)
	route := deferredMessageRoute(claim.record)
	source := route
	source.AgentUID, source.PaneUID = "source-agent", "source-pane"
	now := time.Now().UTC()
	accept := func(ref string) messagestore.Record {
		t.Helper()
		record, _, err := store.PutAccepted(coremessage.Envelope{Version: coremessage.Version, MessageRef: ref, ConversationRef: "sleep-order", Source: source, Target: route, Authority: coremessage.PeerAuthority(), Payload: ref, AcceptedAt: now, Deadline: now.Add(time.Minute)}, "claude-coordination")
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	accept("before-claim")
	if err := claim.holdUnsubmitted(); err != nil {
		t.Fatal(err)
	}
	after := accept("after-claim")
	registry, err := c.loadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	target, _ := registry.Agent(claim.record.Agent)
	service := agentmessages.Service{Store: store, RegistryPath: c.messagePaths.registryPath, LoadRegistry: c.loadRegistry}
	result, err := service.DeliverOrHold(context.Background(), after, *target, coremetadata.AgentRouteRef{}, after.Envelope,
		func(context.Context, messagestore.Record, coremetadata.Agent, coremetadata.AgentRouteRef, coremessage.Envelope) (messagestore.Record, error) {
			t.Fatal("pushed a message of a sleeping Agent")
			return messagestore.Record{}, nil
		},
		func() error { t.Fatal("ordinary release started for a claim's message"); return nil })
	if err != nil || result.Delivery.State != coremessage.StateHeld {
		t.Fatalf("result = %+v, %v", result.Delivery, err)
	}
	held, err := claim.held()
	if err != nil || len(held) != 2 || held[0].Envelope.MessageRef != "before-claim" || held[1].Envelope.MessageRef != "after-claim" {
		t.Fatalf("held = %+v, %v", held, err)
	}
}

// A claim file this owner could not close stays live for as long as the owner,
// so the claim of a sleep would be refused after the provider stopped. The
// provider is left running until the file can be closed.
func TestProcessIdleWatchKeepsAProviderWhileItsOwnClaimRemains(t *testing.T) {
	f := newIdleSleepFixture(t)
	f.set(5 * time.Minute)
	f.sleeper.agents.messagePaths.registryPath = filepath.Join(t.TempDir(), "registry", "registry.json")
	f.sleeper.agents.messageNow = time.Now
	identity, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	retired := metadataProcessBinding(f.binding)
	retired.Generation = "earlier"
	path := f.sleeper.agents.deferredClaimPath(f.binding.Agent)
	// Taking the guard once creates the directory the record lives in.
	unlock, err := lockDeferredClaim(path)
	if err != nil {
		t.Fatal(err)
	}
	err = writeDeferredClaim(path, deferredClaimRecord{Version: 1, Agent: f.binding.Agent, Binding: retired, Provider: "claude", Session: "session", Process: identity, Nonce: "left", Detached: true, Inflight: "first"})
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	real := f.sleeper.agents.messageStore
	f.sleeper.agents.messageStore = unreadableMessageStore{f.store}
	w := f.sleeper.watch(context.Background(), f.handle, f.binding)
	<-f.waiting
	f.notAsked("claim file that cannot be closed")

	f.sleeper.agents.messageStore = real
	f.handle.stop <- true
	f.round <- f.now
	select {
	case <-f.handle.calls:
	case <-time.After(10 * time.Second):
		t.Fatal("did not sleep once the claim file could be closed")
	}
	if !w.join() {
		t.Fatal("the stop was lost")
	}
	w.release()
	if record, err := readDeferredClaim(path); err != nil || record.Nonce != "" {
		t.Fatal("claim file left:", record, err)
	}
}

// unreadableMessageStore fails the read a claim's inflight record needs.
type unreadableMessageStore struct{ agentMessageStore }

func (unreadableMessageStore) Get(string) (messagestore.Record, bool, error) {
	return messagestore.Record{}, false, errors.New("store is broken")
}

func (s unreadableMessageStore) LockTargetDispatch(uid string, wait time.Duration) (func(), error) {
	return s.agentMessageStore.(interface {
		LockTargetDispatch(string, time.Duration) (func(), error)
	}).LockTargetDispatch(uid, wait)
}

func (s unreadableMessageStore) KeepsAwake(uid, pane, generation string, now time.Time) (int, error) {
	return s.agentMessageStore.(interface {
		KeepsAwake(uid, pane, generation string, now time.Time) (int, error)
	}).KeepsAwake(uid, pane, generation, now)
}

// A message this generation sent keeps its provider until the message ends,
// however it ends. One that an earlier generation sent does not: staying awake
// would not deliver it.
func TestProcessIdleWatchCountsWhatTheAgentSentUntilItEnds(t *testing.T) {
	f := newIdleSleepFixture(t)
	f.set(5 * time.Minute)
	clock := f.now.UTC()
	f.sleeper.agents.messageNow = func() time.Time { return clock }
	store := f.store.(*messagestore.Store)
	source := coremessage.Route{AgentUID: f.binding.Agent, PaneUID: f.binding.Pane, ActivationGeneration: f.binding.Generation, Provider: "claude", Incarnation: "sender"}
	target := coremessage.Route{AgentUID: "target-agent", PaneUID: "target-pane", ActivationGeneration: "target-generation", Provider: "codex", Incarnation: "target"}
	send := func(ref string, from coremessage.Route) coremessage.Envelope {
		t.Helper()
		envelope := coremessage.Envelope{Version: coremessage.Version, MessageRef: ref, ConversationRef: ref, Source: from, Target: target, Authority: coremessage.PeerAuthority(), Payload: ref, AcceptedAt: clock, Deadline: clock.Add(time.Hour)}
		if _, _, err := store.PutAccepted(envelope, "codex-inbox"); err != nil {
			t.Fatal(err)
		}
		return envelope
	}
	apply := func(envelope coremessage.Envelope, kind coremessage.EventKind) {
		t.Helper()
		if _, changed, err := store.Apply(envelope.MessageRef, coremessage.Event{Kind: kind, MessageRef: envelope.MessageRef, ConversationRef: envelope.ConversationRef, Target: target, Reason: "test", ObservedAt: clock}); err != nil || !changed {
			t.Fatal(changed, err)
		}
	}
	earlier := source
	earlier.ActivationGeneration = "earlier-generation"
	send("from an earlier generation", earlier)

	w := f.sleeper.watch(context.Background(), f.handle, f.binding)
	<-f.waiting
	counted := func(why string, want int) {
		t.Helper()
		f.handle.stop <- false
		f.tick()
		if call := <-f.handle.calls; call.held != want {
			t.Fatalf("%s: counted %d messages, want %d", why, call.held, want)
		}
	}
	counted("nothing sent", 0)
	for _, end := range []coremessage.EventKind{coremessage.EventDeliver, coremessage.EventRefuse, coremessage.EventStale, coremessage.EventFail, coremessage.EventExpire} {
		envelope := send("ends by "+string(end), source)
		counted("accepted", 1)
		apply(envelope, coremessage.EventHold)
		counted("held", 1)
		apply(envelope, end)
		counted("ended by "+string(end), 0)
	}

	// A message that nothing ever ends stops counting at its deadline, and the
	// provider is stopped then.
	apply(send("never delivered", source), coremessage.EventHold)
	clock = clock.Add(time.Hour - time.Second)
	counted("before the deadline", 1)
	clock = clock.Add(time.Second)
	f.handle.stop <- true
	f.round <- f.now
	if call := <-f.handle.calls; call.held != 0 {
		t.Fatalf("counted %d messages at the deadline", call.held)
	}
	if !w.join() {
		t.Fatal("did not sleep after the deadline of what it sent")
	}
	w.release()
}
