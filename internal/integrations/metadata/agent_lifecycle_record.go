package metadata

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
)

const (
	AgentLifecycleRecordsFile         = "agent-lifecycle-records.jsonl"
	AgentLifecycleRecordSchemaVersion = 1
)

// AgentLifecyclePhase is which of an operation's two lines a record is.
type AgentLifecyclePhase string

const (
	// AgentLifecycleRequested is written before the operation changes anything.
	AgentLifecycleRequested AgentLifecyclePhase = "requested"
	// AgentLifecycleSettled is written once the operation is over.
	AgentLifecycleSettled AgentLifecyclePhase = "settled"
)

// The closed operation and result vocabularies. A restart that `agent persona`
// or `agent instructions` makes is recorded as a relaunch.
const (
	AgentLifecycleStop     = "stop"
	AgentLifecycleResume   = "resume"
	AgentLifecycleRelaunch = "relaunch"

	AgentLifecycleViaCLI = "cli"
	// AgentLifecycleViaAutomatic is projmux acting by itself; no one asked.
	AgentLifecycleViaAutomatic = "automatic"
	// AgentLifecycleViaMessage is a resume that a message to the Agent caused.
	AgentLifecycleViaMessage = "message"

	// The bases of the actor of a resume via message: the source route of the
	// Agent message, or operator input, which has no source Agent.
	AgentLifecycleBasisMessageSource   = "message-source"
	AgentLifecycleBasisMessageOperator = "message-operator"

	AgentLifecycleSucceeded = "succeeded"
	AgentLifecycleFailed    = "failed"
)

// AgentLifecycleNotRecordedDiagnosticFmt is the one stderr line of a record that
// cannot be written. Its tokens are the deletion record's.
const AgentLifecycleNotRecordedDiagnosticFmt = "agent lifecycle not recorded: %s\n"

// AgentLifecycleRecord is one line of agent-lifecycle-records.jsonl. The two
// lines of one operation share OperationID, Actor, Agent, Before, and Reason.
type AgentLifecycleRecord struct {
	SchemaVersion int                  `json:"schemaVersion"`
	At            time.Time            `json:"at"`
	Phase         AgentLifecyclePhase  `json:"phase"`
	Operation     string               `json:"operation"`
	OperationID   string               `json:"operationID"`
	Via           string               `json:"via"`
	Actor         DeletionActor        `json:"actor"`
	Agent         AgentLifecycleTarget `json:"agent"`
	Before        AgentLifecycleRun    `json:"before"`
	// Reason is the caller's own words, or the token projmux records for what
	// it stops itself; absent when none was given.
	Reason string `json:"reason,omitempty"`
	// After and Result are on the settled line only.
	After  *AgentLifecycleRun `json:"after,omitempty"`
	Result string             `json:"result,omitempty"`
}

// AgentLifecycleTarget is the Agent the operation acts on.
type AgentLifecycleTarget struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
}

// AgentLifecycleRun is the Agent's managed Pane and, for a process Agent, its
// generation. Both keys are always present and empty when there is none.
type AgentLifecycleRun struct {
	PaneUID    string `json:"paneUID"`
	Generation string `json:"generation"`
}

// RecordAgentLifecycle appends one record under stateDir. It is best effort: a
// record that cannot be written costs one line on stderr, and the result says
// whether it was written. A nil stderr drops the line, so that an operation
// whose first record failed is not told twice.
func RecordAgentLifecycle(stateDir func() (string, error), record AgentLifecycleRecord, stderr io.Writer) bool {
	report := func(token string) bool {
		if stderr != nil {
			_, _ = fmt.Fprintf(stderr, AgentLifecycleNotRecordedDiagnosticFmt, token)
		}
		return false
	}
	if stateDir == nil {
		return report(DeletionSkipStateDirUnavailable)
	}
	if strings.TrimSpace(record.OperationID) == "" {
		return report(DeletionSkipOperationIDMissing)
	}
	dir, err := stateDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return report(DeletionSkipStateDirUnavailable)
	}
	if token := appendRecordLine(filepath.Join(dir, AgentLifecycleRecordsFile), record); token != "" {
		return report(token)
	}
	return true
}
