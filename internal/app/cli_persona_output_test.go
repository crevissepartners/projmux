package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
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

const (
	personaAttachCLINotice = "projmux: agent persona attach is deprecated; use `projmux agent relaunch <agent-ref> --instructions <name>` instead.\n"
	personaDetachCLINotice = "projmux: agent persona detach is deprecated; use `projmux agent relaunch <agent-ref> --instructions none` instead.\n"
)

func TestCLIPersonaChangeArgvResults(t *testing.T) {
	isolateCallerContextCLI(t)
	f := newPersonaAttachFixture(t)
	addControlReadRoot(t, f.store)
	setPersonaArgvCaller(t, f, "agt-home", "pan-home-agent")
	active := insideTmux("pan-home-agent", "win-home")
	f.command.activeTarget, f.delete.activeTarget = active.lookup, active.lookup
	app := &App{agent: f.command, lookupEnv: f.command.lookupEnv}
	f.writePersona(t, "go-reviewer", personaResumeContent)
	f.setInteraction(metadata.InteractionInProgress)
	initial := f.store.registry.Clone()
	const digest = "sha256:8673c591e54fe8c2fa8acb372294f5409b3867f20d0581d1162a27a26b832289"
	const newPersona = `"newPersona":"go-reviewer","newPersonaDigest":"` + digest + `",`
	const currentPersona = `"currentPersona":"go-reviewer","currentPersonaDigest":"` + digest + `",`
	const target = `"agentUID":"agt-alpha-codex","agentName":"codex","provider":"claude","phase":"Running","interaction":"in_progress",`
	const policy = `"systemPromptSnapshot":"off","restart":true,"confirmationRequired":true,"unchanged":false}` + "\n"

	assertResult := func(stage, stdout, stderr string, err error, wantOut, wantErr string) {
		t.Helper()
		if err != nil || stdout != wantOut || stderr != wantErr {
			t.Fatalf("%s: err=%v\nstdout=%q\n  want=%q\nstderr=%q\n  want=%q", stage, err, stdout, wantOut, stderr, wantErr)
		}
	}
	assertRestart := func(oldPane string) metadata.Agent {
		t.Helper()
		agent := f.assertRestartedOnTheSameConversation(t, oldPane)
		if agent.Metadata.OwnerUID() != "win-alpha-main" || len(f.store.registry.Agents) != len(initial.Agents) {
			t.Fatalf("restart changed Agent ownership or count: owner=%q count=%d", agent.Metadata.OwnerUID(), len(f.store.registry.Agents))
		}
		if got := agent.Status.SessionRef.ConversationID(); got != "0b6f3f0e-6c2d-4c1e-9a55-7d1f2c3b4a59" {
			t.Fatalf("restart returned a different conversation: %q", got)
		}
		if got := f.deletes.boundTarget.Args(); !slices.Equal(got, []string{"-L", "isolated"}) {
			t.Fatalf("closed pane %q via %q, want -L isolated", oldPane, got)
		}
		return agent
	}

	stdout, stderr, err := runRoute(t, app, "agent", "persona", "attach", "uid:agt-alpha-codex",
		"--project", "uid:prj-alpha", "--window", "uid:win-alpha-main", "--dry-run", "--socket", "isolated", "-o", "json", "--", "go-reviewer")
	assertResult("dry run", stdout, stderr, err, `{"action":"attach","dryRun":true,"outcome":"would-restart",`+
		target+`"paneUID":"pan-alpha-codex",`+newPersona+policy, personaAttachCLINotice)
	assertPersonaArgvNoEffects(t, f, initial)

	stdout, stderr, err = runRoute(t, app, "agent", "persona", "attach", "uid:agt-alpha-codex",
		"--project", "uid:prj-alpha", "--window", "uid:win-alpha-main", "--yes", "--socket", "isolated", "-o", "json", "--", "go-reviewer")
	if err != nil {
		t.Fatalf("attach: stdout=%q stderr=%q err=%v", stdout, stderr, err)
	}
	attached := assertRestart("pan-alpha-codex")
	assertResult("attach", stdout, stderr, err, `{"action":"attach","dryRun":false,"outcome":"restarted",`+
		target+fmt.Sprintf(`"paneUID":"pan-alpha-codex","newPaneUID":%q,`, attached.Status.PaneRef)+newPersona+policy, personaAttachCLINotice)
	if name, gotDigest := attached.Metadata.Annotations["projmux.io/persona"], attached.Metadata.Annotations["projmux.io/persona-digest"]; name != "go-reviewer" || gotDigest != digest {
		t.Fatalf("attached persona = %q (%q), want go-reviewer (%s)", name, gotDigest, digest)
	}

	f.deletes.killed = nil
	f.deletes.boundTarget = tmuxTransport{}
	f.tmux.calls = nil
	stdout, stderr, err = runRoute(t, app, "agent", "persona", "detach", "uid:agt-alpha-codex",
		"--project", "uid:prj-alpha", "--window", "uid:win-alpha-main", "--yes", "--socket", "isolated", "-o", "json")
	if err != nil {
		t.Fatalf("detach: stdout=%q stderr=%q err=%v", stdout, stderr, err)
	}
	detached := assertRestart(attached.Status.PaneRef)
	assertResult("detach", stdout, stderr, err, `{"action":"detach","dryRun":false,"outcome":"restarted",`+
		target+fmt.Sprintf(`"paneUID":%q,"newPaneUID":%q,`, attached.Status.PaneRef, detached.Status.PaneRef)+currentPersona+policy, personaDetachCLINotice)
	for _, key := range []string{"projmux.io/persona", "projmux.io/persona-digest"} {
		if got, ok := detached.Metadata.Annotations[key]; ok {
			t.Fatalf("detach left annotation %s=%q", key, got)
		}
	}
	if active.calls != 0 {
		t.Fatalf("explicit Project argv consulted the active target %d times, want 0", active.calls)
	}
}

func TestCLIPersonaProjectArgvFromAnotherRoot(t *testing.T) {
	isolateCallerContextCLI(t)
	f := newPersonaAttachFixture(t)
	addControlReadRoot(t, f.store)
	setPersonaArgvCaller(t, f, "agt-home", "pan-home-agent")
	f.writePersona(t, "go-reviewer", personaResumeContent)
	app := &App{agent: f.command, lookupEnv: f.command.lookupEnv}

	for _, tc := range []struct {
		action      string
		wantPersona string
		notice      string
	}{
		{"attach", "go-reviewer", personaAttachCLINotice},
		{"detach", "", personaDetachCLINotice},
	} {
		oldPane := f.agent(t).Status.PaneRef
		args := []string{"agent", "persona", tc.action, "uid:agt-alpha-codex",
			"--project", "uid:prj-alpha", "--window", "uid:win-alpha-main", "--socket", "isolated", "--yes", "-o", "json"}
		if tc.action == "attach" {
			args = append(args, "--", "go-reviewer")
		}
		stdout, stderr, err := runRoute(t, app, args...)
		if err != nil || stderr != tc.notice || !strings.Contains(stdout, `"outcome":"restarted"`) {
			t.Fatalf("%s from another root: stdout=%q stderr=%q err=%v; want restarted", tc.action, stdout, stderr, err)
		}
		agent := f.assertRestartedOnTheSameConversation(t, oldPane)
		if got := agent.Metadata.Annotations["projmux.io/persona"]; got != tc.wantPersona {
			t.Fatalf("%s persona = %q, want %q", tc.action, got, tc.wantPersona)
		}
		f.deletes.killed = nil
		f.tmux.calls = nil
	}
}

func TestCLIPersonaControlSessionArgvRefusals(t *testing.T) {
	isolateCallerContextCLI(t)
	const attachError = "agent persona attach: agent/codex cannot be resumed: agent resume: window/home has no owning Project in the registry (persona-no-conversation); nothing was changed"
	for _, tc := range []struct {
		name        string
		argv        []string
		err, notice string
	}{
		{"dry run", []string{"agent", "persona", "attach", "uid:agt-home", "--window", "uid:win-home", "--dry-run", "--socket", "isolated", "-o", "json", "--", "go-reviewer"}, attachError, personaAttachCLINotice},
		{"attach", []string{"agent", "persona", "attach", "uid:agt-home", "--window", "uid:win-home", "--yes", "--socket", "isolated", "-o", "json", "--", "go-reviewer"}, attachError, personaAttachCLINotice},
		{"detach", []string{"agent", "persona", "detach", "uid:agt-home", "--window", "uid:win-home", "--yes", "--socket", "isolated", "-o", "json"},
			"agent persona detach: agent/codex cannot be resumed: agent resume: window/home has no owning Project in the registry (persona-no-conversation); nothing was changed", personaDetachCLINotice},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPersonaAttachFixture(t)
			addControlReadRoot(t, f.store)
			setPersonaArgvCaller(t, f, "agt-alpha-codex", "pan-alpha-codex")
			agent, _ := f.store.registry.Agent("agt-home")
			agent.Spec.Provider = "claude"
			agent.Status.SessionRef = claudeConversationRef(personaResumeConversation)
			f.writePersona(t, "go-reviewer", personaResumeContent)
			before := f.store.registry.Clone()
			active := insideTmux("pan-alpha-codex", "win-alpha-main")
			f.command.activeTarget, f.delete.activeTarget = active.lookup, active.lookup
			app := &App{agent: f.command, lookupEnv: f.command.lookupEnv}

			// App.Run adds the root's deprecation notice but returns the same
			// refusal the handler returns, before main prints the error.
			assertRefusal := func(boundary, stdout, stderr string, err error, wantStderr string) {
				t.Helper()
				if err == nil || !IsUsageError(err) || err.Error() != tc.err || stdout != "" || stderr != wantStderr {
					t.Fatalf("%s: stdout=%q stderr=%q err=%v; want empty stdout, stderr=%q, usage error=%q",
						boundary, stdout, stderr, err, wantStderr, tc.err)
				}
				assertPersonaRefusalCause(t, err, "persona-no-conversation")
				assertPersonaArgvNoEffects(t, f, before)
			}
			stdout, stderr, err := runRoute(t, f.command, tc.argv[1:]...)
			assertRefusal("handler", stdout, stderr, err, "")
			stdout, stderr, err = runRoute(t, app, tc.argv...)
			assertRefusal("App.Run", stdout, stderr, err, tc.notice)
			if active.calls != 0 {
				t.Fatalf("explicit ControlSession argv consulted the active target %d times, want 0", active.calls)
			}
		})
	}
}

// Give explicit argv an ambient caller Pane to ignore, not an absent target.
func setPersonaArgvCaller(t *testing.T, f *personaAttachFixture, agentUID, paneUID string) {
	t.Helper()
	const paneID = "%46"
	caller, ok := f.store.registry.Pane(paneUID)
	if !ok {
		t.Fatalf("missing caller Pane %q", paneUID)
	}
	caller.Status.Activation = selfTargetActivation(agentUID, paneID)
	if err := f.store.registry.Validate(); err != nil {
		t.Fatal(err)
	}
	f.env["TMUX_PANE"] = paneID
	f.self.paneUID = paneUID
	f.self.inside()
	f.delete.lookupEnv = f.command.lookupEnv
}

func assertPersonaArgvNoEffects(t *testing.T, f *personaAttachFixture, before metadata.Registry) {
	t.Helper()
	if !reflect.DeepEqual(f.store.registry, before) || f.store.transactions != 0 || f.store.writes != 0 {
		t.Fatalf("Registry changed or was opened for writing: transactions=%d writes=%d", f.store.transactions, f.store.writes)
	}
	if f.deletes.preflights != 0 || len(f.deletes.killed) != 0 || f.deletes.boundTarget.Present() {
		t.Fatalf("reached delete runtime: target=%+v preflights=%d killed=%+v", f.deletes.boundTarget, f.deletes.preflights, f.deletes.killed)
	}
	if len(f.tmux.calls) != 0 || len(f.launcher.bound) != 0 {
		t.Fatalf("reached resume runtime: tmux calls=%q bound=%+v", f.tmux.calls, f.launcher.bound)
	}
	if files := f.snapshotFiles(t); len(files) != 0 {
		t.Fatalf("wrote persona snapshots: %v", files)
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
