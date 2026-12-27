package app

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/resourcegraph"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
)

func requireAllProcessesVisible(t *testing.T) {
	t.Helper()
	if !localipc.SeesAllProcesses() {
		t.Skip("a nested PID namespace cannot prove that a process is gone")
	}
}

func lostHostState(t *testing.T, store *intmetadata.Store, b processhost.Binding) (coremetadata.Agent, coremetadata.Pane) {
	t.Helper()
	reg, err := store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if err = reg.Validate(); err != nil {
		t.Fatal(err)
	}
	agent, _ := reg.Agent(b.Agent)
	pane, _ := reg.Pane(b.Pane)
	return agent.Clone(), pane.Clone()
}

func changeLostHost(t *testing.T, store *intmetadata.Store, change func(*coremetadata.Registry)) {
	t.Helper()
	if _, _, err := store.UpdateConvergent(func(reg *coremetadata.Registry) error { change(reg); return nil }); err != nil {
		t.Fatal(err)
	}
}

// After a reboot or a SIGKILL nothing wrote the provider's end: the recorded
// host and child are gone and the Agent is still Running.
func TestRetireLostProcessHostMakesAgentOffline(t *testing.T) {
	requireAllProcessesVisible(t)
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			store, b, activation := hostLostStore(t, provider)
			before, oldPane := lostHostState(t, store, b)
			if before.Status.Phase != coremetadata.PhaseRunning {
				t.Fatalf("fixture phase %s", before.Status.Phase)
			}
			retired, err := retireLostProcessHosts(context.Background(), store.Path())
			if err != nil || !slices.Equal(retired, []string{b.Agent}) {
				t.Fatalf("retired %v: %v", retired, err)
			}
			agent, pane := lostHostState(t, store, b)
			receipt := pane.Status.LastTermination
			if agent.Status.Phase != coremetadata.PhaseOffline || !pane.Status.Activation.IsZero() || !coremetadata.MatchesProcessHostLostRetirement(activation.Binding, receipt) || !reflect.DeepEqual(receipt, agent.Status.LastTermination) {
				t.Fatalf("phase=%s activation=%+v termination=%+v", agent.Status.Phase, pane.Status.Activation, receipt)
			}
			if pane.Status.ProcessSession.SessionID != oldPane.Status.ProcessSession.SessionID || pane.Status.ProcessSession.ThreadID != oldPane.Status.ProcessSession.ThreadID {
				t.Fatal("conversation changed")
			}
			reg, _ := store.LoadReadOnly()
			if token := processResumeCandidateToken(reg, b.Agent); token != "" {
				t.Fatal("resume refused:", token)
			}
			if row := agentRow(t, store, b.Agent); row.Status != resourcegraph.StatusOffline {
				t.Fatal("status", row.Status)
			}
			raw, _ := os.ReadFile(store.Path())
			if retired, err = retireLostProcessHosts(context.Background(), store.Path()); err != nil || len(retired) != 0 {
				t.Fatalf("second look retired %v: %v", retired, err)
			}
			if again, _ := os.ReadFile(store.Path()); !bytes.Equal(raw, again) {
				t.Fatal("second look wrote the Registry")
			}
		})
	}
}

// A host that died before the provider named its conversation has nothing to
// resume, and is not Running either.
func TestRetireLostProcessHostWithoutConversation(t *testing.T) {
	requireAllProcessesVisible(t)
	store, b, activation := hostLostStore(t, aiModeCodex)
	changeLostHost(t, store, func(reg *coremetadata.Registry) {
		pane, _ := reg.Pane(b.Pane)
		pane.Status.ProcessSession.ThreadID, pane.Status.ProcessSession.ConnectionID = "", ""
	})
	if _, err := retireLostProcessHosts(context.Background(), store.Path()); err != nil {
		t.Fatal(err)
	}
	agent, pane := lostHostState(t, store, b)
	if agent.Status.Phase != coremetadata.PhaseOffline || !coremetadata.MatchesProcessHostLostRetirement(activation.Binding, pane.Status.LastTermination) || pane.Status.ProcessSession.ResumeState != coremetadata.ProcessResumeUnknown {
		t.Fatalf("phase=%s session=%+v termination=%+v", agent.Status.Phase, pane.Status.ProcessSession, pane.Status.LastTermination)
	}
	reg, _ := store.LoadReadOnly()
	if token := processResumeCandidateToken(reg, b.Agent); token != processResumeNotResumable {
		t.Fatalf("resume token %q", token)
	}
	if row := agentRow(t, store, b.Agent); row.Status != resourcegraph.StatusOffline {
		t.Fatal("status", row.Status)
	}
}

// An owner writes the provider's Wait to the journal and then to the Registry.
// One that ended in between leaves a normal stop on a Running Agent.
func TestRetireLostProcessHostKeepsRecordedWait(t *testing.T) {
	requireAllProcessesVisible(t)
	for _, absorbed := range []bool{false, true} {
		t.Run(map[bool]string{false: "journal", true: "absorbed"}[absorbed], func(t *testing.T) {
			store, b, activation := hostLostStore(t, aiModeClaude)
			code := 0
			wait := coremetadata.TerminationEvidence{Source: coremetadata.TerminationSourceSupervisor, Classification: coremetadata.TerminationNormal, ObservedAt: time.Now().UTC(), PaneUID: b.Pane, AgentUID: b.Agent, Generation: b.Generation, OperationID: b.Operation, ExitCode: &code}
			earlier := wait
			earlier.Generation = "earlier"
			journal, err := terminationJournalForRegistryPath(store.Path())
			if err != nil {
				t.Fatal(err)
			}
			if err = errors.Join(journal.append(earlier), journal.append(wait)); err != nil {
				t.Fatal(err)
			}
			if absorbed {
				changeLostHost(t, store, func(reg *coremetadata.Registry) {
					if changed, err := absorbTerminationReceipts(reg, intmetadata.DefaultMutator(), []coremetadata.TerminationEvidence{wait}); err != nil || !changed {
						t.Fatal("receipt not absorbed", err)
					}
				})
				if agent, _ := lostHostState(t, store, b); agent.Status.Phase != coremetadata.PhaseRunning || agent.Status.LastTermination == nil {
					t.Fatal("fixture is not a stopped Agent recorded as Running")
				}
			}
			if _, err = retireLostProcessHosts(context.Background(), store.Path()); err != nil {
				t.Fatal(err)
			}
			agent, pane := lostHostState(t, store, b)
			if agent.Status.Phase != coremetadata.PhaseOffline || !coremetadata.SameProcessWait(pane.Status.LastTermination, &wait) || !coremetadata.SameProcessWait(agent.Status.LastTermination, &wait) || pane.Status.ProcessSession.ResumeState != coremetadata.ProcessResumable {
				t.Fatalf("phase=%s termination=%+v session=%+v", agent.Status.Phase, pane.Status.LastTermination, pane.Status.ProcessSession)
			}
			if witness, err := mutationruntime.ReadProcessRetirement(store.Path(), activation.Binding, &wait); err != nil || witness != activation {
				t.Fatalf("retirement evidence %+v: %v", witness, err)
			}
		})
	}
}

// Whatever may still be alive, or is being taken over, is left as it is.
func TestRetireLostProcessHostLeavesUnprovenAgents(t *testing.T) {
	for name, setup := range map[string]func(*testing.T, *intmetadata.Store, processhost.Binding, coremetadata.ProcessActivation) processIdentityReader{
		"host-live": func(_ *testing.T, _ *intmetadata.Store, _ processhost.Binding, a coremetadata.ProcessActivation) processIdentityReader {
			return func(pid int) (coremetadata.ProcessIdentity, int, error) {
				if pid == a.HostProcess.PID {
					return a.HostProcess, 0, nil
				}
				return absentProcess(pid)
			}
		},
		"child-live": func(_ *testing.T, _ *intmetadata.Store, _ processhost.Binding, a coremetadata.ProcessActivation) processIdentityReader {
			return func(pid int) (coremetadata.ProcessIdentity, int, error) {
				if pid == a.Child.PID {
					return a.Child, 0, nil
				}
				return absentProcess(pid)
			}
		},
		"unreadable": func(*testing.T, *intmetadata.Store, processhost.Binding, coremetadata.ProcessActivation) processIdentityReader {
			return func(int) (coremetadata.ProcessIdentity, int, error) {
				return coremetadata.ProcessIdentity{}, 0, errors.New("permission denied")
			}
		},
		"owner-socket-answers": func(t *testing.T, store *intmetadata.Store, b processhost.Binding, _ coremetadata.ProcessActivation) processIdentityReader {
			socket := runtimeservice.ClaudeHostSocket(store.Path(), b.Pane, b.Generation)
			if err := os.Mkdir(filepath.Dir(socket), 0o700); err != nil {
				t.Fatal(err)
			}
			listener, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = listener.Close(); _ = os.RemoveAll(filepath.Dir(socket)) })
			return absentProcess
		},
		"live-claim": func(t *testing.T, store *intmetadata.Store, b processhost.Binding, _ coremetadata.ProcessActivation) processIdentityReader {
			self, _, err := localipc.Process(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			path := mutationruntime.DeferredClaimPath(store.Path(), b.Agent)
			if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err = writeDeferredClaim(path, deferredClaimRecord{Version: 1, Agent: b.Agent, Binding: metadataProcessBinding(b), Provider: aiModeClaude, Session: "session", Process: self, Nonce: "nonce"}); err != nil {
				t.Fatal(err)
			}
			return absentProcess
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, b, activation := hostLostStore(t, aiModeClaude)
			read := setup(t, store, b, activation)
			before, _ := os.ReadFile(store.Path())
			retired, err := mutationruntime.LostProcessHostRetirer{Load: store.LoadReadOnly, Update: store.UpdateConvergentContext, Mutator: intmetadata.DefaultMutator(), RegistryPath: store.Path(), ReadIdentity: mutationruntime.ProcessIdentityReader(read)}.Retire(context.Background())
			if err != nil || len(retired) != 0 {
				t.Fatalf("retired %v: %v", retired, err)
			}
			if after, _ := os.ReadFile(store.Path()); !bytes.Equal(before, after) {
				t.Fatal("Registry written")
			}
		})
	}
}

// The Agent may be resumed between the look and the transaction.
func TestRetireLostProcessHostRechecksInTransaction(t *testing.T) {
	store, b, _ := hostLostStore(t, aiModeClaude)
	update := func(ctx context.Context, fn func(*coremetadata.Registry) error) (coremetadata.Registry, bool, error) {
		changeLostHost(t, store, func(reg *coremetadata.Registry) {
			pane, _ := reg.Pane(b.Pane)
			pane.Status.Activation.Process.Child.Start = "resumed"
		})
		return store.UpdateConvergentContext(ctx, fn)
	}
	retired, err := mutationruntime.LostProcessHostRetirer{Load: store.LoadReadOnly, Update: update, Mutator: intmetadata.DefaultMutator(), RegistryPath: store.Path(), ReadIdentity: absentProcess}.Retire(context.Background())
	if err != nil || len(retired) != 0 {
		t.Fatalf("retired %v: %v", retired, err)
	}
	if agent, _ := lostHostState(t, store, b); agent.Status.Phase != coremetadata.PhaseRunning {
		t.Fatal("a changed activation was retired")
	}
}

// A running owner of another Agent finds the lost one on its schedule.
func TestProcessOwnerRetiresAnotherLostHost(t *testing.T) {
	requireAllProcessesVisible(t)
	store, b, _ := hostLostStore(t, aiModeClaude)
	owned := b
	owned.Agent, owned.Pane, owned.Generation = "other-agent", "other-pane", "other-generation"
	handle := newGenerationOwnedHandle(store, aiModeClaude, b)
	handle.ready.Binding = owned
	handle.current = func(context.Context, processhost.Binding) error { return nil }
	owner := &processAgentCreateResult{Binding: owned, Handle: handle, Provider: aiModeClaude, registryPath: store.Path()}
	wait, _ := ownedWaitForGenerationTest(t, owner)
	wait.sweeps = processGenerationSchedule{first: 10 * time.Millisecond, max: 10 * time.Millisecond}
	ctx, end := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = wait.run(ctx, end, nil, nil) }()
	t.Cleanup(func() { end(); <-done })
	awaitLostHostOffline(t, store, b)
	if handle.stops.Load() != 0 {
		t.Fatal("the sweep stopped its own owner")
	}
}

// After a reboot the app may start before any process owner does.
func TestApplyRetiresLostHost(t *testing.T) {
	requireAllProcessesVisible(t)
	store, b, _ := hostLostStore(t, aiModeClaude)
	home := t.TempDir()
	cmd := &tmuxCommand{
		executable: func() (string, error) { return "/tmp/projmux", nil },
		homeDir:    func() (string, error) { return home, nil },
		lookupEnv: func(name string) string {
			return map[string]string{"XDG_CONFIG_HOME": filepath.Join(home, ".config"), "XDG_STATE_HOME": filepath.Join(home, ".state")}[name]
		},
		readFile: os.ReadFile, writeFile: os.WriteFile,
		runner: &recordingTmuxRunner{}, triggerRunner: &recordingTriggering{},
		resources: &resourceStore{stateDir: func() (string, error) { return filepath.Dir(filepath.Dir(store.Path())), nil }},
	}
	var stdout, stderr bytes.Buffer
	if err := cmd.runApply("internal tmux apply", []string{"--config", filepath.Join(home, "tmux.conf"), "--socket", "isolated"}, &stdout, &stderr); err != nil {
		t.Fatalf("apply: %v; stderr=%q", err, stderr.String())
	}
	if agent, _ := lostHostState(t, store, b); agent.Status.Phase != coremetadata.PhaseOffline {
		t.Fatalf("phase %s; stderr=%q", agent.Status.Phase, stderr.String())
	}
}

func awaitLostHostOffline(t *testing.T, store *intmetadata.Store, b processhost.Binding) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if agent, _ := lostHostState(t, store, b); agent.Status.Phase == coremetadata.PhaseOffline {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the lost Agent is still Running")
		}
	}
}

// Inside a PID namespace of its own a process sees none of the live owners
// outside, so nothing there may read as gone.
func TestSeesAllProcessesIsFalseInNestedPIDNamespace(t *testing.T) {
	if os.Getenv("PMX_TEST_NESTED_PID") == "1" {
		if localipc.SeesAllProcesses() {
			t.Fatal("a nested PID namespace claims to see every process")
		}
		return
	}
	requireAllProcessesVisible(t)
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		t.Skip("bwrap is unavailable")
	}
	sandbox := []string{"--ro-bind", "/", "/", "--unshare-pid", "--proc", "/proc", "--dev", "/dev", "--"}
	if exec.Command(bwrap, append(slices.Clone(sandbox), "true")...).Run() != nil {
		t.Skip("PID namespaces are unavailable")
	}
	cmd := exec.Command(bwrap, append(sandbox, os.Args[0], "-test.run=^"+t.Name()+"$")...)
	cmd.Env = append(os.Environ(), "PMX_TEST_NESTED_PID=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
}
