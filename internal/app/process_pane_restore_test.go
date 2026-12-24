package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	metadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// retiredPanelessRegistry stores a retired codex process Agent whose Pane row
// was deleted, with the retirement evidence of its last generation.
func retiredPanelessRegistry(t *testing.T) (string, *metadata.Store) {
	t.Helper()
	raw, err := os.ReadFile("../core/metadata/testdata/registry-v5-process.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var reg coremetadata.Registry
	if err = json.Unmarshal(raw, &reg); err != nil {
		t.Fatal(err)
	}
	pane, _ := reg.Pane("pane-02")
	activation := *pane.Status.Activation.Process
	binding := activation.Binding
	code := 0
	wait := &coremetadata.TerminationEvidence{Source: coremetadata.TerminationSourceSupervisor, Classification: coremetadata.TerminationNormal, ObservedAt: time.Date(2026, 8, 15, 10, 0, 0, 0, time.UTC), AgentUID: binding.AgentUID, PaneUID: binding.PaneUID, Generation: binding.Generation, OperationID: binding.OperationID, ExitCode: &code}
	pane.Status.LastTermination = wait
	pane.Status.Activation = coremetadata.PaneActivation{}
	agent, _ := reg.Agent("agent-01")
	agent.Status.Phase = coremetadata.PhaseOffline
	agent.Status.LastTermination = wait.Clone()
	if err = metadata.DefaultMutator().DeletePane(&reg, binding.PaneUID); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	store := metadata.NewStore(metadata.PathFor(state))
	if _, err = store.Update(func(working *coremetadata.Registry) error {
		*working = reg.Clone()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = mutationruntime.WriteProcessRetirement(store.Path(), activation, wait); err != nil {
		t.Fatal(err)
	}
	return state, store
}

// Evidence that goes after the Pane was read as restorable and before the commit
// refuses: the Agent is never left pane-less for the tmux path to take.
func TestCommitDeletedProcessPaneRefusesEvidenceGoneSinceItWasRead(t *testing.T) {
	state, store := retiredPanelessRegistry(t)
	c := &agentCommand{messagePaths: agentMessagePaths{registryPath: store.Path()}, loadRegistry: store.LoadReadOnly}
	read, err := store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if _, found := c.deletedProcessPane(read, "agent-01"); found != mutationruntime.DeletedProcessPaneRestorable {
		t.Fatalf("fixture: state = %v", found)
	}
	before, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(filepath.Join(state, "process-retirements")); err != nil {
		t.Fatal(err)
	}
	if _, err = c.commitDeletedProcessPane("agent-01"); err == nil || !strings.Contains(err.Error(), mutationruntime.ProcessResumeNotResumable) {
		t.Fatalf("commit after the evidence went = %v", err)
	}
	after, err := os.ReadFile(store.Path())
	if err != nil || string(after) != string(before) {
		t.Fatalf("a refusal changed the Registry: %v", err)
	}
}

// The commit answers from its own transaction: a row deleted again right after
// it is not read back as a pane-less Agent.
func TestCommitDeletedProcessPaneAnswersFromItsTransaction(t *testing.T) {
	_, store := retiredPanelessRegistry(t)
	c := &agentCommand{messagePaths: agentMessagePaths{registryPath: store.Path()}, loadRegistry: func() (coremetadata.Registry, error) {
		reg, err := store.LoadReadOnly()
		if err != nil {
			return reg, err
		}
		err = metadata.DefaultMutator().DeletePane(&reg, "pane-02")
		return reg, err
	}}
	registry, err := c.commitDeletedProcessPane("agent-01")
	if err != nil {
		t.Fatal(err)
	}
	if pane, ambiguous := processResumePane(registry, "agent-01"); ambiguous || pane == nil || pane.Metadata.UID != "pane-02" {
		t.Fatalf("committed registry holds no process Pane: %+v", pane)
	}
}
