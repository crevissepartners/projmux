package metadata

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// TerminationReceiptsFile is the post-exit evidence journal of a state
// directory. The supervisor that writes it lives with the command code.
const TerminationReceiptsFile = "termination-receipts.jsonl"

// The record readers below take no lock and create nothing. They return rows in
// file order, a missing file reads as empty, and the second result counts the
// lines that were left out. Blank lines are the framing of the writers and are
// not counted. String values they do not know are kept as they are.

// ReadDeletionRecords reads the deletion records under stateDir. A line that
// does not decode or has another schema version is left out.
func ReadDeletionRecords(stateDir string) ([]DeletionRecord, int, error) {
	records, skipped, err := readRecordLines(filepath.Join(stateDir, DeletionRecordsFile), func(record DeletionRecord) bool {
		return record.SchemaVersion == DeletionRecordSchemaVersion
	})
	if err != nil {
		return nil, 0, fmt.Errorf("read deletion records: %w", err)
	}
	return records, skipped, nil
}

// ReadAgentLifecycleRecords reads the Agent lifecycle records under stateDir. A
// line that does not decode or has another schema version is left out.
func ReadAgentLifecycleRecords(stateDir string) ([]AgentLifecycleRecord, int, error) {
	records, skipped, err := readRecordLines(filepath.Join(stateDir, AgentLifecycleRecordsFile), func(record AgentLifecycleRecord) bool {
		return record.SchemaVersion == AgentLifecycleRecordSchemaVersion
	})
	if err != nil {
		return nil, 0, fmt.Errorf("read agent lifecycle records: %w", err)
	}
	return records, skipped, nil
}

// ReadTerminationReceipts reads the termination journal under stateDir. Its
// rows carry no schema version; a line that does not decode, or whose known
// fields all hold zero values, is left out. Convergence reads the journal on its
// own terms.
func ReadTerminationReceipts(stateDir string) ([]coremetadata.TerminationEvidence, int, error) {
	receipts, skipped, err := readRecordLines(filepath.Join(stateDir, TerminationReceiptsFile), func(receipt coremetadata.TerminationEvidence) bool {
		return !receipt.IsZero()
	})
	if err != nil {
		return nil, 0, fmt.Errorf("read termination receipts: %w", err)
	}
	return receipts, skipped, nil
}

func readRecordLines[T any](path string, known func(T) bool) ([]T, int, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- record file under the caller's state directory.
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var records []T
	skipped := 0
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var record T
		if json.Unmarshal(line, &record) != nil || !known(record) {
			skipped++
			continue
		}
		records = append(records, record)
	}
	return records, skipped, nil
}
