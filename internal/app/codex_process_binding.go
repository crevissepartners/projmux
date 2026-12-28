package app

import (
	"context"
	"errors"
	"fmt"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

func processCodexHostSocket(registryPath, pane, generation string) string {
	return runtimeservice.CodexHostSocket(registryPath, pane, generation)
}

const internalCodexProcessBindingEnv = "PMX_INTERNAL_CODEX_PROCESS_BINDING"
const internalCodexProcessHostEnv = "PMX_INTERNAL_CODEX_PROCESS_HOST"

// Only the owned host may issue this non-durable endpoint proof. No broker
// epoch, Registry schema field or public route is allocated here.
type codexProcessEndpoint struct {
	stopRecorder   *processOwnerStopRecorder
	binding        processhost.Binding
	evidence       coremetadata.CodexProcessRouteEvidence
	socket         string
	socketIdentity localipc.SocketIdentity
	handle         *processhost.CodexHandle
	registryPath   string
	ownerMode      string
	listener       *localipc.Listener
	once           sync.Once
	closeLease     func(context.Context) error
	closeErr       error
	messages       atomic.Pointer[codexProcessMessages]
	peerSource     *codexPeerSource
}

func (e *codexProcessEndpoint) close(ctx context.Context) error {
	e.once.Do(func() {
		processQuestionCallbacks.Delete(e.binding)
		if e.closeErr = e.peerSource.close(ctx); e.closeErr == nil {
			e.closeErr = e.closeLease(ctx)
		} else {
			// Stop accepting retired main-host requests while preserving the
			// lease and any replacement inode for explicit incomplete cleanup.
			_ = e.listener.Unix.Close()
		}
	})
	return e.closeErr
}
func (e *codexProcessEndpoint) authority() processhost.Authority {
	return processhost.Authority{Binding: e.binding, Session: e.evidence.ThreadID, Connection: e.evidence.Connection}
}

// goingToSleep reports that this generation is stopping for sleep, when nothing
// can be sent to it and it asks nothing.
func (e *codexProcessEndpoint) goingToSleep(ctx context.Context) error {
	if err := e.handle.ValidateAuthority(ctx, e.authority()); errors.Is(err, processhost.ErrClaudeGoingToSleep) {
		return err
	}
	return nil
}

func (e *codexProcessEndpoint) current(ctx context.Context, evidence coremetadata.CodexProcessRouteEvidence) bool {
	return e.state(ctx, evidence) == nil
}

// state is current with its reason: processhost.Unjudged tells a check that
// could not be made from a proof.
func (e *codexProcessEndpoint) state(ctx context.Context, evidence coremetadata.CodexProcessRouteEvidence) error {
	if evidence != e.evidence {
		return processhost.ErrStale
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := e.handle.ValidateAuthority(ctx, e.authority()); err != nil {
		return err
	}
	snap, err := e.handle.Observe(e.binding)
	if err != nil {
		return err
	}
	if snap.PID != e.evidence.Process.PID || (processhost.Authority{Binding: snap.Binding, Session: snap.Session, Connection: snap.Connection}) != e.authority() || snap.State != "ready" || snap.Connection != e.binding.Operation {
		return processhost.ErrStale
	}
	child, parent, err := codexChildProcess(snap.PID)
	if err != nil {
		return processReadRefusal(err)
	}
	if child != e.evidence.Process || parent != snap.SupervisorPID {
		return processhost.ErrStale
	}
	_, hostPID, err := localipc.Process(parent)
	if err != nil {
		return processReadRefusal(err)
	}
	if hostPID != e.evidence.HostProcess.PID {
		return processhost.ErrStale
	}
	return checkProcessIdentity(e.evidence.HostProcess)
}

// codexChildProcess reads the provider's process for a route check. Tests
// replace it.
var codexChildProcess = localipc.Process

// processReadRefusal reads a failed process lookup: only an absent process is a
// proof.
func processReadRefusal(err error) error {
	if errors.Is(err, localipc.ErrProcessAbsent) {
		return processhost.ErrStale
	}
	return fmt.Errorf("%w: %w", processhost.ErrNotJudged, err)
}

// checkProcessIdentity reads whether want is still the process at its pid.
func checkProcessIdentity(want coremetadata.ProcessIdentity) error {
	actual, _, err := localipc.Process(want.PID)
	if err != nil {
		return processReadRefusal(err)
	}
	if actual != want {
		return processhost.ErrStale
	}
	return nil
}

func (e *codexProcessEndpoint) route(ctx context.Context) (coremetadata.AgentRouteRef, error) {
	reg, err := intmetadata.NewStore(e.registryPath).LoadDegradedReadOnlyReused()
	if err != nil {
		return coremetadata.AgentRouteRef{}, err
	}
	var failed error
	route, reason := coremetadata.ResolveProcessCodexRoute(reg, e.binding.Agent, e.evidence, func(proof coremetadata.CodexProcessRouteEvidence) bool {
		failed = e.state(ctx, proof)
		return failed == nil
	})
	if reason != "" {
		if processhost.Unjudged(failed) {
			return coremetadata.AgentRouteRef{}, processhost.ErrNotJudged
		}
		return coremetadata.AgentRouteRef{}, processhost.ErrStale
	}
	a, _ := reg.Agent(e.binding.Agent)
	w, _ := reg.Window(a.Metadata.OwnerUID())
	p, _ := reg.Pane(e.binding.Pane)
	if a.Metadata.OwnerUID() != e.binding.Window || w.Metadata.OwnerUID() != e.binding.Project || p.Status.Activation.OperationID != e.binding.Operation {
		return coremetadata.AgentRouteRef{}, processhost.ErrStale
	}
	return route, nil
}

func processCodexLaunchEnv(launch processhost.Launch, socket string) []string {
	env := processProviderLaunchEnv(launch, internalCodexProcessBindingEnv, internalCodexProcessHostEnv, socket)
	return env
}

// startProcessCodex commits only the dedicated child's typed thread binding.
// Thread initialization does not acknowledge an absent user turn. Hooks never
// supply process ownership, session identity or readiness.
func startProcessCodex(ctx context.Context, host *processhost.Host, launch processhost.Launch, config processhost.CodexConfig, registryPath string, resume *processhost.SessionRecord) (*codexProcessEndpoint, error) {
	return startProcessCodexConversation(ctx, host, launch, config, registryPath, resume, nil)
}

func startProcessCodexTransfer(ctx context.Context, host *processhost.Host, launch processhost.Launch, config processhost.CodexConfig, registryPath string, transfer processhost.CodexTransfer) (*codexProcessEndpoint, error) {
	return startProcessCodexConversation(ctx, host, launch, config, registryPath, nil, &transfer)
}

func startProcessCodexConversation(ctx context.Context, host *processhost.Host, launch processhost.Launch, config processhost.CodexConfig, registryPath string, resume *processhost.SessionRecord, transfer *processhost.CodexTransfer) (*codexProcessEndpoint, error) {
	if (resume != nil && transfer != nil) || host == nil || launch.Command.Env == nil || exactActivationRegistryPath(registryPath) != nil {
		return nil, errors.New("invalid process activation registry")
	}
	socket := processCodexHostSocket(registryPath, launch.Binding.Pane, launch.Binding.Generation)
	listener, closeLease, err := listenProcessHost(socket)
	if err != nil {
		return nil, err
	}
	endpoint := &codexProcessEndpoint{binding: launch.Binding, ownerMode: processOwnerMode(ctx), stopRecorder: processStopRecorder(ctx), socket: socket, listener: listener, closeLease: closeLease, registryPath: registryPath}
	endpoint.peerSource, err = newCodexPeerSource(processCodexPeerSourceSocket(registryPath, launch.Binding.Pane, launch.Binding.Generation))
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), localipc.Deadline)
		defer cancel()
		return nil, errors.Join(err, closeLease(cleanup))
	}
	launch.Command.Env = processCodexLaunchEnv(launch, socket)
	config.GoalNotice = processCodexGoalNotice(registryPath, launch.Binding)
	config.SubagentRefused = processCodexSubagentRefused(registryPath, launch.Binding)
	launch.Completion = &processhost.Completion{Cleanup: endpoint.close}
	if transfer != nil {
		endpoint.handle, err = host.TransferCodex(ctx, launch, config, *transfer)
	} else if resume != nil {
		endpoint.handle, err = host.ResumeCodex(ctx, launch, config, *resume)
	} else {
		endpoint.handle, err = host.StartCodex(ctx, launch, config)
	}
	rollback := func() {
		cleanup, cancelCleanup := context.WithTimeout(context.WithoutCancel(ctx), localipc.Deadline)
		_ = endpoint.close(cleanup)
		cancelCleanup()
		if endpoint.handle != nil {
			endpoint.stopRecorder.record(processContextStopReason(ctx))
			_ = endpoint.handle.Stop(launch.Binding)
			wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*localipc.Deadline)
			defer cancel()
			_, _ = endpoint.handle.Wait(wait, launch.Binding)
		}
	}
	if err != nil {
		rollback()
		return endpoint, err
	}
	snap, err := endpoint.handle.Observe(launch.Binding)
	if err != nil {
		rollback()
		return endpoint, err
	}
	child, _, err := localipc.Process(snap.PID)
	if err != nil {
		rollback()
		return endpoint, err
	}
	hostProcess, _, err := localipc.Process(os.Getpid())
	if err != nil {
		rollback()
		return endpoint, err
	}
	endpoint.evidence = coremetadata.CodexProcessRouteEvidence{HostInstance: launch.Binding.Host, PaneUID: launch.Binding.Pane, Generation: launch.Binding.Generation, ThreadID: snap.Session, Connection: snap.Connection, Process: child, HostProcess: hostProcess}
	endpoint.socketIdentity, err = localipc.InspectOwnedSocket(socket)
	if err != nil {
		rollback()
		return endpoint, err
	}
	b := endpoint.binding
	activation := coremetadata.ProcessActivation{Binding: coremetadata.ProcessBinding{HostInstanceID: b.Host, ProjectUID: b.Project, WindowUID: b.Window, AgentUID: b.Agent, PaneUID: b.Pane, Generation: b.Generation, OperationID: b.Operation}, HostProcess: endpoint.evidence.HostProcess, Child: endpoint.evidence.Process}
	obs := coremetadata.AgentSessionObservation{Provider: aiModeCodex, ThreadID: snap.Session}
	negotiated, err := endpoint.handle.NegotiatedVersion(b)
	if err != nil {
		rollback()
		return endpoint, err
	}
	if negotiated != "" {
		lookup := func(key string) string {
			for _, entry := range launch.Command.Env {
				name, value, ok := strings.Cut(entry, "=")
				if ok && name == key {
					return value
				}
			}
			return ""
		}
		domain, domainErr := defaultCodexStateDomainID(lookup, func() (string, error) { return lookup("HOME"), nil })
		if domainErr != nil {
			rollback()
			return endpoint, domainErr
		}
		obs.Endpoint = &coremetadata.CodexEndpointRef{StateDomainID: domain, EndpointGenerationID: "codex-" + negotiated}
	}
	writer := processBindWriter{store: intmetadata.NewStore(registryPath)}
	err = retryProcessBinding(ctx, endpoint.handle, b, func() error {
		// Live kernel/provider checks stay outside the Registry transaction.
		if err := endpoint.state(ctx, endpoint.evidence); processhost.Unjudged(err) {
			return notJudged(err)
		} else if err != nil {
			return processhost.ErrStale
		}
		if err := writer.write(ctx, func(update processBindUpdate) error {
			return updateProcessAgentSession(registryPath, b, &obs, false, true, update, func(reg *coremetadata.Registry) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				// Public creation reserved a Pending Agent before spawning. Publish the
				// exact witnessed child before recording its ready thread on that same
				// ownership generation; neither step adopts an existing provider.
				if err := intmetadata.DefaultMutator().RecordProcessChild(reg, activation); err != nil {
					return err
				}
				return intmetadata.DefaultMutator().RecordProcessActivation(reg, activation, endpoint.evidence.ThreadID)
			})
		}); err != nil {
			return err
		}
		_, err := endpoint.route(ctx)
		if processhost.Unjudged(err) {
			return notJudged(err)
		}
		return err
	})
	// The reservation belongs to the create/resume caller. Route rollback
	// closes only this owned endpoint and child; the caller must persist actual
	// Wait before discarding its Registry reservation, or retain unknown refs.
	if err != nil {
		rollback()
		return endpoint, err
	}
	if err = endpoint.peerSource.start(ctx, endpoint); err != nil {
		rollback()
		return endpoint, err
	}
	go endpoint.serve(context.WithoutCancel(ctx))
	return endpoint, nil
}

type codexProcessExchange struct {
	Observe    *processhost.Binding `json:",omitempty"`
	Binding    processhost.Binding
	Evidence   coremetadata.CodexProcessRouteEvidence
	MessageRef string
	Questions  *processQuestionRequest
	Foreground *processForegroundRequest
	Events     *runtimeservice.ProcessEventsRequest `json:",omitempty"`
	// Idle asks an Observe to report what keeps the provider from sleeping.
	Idle bool `json:",omitempty"`
}
type codexProcessExchangeResult struct {
	Valid   bool
	Receipt *codexProcessReceipt
}

// codexHostPeer reads who asks a Codex host. Tests replace it.
var codexHostPeer = localipc.PeerProcess

func (e *codexProcessEndpoint) serve(ctx context.Context) {
	for {
		conn, err := e.listener.Unix.AcceptUnix()
		if err != nil {
			return
		}
		e.exchange(ctx, conn)
	}
}
func (e *codexProcessEndpoint) exchange(ctx context.Context, conn *net.UnixConn) {
	handedOff := false
	defer func() {
		if !handedOff {
			_ = conn.Close()
		}
	}()
	_ = conn.SetDeadline(time.Now().Add(localipc.Deadline))
	bounded, cancel := context.WithTimeout(ctx, localipc.Deadline)
	defer cancel()
	var request codexProcessExchange
	if localipc.ReadJSON(conn, &request) != nil {
		return
	}
	// Message orchestration retains its owning-host peer boundary. Foreground
	// control separately requires per-user credentials and current exact authority.
	peer, _, err := codexHostPeer(conn)
	if err != nil {
		// Who asks is not known, so nothing was done for it. Only a route check
		// and a peer message are asked again for that answer.
		if request.Foreground != nil && (request.Foreground.Action == "validate" || request.Foreground.Action == "peer-message") {
			_ = localipc.WriteJSON(conn, processForegroundResult{Stale: true, Unjudged: true})
		}
		return
	}
	switch {
	case request.Questions != nil:
		if request.Observe != nil || request.Events != nil || request.Foreground != nil || request.MessageRef != "" || request.Binding != (processhost.Binding{}) || request.Evidence != (coremetadata.CodexProcessRouteEvidence{}) {
			return
		}
		result := applyExactProcessQuestions(bounded, peer, *request.Questions, func(ctx context.Context, b processhost.Binding) error {
			if b != e.binding {
				return processhost.ErrStale
			}
			// A list of a generation going to sleep is answered empty, below.
			if request.Questions.isList() && e.goingToSleep(ctx) != nil {
				return nil
			}
			if _, err := e.route(ctx); err != nil {
				if request.Questions.isList() && e.goingToSleep(ctx) != nil {
					return nil
				}
				return err
			}
			snap, err := e.handle.Observe(b)
			if err != nil {
				return err
			}
			return currentExactQuestionSession(e.registryPath, b, snap)
		})
		_ = localipc.WriteJSON(conn, result)
	case request.Events != nil:
		e.exchangeEvents(conn, peer, request)
	case request.Observe != nil:
		if !request.Idle {
			e.exchangeObservation(ctx, conn, peer, request)
			return
		}
		// An idle report may ask the app-server, so it does not hold up the
		// other exchanges.
		handedOff = true
		go func() {
			defer conn.Close()
			e.exchangeObservation(ctx, conn, peer, request)
		}()
	case request.Foreground != nil:
		if request.MessageRef == "" {
			e.exchangeForeground(bounded, conn, peer, *request.Foreground)
		}
	case peer == e.evidence.HostProcess:
		e.exchangeRoute(bounded, conn, request)
	}
}

// exchangeObservation answers the read-only observation protocol. It carries
// no control, message, or route fields and requires the same user.
func (e *codexProcessEndpoint) exchangeObservation(ctx context.Context, conn *net.UnixConn, peer coremetadata.ProcessIdentity, request codexProcessExchange) {
	if int64(peer.OwnerUID) != int64(os.Getuid()) || request.Foreground != nil || request.MessageRef != "" || request.Binding != (processhost.Binding{}) || request.Evidence != (coremetadata.CodexProcessRouteEvidence{}) {
		return
	}
	result := processForegroundResult{Stale: true}
	binding := *request.Observe
	snap, readErr := e.handle.Observe(binding)
	reg, regErr := intmetadata.NewStore(e.registryPath).LoadDegradedReadOnlyReused()
	view := newProcessHostObservation(binding, e.evidence.HostProcess, e.evidence.Process, snap, codexForegroundActions)
	view.OwnerMode = e.ownerMode
	if readErr == nil && regErr == nil && binding == e.binding && snap.PID == e.evidence.Process.PID && processObservationMatches(reg, binding, view) {
		if request.Idle {
			view.Idle = e.idleReport(ctx, binding)
		}
		result = processForegroundResult{Accepted: true, Observation: &view}
	}
	_ = localipc.WriteJSON(conn, result)
}

// codexIdleStoreWait and codexIdleReadLimit bound the two waits of an idle
// report, the message store's lock and the reads of the app-server. Together
// they stay inside what the asking command waits, so that it hears the reason.
const (
	codexIdleStoreWait = 500 * time.Millisecond
	codexIdleReadLimit = 2 * time.Second
)

// idleReport is the owner's judgment of its own provider. The host does not see
// the message store, so the owner counts the messages still on their way, to the
// Agent and from it.
func (e *codexProcessEndpoint) idleReport(ctx context.Context, binding processhost.Binding) *processhost.IdleReport {
	held := -1
	store := messagestore.NewBoundedWaitStore(filepath.Dir(filepath.Dir(e.registryPath))).WithLockWait(codexIdleStoreWait)
	if count, err := store.KeepsAwake(binding.Agent, binding.Pane, binding.Generation, time.Now()); err == nil {
		held = count
	}
	bounded, cancel := context.WithTimeout(ctx, codexIdleReadLimit)
	defer cancel()
	report, err := e.handle.IdleReport(bounded, binding, held)
	if err != nil {
		return nil
	}
	return &report
}

// exchangeEvents answers one bounded events read with the observation of the
// snapshot taken under the same lock. Like observation it carries no control
// and requires the same user.
func (e *codexProcessEndpoint) exchangeEvents(conn *net.UnixConn, peer coremetadata.ProcessIdentity, request codexProcessExchange) {
	if int64(peer.OwnerUID) != int64(os.Getuid()) || request.Observe != nil || request.Foreground != nil || request.MessageRef != "" || request.Binding != (processhost.Binding{}) || request.Evidence != (coremetadata.CodexProcessRouteEvidence{}) {
		return
	}
	result := processForegroundResult{Stale: true}
	read := *request.Events
	events, snap, readErr := e.handle.Events(read.Binding, read.After)
	reg, regErr := intmetadata.NewStore(e.registryPath).LoadDegradedReadOnlyReused()
	view := newProcessHostObservation(read.Binding, e.evidence.HostProcess, e.evidence.Process, snap, codexForegroundActions)
	view.OwnerMode = e.ownerMode
	if readErr == nil && regErr == nil && read.Binding == e.binding && snap.PID == e.evidence.Process.PID && processObservationMatches(reg, read.Binding, view) {
		if batch, ok := fitProcessHostEvents(events, view, snap.Sequence, read.After); ok {
			result = processForegroundResult{Accepted: true, Events: &batch}
		}
	}
	_ = localipc.WriteJSON(conn, result)
}

func (e *codexProcessEndpoint) exchangeForeground(ctx context.Context, conn *net.UnixConn, peer coremetadata.ProcessIdentity, r processForegroundRequest) {
	current := func(ctx context.Context, a processhost.Authority) error {
		if a != e.authority() {
			return processhost.ErrStale
		}
		// This generation going to sleep is busy by name, not replaced. A
		// Stop still reaches its owner, before a claim does.
		stops := r.Action == "stop" || r.Action == "delete-stop"
		if err := e.goingToSleep(ctx); err != nil {
			if stops {
				return nil
			}
			return err
		}
		_, err := e.route(ctx)
		// The route is also gone when the sleep began while it was judged.
		if err != nil {
			if sleeping := e.goingToSleep(ctx); sleeping != nil {
				if stops {
					return nil
				}
				return sleeping
			}
		}
		return err
	}
	var receipt *codexProcessReceipt
	var userDelivery *processhost.UserTurnDelivery
	apply := func() error {
		if err := processForegroundSupported(codexForegroundActions, r.Action); err != nil {
			return err
		}
		switch r.Action {
		case "user-deliver", "user-steer":
			deliver := e.handle.OperatorDeliver
			if r.Action == "user-steer" {
				deliver = e.handle.OperatorSteer
			}
			value, err := deliver(ctx, r.Authority, r.Operation, r.Prompt)
			if err == nil {
				userDelivery = &value
			}
			return err
		case "validate":
			return nil
		case "message", "peer-message":
			messages := e.messages.Load()
			if messages == nil || r.MessageRef == "" {
				return processhost.ErrStale
			}
			value, err := messages.receive(ctx, e, r.MessageRef)
			if err == nil {
				receipt = &value
			}
			return err
		}
		return admitProcessDeleteStop(e.registryPath, r, func() error {
			if r.Action == "stop" || r.Action == "delete-stop" {
				e.stopRecorder.record(diagnostics.OwnerStopControl)
			}
			return applyCodexForeground(ctx, e.handle, r)
		})
	}
	result := controlCodexForeground(ctx, peer, r, current, apply)
	result.Receipt = receipt
	result.UserDelivery = userDelivery
	_ = localipc.WriteJSON(conn, result)
}

// controlCodexForeground keeps the reason of input that passed the check, then
// waited for the provider and was refused because it is going to sleep.
func controlCodexForeground(ctx context.Context, peer coremetadata.ProcessIdentity, r processForegroundRequest, current func(context.Context, processhost.Authority) error, apply func() error) processForegroundResult {
	var slept error
	result := controlProcessForeground(ctx, peer, r, current, func() error {
		err := apply()
		if errors.Is(err, processhost.ErrClaudeGoingToSleep) {
			slept = err
		}
		return err
	})
	if slept != nil {
		return processForegroundResult{Busy: true, BusyReason: processBusyReason(slept)}
	}
	return result
}

// exchangeRoute serves the owning host's route and message receipt checks.
func (e *codexProcessEndpoint) exchangeRoute(ctx context.Context, conn *net.UnixConn, request codexProcessExchange) {
	result := codexProcessExchangeResult{}
	if request.Binding == e.binding && request.Evidence == e.evidence {
		_, err := e.route(ctx)
		result.Valid = err == nil
		messages := e.messages.Load()
		if request.MessageRef != "" && messages != nil {
			receipt, receiveErr := messages.receive(ctx, e, request.MessageRef)
			if receiveErr == nil {
				// A stale owned endpoint may still settle a receipt; receive
				// revalidates both routes before any provider write.
				result.Valid = true
				result.Receipt = &receipt
			}
		}
	}
	_ = localipc.WriteJSON(conn, result)
}
func (e *codexProcessEndpoint) call(ctx context.Context, messageRef string) (codexProcessExchangeResult, error) {
	identity, err := localipc.InspectOwnedSocket(e.socket)
	if err != nil || identity != e.socketIdentity {
		return codexProcessExchangeResult{}, processhost.ErrStale
	}
	action := "peer-message"
	if messageRef == "" {
		action = "validate"
	}
	result, err := callProcessForeground(ctx, e.socket, identity, e.evidence.HostProcess, codexProcessExchange{Foreground: &processForegroundRequest{Action: action, Authority: e.authority(), MessageRef: messageRef}})
	if err != nil {
		return codexProcessExchangeResult{}, err
	}
	if result.Unsupported {
		return codexProcessExchangeResult{}, errProcessHostUnsupportedAction
	}
	if !result.Accepted {
		return codexProcessExchangeResult{}, processhost.ErrStale
	}
	return codexProcessExchangeResult{Valid: true, Receipt: result.Receipt}, nil
}

func codexProcessHookObservationOnly(env func(string) string) bool {
	return env != nil && (env(internalCodexProcessBindingEnv) != "" || env(internalCodexProcessHostEnv) != "")
}
