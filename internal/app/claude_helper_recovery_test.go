package app

// The final refusal of a send to or from a process-host Claude Agent names
// `agent stop` and `agent resume` only on proof that its registration helper
// ended while its provider runs. Anything less names a retry, and a gone
// provider names nothing. The CLI and the SDK send in the same words. A route
// judgment that is not a send's final refusal asks the owner nothing more.

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
)

const (
	recoveryStaleRefusal     = "claude registration lease is stale or unavailable"
	recoveryAuthorityRefusal = "process Claude authority is unavailable"
	recoveryRetry            = "; retry the send shortly"
)

func recoveryCommands(uid string) string {
	return "; the Claude registration helper of this Agent has ended: retry the send shortly, and if it is refused the same way, run `projmux agent stop uid:" + uid +
		"` and then `projmux agent resume uid:" + uid + " --detach -- <prompt>` from outside that Agent's own session; the stop ends its session and loses the turn it is running"
}

// requireRouteRefusals resolves the Agent as the CLI and as the SDK do. An
// empty want is a route that resolves. A judgment adds no next action.
func requireRouteRefusals(t *testing.T, registryPath string, reg coremetadata.Registry, agentUID, want string) {
	t.Helper()
	agent, ok := reg.Agent(agentUID)
	if !ok {
		t.Fatal("no Agent")
	}
	cli := liveAgentMessageRouteResolver{registryPath: registryPath}
	_, err := cli.Resolve(reg, *agent)
	if got := refusalText(err); got != want {
		t.Errorf("CLI refusal = %q, want %q", got, want)
	}
	sdk := agentmessages.New(agentmessages.Options{RegistryPath: registryPath, StateDir: recoveryStateDir(registryPath)})
	_, err = sdk.ResolveRoute(context.Background(), reg, *agent)
	if got := refusalText(err); got != want {
		t.Errorf("SDK refusal = %q, want %q", got, want)
	}
}

func refusalText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func recoveryStateDir(registryPath string) string { return filepath.Dir(filepath.Dir(registryPath)) }

const recoverySender = "agent-recovery-sender"

// noDispatchWait hides the dispatch locks from a send, so that a test holding
// one is judged at once instead of after it.
type noDispatchWait struct{ agentmessages.Store }

// recoveryServices are the CLI's and the SDK's send, from a sender whose route
// stands, over reg.
func recoveryServices(registryPath string, reg coremetadata.Registry) map[string]agentmessages.Service {
	command := &agentCommand{messagePaths: agentMessagePaths{registryPath: registryPath},
		messageStore: messagestore.NewStore(recoveryStateDir(registryPath)),
		messageRoute: liveAgentMessageRouteResolver{registryPath: registryPath}}
	services := map[string]agentmessages.Service{
		"CLI": command.peerMessageService(),
		"SDK": agentmessages.New(agentmessages.Options{RegistryPath: registryPath, StateDir: recoveryStateDir(registryPath)}),
	}
	sender := coremetadata.Agent{Metadata: coremetadata.ObjectMeta{UID: recoverySender, Name: "sender"}, Spec: coremetadata.AgentSpec{Provider: aiModeClaude}}
	agent := func(_ context.Context, reg coremetadata.Registry, ref, _ string) (coremetadata.Agent, error) {
		if strings.Contains(ref, recoverySender) {
			return sender, nil
		}
		found, ok := reg.Agent(strings.TrimPrefix(ref, "uid:"))
		if !ok {
			return coremetadata.Agent{}, errors.New("no Agent")
		}
		return found.Clone(), nil
	}
	for name, service := range services {
		route := service.ResolveRoute
		service.ResolveRoute = func(ctx context.Context, reg coremetadata.Registry, a coremetadata.Agent) (coremetadata.AgentRouteRef, error) {
			if a.Metadata.UID == recoverySender {
				return coremetadata.AgentRouteRef{}, nil
			}
			return route(ctx, reg, a)
		}
		service.ResolveSource, service.ResolveAgent = agent, agent
		service.LoadRegistry = func() (coremetadata.Registry, error) { return reg.Clone(), nil }
		service.RequireCapability = func(string, coremetadata.Agent) error { return nil }
		service.Deferred = func(context.Context, coremetadata.Registry, coremetadata.Agent, coremetadata.Agent, coremetadata.AgentRouteRef, string, string, string, time.Duration, func(agentmessages.Receipt, int) error) (bool, error) {
			return false, nil
		}
		services[name] = service
	}
	return services
}

func recoverySend(ctx context.Context, service agentmessages.Service, source, target string) error {
	_, err := service.Send(ctx, agentmessages.SendRequest{Source: "uid:" + source, Target: "uid:" + target, Text: "text", TTL: time.Minute})
	return err
}

// requireRefusals judges the route bare and sends to the Agent: the send's
// refusal is the judged one behind the CLI's words, followed by next.
func requireRefusals(t *testing.T, registryPath string, reg coremetadata.Registry, agentUID, refusal, next string) {
	t.Helper()
	requireRouteRefusals(t, registryPath, reg, agentUID, refusal)
	for name, service := range recoveryServices(registryPath, reg) {
		service.Store = noDispatchWait{service.Store}
		want := "agent message send: target Agent is not eligible: " + refusal + next
		if got := refusalText(recoverySend(context.Background(), service, recoverySender, agentUID)); got != want {
			t.Errorf("%s send refusal = %q, want %q", name, got, want)
		}
	}
}

// registeredRecoveryFixture is a real owner with its real helper registered.
func registeredRecoveryFixture(t *testing.T) (*processClaudeFixture, coremetadata.ClaudeAuthorityRef) {
	t.Helper()
	f := newProcessClaudeFixture(t, processClaudeLeaseReadyProvider)
	proof := f.proof(t, func() bool { return processClaudeLeaseHookWaitComplete(f.root) })
	registration, err := lookupClaudeProcessRegistration(proof)
	if err != nil {
		t.Fatal(err)
	}
	authority := registration.Authority
	loaded := mustLoadClaudeIdleOwn(t, f.path)
	pane, _ := loaded.Pane(f.binding.Pane)
	generation := pane.Status.Activation.Process.Binding.Generation
	// A killed helper leaves its own entries behind, which the owner's cleanup
	// at Wait does not remove.
	t.Cleanup(func() {
		lease := claudeadapter.LeaseSocket(f.path, f.binding.Pane, generation, authority.RegistrationGeneration)
		_ = os.Remove(lease)
		_ = os.Remove(lease + ".json")
		_ = os.Remove(claudeadapter.CoordinationSocket(f.path, claudeCoordinationTarget{AgentUID: f.binding.Agent, PaneUID: f.binding.Pane,
			Generation: generation, Provider: aiModeClaude, Authority: authority}))
	})
	requireRouteRefusals(t, f.path, mustLoadClaudeIdleOwn(t, f.path), f.binding.Agent, "")
	return f, authority
}

func killRecoveryHelper(t *testing.T, lease coremetadata.ProcessIdentity) {
	t.Helper()
	if current, _, err := localipc.Process(lease.PID); err != nil || current != lease {
		t.Fatalf("owned helper birth changed: %v", err)
	}
	if err := syscall.Kill(lease.PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if current, _, err := localipc.Process(lease.PID); errors.Is(err, localipc.ErrProcessAbsent) || err == nil && current != lease {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("helper outlived its kill")
		}
	}
}

// A killed helper clears nothing: the owner still names it.
func TestClaudeRefusalRecoveryForAKilledHelper(t *testing.T) {
	f, authority := registeredRecoveryFixture(t)
	killRecoveryHelper(t, authority.LeaseProcess)
	reg := mustLoadClaudeIdleOwn(t, f.path)
	uid := f.binding.Agent
	requireRefusals(t, f.path, reg, uid, recoveryStaleRefusal, recoveryCommands(uid))

	// A held dispatch lock can be an owner putting the Agent to sleep.
	unlock, err := messagestore.NewStore(filepath.Dir(filepath.Dir(f.path))).LockTargetDispatch(uid, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	requireRefusals(t, f.path, reg, uid, recoveryStaleRefusal, recoveryRetry)
	unlock()
}

// A helper that ends on its own proof clears its registration from the owner.
func TestClaudeRefusalRecoveryForAnEndedHelper(t *testing.T) {
	f, authority := registeredRecoveryFixture(t)
	loaded := mustLoadClaudeIdleOwn(t, f.path)
	pane, _ := loaded.Pane(f.binding.Pane)
	lease := claudeadapter.LeaseSocket(f.path, f.binding.Pane, pane.Status.Activation.Process.Binding.Generation, authority.RegistrationGeneration)
	proof := f.proof(t)
	if err := os.Remove(lease); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := lookupClaudeProcessRegistration(proof); claudeRegistrationEvidence(err) != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the helper did not clear its registration")
		}
	}
	uid := f.binding.Agent
	reg := mustLoadClaudeIdleOwn(t, f.path)
	requireRefusals(t, f.path, reg, uid, recoveryAuthorityRefusal, recoveryCommands(uid))

	// The provider ends: the same Registry read names no recovery.
	if err := f.handle.Stop(f.binding); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := f.handle.Wait(ctx, f.binding); err != nil {
		t.Fatal(err)
	}
	requireRefusals(t, f.path, reg, uid, recoveryAuthorityRefusal, "")
}

// recoveryOwner stands in for the owner of a real child and grandchild of the
// test process, and answers every lookup with what answer holds.
type recoveryOwner struct {
	registryPath, socket string
	reg                  coremetadata.Registry
	uid                  string
	provider             coremetadata.ProcessIdentity

	lookups atomic.Int32

	mu     sync.Mutex
	answer func(claudeProcessCheckResult) (claudeProcessCheckResult, bool)
}

func startRecoveryOwner(t *testing.T) *recoveryOwner {
	t.Helper()
	root := shortTempDomain(t)
	supervisor := exec.Command("sh", "-c", "sleep 60 & echo $!; wait")
	supervisor.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := supervisor.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := supervisor.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-supervisor.Process.Pid, syscall.SIGKILL)
		_ = supervisor.Wait()
	})
	line := make([]byte, 32)
	n, err := out.Read(line)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(line[:n])))
	if err != nil {
		t.Fatal(err)
	}
	provider, _, err := localipc.Process(pid)
	if err != nil {
		t.Fatal(err)
	}
	host, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}

	reg, activation := hostLostFixture(t)
	binding := activation.Binding
	pane, _ := reg.Pane(binding.PaneUID)
	pane.Status.Activation.Process.Child, pane.Status.Activation.Process.HostProcess = provider, host
	registryPath := intmetadata.PathFor(filepath.Join(root, "state"))
	if _, _, err := intmetadata.NewStore(registryPath).UpdateConvergent(func(r *coremetadata.Registry) error { *r = reg.Clone(); return nil }); err != nil {
		t.Fatal(err)
	}
	o := &recoveryOwner{registryPath: registryPath, socket: processClaudeHostSocket(registryPath, binding.PaneUID, binding.Generation),
		reg: reg, uid: binding.AgentUID, provider: provider}
	if err := os.MkdirAll(filepath.Dir(o.socket), 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err := localipc.Listen(o.socket)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		for {
			conn, err := listener.Unix.AcceptUnix()
			if err != nil {
				return
			}
			o.exchange(conn)
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		<-served
		_ = os.RemoveAll(filepath.Dir(o.socket))
	})
	return o
}

func (o *recoveryOwner) exchange(conn *net.UnixConn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(localipc.Deadline))
	var request claudeProcessCheck
	if localipc.ReadJSON(conn, &request) != nil {
		return
	}
	o.lookups.Add(1)
	o.mu.Lock()
	defer o.mu.Unlock()
	result, send := o.answer(claudeProcessCheckResult{Process: o.provider, Binding: request.Binding, Valid: true})
	if send {
		_ = localipc.WriteJSON(conn, result)
	}
}

func (o *recoveryOwner) answers(answer func(claudeProcessCheckResult) (claudeProcessCheckResult, bool)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.answer = answer
}

// registered answers a registration held by lease.
func (o *recoveryOwner) registered(lease coremetadata.ProcessIdentity) func(claudeProcessCheckResult) (claudeProcessCheckResult, bool) {
	return func(result claudeProcessCheckResult) (claudeProcessCheckResult, bool) {
		result.RegistrationGeneration = "registered"
		result.Registration = &coremetadata.ClaudeRegistration{Ready: true, Authority: coremetadata.ClaudeAuthorityRef{
			SessionID: "session", Process: o.provider, LeaseProcess: lease, RegistrationGeneration: "registered"}}
		return result, true
	}
}

func clearedRegistration(result claudeProcessCheckResult) (claudeProcessCheckResult, bool) {
	result.RegistrationGeneration = "registered"
	return result, true
}

func TestClaudeRefusalRecoveryNeedsProof(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// arrange sets what the owner answers and may change the Registry the
		// sender read.
		arrange func(*testing.T, *recoveryOwner)
		refusal string
		// next is "retry", "recover", or empty.
		next string
	}{
		{"cleared registration", func(_ *testing.T, o *recoveryOwner) { o.answers(clearedRegistration) }, recoveryAuthorityRefusal, "recover"},
		{"not registered yet", func(_ *testing.T, o *recoveryOwner) {
			o.answers(func(r claudeProcessCheckResult) (claudeProcessCheckResult, bool) { return r, true })
		}, recoveryAuthorityRefusal, "retry"},
		{"owner could not judge", func(_ *testing.T, o *recoveryOwner) {
			o.answers(func(claudeProcessCheckResult) (claudeProcessCheckResult, bool) {
				return claudeProcessCheckResult{Unjudged: true}, true
			})
		}, recoveryAuthorityRefusal, "retry"},
		{"owner closed without answer", func(_ *testing.T, o *recoveryOwner) {
			o.answers(func(r claudeProcessCheckResult) (claudeProcessCheckResult, bool) { return r, false })
		}, recoveryAuthorityRefusal, "retry"},
		{"owner socket missing", func(t *testing.T, o *recoveryOwner) {
			o.answers(clearedRegistration)
			if err := os.Remove(o.socket); err != nil {
				t.Fatal(err)
			}
		}, recoveryAuthorityRefusal, "retry"},
		{"live helper without a lease socket", func(t *testing.T, o *recoveryOwner) {
			self, _, err := localipc.Process(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			o.answers(o.registered(self))
		}, recoveryStaleRefusal, "retry"},
		{"helper process gone", func(_ *testing.T, o *recoveryOwner) {
			lease := o.provider
			lease.Start = "another-birth"
			o.answers(o.registered(lease))
		}, recoveryStaleRefusal, "recover"},
		{"provider process gone", func(_ *testing.T, o *recoveryOwner) {
			o.answers(clearedRegistration)
			agent, _ := o.reg.Agent(o.uid)
			pane, _ := o.reg.Pane(agent.Status.PaneRef)
			pane.Status.Activation.Process.Child.Start = "another-birth"
		}, recoveryAuthorityRefusal, ""},
		{"Agent asleep or stopped", func(_ *testing.T, o *recoveryOwner) {
			o.answers(clearedRegistration)
			agent, _ := o.reg.Agent(o.uid)
			agent.Status.Phase = coremetadata.PhaseOffline
		}, recoveryAuthorityRefusal, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			o := startRecoveryOwner(t)
			tc.arrange(t, o)
			next := ""
			switch tc.next {
			case "retry":
				next = recoveryRetry
			case "recover":
				next = recoveryCommands(o.uid)
			}
			requireRefusals(t, o.registryPath, o.reg, o.uid, tc.refusal, next)
		})
	}
}

// A tmux Claude Agent and a Codex Agent keep their refusals byte for byte.
func TestClaudeRefusalRecoveryLeavesOtherAgents(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*coremetadata.Agent, *coremetadata.Pane){
		"tmux": func(_ *coremetadata.Agent, pane *coremetadata.Pane) {
			pane.Spec.Runtime.Kind = coremetadata.RuntimeTmux
		},
		"codex": func(agent *coremetadata.Agent, _ *coremetadata.Pane) { agent.Spec.Provider = aiModeCodex },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := startRecoveryOwner(t)
			o.answers(clearedRegistration)
			agent, _ := o.reg.Agent(o.uid)
			pane, _ := o.reg.Pane(agent.Status.PaneRef)
			change(agent, pane)
			for name, service := range recoveryServices(o.registryPath, o.reg) {
				err := recoverySend(context.Background(), service, recoverySender, o.uid)
				if err == nil || strings.Contains(err.Error(), "retry the send") || strings.Contains(err.Error(), "agent stop") {
					t.Fatalf("%s refusal = %v", name, err)
				}
			}
		})
	}
}

// staleTarget refuses the target of a send as a route judgment would, without
// asking the owner: every lookup the owner then serves explains a refusal.
func staleTarget(context.Context, coremetadata.Registry, coremetadata.Agent) (coremetadata.AgentRouteRef, error) {
	return coremetadata.AgentRouteRef{}, agentmessages.StaleClaudeRoute(errors.New(recoveryAuthorityRefusal))
}

// dispatched leaves uid's dispatch lock file behind, as an earlier delivery
// does: a refused send then waits for the lock and judges once more.
func (o *recoveryOwner) dispatched(t *testing.T) {
	t.Helper()
	unlock, err := messagestore.NewStore(recoveryStateDir(o.registryPath)).LockTargetDispatch(o.uid, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestClaudeRefusalRecoveryAsksOnlyForTheFinalRefusal(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"CLI", "SDK"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := startRecoveryOwner(t)
			o.answers(clearedRegistration)
			o.dispatched(t)
			service := recoveryServices(o.registryPath, o.reg)[name]
			requireLookups := func(want int32, err error, explained bool) {
				t.Helper()
				if got := o.lookups.Swap(0); got != want {
					t.Errorf("lookups = %d, want %d (%v)", got, want, err)
				}
				if got := strings.Contains(refusalText(err), "agent stop"); got != explained {
					t.Errorf("explained = %t, want %t: %v", got, explained, err)
				}
			}

			// The real judgment, before and after the wait, asks once each; the
			// final refusal asks once more.
			requireLookups(3, recoverySend(context.Background(), service, recoverySender, o.uid), true)

			// Refused, waited for the lock and refused again: one explanation.
			service.ResolveTarget = staleTarget
			requireLookups(1, recoverySend(context.Background(), service, recoverySender, o.uid), true)

			// The Agent's own send, refused as its source.
			source := service
			source.ResolveRoute = func(ctx context.Context, reg coremetadata.Registry, a coremetadata.Agent) (coremetadata.AgentRouteRef, error) {
				return staleTarget(ctx, reg, a)
			}
			requireLookups(1, recoverySend(context.Background(), source, o.uid, o.uid), true)

			// Refused, then taken by the claim after the wait: no explanation.
			woken := service
			waited := false
			woken.Deferred = func(context.Context, coremetadata.Registry, coremetadata.Agent, coremetadata.Agent, coremetadata.AgentRouteRef, string, string, string, time.Duration, func(agentmessages.Receipt, int) error) (bool, error) {
				handled := waited
				waited = true
				return handled, nil
			}
			requireLookups(0, recoverySend(context.Background(), woken, recoverySender, o.uid), false)

			// An operator send is refused the same way.
			_, err := service.SendOperator(context.Background(), agentmessages.OperatorSendRequest{Client: "client-x", Target: "uid:" + o.uid, Payload: "text", TTL: time.Minute})
			requireLookups(1, err, true)
		})
	}
}

// Status judges a route and drops the words of a refusal: an owner slow to
// answer a second question must not turn a stale receipt into an error.
func TestClaudeRefusalRecoveryLeavesStatusAlone(t *testing.T) {
	t.Parallel()
	o := startRecoveryOwner(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var asked atomic.Int32
	o.answers(func(r claudeProcessCheckResult) (claudeProcessCheckResult, bool) {
		// The caller gives up while a second question is being answered.
		if asked.Add(1) > 1 {
			cancel()
			<-release
		}
		return clearedRegistration(r)
	})
	store := messagestore.NewStore(recoveryStateDir(o.registryPath))
	envelope := refusalReasonEnvelopeFixture()
	envelope.ReplyTo, envelope.Target.AgentUID = "", o.uid
	if _, _, err := store.PutAccepted(envelope, "claude-coordination"); err != nil {
		t.Fatal(err)
	}
	service := recoveryServices(o.registryPath, o.reg)["SDK"]
	receipt, err := service.Status(ctx, envelope.MessageRef)
	if err != nil || receipt.Delivery.Reason != "target-activation-stale" || o.lookups.Load() != 1 {
		t.Fatalf("receipt = %+v err = %v lookups = %d", receipt.Delivery, err, o.lookups.Load())
	}
}

// An owner may take the dispatch lock while it is being asked.
func TestClaudeRefusalRecoveryReadsTheLockBehindItsProof(t *testing.T) {
	t.Parallel()
	o := startRecoveryOwner(t)
	var unlock func()
	o.answers(func(r claudeProcessCheckResult) (claudeProcessCheckResult, bool) {
		held, err := messagestore.NewStore(recoveryStateDir(o.registryPath)).LockTargetDispatch(o.uid, time.Second)
		if err != nil {
			t.Error(err)
		}
		unlock = held
		return clearedRegistration(r)
	})
	service := recoveryServices(o.registryPath, o.reg)["SDK"]
	service.Store = noDispatchWait{service.Store}
	service.ResolveTarget = staleTarget
	err := recoverySend(context.Background(), service, recoverySender, o.uid)
	if want := "agent message send: target Agent is not eligible: " + recoveryAuthorityRefusal + recoveryRetry; refusalText(err) != want {
		t.Errorf("refusal = %q, want %q", refusalText(err), want)
	}
	if unlock != nil {
		unlock()
	}
}

// Asking why writes nothing to the owner, so a cancelled send stops waiting.
func TestClaudeRefusalRecoveryStopsAskingWhenCancelled(t *testing.T) {
	t.Parallel()
	o := startRecoveryOwner(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o.answers(func(r claudeProcessCheckResult) (claudeProcessCheckResult, bool) {
		cancel()
		<-release
		return r, false
	})
	service := recoveryServices(o.registryPath, o.reg)["SDK"]
	service.Store = noDispatchWait{service.Store}
	service.ResolveTarget = staleTarget
	started := time.Now()
	err := recoverySend(ctx, service, recoverySender, o.uid)
	if waited := time.Since(started); waited >= localipc.Deadline/2 || !errors.Is(err, context.Canceled) {
		t.Fatalf("waited %v, err = %v", waited, err)
	}
}
