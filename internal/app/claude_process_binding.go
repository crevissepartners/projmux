package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

const (
	internalClaudeProcessBindingEnv = "PMX_INTERNAL_CLAUDE_PROCESS_BINDING"
	internalClaudeProcessHostEnv    = "PMX_INTERNAL_CLAUDE_PROCESS_HOST"
)

// This private bootstrap locator is only a claim. The owned host must prove
// the exact live child and current binding before the hook can register it.
type claudeProcessProof struct {
	Binding     processhost.Binding
	Socket      string
	Process     coremetadata.ProcessIdentity
	HostProcess coremetadata.ProcessIdentity
	HostSocket  localipc.SocketIdentity
	Session     string
	// by bounds every exchange with the host, if set. It never leaves the
	// process.
	by time.Time
}

func (claudeProcessProof) String() string   { return "[private process binding]" }
func (claudeProcessProof) GoString() string { return "[private process binding]" }

type claudeProcessCheck struct {
	Observe    *processhost.Binding `json:",omitempty"`
	Binding    processhost.Binding
	Session    string
	Register   bool
	Lookup     bool
	Input      *claudeProcessInput
	Helper     *claudeProcessRegistration
	Questions  *processQuestionRequest
	Foreground *processForegroundRequest
	Events     *runtimeservice.ProcessEventsRequest `json:",omitempty"`
	// Idle asks an Observe to report what keeps the provider from sleeping.
	Idle bool `json:",omitempty"`
}

// Helper registration authority is live host state, never a durable Registry
// member. Its claim is admitted only from the hook's kernel-verified child.
type claudeProcessRegistration struct {
	Phase, PriorGeneration string
	Hook                   coremetadata.ProcessIdentity
	Registration           coremetadata.ClaudeRegistration
}

type claudeProcessInput struct {
	Connection, RegistrationGeneration, Content, Phase string
	Written, Uncertain                                 bool
}

type claudeProcessCheckResult struct {
	Process                coremetadata.ProcessIdentity
	Valid                  bool
	Admitted               bool
	TurnActive             bool
	Joined                 bool
	Binding                processhost.Binding
	Registration           *coremetadata.ClaudeRegistration
	RegistrationGeneration string
	// Unjudged marks a refusal the host answered because it could not read what
	// judges the binding, so it says nothing about the registration. A host
	// from before this member answers every refusal without it.
	Unjudged bool `json:",omitempty"`
}

// The bounded exchange service belongs to one exact child lifetime. Published
// fields are immutable after ready closes; each exchange is handled serially.
type claudeProcessService struct {
	stopRecorder           *processOwnerStopRecorder
	registryPath           string
	ownerMode              string
	binding                processhost.Binding
	listener               *localipc.Listener
	ready                  chan struct{}
	readyOnce              sync.Once
	handle                 *processhost.Handle
	launchErr              error
	ownedProcess           coremetadata.ProcessIdentity
	ownedHostProcess       coremetadata.ProcessIdentity
	once                   sync.Once
	closeLease             func(context.Context) error
	closeErr               error
	registration           *coremetadata.ClaudeRegistration
	registrationGeneration string
	registeredHelper       *claudeRegisteredHelper
	// hookRegistry gates the Registry part of the helper's read-only check and
	// lookup. hookRecords tells whether a change left this Agent's own records
	// alone, and hookDeferred is the earliest moment such a change, not yet
	// judged whole, may have happened; zero when none. Only the serial exchange
	// loop touches them.
	hookRegistry *claudeEndpointIdleRegistryGate
	hookRecords  *intmetadata.OwnRecordsGuard
	hookDeferred time.Time
	// now overrides the clock of that gate in tests.
	now func() time.Time
}

// claudeProcessOwnerDeferBound is how long the owner may answer the helper's
// plain check and lookup without judging the whole Registry after a change that
// left its own four records alone: no check or lookup that arrives later is
// answered from the earlier judgment. With the helper asking every 100ms tick,
// a change seen up to one tick late and the check that finds the bound reached
// coming up to one tick later, such a change is judged within 10s. A helper or
// owner held up longer judges it at its first check after that.
const claudeProcessOwnerDeferBound = 9800 * time.Millisecond

type claudeProcessOwnerClockKey struct{}

func claudeProcessOwnerClock(ctx context.Context) func() time.Time {
	now, _ := ctx.Value(claudeProcessOwnerClockKey{}).(func() time.Time)
	return now
}

func (s *claudeProcessService) close(ctx context.Context) error {
	s.once.Do(func() { processQuestionCallbacks.Delete(s.binding); s.closeErr = s.closeLease(ctx) })
	return s.closeErr
}

// A process host creates its activation directory exclusively. Cleanup removes
// only its recorded directory inode, only when empty; it never sweeps siblings
// or deletes entries owned by another endpoint.
func listenProcessHost(socket string) (*localipc.Listener, func(context.Context) error, error) {
	dir := filepath.Dir(socket)
	if err := os.Mkdir(dir, 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, nil, errors.Join(processhost.ErrBusy, err)
		}
		return nil, nil, err
	}
	owned, err := os.Lstat(dir)
	if err != nil {
		return nil, nil, err
	}
	removeDir := func() error {
		current, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !os.SameFile(owned, current) {
			return errors.New("process host lease directory replaced")
		}
		return os.Remove(dir)
	}
	listener, err := localipc.Listen(socket)
	if err != nil {
		return nil, nil, errors.Join(err, removeDir())
	}
	closeLease := func(ctx context.Context) error {
		socketErr := listener.Close()
		// Claude's helper owns its additional entries and removes them when host
		// authority disappears. Wait for that bounded shutdown, never remove them.
		for {
			dirErr := removeDir()
			if !errors.Is(dirErr, syscall.ENOTEMPTY) {
				return errors.Join(socketErr, dirErr)
			}
			timer := time.NewTimer(10 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return errors.Join(socketErr, dirErr, ctx.Err())
			case <-timer.C:
			}
		}
	}
	return listener, closeLease, nil
}

func (s *claudeProcessService) serve(ctx context.Context) {
	for {
		conn, err := acceptThroughClaudeShortage(s.listener.Unix)
		if err != nil {
			return
		}
		s.exchange(ctx, conn)
	}
}

func (s *claudeProcessService) exchange(ctx context.Context, conn *net.UnixConn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(localipc.Deadline))
	select {
	case <-s.ready:
	case <-ctx.Done():
		return
	case <-time.After(localipc.Deadline):
		return
	}
	var request claudeProcessCheck
	if localipc.ReadJSON(conn, &request) != nil || s.launchErr != nil || s.handle == nil {
		return
	}
	peer, parent, err := s.exchangePeer(request, conn)
	if err != nil {
		if request.Input != nil {
			// Its helper is not known, so nothing was reserved or ended for it.
			_ = localipc.WriteJSON(conn, claudeProcessCheckResult{Unjudged: true})
		}
		return
	}
	if int64(peer.OwnerUID) != int64(os.Getuid()) {
		return
	}
	bounded, cancel := context.WithTimeout(ctx, localipc.Deadline)
	defer cancel()
	if request.Questions != nil {
		if request.Observe != nil || request.Events != nil || request.Foreground != nil || request.Helper != nil || request.Input != nil || request.Register || request.Lookup || request.Session != "" || request.Binding != (processhost.Binding{}) {
			return
		}
		result := applyExactProcessQuestions(bounded, peer, *request.Questions, func(ctx context.Context, b processhost.Binding) error {
			admit := s.currentForegroundBinding
			if request.Questions.isList() {
				// A provider going to sleep has an empty list, not a stale one.
				admit = s.currentStoppableBinding
			}
			if err := admit(ctx, b); err != nil {
				return err
			}
			snap, err := s.handle.Observe(b)
			if err != nil {
				return err
			}
			return currentExactQuestionSession(s.registryPath, b, snap)
		})
		_ = localipc.WriteJSON(conn, result)
		return
	}
	if request.Events != nil {
		if request.Observe != nil || request.Foreground != nil || request.Helper != nil || request.Input != nil || request.Register || request.Lookup || request.Session != "" || request.Binding != (processhost.Binding{}) {
			return
		}
		result := processForegroundResult{Stale: true}
		read := *request.Events
		events, snap, readErr := s.handle.Events(read.Binding, read.After)
		host, _, hostErr := localipc.Process(os.Getpid())
		reg, regErr := intmetadata.NewStore(s.registryPath).LoadDegradedReadOnlyReused()
		view := newProcessHostObservation(read.Binding, host, s.ownedProcess, snap, claudeForegroundActions)
		view.OwnerMode = s.ownerMode
		if readErr == nil && hostErr == nil && regErr == nil && read.Binding == s.binding && snap.PID == s.ownedProcess.PID && processObservationMatches(reg, read.Binding, view) {
			if batch, ok := fitProcessHostEvents(events, view, snap.Sequence, read.After); ok {
				result = processForegroundResult{Accepted: true, Events: &batch}
			}
		}
		_ = localipc.WriteJSON(conn, result)
		return
	}
	if request.Observe != nil {
		if request.Foreground != nil || request.Helper != nil || request.Input != nil || request.Register || request.Lookup || request.Session != "" || request.Binding != (processhost.Binding{}) {
			return
		}
		result := processForegroundResult{Stale: true}
		binding := *request.Observe
		snap, readErr := s.handle.Observe(binding)
		host, _, hostErr := localipc.Process(os.Getpid())
		reg, regErr := intmetadata.NewStore(s.registryPath).LoadDegradedReadOnlyReused()
		view := newProcessHostObservation(binding, host, s.ownedProcess, snap, claudeForegroundActions)
		view.OwnerMode = s.ownerMode
		if readErr == nil && hostErr == nil && regErr == nil && binding == s.binding && snap.PID == s.ownedProcess.PID && processObservationMatches(reg, binding, view) {
			if request.Idle {
				view.Idle = s.idleReport(binding)
			}
			result = processForegroundResult{Accepted: true, Observation: &view}
		}
		_ = localipc.WriteJSON(conn, result)
		return
	}
	if request.Foreground != nil {
		if request.Helper != nil || request.Input != nil || request.Register || request.Lookup {
			return
		}
		r := *request.Foreground
		current := s.currentForeground
		if processStopAction(r.Action) {
			current = func(ctx context.Context, a processhost.Authority) error {
				return s.currentStoppableBinding(ctx, a.Binding)
			}
		}
		var admission processhost.TurnAdmission
		var applyErr error
		result := controlProcessForeground(bounded, peer, r, current, func() error {
			if r.Action == processStopIfIdle {
				return s.stopIfIdle(r)
			}
			applyErr = admitProcessDeleteStop(s.registryPath, r, func() error {
				if r.Action == "stop" || r.Action == "delete-stop" {
					s.stopRecorder.record(diagnostics.OwnerStopControl)
				}
				return applyClaudeForeground(bounded, s.handle, r, &admission)
			})
			return applyErr
		})
		if result.Accepted && admission.Joined {
			result.Join = &processTurnJoin{Turn: admission.Turn, Origin: admission.Origin}
		}
		if result.Busy && applyErr != nil {
			result.BusyReason = processBusyReason(applyErr)
		}
		_ = localipc.WriteJSON(conn, result)
		return
	}
	_ = localipc.WriteJSON(conn, s.check(bounded, request, peer, parent))
}

// claudeProcessPeer reads a connection's kernel peer. Tests replace it to
// inject a parent-transition snapshot.
var claudeProcessPeer = localipc.PeerProcess

// settledClaudeProcessPeer reads conn's peer once more, exactly once, when the
// first snapshot caught a parent transition. A reparent is one kernel event (an
// ancestor exited), so the independent snapshot after it is the same evidence
// an exchange started a moment later would have read. Any other error, or a
// second failed snapshot, keeps the first refusal.
func settledClaudeProcessPeer(conn *net.UnixConn) (coremetadata.ProcessIdentity, int, error) {
	peer, parent, err := claudeProcessPeer(conn)
	if _, transition := localipc.ProcessParentTransition(err); transition {
		if settled, settledParent, again := claudeProcessPeer(conn); again == nil {
			return settled, settledParent, nil
		}
	}
	return peer, parent, err
}

// exchangePeer is the peer identity one host exchange authorizes with.
func (s *claudeProcessService) exchangePeer(request claudeProcessCheck, conn *net.UnixConn) (coremetadata.ProcessIdentity, int, error) {
	peer, parent, err := settledClaudeProcessPeer(conn)
	if err != nil {
		peer, parent, err = s.recheckRegisteredHelper(request, err, func() (coremetadata.ProcessIdentity, int, error) { return claudeProcessPeer(conn) }, localipc.Process)
	}
	return peer, parent, err
}

// claudeProcessOperation rejects mixed requests on both sides of the socket.
func claudeProcessOperation(r claudeProcessCheck) (string, bool) {
	if r.Questions != nil || r.Observe != nil || r.Foreground != nil {
		return "", false
	}
	operation := "check"
	for _, candidate := range []struct {
		name    string
		present bool
	}{{"input", r.Input != nil}, {"register", r.Register}, {"lookup", r.Lookup}, {"helper", r.Helper != nil}} {
		if !candidate.present {
			continue
		}
		if operation != "check" {
			return "", false
		}
		operation = candidate.name
	}
	return operation, true
}

func (s *claudeProcessService) check(ctx context.Context, request claudeProcessCheck, peer coremetadata.ProcessIdentity, parent int) (answer claudeProcessCheckResult) {
	// helper reads the Registry again after checkHook accepted it: any refusal
	// answered here drops what was kept.
	defer func() {
		if !answer.Valid {
			s.forgetHookJudgment()
		}
	}()
	refused := claudeProcessCheckResult{}
	operation, valid := claudeProcessOperation(request)
	if !valid {
		return refused
	}
	binding := request.Binding
	snap, err := s.handle.Observe(binding)
	if err != nil || binding != s.binding {
		return refused
	}
	process, _, err := localipc.Process(snap.PID)
	if err != nil && !errors.Is(err, localipc.ErrProcessAbsent) {
		return claudeProcessCheckResult{Unjudged: true}
	}
	if err != nil || process != s.ownedProcess {
		return refused
	}
	if operation == "register" {
		if parent != process.PID || s.handle.BindClaudeHook(ctx, binding, process.PID, request.Session) != nil || s.recordActivation(process, request.Session) != nil {
			return refused
		}
	} else if err := s.checkHook(ctx, operation, binding, process.PID, request.Session); err != nil {
		// Only these two judge the binding; anything else failed to judge it.
		refused.Unjudged = processhost.Unjudged(err)
		if !refused.Unjudged || !s.endsReservation(request, peer) {
			return refused
		}
	}
	registrationBefore := s.registration
	switch operation {
	case "input":
		return s.input(ctx, request, peer, snap)
	case "helper":
		proof := claudeProcessProof{Binding: binding, Process: process, HostProcess: s.ownedHostProcess, Session: request.Session}
		next, generation, err := admitClaudeProcessRegistration(s.registryPath, proof, *request.Helper, peer, parent, s.registration, s.registrationGeneration)
		if err != nil {
			return refused
		}
		if !s.commitRegisteredHelper(*request.Helper, next, generation) {
			return refused
		}
		s.registration, s.registrationGeneration = next, generation
	}
	result := claudeProcessCheckResult{Process: process, Valid: true, Binding: binding, RegistrationGeneration: s.registrationGeneration}
	if s.registration != nil {
		copy := *s.registration
		result.Registration = &copy
	}
	observeClaudeHostCheckForRegression(s, request, peer, registrationBefore, result)
	return result
}

// checkHook revalidates the observed SessionStart. The endpoint helper sends a
// plain check every idle tick and two lookups on each of its own Registry
// reloads. Those read-only operations reload the Registry only when its stat
// identity changed, the last reload refused, or the idle floor elapsed, and a
// reload that finds this Agent's own records as last accepted is put off, never
// past claudeProcessOwnerDeferBound. Input and registration (helper) mutate
// state and run the full Registry transaction. After a request is refused, or
// input finds the Registry no longer owning this Agent, the next check or lookup
// judges the whole Registry.
func (s *claudeProcessService) checkHook(ctx context.Context, operation string, binding processhost.Binding, pid int, session string) (err error) {
	defer func() {
		if err != nil {
			s.forgetHookJudgment()
		}
	}()
	if operation != "check" && operation != "lookup" {
		return s.handle.CheckClaudeHook(ctx, binding, pid, session)
	}
	if s.hookRegistry == nil {
		store := intmetadata.NewStore(s.registryPath)
		now := s.now
		if now == nil {
			now = time.Now
		}
		s.hookRegistry = &claudeEndpointIdleRegistryGate{stat: store.RegistryFileIdentity, now: now, floor: claudeEndpointIdleRegistryFloor,
			digest: func() ([sha256.Size]byte, error) { return intmetadata.FileDigest(s.registryPath) }}
		s.hookRecords = store.OwnRecordsGuard(intmetadata.OwnRecordUIDs{Project: s.binding.Project,
			Window: s.binding.Window, Pane: s.binding.Pane, Agent: s.binding.Agent})
	}
	gate := s.hookRegistry
	// A change that was put off is judged at the bound even when the file has
	// been quiet since, which alone would not run the Registry part again.
	if !s.hookDeferred.IsZero() && gate.now().Sub(s.hookDeferred) >= claudeProcessOwnerDeferBound {
		gate.evaluated = false
	}
	err = processhost.ErrStale
	gate.current(func() bool {
		err = s.handle.CheckClaudeHookObserved(ctx, binding, pid, session)
		return err == nil
	}, func() bool {
		if s.deferHookCheck() {
			return true
		}
		s.hookDeferred = time.Time{}
		return s.hookRecords.CheckWhole(func() bool {
			err = s.handle.CheckClaudeHook(ctx, binding, pid, session)
			return err == nil
		})
	})
	return err
}

// forgetHookJudgment drops the accepted records and any change put off.
func (s *claudeProcessService) forgetHookJudgment() {
	if s.hookRegistry == nil {
		return
	}
	s.hookRecords.Forget()
	s.hookRegistry.evaluated = false
	s.hookDeferred = time.Time{}
}

// deferHookCheck reports whether this reload may be put off. The bound runs from
// the gate's last evaluation before the first change put off: the file held the
// judged bytes then, so the change came no earlier.
func (s *claudeProcessService) deferHookCheck() bool {
	since := s.hookDeferred
	if since.IsZero() {
		since = s.hookRegistry.at
	}
	if s.hookRegistry.now().Sub(since) >= claudeProcessOwnerDeferBound || !s.hookRecords.Unchanged() {
		return false
	}
	s.hookDeferred = since
	return true
}

// The client preflight and host admission use the same ownership and birth
// checks; the host remains the sole writer of live registration state.
func admitClaudeProcessRegistration(path string, proof claudeProcessProof, claim claudeProcessRegistration, peer coremetadata.ProcessIdentity, parent int, current *coremetadata.ClaudeRegistration, generation string) (*coremetadata.ClaudeRegistration, string, error) {
	if !currentClaudeProcessRegistrationOwner(path, proof) || !validClaudeProcessHelperPeer(proof, claim, peer, parent) {
		return nil, "", processhost.ErrStale
	}
	return nextClaudeProcessRegistration(current, generation, claim)
}

func currentClaudeProcessRegistrationOwner(path string, proof claudeProcessProof) bool {
	reg, err := intmetadata.NewStore(path).LoadDegradedReadOnly()
	if err != nil {
		return false
	}
	b := proof.Binding
	binding := metadataProcessBinding(b)
	activation, provider, ok := reg.CurrentProcessActivation(binding)
	agent, found := reg.Agent(b.Agent)
	return ok && provider == "claude" && found && agent.Status.Phase == coremetadata.PhaseRunning && activation.Child == proof.Process && activation.HostProcess == proof.HostProcess
}

func validClaudeProcessHelperPeer(proof claudeProcessProof, claim claudeProcessRegistration, peer coremetadata.ProcessIdentity, parent int) bool {
	a := claim.Registration.Authority
	if !a.Valid() || a.Process != proof.Process || a.SessionID != proof.Session || a.LeaseProcess != peer {
		return false
	}
	if claim.Phase == "clear" {
		return true
	}
	hook, provider, err := localipc.Process(parent)
	return err == nil && hook == claim.Hook && provider == proof.Process.PID
}

func nextClaudeProcessRegistration(current *coremetadata.ClaudeRegistration, generation string, claim claudeProcessRegistration) (*coremetadata.ClaudeRegistration, string, error) {
	authority := claim.Registration.Authority
	switch claim.Phase {
	case "clear":
		if current == nil || current.Authority != authority {
			return nil, "", processhost.ErrStale
		}
		return nil, generation, nil
	case "register":
		switch generation {
		case authority.RegistrationGeneration:
			if current == nil || current.Authority != authority {
				return nil, "", processhost.ErrStale
			}
			return current, generation, nil
		case claim.PriorGeneration:
			registration := claim.Registration
			registration.Ready = true
			return &registration, authority.RegistrationGeneration, nil
		}
	}
	return nil, "", processhost.ErrStale
}

// Foreground control revalidates the same immutable owned child and Registry
// chain as registration, without registering hooks or writing Registry state.
func (s *claudeProcessService) currentForeground(ctx context.Context, a processhost.Authority) error {
	if a.Binding != s.binding {
		return processhost.ErrStale
	}
	// This generation and session going to sleep is busy by name, not replaced.
	if err := s.handle.ValidateAuthority(ctx, a); errors.Is(err, processhost.ErrClaudeGoingToSleep) {
		return err
	} else if err != nil {
		return processhost.ErrStale
	}
	return s.currentForegroundBinding(ctx, a.Binding)
}

func (s *claudeProcessService) currentForegroundBinding(ctx context.Context, b processhost.Binding) error {
	return s.currentOwnedBinding(ctx, b, false)
}

// currentStoppableBinding also admits the generation whose provider is being
// stopped for sleep, so that a Stop reaches its owner before a claim does.
func (s *claudeProcessService) currentStoppableBinding(ctx context.Context, b processhost.Binding) error {
	return s.currentOwnedBinding(ctx, b, true)
}

func (s *claudeProcessService) currentOwnedBinding(ctx context.Context, b processhost.Binding, sleeping bool) error {
	if b != s.binding || s.handle.ValidateOwnership(ctx, b) != nil {
		return processhost.ErrStale
	}
	snap, err := s.handle.Observe(s.binding)
	if err != nil || (snap.State != "ready" && snap.State != "starting" && !(sleeping && snap.GoingToSleep())) {
		return processhost.ErrStale
	}
	child, parent, err := localipc.Process(snap.PID)
	if err != nil || child != s.ownedProcess {
		return processhost.ErrStale
	}
	_, hostPID, err := localipc.Process(parent)
	if err != nil || hostPID != os.Getpid() {
		return processhost.ErrStale
	}
	reg, err := intmetadata.NewStore(s.registryPath).LoadDegradedReadOnly()
	if err != nil {
		return err
	}
	if !s.ownershipCurrent(reg, child) {
		return processhost.ErrStale
	}
	return nil
}

// ownershipCurrent is the shared exact Registry fence for registration,
// helper input and foreground control. Child/session proofs remain separate.
func (s *claudeProcessService) ownershipCurrent(reg coremetadata.Registry, child coremetadata.ProcessIdentity) bool {
	pane, ok := reg.Pane(s.binding.Pane)
	agent, found := reg.Agent(s.binding.Agent)
	if !ok || !found || pane.Spec.Runtime.EffectiveKind() != coremetadata.RuntimeProcess || agent.Spec.Provider != "claude" || agent.Status.Phase != coremetadata.PhaseRunning {
		return false
	}
	binding := metadataProcessBinding(s.binding)
	activation, provider, current := reg.CurrentProcessActivation(binding)
	if current {
		return provider == "claude" && activation.Child == child && activation.HostProcess == s.ownedHostProcess
	}
	// Before SessionStart, the reserved durable session identifies the generation.
	// A partial activation is never written to schema v5.
	return pane.Status.Activation.IsZero() && pane.Status.ProcessSession != nil && pane.Status.ProcessSession.Provider == "claude" && pane.Status.ProcessSession.Binding == binding && pane.Metadata.OwnerUID() == s.binding.Agent && agent.Status.PaneRef == s.binding.Pane && agent.Metadata.OwnerUID() == s.binding.Window

}

func (s *claudeProcessService) recordActivation(process coremetadata.ProcessIdentity, session string) error {
	host, _, err := localipc.Process(os.Getpid())
	if err != nil {
		return err
	}
	activation := coremetadata.ProcessActivation{Binding: metadataProcessBinding(s.binding), HostProcess: host, Child: process}
	_, _, err = intmetadata.NewStore(s.registryPath).UpdateConvergent(func(reg *coremetadata.Registry) error {
		if !s.ownershipCurrent(*reg, process) {
			return processhost.ErrStale
		}
		return intmetadata.DefaultMutator().RecordProcessActivation(reg, activation, session)
	})
	return err

}

// Input is a mutation, unlike a binding check. Only the currently registered
// helper's kernel birth identity may enter it. A payload cannot claim that role.
// It is not judged when the Registry could not be read.
func (s *claudeProcessService) inputCurrent(request claudeProcessCheck, peer coremetadata.ProcessIdentity) (current, judged bool) {
	reg, err := intmetadata.NewStore(s.registryPath).LoadDegradedReadOnlyReused()
	if err != nil || !s.ownershipCurrent(reg, s.ownedProcess) {
		// Input answers this as not admitted rather than refused.
		s.forgetHookJudgment()
		return false, err == nil
	}
	return s.inputRegistered(request, peer), true
}

// inputRegistered is the part of inputCurrent that the owner itself holds.
func (s *claudeProcessService) inputRegistered(request claudeProcessCheck, peer coremetadata.ProcessIdentity) bool {
	registration := s.registration
	return registration != nil && registration.Ready && registration.Authority.Process == s.ownedProcess && registration.Authority.SessionID == request.Session && registration.Authority.LeaseProcess == peer && registration.Authority.RegistrationGeneration == request.Input.RegistrationGeneration
}

// endsReservation reports an input that only ends a reservation, from the helper
// the owner registered. The reservation was admitted on a whole judgment, so a
// Registry that cannot be read now must not keep it.
func (s *claudeProcessService) endsReservation(request claudeProcessCheck, peer coremetadata.ProcessIdentity) bool {
	return request.Input != nil && request.Input.Phase == "finish" && s.inputRegistered(request, peer)
}

func (s *claudeProcessService) input(ctx context.Context, request claudeProcessCheck, peer coremetadata.ProcessIdentity, snap processhost.Snapshot) claudeProcessCheckResult {
	result := claudeProcessCheckResult{Process: s.ownedProcess, Binding: s.binding, Valid: true}
	if request.Input.Connection != snap.Connection {
		return result
	}
	if current, judged := s.inputCurrent(request, peer); !current && (judged || !s.endsReservation(request, peer)) {
		result.Unjudged = !judged
		return result
	}
	var content claudeProviderCoordinationContent
	if json.Unmarshal([]byte(request.Input.Content), &content) != nil || content.Kind != "projmux-coordination" || content.MessageRef == "" {
		return result
	}
	authority := processhost.Authority{Binding: s.binding, Connection: snap.Connection, Session: snap.Session}
	turn := fmt.Sprintf("endpoint-%x", sha256.Sum256([]byte(content.MessageRef)))
	switch request.Input.Phase {
	case "reserve", "reserve-before-handoff":
		store := messagestore.NewStore(filepath.Dir(filepath.Dir(s.registryPath)))
		record, found, err := store.Get(content.MessageRef)
		if err != nil {
			result.Unjudged = true
			return result
		}
		if !found || (request.Input.Phase == "reserve-before-handoff" && record.HandoffObserved) || record.Delivery.State.Terminal() || !record.Envelope.Deadline.After(time.Now()) || record.Envelope.Target.AgentUID != s.binding.Agent || record.Envelope.Target.PaneUID != s.binding.Pane || record.Envelope.Target.ActivationGeneration != s.binding.Generation {
			return result
		}
		admission, reserveErr := s.handle.ReserveClaudePeerMessage(ctx, authority, turn, len(request.Input.Content))
		err = reserveErr
		result.Joined = admission.Joined
		result.Admitted = err == nil
		result.Unjudged = processhost.Unjudged(err)
		result.TurnActive = errors.Is(err, processhost.ErrClaudeTurnActive)
	case "finish":
		err := s.handle.FinishClaudeMessage(ctx, authority, turn, request.Input.Written, request.Input.Uncertain)
		result.Admitted, result.Unjudged = err == nil, processhost.Unjudged(err)
	}
	return result
}

func processClaudeLaunchEnv(launch processhost.Launch, registryPath, socket string) []string {
	env := processProviderLaunchEnv(launch, internalClaudeProcessBindingEnv, internalClaudeProcessHostEnv, socket)
	return append(env, internalActivationPaneUIDEnv+"="+launch.Binding.Pane, internalActivationGenerationEnv+"="+launch.Binding.Generation, internalClaudeRegistryPathEnv+"="+registryPath)
}

func (s *claudeProcessService) initialize(ctx context.Context, host *processhost.Host, launch processhost.Launch) {
	handle, err := host.Start(ctx, launch)
	if err != nil {
		s.readyOnce.Do(func() { s.handle, s.launchErr = handle, err; close(s.ready) })
		return
	}
	s.publishChild(handle)
}

func (s *claudeProcessService) publishChild(handle *processhost.Handle) {
	s.handle = handle
	if s.launchErr == nil {
		snap, err := s.handle.Observe(s.binding)
		if err != nil {
			s.launchErr = err
		} else {
			s.ownedProcess, _, s.launchErr = localipc.Process(snap.PID)
		}
	}
	if s.launchErr == nil {
		s.ownedHostProcess, _, s.launchErr = localipc.Process(os.Getpid())
	}
	if s.launchErr == nil {
		s.launchErr = s.recordChild()
	}
	s.readyOnce.Do(func() { close(s.ready) })
}

func (s *claudeProcessService) recordChild() error {
	return s.recordChildIdentity(localipc.Process)
}

func (s *claudeProcessService) recordChildIdentity(read func(int) (coremetadata.ProcessIdentity, int, error)) error {
	child, parent, err := read(s.ownedProcess.PID)
	if err != nil || !child.Valid() || !s.ownedHostProcess.Valid() || child != s.ownedProcess || child.OwnerUID != s.ownedHostProcess.OwnerUID {
		return processhost.ErrStale
	}
	supervisor, hostPID, err := read(parent)
	if err != nil || !supervisor.Valid() || hostPID != s.ownedHostProcess.PID || supervisor.OwnerUID != child.OwnerUID {
		return processhost.ErrStale
	}
	host, _, err := read(s.ownedHostProcess.PID)
	if err != nil || host != s.ownedHostProcess {
		return processhost.ErrStale
	}
	// Bracket the ownership chain as well as each individual kernel snapshot.
	// Reparenting or supervisor PID reuse cannot publish the earlier chain.
	currentChild, currentParent, err := read(child.PID)
	if err != nil || currentChild != child || currentParent != parent {
		return processhost.ErrStale
	}
	currentSupervisor, currentHost, err := read(parent)
	if err != nil || currentSupervisor != supervisor || currentHost != host.PID {
		return processhost.ErrStale
	}
	b := s.binding
	activation := coremetadata.ProcessActivation{Binding: metadataProcessBinding(b), HostProcess: s.ownedHostProcess, Child: child}
	return recordProcessChild(context.Background(), s.registryPath, activation)
}

func (s *claudeProcessService) rollback(ctx context.Context) error {
	cleanup, cancelCleanup := context.WithTimeout(context.WithoutCancel(ctx), localipc.Deadline)
	closeErr := s.close(cleanup)
	cancelCleanup()
	if s.handle == nil {
		return closeErr
	}
	s.stopRecorder.record(processContextStopReason(ctx))
	stopErr := s.handle.Stop(s.binding)
	wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*localipc.Deadline)
	defer cancel()
	_, waitErr := s.handle.Wait(wait, s.binding)
	return errors.Join(closeErr, stopErr, waitErr)
}

type processClaudeResumeLaunch struct {
	Record       processhost.SessionRecord
	Turn, Prompt string
}

// processClaudeHeldRelease is the held-message release a process Claude turn
// result wakes. Tests replace it; the production release runs detached.
var processClaudeHeldRelease = defaultHeldMessageRelease

// processClaudeTurnCompletion wakes the held-message release of the Agent whose
// turn just ended, so peer messages held while that turn ran are delivered
// after its result, even when an earlier release window already ended.
func processClaudeTurnCompletion() *processhost.TurnCompletion {
	return &processhost.TurnCompletion{Notify: func(binding processhost.Binding) {
		processClaudeHeldRelease().releaseIfHeld(binding.Agent)
	}}
}

// Model request consumption can free a join slot before a turn ever completes.
// Wake the same held-message release used by the turn result.
func processClaudeJoinConsumption() *processhost.JoinConsumption {
	return &processhost.JoinConsumption{Notify: func(binding processhost.Binding) {
		processClaudeHeldRelease().releaseIfHeld(binding.Agent)
	}}
}

// startProcessClaude binds the foreground owner to exact ownership transactions.
// The caller allocates the reservation and chooses launch policy.
func startProcessClaude(ctx context.Context, host *processhost.Host, launch processhost.Launch, registryPath string, resume *processClaudeResumeLaunch) (*processhost.Handle, error) {
	if host == nil || launch.Command.Env == nil || exactActivationRegistryPath(registryPath) != nil {
		return nil, errors.New("invalid process activation registry")
	}
	service, err := prepareProcessClaude(ctx, launch, registryPath)
	if err != nil {
		return nil, err
	}
	launch.Command.Env = processClaudeLaunchEnv(launch, registryPath, service.listener.Unix.Addr().String())
	launch.Completion = &processhost.Completion{Cleanup: service.close}
	launch.TurnCompleted = processClaudeTurnCompletion()
	launch.JoinConsumed = processClaudeJoinConsumption()
	if resume != nil {
		launch.Spawned = &processhost.SpawnCallback{Publish: func(ctx context.Context, handle *processhost.Handle) error {
			service.publishChild(handle)
			return service.launchErr
		}}
		initial := *resume
		handle, startErr := host.ResumeClaude(ctx, launch, initial.Record, initial.Turn, initial.Prompt)
		service.readyOnce.Do(func() { service.handle, service.launchErr = handle, startErr; close(service.ready) })
		if startErr != nil {
			return handle, errors.Join(startErr, service.rollback(ctx))
		}
		readResumedClaudeSchedules(handle, registryPath, launch.Binding.Agent)
	} else {
		service.initialize(ctx, host, launch)
	}
	if service.launchErr != nil {
		return service.handle, errors.Join(service.launchErr, service.rollback(ctx))
	}
	return service.handle, nil
}

// startProcessClaudeTransfer uses the same listener, birth publisher and cleanup as process resume.
func startProcessClaudeTransfer(ctx context.Context, host *processhost.Host, launch processhost.Launch, registryPath string, transfer processhost.ClaudeTransfer, turn, prompt string) (*processhost.Handle, error) {
	if host == nil || launch.Command.Env == nil || exactActivationRegistryPath(registryPath) != nil {
		return nil, errors.New("invalid process activation registry")
	}
	service, err := prepareProcessClaude(ctx, launch, registryPath)
	if err != nil {
		return nil, err
	}
	launch.Command.Env = processClaudeLaunchEnv(launch, registryPath, service.listener.Unix.Addr().String())
	launch.Completion = &processhost.Completion{Cleanup: service.close}
	launch.TurnCompleted = processClaudeTurnCompletion()
	launch.JoinConsumed = processClaudeJoinConsumption()
	launch.Spawned = &processhost.SpawnCallback{Publish: func(ctx context.Context, handle *processhost.Handle) error {
		service.publishChild(handle)
		return service.launchErr
	}}
	handle, startErr := host.TransferClaude(ctx, launch, transfer, turn, prompt)
	service.readyOnce.Do(func() { service.handle, service.launchErr = handle, startErr; close(service.ready) })
	if startErr != nil {
		return handle, errors.Join(startErr, service.rollback(ctx))
	}
	readResumedClaudeSchedules(handle, registryPath, launch.Binding.Agent)
	return handle, nil
}

// prepareProcessClaude owns only the listener and startup service lifetime.
func prepareProcessClaude(ctx context.Context, launch processhost.Launch, registryPath string) (*claudeProcessService, error) {
	socket := processClaudeHostSocket(registryPath, launch.Binding.Pane, launch.Binding.Generation)
	listener, closeLease, err := listenProcessHost(socket)
	if err != nil {
		return nil, err
	}
	service := &claudeProcessService{registryPath: registryPath, ownerMode: processOwnerMode(ctx), stopRecorder: processStopRecorder(ctx), now: claudeProcessOwnerClock(ctx), binding: launch.Binding, listener: listener, closeLease: closeLease, ready: make(chan struct{})}
	// Startup cancellation does not shorten the already owned child lifetime.
	lifetime := context.WithoutCancel(ctx)
	go service.serve(lifetime)
	return service, nil
}

// The helper preserves native post/receipt semantics. The host admits its
// MessageRef before any write and records the outcome without inferring cancel.
type processClaudeProviderPoster struct {
	proof                  claudeProcessProof
	registrationGeneration string
	native                 claudeProviderPoster
	// state is nil while the registration is current. A failure without
	// evidence judged nothing.
	state func() error
	// ask, when set, makes the host round trip in askClaudeProcessHost's place.
	ask func(claudeProcessProof, claudeProcessCheck) (claudeProcessCheckResult, error)
}

func (p *processClaudeProviderPoster) request(content, phase string, outcome claudeProviderPostOutcome) claudeProcessCheck {
	return claudeProcessCheck{Binding: p.proof.Binding, Session: p.proof.Session, Input: &claudeProcessInput{Connection: p.proof.Binding.Operation, RegistrationGeneration: p.registrationGeneration, Content: content, Phase: phase, Written: outcome.FullFrameWritten, Uncertain: outcome.Ambiguous()}}
}

func (p *processClaudeProviderPoster) exchange(content, phase string, outcome claudeProviderPostOutcome) (claudeProcessCheckResult, error) {
	ask := p.ask
	if ask == nil {
		ask = askClaudeProcessHost
	}
	result, err := ask(p.proof, p.request(content, phase, outcome))
	if err != nil {
		return claudeProcessCheckResult{}, err
	}
	if !result.Valid && result.Unjudged {
		return result, processhost.ErrStale
	}
	if !result.Valid || result.Binding != p.proof.Binding || result.Process != p.proof.Process {
		return claudeProcessCheckResult{}, processhost.ErrStale
	}
	if result.TurnActive && (phase == "reserve" || phase == "reserve-before-handoff") && !result.Admitted {
		return claudeProcessCheckResult{}, processhost.ErrClaudeTurnActive
	}
	return result, nil
}

func (p *processClaudeProviderPoster) reserve(content string, fence func() bool, beforeHandoff bool) (claudeProviderPostOutcome, error) {
	refused := claudeProviderPostOutcome{Reason: "provider-prewrite-refused"}
	if p.state == nil || p.native == nil {
		refused.Refused = diagnostics.ClaudeHandoffStageTargetNotCurrent
		return refused, processhost.ErrStale
	}
	if err := p.state(); err != nil {
		refused.Refused, refused.Unjudged = diagnostics.ClaudeHandoffStageTargetNotCurrent, claudeUnjudged(err)
		return refused, processhost.ErrStale
	}
	if fence != nil && !fence() {
		return refused, processhost.ErrStale
	}
	phase := "reserve"
	if beforeHandoff {
		phase = "reserve-before-handoff"
	}
	admission, err := p.exchange(content, phase, claudeProviderPostOutcome{})
	if errors.Is(err, processhost.ErrClaudeTurnActive) {
		return claudeProviderPostOutcome{Reason: claudeHoldReasonTurnActive}, err
	}
	if err != nil || !admission.Admitted {
		// A host that says it judged nothing reserved nothing, and neither did
		// one that was never asked. One that did not answer says neither.
		notAsked := errors.As(err, new(claudeHostNotAskedError)) && claudeUnjudged(err)
		refused.Refused, refused.Unjudged = diagnostics.ClaudeHandoffStageReservationRefused, admission.Unjudged || notAsked
		return refused, processhost.ErrBusy
	}
	return claudeProviderPostOutcome{Joined: admission.Joined}, nil
}

func (p *processClaudeProviderPoster) Post(content string, fence func() bool) (claudeProviderPostOutcome, error) {
	admission, err := p.reserve(content, fence, false)
	if err != nil {
		return admission, err
	}
	outcome, err := p.postReserved(content, fence)
	outcome.Joined = admission.Joined
	return outcome, err
}

func (p *processClaudeProviderPoster) postReserved(content string, fence func() bool) (claudeProviderPostOutcome, error) {
	outcome, postErr := p.native.Post(content, fence)
	finishErr := p.finish(content, outcome)
	if finishErr != nil && postErr == nil && !outcome.FullFrameWritten {
		postErr = finishErr
	}
	return outcome, postErr
}

// finish tells the host how a reserved message's write ended. A host that says it
// judged nothing still holds the reservation, so it is told once more; a repeat
// of what the host has recorded changes nothing.
func (p *processClaudeProviderPoster) finish(content string, outcome claudeProviderPostOutcome) error {
	unjudged := false
	return settleClaudeCheck(func() error {
		result, err := p.exchange(content, "finish", outcome)
		if unjudged = result.Unjudged; unjudged && err == nil {
			err = processhost.ErrStale
		}
		return err
	}, func(error) bool { return unjudged })
}

func dialProcessClaudeHost(proof claudeProcessProof) (*net.UnixConn, error) {
	if !proof.HostProcess.Valid() || !proof.Process.Valid() {
		return nil, processhost.ErrStale
	}
	// Every refusal before the request is stale to the caller, as it always
	// was; only a proof says more.
	identity, err := localipc.InspectOwnedSocket(proof.Socket)
	if err := checkClaudeRegisteredSocket(proof.Socket, identity == proof.HostSocket, err, diagnostics.ClaudeRegistrationEvidenceHostSocket); err != nil {
		if claudeRegistrationEvidence(err) == "" {
			err = processhost.ErrStale
		}
		return nil, err
	}
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: proof.Socket, Net: "unix"})
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(localipc.Deadline)
	if !proof.by.IsZero() && proof.by.Before(deadline) {
		deadline = proof.by
	}
	_ = conn.SetDeadline(deadline)
	peer, _, err := settledClaudeProcessPeer(conn)
	if err != nil {
		_ = conn.Close()
		return nil, processhost.ErrStale
	}
	if peer != proof.HostProcess {
		_ = conn.Close()
		return nil, claudeRegistrationGone(diagnostics.ClaudeRegistrationEvidenceHostProcess)
	}
	return conn, nil
}

// claudeHostNotAskedError is a failure before the host was sent anything.
type claudeHostNotAskedError struct{ error }

func (e claudeHostNotAskedError) Unwrap() error { return e.error }

// askClaudeProcessHost makes one round trip and does not judge the answer. An
// answer that was not read whole comes back with the error.
func askClaudeProcessHost(proof claudeProcessProof, request claudeProcessCheck) (claudeProcessCheckResult, error) {
	conn, err := dialProcessClaudeHost(proof)
	if err != nil {
		return claudeProcessCheckResult{}, claudeHostNotAskedError{err}
	}
	defer conn.Close()
	if err = localipc.WriteJSON(conn, request); err != nil {
		return claudeProcessCheckResult{}, err
	}
	if err = conn.CloseWrite(); err != nil {
		return claudeProcessCheckResult{}, err
	}
	var result claudeProcessCheckResult
	err = readClaudeHostResponseForRegression(conn, &result, proof, request)
	return result, err
}

func exchangeClaudeProcessHost(proof claudeProcessProof, request claudeProcessCheck) (claudeProcessCheckResult, error) {
	if _, valid := claudeProcessOperation(request); !valid {
		return claudeProcessCheckResult{}, processhost.ErrStale
	}
	result, err := askClaudeProcessHost(proof, request)
	if err != nil {
		return result, err
	}
	if !result.Valid && result.Unjudged {
		return result, processhost.ErrStale
	}
	if !result.Valid || result.Process != proof.Process || result.Binding != proof.Binding {
		return result, claudeRegistrationGone(diagnostics.ClaudeRegistrationEvidenceHostAnswer)
	}
	return result, nil
}

// checkClaudeProcessHost returns a claudeRegistrationGoneError only for a
// proof. A check that failed any other way is a proof when the host it was for
// is gone too: a killed host leaves its socket behind.
func checkClaudeProcessHost(proof claudeProcessProof, register bool) error {
	_, err := exchangeClaudeProcessHost(proof, claudeProcessCheck{Binding: proof.Binding, Session: proof.Session, Register: register})
	if err != nil && claudeRegistrationEvidence(err) == "" && proof.HostProcess.Valid() {
		if gone := checkClaudeRegisteredProcess(proof.HostProcess, diagnostics.ClaudeRegistrationEvidenceHostProcess); claudeRegistrationEvidence(gone) != "" {
			return gone
		}
	}
	return err
}

func registerClaudeProcessHelper(bootstrap claudeEndpointBootstrap, phase string) error {
	if bootstrap.ProcessProof == nil {
		return processhost.ErrStale
	}
	proof := *bootstrap.ProcessProof
	claim := claudeProcessRegistration{Phase: phase, PriorGeneration: bootstrap.PriorRegistrationGeneration, Hook: bootstrap.HookProcess, Registration: bootstrap.Registration}
	current, err := exchangeClaudeProcessHost(proof, claudeProcessCheck{Binding: proof.Binding, Session: proof.Session, Lookup: true})
	if err != nil {
		return err
	}
	peer, parent, err := localipc.Process(os.Getpid())
	if err != nil {
		return err
	}
	if _, _, err = admitClaudeProcessRegistration(bootstrap.RegistryPath, proof, claim, peer, parent, current.Registration, current.RegistrationGeneration); err != nil {
		return err
	}
	_, err = exchangeClaudeProcessHost(proof, claudeProcessCheck{Binding: proof.Binding, Session: proof.Session, Helper: &claim})
	return err
}

func claudeProcessHookProof(env func(string) string, session string, parentPID int) (claudeProcessProof, bool) {
	var binding processhost.Binding
	if json.Unmarshal([]byte(env(internalClaudeProcessBindingEnv)), &binding) != nil {
		return claudeProcessProof{}, false
	}
	if !coremetadata.ValidCodexIdentityToken(session) {
		return claudeProcessProof{}, false
	}
	process, supervisorPID, err := localipc.Process(parentPID)
	if err != nil {
		return claudeProcessProof{}, false
	}
	_, hostPID, err := localipc.Process(supervisorPID)
	if err != nil {
		return claudeProcessProof{}, false
	}
	hostProcess, _, err := localipc.Process(hostPID)
	if err != nil {
		return claudeProcessProof{}, false
	}
	socket := env(internalClaudeProcessHostEnv)
	socketIdentity, err := localipc.InspectOwnedSocket(socket)
	if err != nil {
		return claudeProcessProof{}, false
	}
	proof := claudeProcessProof{Binding: binding, Socket: socket, Process: process, HostProcess: hostProcess, HostSocket: socketIdentity, Session: session}
	if err != nil || binding.Pane != env(internalActivationPaneUIDEnv) || binding.Generation != env(internalActivationGenerationEnv) || checkClaudeProcessHost(proof, true) != nil {
		return claudeProcessProof{}, false
	}
	return proof, true
}

// Presence routes even a stale/malformed process hook away from tmux control.
// Losing host authority never falls back to a second control writer.
func claudeProcessHookObservationOnly() bool {
	return os.Getenv(internalClaudeProcessBindingEnv) != "" || os.Getenv(internalClaudeProcessHostEnv) != ""
}

func processClaudeHostSocket(registryPath, pane, generation string) string {
	return runtimeservice.ClaudeHostSocket(registryPath, pane, generation)
}

// discoverProcessClaudeProof only reads a host the Registry's exact provider
// process proves is its grandparent. A payload cannot select another host.
func discoverProcessClaudeProof(registryPath string, reg coremetadata.Registry, agentUID string) (claudeProcessProof, bool) {
	proof, err := judgeProcessClaudeProof(registryPath, reg, agentUID)
	return proof, err == nil
}

// judgeProcessClaudeProof is discoverProcessClaudeProof with its reason: a
// failure without evidence judged nothing.
func judgeProcessClaudeProof(registryPath string, reg coremetadata.Registry, agentUID string) (claudeProcessProof, error) {
	return judgeProcessClaudeProofBy(registryPath, reg, agentUID, time.Time{})
}

// judgeProcessClaudeProofBy is judgeProcessClaudeProof whose host exchanges, and
// those made with the proof it returns, end by the given time.
func judgeProcessClaudeProofBy(registryPath string, reg coremetadata.Registry, agentUID string, by time.Time) (claudeProcessProof, error) {
	refused := func(err error) (claudeProcessProof, error) { return claudeProcessProof{}, err }
	unrecorded := claudeRegistrationGone(diagnostics.ClaudeRegistrationEvidenceRegistryRoute)
	agent, ok := reg.Agent(agentUID)
	if !ok {
		return refused(unrecorded)
	}
	pane, ok := reg.Pane(agent.Status.PaneRef)
	if !ok || pane.Spec.Runtime.EffectiveKind() != coremetadata.RuntimeProcess {
		return refused(unrecorded)
	}
	activation := pane.Status.Activation.Process
	if activation == nil || pane.Status.ProcessSession == nil {
		return refused(unrecorded)
	}
	binding := activation.Binding
	current, provider, valid := reg.CurrentProcessActivation(binding)
	if !valid || provider != "claude" {
		return refused(unrecorded)
	}
	if err := checkClaudeRegisteredProcess(current.Child, diagnostics.ClaudeRegistrationEvidenceProviderProcess); err != nil {
		return refused(err)
	}
	process, supervisor, err := localipc.Process(current.Child.PID)
	if err != nil {
		return refused(err)
	}
	_, hostPID, err := localipc.Process(supervisor)
	if err != nil {
		return refused(err)
	}
	if err := checkClaudeRegisteredProcess(current.HostProcess, diagnostics.ClaudeRegistrationEvidenceHostProcess); err != nil {
		return refused(err)
	}
	hostProcess, _, err := localipc.Process(hostPID)
	if err != nil {
		return refused(err)
	}
	if process != current.Child || hostProcess != current.HostProcess {
		return refused(claudeRegistrationGone(diagnostics.ClaudeRegistrationEvidenceHostProcess))
	}
	socket := processClaudeHostSocket(registryPath, pane.Metadata.UID, binding.Generation)
	identity, err := localipc.InspectOwnedSocket(socket)
	if err := checkClaudeRegisteredSocket(socket, true, err, diagnostics.ClaudeRegistrationEvidenceHostSocket); err != nil {
		return refused(err)
	}
	proof := claudeProcessProof{Binding: processSchemaBinding(binding), Process: process, Session: pane.Status.ProcessSession.SessionID, Socket: socket, HostProcess: hostProcess, HostSocket: identity, by: by}
	_, err = lookupClaudeProcessRegistration(proof)
	return proof, err
}

func lookupClaudeProcessRegistration(proof claudeProcessProof) (*coremetadata.ClaudeRegistration, error) {
	result, err := exchangeClaudeProcessHost(proof, claudeProcessCheck{Binding: proof.Binding, Session: proof.Session, Lookup: true})
	if err != nil {
		return nil, err
	}
	if result.Registration == nil || !result.Registration.Ready {
		return nil, claudeRegistrationGone(diagnostics.ClaudeRegistrationEvidenceHostRegistration)
	}
	return result.Registration, nil
}

func processClaudeRouteResolver(registryPath string, proof claudeProcessProof) func(coremetadata.Registry, string) (coremetadata.AgentRouteRef, string) {
	judge := processClaudeRouteJudge(registryPath, proof)
	return func(reg coremetadata.Registry, agentUID string) (coremetadata.AgentRouteRef, string) {
		route, reason, _ := judge(reg, agentUID)
		return route, reason
	}
}

// processClaudeRouteJudge is processClaudeRouteResolver that also returns the
// error of a host lookup that failed, which tells a refusal that judged the
// route from one that could not.
func processClaudeRouteJudge(registryPath string, proof claudeProcessProof) func(coremetadata.Registry, string) (coremetadata.AgentRouteRef, string, error) {
	return func(reg coremetadata.Registry, agentUID string) (coremetadata.AgentRouteRef, string, error) {
		current := proof
		if agentUID != proof.Binding.Agent {
			return judgeClaudePeerRoute(registryPath, reg, agentUID)
		}
		registration, err := lookupClaudeProcessRegistration(current)
		if err != nil {
			return coremetadata.AgentRouteRef{}, "process Claude authority is unavailable", err
		}
		evidence := coremetadata.ClaudeProcessRouteEvidence{HostInstance: current.Binding.Host, PaneUID: current.Binding.Pane, Generation: current.Binding.Generation, SessionID: current.Session, Process: current.Process, HostProcess: current.HostProcess, Registration: *registration}
		var failed error
		route, reason := coremetadata.ResolveProcessClaudeRoute(reg, agentUID, evidence, func(e coremetadata.ClaudeProcessRouteEvidence) bool {
			live, err := lookupClaudeProcessRegistration(current)
			failed = err
			return err == nil && *live == e.Registration
		})
		return route, reason, failed
	}
}

// This history belongs to one admitted registration, never to a durable record.
type claudeRegisteredHelper struct {
	Hook, Lease coremetadata.ProcessIdentity
	Generation  string
	Binding     processhost.Binding
}

func (s *claudeProcessService) commitRegisteredHelper(claim claudeProcessRegistration, next *coremetadata.ClaudeRegistration, generation string) bool {
	if next == nil {
		s.registeredHelper = nil
		return true
	}
	history := claudeRegisteredHelper{Hook: claim.Hook, Lease: next.Authority.LeaseProcess, Generation: generation, Binding: s.binding}
	if s.registration != nil && s.registrationGeneration == generation {
		return s.registeredHelper != nil && *s.registeredHelper == history
	}
	s.registeredHelper = &history
	return true
}

// A rejected parent transition is not authority. Only an already registered
// read-only helper can request one independent, fully verified kernel snapshot.
func (s *claudeProcessService) recheckRegisteredHelper(request claudeProcessCheck, failure error, peer func() (coremetadata.ProcessIdentity, int, error), read func(int) (coremetadata.ProcessIdentity, int, error)) (coremetadata.ProcessIdentity, int, error) {
	refused := func() (coremetadata.ProcessIdentity, int, error) { return coremetadata.ProcessIdentity{}, 0, failure }
	witness, ok := localipc.ProcessParentTransition(failure)
	operation, valid := claudeProcessOperation(request)
	history, registration := s.registeredHelper, s.registration
	if !ok || !valid || (operation != "check" && operation != "lookup") || history == nil || registration == nil || !registration.Ready || !registration.Authority.Valid() || registration.Authority.Process != s.ownedProcess || request.Binding != s.binding || request.Session != registration.Authority.SessionID || history.Binding != s.binding || history.Generation != s.registrationGeneration || history.Generation != registration.Authority.RegistrationGeneration || history.Lease != registration.Authority.LeaseProcess || witness.Process != history.Lease || witness.OldParent != history.Hook.PID || !history.Hook.Valid() {
		return refused()
	}
	if _, _, err := read(history.Hook.PID); !errors.Is(err, localipc.ErrProcessAbsent) {
		return refused()
	}
	actual, parent, err := peer()
	if err != nil || actual != history.Lease || parent != witness.NewParent {
		return refused()
	}
	if !s.registeredHelperChain(parent, read) {
		return refused()
	}
	proof := claudeProcessProof{Binding: s.binding, Process: s.ownedProcess, HostProcess: s.ownedHostProcess}
	if !currentClaudeProcessRegistrationOwner(s.registryPath, proof) {
		return refused()
	}
	return actual, parent, nil
}

func (s *claudeProcessService) registeredHelperChain(parent int, read func(int) (coremetadata.ProcessIdentity, int, error)) bool {
	child, supervisorPID, err := read(s.ownedProcess.PID)
	if err != nil || child != s.ownedProcess || supervisorPID != parent {
		return false
	}
	supervisor, hostPID, err := read(parent)
	if err != nil || !supervisor.Valid() || supervisor.OwnerUID != child.OwnerUID || hostPID != s.ownedHostProcess.PID {
		return false
	}
	host, _, err := read(hostPID)
	if err != nil || host != s.ownedHostProcess || host.OwnerUID != child.OwnerUID {
		return false
	}
	currentChild, currentParent, err := read(child.PID)
	if err != nil || currentChild != child || currentParent != parent {
		return false
	}
	currentSupervisor, currentHost, err := read(parent)
	if err != nil || currentSupervisor != supervisor || currentHost != hostPID {
		return false
	}
	currentOwner, _, err := read(hostPID)
	return err == nil && currentOwner == host
}
