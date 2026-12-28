package app

// A registered Claude helper ends only when it has read that its own
// registration changed or went away. Each "stays" case makes one post-Ready
// check fail for a passing reason; each "ends" case takes the proof away.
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
	var evidence diagnostics.ClaudeRegistrationEvidence
	reason := serveClaudeRegistration(context.Background(), bootstrap, os.NewFile(3, "ack"), claudeEndpointIdleOptions{
		stat: (*intmetadata.Store).RegistryFileIdentity, now: time.Now, floor: claudeEndpointIdleRegistryFloor,
		ended: func(proved diagnostics.ClaudeRegistrationEvidence) { evidence = proved }})
	fmt.Println(unknownHelperEnded + string(reason) + " " + string(evidence))
}

// unknownFault handles one exchange in the host's place. request is still
// unread; answer replies as a current owner would.
type unknownFault func(conn *net.UnixConn, answer func() error)

type unknownHost struct {
	proof    claudeProcessProof
	listener *localipc.Listener

	mu           sync.Mutex
	registration *coremetadata.ClaudeRegistration
	generation   string
	// unjudged, while set, answers every request as a host that cannot read.
	unjudged bool
	// atAccept runs before the request is read and says whether it took the
	// exchange; onRequest runs after it, for kind.
	atAccept  func(conn *net.UnixConn) bool
	kind      string
	onRequest unknownFault
	faulted   chan struct{}
}

func (h *unknownHost) serve() {
	for {
		conn, err := h.listener.Unix.AcceptUnix()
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
		if h.unjudged {
			return localipc.WriteJSON(conn, claudeProcessCheckResult{Unjudged: true})
		}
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
		// A later host may answer with members this helper does not know.
		return localipc.WriteJSON(conn, struct {
			claudeProcessCheckResult
			Later string
		}{result, "unknown to this helper"})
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

func (h *unknownHost) change(change func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	change()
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
	inbox.SetUnlinkOnClose(false)
	t.Cleanup(func() { _ = inbox.Close() })
	if err := os.Chmod(inbox.Addr().String(), 0o600); err != nil {
		t.Fatal(err)
	}
	proof := claudeProcessProof{Binding: processhost.Binding{Host: binding.HostInstanceID, Project: binding.ProjectUID, Window: binding.WindowUID,
		Agent: binding.AgentUID, Pane: binding.PaneUID, Generation: binding.Generation, Operation: binding.OperationID},
		Socket: hostSocket.Path, HostSocket: hostSocket.Identity(), Process: provider, HostProcess: self, Session: "session"}
	host := &unknownHost{proof: proof, listener: hostSocket}
	served := make(chan struct{})
	go func() { defer close(served); host.serve() }()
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
				reason = strings.TrimSpace(rest)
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

// route is the helper's registration as a sender resolves it, and the socket a
// delivery connects to.
func (h *unknownHelper) route(t *testing.T) (coremetadata.AgentRouteRef, string) {
	t.Helper()
	reg := mustLoadClaudeIdleOwn(t, h.registryPath)
	route, refusal := processClaudeRouteResolver(h.registryPath, h.host.proof)(reg, h.host.proof.Binding.Agent)
	if refusal != "" {
		t.Fatal(refusal)
	}
	target, ok := claudeadapter.TargetForRoute(route)
	if !ok {
		t.Fatal("route has no coordination target")
	}
	return route, claudeadapter.CoordinationSocket(h.registryPath, target)
}

// requireLease runs the whole probe a sender makes, past the readiness byte to
// the coordination listener.
func (h *unknownHelper) requireLease(t *testing.T, route coremetadata.AgentRouteRef) {
	t.Helper()
	if outcome, step := classifyClaudeRegistrationLeaseStep(h.registryPath, route); outcome != claudeProbeReady {
		t.Fatalf("lease probe = %v at %v, want ready", outcome, step)
	}
}

// ready asks the helper once whether it admits delivery now.
func (h *unknownHelper) ready() (bool, error) {
	conn, err := net.DialTimeout("unix", h.leaseSocket, time.Second)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var answer [1]byte
	n, err := conn.Read(answer[:])
	return n == 1 && answer[0] == claudeadapter.LeaseReady, err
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
		ready, err := h.ready()
		if ready {
			return
		}
		last = err
	}
	t.Fatalf("helper stays but does not answer readiness: %v", last)
}

// requireRefuses fails when the helper admits delivery.
func (h *unknownHelper) requireRefuses(t *testing.T) {
	t.Helper()
	if ready, _ := h.ready(); ready {
		t.Fatal("delivery was admitted while a check could not answer")
	}
}

// requireEnds fails unless the helper ends soon for evidence.
func (h *unknownHelper) requireEnds(t *testing.T, evidence ...diagnostics.ClaudeRegistrationEvidence) {
	t.Helper()
	select {
	case reason := <-h.ended:
		h.ended <- reason
		for _, want := range evidence {
			if reason == string(diagnostics.ClaudeRegistrationEndedNotCurrent)+" "+string(want) {
				return
			}
		}
		t.Fatalf("helper ended (%s); want ended-not-current for %v", reason, evidence)
	case <-time.After(3 * time.Second):
		t.Fatal("helper stayed after the proof")
	}
}

// A host that answers late, not at all, or without judging does not prove the
// registration changed.
func TestClaudeHelperStaysWhenHostAnswerFails(t *testing.T) {
	t.Parallel()
	// Past the exchange bound. A plain check this late already stayed; a
	// lookup did not.
	late := func(_ *net.UnixConn, answer func() error) {
		time.Sleep(localipc.Deadline + 100*time.Millisecond)
		_ = answer()
	}
	silent := func(*net.UnixConn, func() error) {}
	unjudged := func(conn *net.UnixConn, _ func() error) {
		_ = localipc.WriteJSON(conn, claudeProcessCheckResult{Unjudged: true})
	}
	for _, tc := range []struct {
		name, kind string
		fault      unknownFault
	}{
		{"check closed without answer", unknownCheck, silent},
		{"check answered unjudged", unknownCheck, unjudged},
		{"lookup answered late", unknownLookup, late},
		{"lookup closed without answer", unknownLookup, silent},
		{"lookup answered unjudged", unknownLookup, unjudged},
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

// While the host cannot judge, delivery is refused; the same registration
// serves again once it can.
func TestClaudeHelperRefusesDeliveryWhileUnjudged(t *testing.T) {
	t.Parallel()
	h := startUnknownHelper(t)
	h.host.change(func() { h.host.unjudged = true })
	for range 3 {
		h.requireRefuses(t)
		time.Sleep(200 * time.Millisecond)
	}
	h.host.change(func() { h.host.unjudged = false })
	h.requireStays(t, time.Second)
}

// A local read, lstat, or descriptor failure that passes does not prove it
// either.
func TestClaudeHelperStaysWhenLocalCheckFailsOnce(t *testing.T) {
	t.Parallel()
	const held = 500 * time.Millisecond
	unreadable := func(t *testing.T, h *unknownHelper, path string, restore os.FileMode) {
		t.Helper()
		if os.Geteuid() == 0 {
			t.Skip("root reads a mode 0 path")
		}
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := os.Chmod(path, restore); err != nil {
				t.Error(err)
			}
		}()
		time.Sleep(held)
		h.requireRefuses(t)
	}
	for _, tc := range []struct {
		name string
		fail func(*testing.T, *unknownHelper)
	}{
		{"own Registry read refused", func(t *testing.T, h *unknownHelper) { unreadable(t, h, h.registryPath, 0o600) }},
		{"lease socket lstat refused", func(t *testing.T, h *unknownHelper) {
			// The test cannot reach the lease socket either while it is closed.
			if os.Geteuid() == 0 {
				t.Skip("root reads a mode 0 path")
			}
			if err := os.Chmod(h.leaseDir, 0); err != nil {
				t.Fatal(err)
			}
			time.Sleep(held)
			if err := os.Chmod(h.leaseDir, 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{"messaging socket lstat refused", func(t *testing.T, h *unknownHelper) { unreadable(t, h, h.inboxDir, 0o700) }},
		{"host socket lstat refused", func(t *testing.T, h *unknownHelper) { unreadable(t, h, h.hostDir, 0o700) }},
		// Not asked while it lasts: it cannot open what an answer needs. A peer
		// that connects for delivery meanwhile must not cost the listener.
		{"no free descriptor", func(t *testing.T, h *unknownHelper) {
			route, coordination := h.route(t)
			h.requireLease(t, route)
			var old unix.Rlimit
			if err := unix.Prlimit(h.cmd.Process.Pid, unix.RLIMIT_NOFILE, nil, &old); err != nil {
				t.Skipf("prlimit: %v", err)
			}
			// The hard limit stays, or an unprivileged test could not restore it.
			if err := unix.Prlimit(h.cmd.Process.Pid, unix.RLIMIT_NOFILE, &unix.Rlimit{Cur: 0, Max: old.Max}, nil); err != nil {
				t.Skipf("prlimit: %v", err)
			}
			peer, err := net.DialTimeout("unix", coordination, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(held)
			_ = peer.Close()
			if err := unix.Prlimit(h.cmd.Process.Pid, unix.RLIMIT_NOFILE, &old, nil); err != nil {
				t.Fatal(err)
			}
			h.requireStays(t, 0)
			h.requireLease(t, route)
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

// A proof still ends the helper, as soon as before.
func TestClaudeHelperEndsOnAProof(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		take     func(*testing.T, *unknownHelper)
		evidence []diagnostics.ClaudeRegistrationEvidence
	}{
		// How a host stops: its socket goes first, then it waits for the helper.
		"host socket removed": {func(t *testing.T, h *unknownHelper) { _ = h.host.listener.Close() },
			[]diagnostics.ClaudeRegistrationEvidence{diagnostics.ClaudeRegistrationEvidenceHostSocket}},
		"messaging socket replaced": {func(t *testing.T, h *unknownHelper) {
			path := filepath.Join(h.inboxDir, "provider.sock")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			replacement, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = replacement.Close() })
			if err := os.Chmod(path, 0o600); err != nil {
				t.Fatal(err)
			}
		}, []diagnostics.ClaudeRegistrationEvidence{diagnostics.ClaudeRegistrationEvidenceMessagingSocket}},
		"newer registration": {func(t *testing.T, h *unknownHelper) {
			h.host.change(func() {
				newer := *h.host.registration
				newer.Authority.RegistrationGeneration = "newer"
				h.host.registration = &newer
			})
			h.touch(t)
		}, []diagnostics.ClaudeRegistrationEvidence{diagnostics.ClaudeRegistrationEvidenceRegistryRoute}},
		// A host from before the unjudged member refuses without it.
		"older host refuses": {func(t *testing.T, h *unknownHelper) {
			h.host.arm(unknownCheck, func(conn *net.UnixConn, _ func() error) {
				_ = localipc.WriteJSON(conn, claudeProcessCheckResult{})
			})
		}, []diagnostics.ClaudeRegistrationEvidence{diagnostics.ClaudeRegistrationEvidenceHostAnswer}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startUnknownHelper(t)
			tc.take(t, h)
			h.requireEnds(t, tc.evidence...)
		})
	}
}

// What each local read proves, and what it does not.
func TestClaudeRegistrationLocalProofs(t *testing.T) {
	t.Parallel()
	require := func(t *testing.T, err error, want diagnostics.ClaudeRegistrationEvidence) {
		t.Helper()
		if got := claudeRegistrationEvidence(err); got != want || want != "" && !errors.Is(err, processhost.ErrStale) {
			t.Fatalf("error %v proves %q, want %q", err, got, want)
		}
	}
	exited := exec.Command("sleep", "60")
	if err := exited.Start(); err != nil {
		t.Fatal(err)
	}
	gone, _, err := localipc.Process(exited.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	const provider = diagnostics.ClaudeRegistrationEvidenceProviderProcess
	require(t, checkClaudeRegisteredProcess(gone, provider), "")
	other := gone
	other.Start += "-other"
	require(t, checkClaudeRegisteredProcess(other, provider), provider)
	_ = exited.Process.Kill()
	_ = exited.Wait()
	require(t, checkClaudeRegisteredProcess(gone, provider), provider)

	const socket = diagnostics.ClaudeRegistrationEvidenceHostSocket
	dir := shortTempDomain(t)
	path := filepath.Join(dir, "host.sock")
	refused := errors.New("inspection failed")
	require(t, checkClaudeRegisteredSocket(path, false, refused, socket), socket)
	require(t, checkClaudeRegisteredSocket(path, false, nil, socket), socket)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	require(t, checkClaudeRegisteredSocket(path, false, refused, socket), socket)
	require(t, checkClaudeRegisteredSocket(filepath.Join(path, "below-a-file"), false, refused, socket), socket)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	// A socket nobody accepts on refuses the connection. That is a proof only
	// once its host process is gone.
	listener, err := localipc.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	listener.Unix.SetUnlinkOnClose(false)
	if err := listener.Unix.Close(); err != nil {
		t.Fatal(err)
	}
	require(t, checkClaudeRegisteredSocket(path, false, refused, socket), "")
	self, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	proof := claudeProcessProof{Socket: path, HostSocket: listener.Identity(), Process: self, HostProcess: self}
	require(t, checkClaudeProcessHost(proof, false), "")
	proof.HostProcess = gone
	require(t, checkClaudeProcessHost(proof, false), diagnostics.ClaudeRegistrationEvidenceHostProcess)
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
// SIGSTOP on the helper the test started stands for it, past the 5s bound,
// between its connect and its write.
func TestClaudeHelperStaysAcrossAStall(t *testing.T) {
	t.Parallel()
	h := startUnknownHelper(t)
	process := h.cmd.Process
	var missed atomic.Int64
	stalled := make(chan struct{})
	h.host.change(func() {
		h.host.atAccept = func(conn *net.UnixConn) bool {
			_ = process.Signal(syscall.SIGSTOP)
			time.Sleep(2 * time.Millisecond)
			if requestArrived(conn) {
				missed.Add(1)
				_ = process.Signal(syscall.SIGCONT)
				return false
			}
			h.host.change(func() { h.host.atAccept = nil })
			// The owner's own bound expires: it closes without an answer
			// before the helper runs again.
			time.Sleep(localipc.Deadline + 100*time.Millisecond)
			_ = conn.Close()
			_ = process.Signal(syscall.SIGCONT)
			close(stalled)
			return true
		}
	})
	select {
	case <-stalled:
	case <-time.After(30 * time.Second):
		t.Skipf("the helper was never stopped before its write (%d tries)", missed.Load())
	}
	h.requireStays(t, time.Second)
}

// The tmux helper runs the same loop.
func TestClaudeTmuxHelperStaysWhenLocalCheckFailsOnce(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode 0 path")
	}
	f := newClaudeEndpointTestFixture(t)
	_, done := f.start(t)
	route, reason := f.route(t)
	if reason != "" {
		t.Fatal(reason)
	}
	time.Sleep(500 * time.Millisecond)
	path := f.bootstrap.RegistryPath
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if probeClaudeRegistrationLease(path, route) {
		t.Fatal("delivery was admitted while the Registry did not read")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		t.Fatalf("tmux helper ended (serve returned %v); want it to stay", err)
	case <-time.After(time.Second):
	}
	if !probeClaudeRegistrationLease(path, route) {
		t.Fatal("the tmux helper did not serve again")
	}
}

// The same with the real owner: one failed Registry check of its own is
// answered unjudged, and the real helper stays. A generation it reads as moved
// is a proof, and the record names it.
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
	if _, err := lookupClaudeProcessRegistration(proof); err != nil {
		t.Fatal(err)
	}
	ended := func() (diagnostics.Event, bool) {
		events, err := diagnostics.NewStore(journal).Read()
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Code == diagnostics.ClaudeRegistrationEndedNotCurrent.Code() {
				return event, true
			}
		}
		return diagnostics.Event{}, false
	}
	time.Sleep(time.Second)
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
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline) && !failed.Load(); {
		time.Sleep(20 * time.Millisecond)
	}
	if !failed.Load() {
		t.Fatal("the injected owner failure was not reached")
	}
	time.Sleep(time.Second)
	if event, done := ended(); done {
		t.Fatalf("real helper ended after one owner check failure: %+v", event)
	}
	if _, err := lookupClaudeProcessRegistration(proof); err != nil {
		t.Fatalf("lookup after the owner failure: %v", err)
	}

	original, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	// Restored before the fixture stops its provider.
	t.Cleanup(func() { _ = os.WriteFile(f.path, original, 0o600) })
	updateProcessClaudeRegistry(t, f, func(reg *coremetadata.Registry) error {
		pane, _ := reg.Pane(f.binding.Pane)
		pane.Status.ProcessSession.Binding.Generation += "-next"
		return nil
	})
	awaitClaudeHelperRecord(t, journal, diagnostics.ClaudeRegistrationEndedNotCurrent)
	if event, _ := ended(); event.Classification != string(diagnostics.ClaudeRegistrationEvidenceHostAnswer) {
		t.Fatalf("ended record = %+v, want the host answer named", event)
	}
}

// A closed listener still ends the host's loop at once.
func TestClaudeHelperHostServeEndsWhenClosed(t *testing.T) {
	t.Parallel()
	listener, err := localipc.Listen(filepath.Join(shortTempDomain(t), "host.sock"))
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	service := &claudeProcessService{listener: listener}
	go func() { defer close(served); service.serve(context.Background()) }()
	_ = listener.Close()
	select {
	case <-served:
	case <-time.After(3 * time.Second):
		t.Fatal("the host loop outlived its listener")
	}
}

// A host that cannot judge its registration for a moment does not make an
// envelope's route another one.
func TestClaudeHandoffRouteWhileTheHostIsUnjudged(t *testing.T) {
	t.Parallel()
	h := startUnknownHelper(t)
	route, _ := h.route(t)
	broker, err := newLiveClaudeDialogueBroker(h.registryPath)
	if err != nil {
		t.Fatal(err)
	}
	broker.judgeRoute = claudeHelperRouteJudge(claudeEndpointBootstrap{RegistryPath: h.registryPath, ProcessProof: &h.host.proof})
	envelope := *dialogueForRoute("message-host-unjudged", route, time.Now().UTC()).BrokerEnvelope
	envelope.Source = envelope.Target
	for _, unjudged := range []bool{false, true, false} {
		h.host.change(func() { h.host.unjudged = unjudged })
		if err := broker.CurrentJournaled(envelope); unjudged != errors.Is(err, errClaudeRouteUnjudged) || !unjudged && err != nil {
			t.Fatalf("host unjudged=%v: %v", unjudged, err)
		}
	}
}
