package app

import (
	"testing"

	"github.com/crevissepartners/projmux/internal/diagnostics"
)

// Every machine-invoked route is named in the operations journal, so an error
// outcome says which command failed. Being named records no new successes and
// does not name the same word outside the internal namespace.
func TestInternalRoutesAreNamedInTheJournal(t *testing.T) {
	hidden := []string{
		"agent-question-outbox", "process-agent-launch", "process-agent-owner", "process-host-supervisor",
		"claude-endpoint-register", claudeEndpointHelperRoute, claudeEndpointWorkerRoute, claudeEndpointFinalizeRoute,
		claudeQuestionHookRoute, claudePermissionHookRoute, claudeQuestionPickerRoute,
		"claude-message-reply", "claude-message-boundary", agentMessageReleaseRoute,
		"codex-broker", "install-preflight", "install-replace", "install-residue",
	}
	for _, route := range hidden {
		class := diagnostics.Classify([]string{"internal", route})
		if class.Command != route || class.StateChanging {
			t.Errorf("internal %s classifies as %+v, want its own name and no recorded success", route, class)
		}
		if class := diagnostics.Classify([]string{route}); class.Command != "" {
			t.Errorf("%s is named without the internal namespace", route)
		}
	}
	for _, route := range internalSubcommands {
		if class := diagnostics.Classify([]string{"internal", route}); class.Command == "" {
			t.Errorf("internal %s is unnamed in the operations journal", route)
		}
	}
}
