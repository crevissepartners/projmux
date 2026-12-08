package processhost

import (
	"reflect"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

func TestExit143TerminationEvidenceKeepsExactBinding(t *testing.T) {
	// TestOwnerStopClassificationPreservesWait already exercises real Wait
	// against a fixture child. Supply its non-owner exit shape here to test
	// the receipt and its acceptance without another child or signal.
	b := binding()
	s := Snapshot{Binding: b, State: "exited", Exit: &Exit{Code: 143}}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got, ok := s.Termination(at)
	code := 143
	want := metadata.TerminationEvidence{
		Source: metadata.TerminationSourceSupervisor, Classification: metadata.TerminationAbnormal,
		PaneUID: b.Pane, AgentUID: b.Agent, Generation: b.Generation, OperationID: b.Operation,
		ObservedAt: at, ExitCode: &code,
	}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("exit 143: got %+v (valid=%t), want %+v", got, ok, want)
	}
	reg := metadata.NewRegistry()
	reg.Panes = []metadata.Pane{{
		Metadata: metadata.ObjectMeta{UID: b.Pane, OwnerRef: &metadata.OwnerRef{Kind: metadata.KindAgent, UID: b.Agent}},
		Status:   metadata.PaneStatus{Activation: metadata.PaneActivation{Kind: metadata.RuntimeProcess, AgentUID: b.Agent, Generation: b.Generation, OperationID: b.Operation}},
	}}
	reg.Agents = []metadata.Agent{{
		Metadata: metadata.ObjectMeta{UID: b.Agent},
		Status:   metadata.AgentStatus{PaneRef: b.Pane},
	}}
	outcome, err := (metadata.Mutator{}).RecordTermination(&reg, got)
	if err != nil || !outcome.Applied {
		t.Fatalf("exact exit receipt refused: %+v, %v", outcome, err)
	}
	if pane, agent := reg.Panes[0].Status.LastTermination, reg.Agents[0].Status.LastTermination; !reflect.DeepEqual(pane, &want) || !reflect.DeepEqual(agent, &want) {
		t.Fatalf("receipt not retained on exact Pane and Agent: Pane=%+v Agent=%+v", pane, agent)
	}
}
