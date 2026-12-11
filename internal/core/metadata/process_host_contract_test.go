package metadata_test

import (
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/metadata"
)

func TestNewUIDLiteralLength(t *testing.T) {
	for _, tc := range []struct {
		kind   metadata.Kind
		prefix string
	}{
		{metadata.KindProject, "proj-"},
		{metadata.KindWindow, "win-"},
		{metadata.KindPane, "pane-"},
		{metadata.KindAgent, "agent-"},
		{metadata.KindControlSession, "ctl-"},
	} {
		t.Run(tc.prefix, func(t *testing.T) {
			uid, err := metadata.NewUID(tc.kind)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(uid, tc.prefix) {
				t.Errorf("NewUID(%q) = %q, want prefix %q", tc.kind, uid, tc.prefix)
			}
			if got, want := len(uid), len(tc.prefix)+26; got != want {
				t.Errorf("NewUID(%q) length = %d bytes, want %d", tc.kind, got, want)
			}
		})
	}
}

func TestMatchesProcessHostLostRetirementContract(t *testing.T) {
	binding := metadata.ProcessBinding{
		PaneUID:     "pane-current",
		AgentUID:    "agent-current",
		Generation:  "generation-current",
		OperationID: "operation-current",
	}
	receipt := metadata.TerminationEvidence{
		PaneUID:        binding.PaneUID,
		AgentUID:       binding.AgentUID,
		Generation:     binding.Generation,
		OperationID:    binding.OperationID,
		Source:         metadata.TerminationSourceReconcile,
		Classification: metadata.TerminationUnknown,
		ObservedAt:     time.Date(2026, time.March, 4, 12, 0, 0, 0, time.UTC),
	}
	exitCode := 0
	with := func(edit func(*metadata.TerminationEvidence)) *metadata.TerminationEvidence {
		copy := receipt
		edit(&copy)
		return &copy
	}
	for _, tc := range []struct {
		name     string
		evidence *metadata.TerminationEvidence
		want     bool
	}{
		{"matching", &receipt, true},
		{"nil", nil, false},
		{"no-observation-time", with(func(r *metadata.TerminationEvidence) { r.ObservedAt = time.Time{} }), false},
		{"exit-code", with(func(r *metadata.TerminationEvidence) { r.ExitCode = &exitCode }), false},
		{"signal", with(func(r *metadata.TerminationEvidence) { r.Signal = "TERM" }), false},
		{"supervisor-source", with(func(r *metadata.TerminationEvidence) { r.Source = metadata.TerminationSourceSupervisor }), false},
		{"normal-classification", with(func(r *metadata.TerminationEvidence) { r.Classification = metadata.TerminationNormal }), false},
		{"other-operation", with(func(r *metadata.TerminationEvidence) { r.OperationID = "operation-other" }), false},
		{"other-generation", with(func(r *metadata.TerminationEvidence) { r.Generation = "generation-other" }), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := metadata.MatchesProcessHostLostRetirement(binding, tc.evidence); got != tc.want {
				t.Errorf("MatchesProcessHostLostRetirement() = %t, want %t", got, tc.want)
			}
		})
	}
}
