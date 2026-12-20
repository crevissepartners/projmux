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

// TestCreateAgentLaneDialogueRefusalMatchesServices pins that the CLI's
// reply-only check, the services check, and the dialogue step of the shared
// lane judgment refuse the same requests with the same words, the same error
// class and the same stage.
func TestCreateAgentLaneDialogueRefusalMatchesServices(t *testing.T) {
	providers := []string{"codex", "claude", "antigravity"}
	payloads := [][]string{nil, {"hello"}}
	for _, provider := range providers {
		for _, enabled := range []bool{false, true} {
			for _, payload := range payloads {
				cli := requireClaudeDialogueMode(provider, enabled, payload)
				shared := (mutationruntime.AgentInputFields{}).RequireDialogueMode(provider, enabled, payload)
				settings := mutationruntime.AgentSettingsFlags{DialogueReplyOnly: enabled, Payload: payload}
				stage, judged := mutationruntime.JudgeCreateAgentLanes(mutationruntime.CreateAgentLanes{Spelling: "create agent", Provider: provider, Settings: &settings})
				if (cli == nil) != (shared == nil) || (cli == nil) != (judged == nil) {
					t.Fatalf("%s enabled=%v payload=%v: CLI = %v, services = %v, judgment = %v", provider, enabled, payload, cli, shared, judged)
				}
				if cli == nil {
					if stage != mutationruntime.CreateAgentLaneNone {
						t.Fatalf("%s enabled=%v payload=%v: passing judgment stage = %q", provider, enabled, payload, stage)
					}
					continue
				}
				if stage != mutationruntime.CreateAgentLaneDialogue {
					t.Fatalf("%s enabled=%v payload=%v: stage = %q, want the dialogue step", provider, enabled, payload, stage)
				}
				if cli.Error() != shared.Error() || cli.Error() != judged.Error() {
					t.Fatalf("%s enabled=%v payload=%v: CLI says %q, services says %q, judgment says %q", provider, enabled, payload, cli.Error(), shared.Error(), judged.Error())
				}
				if coremetadata.IsUsageError(cli) != coremetadata.IsUsageError(shared) || coremetadata.IsUsageError(judged) != coremetadata.IsUsageError(shared) {
					t.Fatalf("%s enabled=%v payload=%v: error classes differ", provider, enabled, payload)
				}
			}
		}
	}
	// The two requests a reply-only refusal is made of, named so a change to the
	// matrix above cannot drop them: a provider that is not Claude, and Claude
	// with a payload.
	if requireClaudeDialogueMode("codex", true, nil) == nil || requireClaudeDialogueMode("claude", true, []string{"hello"}) == nil {
		t.Fatal("reply-only on a non-Claude provider, or with a payload, must be refused")
	}
}
