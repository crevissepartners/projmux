package runtime

import (
	"context"
	"errors"
	"reflect"
	"testing"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/mutations"
)

// judgeFixture is one Registry holding every delete shape the judgment tells
// apart: a tmux Window with a tmux Pane and a tmux Agent, an Agent with no Pane
// at all, and two process Windows each with one process Agent and Pane.
type judgeFixture struct {
	reg         m.Registry
	tmuxWindow  string
	tmuxPane    string
	tmuxAgent   string
	paneless    string
	procWindow  string
	procAgent   string
	procPane    string
	procWindow2 string
	procAgent2  string
	procPane2   string
}

func newJudgeFixture(t *testing.T) judgeFixture {
	t.Helper()
	f := judgeFixture{reg: m.NewRegistry()}
	mut := store.DefaultMutator()
	created, err := mut.RegisterProject(&f.reg, m.RegisterProjectOptions{Root: t.TempDir(), Name: "judge-project", DefaultShell: "/bin/sh", OperationID: "register"})
	if err != nil {
		t.Fatal(err)
	}
	f.tmuxWindow = created.Windows[0].Metadata.UID
	f.tmuxPane = created.Panes[0].Metadata.UID
	agent, err := mut.CreateAgent(&f.reg, f.tmuxWindow, m.CreateAgentOptions{Name: "tmux-agent", Provider: "codex", OperationID: "tmux-agent"})
	if err != nil {
		t.Fatal(err)
	}
	f.tmuxAgent = agent.Metadata.UID
	if _, err := mut.AttachAgentPane(&f.reg, f.tmuxAgent, m.BootstrapPane{Name: "tmux-agent-pane"}, "tmux-agent-pane"); err != nil {
		t.Fatal(err)
	}
	bare, err := mut.CreateAgent(&f.reg, f.tmuxWindow, m.CreateAgentOptions{Name: "paneless-agent", Provider: "codex", OperationID: "paneless-agent"})
	if err != nil {
		t.Fatal(err)
	}
	f.paneless = bare.Metadata.UID
	process := func(window, op string) (string, string, string) {
		w, a, p, err := mut.CreateProcessWindow(&f.reg, created.Project.Metadata.UID, m.BootstrapWindow{Name: window},
			m.CreateAgentOptions{Name: op, Provider: "codex", OperationID: op}, m.ProcessBinding{HostInstanceID: "host-" + op, Generation: "gen-" + op, OperationID: "op-" + op})
		if err != nil {
			t.Fatal(err)
		}
		return w.Metadata.UID, a.Metadata.UID, p.Metadata.UID
	}
	f.procWindow, f.procAgent, f.procPane = process("process-one", "worker-one")
	f.procWindow2, f.procAgent2, f.procPane2 = process("process-two", "worker-two")
	if err := f.reg.Validate(); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f judgeFixture) plan(kind m.Kind, exact bool, uids ...string) DeletePlan {
	res := selector.Resolution{Kind: kind}
	for _, uid := range uids {
		res.Matches = append(res.Matches, selector.Match{Kind: kind, UID: uid})
	}
	plan := DeletePlan(mutations.BuildDeletePlan(f.reg, kind, res))
	plan.ExactUID = exact
	return plan
}

// TestClassifyDeleteRouteTable pins which path each delete shape takes and which
// process Agent plans pass the exact-uid rule.
func TestClassifyDeleteRouteTable(t *testing.T) {
	f := newJudgeFixture(t)
	cases := []struct {
		name  string
		plan  DeletePlan
		route DeleteRoute
		exact bool
	}{
		{"tmux-window", f.plan(m.KindWindow, true, f.tmuxWindow), DeleteRouteTmux, true},
		{"tmux-pane", f.plan(m.KindPane, true, f.tmuxPane), DeleteRouteTmux, true},
		{"tmux-agent", f.plan(m.KindAgent, true, f.tmuxAgent), DeleteRouteTmux, true},
		{"registry-only-agent-without-pane", f.plan(m.KindAgent, true, f.paneless), DeleteRouteTmux, true},
		{"process-agent-exact-one", f.plan(m.KindAgent, true, f.procAgent), DeleteRouteProcessAgent, true},
		{"process-agent-not-exact", f.plan(m.KindAgent, false, f.procAgent), DeleteRouteProcessAgent, false},
		{"process-agent-exact-two", f.plan(m.KindAgent, true, f.procAgent, f.procAgent2), DeleteRouteProcessAgent, false},
		{"process-window", f.plan(m.KindWindow, true, f.procWindow), DeleteRouteProcessVirtual, true},
		{"process-pane", f.plan(m.KindPane, true, f.procPane), DeleteRouteProcessVirtual, true},
		{"mixed-pane-plan", f.plan(m.KindPane, true, f.tmuxPane, f.procPane), DeleteRouteTmux, false},
		{"mixed-agent-plan", f.plan(m.KindAgent, true, f.tmuxAgent, f.procAgent), DeleteRouteTmux, false},
		{"mixed-window-plan", f.plan(m.KindWindow, true, f.tmuxWindow, f.procWindow), DeleteRouteTmux, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyDeleteRoute(f.reg, tc.plan); got != tc.route {
				t.Fatalf("route = %q, want %q", got, tc.route)
			}
			if tc.route == DeleteRouteProcessAgent {
				if got := ProcessAgentPlanIsExact(tc.plan); got != tc.exact {
					t.Fatalf("ProcessAgentPlanIsExact = %t, want %t", got, tc.exact)
				}
			}
		})
	}
}

type judgeWindowRuntime struct {
	calls  []string
	pinned *TmuxTransport
	plan   WindowLiveDeletePlan
	err    error
}

func (r *judgeWindowRuntime) UseExactTarget(target TmuxTransport) {
	r.calls = append(r.calls, "pin")
	r.pinned = &target
}

func (r *judgeWindowRuntime) Preflight(context.Context, m.Registry, DeletePlan) (WindowLiveDeletePlan, error) {
	r.calls = append(r.calls, "preflight")
	return r.plan, r.err
}

type judgePaneRuntime struct {
	calls  []string
	pinned *TmuxTransport
	plan   PaneLiveDeletePlan
	err    error
}

func (r *judgePaneRuntime) UseExactTarget(target TmuxTransport) {
	r.calls = append(r.calls, "pin")
	r.pinned = &target
}

func (r *judgePaneRuntime) Preflight(context.Context, m.Registry, DeletePlan) (PaneLiveDeletePlan, error) {
	r.calls = append(r.calls, "preflight")
	return r.plan, r.err
}

func judgeFailureCode(t *testing.T, err error) string {
	t.Helper()
	var failure *mutations.Failure
	if !errors.As(err, &failure) {
		t.Fatalf("error %v is not a mutations.Failure", err)
	}
	return failure.Code
}

// TestJudgeDeleteTable pins the stage each delete shape reaches, the exact
// server it pins, and what the judgment returns for the caller to execute.
func TestJudgeDeleteTable(t *testing.T) {
	f := newJudgeFixture(t)
	named := func(kind m.Kind, uid string) DeleteJudgeInput {
		return DeleteJudgeInput{Registry: f.reg, Plan: f.plan(kind, true, uid), Spelling: "delete " + string(kind), Socket: "judge-socket"}
	}
	wantTarget, err := ResolveDeleteTarget("delete window", "judge-socket", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("process routes consult no transport and no runtime", func(t *testing.T) {
		for name, tc := range map[string]struct {
			kind  m.Kind
			uid   string
			route DeleteRoute
		}{
			"process-agent":  {m.KindAgent, f.procAgent, DeleteRouteProcessAgent},
			"process-window": {m.KindWindow, f.procWindow, DeleteRouteProcessVirtual},
			"process-pane":   {m.KindPane, f.procPane, DeleteRouteProcessVirtual},
		} {
			window, pane := &judgeWindowRuntime{}, &judgePaneRuntime{}
			in := named(tc.kind, tc.uid)
			in.Socket = "" // no transport at all: a process route must not need one
			in.Window, in.Pane = window, pane
			in.Admit = func(DeleteJudgment) error { t.Fatalf("%s: Admit ran on a process route", name); return nil }
			got, stage, err := JudgeDelete(context.Background(), in)
			if err != nil || stage != DeleteStageNone || got.Route != tc.route {
				t.Fatalf("%s: route=%q stage=%d err=%v, want route %q", name, got.Route, stage, err, tc.route)
			}
			if len(window.calls)+len(pane.calls) != 0 {
				t.Fatalf("%s: runtime consulted: window=%v pane=%v", name, window.calls, pane.calls)
			}
		}
	})

	t.Run("no transport is refused before any runtime", func(t *testing.T) {
		window := &judgeWindowRuntime{}
		in := named(m.KindWindow, f.tmuxWindow)
		in.Socket, in.Window = "", window
		_, stage, err := JudgeDelete(context.Background(), in)
		if stage != DeleteStageTransport || judgeFailureCode(t, err) != "delete-transport-required" {
			t.Fatalf("stage=%d err=%v, want transport delete-transport-required", stage, err)
		}
		if len(window.calls) != 0 {
			t.Fatalf("runtime consulted: %v", window.calls)
		}
	})

	t.Run("socket name and path together are refused", func(t *testing.T) {
		in := named(m.KindPane, f.tmuxPane)
		in.SocketPath = "/tmp/judge.sock"
		in.Pane = &judgePaneRuntime{}
		_, stage, err := JudgeDelete(context.Background(), in)
		if stage != DeleteStageTransport || judgeFailureCode(t, err) != "runtime-request-invalid" {
			t.Fatalf("stage=%d err=%v, want transport runtime-request-invalid", stage, err)
		}
	})

	t.Run("tmux Window pins the exact server then preflights and always confirms", func(t *testing.T) {
		window := &judgeWindowRuntime{plan: WindowLiveDeletePlan{Targets: []WindowLiveDeleteTarget{{UID: f.tmuxWindow}}}}
		in := named(m.KindWindow, f.tmuxWindow)
		in.Window = window
		got, stage, err := JudgeDelete(context.Background(), in)
		if err != nil || stage != DeleteStageNone || got.Route != DeleteRouteTmux {
			t.Fatalf("route=%q stage=%d err=%v", got.Route, stage, err)
		}
		if !reflect.DeepEqual(window.calls, []string{"pin", "preflight"}) || !reflect.DeepEqual(*window.pinned, wantTarget) || !reflect.DeepEqual(got.Target, wantTarget) {
			t.Fatalf("calls=%v pinned=%+v target=%+v, want pin then preflight on %+v", window.calls, window.pinned, got.Target, wantTarget)
		}
		if len(got.Window.Targets) != 1 || !got.NeedsConfirmation || len(got.Held) != 0 {
			t.Fatalf("window=%+v confirm=%t held=%d", got.Window, got.NeedsConfirmation, len(got.Held))
		}
	})

	t.Run("tmux Pane leaf named by uid needs no confirmation", func(t *testing.T) {
		pane := &judgePaneRuntime{}
		in := named(m.KindPane, f.tmuxPane)
		in.Pane = pane
		if len(in.Plan.Targets) != 1 || len(in.Plan.Targets[0].Descendants) != 0 {
			t.Fatalf("fixture Pane is not a leaf: %+v", in.Plan.Targets)
		}
		got, stage, err := JudgeDelete(context.Background(), in)
		if err != nil || stage != DeleteStageNone || got.Route != DeleteRouteTmux {
			t.Fatalf("route=%q stage=%d err=%v", got.Route, stage, err)
		}
		if !reflect.DeepEqual(pane.calls, []string{"pin", "preflight"}) {
			t.Fatalf("calls=%v", pane.calls)
		}
		if got.NeedsConfirmation {
			t.Fatal("a named leaf Pane asked for confirmation")
		}
	})

	t.Run("an unnamed Pane plan confirms", func(t *testing.T) {
		in := named(m.KindPane, f.tmuxPane)
		in.Plan.Unnamed = true
		in.Pane = &judgePaneRuntime{}
		got, _, err := JudgeDelete(context.Background(), in)
		if err != nil || !got.NeedsConfirmation {
			t.Fatalf("unnamed: confirm=%t err=%v", got.NeedsConfirmation, err)
		}
	})

	t.Run("a tmux Agent with no live Pane is registry-only and still reaches the Pane preflight", func(t *testing.T) {
		pane := &judgePaneRuntime{plan: PaneLiveDeletePlan{RegistryOnly: []PaneRegistryOnlyDeleteTarget{{ResourceUID: f.paneless}}}}
		in := named(m.KindAgent, f.paneless)
		in.Pane = pane
		got, stage, err := JudgeDelete(context.Background(), in)
		if err != nil || stage != DeleteStageNone || got.Route != DeleteRouteTmux || len(got.Pane.RegistryOnly) != 1 {
			t.Fatalf("route=%q stage=%d err=%v registryOnly=%d", got.Route, stage, err, len(got.Pane.RegistryOnly))
		}
	})

	t.Run("missing live runtime is refused after the transport", func(t *testing.T) {
		_, stage, err := JudgeDelete(context.Background(), named(m.KindWindow, f.tmuxWindow))
		if stage != DeleteStagePreflight || err == nil || err.Error() != "delete window: live tmux deletion is not configured" {
			t.Fatalf("window: stage=%d err=%v", stage, err)
		}
		_, stage, err = JudgeDelete(context.Background(), named(m.KindPane, f.tmuxPane))
		if stage != DeleteStagePreflight || err == nil || err.Error() != "delete pane: live tmux deletion is not configured" {
			t.Fatalf("pane: stage=%d err=%v", stage, err)
		}
		_, stage, err = JudgeDelete(context.Background(), named(m.KindAgent, f.tmuxAgent))
		if stage != DeleteStagePreflight || err == nil || err.Error() != "delete agent: live tmux deletion is not configured" {
			t.Fatalf("agent: stage=%d err=%v", stage, err)
		}
	})

	t.Run("a preflight refusal is returned as is and skips Admit", func(t *testing.T) {
		refusal := errors.New("preflight says no")
		in := named(m.KindPane, f.tmuxPane)
		in.Pane = &judgePaneRuntime{err: refusal}
		in.Admit = func(DeleteJudgment) error { t.Fatal("Admit ran after a preflight refusal"); return nil }
		_, stage, err := JudgeDelete(context.Background(), in)
		if stage != DeleteStagePreflight || err != refusal {
			t.Fatalf("stage=%d err=%v", stage, err)
		}
	})

	t.Run("Admit runs after the live preflight and its refusal is returned as is", func(t *testing.T) {
		refusal := errors.New("admit says no")
		planned := PaneLiveDeletePlan{RegistryOnly: []PaneRegistryOnlyDeleteTarget{{ResourceUID: f.tmuxAgent}}}
		pane := &judgePaneRuntime{plan: planned}
		in := named(m.KindAgent, f.tmuxAgent)
		in.Pane = pane
		var seen PaneLiveDeletePlan
		in.Admit = func(j DeleteJudgment) error {
			if !reflect.DeepEqual(pane.calls, []string{"pin", "preflight"}) {
				t.Fatalf("Admit ran before the preflight finished: %v", pane.calls)
			}
			seen = j.Pane
			return refusal
		}
		_, stage, err := JudgeDelete(context.Background(), in)
		if stage != DeleteStageAdmit || err != refusal || !reflect.DeepEqual(seen, planned) {
			t.Fatalf("stage=%d err=%v seen=%+v", stage, err, seen)
		}
	})

	t.Run("a Window plan reports the process Agents it stops", func(t *testing.T) {
		in := DeleteJudgeInput{Registry: f.reg, Plan: f.plan(m.KindWindow, true, f.tmuxWindow, f.procWindow), Spelling: "delete window", Socket: "judge-socket"}
		in.Window = &judgeWindowRuntime{}
		in.Classifier = &ProcessAgentDeleter{Alive: func(m.ProcessIdentity) bool { return false }}
		got, stage, err := JudgeDelete(context.Background(), in)
		if err != nil || stage != DeleteStageNone || got.Route != DeleteRouteTmux {
			t.Fatalf("route=%q stage=%d err=%v", got.Route, stage, err)
		}
		if len(got.Held) != 1 || got.Held[0].Agent != f.procAgent || got.Held[0].Runtime != "unknown" {
			t.Fatalf("held = %+v, want the process Agent %s as unknown", got.Held, f.procAgent)
		}
	})

	t.Run("a Pane plan never classifies process Agents", func(t *testing.T) {
		in := named(m.KindPane, f.tmuxPane)
		in.Pane = &judgePaneRuntime{}
		in.Classifier = &ProcessAgentDeleter{Alive: func(m.ProcessIdentity) bool { return false }}
		got, _, err := JudgeDelete(context.Background(), in)
		if err != nil || len(got.Held) != 0 {
			t.Fatalf("held=%d err=%v", len(got.Held), err)
		}
	})
}

// TestNewDeleteExecutorWiring pins which seams the assembled executor carries.
func TestNewDeleteExecutorWiring(t *testing.T) {
	process := &ProcessAgentDeleter{}
	for _, tc := range []struct {
		kind m.Kind
		want *ProcessAgentDeleter
	}{
		{m.KindWindow, process},
		{m.KindPane, nil},
		{m.KindAgent, nil},
	} {
		e := NewDeleteExecutor(DeleteExecutorSpec{Kind: tc.kind, Process: process, Via: mutations.DeletionViaSDK})
		if e.Process != tc.want {
			t.Fatalf("%s: Process = %p, want %p", tc.kind, e.Process, tc.want)
		}
		if e.Via != mutations.DeletionViaSDK {
			t.Fatalf("%s: Via = %q", tc.kind, e.Via)
		}
	}
}

// TestPlanDeleteAppliesProtection pins that PlanDelete returns the expanded plan
// together with the Registry deletion protection refusal, for a plain Pane
// (which keeps its Agent and is allowed), a protected Agent deleted directly,
// and the Window above it.
func TestPlanDeleteAppliesProtection(t *testing.T) {
	f := newJudgeFixture(t)
	reg := f.reg.Clone()
	agent, ok := reg.Agent(f.tmuxAgent)
	if !ok {
		t.Fatalf("fixture Agent %s missing", f.tmuxAgent)
	}
	if agent.Metadata.Labels == nil {
		agent.Metadata.Labels = map[string]string{}
	}
	agent.Metadata.Labels[m.LabelProtected] = "true"
	if !m.AgentProtected(*agent) {
		t.Fatal("fixture Agent is not protected")
	}
	one := func(kind m.Kind, uid string) selector.Resolution {
		return selector.Resolution{Kind: kind, Matches: []selector.Match{{Kind: kind, UID: uid}}}
	}
	cases := []struct {
		name      string
		kind      m.Kind
		uid       string
		protected bool
	}{
		{"plain-pane-is-allowed", m.KindPane, f.tmuxPane, false},
		{"protected-agent-direct", m.KindAgent, f.tmuxAgent, true},
		{"window-above-protected-agent", m.KindWindow, f.tmuxWindow, true},
		{"unprotected-agent-is-allowed", m.KindAgent, f.paneless, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := one(tc.kind, tc.uid)
			plan, err := PlanDelete(reg, tc.kind, res)
			want := DeletePlan(mutations.BuildDeletePlan(reg, tc.kind, res))
			if !reflect.DeepEqual(plan, want) {
				t.Fatalf("plan = %+v, want the expanded plan %+v even when protection refuses", plan, want)
			}
			if len(plan.Targets) != 1 {
				t.Fatalf("plan targets = %d, want 1", len(plan.Targets))
			}
			if !tc.protected {
				if err != nil {
					t.Fatalf("PlanDelete refused an allowed plan: %v", err)
				}
				return
			}
			var failure *mutations.Failure
			if !errors.As(err, &failure) || failure.Code != mutations.CodeAgentProtected || failure.AgentUID != f.tmuxAgent {
				t.Fatalf("err = %v, want agent-protected for %s", err, f.tmuxAgent)
			}
			if tc.kind == m.KindWindow && len(plan.Targets[0].Descendants) == 0 {
				t.Fatal("the refused Window plan lost its cascade")
			}
		})
	}
}
