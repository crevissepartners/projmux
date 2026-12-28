package app

import (
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// TestCreateAgentLaneRefusalWordingMatchesServices pins that the CLI's own
// interactive-only refusal and the services refusal the shared lane judgment
// raises say the same thing, so the CLI moving onto the judgment changes no
// word and no error class.
func TestCreateAgentLaneRefusalWordingMatchesServices(t *testing.T) {
	spellings := []string{"create agent", "create claude", "create antigravity", "create codex"}
	providers := []string{"codex", "claude", "antigravity"}
	for _, spelling := range spellings {
		for _, provider := range providers {
			cli := requireInteractiveOnlyProvider(spelling, provider, resourceCreateFlags{interactiveOnly: true})
			shared := (mutationruntime.AgentInputFields{}).RequireInteractiveOnlyProvider(spelling, provider, true)
			if (cli == nil) != (shared == nil) {
				t.Fatalf("%s %s: CLI = %v, services = %v", spelling, provider, cli, shared)
			}
			if cli == nil {
				continue
			}
			if cli.Error() != shared.Error() {
				t.Fatalf("%s %s: CLI says %q, services says %q", spelling, provider, cli.Error(), shared.Error())
			}
			if coremetadata.IsUsageError(cli) != coremetadata.IsUsageError(shared) || !coremetadata.IsUsageError(shared) {
				t.Fatalf("%s %s: error classes differ: CLI usage %v, services usage %v", spelling, provider, coremetadata.IsUsageError(cli), coremetadata.IsUsageError(shared))
			}
		}
	}
	for _, provider := range providers {
		cli := requireInteractiveOnlyProvider("create agent", provider, resourceCreateFlags{})
		shared := (mutationruntime.AgentInputFields{}).RequireInteractiveOnlyProvider("create agent", provider, false)
		if cli != nil || shared != nil {
			t.Fatalf("%s without the flag: CLI = %v, services = %v", provider, cli, shared)
		}
	}
}
