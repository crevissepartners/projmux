package app

// A registered Claude helper must end only when it has read that its own
// registration changed or went away. Each case here makes one post-Ready check
// fail for a passing reason and asserts that the helper stays.
//
// The host is a stub in the test process that bounds each exchange as the real
// owner does: one deadline, armed at accept. The helper is a separate process
// the test starts, so the test can stop it and lower its limits. Everything
// lives in a disposable directory.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"golang.org/x/sys/unix"
)

const (
	unknownHelperChildEnv = "PMX_TEST_UNKNOWN_HELPER_CHILD"
	unknownHelperEnded    = "helper-end:"

	unknownCheck  = "check"
	unknownLookup = "lookup"
)

// TestClaudeHelperUnknownChild is the helper process of the tests below.
func TestClaudeHelperUnknownChild(t *testing.T) {
	if os.Getenv(unknownHelperChildEnv) != "1" {
		t.Skip("helper process entry")
	}
	var bootstrap claudeEndpointBootstrap
	if err := json.NewDecoder(os.Stdin).Decode(&bootstrap); err != nil {
		t.Fatal(err)
	}
	reason := serveClaudeRegistration(context.Background(), bootstrap, os.NewFile(3, "ack"), claudeEndpointIdleOptions{
		stat: (*intmetadata.Store).RegistryFileIdentity, now: time.Now, floor: claudeEndpointIdleRegistryFloor})
	fmt.Println(unknownHelperEnded + string(reason))
}

// unknownFault handles one exchange in the host's place. request is still
// unread; answer replies as a current owner would.
type unknownFault func(conn *net.UnixConn, answer func() error)

type unknownHost struct {
	proof claudeProcessProof

	mu           sync.Mutex
	registration *coremetadata.ClaudeRegistration
	generation   string
	// atAccept runs before the request is read and says whether it took the
	// exchange; onRequest runs after it, for kind.
	atAccept  func(conn *net.UnixConn) bool
	kind      string
	onRequest unknownFault
	faulted   chan struct{}
}

func (h *unknownHost) serve(listener *localipc.Listener) {
	for {
		conn, err := listener.Unix.AcceptUnix()
		if err != nil {
			return
		}
		h.exchange(conn)
	}
}

func (h *unknownHost) exchange(conn *net.UnixConn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(localipc.Deadline))
	h.mu.Lock()
	atAccept := h.atAccept
	h.mu.Unlock()
	var request claudeProcessCheck
	answer := func() error {
		h.mu.Lock()
		defer h.mu.Unlock()
		if claim := request.Helper; claim != nil {
			h.registration = nil
			if claim.Phase == "register" {
				registration := claim.Registration
				registration.Ready = true
				h.registration, h.generation = &registration, registration.Authority.RegistrationGeneration
			}
		}
		result := claudeProcessCheckResult{Process: h.proof.Process, Binding: h.proof.Binding, Valid: true, RegistrationGeneration: h.generation}
		if h.registration != nil {
			registration := *h.registration
			result.Registration = &registration
		}
		return localipc.WriteJSON(conn, result)
	}
	if atAccept != nil && atAccept(conn) {
		return
	}
	if localipc.ReadJSON(conn, &request) != nil {
		return
	}
	operation, _ := claudeProcessOperation(request)
	h.mu.Lock()
	var fault unknownFault
	if h.onRequest != nil && operation == h.kind {
		fault, h.onRequest = h.onRequest, nil
	}
	faulted := h.faulted
	h.mu.Unlock()
	if fault != nil {
		fault(conn, answer)
		close(faulted)
		return
	}
	_ = answer()
}

// arm makes the next request of kind go to fault, once.
func (h *unknownHost) arm(kind string, fault unknownFault) <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.kind, h.onRequest, h.faulted = kind, fault, make(chan struct{})
	return h.faulted
}

type unknownHelper struct {
	host                                *unknownHost
	cmd                                 *exec.Cmd
	registryPath, leaseDir, leaseSocket string
	hostDir, inboxDir                   string
	ended                               chan string
}

// startUnknownHelper registers one process host helper. The test process is
// both the host and the hook that started the helper, and its parent stands for
// the provider, which is the chain the registration verifies.
func startUnknownHelper(t *testing.T) *unknownHelper {
	t.Helper()
	root := shortTempDomain(t)
	identity := func(pid int) (coremetadata.ProcessIdentity, int) {
		process, parent, err := localipc.Process(pid)
		if err != nil {
			t.Fatalf("process %d: %v", pid, err)
		}
		return process, parent
	}
	self, parentPID := identity(os.Getpid())
	provider, _ := identity(parentPID)

	reg, activation := hostLostFixture(t)
	binding := activation.Binding
	pane, _ := reg.Pane(binding.PaneUID)
	pane.Status.Activation.Process.Child, pane.Status.Activation.Process.HostProcess = provider, self
	registryPath := intmetadata.PathFor(filepath.Join(root, "state"))
	if _, _, err := intmetadata.NewStore(registryPath).UpdateConvergent(func(r *coremetadata.Registry) error { *r = reg.Clone(); return nil }); err != nil {
		t.Fatal(err)
	}
	rewriteClaudeDeliveryRegistry(t, registryPath, func(r *coremetadata.Registry) {
		r.Projects = append(r.Projects, coremetadata.Project{Metadata: coremetadata.ObjectMeta{UID: "proj-somebody-else", Name: "somebody-else"}})
	})

	hostDir, inboxDir := filepath.Join(root, "h"), filepath.Join(root, "i")
	for _, dir := range []string{hostDir, inboxDir} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	hostSocket, err := localipc.Listen(filepath.Join(hostDir, "host.sock"))
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(inboxDir, "provider.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inbox.Close() })
	if err := os.Chmod(inbox.Addr().String(), 0o600); err != nil {
		t.Fatal(err)
	}
	proof := claudeProcessProof{Binding: processhost.Binding{Host: binding.HostInstanceID, Project: binding.ProjectUID, Window: binding.WindowUID,
		Agent: binding.AgentUID, Pane: binding.PaneUID, Generation: binding.Generation, Operation: binding.OperationID},
		Socket: hostSocket.Path, HostSocket: hostSocket.Identity(), Process: provider, HostProcess: self, Session: "session"}
	host := &unknownHost{proof: proof}
	served := make(chan struct{})
	go func() { defer close(served); host.serve(hostSocket) }()
	t.Cleanup(func() { _ = hostSocket.Close(); <-served })

	bootstrap := claudeEndpointBootstrap{RegistryPath: registryPath, AgentUID: binding.AgentUID, PaneUID: binding.PaneUID, Generation: binding.Generation,
		Registration: coremetadata.ClaudeRegistration{Authority: coremetadata.ClaudeAuthorityRef{SessionID: "session", Process: provider,
			LeaseProcess: provider, RegistrationGeneration: "registered"}},
		HookProcess: self, Socket: inbox.Addr().String(), Token: "fixture-token", ProcessProof: &proof}
	input, err := json.Marshal(bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	readAck, writeAck, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer readAck.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestClaudeHelperUnknownChild$")
	cmd.Env = []string{unknownHelperChildEnv + "=1", "HOME=" + root, "PATH=" + os.Getenv("PATH"), "GOMAXPROCS=1"}
	cmd.Stdin = strings.NewReader(string(input))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.ExtraFiles = []*os.File{writeAck}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = writeAck.Close()

	leaseDir := claudeadapter.ActivationLeaseDir(registryPath, binding.PaneUID, binding.Generation)
	h := &unknownHelper{host: host, cmd: cmd, registryPath: registryPath, leaseDir: leaseDir,
		leaseSocket: claudeadapter.LeaseSocket(registryPath, binding.PaneUID, binding.Generation, "registered"),
		hostDir:     hostDir, inboxDir: inboxDir, ended: make(chan string, 1)}
	waited := make(chan struct{})
	go func() {
		defer close(waited)
		reason := "process exited without a reason"
		for scanner := bufio.NewScanner(stdout); scanner.Scan(); {
			if rest, found := strings.CutPrefix(scanner.Text(), unknownHelperEnded); found {
				reason = rest
			}
		}
		_ = cmd.Wait()
		h.ended <- reason
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGCONT)
		_ = cmd.Process.Kill()
		<-waited
		// A killed helper leaves its own entries behind.
		_ = os.RemoveAll(leaseDir)
	})
	_ = readAck.SetReadDeadline(time.Now().Add(30 * time.Second))
	if n, err := readAck.Read(make([]byte, 1)); n != 1 {
		t.Fatalf("helper did not acknowledge: %v", err)
	}
	// Let the first idle tick run its Registry part.
	time.Sleep(500 * time.Millisecond)
	h.requireStays(t, 0)
	return h
}

// touch changes another record, which makes the next idle tick run its Registry
// part: two lookups after the plain check.
func (h *unknownHelper) touch(t *testing.T) {
	t.Helper()
	rewriteClaudeDeliveryRegistry(t, h.registryPath, func(reg *coremetadata.Registry) {
		other, _ := reg.Project("proj-somebody-else")
		other.Metadata.Name += "x"
	})
}

// requireStays fails when the helper ends within wait, or no longer answers
// readiness for the same registration afterwards.
func (h *unknownHelper) requireStays(t *testing.T, wait time.Duration) {
	t.Helper()
	select {
	case reason := <-h.ended:
		h.ended <- reason
		t.Fatalf("helper ended (%s); want it to stay", reason)
	case <-time.After(wait):
	}
	var last error
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		select {
		case reason := <-h.ended:
			h.ended <- reason
			t.Fatalf("helper ended (%s); want it to stay", reason)
		default:
		}
		conn, err := net.DialTimeout("unix", h.leaseSocket, time.Second)
		if err != nil {
			last = err
			continue
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, err := conn.Read(make([]byte, 1))
		_ = conn.Close()
		if n == 1 {
			return
		}
		last = err
	}
	t.Fatalf("helper stays but does not answer readiness: %v", last)
}

// A host that answers late, or not at all, does not prove the registration
// changed.
func TestClaudeHelperStaysWhenHostAnswerFails(t *testing.T) {
	t.Parallel()
	delayed := func(delay time.Duration) unknownFault {
		return func(_ *net.UnixConn, answer func() error) {
			time.Sleep(delay)
			_ = answer()
		}
	}
	silent := func(*net.UnixConn, func() error) {}
	invalid := func(conn *net.UnixConn, _ func() error) {
		_ = localipc.WriteJSON(conn, claudeProcessCheckResult{})
	}
	for _, tc := range []struct {
		name, kind string
		fault      unknownFault
	}{
		{"check answered after 2s", unknownCheck, delayed(2 * time.Second)},
		{"check answered after 4.9s", unknownCheck, delayed(4900 * time.Millisecond)},
		{"check answered after 5.1s", unknownCheck, delayed(5100 * time.Millisecond)},
		{"check answered after 7s", unknownCheck, delayed(7 * time.Second)},
		{"check closed without answer", unknownCheck, silent},
		{"check answered not valid", unknownCheck, invalid},
		{"lookup answered after 2s", unknownLookup, delayed(2 * time.Second)},
		{"lookup answered after 4.9s", unknownLookup, delayed(4900 * time.Millisecond)},
		{"lookup answered after 5.1s", unknownLookup, delayed(5100 * time.Millisecond)},
		{"lookup answered after 7s", unknownLookup, delayed(7 * time.Second)},
		{"lookup closed without answer", unknownLookup, silent},
		{"lookup answered not valid", unknownLookup, invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := startUnknownHelper(t)
			faulted := h.host.arm(tc.kind, tc.fault)
			if tc.kind == unknownLookup {
				h.touch(t)
			}
			select {
			case <-faulted:
			case <-time.After(15 * time.Second):
				t.Fatal("the fault was not reached")
			}
			h.requireStays(t, time.Second)
		})
	}
}

// A local read, lstat, or descriptor failure that passes does not prove it
// either.
func TestClaudeHelperStaysWhenLocalCheckFailsOnce(t *testing.T) {
	t.Parallel()
	const held = 500 * time.Millisecond
	unreadable := func(t *testing.T, path string, restore os.FileMode) {
		t.Helper()
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := os.Chmod(path, restore); err != nil {
				t.Error(err)
			}
		}()
		time.Sleep(held)
	}
	for _, tc := range []struct {
		name string
		fail func(*testing.T, *unknownHelper)
	}{
		{"own Registry read refused", func(t *testing.T, h *unknownHelper) { unreadable(t, h.registryPath, 0o600) }},
		{"lease socket lstat refused", func(t *testing.T, h *unknownHelper) { unreadable(t, h.leaseDir, 0o700) }},
		{"messaging socket lstat refused", func(t *testing.T, h *unknownHelper) { unreadable(t, h.inboxDir, 0o700) }},
		{"host socket lstat refused", func(t *testing.T, h *unknownHelper) { unreadable(t, h.hostDir, 0o700) }},
		{"no free descriptor", func(t *testing.T, h *unknownHelper) {
			var old unix.Rlimit
			if err := unix.Prlimit(h.cmd.Process.Pid, unix.RLIMIT_NOFILE, &unix.Rlimit{Cur: 0, Max: 4096}, &old); err != nil {
				t.Skipf("prlimit: %v", err)
			}
			time.Sleep(held)
			_ = unix.Prlimit(h.cmd.Process.Pid, unix.RLIMIT_NOFILE, &old, nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := startUnknownHelper(t)
			tc.fail(t, h)
			h.requireStays(t, time.Second)
		})
	}
}

// requestArrived reports whether the peer has written anything yet.
func requestArrived(conn *net.UnixConn) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	arrived := false
	_ = raw.Control(func(fd uintptr) {
		n, _, err := unix.Recvfrom(int(fd), make([]byte, 1), unix.MSG_PEEK|unix.MSG_DONTWAIT)
		arrived = err == nil && n > 0
	})
	return arrived
}

// A stall of the whole machine stops the helper in the middle of an exchange.
// SIGSTOP on the helper the test started stands for it, past the 5s bound.
func TestClaudeHelperStaysAcrossAStall(t *testing.T) {
	t.Parallel()
	const stall = 6 * time.Second
	// giveUp is the owner's own bound expiring during the stall: it closes
	// without an answer before the helper runs again.
	giveUp := func(conn *net.UnixConn, process *os.Process) {
		time.Sleep(localipc.Deadline + 100*time.Millisecond)
		_ = conn.Close()
		time.Sleep(stall - localipc.Deadline - 100*time.Millisecond)
		_ = process.Signal(syscall.SIGCONT)
	}
	for trial := range 3 {
		for _, answered := range []bool{true, false} {
			name := "helper stopped after writing, host gives up"
			if answered {
				name = "helper stopped after writing, host answers"
			}
			t.Run(fmt.Sprintf("%s/%d", name, trial), func(t *testing.T) {
				t.Parallel()
				h := startUnknownHelper(t)
				process := h.cmd.Process
				faulted := h.host.arm(unknownCheck, func(conn *net.UnixConn, answer func() error) {
					_ = process.Signal(syscall.SIGSTOP)
					if !answered {
						giveUp(conn, process)
						return
					}
					_ = answer()
					time.Sleep(stall)
					_ = process.Signal(syscall.SIGCONT)
				})
				select {
				case <-faulted:
				case <-time.After(30 * time.Second):
					t.Fatal("the stall was not reached")
				}
				h.requireStays(t, time.Second)
			})
		}
		t.Run(fmt.Sprintf("helper stopped before its request is written/%d", trial), func(t *testing.T) {
			t.Parallel()
			h := startUnknownHelper(t)
			process := h.cmd.Process
			var missed atomic.Int64
			stalled := make(chan struct{})
			h.host.mu.Lock()
			h.host.atAccept = func(conn *net.UnixConn) bool {
				_ = process.Signal(syscall.SIGSTOP)
				time.Sleep(2 * time.Millisecond)
				if requestArrived(conn) {
					missed.Add(1)
					_ = process.Signal(syscall.SIGCONT)
					return false
				}
				h.host.mu.Lock()
				h.host.atAccept = nil
				h.host.mu.Unlock()
				giveUp(conn, process)
				close(stalled)
				return true
			}
			h.host.mu.Unlock()
			select {
			case <-stalled:
			case <-time.After(30 * time.Second):
				t.Skipf("the helper was never stopped before its write (%d tries)", missed.Load())
			}
			t.Logf("stopped before the write after %d tries that came too late", missed.Load())
			h.requireStays(t, time.Second)
		})
	}
}

// The tmux helper runs the same loop, so its own failed reads end it too.
func TestClaudeTmuxHelperStaysWhenLocalCheckFailsOnce(t *testing.T) {
	t.Parallel()
	f := newClaudeEndpointTestFixture(t)
	_, done := f.start(t)
	time.Sleep(500 * time.Millisecond)
	path := f.bootstrap.RegistryPath
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		t.Fatalf("tmux helper ended (serve returned %v); want it to stay", err)
	case <-time.After(time.Second):
	}
}

// The same outcome with the real owner: one failed Registry check of its own
// answers "not valid", and the real helper ends.
func TestClaudeRealOwnerHelperStaysWhenOwnerCheckFailsOnce(t *testing.T) {
	journal := filepath.Join(shortTempDomain(t), "journal.jsonl")
	t.Setenv("PMX_TEST_HELPER_JOURNAL", journal)
	var fail, failed atomic.Bool
	ownerCheck := func(path string) func(context.Context, processhost.Binding) error {
		store := intmetadata.NewStore(path)
		return func(ctx context.Context, binding processhost.Binding) error {
			if fail.CompareAndSwap(true, false) {
				failed.Store(true)
				return errors.New("injected passing Registry read failure")
			}
			reg, err := store.LoadDegradedReadOnlyReused()
			if err != nil {
				return err
			}
			pane, ok := reg.Pane(binding.Pane)
			if !ok || pane.Status.ProcessSession == nil || pane.Status.ProcessSession.Binding.Generation != binding.Generation {
				return processhost.ErrStale
			}
			return ctx.Err()
		}
	}
	f := newProcessClaudeFixtureWithOwnerCheck(t, nil, "", shortTempDomain(t), ownerCheck)
	proof := f.proof(t, func() bool { return processClaudeLeaseHookWaitComplete(f.root) })
	registration, err := lookupClaudeProcessRegistration(proof)
	if err != nil {
		t.Fatal(err)
	}
	ended := func() bool {
		data, _ := os.ReadFile(journal)
		return strings.Contains(string(data), string(diagnostics.ClaudeRegistrationEndedNotCurrent))
	}
	time.Sleep(time.Second)
	if ended() {
		t.Fatal("helper ended before the injection")
	}
	fail.Store(true)
	// A change to the Agent's own record makes the owner judge the whole
	// Registry again at once.
	if _, err := f.store.Update(func(reg *coremetadata.Registry) error {
		agent, _ := reg.Agent(f.binding.Agent)
		if agent.Metadata.Annotations == nil {
			agent.Metadata.Annotations = map[string]string{}
		}
		agent.Metadata.Annotations["test"] = "changed"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline) && !ended(); {
		time.Sleep(100 * time.Millisecond)
	}
	if !failed.Load() {
		t.Fatal("the injected owner failure was not reached")
	}
	if ended() {
		_, lookupErr := lookupClaudeProcessRegistration(proof)
		t.Fatalf("real helper ended (%s) after one owner check failure; lease pid %d, lookup after it: %v; want it to stay",
			diagnostics.ClaudeRegistrationEndedNotCurrent, registration.Authority.LeaseProcess.PID, lookupErr)
	}
}
