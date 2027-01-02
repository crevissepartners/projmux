package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	metadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// deletedPaneFixture stores a retired codex process Agent whose Pane row was
// deleted, with the retirement evidence of its last generation.
func deletedPaneFixture(t *testing.T) (string, m.Registry, m.ProcessActivation) {
	t.Helper()
	raw, err := os.ReadFile("../../../core/metadata/testdata/registry-v5-process.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var reg m.Registry
	if err = json.Unmarshal(raw, &reg); err != nil {
		t.Fatal(err)
	}
	pane, _ := reg.Pane("pane-02")
	activation := *pane.Status.Activation.Process
	b := activation.Binding
	code := 0
	wait := &m.TerminationEvidence{Source: m.TerminationSourceSupervisor, Classification: m.TerminationNormal, ObservedAt: time.Date(2026, 8, 15, 10, 0, 0, 0, time.UTC), AgentUID: b.AgentUID, PaneUID: b.PaneUID, Generation: b.Generation, OperationID: b.OperationID, ExitCode: &code}
	pane.Status.LastTermination = wait
	pane.Status.Activation = m.PaneActivation{}
	agent, _ := reg.Agent("agent-01")
	agent.Status.Phase = m.PhaseOffline
	agent.Status.LastTermination = wait.Clone()
	agent.Status.SessionRef = &m.AgentSessionRef{Provider: "codex", ObservedAt: wait.ObservedAt, Codex: &m.CodexSessionRef{ThreadID: "thread-one"}}
	if err = metadata.DefaultMutator().DeletePane(&reg, b.PaneUID); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "metadata", "registry.json")
	if _, err = metadata.NewStore(path).Update(func(working *m.Registry) error {
		*working = reg.Clone()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = WriteProcessRetirement(path, activation, wait); err != nil {
		t.Fatal(err)
	}
	return path, reg, activation
}

func encodedRegistry(t *testing.T, reg m.Registry) string {
	t.Helper()
	raw, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestProjectDeletedProcessPane(t *testing.T) {
	t.Parallel()
	witness := func(t *testing.T, path string, activation m.ProcessActivation) string {
		t.Helper()
		file, err := retirementPath(path, activation.Binding)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	unrecord := func(reg *m.Registry) {
		agent, _ := reg.Agent("agent-01")
		delete(agent.Metadata.Annotations, m.AnnotationAgentProcessPane)
	}
	for name, test := range map[string]struct {
		change func(t *testing.T, path string, reg *m.Registry, activation m.ProcessActivation)
		want   DeletedProcessPane
	}{
		"evidence pairs": {func(*testing.T, string, *m.Registry, m.ProcessActivation) {}, DeletedProcessPaneRestorable},
		// A build without the record deleted the Pane: the evidence is enough.
		"no record": {func(_ *testing.T, _ string, reg *m.Registry, _ m.ProcessActivation) { unrecord(reg) }, DeletedProcessPaneRestorable},
		"no evidence file": {func(t *testing.T, path string, _ *m.Registry, a m.ProcessActivation) {
			if err := os.Remove(witness(t, path, a)); err != nil {
				t.Fatal(err)
			}
		}, DeletedProcessPaneUnproven},
		"broken evidence file": {func(t *testing.T, path string, _ *m.Registry, a m.ProcessActivation) {
			if err := os.WriteFile(witness(t, path, a), []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
		}, DeletedProcessPaneUnproven},
		"last termination differs": {func(_ *testing.T, _ string, reg *m.Registry, _ m.ProcessActivation) {
			agent, _ := reg.Agent("agent-01")
			agent.Status.LastTermination.ObservedAt = agent.Status.LastTermination.ObservedAt.Add(time.Second)
		}, DeletedProcessPaneUnproven},
		"Agent in another Window": {func(_ *testing.T, _ string, reg *m.Registry, _ m.ProcessActivation) {
			agent, _ := reg.Agent("agent-01")
			agent.Metadata.OwnerRef = &m.OwnerRef{Kind: m.KindWindow, UID: "window-other"}
		}, DeletedProcessPaneUnproven},
		"record of an earlier Pane": {func(_ *testing.T, _ string, reg *m.Registry, _ m.ProcessActivation) {
			agent, _ := reg.Agent("agent-01")
			agent.Status.LastTermination.PaneUID = "pane-later"
		}, DeletedProcessPaneNone},
		"no record and no evidence": {func(t *testing.T, path string, reg *m.Registry, a m.ProcessActivation) {
			unrecord(reg)
			if err := os.Remove(witness(t, path, a)); err != nil {
				t.Fatal(err)
			}
		}, DeletedProcessPaneNone},
	} {
		t.Run(name, func(t *testing.T) {
			path, reg, activation := deletedPaneFixture(t)
			test.change(t, path, &reg, activation)
			before := encodedRegistry(t, reg)
			file, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			projected, state := ProjectDeletedProcessPane(reg, path, "agent-01")
			if state != test.want {
				t.Fatalf("state = %d, want %d", state, test.want)
			}
			panes := 0
			if test.want == DeletedProcessPaneRestorable {
				panes = 1
			}
			if got := len(projected.PanesOf("agent-01")); got != panes {
				t.Fatalf("projected panes = %d, want %d", got, panes)
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(file) || encodedRegistry(t, reg) != before {
				t.Fatalf("projection changed the Registry: %v", err)
			}
		})
	}
}

// Concurrent and repeated restores leave exactly one row. A resume that fails
// after the restore leaves that Offline row, and calling again keeps it.
func TestRestoreDeletedProcessPaneLeavesOnePane(t *testing.T) {
	t.Parallel()
	path, _, _ := deletedPaneFixture(t)
	var wait sync.WaitGroup
	failures := make([]error, 2)
	for i := range failures {
		wait.Go(func() { _, failures[i] = RestoreDeletedProcessPane(context.Background(), path, "agent-01") })
	}
	wait.Wait()
	repeated, repeatErr := RestoreDeletedProcessPane(context.Background(), path, "agent-01")
	if len(repeated.PanesOf("agent-01")) != 1 {
		t.Fatalf("committed panes = %+v", repeated.PanesOf("agent-01"))
	}
	for _, err := range append(failures, repeatErr) {
		if err != nil {
			t.Fatal(err)
		}
	}
	reg, err := metadata.NewStore(path).LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if panes := reg.PanesOf("agent-01"); len(panes) != 1 || panes[0].Metadata.UID != "pane-02" {
		t.Fatalf("panes = %+v", panes)
	}
}

// A pending Codex host transfer recovers the Agent itself: the deleted Pane is
// neither restored nor refused, with evidence or with the deletion record only.
func TestPendingCodexTransferLeavesTheDeletedPaneAlone(t *testing.T) {
	t.Parallel()
	path, reg, _ := deletedPaneFixture(t)
	journal := CodexHostTransferPath(filepath.Dir(filepath.Dir(path)), "agent-01")
	if err := os.MkdirAll(filepath.Dir(journal), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(journal, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if projected, state := ProjectDeletedProcessPane(reg, path, "agent-01"); state != DeletedProcessPaneNone || len(projected.PanesOf("agent-01")) != 0 {
		t.Fatalf("state = %v, panes = %+v", state, projected.PanesOf("agent-01"))
	}
	if _, err := RestoreDeletedProcessPane(context.Background(), path, "agent-01"); err == nil {
		t.Fatal("restored a Pane under a pending transfer")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("the Registry changed: %v", err)
	}
}

func TestDeletedProcessPaneRefusalNamesTheTmuxMove(t *testing.T) {
	t.Parallel()
	_, reg, _ := deletedPaneFixture(t)
	hint := "projmux agent relaunch uid:agent-01 --host tmux"
	err := DeletedProcessPaneRefusal(reg, "agent-01")
	if !errors.Is(err, processhost.ErrResumeRefused) || !strings.HasPrefix(err.Error(), ProcessResumeNotResumable+": ") || !strings.Contains(err.Error(), hint) {
		t.Fatalf("refusal = %v", err)
	}
	agent, _ := reg.Agent("agent-01")
	agent.Spec.Provider = "grok"
	if err = DeletedProcessPaneRefusal(reg, "agent-01"); strings.Contains(err.Error(), "tmux") {
		t.Fatalf("refusal = %v", err)
	}
	agent.Spec.Provider = "claude"
	// Without a recorded conversation the command would be refused too.
	agent.Status.SessionRef = nil
	if err = DeletedProcessPaneRefusal(reg, "agent-01"); strings.Contains(err.Error(), hint) {
		t.Fatalf("refusal = %v", err)
	}
}

func TestProjectDeletedAntigravityPane(t *testing.T) {
	path, reg, activation := deletedPaneFixture(t)
	b := activation.Binding
	const id = "01234567-89ab-4def-8123-456789abcdef"
	agent, _ := reg.Agent(b.AgentUID)
	agent.Spec.Provider = "antigravity"
	agent.Status.SessionRef = &m.AgentSessionRef{Provider: "antigravity", ObservedAt: agent.Status.LastTermination.ObservedAt, Antigravity: &m.AntigravitySessionRef{ConversationID: id}}
	projected, result := ProjectDeletedProcessPane(reg, path, b.AgentUID)
	pane, found := projected.Pane(b.PaneUID)
	if result != DeletedProcessPaneRestorable || !found || pane.Status.ProcessSession == nil || pane.Status.ProcessSession.SessionID != id || pane.Status.ProcessSession.Provider != "antigravity" || pane.Status.ProcessSession.ResumeState != m.ProcessResumable {
		t.Fatal(result, pane)
	}
}
