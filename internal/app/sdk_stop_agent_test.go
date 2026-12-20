package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const (
	stopOwnerRegistryEnv = "PROJMUX_TEST_STOP_OWNER_REGISTRY"
	stopOwnerAgentEnv    = "PROJMUX_TEST_STOP_OWNER_AGENT"
)

// stopParityState is one private state root holding one process Agent whose
// generation has already retired with its Wait and retirement evidence.
type stopParityState struct {
	home, dir, path, root, agent string
	binding                      metadata.ProcessBinding
}

func newStopParityState(t *testing.T) stopParityState {
	t.Helper()
	f := stopParityState{home: t.TempDir(), root: t.TempDir()}
	f.dir = filepath.Join(f.home, "projmux")
	f.path = intmetadata.PathFor(f.dir)
	_, err := intmetadata.NewStore(f.path).Update(func(reg *metadata.Registry) error {
		mutator := intmetadata.DefaultMutator()
		created, err := mutator.RegisterProject(reg, metadata.RegisterProjectOptions{Root: f.root, Name: "stop-project", DefaultShell: "/bin/sh", OperationID: "register"})
		if err != nil {
			return err
		}
		_, agent, pane, err := mutator.CreateProcessWindow(reg, created.Project.Metadata.UID, metadata.BootstrapWindow{Name: "stop-window"}, metadata.CreateAgentOptions{Name: "stop-agent", Provider: "codex", OperationID: "create"}, metadata.ProcessBinding{HostInstanceID: "host", Generation: "generation", OperationID: "op"})
		if err != nil {
			return err
		}
		f.agent = agent.Metadata.UID
		storedPane, _ := reg.Pane(pane.Metadata.UID)
		storedAgent, _ := reg.Agent(f.agent)
		f.binding = storedPane.Status.ProcessSession.Binding
		storedPane.Status.ProcessSession.ThreadID = "conversation"
		storedPane.Status.ProcessSession.ConnectionID = f.binding.OperationID
		code := 0
		wait := &metadata.TerminationEvidence{Source: metadata.TerminationSourceSupervisor, Classification: metadata.TerminationNormal, ObservedAt: time.Now(), AgentUID: f.agent, PaneUID: f.binding.PaneUID, Generation: f.binding.Generation, OperationID: f.binding.OperationID, ExitCode: &code}
		storedPane.Status.LastTermination = wait
		storedAgent.Status.LastTermination = wait
		storedAgent.Status.Phase = metadata.PhaseOffline
		retired := func(pid int, start string) metadata.ProcessIdentity {
			return metadata.ProcessIdentity{PID: pid, OwnerUID: uint32(os.Getuid()), Start: start}
		}
		return mutationruntime.WriteProcessRetirement(f.path, metadata.ProcessActivation{Binding: f.binding, HostProcess: retired(2000000000, "retired-owner"), Child: retired(2000000001, "retired-child")}, wait)
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// invalidate keeps the Registry decodable but makes it fail validation.
func (f stopParityState) invalidate(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte(`"`+f.root+`"`), []byte(`"relative-root"`))
	if err := os.WriteFile(f.path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	storage := intmetadata.NewStore(f.path)
	if _, err := storage.LoadReadOnly(); err == nil {
		t.Fatal("fixture Registry still validates")
	}
	if _, err := storage.LoadDegradedReadOnly(); err != nil {
		t.Fatalf("fixture Registry does not decode: %v", err)
	}
	return data
}

// crossBinding makes the Agent's Pane carry the Binding, Wait and retirement
// evidence of another Agent, as a corrupted Registry that still decodes can.
func (f stopParityState) crossBinding(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`"agentUID":\s*"` + regexp.QuoteMeta(f.agent) + `"`)
	if !pattern.Match(data) {
		t.Fatal("fixture has no Binding AgentUID to cross")
	}
	data = pattern.ReplaceAll(data, []byte(`"agentUID":"uid-of-another-agent"`))
	if err := os.WriteFile(f.path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := intmetadata.NewStore(f.path).LoadDegradedReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	pane, _ := reg.Pane(f.binding.PaneUID)
	if pane.Status.ProcessSession.Binding.AgentUID == f.agent {
		t.Fatal("fixture Binding was not crossed")
	}
	retired := func(pid int, start string) metadata.ProcessIdentity {
		return metadata.ProcessIdentity{PID: pid, OwnerUID: uint32(os.Getuid()), Start: start}
	}
	if err := mutationruntime.WriteProcessRetirement(f.path, metadata.ProcessActivation{Binding: pane.Status.ProcessSession.Binding, HostProcess: retired(2000000000, "retired-owner"), Child: retired(2000000001, "retired-child")}, pane.Status.LastTermination); err != nil {
		t.Fatal(err)
	}
	return data
}

func (f stopParityState) unchanged(t *testing.T, want []byte) {
	t.Helper()
	got, err := os.ReadFile(f.path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("Registry changed: %v", err)
	}
}

func (f stopParityState) cli(t *testing.T) (string, error) {
	t.Helper()
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_STATE_HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, "config"))
	var stdout, stderr bytes.Buffer
	err := newAgentCommand().runStop([]string{"uid:" + f.agent}, &stdout, &stderr)
	return stdout.String(), err
}

func (f stopParityState) client(t *testing.T) *projmux.Client {
	t.Helper()
	client, err := projmux.NewClient(projmux.Options{ConfigDir: filepath.Join(f.home, "config"), StateDir: f.dir, HomeDir: f.home})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// startOwner makes the generation running under a separate fixture owner
// process and returns that owner's provider child.
func (f stopParityState) startOwner(t *testing.T) (metadata.ProcessIdentity, <-chan error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	owner := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStopAgentParityOwnerFixture$")
	owner.Env = append(os.Environ(), stopOwnerRegistryEnv+"="+f.path, stopOwnerAgentEnv+"="+f.agent)
	stdout, err := owner.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	owner.Stderr = os.Stderr
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	finished := make(chan struct{})
	t.Cleanup(func() { cancel(); <-finished })
	scanner := bufio.NewScanner(stdout)
	ready := scanner.Scan() && scanner.Text() == "stop-owner-ready"
	go func() { done <- owner.Wait(); close(finished) }()
	if !ready {
		t.Fatal("fixture owner not ready", scanner.Err())
	}
	reg, err := intmetadata.NewStore(f.path).LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	pane, ok := reg.Pane(f.binding.PaneUID)
	if !ok || pane.Status.Activation.Process == nil {
		t.Fatal("fixture activation missing")
	}
	return pane.Status.Activation.Process.Child, done
}

// TestStopAgentParityOwnerFixture is the owner process of startOwner. Like a
// real owner it ends its child on Stop and then records the Wait through the
// validating Registry writer, which refuses an invalid Registry.
func TestStopAgentParityOwnerFixture(t *testing.T) {
	path := os.Getenv(stopOwnerRegistryEnv)
	if path == "" {
		return
	}
	uid := os.Getenv(stopOwnerAgentEnv)
	storage := intmetadata.NewStore(path)
	reg, err := storage.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, ok := reg.Agent(uid)
	if !ok {
		t.Fatal("fixture Agent missing")
	}
	pane, ok := reg.Pane(agent.Status.PaneRef)
	if !ok {
		t.Fatal("fixture Pane missing")
	}
	b := pane.Status.ProcessSession.Binding
	child := exec.Command("/bin/sh", "-c", "read ignored || exit 0")
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = child.Process.Kill(); _ = child.Wait() }()
	owner, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	process, _, err := localipc.Process(child.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	activation := metadata.ProcessActivation{Binding: b, HostProcess: owner, Child: process}
	if _, err := storage.Update(func(reg *metadata.Registry) error {
		a, _ := reg.Agent(uid)
		p, _ := reg.Pane(b.PaneUID)
		a.Status.Phase, a.Status.LastTermination = metadata.PhaseRunning, nil
		p.Status.LastTermination = nil
		p.Status.Activation = metadata.PaneActivation{Kind: metadata.RuntimeProcess, Generation: b.Generation, AgentUID: uid, OperationID: b.OperationID, Process: &activation}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	socket := claudeadapter.ActivationLeaseDir(path, b.PaneUID, b.Generation) + "/codex-host.sock"
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(socket))
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(socket, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := listener.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, _ = os.Stdout.WriteString("stop-owner-ready\n")
	conn, err := listener.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var request struct {
		Foreground struct {
			Action    string
			Authority processhost.Authority
		}
	}
	if err := json.NewDecoder(conn).Decode(&request); err != nil {
		t.Fatal(err)
	}
	if request.Foreground.Action != "stop" || request.Foreground.Authority.Binding.Generation != b.Generation {
		t.Fatal("wrong Stop authority")
	}
	if err := input.Close(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err != nil {
		t.Fatal(err)
	}
	code := child.ProcessState.ExitCode()
	wait := metadata.TerminationEvidence{Source: metadata.TerminationSourceSupervisor, Classification: metadata.TerminationNormal, ObservedAt: time.Now(), AgentUID: uid, PaneUID: b.PaneUID, Generation: b.Generation, OperationID: b.OperationID, ExitCode: &code}
	if _, err := storage.Update(func(reg *metadata.Registry) error {
		return (metadata.Mutator{}).RecordProcessWait(reg, activation, wait)
	}); err == nil {
		t.Fatal("Wait recorded in an invalid Registry")
	}
	if err := json.NewEncoder(conn).Encode(struct{ Accepted bool }{true}); err != nil {
		t.Fatal(err)
	}
}

// CLI `agent stop` and SDK StopAgent must reach the same provider effect and
// outcome on a Registry that decodes but fails validation, and both refuse one
// that does not decode.
func TestStopAgentOnInvalidRegistrySDKCLIParity(t *testing.T) {
	t.Run("running", func(t *testing.T) {
		const want = "agent-stop-wait-unconfirmed"
		states := [2]stopParityState{newStopParityState(t), newStopParityState(t)}
		var children [2]metadata.ProcessIdentity
		var owners [2]<-chan error
		var registries [2][]byte
		for i, f := range states {
			children[i], owners[i] = f.startOwner(t)
			registries[i] = f.invalidate(t)
		}
		type sdkOutcome struct {
			result core.StopAgentResult
			err    error
		}
		// Both wait out the same retirement timeout, so run them together.
		client := states[1].client(t)
		sdk := make(chan sdkOutcome, 1)
		go func() {
			result, err := client.StopAgent(context.Background(), core.StopAgentRequest{Ref: "uid:" + states[1].agent})
			sdk <- sdkOutcome{result, err}
		}()
		stdout, cliErr := states[0].cli(t)
		got := <-sdk

		var failure *mutationruntime.ProcessStopFailure
		if !errors.As(cliErr, &failure) || failure.Code != want || stdout != "" {
			t.Errorf("CLI stop = %q, %v", stdout, cliErr)
		}
		var refusal *projmux.Refusal
		if !errors.As(got.err, &refusal) || string(refusal.Code) != want {
			t.Errorf("SDK stop error = %v", got.err)
		}
		if got.result.Stopped || got.result.ClaimReleased || got.result.Termination != nil {
			t.Errorf("SDK stop result = %+v", got.result)
		}
		for i, f := range states {
			select {
			case err := <-owners[i]:
				if err != nil {
					t.Fatalf("fixture owner %d: %v", i, err)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("fixture owner %d got no Stop", i)
			}
			if current, _, err := localipc.Process(children[i].PID); err == nil && current == children[i] {
				t.Errorf("provider %d still running", i)
			}
			f.unchanged(t, registries[i])
		}
	})
	t.Run("retired", func(t *testing.T) {
		cliState, sdkState := newStopParityState(t), newStopParityState(t)
		cliBytes, sdkBytes := cliState.invalidate(t), sdkState.invalidate(t)
		stdout, err := cliState.cli(t)
		if err != nil || stdout != "stopped agent uid:"+cliState.agent+" pane uid:"+cliState.binding.PaneUID+"\n" {
			t.Errorf("CLI stop = %q, %v", stdout, err)
		}
		result, err := sdkState.client(t).StopAgent(context.Background(), core.StopAgentRequest{Ref: "uid:" + sdkState.agent})
		if err != nil || !result.Stopped || result.ClaimReleased || result.Termination == nil || result.PaneUID != sdkState.binding.PaneUID {
			t.Errorf("SDK stop = %+v, %v", result, err)
		}
		cliState.unchanged(t, cliBytes)
		sdkState.unchanged(t, sdkBytes)
	})
	t.Run("crossed-binding", func(t *testing.T) {
		cliState, sdkState := newStopParityState(t), newStopParityState(t)
		cliState.invalidate(t)
		sdkState.invalidate(t)
		cliBytes, sdkBytes := cliState.crossBinding(t), sdkState.crossBinding(t)
		stdout, err := cliState.cli(t)
		if !errors.Is(err, processhost.ErrStale) || stdout != "" {
			t.Errorf("CLI stop = %q, %v", stdout, err)
		}
		result, err := sdkState.client(t).StopAgent(context.Background(), core.StopAgentRequest{Ref: "uid:" + sdkState.agent})
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != "stop-agent-stale" || result.Stopped || result.Termination != nil {
			t.Errorf("SDK stop = %+v, %v", result, err)
		}
		cliState.unchanged(t, cliBytes)
		sdkState.unchanged(t, sdkBytes)
	})
	t.Run("undecodable", func(t *testing.T) {
		f := newStopParityState(t)
		broken := []byte("{")
		if err := os.WriteFile(f.path, broken, 0o600); err != nil {
			t.Fatal(err)
		}
		if stdout, err := f.cli(t); err == nil || stdout != "" {
			t.Errorf("CLI stop = %q, %v", stdout, err)
		}
		result, err := f.client(t).StopAgent(context.Background(), core.StopAgentRequest{Ref: "uid:" + f.agent})
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != "registry-unavailable" || result.Stopped {
			t.Errorf("SDK stop = %+v, %v", result, err)
		}
		f.unchanged(t, broken)
	})
}
