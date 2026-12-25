package metadata

import (
	"encoding/json"
	"testing"
	"time"
)

// retiredProcessPane is processSchemaFixture after its provider exited: the
// Agent is Offline, holds a recorded conversation and its process Pane row.
func retiredProcessPane(t *testing.T) (Registry, ProcessBinding) {
	t.Helper()
	reg := processSchemaFixture(t)
	var binding ProcessBinding
	for i := range reg.Panes {
		pane := &reg.Panes[i]
		if pane.Spec.Runtime.EffectiveKind() != RuntimeProcess {
			continue
		}
		binding = pane.Status.ProcessSession.Binding
		code := 0
		wait := &TerminationEvidence{Source: TerminationSourceSupervisor, Classification: TerminationNormal, ObservedAt: time.Date(2026, 8, 15, 10, 0, 0, 0, time.UTC), AgentUID: binding.AgentUID, PaneUID: binding.PaneUID, Generation: binding.Generation, OperationID: binding.OperationID, ExitCode: &code}
		pane.Status.LastTermination = wait
		pane.Status.Activation = PaneActivation{}
		agent, _ := reg.Agent(binding.AgentUID)
		agent.Status.Phase = PhaseOffline
		agent.Status.LastTermination = wait.Clone()
		agent.Status.SessionRef = &AgentSessionRef{Provider: "codex", ObservedAt: wait.ObservedAt, Codex: &CodexSessionRef{ThreadID: "thread-one"}}
	}
	if err := reg.Validate(); err != nil {
		t.Fatal(err)
	}
	return reg, binding
}

func TestDeletedProcessPaneIsRecordedOnTheAgent(t *testing.T) {
	t.Parallel()
	reg, binding := retiredProcessPane(t)
	if err := testMutator(dirSet{"/srv/alpha": true}).DeletePane(&reg, binding.PaneUID); err != nil {
		t.Fatal(err)
	}
	// An annotation survives a build that does not know it; a field would not.
	raw := mustJSON(t, reg)
	var reread Registry
	if err := json.Unmarshal([]byte(raw), &reread); err != nil {
		t.Fatal(err)
	}
	agent, _ := reread.Agent(binding.AgentUID)
	if got := agent.Metadata.Annotations[AnnotationAgentProcessPane]; got != binding.PaneUID {
		t.Fatalf("record = %q, want %q", got, binding.PaneUID)
	}
}

func TestDeletedTmuxAgentPaneRecordsNothing(t *testing.T) {
	t.Parallel()
	mutator, reg, _, agentUID, paneUID := terminationFixture(t)
	if err := mutator.DeletePane(reg, paneUID); err != nil {
		t.Fatal(err)
	}
	agent, _ := reg.Agent(agentUID)
	if _, ok := agent.Metadata.Annotations[AnnotationAgentProcessPane]; ok {
		t.Fatal("a tmux Pane deletion recorded a process Pane")
	}
}

func TestRestoreProcessPane(t *testing.T) {
	t.Parallel()
	mutator := testMutator(dirSet{"/srv/alpha": true})
	reg, binding := retiredProcessPane(t)
	if err := mutator.DeletePane(&reg, binding.PaneUID); err != nil {
		t.Fatal(err)
	}
	before := mustJSON(t, reg)
	for name, change := range map[string]func(*ProcessBinding){
		"other Window":     func(b *ProcessBinding) { b.WindowUID = "window-other" },
		"other generation": func(b *ProcessBinding) { b.Generation = "gen-other" },
		"other Pane":       func(b *ProcessBinding) { b.PaneUID = "pane-other" },
	} {
		wrong := binding
		change(&wrong)
		if err := mutator.RestoreProcessPane(&reg, wrong, "restored"); err == nil || mustJSON(t, reg) != before {
			t.Fatalf("%s: restore = %v, registry changed = %t", name, err, mustJSON(t, reg) != before)
		}
	}
	if err := mutator.RestoreProcessPane(&reg, binding, "restored"); err != nil {
		t.Fatal(err)
	}
	pane, ok := reg.Pane(binding.PaneUID)
	if !ok || pane.Spec.Runtime.EffectiveKind() != RuntimeProcess || pane.Metadata.Name != "restored" ||
		pane.Status.ProcessSession.ThreadID != "thread-one" || pane.Status.ProcessSession.ResumeState != ProcessResumable {
		t.Fatalf("restored pane = %+v", pane)
	}
	agent, _ := reg.Agent(binding.AgentUID)
	if _, ok := agent.Metadata.Annotations[AnnotationAgentProcessPane]; ok || agent.Status.PaneRef != binding.PaneUID {
		t.Fatalf("restored Agent = %+v", agent)
	}
	after := mustJSON(t, reg)
	if err := mutator.RestoreProcessPane(&reg, binding, "again"); err == nil || mustJSON(t, reg) != after {
		t.Fatalf("second restore = %v", err)
	}
}

func TestAttachingATmuxPaneClearsTheProcessPaneRecord(t *testing.T) {
	t.Parallel()
	mutator := testMutator(dirSet{"/srv/alpha": true})
	reg, binding := retiredProcessPane(t)
	if err := mutator.DeletePane(&reg, binding.PaneUID); err != nil {
		t.Fatal(err)
	}
	if _, err := mutator.AttachAgentPane(&reg, binding.AgentUID, BootstrapPane{CWD: "/srv/alpha"}, "op-attach"); err != nil {
		t.Fatal(err)
	}
	agent, _ := reg.Agent(binding.AgentUID)
	if _, ok := agent.Metadata.Annotations[AnnotationAgentProcessPane]; ok {
		t.Fatal("an attached tmux Pane kept the process Pane record")
	}
}
