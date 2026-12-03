package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/cli"
	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// A busy steer is one stderr line and exit 1 on the CLI. The SDK refusal must
// carry the same bytes, so a consumer prints them without composing advice.
func TestSDKProcessSteerBusyRefusalMatchesCLIBytes(t *testing.T) {
	f := newProcessCodexFixture(t, nil)
	paths := config.Paths{ConfigDir: filepath.Join(f.root, "config", "projmux"), StateDir: filepath.Join(f.root, "state", "projmux")}
	sdk, err := projmux.NewClient(projmux.Options{ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, HomeDir: f.root, SocketPath: filepath.Join(f.root, "unused.sock")})
	if err != nil {
		t.Fatal(err)
	}
	cmd := &agentCommand{loadRegistry: f.store.LoadReadOnly, controlPaths: func() (config.Paths, error) { return paths, nil }}
	uid := f.endpoint.binding.Agent
	ref := "uid:" + uid

	// No turn is running, so the owner refuses the steer as busy.
	before := len(f.pollWire(t))
	var out bytes.Buffer
	cliErr := cmd.runTurnInput([]string{"steer", ref, "--", "nothing to steer"}, &out)
	want := processhost.ErrBusy.Error() + "; next: `projmux agent turn start uid:" + uid + " -- <text>`"
	if cliErr == nil || cliErr.Error() != want || !errors.Is(cliErr, processhost.ErrBusy) || out.Len() != 0 {
		t.Fatalf("CLI busy steer %q %v", out.String(), cliErr)
	}
	if exit := cli.ClassifyFailure(cliErr, IsUsageError(cliErr)).ExitCode; exit != 1 {
		t.Fatalf("CLI exit %d", exit)
	}
	result, sdkErr := sdk.SteerTurn(context.Background(), core.TurnRequest{Ref: ref, Text: "nothing to steer"})
	var refusal *projmux.Refusal
	if !errors.As(sdkErr, &refusal) || refusal.Code != projmux.CodeTurnBusy || !errors.Is(sdkErr, processhost.ErrBusy) || result.Accepted || result.OutcomeUnknown {
		t.Fatalf("SDK busy steer %+v %v", result, sdkErr)
	}
	if refusal.Error() != cliErr.Error() {
		t.Fatalf("SDK message %q, CLI %q", refusal.Error(), cliErr.Error())
	}
	if len(f.pollWire(t)) != before {
		t.Fatal("busy steer wrote provider bytes")
	}

	// A busy start keeps its message: the next step belongs to steer only.
	if _, err = sdk.StartTurn(context.Background(), core.TurnRequest{Ref: ref, Text: "hold"}); err != nil {
		t.Fatal(err)
	}
	f.wait(t, func(s processhost.Snapshot) bool { return s.Turn != "" })
	cliErr = cmd.runTurnInput([]string{"start", ref, "--", "busy"}, &out)
	_, sdkErr = sdk.StartTurn(context.Background(), core.TurnRequest{Ref: ref, Text: "busy"})
	if cliErr == nil || !errors.Is(cliErr, processhost.ErrBusy) || !errors.As(sdkErr, &refusal) || refusal.Code != projmux.CodeTurnBusy {
		t.Fatalf("busy start CLI %v SDK %v", cliErr, sdkErr)
	}
	if refusal.Error() != cliErr.Error() || cliErr.Error() != processhost.ErrBusy.Error() {
		t.Fatalf("busy start SDK %q, CLI %q", refusal.Error(), cliErr.Error())
	}
}

type turnClaimFixture struct {
	paths           config.Paths
	store           *intmetadata.Store
	sdk             *projmux.Client
	cmd             *agentCommand
	uid, pane, tmux string
}

type turnClaimAbsentPane struct{}

func (turnClaimAbsentPane) Live(context.Context, string) (agentControlLive, bool, error) {
	return agentControlLive{}, false, nil
}

type turnClaimTmux struct{}

func (turnClaimTmux) Run(context.Context, string, ...string) ([]byte, error) { return nil, nil }

// newTurnClaimFixture records one retired, resumable process Agent with no
// child. A fake tmux on the SDK's captured PATH logs every invocation.
func newTurnClaimFixture(t *testing.T, provider string, detachedPane bool) turnClaimFixture {
	t.Helper()
	root := t.TempDir()
	tools := t.TempDir()
	log := filepath.Join(tools, "tmux.log")
	if err := os.WriteFile(filepath.Join(tools, "tmux"), []byte("#!/bin/sh\necho \"$@\" >>'"+log+"'\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	paths := config.Paths{ConfigDir: filepath.Join(root, "config"), StateDir: filepath.Join(root, "state")}
	storage := intmetadata.NewStore(intmetadata.PathFor(paths.StateDir))
	f := turnClaimFixture{paths: paths, store: storage, tmux: log}
	if _, err := storage.Update(func(reg *coremetadata.Registry) error {
		mut := intmetadata.DefaultMutator()
		created, err := mut.RegisterProject(reg, coremetadata.RegisterProjectOptions{Root: t.TempDir(), Name: "claim-project", DefaultShell: "/bin/sh", OperationID: "register"})
		if err != nil {
			return err
		}
		_, a, p, err := mut.CreateProcessWindow(reg, created.Project.Metadata.UID, coremetadata.BootstrapWindow{Name: "claim-window"}, coremetadata.CreateAgentOptions{Name: "claim-agent", Provider: provider, OperationID: "create"}, coremetadata.ProcessBinding{HostInstanceID: "host", Generation: "generation", OperationID: "op"})
		if err != nil {
			return err
		}
		f.uid, f.pane = a.Metadata.UID, p.Metadata.UID
		pane, _ := reg.Pane(f.pane)
		agent, _ := reg.Agent(f.uid)
		record := pane.Status.ProcessSession
		record.ConnectionID = record.Binding.OperationID
		if provider == "codex" {
			record.ThreadID = "conversation"
		} else {
			record.SessionID = "conversation"
		}
		record.ResumeState = coremetadata.ProcessResumable
		pane.Status.Activation = coremetadata.PaneActivation{}
		agent.Status.Phase = coremetadata.PhaseOffline
		if detachedPane {
			// Releases PaneRef and moves the Window anchor off the Pane.
			_, err = mut.TransitionAgent(reg, f.uid, coremetadata.PhaseOffline, "detached")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sdk, err := projmux.NewClient(projmux.Options{ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, HomeDir: root, SocketPath: filepath.Join(root, "unused.sock")})
	if err != nil {
		t.Fatal(err)
	}
	f.sdk = sdk
	f.cmd = &agentCommand{
		loadRegistry:   storage.LoadReadOnly,
		controlPaths:   func() (config.Paths, error) { return paths, nil },
		messagePaths:   defaultAgentMessagePaths(paths),
		messageStore:   newAgentMessageStore(paths.StateDir),
		controlBinding: turnClaimAbsentPane{},
		controlRoute:   func(context.Context) (runtimeMutationRoute, error) { return runtimeMutationRoute{}, nil },
		controlRunner:  turnClaimTmux{},
	}
	reg, err := storage.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if token := processResumeCandidateToken(reg, f.uid); token != "" {
		t.Fatal("fixture is not a resume candidate", token)
	}
	return f
}

// claim writes one deferred claim in the named state and returns its path.
func (f turnClaimFixture) claim(t *testing.T, state string) string {
	t.Helper()
	path := mutationruntime.DeferredClaimPath(f.store.Path(), f.uid)
	if state == "none" {
		return path
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if state == "damaged" {
		if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	pane, _ := reg.Pane(f.pane)
	agent, _ := reg.Agent(f.uid)
	record := pane.Status.ProcessSession
	identity, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if state == "dead" {
		identity = coremetadata.ProcessIdentity{PID: 2000000000, OwnerUID: identity.OwnerUID, Start: "retired-claimant"}
	}
	claim := mutationruntime.DeferredClaimRecord{Version: 1, Agent: f.uid, Binding: record.Binding, Provider: agent.Spec.Provider, Session: record.SessionID, Thread: record.ThreadID, Process: identity, Nonce: "isolated-fixture", StopRequested: state == "stop-requested"}
	if err = mutationruntime.WriteDeferredClaim(path, claim); err != nil {
		t.Fatal(err)
	}
	return path
}

// files is every state byte and the fake tmux log.
func (f turnClaimFixture) files(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{}
	if err := filepath.WalkDir(f.paths.StateDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		found[path] = string(raw)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(f.tmux)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	found["tmux"] = string(raw)
	return found
}

func (f turnClaimFixture) cli(provider, action string) error {
	ref := "uid:" + f.uid
	switch action {
	case "deliver":
		return f.cmd.runTurnDeliver([]string{"deliver", ref, "--", "input"}, io.Discard)
	case "interrupt":
		args := []string{"interrupt", ref}
		if provider == "claude" {
			args = append(args, "--via", "dashboard")
		}
		return f.cmd.runTurnInterrupt(args, io.Discard)
	default:
		return f.cmd.runTurnInput([]string{action, ref, "--", "input"}, io.Discard)
	}
}

func (f turnClaimFixture) call(provider, action string) (core.TurnResult, error) {
	req := core.TurnRequest{Ref: "uid:" + f.uid, Text: "input"}
	switch action {
	case "start":
		return f.sdk.StartTurn(context.Background(), req)
	case "steer":
		return f.sdk.SteerTurn(context.Background(), req)
	case "deliver":
		return f.sdk.DeliverTurn(context.Background(), req)
	}
	req.Text = ""
	if provider == "claude" {
		req.Via = "dashboard"
	}
	return f.sdk.InterruptTurn(context.Background(), req)
}

// born records a current child activation, as after the claimant's resume.
func (f turnClaimFixture) born(t *testing.T) {
	t.Helper()
	host, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	child, _, err := localipc.Process(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.store.Update(func(reg *coremetadata.Registry) error {
		agent, _ := reg.Agent(f.uid)
		agent.Status.Phase = coremetadata.PhaseRunning
		pane, _ := reg.Pane(f.pane)
		record := pane.Status.ProcessSession
		record.ResumeState = coremetadata.ProcessResumeUnknown
		b := record.Binding
		pane.Status.Activation = coremetadata.PaneActivation{Kind: coremetadata.RuntimeProcess, AgentUID: f.uid, Generation: b.Generation, OperationID: b.OperationID, Process: &coremetadata.ProcessActivation{Binding: b, HostProcess: host, Child: child}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	pane, _ := reg.Pane(f.pane)
	if _, _, current := reg.CurrentProcessActivation(pane.Status.ProcessSession.Binding); !current {
		t.Fatal("fixture child is not current")
	}
}

// A claim can outlive the child's birth. A born Agent is no resume candidate, so
// its Claude start stays outside the lane and reaches the owned host. This
// fixture has no host socket: both surfaces report that same refusal.
func TestSDKTurnBornClaudeClaimMatchesCLI(t *testing.T) {
	f := newTurnClaimFixture(t, "claude", false)
	claim := f.claim(t, "live")
	f.born(t)
	before := f.files(t)
	result, sdkErr := f.call("claude", "start")
	var refusal *projmux.Refusal
	if !errors.As(sdkErr, &refusal) || result.Accepted || result.OutcomeUnknown || refusal.Code == projmux.CodeTurnDeferredUnsupported {
		t.Fatalf("SDK %+v %v", result, sdkErr)
	}
	if after := f.files(t); !reflect.DeepEqual(before, after) {
		t.Fatalf("SDK effects:\nbefore %q\nafter  %q", before, after)
	}
	if _, err := os.Stat(claim + ".lock"); !os.IsNotExist(err) {
		t.Fatal("SDK took the claim guard", err)
	}
	cliErr := f.cli("claude", "start")
	if cliErr == nil || refusal.Error() != cliErr.Error() || !strings.HasPrefix(cliErr.Error(), "process-host-unavailable: ") {
		t.Fatalf("SDK %q, CLI %v", refusal.Error(), cliErr)
	}
}

// Only a Claude start with a live claim enters the CLI's deferred first-input
// lane. Every other child-free combination must refuse with the CLI's bytes and
// must not run tmux or change any state file.
func TestSDKTurnChildFreeClaimMatchesCLI(t *testing.T) {
	for _, provider := range []string{"codex", "claude"} {
		for _, detached := range []bool{false, true} {
			for _, state := range []string{"none", "live", "dead", "stop-requested", "damaged"} {
				for _, action := range []string{"start", "steer", "deliver", "interrupt"} {
					lane := provider == "claude" && action == "start" && state == "live"
					name := provider + "/" + state + "/" + action
					if detached {
						name = "detached-pane/" + name
					}
					t.Run(name, func(t *testing.T) {
						f := newTurnClaimFixture(t, provider, detached)
						claim := f.claim(t, state)
						before := f.files(t)
						result, sdkErr := f.call(provider, action)
						var refusal *projmux.Refusal
						if !errors.As(sdkErr, &refusal) || result.Accepted || result.OutcomeUnknown {
							t.Fatalf("SDK %+v %v", result, sdkErr)
						}
						after := f.files(t)
						// A detached Pane reaches the native lane, which
						// lists Panes on both surfaces. It writes nothing.
						if detached {
							delete(before, "tmux")
							delete(after, "tmux")
						}
						if !reflect.DeepEqual(before, after) {
							t.Fatalf("SDK effects:\nbefore %q\nafter  %q", before, after)
						}
						if _, err := os.Stat(claim + ".lock"); !os.IsNotExist(err) {
							t.Fatal("SDK took the claim guard", err)
						}
						if lane {
							// Handing the first input to the claimant stays
							// CLI-only, so the SDK refuses before effects.
							if refusal.Code != projmux.CodeTurnDeferredUnsupported {
								t.Fatalf("lane %s %v", refusal.Code, sdkErr)
							}
							return
						}
						if refusal.Code == projmux.CodeTurnDeferredUnsupported {
							t.Fatalf("outside the lane: %v", sdkErr)
						}
						cliErr := f.cli(provider, action)
						if cliErr == nil || refusal.Error() != cliErr.Error() {
							t.Fatalf("SDK %q, CLI %v", refusal.Error(), cliErr)
						}
						if exit := cli.ClassifyFailure(cliErr, IsUsageError(cliErr)).ExitCode; exit != 1 {
							t.Fatalf("CLI exit %d %v", exit, cliErr)
						}
					})
				}
			}
		}
	}
}
