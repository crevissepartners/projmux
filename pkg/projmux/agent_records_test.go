package projmux_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func recordsClient(t *testing.T, root string) *projmux.Client {
	t.Helper()
	c, err := projmux.NewClient(projmux.Options{StateDir: root, ConfigDir: filepath.Join(root, "absent-config"), SocketPath: filepath.Join(root, "absent.sock")})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

type readRecords struct {
	Deletions    core.DeletionRecords
	Terminations core.TerminationRecords
	Lifecycle    core.AgentLifecycleRecords
}

func readAllRecords(t *testing.T, c *projmux.Client, agentUID string) readRecords {
	t.Helper()
	ctx, request := context.Background(), core.ReadRecordsRequest{AgentUID: agentUID}
	deletions, err := c.ReadDeletionRecords(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	terminations, err := c.ReadTerminationRecords(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	lifecycle, err := c.ReadAgentLifecycleRecords(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	return readRecords{Deletions: deletions, Terminations: terminations, Lifecycle: lifecycle}
}

// stateTree is every path under root with its mode, size, time and bytes.
func stateTree(t *testing.T, root string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		value := info.Mode().String() + " " + info.ModTime().Format(time.RFC3339Nano)
		if !entry.IsDir() {
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += " " + string(body)
		}
		tree[path] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// What the CORE writers append is what the SDK returns.
func TestAgentRecordsReturnWrittenValues(t *testing.T) {
	root := t.TempDir()
	stateDir := func() (string, error) { return root, nil }
	actor := store.DeletionActor{AgentUID: "agent-actor", PaneUID: "pane-actor", Basis: "process-chain"}
	deletion := store.NewDeletionRecord(store.DeletionOperationDeleteAgent, "op-delete", store.DeletionViaCLI, actor,
		[]store.DeletionTarget{{Kind: "Agent", UID: "agent-one", Name: "one"}},
		[]store.DeletionAffected{{Kind: "Pane", UID: "pane-one", Name: "p", Action: store.DeletionAffectedDeleted}})
	deletion.Reason = "task finished"
	var stderr bytes.Buffer
	store.RecordDeletion(stateDir, deletion, &stderr)
	requested := store.AgentLifecycleRecord{
		Reason:        "pause for review",
		SchemaVersion: store.AgentLifecycleRecordSchemaVersion, At: time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC),
		Phase: store.AgentLifecycleRequested, Operation: store.AgentLifecycleStop, OperationID: "op-stop",
		Via: store.AgentLifecycleViaCLI, Actor: actor,
		Agent:  store.AgentLifecycleTarget{UID: "agent-one", Name: "one"},
		Before: store.AgentLifecycleRun{PaneUID: "pane-one", Generation: "gen-one"},
	}
	settled := requested
	settled.Phase, settled.Result = store.AgentLifecycleSettled, store.AgentLifecycleFailed
	settled.After = &store.AgentLifecycleRun{}
	if !store.RecordAgentLifecycle(stateDir, requested, &stderr) || !store.RecordAgentLifecycle(stateDir, settled, &stderr) || stderr.Len() != 0 {
		t.Fatalf("records not written: %s", stderr.String())
	}

	got := readAllRecords(t, recordsClient(t, root), "")
	publicActor := core.RecordActor{AgentUID: "agent-actor", PaneUID: "pane-actor", Basis: "process-chain"}
	wantDeletion := core.DeletionRecord{
		SchemaVersion: 1, At: deletion.At, Operation: "delete-agent", OperationID: "op-delete", Via: "cli", Actor: publicActor,
		Targets:  []core.DeletionRecordTarget{{Kind: "Agent", UID: "agent-one", Name: "one"}},
		Affected: []core.DeletionAffected{{Kind: "Pane", UID: "pane-one", Name: "p", Action: "deleted"}},
		Reason:   "task finished",
	}
	wantRequested := core.AgentLifecycleRecord{
		Reason:        "pause for review",
		SchemaVersion: 1, At: requested.At, Phase: "requested", Operation: "stop", OperationID: "op-stop", Via: "cli", Actor: publicActor,
		Agent:  core.AgentLifecycleAgent{UID: "agent-one", Name: "one"},
		Before: core.AgentLifecycleRun{PaneUID: "pane-one", Generation: "gen-one"},
	}
	wantSettled := wantRequested
	wantSettled.Phase, wantSettled.Result, wantSettled.After = "settled", "failed", &core.AgentLifecycleRun{}
	if want := (core.DeletionRecords{Records: []core.DeletionRecord{wantDeletion}}); !reflect.DeepEqual(got.Deletions, want) {
		t.Fatalf("deletions %+v, want %+v", got.Deletions, want)
	}
	if want := (core.AgentLifecycleRecords{Records: []core.AgentLifecycleRecord{wantRequested, wantSettled}}); !reflect.DeepEqual(got.Lifecycle, want) {
		t.Fatalf("lifecycle %+v, want %+v", got.Lifecycle, want)
	}
	if !reflect.DeepEqual(got.Terminations, core.TerminationRecords{}) {
		t.Fatalf("terminations %+v without a file", got.Terminations)
	}
}

func TestAgentRecordsMissingBrokenAndUnknownRows(t *testing.T) {
	root := t.TempDir()
	c := recordsClient(t, root)
	// No file, not even a state directory, is an empty result.
	for _, client := range []*projmux.Client{c, recordsClient(t, filepath.Join(root, "absent"))} {
		if got := readAllRecords(t, client, ""); !reflect.DeepEqual(got, readRecords{}) {
			t.Fatalf("missing files %+v", got)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "absent")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a read created the state directory: %v", err)
	}
	for _, name := range []string{"deletion-records.jsonl", "termination-receipts.jsonl", "agent-lifecycle-records.jsonl"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "test", "sdk", "consumer", "testdata", "agent-records", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	before := stateTree(t, root)

	all := readAllRecords(t, c, "")
	if all.Deletions.Skipped != 3 || len(all.Deletions.Records) != 2 ||
		all.Terminations.Skipped != 2 || len(all.Terminations.Records) != 2 ||
		all.Lifecycle.Skipped != 2 || len(all.Lifecycle.Records) != 3 {
		t.Fatalf("counts %+v", all)
	}
	unknown := all.Deletions.Records[1]
	if unknown.Operation != "future-operation" || unknown.Via != "future-via" || unknown.Actor.Basis != "future-basis" || unknown.Affected[1].Action != "future-action" {
		t.Fatalf("unknown deletion values %+v", unknown)
	}
	if got := all.Terminations.Records[1]; got.Source != "future-source" || got.Classification != "future-classification" || got.ExitCode != nil {
		t.Fatalf("unknown termination values %+v", got)
	}
	if got := all.Lifecycle.Records[2]; got.Phase != "future-phase" || got.Operation != "future-operation" || got.Via != "future-via" || got.Actor.Basis != "future-basis" || got.Result != "future-result" || got.After != nil {
		t.Fatalf("unknown lifecycle values %+v", got)
	}

	// The filter matches targets or affected, never the actor; Skipped stays the
	// count of the whole file.
	two := readAllRecords(t, c, "agent-two")
	if len(two.Deletions.Records) != 1 || two.Deletions.Records[0].OperationID != "op-window" || two.Deletions.Skipped != 3 ||
		len(two.Terminations.Records) != 1 || len(two.Lifecycle.Records) != 1 {
		t.Fatalf("agent-two %+v", two)
	}
	actorOnly := readAllRecords(t, c, "agent-actor")
	if actorOnly.Deletions.Records != nil || actorOnly.Terminations.Records != nil || actorOnly.Lifecycle.Records != nil {
		t.Fatalf("filtered by actor %+v", actorOnly)
	}

	if after := stateTree(t, root); !reflect.DeepEqual(after, before) {
		t.Fatalf("a read changed the state directory: %v, want %v", after, before)
	}
}

// The rows of the automatic writers are deletion records too. A row that names
// nothing is returned only without an AgentUID.
func TestAgentRecordsReturnAutomaticRemovals(t *testing.T) {
	root := t.TempDir()
	stateDir := func() (string, error) { return root, nil }
	before := coremetadata.Registry{Agents: []coremetadata.Agent{{Metadata: coremetadata.ObjectMeta{UID: "agent-one", Name: "one"}}}}
	var stderr bytes.Buffer
	store.RecordAutomaticRemovals(stateDir, before, coremetadata.Registry{}, "project-fresh", &stderr)
	if stderr.Len() != 0 {
		t.Fatalf("automatic record: %s", stderr.String())
	}
	// Nothing provably removed, identities unreadable: an evidence row.
	store.RecordProtectionUnavailable(stateDir, before, before, &stderr)

	c := recordsClient(t, root)
	all := readAllRecords(t, c, "").Deletions
	if all.Skipped != 0 || len(all.Records) != 2 {
		t.Fatalf("all %+v", all)
	}
	removed, evidence := all.Records[0], all.Records[1]
	agent := []core.DeletionRecordTarget{{Kind: "Agent", UID: "agent-one", Name: "one"}}
	if removed.Via != "automatic" || removed.Operation != "project-fresh" || removed.Actor != (core.RecordActor{}) ||
		!reflect.DeepEqual(removed.Targets, agent) || len(removed.Affected) != 1 || removed.Affected[0].UID != "agent-one" {
		t.Fatalf("removal %+v", removed)
	}
	if evidence.Via != "automatic" || evidence.Operation != "registry-recovery-restore" ||
		evidence.Actor != (core.RecordActor{Basis: "protection-unavailable"}) || evidence.Targets != nil || evidence.Affected != nil {
		t.Fatalf("evidence %+v", evidence)
	}
	if one := readAllRecords(t, c, "agent-one").Deletions; !reflect.DeepEqual(one.Records, []core.DeletionRecord{removed}) {
		t.Fatalf("agent-one %+v", one)
	}
}

// A row longer than the CLI journal's line bound is still one row.
func TestAgentRecordsLongRow(t *testing.T) {
	root := t.TempDir()
	long := strings.Repeat("n", 128*1024)
	store.RecordDeletion(func() (string, error) { return root, nil }, store.NewDeletionRecord("delete-project", "op-long", store.DeletionViaCLI,
		store.DeletionActor{}, []store.DeletionTarget{{Kind: "Project", UID: "proj-one", Name: long}}, nil), nil)
	got, err := recordsClient(t, root).ReadDeletionRecords(context.Background(), core.ReadRecordsRequest{})
	if err != nil || got.Skipped != 0 || len(got.Records) != 1 || got.Records[0].Targets[0].Name != long {
		t.Fatalf("long row: %d records, %d skipped, %v", len(got.Records), got.Skipped, err)
	}
}

func TestAgentRecordsErrorsAndCancellation(t *testing.T) {
	root := t.TempDir()
	c := recordsClient(t, root)
	reads := map[string]func(context.Context) (any, error){
		"deletion-records.jsonl": func(ctx context.Context) (any, error) {
			return c.ReadDeletionRecords(ctx, core.ReadRecordsRequest{})
		},
		"termination-receipts.jsonl": func(ctx context.Context) (any, error) {
			return c.ReadTerminationRecords(ctx, core.ReadRecordsRequest{})
		},
		"agent-lifecycle-records.jsonl": func(ctx context.Context) (any, error) {
			return c.ReadAgentLifecycleRecords(ctx, core.ReadRecordsRequest{})
		},
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, read := range reads {
		// A directory where the file belongs cannot be read.
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
		got, err := read(context.Background())
		var pathErr *fs.PathError
		if !errors.As(err, &pathErr) || !reflect.ValueOf(got).IsZero() {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
		if got, err := read(cancelled); !errors.Is(err, context.Canceled) || !reflect.ValueOf(got).IsZero() {
			t.Fatalf("%s cancelled: %+v, %v", name, got, err)
		}
	}
}

// Every field of the CORE termination evidence reaches the SDK.
func TestTerminationRecordsCoverEveryField(t *testing.T) {
	if got, want := reflect.TypeFor[core.TerminationEvidence]().NumField(), reflect.TypeFor[coremetadata.TerminationEvidence]().NumField(); got != want {
		t.Fatalf("public termination evidence has %d fields, CORE %d", got, want)
	}
}
