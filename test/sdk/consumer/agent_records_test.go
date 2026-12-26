package consumer_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// This separate GOWORK=off module uses only public imports and the same fixtures
// as the SDK tests. No live records, provider or tmux is used.
func TestExternalAgentRecordsConsumer(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"deletion-records.jsonl", "termination-receipts.jsonl", "agent-lifecycle-records.jsonl"} {
		b, err := os.ReadFile(filepath.Join("testdata", "agent-records", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	client, err := projmux.NewClient(projmux.Options{StateDir: root, ConfigDir: filepath.Join(root, "absent-config"), SocketPath: filepath.Join(root, "absent.sock")})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	request := core.ReadRecordsRequest{AgentUID: "agent-one"}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	var deletions core.DeletionRecords
	deletions, err = client.ReadDeletionRecords(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	// agent-one only asked for the second deletion, so that row does not match.
	wantDeletions := core.DeletionRecords{Skipped: 3, Records: []core.DeletionRecord{{
		SchemaVersion: 1, At: at, Operation: "delete-agent", OperationID: "op-delete", Via: "cli",
		Actor:    core.RecordActor{AgentUID: "agent-actor", PaneUID: "pane-actor", Basis: "process-chain"},
		Targets:  []core.DeletionRecordTarget{{Kind: "Agent", UID: "agent-one", Name: "one"}},
		Affected: []core.DeletionAffected{{Kind: "Agent", UID: "agent-one", Name: "one", Action: "deleted"}},
	}}}
	if !reflect.DeepEqual(deletions, wantDeletions) {
		t.Fatalf("deletions %+v, want %+v", deletions, wantDeletions)
	}

	var terminations core.TerminationRecords
	terminations, err = client.ReadTerminationRecords(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	code := 0
	wantTerminations := core.TerminationRecords{Skipped: 2, Records: []core.TerminationEvidence{{
		Source: core.TerminationSourceSupervisor, Classification: core.TerminationAbnormal, ObservedAt: at,
		PaneUID: "pane-one", AgentUID: "agent-one", Generation: "gen-one", ExitCode: &code, OperationID: "op-exit",
	}}}
	if !reflect.DeepEqual(terminations, wantTerminations) {
		t.Fatalf("terminations %+v, want %+v", terminations, wantTerminations)
	}

	var lifecycle core.AgentLifecycleRecords
	lifecycle, err = client.ReadAgentLifecycleRecords(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	requested := core.AgentLifecycleRecord{
		SchemaVersion: 1, At: at, Phase: "requested", Operation: "relaunch", OperationID: "op-life", Via: "cli",
		Actor:  core.RecordActor{AgentUID: "agent-actor", PaneUID: "pane-actor", Basis: "pane-chain"},
		Agent:  core.AgentLifecycleAgent{UID: "agent-one", Name: "one"},
		Before: core.AgentLifecycleRun{PaneUID: "pane-one", Generation: "gen-one"},
	}
	settled := requested
	settled.At, settled.Phase, settled.Result = at.Add(time.Second), "settled", "succeeded"
	settled.After = &core.AgentLifecycleRun{PaneUID: "pane-one", Generation: "gen-two"}
	wantLifecycle := core.AgentLifecycleRecords{Skipped: 2, Records: []core.AgentLifecycleRecord{requested, settled}}
	if !reflect.DeepEqual(lifecycle, wantLifecycle) {
		t.Fatalf("lifecycle %+v, want %+v", lifecycle, wantLifecycle)
	}
}
