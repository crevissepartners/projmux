package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/persona"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestPersonaCLIAndSDKResultFieldContract(t *testing.T) {
	shared := map[string]string{
		"Action":               "action",
		"DryRun":               "dryRun",
		"Outcome":              "outcome",
		"AgentUID":             "agentUID",
		"AgentName":            "agentName",
		"Provider":             "provider",
		"Phase":                "phase",
		"Interaction":          "interaction",
		"PaneUID":              "paneUID,omitempty",
		"NewPaneUID":           "newPaneUID,omitempty",
		"CurrentPersona":       "currentPersona,omitempty",
		"CurrentPersonaDigest": "currentPersonaDigest,omitempty",
		"NewPersona":           "newPersona,omitempty",
		"NewPersonaDigest":     "newPersonaDigest,omitempty",
		"SystemPromptSnapshot": "systemPromptSnapshot",
		"Restart":              "restart",
		"ConfirmationRequired": "confirmationRequired",
		"Unchanged":            "unchanged",
	}
	cli := reflect.TypeFor[agentPersonaResult]()
	projection := reflect.TypeFor[mutationruntime.AgentPersonaProjection]()
	sdk := reflect.TypeFor[core.AgentPersonaResult]()
	if cli != projection || cli.NumField() != len(shared) || sdk.NumField() != len(shared)+2 {
		t.Fatalf("persona result shape changed: CLI %v (%d fields); SDK %v (%d fields)", cli, cli.NumField(), sdk, sdk.NumField())
	}
	for name, tag := range shared {
		c, cliOK := cli.FieldByName(name)
		s, sdkOK := sdk.FieldByName(name)
		if !cliOK || !sdkOK || c.Tag.Get("json") != tag || s.Tag.Get("json") != tag || c.Type.Kind() != s.Type.Kind() {
			t.Errorf("%s: CLI %v, SDK %v, want matching fields with JSON tag %q", name, c, s, tag)
		}
	}
	for _, tail := range []struct {
		name  string
		tag   string
		value reflect.Type
	}{
		{"Notices", "notices,omitempty", reflect.TypeFor[[]string]()},
		{"Recovery", "recovery,omitempty", reflect.TypeFor[string]()},
	} {
		field, ok := sdk.FieldByName(tail.name)
		if !ok || field.Type != tail.value || field.Tag.Get("json") != tail.tag {
			t.Errorf("SDK %s = %v, want %v with JSON tag %q", tail.name, field, tail.value, tail.tag)
		}
	}
}

func TestPersonaAttachRespectsExplicitWindowScope(t *testing.T) {
	f := newPersonaAttachFixture(t)
	addControlReadRoot(t, f.store)
	controlAgent, _ := f.store.registry.Agent("agt-home")
	controlAgent.Spec.Provider = "claude"
	controlAgent.Status.SessionRef = claudeConversationRef(personaResumeConversation)
	f.writePersona(t, "reviewer", personaResumeContent)

	socket := filepath.Join(t.TempDir(), "isolated.sock")
	before, annotations := f.store.snapshot(), f.agent(t).Metadata.Annotations
	for _, scope := range [][]string{
		{"uid:" + personaAttachAgent, "--window", "uid:win-home"},
		{"uid:agt-home", "--window", "uid:win-home"},
	} {
		args := append([]string{"persona", "attach"}, scope...)
		args = append(args, "--socket-path", socket, "--yes", "--", "reviewer")
		out, _, err := runRoute(t, f.command, args...)
		if err == nil || out != "" {
			t.Fatalf("scope %v: output=%q err=%v", scope, out, err)
		}
		if scope[0] == "uid:agt-home" {
			assertPersonaRefusalCause(t, err, personaReasonNoConversation)
			if !strings.Contains(err.Error(), "has no owning Project") {
				t.Fatalf("control-owned Window: %v", err)
			}
		} else {
			want := "--window uid:win-home agent uid:" + personaAttachAgent + " matched no agents"
			if !IsUsageError(err) || !strings.Contains(err.Error(), want) {
				t.Fatalf("out-of-scope Agent: %v, want usage error containing %q", err, want)
			}
		}
		f.assertNothingChanged(t, before, annotations)
	}

	args := []string{"persona", "attach", "uid:" + personaAttachAgent, "--project", "uid:prj-alpha", "--window", "uid:win-alpha-main", "--socket-path", socket, "-o", "json"}
	digest := persona.Digest([]byte(personaResumeContent))
	for _, dry := range []bool{true, false} {
		flag, outcome := "--yes", personaOutcomeRestarted
		if dry {
			flag, outcome = "--dry-run", personaOutcomeWouldRestart
		}
		out, _, err := runRoute(t, f.command, append(args, flag, "--", "reviewer")...)
		var result core.AgentPersonaResult
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatal(err)
		}
		if result.AgentUID != personaAttachAgent || result.DryRun != dry || result.Outcome != outcome || result.NewPersonaDigest != digest {
			t.Fatalf("scoped attach: %+v", result)
		}
		if dry {
			f.assertNothingChanged(t, before, annotations)
			continue
		}
		after := f.assertRestartedOnTheSameConversation(t, personaAttachPane)
		if got := metadata.PersonaAnnotationsOf(after); got.PersonaDigest != digest || got.Persona != "reviewer" || result.NewPaneUID != after.Status.PaneRef {
			t.Fatalf("attach result %+v, Registry annotations %+v", result, got)
		}
	}
}

func TestPersonaRunningWithoutSocketRestoresRecordedState(t *testing.T) {
	home := sdkAgentHome(t)
	relaunchProviderFence(t)
	root := t.TempDir()
	state, cfg := filepath.Join(root, "state", "projmux"), filepath.Join(root, "config", "projmux")
	t.Setenv("XDG_STATE_HOME", filepath.Dir(state))
	t.Setenv("XDG_CONFIG_HOME", filepath.Dir(cfg))
	socket := personaBoundaryAbsentSocket(t)
	executable := personaBoundaryExecutable(t)
	f := personaBoundaryDiskFixture(t, state, cfg, home, socket, executable, true)
	before := projectRegistry(t, state)
	old, _ := before.Agent(f.uid)
	check := func(err error, diagnostics, retry string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "exact tmux socket") || !strings.Contains(err.Error(), "persona annotations were restored") ||
			!strings.Contains(diagnostics, retry) {
			t.Fatalf("missing socket: error=%v diagnostics=%q", err, diagnostics)
		}
		current := projectRegistry(t, state)
		after, _ := current.Agent(f.uid)
		if after == nil || after.Status.Phase != metadata.PhaseRunning || after.Status.PaneRef != old.Status.PaneRef ||
			!after.Status.SessionRef.SameConversation(old.Status.SessionRef) || !reflect.DeepEqual(old.Metadata.Annotations, after.Metadata.Annotations) ||
			!reflect.DeepEqual(before.Panes, current.Panes) {
			t.Fatalf("failed stop altered Registry runtime or annotations: %+v", after)
		}
		if _, statErr := os.Lstat(socket); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("unexpected socket: %v", statErr)
		}
	}

	var stdout, stderr bytes.Buffer
	cli := sdkRelaunchCLI(t, state, cfg, socket, executable, home)
	err := cli.runPersona([]string{"attach", "uid:" + f.uid, "--yes", "--socket-path", socket, "-o", "json", "--", "reviewer"}, "persona", &stdout, &stderr)
	check(err, stderr.String(), "re-running the same command recovers:")
	if stdout.Len() != 0 {
		t.Fatalf("failed attach printed a success result: %q", stdout.String())
	}
	result, sdkErr := personaAppSDK(f, "attach", socket, false)
	check(sdkErr, strings.Join(result.Notices, "\n"), "call AttachAgentPersona again with that SocketPath")
	if sdkErr.Error() != err.Error() {
		t.Fatalf("refusal differs: CLI %v; SDK %v", err, sdkErr)
	}
}

func TestOfflinePersonaAttachRetainsDigestWhenResumeIsDisabled(t *testing.T) {
	home := sdkAgentHome(t)
	relaunchProviderFence(t)
	executable := personaBoundaryExecutable(t)
	for _, caller := range []string{"cli", "sdk"} {
		t.Run(caller, func(t *testing.T) {
			root := t.TempDir()
			state, cfg := filepath.Join(root, "state", "projmux"), filepath.Join(root, "config", "projmux")
			t.Setenv("XDG_STATE_HOME", filepath.Dir(state))
			t.Setenv("XDG_CONFIG_HOME", filepath.Dir(cfg))
			socket := personaBoundaryAbsentSocket(t)
			f := personaBoundaryDiskFixture(t, state, cfg, home, socket, executable, false)
			paths := config.Paths{ConfigDir: cfg, StateDir: state}
			if err := config.SaveAIEnabledAgentsFile(paths.AIEnabledAgentsFile(), []config.AIAgentProvider{"codex"}); err != nil {
				t.Fatal(err)
			}
			var err error
			var diagnostics string
			retry := "projmux agent resume uid:" + f.uid
			if caller == "cli" {
				cli := sdkRelaunchCLI(t, state, cfg, socket, executable, home)
				var out, stderr bytes.Buffer
				err = cli.runPersona([]string{"attach", "uid:" + f.uid, "--yes", "--socket-path", socket, "-o", "json", "--", "reviewer"}, "persona", &out, &stderr)
				if out.Len() != 0 {
					t.Fatalf("failed resume printed a success result: %q", out.String())
				}
				diagnostics = stderr.String()
			} else {
				var result core.AgentPersonaResult
				result, err = personaAppSDK(f, "attach", socket, false)
				diagnostics = strings.Join(result.Notices, "\n")
				retry = "call AttachAgentPersona again with that SocketPath"
			}
			if err == nil || !strings.Contains(err.Error(), "AI agent claude is disabled") ||
				!strings.Contains(diagnostics, retry) {
				t.Fatalf("disabled resume: error=%v diagnostics=%q", err, diagnostics)
			}
			reg := projectRegistry(t, state)
			after, ok := reg.Agent(f.uid)
			if !ok || after.Status.Phase != metadata.PhaseOffline || after.Status.PaneRef != "" {
				t.Fatalf("failed resume altered phase or created a Pane: %+v", after)
			}
			if got := metadata.PersonaAnnotationsOf(*after); got.Persona != "reviewer" || got.PersonaDigest != persona.Digest([]byte(personaResumeContent)) {
				t.Fatalf("failed resume did not retain the committed persona: %+v", got)
			}
			if _, err := os.Lstat(socket); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected socket: %v", err)
			}
		})
	}
}

func personaBoundaryExecutable(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture-projmux")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func personaBoundaryAbsentSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "pmx-persona-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(dir); err != nil {
			t.Error(err)
		}
	})
	return filepath.Join(dir, "absent.sock")
}

func personaBoundaryDiskFixture(t *testing.T, state, cfg, home, socket, executable string, running bool) personaAppFixture {
	t.Helper()
	ctx := context.Background()
	client, err := projmux.NewClient(projmux.Options{
		StateDir: state, ConfigDir: cfg, HomeDir: home, SocketPath: socket, ProjmuxExecutable: executable, DefaultShell: "/bin/sh",
	})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if _, err := client.CreateProject(ctx, core.CreateProjectRequest{Root: root, Name: "sample"}); err != nil {
		t.Fatal(err)
	}
	reg := projectRegistry(t, state)
	uid := seedSDKResumeAgent(t, state, reg.Windows[0].Metadata.UID, "claude", root, metadata.PhaseOffline)
	if running {
		if _, err := store.NewStore(store.PathFor(state)).Update(func(r *metadata.Registry) error {
			if _, err := store.DefaultMutator().AttachAgentPane(r, uid, metadata.BootstrapPane{Name: "running-pane", CWD: root}, "fixture"); err != nil {
				return err
			}
			a, _ := r.Agent(uid)
			a.Status.Interaction = metadata.AgentInteraction{Kind: metadata.InteractionIdle, ObservedAt: time.Now(), Source: string(metadata.InteractionSourceProviderHook)}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := persona.NewDefaultStore(config.Paths{ConfigDir: cfg, StateDir: state}).Write("reviewer", []byte(personaResumeContent)); err != nil {
		t.Fatal(err)
	}
	return personaAppFixture{state: state, config: cfg, uid: uid, client: client}
}
