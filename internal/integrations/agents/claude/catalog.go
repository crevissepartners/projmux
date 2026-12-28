package claude

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

// These constants freeze the existing helper read protocol and probe bounds.
const (
	CoordinationVersion            = 5
	FrozenFrameProviderVersion     = "2.1.263"
	LeaseDialTimeout               = 200 * time.Millisecond
	LeaseReadinessReadTimeout      = 350 * time.Millisecond
	LeaseCoordinationProbeTimeout  = 300 * time.Millisecond
	CoordinationEligibilityTimeout = 200 * time.Millisecond
	// RecheckPause is the wait before a check that decided nothing is made the
	// one more time it gets.
	RecheckPause = 100 * time.Millisecond

	// The byte a readiness helper answers with. An older asker reads any byte
	// but LeaseReady as not ready, as it reads a close without one.
	LeaseReady    = 1
	LeaseUnjudged = 2
)

// RegistrationLease and CoordinationEligible only read Projmux's local helper.
// Neither opens a provider inbox nor submits any provider operation.
func RegistrationLease(path string, route coremetadata.AgentRouteRef) bool {
	return ClassifyRegistrationLease(path, route) == ProbeReady
}
func CoordinationEligible(path string, route coremetadata.AgentRouteRef) bool {
	return ClassifyCoordinationEligibility(path, route) == ProbeReady
}

// CoordinationRequest and CoordinationResponse define the helper wire schema.
// App-owned payload types stay parameters; read probes decode unused payloads as JSON.

type CoordinationRequest[Observation, Envelope, Qualification, ToolInput, ReplyEnvelope any] struct {
	Observation      *Observation       `json:"observation,omitempty"`
	Version          int                `json:"version"`
	Operation        string             `json:"operation"`
	Target           CoordinationTarget `json:"target"`
	SessionID        string             `json:"sessionId,omitempty"`
	Envelope         *Envelope          `json:"envelope,omitempty"`
	MessageRef       string             `json:"messageRef,omitempty"`
	AssistantMessage string             `json:"assistantMessage,omitempty"`
	ReplyEnvelope    *ReplyEnvelope     `json:"replyEnvelope,omitempty"`
	StopHookActive   bool               `json:"stopHookActive,omitempty"`
	Qualification    *Qualification     `json:"qualification,omitempty"`
	QualificationRef string             `json:"qualificationRef,omitempty"`
	ToolInput        *ToolInput         `json:"toolInput,omitempty"`
	ToolMarker       string             `json:"toolMarker,omitempty"`
	ExplicitOptIn    bool               `json:"explicitOptIn,omitempty"`
}

type CoordinationResponse[ToolEvidence, Qualification, ToolResult, Delivery, ReplyDelivery any] struct {
	ToolEvidence     []ToolEvidence `json:"toolEvidence,omitempty"`
	ProfileEvidence  *Qualification `json:"profileEvidence,omitempty"`
	Version          int            `json:"version"`
	Kind             string         `json:"kind"`
	Delivery         Delivery       `json:"delivery,omitzero"`
	ReplyRef         string         `json:"replyRef,omitempty"`
	ReplyCreated     bool           `json:"replyCreated,omitempty"`
	ReplyDelivery    *ReplyDelivery `json:"replyDelivery,omitempty"`
	Reason           string         `json:"reason,omitempty"`
	QualificationRef string         `json:"qualificationRef,omitempty"`
	ProviderVersion  string         `json:"providerVersion,omitempty"`
	Ambiguous        bool           `json:"ambiguous,omitempty"`
	ToolResult       *ToolResult    `json:"toolResult,omitempty"`
	AutoResend       bool           `json:"autoResend"`
	// Unjudged marks a refusal the helper answered because it could not judge
	// now, not because the registration ended. Nothing was written for it. The
	// kind and reason stay what they were, so an older asker reads the refusal
	// it always read.
	Unjudged bool `json:"unjudged,omitempty"`
}

type SocketIdentity struct {
	Device uint64
	Inode  uint64
	Owner  uint32
	Mode   os.FileMode
}

func InspectSocket(path string) (SocketIdentity, error) {
	refused := errors.New("claude socket is unavailable")
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return SocketIdentity{}, refused
	}
	var first SocketIdentity
	for current := path; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil || (info.Mode()&os.ModeSymlink != 0 && !trustedDarwinTempAlias(current)) {
			return SocketIdentity{}, refused
		}
		if current == path {
			stat, ok := info.Sys().(*syscall.Stat_t)
			if !ok || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o600 || int64(stat.Uid) != int64(os.Getuid()) {
				return SocketIdentity{}, refused
			}
			first = SocketIdentity{Device: uint64(stat.Dev), Inode: stat.Ino, Owner: stat.Uid, Mode: info.Mode()}
		}
		if current == filepath.Dir(current) {
			break
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return SocketIdentity{}, refused
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o600 || int64(stat.Uid) != int64(os.Getuid()) {
		return SocketIdentity{}, refused
	}
	last := SocketIdentity{Device: uint64(stat.Dev), Inode: stat.Ino, Owner: stat.Uid, Mode: info.Mode()}
	if last != first {
		return SocketIdentity{}, refused
	}
	return last, nil
}

func trustedDarwinTempAlias(path string) bool {
	if runtime.GOOS != "darwin" || (path != "/tmp" && path != "/var") {
		return false
	}
	target, err := os.Readlink(path)
	return err == nil && (target == "/private"+path || target == "private"+path)
}

// This is Projmux's own private readiness socket, never the provider address.
// It can be derived from nonsecret exact registration identity without storing
// either socket path in Registry or printing it in a capability projection.
func ActivationLeaseDir(registryPath, paneUID, generation string) string {
	digest := sha256.Sum256([]byte(registryPath + "\x00" + paneUID + "\x00" + generation))
	// Both supported operating systems provide /tmp. A fixed short root avoids
	// Darwin's long per-user TMPDIR exceeding sun_path and makes the creator,
	// hook, supervisor, and read-only client independent of inherited TMPDIR.
	return filepath.Join("/tmp", "pmx-ce-"+hex.EncodeToString(digest[:16]))
}

func LeaseSocket(registryPath, paneUID, generation, registrationGeneration string) string {
	digest := sha256.Sum256([]byte(registrationGeneration))
	return filepath.Join(ActivationLeaseDir(registryPath, paneUID, generation), hex.EncodeToString(digest[:16])+".sock")
}

type CoordinationTarget struct {
	AgentUID   string                          `json:"agentUID"`
	PaneUID    string                          `json:"paneUID"`
	Generation string                          `json:"generation"`
	Provider   string                          `json:"provider"`
	Authority  coremetadata.ClaudeAuthorityRef `json:"authority"`
}

func TargetForRoute(route coremetadata.AgentRouteRef) (CoordinationTarget, bool) {
	authority, ok := route.Authority().(coremetadata.ClaudeAuthorityRef)
	if !ok || !authority.Valid() || !route.Same(route) {
		return CoordinationTarget{}, false
	}
	return CoordinationTarget{AgentUID: route.AgentUID, PaneUID: route.PaneUID, Generation: route.Generation,
		Provider: "claude", Authority: authority}, true
}

// CoordinationSocket is derived only from the exact stable activation
// and its typed Claude authority. Names, tmux runtime IDs, provider titles,
// vendor locators, and tokens never enter this address.
func CoordinationSocket(registryPath string, target CoordinationTarget) string {
	identity, _ := json.Marshal(target)
	digest := sha256.Sum256(identity)
	return ActivationLeaseDir(registryPath, target.PaneUID, target.Generation) + "/coord-" + hex.EncodeToString(digest[:12]) + ".sock"
}

func CallCoordination[O, E, Q, I, B, T, R, D, RD any](ctx context.Context, registryPath string, route coremetadata.AgentRouteRef, request CoordinationRequest[O, E, Q, I, B]) (CoordinationResponse[T, Q, R, D, RD], error) {
	target, ok := TargetForRoute(route)
	if !ok || request.Target != target {
		return CoordinationResponse[T, Q, R, D, RD]{}, errors.New("claude coordination route is stale")
	}
	path := CoordinationSocket(registryPath, target)
	dialer := net.Dialer{Timeout: localipc.DialTimeout}
	connection, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return CoordinationResponse[T, Q, R, D, RD]{}, CoordinationCallError{TimedOut: coordinationTimedOut(err)}
	}
	defer connection.Close()
	stopCancellation := context.AfterFunc(ctx, func() { _ = connection.Close() })
	defer stopCancellation()
	unixConnection, ok := connection.(*net.UnixConn)
	if !ok {
		return CoordinationResponse[T, Q, R, D, RD]{}, CoordinationCallError{}
	}
	peer, _, err := localipc.PeerProcess(unixConnection)
	if err != nil || peer != target.Authority.LeaseProcess {
		return CoordinationResponse[T, Q, R, D, RD]{}, CoordinationCallError{}
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	if err := localipc.WriteJSON(connection, request); err != nil {
		return CoordinationResponse[T, Q, R, D, RD]{}, CoordinationCallError{PossiblyDispatched: true, TimedOut: coordinationTimedOut(err)}
	}
	_ = unixConnection.CloseWrite()
	var response CoordinationResponse[T, Q, R, D, RD]
	if err := localipc.ReadJSON(connection, &response); err != nil || response.Version != CoordinationVersion {
		return CoordinationResponse[T, Q, R, D, RD]{}, CoordinationCallError{PossiblyDispatched: true, TimedOut: coordinationTimedOut(err)}
	}
	return response, nil
}

type ProbeOutcome uint8

const (
	ProbeReady ProbeOutcome = iota
	// ProbeStale: identity, socket, or peer checks failed, nothing listened,
	// the helper closed without answering, or it answered not current.
	ProbeStale
	// ProbeUnanswered: a live helper did not answer within a client bound, or
	// answered that it could not judge its registration now. It proves nothing.
	ProbeUnanswered
	// ProbeUnqualified: the helper answered that coordination is not qualified.
	ProbeUnqualified
)

// claudeProbeWaitOutcome classifies a failed bounded wait: only an expired bound
// is unanswered; EOF, refusal, and every other error are stale.
func claudeProbeWaitOutcome(err error) ProbeOutcome {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return ProbeUnanswered
	}
	return ProbeStale
}

// LeaseStep names the step of a registration lease probe that decided a
// failed outcome. It is a closed diagnostic name, never error text, and is
// empty when the probe succeeded.
type LeaseStep string

const (
	LeaseStepNone                 LeaseStep = ""
	LeaseStepAuthority            LeaseStep = "authority"
	LeaseStepProcess              LeaseStep = "process"
	LeaseStepSocket               LeaseStep = "socket"
	LeaseStepDial                 LeaseStep = "dial"
	LeaseStepPeer                 LeaseStep = "peer"
	LeaseStepPeerClosed           LeaseStep = "peer-closed"
	LeaseStepReadiness            LeaseStep = "readiness"
	LeaseStepNotReady             LeaseStep = "not-ready"
	LeaseStepTarget               LeaseStep = "target"
	LeaseStepCoordination         LeaseStep = "coordination"
	LeaseStepCoordinationNotReady LeaseStep = "coordination-not-ready"
)

func ClassifyRegistrationLease(registryPath string, route coremetadata.AgentRouteRef) ProbeOutcome {
	outcome, _ := ClassifyRegistrationLeaseStep(registryPath, route)
	return outcome
}

// askTwice asks once more when the first answer decided nothing. Every other
// outcome is final at once. The probes write nothing, so asking again is safe.
func askTwice(ask func() (ProbeOutcome, LeaseStep)) (ProbeOutcome, LeaseStep) {
	outcome, step := ask()
	if outcome != ProbeUnanswered {
		return outcome, step
	}
	time.Sleep(RecheckPause)
	return ask()
}

// ClassifyRegistrationLeaseStep is ClassifyRegistrationLease that also names
// the step which decided a failed outcome. An unanswered probe is made once
// more, every check included, so a peer that ended meanwhile is still stale.
func ClassifyRegistrationLeaseStep(registryPath string, route coremetadata.AgentRouteRef) (ProbeOutcome, LeaseStep) {
	return askTwice(func() (ProbeOutcome, LeaseStep) { return probeRegistrationLease(registryPath, route) })
}

func probeRegistrationLease(registryPath string, route coremetadata.AgentRouteRef) (ProbeOutcome, LeaseStep) {
	authority, ok := route.Authority().(coremetadata.ClaudeAuthorityRef)
	if !ok || !authority.Valid() {
		return ProbeStale, LeaseStepAuthority
	}
	for _, expected := range []coremetadata.ProcessIdentity{authority.Process, authority.LeaseProcess} {
		actual, _, err := Process(expected.PID)
		if err != nil || actual != expected {
			return ProbeStale, LeaseStepProcess
		}
	}
	path := LeaseSocket(registryPath, route.PaneUID, route.Generation, authority.RegistrationGeneration)
	if _, err := InspectSocket(path); err != nil {
		return ProbeStale, LeaseStepSocket
	}
	// Dial only Projmux's readiness helper. Never connect to the provider inbox;
	// its secret path exists only in serveClaudeRegistration's private memory.
	connection, outcome, step := DialLeaseHelper(path, authority.LeaseProcess, PeerProcess)
	if outcome != ProbeReady {
		return outcome, step
	}
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(LeaseReadinessReadTimeout))
	var ready [1]byte
	if _, err := io.ReadFull(connection, ready[:]); err != nil {
		return claudeProbeWaitOutcome(err), LeaseStepReadiness
	}
	if ready[0] == LeaseUnjudged {
		return ProbeUnanswered, LeaseStepReadiness
	}
	if ready[0] != LeaseReady {
		return ProbeStale, LeaseStepNotReady
	}
	target, ok := TargetForRoute(route)
	if !ok {
		return ProbeStale, LeaseStepTarget
	}
	ctx, cancel := context.WithTimeout(context.Background(), LeaseCoordinationProbeTimeout)
	defer cancel()
	response, err := CallCoordination[json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage](ctx, registryPath, route, CoordinationRequest[json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage]{
		Version: CoordinationVersion, Operation: "probe", Target: target,
	})
	if err != nil {
		return CoordinationCallOutcome(ctx, err), LeaseStepCoordination
	}
	if response.Unjudged {
		return ProbeUnanswered, LeaseStepCoordination
	}
	if response.Kind != "ready" {
		return ProbeStale, LeaseStepCoordinationNotReady
	}
	return ProbeReady, LeaseStepNone
}

// DialLeaseHelper connects to the readiness helper at path and returns the
// connection only when lookup names its peer as exactly helper. On ProbeReady
// the caller owns the connection. Production passes PeerProcess as lookup.
//
// The helper keeps an answered connection open until the asker closes it, for a
// bounded time and number, because Darwin names no peer once the other end has
// closed. A helper that ran out of either, or one from before it did so, can
// still be gone before the lookup. Only that case dials again, at most
// leaseDialAttempts times inside the one LeaseDialTimeout; the new connection
// has to pass the same comparison.
func DialLeaseHelper(path string, helper coremetadata.ProcessIdentity, lookup func(*net.UnixConn) (coremetadata.ProcessIdentity, error)) (net.Conn, ProbeOutcome, LeaseStep) {
	dialer := net.Dialer{Deadline: time.Now().Add(LeaseDialTimeout)}
	for attempt := 1; ; attempt++ {
		connection, err := dialer.Dial("unix", path)
		if err != nil {
			return nil, claudeProbeWaitOutcome(err), LeaseStepDial
		}
		unixConnection, ok := connection.(*net.UnixConn)
		if !ok {
			_ = connection.Close()
			return nil, ProbeStale, LeaseStepPeer
		}
		peer, err := lookup(unixConnection)
		if err == nil && peer == helper {
			return connection, ProbeReady, LeaseStepNone
		}
		_ = connection.Close()
		if !errors.Is(err, localipc.ErrPeerClosed) {
			return nil, ProbeStale, LeaseStepPeer
		}
		if attempt == leaseDialAttempts {
			return nil, ProbeStale, LeaseStepPeerClosed
		}
	}
}

// leaseDialAttempts bounds the dials of one lease probe.
const leaseDialAttempts = 3

// CoordinationCallOutcome classifies a failed CallCoordination: only a bound
// that ran out is unanswered. The connection carries the context deadline, so
// its read can report the timeout before ctx.Err does; the error says so
// itself. A caller's own cancel stays stale.
func CoordinationCallOutcome(ctx context.Context, err error) ProbeOutcome {
	var call CoordinationCallError
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return ProbeStale
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.As(err, &call) && call.TimedOut:
		return ProbeUnanswered
	}
	return ProbeStale
}

// coordinationTimedOut reports that a dial, write or read ran out of time.
func coordinationTimedOut(err error) bool {
	return errors.Is(err, localipc.ErrFrameReadDeadline) || claudeProbeWaitOutcome(err) == ProbeUnanswered
}

func ClassifyCoordinationEligibility(registryPath string, route coremetadata.AgentRouteRef) ProbeOutcome {
	if lease := ClassifyRegistrationLease(registryPath, route); lease != ProbeReady {
		return lease
	}
	target, ok := TargetForRoute(route)
	if !ok {
		return ProbeStale
	}
	outcome, _ := askTwice(func() (ProbeOutcome, LeaseStep) {
		return probeCoordinationEligibility(registryPath, route, target), LeaseStepCoordination
	})
	return outcome
}

func probeCoordinationEligibility(registryPath string, route coremetadata.AgentRouteRef, target CoordinationTarget) ProbeOutcome {
	ctx, cancel := context.WithTimeout(context.Background(), CoordinationEligibilityTimeout)
	defer cancel()
	response, err := CallCoordination[json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage](ctx, registryPath, route, CoordinationRequest[json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage]{
		Version: CoordinationVersion, Operation: "eligibility", Target: target,
	})
	if err != nil {
		return CoordinationCallOutcome(ctx, err)
	}
	if response.Unjudged {
		return ProbeUnanswered
	}
	if response.Kind == "stale" {
		return ProbeStale
	}
	if response.Kind == "qualified" && response.ProviderVersion == FrozenFrameProviderVersion &&
		response.Reason == "exact-public-init-and-explicit-reply" && !response.AutoResend && !response.Ambiguous {
		return ProbeReady
	}
	return ProbeUnqualified
}

type CoordinationCallError struct {
	PossiblyDispatched bool
	// TimedOut reports that the dial, the write or the read ran out of time.
	TimedOut bool
}

func (CoordinationCallError) Error() string { return "claude coordination call failed" }
func (t CoordinationTarget) Matches(route coremetadata.AgentRouteRef) bool {
	expected, ok := TargetForRoute(route)
	return ok && t == expected
}
