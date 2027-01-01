package core

import "time"

// ReadRecordsRequest selects the rows of one record read. An empty AgentUID
// returns every row.
type ReadRecordsRequest struct {
	AgentUID string
}

// DeletionRecords holds the deletion records in file order, both the deletions
// that were asked for and the automatic Agent removals. Skipped counts the
// lines of the whole file that were left out, whatever the request selected,
// excluding blank lines.
type DeletionRecords struct {
	Records []DeletionRecord
	Skipped int
}

// TerminationRecords holds the post-exit evidence rows in file order. Duplicate
// and stale deliveries are kept. Skipped counts as in DeletionRecords.
type TerminationRecords struct {
	Records []TerminationEvidence
	Skipped int
}

// AgentLifecycleRecords holds the recorded stops, resumes and relaunches in
// file order. Skipped counts as in DeletionRecords.
type AgentLifecycleRecords struct {
	Records []AgentLifecycleRecord
	Skipped int
}

// RecordActor is the Agent that asked for an operation, as far as it was
// proven. Empty uids do not mean that a human asked; Basis says what was read.
type RecordActor struct {
	AgentUID, PaneUID, Basis string
}

// DeletionRecord is one deletion record: what was named (Targets) and what was
// removed (Affected). Via is automatic for an Agent projmux removed by itself,
// with no actor uids. Targets and Affected are both empty on a row that only
// says that a recovery could not read which Agents it removed.
type DeletionRecord struct {
	SchemaVersion               int
	At                          time.Time
	Operation, OperationID, Via string
	Actor                       RecordActor
	Targets                     []DeletionRecordTarget
	Affected                    []DeletionAffected
	// Reason is the caller's own words, unverified; empty when none was given.
	Reason string
}

// DeletionRecordTarget is one resource a recorded deletion named.
type DeletionRecordTarget struct {
	Kind, UID, Name string
}

// AgentLifecycleRecord is one of the two lines of an operation, which share
// OperationID. Phase is requested or settled; a requested line can stay without
// a settled one. After and Result are on the settled line only. A resume that a
// message caused has Via message, a settled line alone, and the sender as Actor.
type AgentLifecycleRecord struct {
	SchemaVersion                      int
	At                                 time.Time
	Phase, Operation, OperationID, Via string
	Actor                              RecordActor
	Agent                              AgentLifecycleAgent
	Before                             AgentLifecycleRun
	After                              *AgentLifecycleRun
	Result                             string
	// Reason is the caller's own words, unverified, empty when none was given.
	// projmux writes idle-sleep on a stop it made by itself (Via automatic) and
	// stop-project on the stops of `stop project`.
	Reason string
}

// AgentLifecycleAgent is the Agent an operation acted on.
type AgentLifecycleAgent struct {
	UID, Name string
}

// AgentLifecycleRun is an Agent's managed Pane and, for a process Agent, its
// generation. Both are empty when there is none.
type AgentLifecycleRun struct {
	PaneUID, Generation string
}
