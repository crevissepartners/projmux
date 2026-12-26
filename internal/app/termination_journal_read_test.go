package app

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// The reader the SDK uses returns the rows this package appends, as the
// journal's own read does.
func TestTerminationJournalRowsReadByRecordReader(t *testing.T) {
	stateDir := t.TempDir()
	journal := terminationJournal{path: filepath.Join(stateDir, terminationJournalFile)}
	code := 3
	receipt := coremetadata.TerminationEvidence{
		Source: coremetadata.TerminationSource("supervisor"), Classification: coremetadata.TerminationClassification("abnormal"),
		ObservedAt: time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC), PaneUID: "pane-one", AgentUID: "agent-one",
		Generation: "gen-one", ExitCode: &code, Signal: "term", OperationID: "op-one",
	}
	for range 2 {
		if err := journal.append(receipt); err != nil {
			t.Fatal(err)
		}
	}
	want, err := journal.read()
	if err != nil {
		t.Fatal(err)
	}
	got, skipped, err := intmetadata.ReadTerminationReceipts(stateDir)
	if err != nil || skipped != 0 || len(got) != 2 || !reflect.DeepEqual(got, want) {
		t.Fatalf("read %+v (%d skipped, %v), want %+v", got, skipped, err, want)
	}
}
