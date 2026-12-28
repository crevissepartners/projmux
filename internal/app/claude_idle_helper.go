package app

// The experimental idle helper is a small program that takes a Ready process
// registration's sockets over from this helper by replacing its process image.
// claude_relay.go describes what it asks projmux to do afterwards.
//
// Everything it compares or answers by itself is in the start message, as exact
// bytes: it knows no Registry, no route, and no token. Whatever differs from the
// start message goes to a projmux worker, which judges it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

const (
	// claudeIdleHelperProgram is installed beside projmux.
	claudeIdleHelperProgram = "projmux-idle-helper"
	// claudeIdleHelperVersion names the arguments, the start message, and the
	// frames. The program states the version it speaks before it is trusted
	// with a registration.
	claudeIdleHelperVersion = 1

	claudeIdleHelperCheckTimeout = time.Second
	claudeIdleHelperCheckGrace   = 100 * time.Millisecond
	claudeIdleHelperStartTimeout = time.Second
)

// claudeIdleStart is the start message. The program reads it from a pipe.
type claudeIdleStart struct {
	// Handoff goes back to projmux unread.
	Handoff string `json:"handoff"`
	// Provider and Sockets are over, or have to be judged, when they are not
	// exactly so.
	Provider coremetadata.ProcessIdentity `json:"provider"`
	Sockets  []claudeIdleSocket           `json:"sockets"`
	Host     claudeIdleHost               `json:"host"`
	// Direct are the requests it may answer itself, while nothing differs.
	Direct []claudeIdleDirect `json:"direct"`
	// Refusals answer a request that no worker began, by operation. The empty
	// operation answers every other one.
	Refusals map[string]string `json:"refusals"`
}

func (claudeIdleStart) String() string   { return "[private Claude relay]" }
func (claudeIdleStart) GoString() string { return "[private Claude relay]" }

// claudeIdleSocket is a socket as lstat reports it.
type claudeIdleSocket struct {
	Path   string `json:"path"`
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
	Owner  uint32 `json:"owner"`
	Mode   uint32 `json:"mode"`
}

// claudeIdleHost is the host and the lookup of this registration. The host
// answers it with the same bytes for as long as the registration is its own.
type claudeIdleHost struct {
	Socket  string                       `json:"socket"`
	Process coremetadata.ProcessIdentity `json:"process"`
	Lookup  string                       `json:"lookup"`
	Answer  string                       `json:"answer"`
}

type claudeIdleDirect struct {
	Request string `json:"request"`
	// Parent, when set, is the pid whose child must have asked.
	Parent int    `json:"parent,omitempty"`
	Answer string `json:"answer"`
}

// claudeIdleHelperPath is the program this projmux would hand over to, or empty
// when this user or platform keeps the ordinary helper.
func claudeIdleHelperPath() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	paths, err := config.DefaultPathsFromEnv()
	if err != nil || !config.ExperimentalClaudeIdleHelperEnabled(paths.ExperimentalClaudeIdleHelperFile()) {
		return ""
	}
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(executable), claudeIdleHelperProgram)
}

// The helper's main goroutine stays on the process's first thread until the
// hand-over is settled. When another thread replaces the image, Linux shows the
// process as a zombie for a moment, and whoever looks then has proof that the
// registered helper is gone. Only a lock taken during initialization reaches
// the first thread.
func init() {
	if runtime.GOOS == "linux" && len(os.Args) > 2 && os.Args[1] == "internal" && os.Args[2] == claudeEndpointHelperRoute {
		runtime.LockOSThread()
	}
}

// onFirstThread reports whether the caller runs on the process's first thread.
func onFirstThread() bool {
	thread, err := os.Readlink("/proc/thread-self")
	pid := strconv.Itoa(os.Getpid())
	return err == nil && thread == pid+"/task/"+pid
}

// handOverClaudeRegistration replaces this process with program, which then owns
// both listeners and this pid. It returns only when that did not happen, and
// then nothing has changed.
func handOverClaudeRegistration(program string, served *claudeServedRegistration, lease, coordination *net.UnixListener) diagnostics.ClaudeRegistrationReason {
	executable, err := os.Executable()
	if err != nil {
		return diagnostics.ClaudeRegistrationIdleHelperNotStarted
	}
	// An install may replace the program at any time. The one that is checked is
	// the one that runs, so both go through this open file.
	// Opening anything but a file, which is refused next, must not wait.
	opened, err := os.OpenFile(program, os.O_RDONLY|syscall.O_NONBLOCK, 0) // #nosec G304 -- program is the fixed name beside this very executable.
	if err != nil {
		return diagnostics.ClaudeRegistrationIdleHelperMissing
	}
	defer opened.Close()
	if info, err := opened.Stat(); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return diagnostics.ClaudeRegistrationIdleHelperMissing
	}
	program = fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), opened.Fd())
	version := strconv.Itoa(claudeIdleHelperVersion)
	ctx, cancel := context.WithTimeout(context.Background(), claudeIdleHelperCheckTimeout)
	defer cancel()
	// #nosec G204 -- program is the fixed name beside this very executable.
	check := exec.CommandContext(ctx, program, "check")
	// Requests wait meanwhile, also for a child of it that keeps its output open.
	check.WaitDelay = claudeIdleHelperCheckGrace
	said, err := check.Output()
	if err != nil || string(said) != claudeIdleHelperProgram+" "+version+"\n" {
		return diagnostics.ClaudeRegistrationIdleHelperIncompatible
	}
	message, err := newClaudeIdleStart(served)
	if err != nil {
		return diagnostics.ClaudeRegistrationIdleHelperNotStarted
	}
	// Later installs replace the file at this path. The workers have to be the
	// projmux that wrote the start message, so the program keeps this one open.
	image, err := os.Open("/proc/self/exe")
	if err != nil {
		return diagnostics.ClaudeRegistrationIdleHelperNotStarted
	}
	defer image.Close()
	read, write, err := os.Pipe()
	if err != nil {
		return diagnostics.ClaudeRegistrationIdleHelperNotStarted
	}
	defer read.Close()
	defer write.Close()
	// Nothing reads until the image is replaced, so a message the pipe cannot
	// hold is a refusal.
	_ = write.SetWriteDeadline(time.Now().Add(claudeIdleHelperStartTimeout))
	if _, err := write.Write(message); err != nil || write.Close() != nil {
		return diagnostics.ClaudeRegistrationIdleHelperNotStarted
	}
	// The census and ps read these words. None of them is private.
	argv := []string{executable, "internal", claudeEndpointHelperRoute, "serve", version}
	for _, source := range []syscall.Conn{read, lease, coordination, image} {
		// A duplicate stays open across the exec; the original does not.
		fd, err := duplicateDescriptor(source)
		if err != nil {
			return diagnostics.ClaudeRegistrationIdleHelperNotStarted
		}
		defer syscall.Close(fd)
		argv = append(argv, strconv.Itoa(fd))
	}
	// #nosec G204 -- the same program, with this process's own environment.
	_ = syscall.Exec(program, argv, os.Environ())
	return diagnostics.ClaudeRegistrationIdleHelperNotStarted
}

func duplicateDescriptor(source syscall.Conn) (int, error) {
	raw, err := source.SyscallConn()
	if err != nil {
		return -1, err
	}
	fd := -1
	if controlErr := raw.Control(func(original uintptr) { fd, err = syscall.Dup(int(original)) }); controlErr != nil {
		return -1, controlErr
	}
	return fd, err
}

// newClaudeIdleStart reads what the program will compare, and then proves that
// the registration is still current: what was read is therefore its own.
func newClaudeIdleStart(served *claudeServedRegistration) ([]byte, error) {
	bootstrap := served.bootstrap
	authority, proof := bootstrap.Registration.Authority, *bootstrap.ProcessProof
	handoff, err := json.Marshal(claudeRelayHandoff{Version: claudeRelayVersion, Bootstrap: bootstrap,
		LeasePath: served.leasePath, LeaseIdentity: served.leaseIdentity,
		CoordinationPath: served.coordinationPath, CoordinationIdentity: served.coordinationIdentity, ProviderIdentity: served.providerIdentity})
	if err != nil {
		return nil, err
	}
	start := claudeIdleStart{Handoff: string(handoff), Provider: authority.Process,
		Host: claudeIdleHost{Socket: proof.Socket, Process: proof.HostProcess}, Refusals: map[string]string{}}
	for _, path := range []string{served.leasePath, served.coordinationPath, bootstrap.Socket, proof.Socket} {
		socket, err := statClaudeIdleSocket(path)
		if err != nil {
			return nil, err
		}
		start.Sockets = append(start.Sockets, socket)
	}
	if start.Host.Lookup, start.Host.Answer, err = readClaudeHostLookup(proof, bootstrap.Registration); err != nil {
		return nil, err
	}
	if !served.current() {
		return nil, processhost.ErrStale
	}
	target := claudeCoordinationTarget{AgentUID: bootstrap.AgentUID, PaneUID: bootstrap.PaneUID, Generation: bootstrap.Generation,
		Provider: aiModeClaude, Authority: authority}
	// These answers are the handler's own, for the callers' own requests. They
	// change nothing here, and no worker keeps a trace of them.
	handler := &claudeCoordinationHandler{hub: newClaudeCoordinationHub(), route: served.route, poster: served.processPoster(), state: func() error { return nil }}
	for _, ask := range []struct {
		operation, session string
		parent             int
	}{
		{operation: "probe"},
		{operation: "eligibility"},
		{operation: "user-prompt", session: authority.SessionID, parent: authority.Process.PID},
	} {
		request := claudeCoordinationRequest{Version: claudeCoordinationVersion, Operation: ask.operation, Target: target, SessionID: ask.session}
		asked, err := localipc.MarshalJSON(request)
		if err != nil {
			return nil, err
		}
		answer, err := localipc.MarshalJSON(handler.answer(request, nil, func() (coremetadata.ProcessIdentity, int, error) {
			return authority.LeaseProcess, ask.parent, nil
		}))
		if err != nil {
			return nil, err
		}
		start.Direct = append(start.Direct, claudeIdleDirect{Request: string(asked), Parent: ask.parent, Answer: string(answer)})
	}
	for operation, response := range map[string]claudeCoordinationResponse{
		// No worker looked at the request.
		"":               {Kind: "refused", Unjudged: true},
		"explicit-reply": {Kind: "reply-refused", Reason: "broker-reply-store-unavailable"},
	} {
		response.Version = claudeCoordinationVersion
		answer, err := localipc.MarshalJSON(response)
		if err != nil {
			return nil, err
		}
		start.Refusals[operation] = string(answer)
	}
	return json.Marshal(start)
}

func statClaudeIdleSocket(path string) (claudeIdleSocket, error) {
	var stat syscall.Stat_t
	if err := syscall.Lstat(path, &stat); err != nil {
		return claudeIdleSocket{}, err
	}
	// #nosec G115 -- the widths of one platform's stat fields differ from another's.
	return claudeIdleSocket{Path: path, Device: uint64(stat.Dev), Inode: stat.Ino, Owner: stat.Uid, Mode: uint32(stat.Mode)}, nil
}

// readClaudeHostLookup returns the exact lookup and the exact answer that names
// registration Ready.
func readClaudeHostLookup(proof claudeProcessProof, registration coremetadata.ClaudeRegistration) (string, string, error) {
	request, err := localipc.MarshalJSON(claudeProcessCheck{Binding: proof.Binding, Session: proof.Session, Lookup: true})
	if err != nil {
		return "", "", err
	}
	conn, err := dialProcessClaudeHost(proof)
	if err != nil {
		return "", "", err
	}
	defer conn.Close()
	if _, err := conn.Write(request); err != nil {
		return "", "", err
	}
	if err := conn.CloseWrite(); err != nil {
		return "", "", err
	}
	answer, err := io.ReadAll(io.LimitReader(conn, localipc.MaxFrameBytes+1))
	if err != nil {
		return "", "", err
	}
	var result claudeProcessCheckResult
	if err := localipc.ReadJSON(bytes.NewReader(answer), &result); err != nil {
		return "", "", err
	}
	registration.Ready = true
	if !result.Valid || result.Process != proof.Process || result.Binding != proof.Binding || result.Registration == nil || *result.Registration != registration {
		return "", "", errors.New("the host does not hold this registration")
	}
	return string(request), string(answer), nil
}

// claudeIdleHelperImage names the projmux whose endpoint helper became image,
// so that every census of projmux processes counts it as that helper. The
// program was given that path as its own name.
func claudeIdleHelperImage(image codexProcessImage) codexProcessImage {
	path, replaced := codexProcessImagePath(image.Exe)
	if filepath.Base(path) != claudeIdleHelperProgram || len(image.Cmdline) == 0 || filepath.Dir(image.Cmdline[0]) != filepath.Dir(path) {
		return image
	}
	image.Exe = image.Cmdline[0]
	if replaced {
		image.Exe += procDeletedSuffix
	}
	return image
}
