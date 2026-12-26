package metadata

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAgentLifecycleRecordFormat(t *testing.T) {
	dir := t.TempDir()
	stateDir := func() (string, error) { return dir, nil }
	record := AgentLifecycleRecord{
		SchemaVersion: AgentLifecycleRecordSchemaVersion,
		At:            time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Phase:         AgentLifecycleRequested,
		Operation:     AgentLifecycleRelaunch,
		OperationID:   "op-1",
		Via:           AgentLifecycleViaCLI,
		Actor:         DeletionActor{Basis: "no-agent-ancestor"},
		Agent:         AgentLifecycleTarget{UID: "agent-1", Name: "one"},
		Before:        AgentLifecycleRun{PaneUID: "pane-1", Generation: "gen-1"},
	}
	var stderr bytes.Buffer
	if !RecordAgentLifecycle(stateDir, record, &stderr) {
		t.Fatalf("requested not written: %s", stderr.String())
	}
	record.Phase, record.After, record.Result = AgentLifecycleSettled, &AgentLifecycleRun{}, AgentLifecycleFailed
	if !RecordAgentLifecycle(stateDir, record, &stderr) || stderr.Len() != 0 {
		t.Fatalf("settled not written: %s", stderr.String())
	}
	path := filepath.Join(dir, AgentLifecycleRecordsFile)
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	head := `"operation":"relaunch","operationID":"op-1","via":"cli","actor":{"agentUID":"","paneUID":"","basis":"no-agent-ancestor"},"agent":{"uid":"agent-1","name":"one"},"before":{"paneUID":"pane-1","generation":"gen-1"}`
	want := "\n" + `{"schemaVersion":1,"at":"2026-01-02T03:04:05Z","phase":"requested",` + head + "}\n" +
		"\n" + `{"schemaVersion":1,"at":"2026-01-02T03:04:05Z","phase":"settled",` + head + `,"after":{"paneUID":"","generation":""},"result":"failed"}` + "\n"
	if string(got) != want {
		t.Fatalf("records =\n%s\nwant\n%s", got, want)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v %v", info.Mode(), err)
	}
}

func TestAgentLifecycleRecordThatCannotBeWritten(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, AgentLifecycleRecordsFile), 0o700); err != nil {
		t.Fatal(err)
	}
	stateDir := func() (string, error) { return dir, nil }
	var stderr bytes.Buffer
	if RecordAgentLifecycle(stateDir, AgentLifecycleRecord{OperationID: "op-1"}, &stderr) || stderr.String() != "agent lifecycle not recorded: append-failed\n" {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if RecordAgentLifecycle(stateDir, AgentLifecycleRecord{OperationID: "op-1"}, nil) {
		t.Fatal("unwritten record reported as written")
	}
}
