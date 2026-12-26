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

func newTransitionSend(t *testing.T) *transitionSend {
	t.Helper()
	f := &transitionSend{claimFrom: 2, sourceRoutes: 2}
	for _, uid := range []string{"agent-source", "agent-original", "agent-new"} {
		a := metadata.Agent{Metadata: metadata.ObjectMeta{UID: uid, Name: uid}}
		a.Spec.Provider = "claude"
		p := metadata.Pane{Metadata: metadata.ObjectMeta{UID: "pane-" + uid, OwnerRef: &metadata.OwnerRef{Kind: metadata.KindAgent, UID: uid}}}
		p.Spec.Runtime.Kind = metadata.RuntimeProcess
		p.Status.ProcessSession = &metadata.ProcessSessionRecord{Provider: "claude"}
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
	f := newTransitionSend(t)
	if err := f.send("uid:agent-source", "recipient"); err != nil || strings.Join(f.judged, ",") != "agent-original,agent-original" {
		t.Fatalf("judged %v, err %v", f.judged, err)
	}
	// The sender's own route is judged again after the wait.
	f = newTransitionSend(t)
	f.sourceRoutes = 1
	if err := f.send("uid:agent-source", "recipient"); err == nil || !strings.Contains(err.Error(), "source route gone") || len(f.judged) != 1 {
		t.Fatalf("judged %v, err %v", f.judged, err)
	}
}

// An Agent's own notice sent while its owner is between the stop and the claim
// waits for the claim, unless the sender runs below the provider being stopped.
func TestOwnNoticeDuringATransitionWaitsForTheClaim(t *testing.T) {
	parent, _, err := localipc.Process(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	for _, hook := range []bool{false, true} {
		f := newTransitionSend(t)
		f.sourceRoutes = 0
		if hook {
			f.registry.Panes[1].Status.Activation.Process = &metadata.ProcessActivation{Child: parent}
		}
		err := f.send("uid:agent-original", "uid:agent-original")
		switch {
		case hook && (err == nil || len(f.judged) != 1):
			t.Fatalf("sender below the provider: judged %v, err %v", f.judged, err)
		case !hook && (err != nil || len(f.judged) != 2):
			t.Fatalf("detached sender: judged %v, err %v", f.judged, err)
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
	for _, hook := range []bool{false, true} {
		f := newTransitionSend(t)
		f.sourceRoutes = 1
		if hook {
			f.registry.Panes[1].Status.Activation.Process = &metadata.ProcessActivation{Child: parent}
		}
		err := f.send("uid:agent-original", "uid:agent-original")
		switch {
		case hook && (err == nil || len(f.judged) != 1):
			t.Fatalf("sender below the provider: judged %v, err %v", f.judged, err)
		case !hook && (err != nil || len(f.judged) != 2):
			t.Fatalf("detached sender: judged %v, err %v", f.judged, err)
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

// A Codex send goes through the dispatch lock too: nothing is pushed for a
// record the owner took over, or while the owner still holds the lock.
func TestCodexSendDoesNotPushIntoASleepingTarget(t *testing.T) {
	for _, mode := range []string{"held by the owner", "owner holds the lock"} {
		t.Run(mode, func(t *testing.T) {
			s, r := receiptFixture(t)
			disk := s.Store.(interface {
				HoldUnsubmitted(message.Route, string, time.Time) error
				LockTargetDispatch(string, time.Duration) (func(), error)
			})
			target := metadata.Agent{Metadata: metadata.ObjectMeta{UID: r.Envelope.Target.AgentUID}}
			target.Spec.Provider = "codex"
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if mode == "owner holds the lock" {
				unlock, err := disk.LockTargetDispatch(target.Metadata.UID, time.Second)
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
				ctx, cancel = context.WithTimeout(context.Background(), 20*time.Millisecond)
				defer cancel()
			}
			if err := disk.HoldUnsubmitted(r.Envelope.Target, "target-awaiting-resume", s.clock()); err != nil {
				t.Fatal(err)
			}
			pushes := 0
			push := func(context.Context, store.Record, metadata.Agent, metadata.AgentRouteRef, message.Envelope) (store.Record, error) {
				pushes++
				return r, nil
			}
			got, err := s.DeliverOrHold(ctx, r, target, metadata.AgentRouteRef{}, r.Envelope, push, func() error { return nil })
			if pushes != 0 || got.Delivery.State != message.StateHeld || (err != nil && !errors.Is(err, context.DeadlineExceeded)) {
				t.Fatalf("pushes %d, returned %+v, %v", pushes, got.Delivery, err)
			}
		})
	}
}

// A send refused for an Agent nobody ever put to sleep, to itself or from
// another, leaves nothing behind.
func TestRefusedSendToAnAgentNeverPutToSleepCreatesNothing(t *testing.T) {
	for _, source := range []string{"uid:agent-source", "uid:agent-original"} {
		dir := t.TempDir()
		f := newTransitionSend(t)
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
