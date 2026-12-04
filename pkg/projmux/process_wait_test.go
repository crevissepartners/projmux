package projmux

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// The public judgment equals the internal one for each receipt; the wanted
// value only fixes the shape of the case.
func TestMatchesProcessWaitEqualsInternal(t *testing.T) {
	binding := core.ProcessBinding{HostInstanceID: "host", ProjectUID: "proj", WindowUID: "win", AgentUID: "agent", PaneUID: "pane", Generation: "gen", OperationID: "op"}
	code := 0
	base := core.TerminationEvidence{Source: core.TerminationSourceSupervisor, Classification: core.TerminationNormal, ObservedAt: time.Unix(1700000000, 0).UTC(), PaneUID: "pane", AgentUID: "agent", Generation: "gen", OperationID: "op", ExitCode: &code}
	for _, tc := range []struct {
		name   string
		change func(*core.TerminationEvidence)
		want   bool
	}{
		{"same-generation-supervisor-wait", func(*core.TerminationEvidence) {}, true},
		{"hangup-signal", func(r *core.TerminationEvidence) {
			r.ExitCode, r.Signal, r.Classification = nil, "HUP", core.TerminationKilled
		}, true},
		{"classification-contradicts-status", func(r *core.TerminationEvidence) { r.Classification = core.TerminationAbnormal }, false},
		{"other-generation", func(r *core.TerminationEvidence) { r.Generation = "gen-2" }, false},
		{"other-operation", func(r *core.TerminationEvidence) { r.OperationID = "op-2" }, false},
		{"other-pane", func(r *core.TerminationEvidence) { r.PaneUID = "pane-2" }, false},
		{"other-agent", func(r *core.TerminationEvidence) { r.AgentUID = "agent-2" }, false},
		{"control-action-source", func(r *core.TerminationEvidence) { r.Source = core.TerminationSourceControlAction }, false},
		{"no-observation-time", func(r *core.TerminationEvidence) { r.ObservedAt = time.Time{} }, false},
		{"no-exit-status", func(r *core.TerminationEvidence) { r.ExitCode = nil }, false},
	} {
		receipt := base
		tc.change(&receipt)
		internal := internalTerminationEvidence(receipt)
		want := metadata.MatchesProcessWait(metadata.ProcessBinding(binding), &internal)
		if got := MatchesProcessWait(binding, &receipt); got != want {
			t.Fatalf("%s: MatchesProcessWait = %v, internal = %v", tc.name, got, want)
		}
		if want != tc.want {
			t.Fatalf("%s: fixture shape changed: internal = %v", tc.name, want)
		}
	}
	if MatchesProcessWait(binding, nil) {
		t.Fatal("nil receipt matched")
	}
}

// Every field of the public receipt reaches the internal rule.
func TestInternalTerminationEvidenceCopiesEveryField(t *testing.T) {
	var receipt core.TerminationEvidence
	value := reflect.ValueOf(&receipt).Elem()
	for i := range value.NumField() {
		switch field := value.Field(i); field.Interface().(type) {
		case time.Time:
			field.Set(reflect.ValueOf(time.Unix(1700000000, 0).UTC()))
		case *int:
			code := 3
			field.Set(reflect.ValueOf(&code))
		default:
			field.SetString(value.Type().Field(i).Name)
		}
	}
	want, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(internalTerminationEvidence(receipt))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) || reflect.TypeFor[metadata.TerminationEvidence]().NumField() != value.NumField() {
		t.Fatalf("receipt fields differ:\n%s\n%s", want, got)
	}
}
