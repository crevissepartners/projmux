package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/hooks"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

type resumeDryRunFixture struct {
	state, uid string
	command    *agentCommand
	client     *projmux.Client
	binding    coremetadata.ProcessBinding
}

// newResumeDryRunFixture stores one retired process Claude Agent that change may
// alter, and puts provider and tmux stand-ins that record any start on PATH.
func newResumeDryRunFixture(t *testing.T, change func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane)) resumeDryRunFixture {
	t.Helper()
	reg := processResumeQueryFixture(t)
	candidate := listResumableProcessAgents(reg, processResumeFilter{})[0]
	uid, binding := candidate.Agent.Metadata.UID, candidate.Record.Binding
	if change != nil {
		agent, _ := reg.Agent(uid)
		pane, _ := reg.Pane(binding.PaneUID)
		change(&reg, agent, pane)
	}
	state := t.TempDir()
	path := store.PathFor(state)
	raw, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	started := filepath.Join(bin, "started")
	for _, name := range []string{"claude", "codex", "tmux"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho \"$0\" >>'"+started+"'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Cleanup(func() {
		if _, err := os.Stat(started); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a provider or tmux was started: %v", err)
		}
	})
	command := &agentCommand{messagePaths: agentMessagePaths{registryPath: path}, loadRegistry: func() (coremetadata.Registry, error) {
		return store.NewStore(path).LoadDegradedReadOnly()
	}}
	return resumeDryRunFixture{state: state, uid: uid, command: command, client: projectClient(t, state), binding: binding}
}

func (f resumeDryRunFixture) previews(t *testing.T, policy core.ResumeHostLostPolicy) (core.AgentResumePreview, core.AgentResumePreview) {
	t.Helper()
	before := deferredStateFiles(t, f.state)
	stdout, stderr, err := runRoute(t, f.command, "resume", "uid:"+f.uid, "--dry-run", "-o", "json")
	if err != nil || stderr != "" {
		t.Fatalf("CLI dry-run: %v %q", err, stderr)
	}
	var cli core.AgentResumePreview
	if err := json.Unmarshal([]byte(stdout), &cli); err != nil {
		t.Fatalf("CLI dry-run output %q: %v", stdout, err)
	}
	result, err := f.client.ResumeAgent(context.Background(), core.ResumeAgentRequest{Ref: "uid:" + f.uid, DryRun: true, HostLost: policy})
	if err != nil || result.Preview == nil {
		t.Fatalf("SDK DryRun: %+v %v", result, err)
	}
	preview := *result.Preview
	result.Preview = nil
	if !reflect.DeepEqual(result, core.ResumeAgentResult{}) {
		t.Fatalf("SDK DryRun reported a committed result: %+v", result)
	}
	if after := deferredStateFiles(t, f.state); !reflect.DeepEqual(before, after) {
		t.Fatalf("preview effects:\nbefore %q\nafter  %q", before, after)
	}
	return cli, preview
}

// goneProcessOwner records a running generation whose host and child are the
// test process's pid with another birth, which the kernel proves absent.
func goneProcessOwner(t *testing.T, suffix string) func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane) {
	t.Helper()
	identity, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	identity.Start += suffix
	return func(_ *coremetadata.Registry, agent *coremetadata.Agent, pane *coremetadata.Pane) {
		b := pane.Status.ProcessSession.Binding
		pane.Status.ProcessSession.ResumeState = coremetadata.ProcessResumeUnknown
		pane.Status.Activation = coremetadata.PaneActivation{Kind: coremetadata.RuntimeProcess, Generation: b.Generation, AgentUID: b.AgentUID, OperationID: b.OperationID,
			Process: &coremetadata.ProcessActivation{Binding: b, HostProcess: identity, Child: identity}}
		agent.Status.Phase = coremetadata.PhaseRunning
	}
}

func TestResumeDryRunIsTheSameInCLIAndSDKAndWritesNothing(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*testing.T) func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane)
		claim  bool
		want   core.AgentResumePreview
	}{
		{name: "claude needs a prompt", want: core.AgentResumePreview{Resumable: true, ConversationID: "session", PromptRequired: true}},
		{name: "codex is resumable without a prompt", change: func(*testing.T) func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane) {
			return func(_ *coremetadata.Registry, agent *coremetadata.Agent, pane *coremetadata.Pane) {
				agent.Spec.Provider, agent.Status.SessionRef = aiModeCodex, nil
				record := pane.Status.ProcessSession
				record.Provider, record.SessionID, record.ThreadID, record.Pending = aiModeCodex, "", "thread", nil
			}
		}, want: core.AgentResumePreview{Resumable: true, ConversationID: "thread"}},
		{name: "live claim", claim: true, want: core.AgentResumePreview{Code: processResumeOwned, ConversationID: "session"}},
		{name: "host lost", change: func(t *testing.T) func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane) {
			return goneProcessOwner(t, "-gone")
		}, want: core.AgentResumePreview{Resumable: true, ConversationID: "session", HostLost: true, PromptRequired: true}},
		{name: "live owner", change: func(t *testing.T) func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane) {
			return goneProcessOwner(t, "")
		}, want: core.AgentResumePreview{Code: processResumeOwned, ConversationID: "session"}},
		{name: "not resumable", change: func(*testing.T) func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane) {
			return func(_ *coremetadata.Registry, _ *coremetadata.Agent, pane *coremetadata.Pane) {
				pane.Status.ProcessSession.ResumeState = coremetadata.ProcessResumeUnknown
			}
		}, want: core.AgentResumePreview{Code: processResumeNotResumable, ConversationID: "session"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var change func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane)
			if test.change != nil {
				change = test.change(t)
			}
			f := newResumeDryRunFixture(t, change)
			if test.claim {
				identity, _, err := localipc.Process(os.Getpid())
				if err != nil {
					t.Fatal(err)
				}
				path := f.command.deferredClaimPath(f.uid)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := writeDeferredClaim(path, deferredClaimRecord{Version: 1, Agent: f.uid, Binding: f.binding, Provider: aiModeClaude, Session: "session", Process: identity, Nonce: "nonce"}); err != nil {
					t.Fatal(err)
				}
			}
			cli, sdk := f.previews(t, "")
			if cli != sdk {
				t.Fatalf("CLI %+v\nSDK %+v", cli, sdk)
			}
			want := test.want
			want.AgentUID, want.Reason = f.uid, cli.Reason
			if err := copyResumeBinding(f.binding, &want.Binding); err != nil {
				t.Fatal(err)
			}
			if cli != want || cli.Resumable != (cli.Reason == "") {
				t.Fatalf("preview %+v\nwant    %+v", cli, want)
			}

			// The resume itself reaches the same judgement on the same state:
			// an admitted Agent gets past it to the unconfigured creator, and a
			// refused one stops with the preview's reason.
			request, err := newProcessAgentResumeRequest(processAgentResumeOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: f.uid}, allowHostLost: true, Prompt: processResumeFirstFrame{Kind: "user", Text: "continue"}})
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.command.resumeProcessAgent(context.Background(), request)
			if cli.Resumable {
				if err == nil || !strings.HasPrefix(err.Error(), "process-host-unavailable") {
					t.Fatalf("admitted preview, resume: %v", err)
				}
			} else if err == nil || err.Error() != cli.Reason {
				t.Fatalf("refused preview %q, resume: %v", cli.Reason, err)
			}
		})
	}
}

func copyResumeBinding(source coremetadata.ProcessBinding, target *core.ProcessBinding) error {
	raw, err := json.Marshal(source)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

func TestResumeDryRunHonorsSDKPolicyAndBinding(t *testing.T) {
	ctx := context.Background()
	t.Run("require on a retired Agent", func(t *testing.T) {
		f := newResumeDryRunFixture(t, nil)
		result, err := f.client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:" + f.uid, DryRun: true, Detach: true, HostLost: core.ResumeHostLostRequire})
		if err != nil || result.Preview == nil || result.Preview.Resumable || result.Preview.Code != processResumeNotResumable {
			t.Fatalf("require: %+v %v", result.Preview, err)
		}
	})
	t.Run("refuse on a lost owner", func(t *testing.T) {
		f := newResumeDryRunFixture(t, goneProcessOwner(t, "-gone"))
		result, err := f.client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:" + f.uid, DryRun: true, HostLost: core.ResumeHostLostRefuse})
		if err != nil || result.Preview == nil || result.Preview.Resumable || result.Preview.HostLost {
			t.Fatalf("refuse: %+v %v", result.Preview, err)
		}
	})
	t.Run("refusals", func(t *testing.T) {
		f := newResumeDryRunFixture(t, nil)
		before := deferredStateFiles(t, f.state)
		for name, test := range map[string]struct {
			request core.ResumeAgentRequest
			code    projmux.Code
		}{
			"changed binding": {core.ResumeAgentRequest{Binding: core.ProcessBinding{Generation: "other"}}, projmux.CodeResumePlanInvalid},
			"prompt":          {core.ResumeAgentRequest{Prompt: "continue"}, projmux.CodeResumeRequestInvalid},
			"model":           {core.ResumeAgentRequest{Model: "model"}, projmux.CodeResumeRequestInvalid},
			"wait for peer":   {core.ResumeAgentRequest{WaitForPeer: true}, projmux.CodeResumeRequestInvalid},
			"unknown policy":  {core.ResumeAgentRequest{HostLost: "other"}, projmux.CodeResumeRequestInvalid},
			"relative socket": {core.ResumeAgentRequest{SocketPath: "socket"}, projmux.CodeResumeRequestInvalid},
			"absolute socket": {core.ResumeAgentRequest{SocketPath: "/socket"}, projmux.CodeResumeRequestInvalid},
		} {
			request := test.request
			request.Ref, request.DryRun = "uid:"+f.uid, true
			result, err := f.client.ResumeAgent(ctx, request)
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || refusal.Code != test.code || result.Preview != nil {
				t.Errorf("%s: %+v %v", name, result.Preview, err)
			}
		}
		for _, args := range [][]string{{"--model", "model"}, {"--effort", "low"}, {"--wait-for-peer"}, {"--dialogue-reply-only"}, {"-o", "receipt"}, {"--", "continue"}} {
			stdout, _, err := runRoute(t, f.command, append([]string{"resume", "uid:" + f.uid, "--dry-run"}, args...)...)
			if err == nil || stdout != "" {
				t.Errorf("%q: %q %v", args, stdout, err)
			}
		}
		stdout, _, err := runRoute(t, f.command, "resume", "uid:"+f.uid, "--dry-run")
		if err != nil || !strings.Contains(stdout, "resumable=true") || !strings.HasSuffix(stdout, "dry-run: nothing was changed\n") {
			t.Errorf("text preview: %q %v", stdout, err)
		}
		if after := deferredStateFiles(t, f.state); !reflect.DeepEqual(before, after) {
			t.Fatalf("effects:\nbefore %q\nafter  %q", before, after)
		}
	})
}

func TestResumeDryRunRefusesUnresolvedAndTmuxAgents(t *testing.T) {
	ctx := context.Background()
	t.Run("unresolved Agent", func(t *testing.T) {
		f := newResumeDryRunFixture(t, nil)
		stdout, _, cliErr := runRoute(t, f.command, "resume", "uid:agent-missing", "--dry-run", "-o", "json")
		result, sdkErr := f.client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:agent-missing", DryRun: true})
		if cliErr == nil || sdkErr == nil || stdout != "" || result.Preview != nil || cliErr.Error() != sdkErr.Error() {
			t.Fatalf("CLI %q %v, SDK %v", stdout, cliErr, sdkErr)
		}
	})
	t.Run("tmux Agent", func(t *testing.T) {
		f := newResumeDryRunFixture(t, func(reg *coremetadata.Registry, agent *coremetadata.Agent, _ *coremetadata.Pane) {
			tmuxAgentRegistry(reg, agent.Metadata.UID)
		})
		before := deferredStateFiles(t, f.state)
		stdout, _, cliErr := runRoute(t, f.command, "resume", "uid:"+f.uid, "--dry-run")
		if cliErr == nil || stdout != "" || !strings.Contains(cliErr.Error(), "--dry-run supports only process Agents") {
			t.Fatalf("CLI: %q %v", stdout, cliErr)
		}
		_, err := f.client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:" + f.uid, DryRun: true})
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != projmux.CodeResumeRequestInvalid {
			t.Fatalf("SDK: %v", err)
		}
		if after := deferredStateFiles(t, f.state); !reflect.DeepEqual(before, after) {
			t.Fatalf("effects:\nbefore %q\nafter  %q", before, after)
		}
	})
}

// The dry-run promise covers the whole invocation: the legacy hook migration
// before dispatch and the question owner recovery after it stay off.
func TestResumeDryRunWritesNothingAroundTheCommand(t *testing.T) {
	f := newResumeDryRunFixture(t, nil)
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("PROJMUX_CWD", project)
	script := filepath.Join(project, ".projmux", "post-create")
	if err := os.MkdirAll(filepath.Dir(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho legacy\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	legacyHookMigrationOnce = sync.Once{}
	t.Cleanup(func() { legacyHookMigrationOnce.Do(func() {}) })

	before := deferredStateFiles(t, project)
	app := New()
	app.agent = f.command
	starts := 0
	app.questionOutboxRecovery = func([]string) { starts++ }
	for _, test := range []struct {
		args []string
		ok   bool
	}{
		{[]string{"uid:" + f.uid, "--dry-run"}, true},
		{[]string{"--", "uid:" + f.uid, "--dry-run"}, true},
		{[]string{"-o", "json", "--", "uid:" + f.uid, "--dry-run"}, true},
		{[]string{"uid:agent-missing", "--dry-run"}, false},
		{[]string{"uid:" + f.uid, "--dry-run", "--unknown"}, false},
	} {
		err := app.Run(append([]string{"agent", "resume"}, test.args...), io.Discard, io.Discard)
		if (err == nil) != test.ok {
			t.Fatalf("%q: %v", test.args, err)
		}
	}
	if starts != 0 {
		t.Fatalf("dry-run invoked owner recovery %d times", starts)
	}
	if after := deferredStateFiles(t, project); !reflect.DeepEqual(before, after) {
		t.Fatalf("hook effects:\nbefore %q\nafter  %q", before, after)
	}
	// The script is one the migration would have taken.
	migrated, err := hooks.MigrateProjectLegacyScripts(project, "", nil)
	if err != nil || len(migrated.Migrated) != 1 {
		t.Fatalf("fixture hook: %+v %v", migrated, err)
	}
}

func TestResumeDryRunRequestedReadsArgvAsResumeDoes(t *testing.T) {
	for _, test := range []struct {
		args []string
		want bool
	}{
		{[]string{"agent", "resume", "name", "--dry-run"}, true},
		{[]string{"agent", "resume", "--dry-run=true", "-o", "json", "name"}, true},
		{[]string{"agent", "resume", "name", "--dry-run", "--unknown"}, true},
		{[]string{"agent", "resume", "name", "--unknown", "-dry-run"}, true},
		{[]string{"agent", "resume", "name", "--dry-run=false", "--dry-run"}, true},
		{[]string{"agent", "resume", "name"}, false},
		// A reason is a resume flag like any other.
		{[]string{"agent", "resume", "name", "--reason", "why"}, false},
		{[]string{"agent", "resume", "name", "--reason=why", "--dry-run"}, true},
		{[]string{"agent", "resume", "name", "--reason", "--dry-run"}, false},
		{[]string{"agent", "resume", "name", "--dry-run=false"}, false},
		{[]string{"agent", "resume", "name", "--", "--dry-run"}, false},
		{[]string{"agent", "resume", "name", "--dry-run", "--dry-run=false"}, false},
		{[]string{"agent", "resume", "--", "name", "--dry-run"}, true},
		{[]string{"agent", "resume", "-o", "json", "--", "name", "--dry-run"}, true},
		{[]string{"agent", "resume", "--", "--dry-run"}, false},
		{[]string{"agent", "resume", "name", "--model", "--dry-run"}, false},
		{[]string{"agent", "relaunch", "name", "--dry-run"}, false},
	} {
		if got := resumeDryRunRequested(test.args); got != test.want {
			t.Errorf("resumeDryRunRequested(%q) = %v", test.args, got)
		}
		if test.args[1] != "resume" {
			continue
		}
		if got := questionOutboxRecoveryRequested(test.args); got == test.want {
			t.Errorf("questionOutboxRecoveryRequested(%q) = %v", test.args, got)
		}
		if got := shouldRunLegacyHookMigrations(test.args); got == test.want {
			t.Errorf("shouldRunLegacyHookMigrations(%q) = %v", test.args, got)
		}
	}
}
