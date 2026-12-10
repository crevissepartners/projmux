package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/persona"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestCLIPersonaJSONBytes(t *testing.T) {
	f := newPersonaAttachFixture(t)
	f.writePersona(t, "go-reviewer", personaResumeContent)
	digest := persona.Digest([]byte(personaResumeContent))
	for _, action := range []string{"attach", "detach"} {
		for _, dry := range []bool{true, false} {
			passed := t.Run(fmt.Sprintf("%s/dry=%t", action, dry), func(t *testing.T) {
				oldPane := f.agent(t).Status.PaneRef
				f.setInteraction(metadata.InteractionIdle)
				f.deletes.killed = nil
				f.tmux.calls = nil
				args := []string{"persona", action, "uid:" + personaAttachAgent, "--socket", "projmux", "-o", "json"}
				mode, outcome := "--dry-run", "would-restart"
				if !dry {
					mode, outcome = "--yes", "restarted"
					// A successful restart can still emit a real stop warning.
					f.command.paneDelete = failingStopRoute{route: f.delete, closes: true, stopErr: errors.New("fixture stop warning")}
				}
				args = append(args, mode)
				if action == "attach" {
					args = append(args, "go-reviewer")
				}
				stdout, stderr, err := runRoute(t, f.command, args...)
				if err != nil {
					t.Fatalf("persona: stdout=%q stderr=%q err=%v", stdout, stderr, err)
				}
				want := fmt.Sprintf(`{"action":%q,"dryRun":%t,"outcome":%q,"agentUID":"agt-alpha-codex","agentName":"codex","provider":"claude","phase":"Running","interaction":"idle","paneUID":%q`,
					action, dry, outcome, oldPane)
				if !dry {
					newPane := f.agent(t).Status.PaneRef
					if newPane == "" || newPane == oldPane {
						t.Fatalf("restart did not replace pane %q (got %q)", oldPane, newPane)
					}
					want += fmt.Sprintf(`,"newPaneUID":%q`, newPane)
				}
				if action == "attach" {
					want += fmt.Sprintf(`,"newPersona":"go-reviewer","newPersonaDigest":%q`, digest)
				} else {
					want += fmt.Sprintf(`,"currentPersona":"go-reviewer","currentPersonaDigest":%q`, digest)
				}
				want += ",\"systemPromptSnapshot\":\"off\",\"restart\":true,\"confirmationRequired\":false,\"unchanged\":false}\n"
				if stdout != want {
					t.Fatalf("stdout = %q\n   want = %q", stdout, want)
				}
				if dry && stderr != "" || !dry && !strings.Contains(stderr, "the Agent is resumed: fixture stop warning\n") {
					t.Fatalf("unexpected stderr: %q", stderr)
				}
			})
			if !passed {
				return // Later steps use this Agent's resulting state.
			}
		}
	}
}

func TestCLIPersonaRefusalMatchesSDK(t *testing.T) {
	for _, tc := range []struct {
		name, action, persona, code string
	}{
		{"codex attach", "attach", "go-reviewer", "codex-instructions-immutable"},
		{"codex detach", "detach", "", "codex-instructions-immutable"},
		{"unknown name", "attach", "absent", "persona-not-found"},
		{"invalid name", "attach", "-x", "persona-name-invalid"},
		{"no conversation", "attach", "go-reviewer", "persona-no-conversation"},
		{"control root attach", "attach", "go-reviewer", "persona-no-conversation"},
		{"control root detach", "detach", "", "persona-no-conversation"},
	} {
		for _, dry := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/dry=%t", tc.name, dry), func(t *testing.T) {
				f := newPersonaAttachFixture(t)
				ref, project, window := "uid:"+personaAttachAgent, "uid:prj-alpha", "uid:win-alpha-main"
				a, _ := f.store.registry.Agent(personaAttachAgent)
				switch tc.name {
				case "codex attach", "codex detach":
					a.Spec.Provider = "codex"
					a.Status.SessionRef = codexConversationRef(resumeFixtureConversation)
				case "no conversation":
					a.Status.SessionRef = nil
				case "control root attach", "control root detach":
					addControlReadRoot(t, f.store)
					control, _ := f.store.registry.Agent("agt-home")
					control.Spec.Provider = "claude"
					control.Status.SessionRef = claudeConversationRef(personaResumeConversation)
					ref, project, window = "uid:agt-home", "", "uid:win-home"
				}
				// The SDK and CLI get the same stored Registry and persona root.
				state, _, _ := renameState(t, f.store.registry)
				cfg := t.TempDir()
				ps := persona.NewStore(cfg, state)
				if _, err := ps.Write("go-reviewer", []byte(personaResumeContent)); err != nil {
					t.Fatal(err)
				}
				f.command.personaStore = func() (persona.Store, error) { return ps, nil }
				socket := filepath.Join(t.TempDir(), "absent.sock")
				client, err := projmux.NewClient(projmux.Options{StateDir: state, ConfigDir: cfg, HomeDir: t.TempDir(), SocketPath: socket})
				if err != nil {
					t.Fatal(err)
				}
				mode := "--yes"
				if dry {
					mode = "--dry-run"
				}
				args := []string{"persona", tc.action, ref, "--window", window, "--socket-path", socket, "-o", "json", mode}
				if project != "" {
					args = append(args, "--project", project)
				}
				if tc.action == "attach" {
					args = append(args, "--", tc.persona)
				}
				stdout, _, cliErr := runRoute(t, f.command, args...)
				if !IsUsageError(cliErr) || stdout != "" {
					t.Fatalf("CLI stdout=%q err=%v; want a refusal and no JSON result", stdout, cliErr)
				}
				var sdkErr error
				if tc.action == "attach" {
					_, sdkErr = client.AttachAgentPersona(context.Background(), core.AttachAgentPersonaRequest{
						Ref: ref, Project: project, Window: window, Persona: tc.persona, DryRun: dry, Confirm: !dry,
					})
				} else {
					_, sdkErr = client.DetachAgentPersona(context.Background(), core.DetachAgentPersonaRequest{
						Ref: ref, Project: project, Window: window, DryRun: dry, Confirm: !dry,
					})
				}
				var refusal *projmux.Refusal
				if !errors.As(sdkErr, &refusal) || string(refusal.Code) != tc.code {
					t.Fatalf("SDK refusal = %v, want code %q", sdkErr, tc.code)
				}
				assertPersonaRefusalCause(t, cliErr, tc.code)
				want := sdkErr.Error()
				if ref == "uid:agt-home" && !strings.Contains(want, "window/home has no owning Project in the registry") {
					t.Fatalf("control-owned Agent refusal = %q; want owning Project refusal", want)
				}
				if tc.name == "invalid name" {
					// SDK request validation returns the core name error directly;
					// the CLI uses the persona alias and adds its command context.
					const sdkName = `persona-name-invalid: instructions "-x" must not start with "." or "-"`
					if want != sdkName {
						t.Fatalf("SDK invalid name = %q, want %q", want, sdkName)
					}
					want = `agent persona attach: persona-name-invalid: persona "-x" must not start with "." or "-"; nothing was changed`
				}
				if cliErr.Error() != want {
					t.Fatalf("CLI refusal = %q, want %q", cliErr.Error(), want)
				}
			})
		}
	}
}
