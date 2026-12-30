package app

import (
	"bytes"
	"context"
	"errors"
	"io"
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
	"github.com/crevissepartners/projmux/internal/testutil/execfile"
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

// visibleHostLostStore is hostLostStore whose owner ran in the outermost PID
// namespace and said so.
func visibleHostLostStore(t *testing.T, provider string) (*intmetadata.Store, processhost.Binding, coremetadata.ProcessActivation) {
	t.Helper()
	store, b, activation := hostLostStore(t, provider)
	if err := mutationruntime.RecordVisibleProcessOwner(store.Path(), activation); err != nil {
		t.Fatal(err)
	}
	return store, b, activation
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
			store, b, activation := visibleHostLostStore(t, provider)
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
	store, b, activation := visibleHostLostStore(t, aiModeCodex)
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
			store, b, activation := visibleHostLostStore(t, aiModeClaude)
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
	requireAllProcessesVisible(t)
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
		"visibility-unknown": func(t *testing.T, store *intmetadata.Store, b processhost.Binding, _ coremetadata.ProcessActivation) processIdentityReader {
			if err := os.RemoveAll(filepath.Join(filepath.Dir(filepath.Dir(store.Path())), "visible-owners")); err != nil {
				t.Fatal(err)
			}
			return absentProcess
		},
		"visibility-of-another-generation": func(t *testing.T, store *intmetadata.Store, _ processhost.Binding, a coremetadata.ProcessActivation) processIdentityReader {
			a.Binding.Generation = "earlier"
			if err := mutationruntime.RecordVisibleProcessOwner(store.Path(), a); err != nil {
				t.Fatal(err)
			}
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
			store, b, activation := visibleHostLostStore(t, aiModeClaude)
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
	requireAllProcessesVisible(t)
	store, b, _ := visibleHostLostStore(t, aiModeClaude)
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
	store, b, _ := visibleHostLostStore(t, aiModeClaude)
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
	store, b, _ := visibleHostLostStore(t, aiModeClaude)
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

// nestedPIDTest runs the calling test again inside a PID namespace of its own
// with a private /tmp, sharing only shared.
func nestedPIDTest(t *testing.T, shared string) *exec.Cmd {
	t.Helper()
	requireAllProcessesVisible(t)
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		t.Skip("bwrap is unavailable")
	}
	raw, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(shared, "nested.test")
	if err = execfile.WriteProgram(binary, raw, 0o700); err != nil {
		t.Fatal(err)
	}
	sandbox := []string{"--ro-bind", "/", "/", "--unshare-pid", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--bind", shared, shared, "--chdir", shared, "--"}
	if exec.Command(bwrap, append(slices.Clone(sandbox), "true")...).Run() != nil {
		t.Skip("PID namespaces are unavailable")
	}
	cmd := exec.Command(bwrap, append(sandbox, binary, "-test.run=^"+t.Name()+"$")...)
	cmd.Env = append(os.Environ(), "PMX_TEST_NESTED_PID="+shared)
	return cmd
}

// Inside a PID namespace of its own a process sees none of the live owners
// outside, so nothing there may read as gone.
func TestSeesAllProcessesIsFalseInNestedPIDNamespace(t *testing.T) {
	if os.Getenv("PMX_TEST_NESTED_PID") != "" {
		if localipc.SeesAllProcesses() {
			t.Fatal("a nested PID namespace claims to see every process")
		}
		return
	}
	if output, err := nestedPIDTest(t, t.TempDir()).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
}

// The other way round, the PIDs that a live owner recorded inside a namespace
// name nothing outside. Its Agent works and must stay Running.
func TestRetireLostProcessHostLeavesOwnerInNestedPIDNamespace(t *testing.T) {
	if state := os.Getenv("PMX_TEST_NESTED_PID"); state != "" {
		recordNestedOwner(t, intmetadata.PathFor(state))
		return
	}
	requireAllProcessesVisible(t)
	fixture, b, _ := hostLostStore(t, aiModeCodex)
	changeLostHost(t, fixture, func(reg *coremetadata.Registry) {
		pane, _ := reg.Pane(b.Pane)
		pane.Status.Activation = coremetadata.PaneActivation{}
	})
	state := filepath.Dir(filepath.Dir(fixture.Path()))
	cmd := nestedPIDTest(t, state)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var process *coremetadata.ProcessActivation
	for deadline := time.Now().Add(10 * time.Second); process == nil && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		_, pane := lostHostState(t, fixture, b)
		process = pane.Status.Activation.Process
	}
	var retired []string
	absent := false
	if process != nil {
		absent = mutationruntime.ProcessActivationAbsent(*process, localipc.Process)
		retired, err = retireLostProcessHosts(context.Background(), fixture.Path())
	}
	_ = stdin.Close()
	if waitErr := cmd.Wait(); waitErr != nil || process == nil {
		t.Fatalf("nested owner %+v: %v: %s", process, waitErr, output.String())
	}
	if !absent {
		t.Fatal("the nested owner is not absent from outside; the test proves nothing")
	}
	if agent, _ := lostHostState(t, fixture, b); err != nil || len(retired) != 0 || agent.Status.Phase != coremetadata.PhaseRunning {
		t.Fatalf("retired a live nested owner: %v %v phase=%s", retired, err, agent.Status.Phase)
	}
}

// recordNestedOwner records this process and a child as an owner does, then
// lives until its input ends.
func recordNestedOwner(t *testing.T, registryPath string) {
	t.Helper()
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = child.Process.Kill(); _ = child.Wait() }()
	host, _, hostErr := localipc.Process(os.Getpid())
	provider, _, childErr := localipc.Process(child.Process.Pid)
	reg, err := intmetadata.NewStore(registryPath).LoadReadOnly()
	if err = errors.Join(hostErr, childErr, err); err != nil {
		t.Fatal(err)
	}
	for _, pane := range reg.Panes {
		if pane.Status.ProcessSession != nil {
			err = recordProcessChild(context.Background(), registryPath, coremetadata.ProcessActivation{Binding: pane.Status.ProcessSession.Binding, HostProcess: host, Child: provider})
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// A sandbox in the outermost PID namespace can still show its processes a boot
// ID of its own. The same live processes then read under another boot, which is
// no loss. After a real reboot their PIDs are free, or belong to processes that
// started at another time.
func TestRetireLostProcessHostTellsReuseFromAnotherBootID(t *testing.T) {
	requireAllProcessesVisible(t)
	for name, tc := range map[string]struct {
		start   func(recorded string) string
		retired bool
	}{
		"only the boot differs": {func(recorded string) string { return "linux:another-boot:" + recorded }, false},
		"reused after a reboot": {func(string) string { return "linux:another-boot:7" }, true},
		"reused in this boot":   {func(string) string { return "linux:boot:7" }, true},
	} {
		t.Run(name, func(t *testing.T) {
			store, b, activation := hostLostStore(t, aiModeClaude)
			activation.HostProcess.Start, activation.Child.Start = "linux:boot:101", "linux:boot:102"
			changeLostHost(t, store, func(reg *coremetadata.Registry) {
				pane, _ := reg.Pane(b.Pane)
				*pane.Status.Activation.Process = activation
			})
			if err := mutationruntime.RecordVisibleProcessOwner(store.Path(), activation); err != nil {
				t.Fatal(err)
			}
			read := func(pid int) (coremetadata.ProcessIdentity, int, error) {
				identity, ticks := activation.HostProcess, "101"
				if pid == activation.Child.PID {
					identity, ticks = activation.Child, "102"
				}
				identity.Start = tc.start(ticks)
				return identity, 0, nil
			}
			retired, err := mutationruntime.LostProcessHostRetirer{Load: store.LoadReadOnly, Update: store.UpdateConvergentContext, Mutator: intmetadata.DefaultMutator(), RegistryPath: store.Path(), ReadIdentity: read}.Retire(context.Background())
			if err != nil || slices.Contains(retired, b.Agent) != tc.retired {
				t.Fatalf("retired %v: %v", retired, err)
			}
		})
	}
}

// A resume says that the last turn may be cut off, whether or not something
// made the lost Agent Offline first. A real Wait does not say so.
func TestResumeAfterLostHostKeepsTruncationWarning(t *testing.T) {
	requireAllProcessesVisible(t)
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		for _, recorded := range []bool{false, true} {
			t.Run(provider+map[bool]string{false: "/lost", true: "/wait"}[recorded], func(t *testing.T) {
				store, b, _ := visibleHostLostStore(t, provider)
				if recorded {
					code := 0
					journal, err := terminationJournalForRegistryPath(store.Path())
					if err == nil {
						err = journal.append(coremetadata.TerminationEvidence{Source: coremetadata.TerminationSourceSupervisor, Classification: coremetadata.TerminationNormal, ObservedAt: time.Now().UTC(), PaneUID: b.Pane, AgentUID: b.Agent, Generation: b.Generation, OperationID: b.Operation, ExitCode: &code})
					}
					if err != nil {
						t.Fatal(err)
					}
				}
				if _, err := retireLostProcessHosts(context.Background(), store.Path()); err != nil {
					t.Fatal(err)
				}
				reg, _ := store.LoadReadOnly()
				got := listResumableProcessAgents(reg, processResumeFilter{})
				if len(got) != 1 || got[0].HostLost != nil || got[0].Previous.MayBeTruncated == recorded {
					t.Fatalf("candidates: %+v", got)
				}
			})
		}
	}
}
