package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/claudesettings"
)

// Exec replaces the hook shell: the registration process's direct parent must
// be the exact activation-exec process after it exec'd Claude. An unmanaged
// nested Claude may inherit the private activation environment, but cannot pass
// this producer check for its own SessionStart.
const claudeRegistrationHookCommand = claudesettings.RegistrationHookCommand

// claudeEndpointPollInterval is the helper accept loop's idle cadence only. It
// never bounds how long a readiness answer may take; see
// claudeEndpointReadinessWriteDeadline and the client bounds below.
const claudeEndpointPollInterval = 100 * time.Millisecond

// claudeEndpointReadinessWriteDeadline bounds only the one-byte readiness write,
// armed after current() has been evaluated. Under load current() (socket and
// process identity checks plus a Registry read) took longer than the 100ms poll
// interval that used to be armed before it, so the write missed its deadline and
// the helper closed the connection unanswered: a live peer then read EOF and was
// refused as "lease is stale". One byte never fills a socket buffer, so this
// bound only guards the single accept loop against being preempted between
// arming it and writing; the readiness budget is the client's read bound.
const claudeEndpointReadinessWriteDeadline = time.Second

// Client bounds for one Claude lease probe (dial, readiness byte, coordination
// probe) and one coordination eligibility call. Each bound is the larger of the
// previous 200ms and max + (max - p90) of that step, measured under a CPU hog of
// 3x nproc (loadavg 33-59) against live helpers. The readiness read is measured
// only against helpers that answer after current(), because the old 100ms helper
// cap hid every slower answer; the other steps were never capped by the helper:
//
//	dial               p90   3.8ms  max  24.5ms  -> 45ms  -> stays 200ms
//	readiness read     p90  54.4ms  max 197.5ms  -> 341ms -> 350ms (1.8x max)
//	coordination probe p90  63.5ms  max 179.9ms  -> 296ms -> 300ms (1.7x max)
//	eligibility        p90  60.3ms  max 123.3ms  -> 186ms -> stays 200ms
//
// Cost: identity and socket checks run before every bound, so a dead peer is
// refused without waiting. A live helper that never answers is refused after
// dial + readiness read (550ms). One ResolveTarget on a slow but healthy peer can
// wait up to lease + lease + eligibility (1,900ms, was 1,400ms). This is a margin
// over the measured distribution, not a proof for heavier load.
const (
	claudeLeaseDialTimeout               = claudeadapter.LeaseDialTimeout
	claudeLeaseReadinessReadTimeout      = claudeadapter.LeaseReadinessReadTimeout
	claudeLeaseCoordinationProbeTimeout  = claudeadapter.LeaseCoordinationProbeTimeout
	claudeCoordinationEligibilityTimeout = claudeadapter.CoordinationEligibilityTimeout
)

// claudeEndpointIdleRegistryFloor bounds helper exit under a stat identity collision to <=2s including the 100ms tick granularity.
const claudeEndpointIdleRegistryFloor = 1800 * time.Millisecond

// claudeEndpointBootstrap travels only over an anonymous pipe from the exact
// SessionStart hook to its detached helper. Never log or persist this value.
type claudeEndpointBootstrap struct {
	RegistryPath string
	AgentUID     string
	PaneUID      string
	Generation   string
	Registration coremetadata.ClaudeRegistration
	// PriorRegistrationGeneration is the registrationGeneration the hook saw
	// on the pane when it built this bootstrap. The helper's claim is a CAS on
	// it, so a helper whose hook looked before a newer SessionStart claimed
	// cannot overwrite that newer registration.
	PriorRegistrationGeneration string
	HookProcess                 coremetadata.ProcessIdentity
	Socket                      string
	Token                       string
	ReplyTool                   *claudeReplyToolPolicy
	ProcessProof                *claudeProcessProof
}

func (claudeEndpointBootstrap) String() string   { return "[private Claude registration]" }
func (claudeEndpointBootstrap) GoString() string { return "[private Claude registration]" }

func prepareClaudeActivationProcess(spec superviseSpec) (bool, error) {
	store := resourceStoreAtPath(spec.RegistryPath)
	claudeRegistration := false
	_, _, err := store.updateConvergent(func(reg *coremetadata.Registry) error {
		agent, ok := reg.Agent(spec.AgentUID)
		if !ok || agent.Spec.Provider != aiModeClaude {
			return nil
		}
		claudeRegistration = true
		process, _, err := claudeadapter.Process(os.Getpid())
		if err != nil {
			return errors.New("claude process identity unavailable")
		}
		return intmetadata.DefaultMutator().RecordClaudeProcess(reg, spec.PaneUID, spec.AgentUID, spec.Generation, process)
	})
	return claudeRegistration, err
}

// claudeRegistrationProceed is the zero reason: the step that returns it
// refused nothing, and the registration goes on.
const claudeRegistrationProceed diagnostics.ClaudeRegistrationReason = ""

// claudeRegistrationRefusal is an error carrying one refusal's closed reason.
// Its text is the reason alone, never an underlying error.
type claudeRegistrationRefusal struct {
	reason diagnostics.ClaudeRegistrationReason
}

func (e *claudeRegistrationRefusal) Error() string {
	return "claude registration refused: " + string(e.reason)
}

func refuseClaudeRegistration(reason diagnostics.ClaudeRegistrationReason) error {
	return &claudeRegistrationRefusal{reason: reason}
}

// claudeRegistrationSubject is the Agent and Pane one registration record
// names. It is empty until they matched the Registry.
type claudeRegistrationSubject struct {
	AgentUID string
	PaneUID  string
}

// Only the separate SessionStart registration hook calls this route. Existing
// status hooks and their parser/projection remain unchanged. Every failure is
// quiet and fail-closed; no raw upstream input or credential reaches errors.
//
// The hook writes at most one agent.claude.registration record, and only here
// (an unmanaged session, with no activation Registry path, writes none):
// after the whole attempt returned, so never between starting the helper and
// the helper's producer check. A confirmed admission records nothing, because
// the helper records ready itself. The append is best-effort and changes
// neither the output nor the nil result.
func runClaudeEndpointRegistration(args []string, recorder *diagnostics.ClaudeRegistrationRecorder) error {
	return recordClaudeEndpointRegistration(recorder, args, os.Getenv, os.Stdin, os.Getppid(), startClaudeEndpointHelper)
}

// recordClaudeEndpointRegistration is runClaudeEndpointRegistration with the
// hook process's inputs passed in.
func recordClaudeEndpointRegistration(recorder *diagnostics.ClaudeRegistrationRecorder, args []string, env func(string) string, stdin io.Reader, parentPID int, start func(claudeEndpointBootstrap) error) error {
	started := time.Now()
	subject, reason := claudeEndpointRegistrationHook(args, env, stdin, parentPID, start)
	if reason != claudeRegistrationProceed && reason.Recorded() {
		recorder.Record(diagnostics.ClaudeRegistrationRecord{Source: diagnostics.ClaudeRegistrationSourceHook, Reason: reason,
			Duration: time.Since(started), AgentUID: subject.AgentUID, PaneUID: subject.PaneUID})
	}
	return nil
}

// claudeEndpointRegistrationHook is the hook's whole attempt. It returns
// claudeRegistrationProceed once the helper confirmed its admission, and the
// refusal otherwise; the subject is set only from the provider process check
// onward, once the bootstrap matched the pane and its agent against Registry.
func claudeEndpointRegistrationHook(args []string, env func(string) string, stdin io.Reader, parentPID int, start func(claudeEndpointBootstrap) error) (claudeRegistrationSubject, diagnostics.ClaudeRegistrationReason) {
	if len(args) != 0 {
		return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationHookArguments
	}
	registryPath := env(internalClaudeRegistryPathEnv)
	// A Claude session projmux did not launch carries no activation at all;
	// the user-wide hook still runs for it, and it records nothing.
	if registryPath == "" {
		return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationUnmanagedSession
	}
	if exactActivationRegistryPath(registryPath) != nil {
		return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationRegistryPathInvalid
	}
	processPath := env(internalClaudeProcessBindingEnv) != "" || env(internalClaudeProcessHostEnv) != ""
	store := intmetadata.NewStore(registryPath)
	var reg coremetadata.Registry
	var err error
	if !processPath {
		reg, err = store.LoadDegradedReadOnly()
		if err != nil {
			return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationRegistryUnreadable
		}
	}
	data, err := io.ReadAll(io.LimitReader(stdin, 64*1024+1))
	if err != nil || len(data) > 64*1024 {
		return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationHookInputUnreadable
	}
	var hookProof *claudeProcessProof
	if processPath {
		var payload struct {
			Event   string `json:"hook_event_name"`
			Session string `json:"session_id"`
		}
		if json.Unmarshal(data, &payload) != nil || payload.Event != "SessionStart" {
			return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationPayloadNotSessionStart
		}
		verified, ok := claudeProcessHookProof(env, payload.Session, parentPID)
		if !ok {
			return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationProviderProcessMismatch
		}
		hookProof = &verified
	}
	if processPath {
		reg, err = store.LoadDegradedReadOnly()
		if err != nil {
			return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationRegistryUnreadable
		}
	}
	bootstrap, reason := claudeRegistrationBootstrap(reg, registryPath, data, env, parentPID, hookProof)
	subject := claudeRegistrationSubject{AgentUID: bootstrap.AgentUID, PaneUID: bootstrap.PaneUID}
	if reason != claudeRegistrationProceed {
		return subject, reason
	}
	return subject, registerClaudeEndpoint(bootstrap, start)
}

// registerClaudeEndpoint is the hook's part of one registration once its
// bootstrap is built: start is startClaudeEndpointHelper outside tests.
//
// Claude cancels this hook at its 5s timeout, so the hook takes no Registry
// lock at all: it starts the helper straight from its lock-free bootstrap. The
// helper claims and records the registration in one transaction in its own
// lifetime, bounded by the Registry lock acquisition timeout. A hook cancelled
// before its helper admits the registration therefore leaves the pane as it
// found it, never with a claimed registration that nothing will make Ready.
//
// It returns claudeRegistrationProceed once the helper confirmed its admission
// and the start refusal otherwise. A start error without a reason is counted
// as a failed start.
func registerClaudeEndpoint(bootstrap claudeEndpointBootstrap, start func(claudeEndpointBootstrap) error) diagnostics.ClaudeRegistrationReason {
	if bootstrap.ProcessProof != nil && checkClaudeProcessHost(*bootstrap.ProcessProof, false) != nil {
		return diagnostics.ClaudeRegistrationProviderProcessMismatch
	}
	err := start(bootstrap)
	if err == nil {
		return claudeRegistrationProceed
	}
	var refusal *claudeRegistrationRefusal
	if errors.As(err, &refusal) && refusal.reason.Refusal() {
		return refusal.reason
	}
	return diagnostics.ClaudeRegistrationHelperStartFailed
}

// claudeRegistrationBootstrap returns claudeRegistrationProceed with a usable
// bootstrap, or the refusal. A refusal returns the zero bootstrap until the
// pane and its agent matched the Registry, and after that one carrying only
// their UIDs, which the hook's record names.
//
// hookProof is the hook's kernel-verified proof, passed once, or nil. A nil
// proof keeps the original verification path; register and helper revalidate
// either way.
func claudeRegistrationBootstrap(reg coremetadata.Registry, registryPath string, data []byte, env func(string) string, parentPID int, hookProof *claudeProcessProof) (claudeEndpointBootstrap, diagnostics.ClaudeRegistrationReason) {
	var payload struct {
		Event     string `json:"hook_event_name"`
		SessionID string `json:"session_id"`
	}
	if json.Unmarshal(data, &payload) != nil || payload.Event != "SessionStart" {
		return claudeEndpointBootstrap{}, diagnostics.ClaudeRegistrationPayloadNotSessionStart
	}
	paneUID, generation := env(internalActivationPaneUIDEnv), env(internalActivationGenerationEnv)
	pane, ok := reg.Pane(paneUID)
	if !ok || pane.Status.Activation.Generation != generation || generation == "" || (pane.Status.Activation.Claude == nil && pane.Status.Activation.Process == nil) {
		return claudeEndpointBootstrap{}, diagnostics.ClaudeRegistrationPaneBindingMismatch
	}
	agent, ok := reg.Agent(pane.Status.Activation.AgentUID)
	if !ok || agent.Spec.Provider != aiModeClaude || agent.Status.Phase != coremetadata.PhaseRunning ||
		agent.Status.PaneRef != paneUID || pane.Metadata.OwnerRef == nil || pane.Metadata.OwnerRef.Kind != coremetadata.KindAgent || pane.Metadata.OwnerUID() != agent.Metadata.UID || pane.Spec.Role != coremetadata.PaneRoleAgent {
		return claudeEndpointBootstrap{}, diagnostics.ClaudeRegistrationAgentMismatch
	}
	matched := claudeEndpointBootstrap{AgentUID: agent.Metadata.UID, PaneUID: paneUID}
	var proof *claudeProcessProof
	var process coremetadata.ProcessIdentity
	priorGeneration := ""
	if env(internalClaudeProcessBindingEnv) != "" || env(internalClaudeProcessHostEnv) != "" {
		verified, valid := processClaudeBootstrapProof(claudeRegistrationSubject{AgentUID: agent.Metadata.UID, PaneUID: paneUID}, generation, payload.SessionID, parentPID, env, hookProof)
		if !valid {
			return matched, diagnostics.ClaudeRegistrationProviderProcessMismatch
		}
		process, priorGeneration, valid = processClaudeBootstrapCurrent(reg, pane, verified, payload.SessionID)
		if !valid {
			return matched, diagnostics.ClaudeRegistrationProviderProcessMismatch
		}
		proof = &verified
	} else {
		if pane.Spec.Runtime.EffectiveKind() != coremetadata.RuntimeTmux || pane.Status.Activation.Claude == nil {
			return matched, diagnostics.ClaudeRegistrationPaneBindingMismatch
		}
		process = pane.Status.Activation.Claude.Process
		priorGeneration = pane.Status.Activation.Claude.RegistrationGeneration
	}
	actual, _, err := claudeadapter.Process(parentPID)
	if err != nil || actual != process || int64(actual.OwnerUID) != int64(os.Getuid()) {
		return matched, diagnostics.ClaudeRegistrationProviderProcessMismatch
	}
	socket, token := env("CLAUDE_CODE_MESSAGING_SOCKET"), env("CLAUDE_CODE_MESSAGING_TOKEN")
	if socket == "" || token == "" || len(token) > 4096 || strings.ContainsAny(token, "\r\n\x00") {
		return matched, diagnostics.ClaudeRegistrationMessagingEnvInvalid
	}
	// Hook identities are untrusted data too. Refuse a credential or locator
	// embedded in any field destined for Registry, even when syntactically valid.
	for _, value := range []string{payload.SessionID} {
		if strings.Contains(value, token) || strings.Contains(value, socket) {
			return matched, diagnostics.ClaudeRegistrationSessionIDEmbedsLocator
		}
	}
	if _, err := claudeadapter.InspectSocket(socket); err != nil {
		return matched, diagnostics.ClaudeRegistrationMessagingSocket
	}
	nonce := make([]byte, 24)
	if _, err := rand.Read(nonce); err != nil {
		return matched, diagnostics.ClaudeRegistrationNonceUnavailable
	}
	authority := coremetadata.ClaudeAuthorityRef{SessionID: payload.SessionID, Process: process,
		RegistrationGeneration: hex.EncodeToString(nonce), LeaseProcess: process}
	if !authority.Valid() {
		return matched, diagnostics.ClaudeRegistrationAuthorityInvalid
	}
	hookProcess, _, err := claudeadapter.Process(os.Getpid())
	if err != nil {
		return matched, diagnostics.ClaudeRegistrationHookIdentity
	}
	replyTool, err := captureClaudeReplyToolPolicy(env)
	if err != nil {
		return matched, diagnostics.ClaudeRegistrationReplyToolPolicy
	}
	return claudeEndpointBootstrap{RegistryPath: registryPath, AgentUID: agent.Metadata.UID, PaneUID: paneUID, Generation: generation,
		Registration:                coremetadata.ClaudeRegistration{Authority: authority},
		PriorRegistrationGeneration: priorGeneration,
		HookProcess:                 hookProcess,
		Socket:                      socket, Token: token, ReplyTool: replyTool, ProcessProof: proof}, claudeRegistrationProceed
}

// The process hook proves its own kernel ancestry before the helper starts.
func processClaudeBootstrapProof(subject claudeRegistrationSubject, generation, session string, parentPID int, env func(string) string, hookProof *claudeProcessProof) (claudeProcessProof, bool) {
	var proof claudeProcessProof
	valid := false
	if hookProof != nil {
		proof = *hookProof
		valid = proof.Session == session && proof.Process.PID == parentPID
	} else {
		proof, valid = claudeProcessHookProof(env, session, parentPID)
	}
	return proof, valid && proof.Binding.Agent == subject.AgentUID && proof.Binding.Pane == subject.PaneUID && proof.Binding.Generation == generation
}

func processClaudeBootstrapCurrent(reg coremetadata.Registry, pane *coremetadata.Pane, proof claudeProcessProof, session string) (coremetadata.ProcessIdentity, string, bool) {
	b := proof.Binding
	activation, provider, current := reg.CurrentProcessActivation(coremetadata.ProcessBinding{HostInstanceID: b.Host, ProjectUID: b.Project, WindowUID: b.Window, AgentUID: b.Agent, PaneUID: b.Pane, Generation: b.Generation, OperationID: b.Operation})
	if !current || provider != "claude" || activation.Child != proof.Process || pane.Status.ProcessSession == nil || pane.Status.ProcessSession.SessionID != session {
		return coremetadata.ProcessIdentity{}, "", false
	}
	result, err := exchangeClaudeProcessHost(proof, claudeProcessCheck{Binding: proof.Binding, Session: proof.Session, Lookup: true})
	return activation.Child, result.RegistrationGeneration, err == nil
}

// claudeEndpointHelperRoute is the internal route word of the per-agent
// messaging endpoint helper.
//
// It is a constant rather than three literals because two of its readers are
// not the dispatcher: this file spawns the helper by that word, and the
// whole-fleet process census names the helper's role from it. A rename that
// reached only the dispatcher would leave a live long-lived process
// unclassified without failing anything.
const claudeEndpointHelperRoute = "claude-endpoint-helper"

func startClaudeEndpointHelper(bootstrap claudeEndpointBootstrap) error {
	binary, err := os.Executable()
	if err != nil {
		return refuseClaudeRegistration(diagnostics.ClaudeRegistrationHelperExecutable)
	}
	input, err := json.Marshal(bootstrap)
	if err != nil {
		return refuseClaudeRegistration(diagnostics.ClaudeRegistrationHelperBootstrap)
	}
	readAck, writeAck, err := os.Pipe()
	if err != nil {
		return refuseClaudeRegistration(diagnostics.ClaudeRegistrationHelperAckPipe)
	}
	defer readAck.Close()
	// #nosec G204 -- os.Executable above identifies this running Projmux binary;
	// the hidden route and argv are fixed, and bootstrap secrets use only stdin.
	cmd := exec.Command(binary, "internal", claudeEndpointHelperRoute)
	cmd.Stdin = strings.NewReader(string(input))
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	cmd.ExtraFiles = []*os.File{writeAck}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// The official secret is transferred only in the private pipe, never in
	// helper argv or its inherited environment.
	cmd.Env = claudeHelperEnvironment(os.Environ())
	if err := cmd.Start(); err != nil {
		_ = writeAck.Close()
		return refuseClaudeRegistration(diagnostics.ClaudeRegistrationHelperStartFailed)
	}
	_ = writeAck.Close()
	// Only an unconfirmed acknowledgement is a refusal. A failed Release after
	// the helper acknowledged still leaves an admitted helper that records
	// ready itself.
	if errors.Is(awaitClaudeHelperAdmission(readAck, time.Now().Add(3*time.Second), cmd.Process), errClaudeHelperAdmissionUnconfirmed) {
		return refuseClaudeRegistration(diagnostics.ClaudeRegistrationHelperUnconfirmed)
	}
	return nil
}

// errClaudeHelperAdmissionUnconfirmed is awaitClaudeHelperAdmission's refusal:
// no acknowledgement byte arrived before the deadline or EOF.
var errClaudeHelperAdmissionUnconfirmed = errors.New("claude helper admission unconfirmed")

// claudeHelperAck is the hook's read side of the helper's one-byte admission
// acknowledgement.
type claudeHelperAck interface {
	io.Reader
	SetReadDeadline(time.Time) error
}

// claudeHelperProcess is the started helper the hook lets go of.
type claudeHelperProcess interface {
	Release() error
}

// awaitClaudeHelperAdmission releases the helper however the wait ends. The
// hook's wait budget says nothing about whether the registration is valid:
// killing a helper still waiting on the Registry lock when the deadline passes
// stops it before it claims and records its registration.
// A released helper settles by itself. Its claim (Begin) and Record run in one
// transaction; Begin is a CAS on the registrationGeneration the hook observed
// and Record a CAS on the exact registrationGeneration, so a stale helper
// cannot overwrite a newer one. If the transaction fails, or the helper is
// stale, it exits without writing and its defers remove the lease socket,
// owner receipt, and coordination socket. Its lock wait is bounded by the
// Registry lock acquisition timeout (defaultLockTimeout in
// internal/integrations/metadata/store.go).
func awaitClaudeHelperAdmission(readAck claudeHelperAck, deadline time.Time, helper claudeHelperProcess) error {
	_ = readAck.SetReadDeadline(deadline)
	var ack [1]byte
	_, err := io.ReadFull(readAck, ack[:])
	if releaseErr := helper.Release(); err == nil && ack[0] == 1 {
		return releaseErr
	}
	return errClaudeHelperAdmissionUnconfirmed
}

func claudeHelperEnvironment(environment []string) []string {
	filtered := make([]string, 0, len(environment))
	for _, value := range environment {
		key, _, _ := strings.Cut(value, "=")
		if key != "CLAUDE_CODE_MESSAGING_SOCKET" && key != "CLAUDE_CODE_MESSAGING_TOKEN" {
			filtered = append(filtered, value)
		}
	}
	return filtered
}

func claudeHelperCredentialEnvironmentPresent(lookup func(string) (string, bool)) bool {
	for _, key := range []string{"CLAUDE_CODE_MESSAGING_SOCKET", "CLAUDE_CODE_MESSAGING_TOKEN"} {
		if _, present := lookup(key); present {
			return true
		}
	}
	return false
}

// runClaudeEndpointHelper is the detached helper. It writes one ready record
// right after its acknowledgement byte, and one more record when it returns:
// the refusal that stopped it before Ready, or the end of its serving loop
// after Ready. That last record is appended only after the acknowledgement is
// closed, so the hook's EOF never waits on the journal.
func runClaudeEndpointHelper(args []string, recorder *diagnostics.ClaudeRegistrationRecorder) error {
	parentPID := os.Getppid()
	var evidence diagnostics.ClaudeRegistrationEvidence
	return recordClaudeEndpointHelper(recorder, claudeEndpointHelperInput{
		args: args, lookupEnv: os.LookupEnv, stdin: os.Stdin, evidence: &evidence,
		openAck:  func() (*os.File, diagnostics.ClaudeRegistrationReason) { return openClaudeEndpointAck(3) },
		producer: func(bootstrap claudeEndpointBootstrap) bool { return claudeHelperProducerMatches(bootstrap, parentPID) },
		serve: func(bootstrap claudeEndpointBootstrap, ack io.Writer, admitted func()) diagnostics.ClaudeRegistrationReason {
			return serveClaudeRegistration(context.Background(), bootstrap, ack, claudeEndpointIdleOptions{
				stat: (*intmetadata.Store).RegistryFileIdentity, now: time.Now, floor: claudeEndpointIdleRegistryFloor, admitted: admitted,
				handoffRoute: recorder.RecordHandoffRoute,
				ended:        func(proved diagnostics.ClaudeRegistrationEvidence) { evidence = proved }})
		},
	})
}

// Inspect the inherited descriptor before os.NewFile takes ownership. An
// accidental in-process invocation can have the Go runtime's epoll descriptor
// at fd 3; even a rejected wrapper would eventually close it via its finalizer.
func openClaudeEndpointAck(fd uintptr) (*os.File, diagnostics.ClaudeRegistrationReason) {
	var info syscall.Stat_t
	if err := syscall.Fstat(int(fd), &info); err != nil {
		return nil, diagnostics.ClaudeRegistrationHelperAckMissing
	}
	if info.Mode&syscall.S_IFMT != syscall.S_IFIFO {
		return nil, diagnostics.ClaudeRegistrationHelperAckNotPipe
	}
	return os.NewFile(fd, "claude-endpoint-ack"), ""
}

// recordClaudeEndpointHelper is runClaudeEndpointHelper with the helper
// process's inputs passed in.
func recordClaudeEndpointHelper(recorder *diagnostics.ClaudeRegistrationRecorder, in claudeEndpointHelperInput) error {
	started := time.Now()
	record := func(subject claudeRegistrationSubject, reason diagnostics.ClaudeRegistrationReason) {
		out := diagnostics.ClaudeRegistrationRecord{Source: diagnostics.ClaudeRegistrationSourceHelper, Reason: reason,
			Duration: time.Since(started), AgentUID: subject.AgentUID, PaneUID: subject.PaneUID}
		if in.evidence != nil && reason == diagnostics.ClaudeRegistrationEndedNotCurrent {
			out.Evidence = *in.evidence
		}
		recorder.Record(out)
	}
	subject, reason := claudeEndpointHelper(in, func(subject claudeRegistrationSubject) { record(subject, diagnostics.ClaudeRegistrationReady) })
	record(subject, reason)
	return nil
}

// claudeEndpointHelperInput is what one helper invocation reads. Outside tests
// it is the process's own argv, environment, fd 3, stdin, and parent.
type claudeEndpointHelperInput struct {
	args      []string
	lookupEnv func(string) (string, bool)
	stdin     io.Reader
	openAck   func() (*os.File, diagnostics.ClaudeRegistrationReason)
	producer  func(claudeEndpointBootstrap) bool
	serve     func(bootstrap claudeEndpointBootstrap, ack io.Writer, admitted func()) diagnostics.ClaudeRegistrationReason
	// evidence, when set, holds what serve proved once it returns
	// ended-not-current.
	evidence *diagnostics.ClaudeRegistrationEvidence
}

// claudeEndpointHelper returns the reason the helper stopped. It closes the
// owned acknowledgement before it returns, so a caller that records
// the result appends only after the hook read its byte or EOF.
//
// The subject is set only once the producer check passed: the bootstrap then
// provably came from the live hook that matched this pane and its agent
// against the Registry, so its UIDs are those Registry-matched values.
func claudeEndpointHelper(in claudeEndpointHelperInput, admitted func(claudeRegistrationSubject)) (claudeRegistrationSubject, diagnostics.ClaudeRegistrationReason) {
	if len(in.args) != 0 || claudeHelperCredentialEnvironmentPresent(in.lookupEnv) {
		return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationHelperArguments
	}
	ack, reason := in.openAck()
	if reason != "" {
		return claudeRegistrationSubject{}, reason
	}
	if ack == nil {
		return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationHelperAckMissing
	}
	defer ack.Close()
	info, err := ack.Stat()
	if err != nil {
		return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationHelperAckMissing
	}
	if info.Mode()&os.ModeNamedPipe == 0 {
		return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationHelperAckNotPipe
	}
	var bootstrap claudeEndpointBootstrap
	data, err := io.ReadAll(io.LimitReader(in.stdin, 64*1024+1))
	if err != nil || len(data) > 64*1024 || json.Unmarshal(data, &bootstrap) != nil {
		return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationHelperInput
	}
	if !in.producer(bootstrap) {
		return claudeRegistrationSubject{}, diagnostics.ClaudeRegistrationProducerMismatch
	}
	subject := claudeRegistrationSubject{AgentUID: bootstrap.AgentUID, PaneUID: bootstrap.PaneUID}
	reason = in.serve(bootstrap, ack, func() { admitted(subject) })
	_ = ack.Close()
	return subject, reason
}

func claudeHelperProducerMatches(bootstrap claudeEndpointBootstrap, parentPID int) bool {
	hook, providerPID, err := claudeadapter.Process(parentPID)
	if err != nil || hook != bootstrap.HookProcess || providerPID != bootstrap.Registration.Authority.Process.PID {
		return false
	}
	provider, _, err := claudeadapter.Process(providerPID)
	return err == nil && provider == bootstrap.Registration.Authority.Process
}

func privateClaudeLeaseDir(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int64(stat.Uid) == int64(os.Getuid())
}

// The supervisor knows the exact activation, so after reaping its child it can
// remove orphaned helper sockets even if a helper was killed without defers.
// This never reads or waits on Registry, touches a provider socket, or changes
// the termination journal contract. Normal Registry convergence clears the
// nonsecret registration when it consumes that exact supervisor receipt.
func cleanupClaudeActivationLeases(spec superviseSpec) {
	if spec.AgentUID == "" || spec.Generation == "" || exactActivationRegistryPath(spec.RegistryPath) != nil {
		return
	}
	dir := claudeadapter.ActivationLeaseDir(spec.RegistryPath, spec.PaneUID, spec.Generation)
	if !privateClaudeLeaseDir(dir) {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasSuffix(name, ".sock.json") {
			path := filepath.Join(dir, name)
			if receipt, ok := readClaudeLeaseOwner(path, spec); ok && path == claudeadapter.LeaseSocket(spec.RegistryPath, spec.PaneUID, spec.Generation, receipt.Authority.RegistrationGeneration)+".json" {
				target := claudeCoordinationTarget{AgentUID: receipt.AgentUID, PaneUID: receipt.PaneUID, Generation: receipt.Generation,
					Provider: aiModeClaude, Authority: receipt.Authority}
				if coordination := claudeadapter.CoordinationSocket(spec.RegistryPath, target); filepath.Dir(coordination) == dir {
					_ = localipc.RemoveOwnedSocket(coordination, receipt.CoordinationSocket)
				}
				_ = os.Remove(path)
			}
			continue
		}
		if len(name) != 37 || !strings.HasSuffix(name, ".sock") {
			continue
		}
		digest := strings.TrimSuffix(name, ".sock")
		if _, err := hex.DecodeString(digest); err != nil {
			continue
		}
		path := filepath.Join(dir, name)
		if _, err := claudeadapter.InspectSocket(path); err == nil {
			_ = os.Remove(path)
		}
	}
	_ = os.Remove(dir)
}

// claudeEndpointIdleOptions carries the idle Registry gate's inputs. Only the
// accept-loop tick consumes stat, now, and floor; delivery-time checks never do.
type claudeEndpointIdleOptions struct {
	stat  func(*intmetadata.Store) (intmetadata.RegistryFileIdentity, error)
	now   func() time.Time
	floor time.Duration
	// poster, when set, receives the helper's provider poster. Tests only.
	poster func(*liveClaudeProviderPoster)
	// admitted, when set, runs once right after the acknowledgement byte is
	// written. The helper records ready there.
	admitted func()
	// handoffRoute, when set, journals a push refused because one end of its
	// route could not be proved again.
	handoffRoute func(diagnostics.ClaudeHandoffRouteRecord)
	// ended, when set, receives what proved a Ready registration not current,
	// just before the helper stops for it.
	ended func(diagnostics.ClaudeRegistrationEvidence)
}

// claudeEndpointIdleRegistryGate decides whether one idle tick reloads the
// Registry. One goroutine owns each instance: the helper accept loop, or a
// process owner's serial exchange loop for the helper's plain check. Every
// helper delivery-time check keeps calling the full current closure.
type claudeEndpointIdleRegistryGate struct {
	stat  func() (intmetadata.RegistryFileIdentity, error)
	now   func() time.Time
	floor time.Duration
	// digest, when set, hashes the Registry file bytes. When the floor elapses
	// with an unchanged stat identity, equal bytes skip the Registry part, so a
	// stat identity collision still reloads changed bytes within the floor.
	digest    func() ([sha256.Size]byte, error)
	evaluated bool
	identity  intmetadata.RegistryFileIdentity
	at        time.Time
	sum       [sha256.Size]byte
	summed    bool
}

// current runs the identity part on every tick and the Registry part only when
// the Registry stat identity changed, the stat failed, the last Registry part
// refused, or the floor elapsed with changed or unhashed bytes.
func (g *claudeEndpointIdleRegistryGate) current(identity, registry func() bool) bool {
	if !identity() {
		return false
	}
	// The stat and digest are captured before the load, so a write racing the
	// load leaves newer values behind and forces another evaluation later.
	observed, err := g.stat()
	now := g.now()
	if g.evaluated && err == nil && observed == g.identity {
		if now.Sub(g.at) < g.floor {
			return true
		}
		if g.summed {
			if sum, sumErr := g.digest(); sumErr == nil && sum == g.sum {
				g.at = now
				return true
			}
		}
	}
	var sum [sha256.Size]byte
	summed := false
	if g.digest != nil {
		var sumErr error
		sum, sumErr = g.digest()
		summed = sumErr == nil
	}
	ok := registry()
	g.evaluated, g.identity, g.at, g.sum, g.summed = err == nil && ok, observed, now, sum, summed
	return ok
}

func claudeRegistrationRoute(bootstrap claudeEndpointBootstrap) (func(coremetadata.Registry, string) (coremetadata.AgentRouteRef, string), diagnostics.ClaudeRegistrationReason) {
	if bootstrap.ProcessProof == nil {
		return tmuxClaudeRouteResolver(bootstrap.RegistryPath, bootstrap.AgentUID), claudeRegistrationProceed
	}
	if checkClaudeProcessHost(*bootstrap.ProcessProof, false) != nil {
		return nil, diagnostics.ClaudeRegistrationProviderProcessMismatch
	}
	return processClaudeRouteResolver(bootstrap.RegistryPath, *bootstrap.ProcessProof), claudeRegistrationProceed
}

func registerClaudeEndpointBootstrap(bootstrap claudeEndpointBootstrap, store *intmetadata.Store, mutator coremetadata.Mutator) (bool, error) {
	if bootstrap.ProcessProof != nil {
		return true, registerClaudeProcessHelper(bootstrap, "register")
	}
	entered := false
	_, _, err := store.UpdateConvergent(func(reg *coremetadata.Registry) error {
		entered = true
		return admitClaudeRegistration(reg, bootstrap, mutator)
	})
	return entered, err
}

func clearClaudeEndpointBootstrap(bootstrap claudeEndpointBootstrap, store *intmetadata.Store, mutator coremetadata.Mutator) {
	if bootstrap.ProcessProof != nil {
		_ = registerClaudeProcessHelper(bootstrap, "clear")
		return
	}
	_, _, _ = store.UpdateConvergent(func(reg *coremetadata.Registry) error {
		mutator.ClearClaudeRegistration(reg, bootstrap.PaneUID, bootstrap.AgentUID, bootstrap.Generation, bootstrap.Registration.Authority)
		return nil
	})
}

// serveClaudeRegistration claims, records, and serves one registration, and
// returns the reason it stopped: a refusal before Ready, or an ended-* reason
// after it.
func serveClaudeRegistration(ctx context.Context, bootstrap claudeEndpointBootstrap, ack io.Writer, idle claudeEndpointIdleOptions) diagnostics.ClaudeRegistrationReason {
	if exactActivationRegistryPath(bootstrap.RegistryPath) != nil || bootstrap.Token == "" {
		return diagnostics.ClaudeRegistrationBootstrapInvalid
	}
	resolveRoute, reason := claudeRegistrationRoute(bootstrap)
	if reason != claudeRegistrationProceed {
		return reason
	}
	process, _, err := claudeadapter.Process(os.Getpid())
	if err != nil {
		return diagnostics.ClaudeRegistrationHelperIdentity
	}
	bootstrap.Registration.Authority.LeaseProcess = process
	if !bootstrap.Registration.Authority.Valid() {
		return diagnostics.ClaudeRegistrationAuthorityInvalid
	}
	socketIdentity, err := claudeadapter.InspectSocket(bootstrap.Socket)
	if err != nil {
		return diagnostics.ClaudeRegistrationMessagingSocket
	}
	leasePath := claudeadapter.LeaseSocket(bootstrap.RegistryPath, bootstrap.PaneUID, bootstrap.Generation, bootstrap.Registration.Authority.RegistrationGeneration)
	if err := os.Mkdir(filepath.Dir(leasePath), 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return diagnostics.ClaudeRegistrationLeaseUnavailable
	}
	if !privateClaudeLeaseDir(filepath.Dir(leasePath)) {
		return diagnostics.ClaudeRegistrationLeaseUnavailable
	}
	defer os.Remove(filepath.Dir(leasePath))
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: leasePath, Net: "unix"})
	if err != nil {
		return diagnostics.ClaudeRegistrationLeaseUnavailable
	}
	defer listener.Close()
	listener.SetUnlinkOnClose(false)
	ownedLease, _ := os.Lstat(leasePath)
	defer func() {
		if current, err := os.Lstat(leasePath); err == nil && ownedLease != nil && os.SameFile(ownedLease, current) {
			_ = os.Remove(leasePath)
		}
	}()
	if os.Chmod(leasePath, 0o600) != nil {
		return diagnostics.ClaudeRegistrationLeaseUnavailable
	}
	leaseIdentity, err := claudeadapter.InspectSocket(leasePath)
	if err != nil {
		return diagnostics.ClaudeRegistrationLeaseUnavailable
	}
	coordinationTarget := claudeCoordinationTarget{AgentUID: bootstrap.AgentUID, PaneUID: bootstrap.PaneUID,
		Generation: bootstrap.Generation, Provider: aiModeClaude, Authority: bootstrap.Registration.Authority}
	coordinationListener, err := localipc.Listen(claudeadapter.CoordinationSocket(bootstrap.RegistryPath, coordinationTarget))
	if err != nil {
		return diagnostics.ClaudeRegistrationCoordinationListener
	}
	coordinationListenerOwned := true
	defer func() {
		if coordinationListenerOwned {
			_ = coordinationListener.Close()
		}
	}()
	coordinationIdentity := coordinationListener.Identity()
	if writeClaudeLeaseOwner(leasePath+".json", bootstrap, coordinationIdentity) != nil {
		return diagnostics.ClaudeRegistrationLeaseOwnerUnavailable
	}
	defer os.Remove(leasePath + ".json")
	store := intmetadata.NewStore(bootstrap.RegistryPath)
	mutator := intmetadata.DefaultMutator()
	entered, err := registerClaudeEndpointBootstrap(bootstrap, store, mutator)
	if err != nil {
		return claudeRegistrationTransactionReason(err, entered)
	}
	defer clearClaudeEndpointBootstrap(bootstrap, store, mutator)
	initial, err := store.LoadDegradedReadOnly()
	if err != nil {
		return diagnostics.ClaudeRegistrationRegistryUnreadable
	}
	expectedRoute, routeReason := resolveRoute(initial, bootstrap.AgentUID)
	if routeReason != "" || !coordinationTarget.Matches(expectedRoute) {
		return diagnostics.ClaudeRegistrationRouteMismatch
	}
	// identityState runs every check even after one failed, so a proof is never
	// hidden behind a check that could not answer. The local ones go first: they
	// are proofs without asking the host.
	identityState := func() error {
		checks := []func() error{
			func() error {
				return checkClaudeRegisteredProcess(bootstrap.Registration.Authority.Process, diagnostics.ClaudeRegistrationEvidenceProviderProcess)
			},
			func() error {
				observed, err := claudeadapter.InspectSocket(leasePath)
				return checkClaudeRegisteredSocket(leasePath, observed == leaseIdentity, err, diagnostics.ClaudeRegistrationEvidenceLeaseSocket)
			},
			func() error {
				observed, err := localipc.InspectOwnedSocket(coordinationListener.Path)
				return checkClaudeRegisteredSocket(coordinationListener.Path, observed == coordinationIdentity, err, diagnostics.ClaudeRegistrationEvidenceCoordinationSocket)
			},
			func() error {
				observed, err := claudeadapter.InspectSocket(bootstrap.Socket)
				return checkClaudeRegisteredSocket(bootstrap.Socket, observed == socketIdentity, err, diagnostics.ClaudeRegistrationEvidenceMessagingSocket)
			},
		}
		if bootstrap.ProcessProof != nil {
			checks = append(checks, func() error { return checkClaudeProcessHost(*bootstrap.ProcessProof, false) })
		}
		var unknown error
		for _, check := range checks {
			err := check()
			if claudeRegistrationEvidence(err) != "" {
				return err
			}
			if unknown == nil {
				unknown = err
			}
		}
		return unknown
	}
	// A process route asks the host, so its judgment can fail without judging.
	judgeRoute := func(reg coremetadata.Registry, agentUID string) (coremetadata.AgentRouteRef, string, error) {
		route, reason := resolveRoute(reg, agentUID)
		return route, reason, nil
	}
	if proof := bootstrap.ProcessProof; proof != nil {
		judgeRoute = processClaudeRouteJudge(bootstrap.RegistryPath, *proof)
	}
	// Delivery and idle checks judge what they have just read, and decode it
	// only when those bytes changed.
	registryJudged := func(read func() (coremetadata.Registry, error)) func() error {
		return func() error {
			reg, err := read()
			if err != nil {
				return err
			}
			route, reason, err := judgeRoute(reg, bootstrap.AgentUID)
			if err != nil {
				return err
			}
			authority, ok := route.Authority().(coremetadata.ClaudeAuthorityRef)
			if reason == "" && ok && route.Same(expectedRoute) && route.PaneUID == bootstrap.PaneUID && route.Generation == bootstrap.Generation && authority == bootstrap.Registration.Authority {
				return nil
			}
			return claudeRegistrationGone(diagnostics.ClaudeRegistrationEvidenceRegistryRoute)
		}
	}
	registryCurrent := registryJudged(store.LoadDegradedReadOnlyReused)
	current := func() bool {
		return identityState() == nil && registryCurrent() == nil
	}
	// A process host helper's idle check judges only its own four records, and
	// its identity part has already asked the owner, which judges the whole
	// Registry within claudeProcessOwnerDeferBound of a change. So it decodes
	// only when those records, or a record naming one of them, change, and reads
	// the whole Registry when the bytes cannot settle that. A tmux route is
	// judged from other records too.
	idleRegistryCurrent := registryCurrent
	if proof := bootstrap.ProcessProof; proof != nil {
		idleRegistryCurrent = registryJudged(store.OwnRecords(intmetadata.OwnRecordUIDs{Project: proof.Binding.Project,
			Window: proof.Binding.Window, Pane: proof.Binding.Pane, Agent: proof.Binding.Agent}).Load)
	}
	idleRegistry := claudeEndpointIdleRegistryGate{stat: func() (intmetadata.RegistryFileIdentity, error) { return idle.stat(store) },
		now: idle.now, floor: idle.floor}
	dialogueBroker, err := newLiveClaudeDialogueBroker(bootstrap.RegistryPath)
	if err != nil {
		return diagnostics.ClaudeRegistrationDialogueBroker
	}
	dialogueBroker.resolveRoute = resolveRoute
	dialogueBroker.handoffRoute = idle.handoffRoute
	var providerPoster claudeProviderPoster
	if bootstrap.ProcessProof != nil {
		providerPoster = &processClaudeProviderPoster{proof: *bootstrap.ProcessProof, registrationGeneration: bootstrap.Registration.Authority.RegistrationGeneration, native: &liveClaudeProviderPoster{socket: bootstrap.Socket, token: bootstrap.Token, socketIdentity: socketIdentity, process: bootstrap.Registration.Authority.Process, current: current}, current: current}
	} else {
		livePoster := &liveClaudeProviderPoster{socket: bootstrap.Socket, token: bootstrap.Token, socketIdentity: socketIdentity, process: bootstrap.Registration.Authority.Process, current: current}
		providerPoster = livePoster
		if idle.poster != nil {
			idle.poster(livePoster)
		}
	}
	var replyTool *claudeReplyToolGate
	if bootstrap.ReplyTool != nil {
		replyTool, err = newClaudeReplyToolGate(*bootstrap.ReplyTool)
		if err != nil {
			return diagnostics.ClaudeRegistrationReplyToolGate
		}
	}
	coordination := startClaudeCoordinationServerWithPoster(coordinationListener, expectedRoute, current, dialogueBroker, providerPoster, replyTool)
	coordinationListenerOwned = false
	defer coordination.Close()
	if !current() {
		return diagnostics.ClaudeRegistrationStaleBeforeAck
	}
	// Record already succeeded, so a failed write means only that the hook
	// stopped waiting (Claude Code ends it at its hook timeout). Exiting here
	// would clear the Ready registration this helper just recorded and leave a
	// live Claude registered and then lost, so the helper keeps serving.
	_, _ = ack.Write([]byte{1})
	if idle.admitted != nil {
		idle.admitted()
	}
	holds := &claudeLeaseHolds{}
	defer holds.end()
	for {
		if ctx.Err() != nil {
			return diagnostics.ClaudeRegistrationEndedContextDone
		}
		// Only this post-Ready idle evaluation may retain an unknown helper.
		// Readiness and delivery continue to use the strict current closure.
		var verdict error
		if !idleRegistry.current(func() bool {
			verdict = identityState()
			return verdict == nil
		}, func() bool {
			verdict = idleRegistryCurrent()
			return verdict == nil
		}) {
			if evidence := claudeRegistrationEvidence(verdict); evidence != "" {
				if idle.ended != nil {
					idle.ended(evidence)
				}
				return diagnostics.ClaudeRegistrationEndedNotCurrent
			}
			// No successful Registry check is cached, and the next tick asks again.
			observeClaudeHelperRetainedForRegression(bootstrap)
		}
		_ = listener.SetDeadline(time.Now().Add(claudeEndpointPollInterval))
		connection, err := listener.AcceptUnix()
		if err != nil {
			if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
				continue
			}
			if claudeAcceptRanShort(err) {
				time.Sleep(claudeEndpointPollInterval)
				continue
			}
			return diagnostics.ClaudeRegistrationEndedAcceptFailed
		}
		holds.serve(connection, current, time.Now)
	}
}

// An asker looks its peer up after connecting, and Darwin names no peer once
// the other end has closed. An answered lease connection therefore stays open
// until its asker closes it, at most claudeLeaseHoldTimeout, and at most
// claudeLeaseHoldLimit at once.
const (
	claudeLeaseHoldTimeout = 2 * time.Second
	claudeLeaseHoldLimit   = 32
)

// claudeLeaseHolds keeps answered lease connections open beside the accept
// loop, so holding one delays neither the next answer nor the helper's own
// checks.
type claudeLeaseHolds struct {
	timeout time.Duration // of one hold; zero is claudeLeaseHoldTimeout
	mu      sync.Mutex
	held    []*net.UnixConn // oldest first
	waiting sync.WaitGroup
}

// serve answers one accepted lease connection. A connection that got no byte
// closes at once.
func (h *claudeLeaseHolds) serve(connection *net.UnixConn, current func() bool, now func() time.Time) {
	answered := &claudeAnsweredLease{UnixConn: connection, holds: h}
	answerClaudeLeaseReadiness(answered, current, now)
}

// claudeAnsweredLease turns the close that follows a written answer into a hold.
type claudeAnsweredLease struct {
	*net.UnixConn
	holds    *claudeLeaseHolds
	answered bool
}

func (c *claudeAnsweredLease) Write(data []byte) (int, error) {
	written, err := c.UnixConn.Write(data)
	c.answered = err == nil && written == len(data)
	return written, err
}

func (c *claudeAnsweredLease) Close() error {
	if !c.answered {
		return c.UnixConn.Close()
	}
	c.holds.hold(c.UnixConn)
	return nil
}

// hold closes the connection when its asker has, or at the bound. At the limit
// the oldest goes first: the newest asker is the one still to look.
func (h *claudeLeaseHolds) hold(connection *net.UnixConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.held) >= claudeLeaseHoldLimit {
		_ = h.held[0].Close()
		h.held = h.held[1:]
	}
	h.held = append(h.held, connection)
	_ = connection.SetReadDeadline(time.Now().Add(cmp.Or(h.timeout, claudeLeaseHoldTimeout)))
	h.waiting.Go(func() {
		// An asker sends nothing: this returns at its close or at the bound.
		var unused [1]byte
		_, _ = connection.Read(unused[:])
		_ = connection.Close()
		h.mu.Lock()
		defer h.mu.Unlock()
		h.held = slices.DeleteFunc(h.held, func(other *net.UnixConn) bool { return other == connection })
	})
}

// end closes whatever is still held and waits for the holds to return.
func (h *claudeLeaseHolds) end() {
	h.mu.Lock()
	for _, connection := range h.held {
		_ = connection.Close()
	}
	h.mu.Unlock()
	h.waiting.Wait()
}

// claudeAcceptRanShort reports an accept that failed for want of a descriptor
// or memory. Linux takes the descriptor before it looks for a connection, so a
// helper at its limit sees this with nothing pending. It says nothing about the
// listener or the registration.
func claudeAcceptRanShort(err error) bool {
	return errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) ||
		errors.Is(err, syscall.ENOBUFS) || errors.Is(err, syscall.ENOMEM)
}

// acceptThroughClaudeShortage keeps a serving listener through an accept that
// ran short: a loop that ended there would never answer again, while its
// process stays. A closed listener still ends it at once.
func acceptThroughClaudeShortage(listener *net.UnixListener) (*net.UnixConn, error) {
	for {
		conn, err := listener.AcceptUnix()
		if err == nil || !claudeAcceptRanShort(err) {
			return conn, err
		}
		time.Sleep(claudeEndpointPollInterval)
	}
}

// admitClaudeRegistration is the helper's one claim-and-record transaction.
// Begin and Record commit together, so no helper ever publishes a claimed
// registration without Ready. Every refusal is a *claudeRegistrationRefusal,
// which the Store hands back unchanged.
func admitClaudeRegistration(reg *coremetadata.Registry, bootstrap claudeEndpointBootstrap, mutator coremetadata.Mutator) error {
	authority := bootstrap.Registration.Authority
	if actual, _, err := claudeadapter.Process(authority.Process.PID); err != nil || actual != authority.Process {
		return refuseClaudeRegistration(diagnostics.ClaudeRegistrationProviderProcessGone)
	}
	if err := mutator.BeginClaudeRegistrationAfter(reg, bootstrap.PaneUID, bootstrap.AgentUID, bootstrap.Generation,
		bootstrap.PriorRegistrationGeneration, authority); err != nil {
		return refuseClaudeRegistration(claudeRegistrationClaimRefusal(reg, bootstrap, mutator))
	}
	if err := mutator.RecordClaudeRegistration(reg, bootstrap.PaneUID, bootstrap.AgentUID, bootstrap.Generation, bootstrap.Registration); err != nil {
		// Begin just claimed, or found already claimed, this exact generation
		// and session, so Record can refuse only a different lease recorded
		// under them.
		return refuseClaudeRegistration(diagnostics.ClaudeRegistrationClaimRefusedCompeting)
	}
	return nil
}

// claudeRegistrationClaimRefusal names why BeginClaudeRegistrationAfter
// refused, from the Registry exactly as that refused claim saw it. The
// unconditional claim shares its target check and nothing else, so it failing
// on a copy means the activation itself is no longer this helper's; otherwise
// the registrationGeneration moved: to this helper's own generation under a
// different session (competing), or to another one (newer).
func claudeRegistrationClaimRefusal(reg *coremetadata.Registry, bootstrap claudeEndpointBootstrap, mutator coremetadata.Mutator) diagnostics.ClaudeRegistrationReason {
	authority := bootstrap.Registration.Authority
	probe := reg.Clone()
	if mutator.BeginClaudeRegistration(&probe, bootstrap.PaneUID, bootstrap.AgentUID, bootstrap.Generation, authority) != nil {
		return diagnostics.ClaudeRegistrationClaimRefusedActivation
	}
	if pane, _ := reg.Pane(bootstrap.PaneUID); pane.Status.Activation.Claude.RegistrationGeneration == authority.RegistrationGeneration {
		return diagnostics.ClaudeRegistrationClaimRefusedCompeting
	}
	return diagnostics.ClaudeRegistrationClaimRefusedNewer
}

// claudeRegistrationTransactionReason classifies a failed claim-and-record
// transaction. The callback's own refusal comes back unchanged. entered says
// whether the Store ran the callback: once it did, only the Store's
// validation and durable write remain to fail; before it, the lock or the
// degraded-Registry gate refused.
//
// lock-acquire-failed is the one fallback: the callback never ran and the
// Store error is neither a lock timeout nor a degraded Registry. That is a
// failed lock acquisition, or a locked Registry read or recovery inspection
// failure the Store did not classify as degraded.
func claudeRegistrationTransactionReason(err error, entered bool) diagnostics.ClaudeRegistrationReason {
	var refusal *claudeRegistrationRefusal
	switch {
	case errors.As(err, &refusal):
		return refusal.reason
	case entered:
		return diagnostics.ClaudeRegistrationRegistryWriteFailed
	case errors.Is(err, intmetadata.ErrLockTimeout):
		return diagnostics.ClaudeRegistrationLockTimeout
	case errors.Is(err, intmetadata.ErrRegistryDegraded), errors.Is(err, intmetadata.ErrMalformedRegistry),
		errors.Is(err, intmetadata.ErrRegistryStateLost), errors.Is(err, intmetadata.ErrRegistryPermission):
		return diagnostics.ClaudeRegistrationRegistryDegraded
	default:
		return diagnostics.ClaudeRegistrationLockAcquireFailed
	}
}

// claudeLeaseReadinessConn is the part of an accepted lease connection the
// readiness answer uses.
type claudeLeaseReadinessConn interface {
	SetWriteDeadline(time.Time) error
	Write([]byte) (int, error)
	Close() error
}

// answerClaudeLeaseReadiness evaluates current() before arming any deadline, so
// a slow check delays the answer instead of cancelling it. A connection closed
// without the byte therefore means the helper judged its lease not current.
func answerClaudeLeaseReadiness(connection claudeLeaseReadinessConn, current func() bool, now func() time.Time) {
	defer connection.Close()
	if !current() {
		return
	}
	_ = connection.SetWriteDeadline(now().Add(claudeEndpointReadinessWriteDeadline))
	_, _ = connection.Write([]byte{1})
}

// claudeProbeOutcome separates a peer that did not answer within a client bound
// from one whose lease is actually stale or absent, so a refusal can say which.
type claudeProbeOutcome = claudeadapter.ProbeOutcome

const (
	claudeProbeReady       = claudeadapter.ProbeReady
	claudeProbeStale       = claudeadapter.ProbeStale
	claudeProbeUnanswered  = claudeadapter.ProbeUnanswered
	claudeProbeUnqualified = claudeadapter.ProbeUnqualified
)

// claudeProbeWaitOutcome classifies a failed bounded wait: only an expired bound
// is unanswered; EOF, refusal, and every other error are stale.
func claudeProbeWaitOutcome(err error) claudeProbeOutcome {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return claudeProbeUnanswered
	}
	return claudeProbeStale
}

func probeClaudeRegistrationLease(registryPath string, route coremetadata.AgentRouteRef) bool {
	return classifyClaudeRegistrationLease(registryPath, route) == claudeProbeReady
}

// classifyClaudeRegistrationLease checks process identity and sockets before any
// bounded wait, so a dead peer is refused as stale without spending a bound.
func classifyClaudeRegistrationLease(registryPath string, route coremetadata.AgentRouteRef) claudeProbeOutcome {
	return claudeadapter.ClassifyRegistrationLease(registryPath, route)
}

// classifyClaudeRegistrationLeaseStep is classifyClaudeRegistrationLease that
// also names the step which decided a failed outcome.
func classifyClaudeRegistrationLeaseStep(registryPath string, route coremetadata.AgentRouteRef) (claudeProbeOutcome, claudeadapter.LeaseStep) {
	return claudeadapter.ClassifyRegistrationLeaseStep(registryPath, route)
}

func probeClaudeCoordinationEligibility(registryPath string, route coremetadata.AgentRouteRef) bool {
	return classifyClaudeCoordinationEligibility(registryPath, route) == claudeProbeReady
}

// classifyClaudeCoordinationEligibility reports the lease probe's own outcome
// when it fails, so a lease failure is never reported as unqualified.
func classifyClaudeCoordinationEligibility(registryPath string, route coremetadata.AgentRouteRef) claudeProbeOutcome {
	return claudeadapter.ClassifyCoordinationEligibility(registryPath, route)
}

type claudeSocketIdentity = claudeadapter.SocketIdentity
