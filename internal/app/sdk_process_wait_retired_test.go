package app

import (
	"context"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// The prepared handle answers the exact-Wait judgement the delete makes after a
// stop, from the same Registry rows and for the same target: the Agent, Pane
// and binding that PreflightStopAgentFromPrepared reported before the stop.
func TestProcessWaitRetiredEqualsInternal(t *testing.T) {
	proven := func(_ *coremetadata.Registry, agent *coremetadata.Agent, pane *coremetadata.Pane) {
		b := pane.Status.ProcessSession.Binding
		exit := 0
		receipt := &coremetadata.TerminationEvidence{Source: coremetadata.TerminationSourceSupervisor, Classification: coremetadata.TerminationNormal, ObservedAt: time.Now().UTC(),
			AgentUID: b.AgentUID, PaneUID: b.PaneUID, Generation: b.Generation, OperationID: b.OperationID, ExitCode: &exit}
		pane.Status.LastTermination, agent.Status.LastTermination = receipt, receipt.Clone()
		agent.Status.Phase = coremetadata.PhaseOffline
	}
	after := func(change func(*coremetadata.Agent, *coremetadata.Pane)) func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane) {
		return func(r *coremetadata.Registry, agent *coremetadata.Agent, pane *coremetadata.Pane) {
			proven(r, agent, pane)
			change(agent, pane)
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane)
		target func(*core.ProcessStopPreflight)
		want   bool
	}{
		{name: "exact wait recorded on both rows", change: proven, want: true},
		{name: "no receipt", change: func(_ *coremetadata.Registry, agent *coremetadata.Agent, _ *coremetadata.Pane) {
			agent.Status.Phase = coremetadata.PhaseOffline
		}},
		{name: "agent still running", change: after(func(agent *coremetadata.Agent, _ *coremetadata.Pane) { agent.Status.Phase = coremetadata.PhaseRunning })},
		{name: "pane still activated", change: after(func(_ *coremetadata.Agent, pane *coremetadata.Pane) {
			b := pane.Status.ProcessSession.Binding
			pane.Status.Activation = coremetadata.PaneActivation{Kind: coremetadata.RuntimeProcess, Generation: b.Generation, AgentUID: b.AgentUID, OperationID: b.OperationID,
				Process: &coremetadata.ProcessActivation{Binding: b}}
		})},
		{name: "agent holds another receipt", change: after(func(agent *coremetadata.Agent, _ *coremetadata.Pane) {
			other := agent.Status.LastTermination.Clone()
			other.ObservedAt = other.ObservedAt.Add(time.Second)
			agent.Status.LastTermination = other
		})},
		{name: "agent holds no receipt", change: after(func(agent *coremetadata.Agent, _ *coremetadata.Pane) { agent.Status.LastTermination = nil })},
		{name: "pane holds no receipt", change: after(func(_ *coremetadata.Agent, pane *coremetadata.Pane) { pane.Status.LastTermination = nil })},
		{name: "pane has no process session", change: after(func(_ *coremetadata.Agent, pane *coremetadata.Pane) { pane.Status.ProcessSession = nil })},
		{name: "receipt does not match the binding", change: after(func(agent *coremetadata.Agent, pane *coremetadata.Pane) {
			other := pane.Status.LastTermination.Clone()
			other.Generation += "-other"
			pane.Status.LastTermination, agent.Status.LastTermination = other, other.Clone()
		})},
		{name: "target names another generation", change: proven, target: func(p *core.ProcessStopPreflight) { p.Binding.Generation += "-other" }},
		{name: "target names another pane", change: proven, target: func(p *core.ProcessStopPreflight) { p.PaneUID = "pane-unknown" }},
		{name: "target names another agent", change: proven, target: func(p *core.ProcessStopPreflight) { p.AgentUID = "agent-unknown" }},
		{name: "zero target", change: proven, target: func(p *core.ProcessStopPreflight) { *p = core.ProcessStopPreflight{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newResumeDryRunFixture(t, tc.change)
			prepared, _, err := f.client.PrepareRegistrySnapshot(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			target := core.ProcessStopPreflight{AgentUID: f.uid, PaneUID: f.binding.PaneUID, Binding: core.ProcessBinding(f.binding)}
			if tc.target != nil {
				tc.target(&target)
			}
			reg, err := store.NewStore(store.PathFor(f.state)).LoadDegradedReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			internal := processWaitRetired(reg, processDeleteTarget{Agent: target.AgentUID, Pane: target.PaneUID, binding: coremetadata.ProcessBinding(target.Binding)})
			got := prepared.ProcessWaitRetired(target)
			if got != internal || got != tc.want {
				t.Fatalf("ProcessWaitRetired = %v, internal = %v, want %v", got, internal, tc.want)
			}
		})
	}
	var unprepared *projmux.PreparedRegistrySnapshot
	if unprepared.ProcessWaitRetired(core.ProcessStopPreflight{}) || new(projmux.PreparedRegistrySnapshot).ProcessWaitRetired(core.ProcessStopPreflight{}) {
		t.Fatal("a nil or zero handle must read false")
	}
}
