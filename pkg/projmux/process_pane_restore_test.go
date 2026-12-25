package projmux

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// sdkDeletedPaneFixture stores a retired codex process Agent whose Pane row was
// deleted, with or without the retirement evidence of its last generation.
func sdkDeletedPaneFixture(t *testing.T, evidence bool) (*Client, string) {
	t.Helper()
	raw, err := os.ReadFile("../../internal/core/metadata/testdata/registry-v5-process.golden.json")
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
	if err = store.DefaultMutator().DeletePane(&reg, b.PaneUID); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	path := store.PathFor(state)
	if _, err = store.NewStore(path).Update(func(working *m.Registry) error {
		*working = reg.Clone()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if evidence {
		if err = mutationruntime.WriteProcessRetirement(path, activation, wait); err != nil {
			t.Fatal(err)
		}
	}
	client, err := NewClient(Options{ConfigDir: filepath.Join(state, "config"), StateDir: state, HomeDir: state})
	if err != nil {
		t.Fatal(err)
	}
	return client, path
}

func TestDeletedProcessPanePreviewsWriteNothing(t *testing.T) {
	for _, evidence := range []bool{true, false} {
		client, path := sdkDeletedPaneFixture(t, evidence)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		result, err := client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:agent-01", DryRun: true})
		if err != nil || result.Preview == nil || result.Preview.Resumable != evidence {
			t.Fatalf("evidence=%t: DryRun = %+v, %v", evidence, result.Preview, err)
		}
		prepared, _, err := client.PrepareRegistrySnapshot(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		items, err := client.PreviewResumeFromPrepared(ctx, prepared, core.PreviewResumeRequest{Refs: []string{"uid:agent-01"}})
		if err != nil || len(items) != 1 || items[0].Err != nil || items[0].Preview != *result.Preview {
			t.Fatalf("evidence=%t: prepared = %+v, %v", evidence, items, err)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(before) {
			t.Fatalf("evidence=%t: a preview changed the Registry: %v", evidence, err)
		}
	}
}

func TestDeletedProcessPaneWithoutEvidenceRefuses(t *testing.T) {
	client, path := sdkDeletedPaneFixture(t, false)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, resumeErr := client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:agent-01"})
	_, relaunchErr := client.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: "uid:agent-01"})
	_, dryErr := client.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: "uid:agent-01", DryRun: true})
	for _, err := range []error{resumeErr, relaunchErr, dryErr} {
		var refusal *Refusal
		if !errors.As(err, &refusal) || refusal.Code != Code(mutationruntime.ProcessResumeNotResumable) {
			t.Fatalf("refusal = %v", err)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("a refusal changed the Registry: %v", err)
	}
}

// underHeldRegistryLock runs call while another writer holds the Registry lock,
// runs meanwhile, then releases the lock after hold and returns what call did.
func underHeldRegistryLock(t *testing.T, path string, hold time.Duration, meanwhile func(), call func() error) error {
	t.Helper()
	held, release, released := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		_, _, err := store.NewStore(path).UpdateConvergent(func(*m.Registry) error {
			close(held)
			<-release
			return nil
		})
		released <- err
	}()
	<-held
	done := make(chan error, 1)
	go func() { done <- call() }()
	time.Sleep(hold)
	meanwhile()
	close(release)
	err := <-done
	if holderErr := <-released; holderErr != nil {
		t.Fatal(holderErr)
	}
	return err
}

func TestDeletedProcessPaneCommitRefusesEvidenceLostWhileWaiting(t *testing.T) {
	client, path := sdkDeletedPaneFixture(t, true)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	err = underHeldRegistryLock(t, path, 200*time.Millisecond, func() {
		if err := os.RemoveAll(filepath.Join(filepath.Dir(filepath.Dir(path)), "process-retirements")); err != nil {
			t.Error(err)
		}
	}, func() error { return client.commitDeletedProcessPane(context.Background(), "agent-01") })
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Code != Code(mutationruntime.ProcessResumeNotResumable) {
		t.Fatalf("commit after the evidence went = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("a refusal changed the Registry: %v", err)
	}
}

func TestDeletedProcessPaneCommitHonorsDeadlineWhileWaiting(t *testing.T) {
	client, path := sdkDeletedPaneFixture(t, true)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err = underHeldRegistryLock(t, path, 500*time.Millisecond, func() {}, func() error { return client.commitDeletedProcessPane(ctx, "agent-01") })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("commit past its deadline = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("an expired call changed the Registry: %v", err)
	}
}

func TestDeletedProcessPaneSettingsReportTheRelaunchHost(t *testing.T) {
	for _, evidence := range []bool{true, false} {
		client, path := sdkDeletedPaneFixture(t, evidence)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		read, err := client.ReadAgentSettings(ctx, core.ReadAgentSettingsRequest{AgentUIDs: []string{"agent-01"}})
		if err != nil || len(read.Agents) != 1 {
			t.Fatalf("evidence=%t: settings = %+v, %v", evidence, read, err)
		}
		prepared, _, err := client.PrepareRegistrySnapshot(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, current := read.Agents[0], prepared.RelaunchCurrentHost("agent-01")
		unproven := got.Unavailable == mutationruntime.ProcessResumeNotResumable
		want := "tmux"
		if evidence {
			want = "process"
		}
		if got.Host != want || current != want || unproven == evidence {
			t.Fatalf("evidence=%t: host = %q, current = %q, unavailable = %q", evidence, got.Host, current, got.Unavailable)
		}
		if _, _, restored := prepared.ProcessAgentPane("agent-01"); restored {
			t.Fatal("the prepared snapshot gained a Pane")
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(before) {
			t.Fatalf("evidence=%t: a read changed the Registry: %v", evidence, err)
		}
	}
}
