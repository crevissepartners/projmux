package projmux

import (
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// MatchesProcessWait reports whether receipt is the supervisor Wait of exactly
// the process generation binding names: a supervisor source with an observation
// time, the binding's Pane, Agent, generation and operation, and a coherent
// exit status and classification. It is the rule the CLI applies to decide that
// a generation has ended. A nil receipt is false. It reads nothing, grants no
// authority and does not check that binding is still current.
func MatchesProcessWait(binding core.ProcessBinding, receipt *core.TerminationEvidence) bool {
	if receipt == nil {
		return false
	}
	evidence := internalTerminationEvidence(*receipt)
	return metadata.MatchesProcessWait(metadata.ProcessBinding(binding), &evidence)
}

// internalTerminationEvidence copies every field as it is. A JSON round trip
// would rewrite invalid UTF-8 and so could change the judgment.
func internalTerminationEvidence(receipt core.TerminationEvidence) metadata.TerminationEvidence {
	return metadata.TerminationEvidence{
		Source:         metadata.TerminationSource(receipt.Source),
		Classification: metadata.TerminationClassification(receipt.Classification),
		ObservedAt:     receipt.ObservedAt,
		PaneUID:        receipt.PaneUID,
		AgentUID:       receipt.AgentUID,
		Generation:     receipt.Generation,
		ExitCode:       receipt.ExitCode,
		Signal:         receipt.Signal,
		OperationID:    receipt.OperationID,
	}
}
