package app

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
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/crevissepartners/projmux/internal/cli"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

const processDetachedStartupTimeout = 30 * time.Second
const processDetachedWireLimit = 2 << 20
const processDetachedLogLimit = 64 << 10

// The launcher names itself to the owner here, not in argv: argv is the fixed
// internal route by which a detached owner is recognized.
const detachedLauncherPIDEnv = "PMX_INTERNAL_DETACHED_LAUNCHER_PID"

// Shorter than the caller's own deadline, so the caller still reads the reason.
const detachedLauncherEndTimeout = 20 * time.Second

// An owner that has not started after detachedLockWaitReportAfter tells
// its caller of a Registry lock wait that has lasted detachedLockWaitReportHeld.
// The lock's own timeout is as long as the caller's deadline and starts later,
// so its error would never be read. The time left covers what the caller spent
// before this owner started. Tests shorten both.
var (
	detachedLockWaitReportAfter = 25 * time.Second
	detachedLockWaitReportHeld  = time.Second
)

// Only the fixed internal route is argv. The request (including the initial
// task) is an unlinked private file; the handshake is a private duplex fd.
// The intermediate launcher never owns a provider and exits before success.
type processDetachedRequest struct {
	RelaunchContext *mutationruntime.ProcessCreateContext `json:",omitempty"`
	Relaunch        *processDetachedRelaunchRequest       `json:",omitempty"`
	Resume          *processDetachedResumeRequest         `json:",omitempty"`
	Options         processAgentCreateOptions
	Output          cli.OutputMode
	Caller          coremetadata.ProcessIdentity
	RegistryPath    string
	Context         *mutationruntime.ProcessCreateContext `json:",omitempty"`
	ResumeContext   *mutationruntime.ProcessCreateContext `json:",omitempty"`
}
type processDetachedReply struct {
	Preparation           *mutationruntime.ProcessResumePreparation `json:",omitempty"`
	Relaunch              json.RawMessage                           `json:",omitempty"`
	ErrorDetail           json.RawMessage                           `json:",omitempty"`
	Owner                 coremetadata.ProcessIdentity
	Binding               processhost.Binding
	Stdout, Stderr, Error string
	Phase                 string
	Claim                 *deferredClaimRecord                    `json:",omitempty"`
	Result                *mutationruntime.ProcessCreateCommitted `json:",omitempty"`
	ErrorCode             string                                  `json:",omitempty"`
}

func (c *createCommand) runDetachedProcessCreate(request processAgentCreateRequest, mode cli.OutputMode, stdout, stderr io.Writer) error {
	ctx, cancel := processForegroundLifetime()
	defer cancel()
	ctx, timeout := context.WithTimeout(ctx, processDetachedStartupTimeout)
	defer timeout()
	stateDir, err := c.store.stateDir()
	if err != nil {
		return err
	}
	caller, _, err := localipc.Process(os.Getpid())
	if err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	wire := processDetachedRequest{Options: request.options, Output: mode, Caller: caller, RegistryPath: intmetadata.PathFor(stateDir)}
	return launchProcessDetached(ctx, executable, wire, c, stdout, stderr)
}

func launchProcessDetached(ctx context.Context, executable string, request processDetachedRequest, command *createCommand, stdout, stderr io.Writer) error {
	if request.Relaunch != nil {
		_, err := mutationruntime.LaunchDetachedProcessRelaunch(ctx, executable, mutationruntime.ProcessDetachedRelaunchEnvelope{Relaunch: request.Relaunch, Caller: request.Caller, RegistryPath: request.RegistryPath, RelaunchContext: request.RelaunchContext}, command.store.snapshot, stdout, stderr, nil, false)
		return err
	}
	convert := func(reply mutationruntime.ProcessDetachedReply) processDetachedReply {
		var out processDetachedReply
		raw, _ := json.Marshal(reply)
		_ = json.Unmarshal(raw, &out)
		return out
	}
	launcher := mutationruntime.ProcessDetachedLauncher{Executable: executable, Verify: func(reply mutationruntime.ProcessDetachedReply, owner coremetadata.ProcessIdentity) error {
		ready := convert(reply)
		identity := processDetachedReply{Owner: owner}
		reg, err := command.store.snapshot()
		if err != nil {
			return err
		}
		if request.Resume == nil {
			return mutationruntime.VerifyDetachedProcessCreateBinding(reg, ready.Binding, identity.Owner)
		}
		activation, _, current := reg.CurrentProcessActivation(metadataProcessBinding(ready.Binding))
		if ready.Claim != nil {
			claimAllowed := request.Resume != nil && request.Resume.WaitForPeer
			if !claimAllowed || !detachedClaimCurrent(command, reg, *ready.Claim, identity.Owner) {
				return processhost.ErrStale
			}
		} else if !current || activation.HostProcess != identity.Owner {
			return processhost.ErrStale
		}

		return nil
	}, Cleanup: func(owner coremetadata.ProcessIdentity, ready mutationruntime.ProcessDetachedReply) error {
		return awaitDetachedRequestCleanup(command, request, owner, convert(ready))
	}}
	if request.Resume == nil {
		before, err := command.store.snapshot()
		if err != nil {
			// As the owner would answer: without the path of the state directory.
			return errors.New(detachedReplyText(err))
		}
		launcher.CleanupCreate = mutationruntime.DetachedCreateCleanup{Load: command.store.snapshot, Before: before, Name: request.Options.Name}.Await
	}
	if request.Context != nil {
		launcher.Environment = request.Context.Environment
		launcher.PayloadDir = request.Context.Paths.StateDir
	}
	_, err := launcher.Launch(ctx, request, stdout, stderr)
	return err
}

func runProcessDetachedEntry(route string, command *createCommand, resume *agentCommand) (failure error) {
	if route == "process-agent-owner" {
		defer func() { recordDetachedOwnerErrorForRegression(failure) }()
	}
	handshake := os.NewFile(3, "detach-handshake")
	payload := os.NewFile(4, "detach-request")
	syscall.CloseOnExec(3)
	syscall.CloseOnExec(4)
	return runProcessDetachedRoute(route, handshake, payload, command, resume)
}

func runProcessDetachedRoute(route string, handshake, payload *os.File, command *createCommand, resume *agentCommand) (failure error) {
	defer payload.Close()
	// Until the owner has named itself, whatever ends this process is what the
	// caller must read instead of a bare EOF.
	named := false
	defer func() {
		if failure != nil && !named {
			_ = json.NewEncoder(handshake).Encode(processDetachedReply{Error: failure.Error()})
		}
		_ = handshake.Close()
	}()
	if _, err := payload.Stat(); err != nil {
		return err
	}
	if route == "process-agent-launch" {
		executable, err := os.Executable()
		if err != nil {
			return err
		}
		// #nosec G204 -- self executable and fixed argv; fd 4 carries the private request.
		owner := exec.Command(executable, "internal", "process-agent-owner")
		owner.Env = append(os.Environ(), detachedLauncherPIDEnv+"="+strconv.Itoa(os.Getpid()))
		owner.ExtraFiles = []*os.File{handshake, payload}
		owner.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err = owner.Start(); err != nil {
			return err
		}
		return owner.Process.Release()
	}
	started := time.Now()
	launcher, _ := strconv.Atoi(os.Getenv(detachedLauncherPIDEnv))
	_ = os.Unsetenv(detachedLauncherPIDEnv)
	conn, err := net.FileConn(handshake)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(processDetachedStartupTimeout)); err != nil {
		return err
	}
	decoder := json.NewDecoder(io.LimitReader(conn, processDetachedWireLimit))
	identity, err := detachedOwnerIdentity(launcher, os.Getppid, localipc.Process, detachedLauncherEndTimeout)
	if err != nil {
		return err
	}
	if err = json.NewEncoder(conn).Encode(processDetachedReply{Owner: identity}); err != nil {
		return err
	}
	named = true
	replies := &detachedOwnerReplies{Writer: conn}
	defer func() { replies.finish(identity, failure) }()
	encoder := json.NewEncoder(replies)
	_ = handshake.Close()
	var req processDetachedRequest
	reader := json.NewDecoder(io.LimitReader(payload, processDetachedWireLimit))
	reader.DisallowUnknownFields()
	if err = reader.Decode(&req); err != nil {
		return detachedOwnerRequestUnreadable.because(err)
	}
	_ = payload.Close()
	if req.RelaunchContext != nil {
		if req.Context != nil || req.ResumeContext != nil || req.Resume != nil || req.Relaunch == nil || resume == nil {
			return detachedOwnerReason("process-detached-context-relaunch-only")
		}
		if err = command.bindProcessCreateContext(*req.RelaunchContext); err != nil {
			return detachedOwnerContextInvalid.because(err)
		}
		resume.bindProcessRelaunchContext(command, *req.RelaunchContext, *req.Relaunch)
	}
	if req.ResumeContext != nil {
		if req.Context != nil || req.Resume == nil || req.Relaunch != nil || resume == nil {
			return detachedOwnerReason("process-detached-context-resume-only")
		}
		if err = command.bindProcessCreateContext(*req.ResumeContext); err != nil {
			return detachedOwnerContextInvalid.because(err)
		}
		resume.bindProcessResumeContext(command, *req.ResumeContext)
	}
	if req.Context != nil {
		if req.Resume != nil || req.Relaunch != nil {
			return detachedOwnerReason("process-detached-context-create-only")
		}
		if err = command.bindProcessCreateContext(*req.Context); err != nil {
			return detachedOwnerContextInvalid.because(err)
		}
	}
	if err = bindDetachedCaller(command, req.Caller); err != nil {
		return err
	}
	if req.Context != nil {
		command.processAncestors = nil
		command.processCreatorAncestors = nil
	}
	// Detached creation cannot redirect the Registry to another domain.
	stateDir, pathErr := command.store.stateDir()
	if pathErr != nil {
		return detachedOwnerRegistryUnreadable.because(pathErr)
	}
	if req.RegistryPath != intmetadata.PathFor(stateDir) {
		return detachedOwnerReason("process-detached-registry-mismatch")
	}
	if req.Relaunch != nil {
		if req.Resume != nil {
			return detachedOwnerRelaunchRequestInvalid
		}
		if resume == nil {
			return errors.New("process-detached-relaunch-unavailable")
		}
		return runProcessDetachedRelaunchOwner(conn, encoder, decoder, req, identity, command, resume)
	}
	watch := func(life context.Context, giveUp func()) {
		replies.binding = processBindFailureOf(life)
		go replies.reportLockWait(identity, started.Add(detachedLockWaitReportAfter), detachedLockWaitReportHeld, giveUp)
	}
	if req.Resume != nil {
		if resume == nil {
			return errors.New("process-detached-resume-unavailable")
		}
		return runProcessDetachedResumeOwner(conn, encoder, decoder, req, identity, resume, watch)
	}
	request, err := newProcessAgentCreateRequest(req.Options)
	if err != nil {
		return detachedOwnerCreateRequestInvalid.because(err)
	}
	// Only the SDK's frozen-context request carries an operator creator, and
	// that request has already withdrawn ambient provenance above. A Context
	// tells the SDK's request shape apart; it does not authenticate where the
	// request came from. A process of the same OS user that writes this
	// request is already inside the trust boundary: a creator is provenance,
	// not authentication.
	if client := request.options.OperatorCreatorClient; client != "" {
		if req.Context == nil {
			return detachedOwnerReason("process-detached-operator-creator-sdk-only")
		}
		if err = command.recordOperatorCreator(client); err != nil {
			return detachedOwnerCreateRequestInvalid.because(err)
		}
	}
	life, cancel := processForegroundLifetime()
	life = (processOwnerLifetime{}).withContext(life)
	defer cancel()
	life, giveUp := withDetachedGiveUp(life)
	watch(life, giveUp)
	// A sleeping create wakes through the resume command, in the same context.
	if resume != nil {
		if req.Context != nil {
			resume.bindProcessResumeContext(command, *req.Context)
		}
		life = newProcessIdleSleeper(resume).withContext(life)
	}
	// Cancellation is a startup transaction until the caller commits. Closing
	// the handshake or reaching its deadline rolls back only this new generation.
	startup := life
	startupTimer := time.AfterFunc(processDetachedStartupTimeout, cancel)
	defer startupTimer.Stop()
	result, err := command.startProcessAgent(startup, request)
	fail := func(cause error) error {
		cleanup := command.failProcessCreate(&result, cause)
		// The startup's own deadline may have passed. The caller still waits to
		// read what this cleanup left.
		_ = conn.SetWriteDeadline(time.Now().Add(localipc.Deadline))
		_ = encoder.Encode(processDetachedReply{Owner: identity, Binding: result.Binding, Error: detachedReplyText(cleanup), ErrorCode: mutationruntime.ProcessCreateErrorCode(cause)})
		return cleanup
	}
	if err != nil {
		return fail(err)
	}
	if err = encoder.Encode(processDetachedReply{Owner: identity, Binding: result.Binding, Phase: "starting"}); err != nil {
		return fail(err)
	}
	var display, notices bytes.Buffer
	if err = command.runProcessPostCreate(startup, result, &notices); err != nil {
		return fail(&mutationruntime.ProcessPostCreateHookFailure{Cause: err})
	}
	control, err := command.newProcessCreateControl(result)
	if err != nil {
		return fail(err)
	}
	if err = submitProcessInitialPrompt(startup, result, req.Options.Payload); err != nil {
		return fail(err)
	}
	result.creator.report(&notices)
	if err = command.writeProcessCreateResult(&display, &notices, req.Output, result, true); err != nil {
		return fail(err)
	}
	output := display.Bytes()
	errorsOutput := notices.Bytes()
	reply := processDetachedReply{Owner: identity, Binding: result.Binding, Stdout: string(output), Stderr: string(errorsOutput)}
	if req.Context != nil {
		committed, err := command.processCreateCommitted(result)
		if err != nil {
			return fail(err)
		}
		reply.Result = &committed
	}
	if err = encoder.Encode(reply); err != nil {
		return fail(err)
	}
	var commit string
	if err = decoder.Decode(&commit); err != nil {
		return fail(err)
	}
	if commit != "commit" {
		return fail(errors.New("process-detached-commit-invalid"))
	}
	snapshot, err := result.Handle.Observe(result.Binding)
	if err != nil {
		return fail(err)
	}
	if snapshot.State == "exited" || snapshot.State == "unknown" || snapshot.State == "stopping" || startup.Err() != nil {
		return fail(errors.New("process-detached-owner-ended-before-commit"))
	}
	if handle, ok := result.Handle.(processGenerationHandle); ok {
		if err = handle.CheckGeneration(life, result.Binding); err != nil {
			return fail(err)
		}
	}
	log, err := newProcessDetachedLog(req.RegistryPath, result.Binding)
	if err != nil {
		return fail(err)
	}
	defer log.file.Close()
	if err = encoder.Encode("owned"); err != nil {
		return fail(err)
	}
	startupTimer.Stop()
	_ = conn.Close()
	return waitCreatedProcessAgent(life, cancel, &result, control, nil, log)
}

// detachedOwnerReason is a fixed code for why an owner that has named itself
// ended before its first reply. The caller reads the code alone: the cause can
// hold a path or a value of the request, and stays with the owner.
type detachedOwnerReason string

const (
	detachedOwnerRequestUnreadable      detachedOwnerReason = "process-detached-request-unreadable"
	detachedOwnerContextInvalid         detachedOwnerReason = "process-detached-context-invalid"
	detachedOwnerRegistryUnreadable     detachedOwnerReason = "process-detached-registry-unreadable"
	detachedOwnerCreateRequestInvalid   detachedOwnerReason = "process-detached-create-request-invalid"
	detachedOwnerResumeRequestInvalid   detachedOwnerReason = "process-detached-resume-request-invalid"
	detachedOwnerRelaunchRequestInvalid detachedOwnerReason = "process-detached-relaunch-request-invalid"
	detachedOwnerRegistryLockWait       detachedOwnerReason = mutationruntime.ProcessDetachedRegistryLockWait
	detachedOwnerBindingFailed          detachedOwnerReason = mutationruntime.ProcessDetachedBindingFailed
	detachedOwnerStartFailed            detachedOwnerReason = "process-detached-owner-start-failed"
)

func (r detachedOwnerReason) Error() string { return string(r) }

// because keeps the cause, and the code of a cause that already has one.
func (r detachedOwnerReason) because(cause error) error {
	var exact detachedOwnerReason
	if errors.As(cause, &exact) {
		return cause
	}
	return fmt.Errorf("%w: %w", r, cause)
}

// detachedReplyText is the text of a failure as a create or resume reply sends
// it. The text of a failed Registry read names absolute paths, so its code
// stands in its place. A failure to lock or write a state file keeps its reason
// and names the file below the state directory. The rest, such as what remains
// to clean up, is kept.
func detachedReplyText(failure error) string {
	type replacement struct{ text, shown string }
	var hidden []replacement
	var find func(error)
	find = func(err error) {
		switch marked := err.(type) {
		case *intmetadata.ReadError:
			hidden = append(hidden, replacement{marked.Error(), detachedOwnerRegistryUnreadable.Error()})
			return
		case *localstate.FileError:
			hidden = append(hidden, replacement{marked.Error(), marked.WithoutDir()})
			return
		}
		switch wrapped := err.(type) {
		case interface{ Unwrap() error }:
			if cause := wrapped.Unwrap(); cause != nil {
				find(cause)
			}
		case interface{ Unwrap() []error }:
			for _, cause := range wrapped.Unwrap() {
				find(cause)
			}
		}
	}
	find(failure)
	// One failure can quote another, so the longest text goes first.
	slices.SortStableFunc(hidden, func(a, b replacement) int { return len(b.text) - len(a.text) })
	text := failure.Error()
	for _, part := range hidden {
		text = strings.ReplaceAll(text, part.text, part.shown)
	}
	return text
}

// detachedOwnerReplies carries the replies of an owner that has named itself
// and knows whether it has sent one.
type detachedOwnerReplies struct {
	io.Writer
	mu       sync.Mutex
	answered bool
	// starting is the generation that a reply has announced as starting. Only
	// the reply after that one settles the startup.
	starting processhost.Binding
	settled  bool
	// reported is why that reply ended the startup, if it did.
	reported detachedOwnerReason
	// binding is why this startup's session binding still fails.
	binding *processBindFailure
}

func (w *detachedOwnerReplies) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var reply struct {
		Phase, Error string
		Binding      processhost.Binding
	}
	read := json.Unmarshal(p, &reply) == nil
	// Only what the startup's cleanup left may follow the report.
	if w.reported != "" && (!read || reply.Error == "") {
		return 0, w.reported
	}
	w.answered = true
	if read && reply.Phase == "starting" {
		w.starting = reply.Binding
	} else {
		w.settled = true
	}
	return w.Writer.Write(p)
}

// finish sends why the owner ended if it has sent no reply. The caller would
// read a bare EOF instead.
func (w *detachedOwnerReplies) finish(owner coremetadata.ProcessIdentity, failure error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.settled = true
	if failure == nil || w.answered {
		return
	}
	reason := detachedOwnerStartFailed
	_ = errors.As(failure, &reason)
	_ = json.NewEncoder(w.Writer).Encode(processDetachedReply{Owner: owner, Error: reason.Error()})
}

// withDetachedGiveUp lets a lock wait or a failing session binding end the
// startup. Unlike the cancel of the owner's lifetime it keeps the signal
// handler, so the caller's SIGTERM still finds an owner that cleans up.
func withDetachedGiveUp(life context.Context) (context.Context, func()) {
	life, cancel := context.WithCancelCause(context.WithValue(life, processBindFailureKey{}, new(processBindFailure)))
	return life, func() { cancel(processStopCause(diagnostics.OwnerStopOther)) }
}

// reportLockWait answers with a long wait for the Registry lock, if at some time
// from start on there is one and the startup is not settled yet. giveUp ends the
// startup before the lock can be granted, so a released lock starts nothing the
// caller no longer waits for. A session binding that keeps failing is answered
// the same way. Any other slow startup is left to the deadline.
func (w *detachedOwnerReplies) reportLockWait(owner coremetadata.ProcessIdentity, start time.Time, held time.Duration, giveUp func()) {
	for time.Sleep(time.Until(start)); ; time.Sleep(50 * time.Millisecond) {
		if w.tryReportLockWait(owner, held, giveUp) {
			return
		}
	}
}

// tryReportLockWait reports true once there is nothing left to watch for.
func (w *detachedOwnerReplies) tryReportLockWait(owner coremetadata.ProcessIdentity, held time.Duration, giveUp func()) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.settled {
		return true
	}
	reason, cause := detachedOwnerRegistryLockWait, error(nil)
	if wait, waiting := intmetadata.GiveUpLockWait(held, giveUp); waiting {
		cause = wait.Err()
	} else if cause = w.binding.get(); cause != nil {
		reason = detachedOwnerBindingFailed
		giveUp()
	} else {
		return false
	}
	w.answered, w.settled, w.reported = true, true, reason
	text := detachedReplyText(fmt.Errorf("%w: %w", reason, cause))
	_ = json.NewEncoder(w.Writer).Encode(processDetachedReply{Owner: owner, Binding: w.starting, Error: text})
	return true
}

// detachedOwnerIdentity reads the owner's identity once its launcher has ended.
// That end gives the owner another parent, and an identity read across the
// change proves nothing. Waiting for it first keeps it out of every later read
// of the owner too: its own, its caller's and its provider hooks'. The caller
// waits for the launcher before it commits, so this costs no time.
func detachedOwnerIdentity(launcher int, parent func() int, read func(int) (coremetadata.ProcessIdentity, int, error), limit time.Duration) (coremetadata.ProcessIdentity, error) {
	for deadline := time.Now().Add(limit); launcher > 0 && parent() == launcher; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			return coremetadata.ProcessIdentity{}, fmt.Errorf("process-detached-launcher-still-running: pid %d", launcher)
		}
	}
	identity, _, err := read(os.Getpid())
	return identity, err
}

// Re-run creator's existing kernel/Registry proof from the still-live caller,
// rather than infer provenance from the new owner after its session boundary.
func bindDetachedCaller(command *createCommand, caller coremetadata.ProcessIdentity) error {
	current, _, err := localipc.Process(caller.PID)
	if err != nil || current != caller || int64(caller.OwnerUID) != int64(os.Getuid()) {
		return detachedOwnerReason("process-detached-caller-identity-invalid")
	}
	ancestors := func() ([]coremetadata.ProcessIdentity, error) {
		current, _, err := localipc.Process(caller.PID)
		if err != nil || current != caller {
			return nil, errors.New("process-detached-caller-ended")
		}
		return localipc.ProcessAncestry(caller.PID)
	}
	command.processCreatorAncestors = ancestors
	command.processAncestors = func() ([]int, error) {
		chain, err := ancestors()
		pids := make([]int, len(chain))
		for i := range chain {
			pids[i] = chain[i].PID
		}
		return pids, err
	}
	return nil
}

type processDetachedLog struct {
	file    *os.File
	written int
}

func newProcessDetachedLog(registryPath string, binding processhost.Binding) (*processDetachedLog, error) {
	for _, component := range []string{binding.Agent, binding.Generation} {
		if !filepath.IsLocal(component) || filepath.Base(component) != component || component == "." {
			return nil, errors.New("process-detached-log-binding-invalid")
		}
	}
	stateDir := filepath.Dir(filepath.Dir(registryPath))
	dir := filepath.Join(stateDir, "process-owners")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, localstate.MarkFileError(stateDir, err)
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || !localipc.OwnedByCurrentUser(info) {
		return nil, errors.New("process-detached-log-directory-not-private")
	}
	// #nosec G304 -- single-component binding names under the exact owned private state directory; exclusive nofollow creation cannot replace or follow an existing log.
	file, err := os.OpenFile(filepath.Join(dir, binding.Agent+"-"+binding.Generation+".log"), os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, localstate.MarkFileError(stateDir, err)
	}
	return &processDetachedLog{file: file}, nil
}

// Provider streams and the initial task never pass through this writer. It
// retains only a bounded tail of owned Wait diagnostics, never caller fds.
func (l *processDetachedLog) Write(p []byte) (int, error) {
	n := len(p)
	// Never persist free-form diagnostics: they can embed a provider failure,
	// hook text, or a request body. Exact lifecycle evidence remains in the journal.
	p = fmt.Appendf(nil, "owner lifecycle diagnostic; bytes=%d\n", n)
	if len(p) > processDetachedLogLimit {
		p = p[len(p)-processDetachedLogLimit:]
	}
	if l.written+len(p) > processDetachedLogLimit {
		if err := l.file.Truncate(0); err != nil {
			return 0, err
		}
		if _, err := l.file.Seek(0, io.SeekStart); err != nil {
			return 0, err
		}
		l.written = 0
	}
	written, err := l.file.Write(p)
	l.written += written
	if err != nil {
		return 0, err
	}
	return n, nil
}
