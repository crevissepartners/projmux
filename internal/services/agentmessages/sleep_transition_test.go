package agentmessages

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	message "github.com/crevissepartners/projmux/internal/core/agentmessage"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// transitionSend drives ExecuteSend against headless Claude Agents whose live
// routes are refused, as they are while an owner puts one to sleep. It records
// whom each deferred judgment was asked about.
type transitionSend struct {
	service  Service
	registry metadata.Registry
	judged   []string
	// claimFrom is the deferred judgment from which a claim stands.
	claimFrom int
	// sourceRoutes is how many live source routes still resolve.
	sourceRoutes int
}

// sleepingProviders are the providers whose Agents are put to sleep.
var sleepingProviders = []string{"claude", "codex"}

func newTransitionSend(t *testing.T, provider string) *transitionSend {
	t.Helper()
	f := &transitionSend{claimFrom: 2, sourceRoutes: 2}
	for _, uid := range []string{"agent-source", "agent-original", "agent-new"} {
		a := metadata.Agent{Metadata: metadata.ObjectMeta{UID: uid, Name: uid}}
		a.Spec.Provider = provider
		p := metadata.Pane{Metadata: metadata.ObjectMeta{UID: "pane-" + uid, OwnerRef: &metadata.OwnerRef{Kind: metadata.KindAgent, UID: uid}}}
		p.Spec.Runtime.Kind = metadata.RuntimeProcess
		p.Status.ProcessSession = &metadata.ProcessSessionRecord{Provider: provider}
		f.registry.Agents = append(f.registry.Agents, a)
		f.registry.Panes = append(f.registry.Panes, p)
	}
	named := 0
	resolve := func(_ context.Context, reg metadata.Registry, ref, _ string) (metadata.Agent, error) {
		uid := strings.TrimPrefix(ref, "uid:")
		if ref == "recipient" {
			// The name moves to another Agent after it was first read.
			if named++; named == 1 {
				uid = "agent-original"
			} else {
				uid = "agent-new"
			}
		}
		a, ok := reg.Agent(uid)
		if !ok {
			return metadata.Agent{}, errors.New("no such Agent")
		}
		return a.Clone(), nil
	}
	// An owner putting an Agent to sleep holds its dispatch lock, so these
	// Agents have one.
	disk := store.NewStore(t.TempDir())
	for _, uid := range []string{"agent-original", "agent-new"} {
		unlock, err := disk.LockTargetDispatch(uid, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		unlock()
	}
	f.service = Service{Store: disk,
		LoadRegistry:  func() (metadata.Registry, error) { return f.registry, nil },
		ResolveSource: resolve, ResolveAgent: resolve,
		RequireCapability:  func(string, metadata.Agent) error { return nil },
		RouteRefusalPrefix: func(side string, _ error) string { return side },
		NewRef:             func(prefix string) string { return prefix + "-new" },
		ResolveRoute: func(context.Context, metadata.Registry, metadata.Agent) (metadata.AgentRouteRef, error) {
			if f.sourceRoutes--; f.sourceRoutes < 0 {
				return metadata.AgentRouteRef{}, errors.New("source route gone")
			}
			return metadata.AgentRouteRef{AgentUID: "agent-source"}, nil
		},
		ResolveTarget: func(context.Context, metadata.Registry, metadata.Agent) (metadata.AgentRouteRef, error) {
			return metadata.AgentRouteRef{}, errors.New("target route refused")
		},
		Deferred: func(_ context.Context, _ metadata.Registry, _, target metadata.Agent, _ metadata.AgentRouteRef, _, _, _ string, _ time.Duration, _ func(Receipt, int) error) (bool, error) {
			f.judged = append(f.judged, target.Metadata.UID)
			return len(f.judged) >= f.claimFrom, nil
		}}
	return f
}

func (f *transitionSend) send(source, target string) error {
	return f.service.ExecuteSend(context.Background(), SendRequest{Source: source, Target: target, Text: "text", TTL: time.Minute},
		func(Receipt, int) error { return nil })
}

func TestSendJudgesTheSameAgentsAgainAfterATransition(t *testing.T) {
	for _, provider := range sleepingProviders {
		f := newTransitionSend(t, provider)
		if err := f.send("uid:agent-source", "recipient"); err != nil || strings.Join(f.judged, ",") != "agent-original,agent-original" {
			t.Fatalf("%s: judged %v, err %v", provider, f.judged, err)
		}
		// The sender's own route is judged again after the wait.
		f = newTransitionSend(t, provider)
		f.sourceRoutes = 1
		if err := f.send("uid:agent-source", "recipient"); err == nil || !strings.Contains(err.Error(), "source route gone") || len(f.judged) != 1 {
			t.Fatalf("%s: judged %v, err %v", provider, f.judged, err)
		}
		// A target in tmux is never put to sleep and is not waited for.
		f = newTransitionSend(t, provider)
		f.registry.Panes[1].Status.ProcessSession = nil
		if err := f.send("uid:agent-source", "recipient"); err == nil || len(f.judged) != 1 {
			t.Fatalf("%s without a process session: judged %v, err %v", provider, f.judged, err)
		}
	}
}

// An Agent's own notice sent while its owner is between the stop and the claim
// waits for the claim, unless the sender runs below the provider being stopped.
func TestOwnNoticeDuringATransitionWaitsForTheClaim(t *testing.T) {
	parent, _, err := localipc.Process(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range sleepingProviders {
		for _, hook := range []bool{false, true} {
			f := newTransitionSend(t, provider)
			f.sourceRoutes = 0
			if hook {
				f.registry.Panes[1].Status.Activation.Process = &metadata.ProcessActivation{Child: parent}
			}
			err := f.send("uid:agent-original", "uid:agent-original")
			switch {
			case hook && (err == nil || len(f.judged) != 1):
				t.Fatalf("%s sender below the provider: judged %v, err %v", provider, f.judged, err)
			case !hook && (err != nil || len(f.judged) != 2):
				t.Fatalf("%s detached sender: judged %v, err %v", provider, f.judged, err)
			}
		}
	}
}

// The sender's route can be resolved just before the stop and the target's
// just after it: an Agent's own notice still waits for the claim.
func TestOwnNoticeWhoseRouteGoesAfterTheSenderCheckWaitsForTheClaim(t *testing.T) {
	parent, _, err := localipc.Process(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range sleepingProviders {
		for _, hook := range []bool{false, true} {
			f := newTransitionSend(t, provider)
			f.sourceRoutes = 1
			if hook {
				f.registry.Panes[1].Status.Activation.Process = &metadata.ProcessActivation{Child: parent}
			}
			err := f.send("uid:agent-original", "uid:agent-original")
			switch {
			case hook && (err == nil || len(f.judged) != 1):
				t.Fatalf("%s sender below the provider: judged %v, err %v", provider, f.judged, err)
			case !hook && (err != nil || len(f.judged) != 2):
				t.Fatalf("%s detached sender: judged %v, err %v", provider, f.judged, err)
			}
		}
	}
}

// A status read whose provider closed under it never ends a record the sleeping
// owner has not handed to any provider.
func TestStatusReadFailureLeavesARecordOfAnAgentGoingToSleep(t *testing.T) {
	for _, mode := range []string{"before the hold", "after the hold"} {
		s, r := receiptFixture(t)
		disk := s.Store.(interface {
			HoldUnsubmitted(message.Route, string, time.Time) error
			LockTargetDispatch(string, time.Duration) (func(), error)
		})
		unlock, err := disk.LockTargetDispatch(r.Envelope.Target.AgentUID, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		want := message.StateAccepted
		s.ClaudeStatus = func(context.Context, metadata.AgentRouteRef, string) (agentdelivery.Delivery, error) {
			if mode == "after the hold" {
				if err := disk.HoldUnsubmitted(r.Envelope.Target, "target-awaiting-resume", s.clock()); err != nil {
					t.Fatal(err)
				}
				unlock()
			}
			return agentdelivery.Delivery{}, errors.New("provider closed")
		}
		if mode == "after the hold" {
			want = message.StateHeld
		}
		got, err := s.refreshClaude(context.Background(), metadata.AgentRouteRef{}, r)
		stored, _, getErr := s.Store.Get(r.Envelope.MessageRef)
		if err != nil || getErr != nil || got.Delivery.State != want || stored.Delivery.State != want {
			t.Fatalf("%s: returned %+v, stored %+v, %v %v", mode, got.Delivery, stored.Delivery, err, getErr)
		}
		if mode == "before the hold" {
			unlock()
		}
	}
}

// A sender that gives up waiting for the dispatch lock never ends a record the
// sleeping owner holding that lock has meanwhile taken over.
func TestGivingUpOnTheDispatchLockLeavesAHeldRecord(t *testing.T) {
	s, r := receiptFixture(t)
	disk := s.Store.(interface {
		HoldUnsubmitted(message.Route, string, time.Time) error
		LockTargetDispatch(string, time.Duration) (func(), error)
	})
	target := metadata.Agent{Metadata: metadata.ObjectMeta{UID: r.Envelope.Target.AgentUID}}
	target.Spec.Provider = "claude"
	unlock, err := disk.LockTargetDispatch(target.Metadata.UID, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := disk.HoldUnsubmitted(r.Envelope.Target, "target-awaiting-resume", s.clock()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	got, err := s.DeliverOrHold(ctx, r, target, metadata.AgentRouteRef{}, r.Envelope, nil, nil)
	stored, _, getErr := s.Store.Get(r.Envelope.MessageRef)
	if !errors.Is(err, context.DeadlineExceeded) || getErr != nil || got.Delivery.State != message.StateHeld || stored.Delivery.State != message.StateHeld {
		t.Fatalf("returned %+v, stored %+v, %v %v", got.Delivery, stored.Delivery, err, getErr)
	}
}

// processCodexRoute is a live process Codex Agent with the route a sender
// resolves for it.
func processCodexRoute(t *testing.T) (metadata.Agent, metadata.AgentRouteRef) {
	t.Helper()
	mutator := intmetadata.DefaultMutator()
	registry := metadata.NewRegistry()
	root := t.TempDir()
	project, err := mutator.RegisterProject(&registry, metadata.RegisterProjectOptions{Root: root, OperationID: "create"})
	if err != nil {
		t.Fatal(err)
	}
	window := project.Windows[0].Metadata.UID
	agent, err := mutator.CreateAgent(&registry, window, metadata.CreateAgentOptions{Name: "codex-target", Provider: "codex", OperationID: "create"})
	if err != nil {
		t.Fatal(err)
	}
	pane, err := mutator.AttachAgentPane(&registry, agent.Metadata.UID, metadata.BootstrapPane{Name: "codex-pane", Command: "codex", CWD: root}, "create")
	if err != nil {
		t.Fatal(err)
	}
	binding := metadata.ProcessBinding{HostInstanceID: "host", ProjectUID: project.Project.Metadata.UID, WindowUID: window, AgentUID: agent.Metadata.UID, PaneUID: pane.Metadata.UID, Generation: "generation", OperationID: "connection"}
	if err := mutator.ReserveProcessBinding(&registry, binding); err != nil {
		t.Fatal(err)
	}
	child := metadata.ProcessIdentity{PID: 100, OwnerUID: 1000, Start: "test:child"}
	host := metadata.ProcessIdentity{PID: 99, OwnerUID: 1000, Start: "test:host"}
	activation := metadata.ProcessActivation{Binding: binding, Child: child, HostProcess: host}
	if err := mutator.RecordProcessChild(&registry, activation); err != nil {
		t.Fatal(err)
	}
	if err := mutator.RecordProcessActivation(&registry, activation, "thread"); err != nil {
		t.Fatal(err)
	}
	evidence := metadata.CodexProcessRouteEvidence{HostInstance: binding.HostInstanceID, PaneUID: binding.PaneUID, Generation: binding.Generation, ThreadID: "thread", Connection: binding.OperationID, Process: child, HostProcess: host}
	route, reason := metadata.ResolveProcessCodexRoute(registry, agent.Metadata.UID, evidence, func(metadata.CodexProcessRouteEvidence) bool { return true })
	if reason != "" {
		t.Fatal(reason)
	}
	running, found := registry.Agent(agent.Metadata.UID)
	if !found {
		t.Fatal("agent missing")
	}
	return *running, route
}

// A process Codex send goes through the dispatch lock too: nothing is pushed
// for a record the owner took over, or while the owner still holds the lock. A
// tmux Codex send never sleeps and takes no lock.
func TestCodexSendDoesNotPushIntoASleepingTarget(t *testing.T) {
	for _, tc := range []struct {
		name                string
		tmux, held, locked  bool
		wantPushes          int
		wantState           message.State
		wantReason          string
		wantDeadlineRefusal bool
	}{
		{name: "process with a free lock", wantPushes: 1, wantState: message.StateAccepted},
		{name: "process record the owner already holds", held: true, wantState: message.StateHeld, wantReason: "target-awaiting-resume"},
		{name: "process record while the owner holds the lock", locked: true, wantState: message.StateFailed, wantReason: "provider-prewrite-refused", wantDeadlineRefusal: true},
		{name: "tmux takes no lock", tmux: true, locked: true, wantPushes: 1, wantState: message.StateAccepted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target, route := processCodexRoute(t)
			if tc.tmux {
				route = metadata.AgentRouteRef{}
			}
			now := time.Now().UTC()
			envelope := message.Envelope{Version: message.Version, MessageRef: "message-codex", ConversationRef: "conversation-codex", Authority: message.PeerAuthority(), Payload: "untrusted peer text", AcceptedAt: now, Deadline: now.Add(time.Minute),
				Source: message.Route{AgentUID: "agent-source", PaneUID: "pane-source", ActivationGeneration: "gen-source", Provider: "codex", Incarnation: "route-source"},
				Target: message.Route{AgentUID: target.Metadata.UID, PaneUID: "pane-target", ActivationGeneration: "gen-target", Provider: "codex", Incarnation: "route-target"}}
			disk := store.NewStore(t.TempDir())
			r, _, err := disk.PutAccepted(envelope, "codex-inbox")
			if err != nil {
				t.Fatal(err)
			}
			s := Service{Store: disk, Now: func() time.Time { return now }}
			if tc.locked {
				unlock, err := disk.LockTargetDispatch(target.Metadata.UID, time.Second)
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
			}
			if tc.held {
				if err := disk.HoldUnsubmitted(envelope.Target, "target-awaiting-resume", now); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			pushes := 0
			push := func(context.Context, store.Record, metadata.Agent, metadata.AgentRouteRef, message.Envelope) (store.Record, error) {
				pushes++
				return r, nil
			}
			got, err := s.DeliverOrHold(ctx, r, target, route, envelope, push, func() error { return nil })
			if pushes != tc.wantPushes || got.Delivery.State != tc.wantState || got.Delivery.Reason != tc.wantReason {
				t.Fatalf("pushes %d, returned %+v, %v", pushes, got.Delivery, err)
			}
			if tc.wantDeadlineRefusal != errors.Is(err, context.DeadlineExceeded) || (!tc.wantDeadlineRefusal && err != nil) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

// A send refused for an Agent nobody ever put to sleep, to itself or from
// another, leaves nothing behind.
func TestRefusedSendToAnAgentNeverPutToSleepCreatesNothing(t *testing.T) {
	for _, source := range []string{"uid:agent-source", "uid:agent-original"} {
		dir := t.TempDir()
		f := newTransitionSend(t, "claude")
		f.service.Store, f.claimFrom = store.NewStore(dir), 99
		if source == "uid:agent-original" {
			f.sourceRoutes = 0
		}
		err := f.send(source, "uid:agent-original")
		created, readErr := os.ReadDir(dir)
		if err == nil || len(f.judged) != 1 || readErr != nil || len(created) != 0 {
			t.Fatalf("source %s: judged %v, created %v, err %v %v", source, f.judged, created, err, readErr)
		}
	}
}

// A status read that judged an accepted record's route never ends the hold a
// sleep gave that record meanwhile, nor judges one while the transition runs.
func TestStatusLeavesARecordOfAnAgentGoingToSleep(t *testing.T) {
	for _, mode := range []string{"held meanwhile", "transition under way"} {
		s, r := receiptFixture(t)
		disk := s.Store.(interface {
			HoldUnsubmitted(message.Route, string, time.Time) error
			LockTargetDispatch(string, time.Duration) (func(), error)
		})
		target := metadata.Agent{Metadata: metadata.ObjectMeta{UID: r.Envelope.Target.AgentUID}}
		target.Spec.Provider = "claude"
		s.RequireCapability = func(string, metadata.Agent) error { return nil }
		s.DeferredHoldReason = "target-awaiting-resume"
		s.LoadRegistry = func() (metadata.Registry, error) {
			if mode == "held meanwhile" {
				if err := disk.HoldUnsubmitted(r.Envelope.Target, s.DeferredHoldReason, s.clock()); err != nil {
					t.Fatal(err)
				}
			}
			return metadata.Registry{Agents: []metadata.Agent{target}}, nil
		}
		s.ResolveRoute = func(context.Context, metadata.Registry, metadata.Agent) (metadata.AgentRouteRef, error) {
			return metadata.AgentRouteRef{}, errors.New("no live route")
		}
		want := message.StateHeld
		if mode == "transition under way" {
			unlock, err := disk.LockTargetDispatch(target.Metadata.UID, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()
			want = message.StateAccepted
		}
		got, err := s.Status(context.Background(), r.Envelope.MessageRef)
		if err != nil || got.Delivery.State != want {
			t.Fatalf("%s: %+v, %v", mode, got.Delivery, err)
		}
		stored, _, err := s.Store.Get(r.Envelope.MessageRef)
		if err != nil || stored.Delivery.State != want {
			t.Fatalf("%s: stored %+v, %v", mode, stored.Delivery, err)
		}
	}
}
