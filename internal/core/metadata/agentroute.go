package metadata

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

// ProviderAuthorityRef is a sealed union. Each adapter owns its authority
// namespace; no common epoch or nullable bag of provider fields exists.
type ProviderAuthorityRef interface {
	Provider() string
	providerAuthority()
	sameAuthority(ProviderAuthorityRef) bool
}

// AgentRouteRef addresses one stable Agent activation. It contains identity
// only, never a provider address or credential. Construct it from Registry
// evidence, then let the adapter revalidate its live authority before use.
type AgentRouteRef struct {
	AgentUID   string
	PaneUID    string
	Generation string
	authority  ProviderAuthorityRef
}

func (r AgentRouteRef) Authority() ProviderAuthorityRef { return r.authority }

// Incarnation is the non-secret, provider-neutral route incarnation which
// writers put in durable coordination records. It follows the provider
// conversation: a digest of the Claude SessionID alone, or one fixed value for
// every Codex activation (whose thread is already fixed by the Agent's
// activation generation). It does not follow helper, registration, or process
// lifetime, so a same-session SessionStart re-registration or a Codex
// reconnect keeps it. A replaced helper, registration, or provider process is
// refused by the authority fences (claudeCoordinationTarget.matches,
// claudeCoordinationSocket, (*liveClaudeDialogueBroker).Current /proc checks,
// claudeQualificationEvidence.valid explicit fields, and AgentRouteRef.Same),
// not by this value. Consumers compare the opaque value only.
func (r AgentRouteRef) Incarnation() string {
	if r.authority == nil {
		return ""
	}
	var material string
	switch authority := r.authority.(type) {
	case CodexRouteAuthority:
		if authority.ThreadID == "" || !authority.Authority.Valid() {
			return ""
		}
		material = "codex-session"
	case CodexProcessRouteEvidence:
		if !authority.Valid() {
			return ""
		}
		material = "codex-session"
	case AntigravityProcessRouteEvidence:
		if !authority.Valid() {
			return ""
		}
		material = "antigravity-session\x00" + authority.SessionID
	case ClaudeAuthorityRef:
		if !authority.Valid() {
			return ""
		}
		material = "claude-session\x00" + authority.SessionID
	default:
		return ""
	}
	digest := sha256.Sum256([]byte(material))
	return fmt.Sprintf("route-%x", digest[:18])
}

// SessionIncarnation is the session-scoped route incarnation. It is the same
// value as Incarnation.
func (r AgentRouteRef) SessionIncarnation() string { return r.Incarnation() }

// FullIncarnation is a digest of the complete typed authority. It is what
// earlier builds wrote as the route incarnation; readers still accept it
// through AcceptsIncarnation, and writers no longer emit it. It uses a
// separate material domain, so it never equals Incarnation.
func (r AgentRouteRef) FullIncarnation() string {
	if r.authority == nil {
		return ""
	}
	var material string
	switch authority := r.authority.(type) {
	case CodexRouteAuthority:
		if authority.ThreadID == "" || !authority.Authority.Valid() {
			return ""
		}
		material = fmt.Sprintf("codex\x00%s\x00%s\x00%s\x00%s\x00%d\x00%d", authority.ThreadID,
			authority.Authority.StateDomainID, authority.Authority.EndpointGenerationID,
			authority.Authority.BrokerRuntimeID, authority.Authority.ConnectionEpoch, authority.Authority.BindingEpoch)
	case CodexProcessRouteEvidence:
		if !authority.Valid() {
			return ""
		}
		material = fmt.Sprintf("codex-process\x00%s\x00%s\x00%s\x00%s\x00%d\x00%d\x00%s\x00%d\x00%d\x00%s", authority.HostInstance, authority.Generation, authority.ThreadID, authority.Connection, authority.Process.PID, authority.Process.OwnerUID, authority.Process.Start, authority.HostProcess.PID, authority.HostProcess.OwnerUID, authority.HostProcess.Start)
	case AntigravityProcessRouteEvidence:
		// No earlier build wrote a full-authority digest for this provider.
		return ""
	case ClaudeAuthorityRef:
		if !authority.Valid() {
			return ""
		}
		material = fmt.Sprintf("claude\x00%s\x00%d\x00%d\x00%s\x00%s\x00%d\x00%d\x00%s", authority.SessionID,
			authority.Process.PID, authority.Process.OwnerUID, authority.Process.Start, authority.RegistrationGeneration,
			authority.LeaseProcess.PID, authority.LeaseProcess.OwnerUID, authority.LeaseProcess.Start)
	default:
		return ""
	}
	digest := sha256.Sum256([]byte(material))
	return fmt.Sprintf("route-%x", digest[:18])
}

// AcceptsIncarnation is the one reader-side test of a stored incarnation. It
// accepts the session-scoped value writers emit and the full-authority digest
// earlier builds wrote. A replaced helper or provider process is refused by
// the authority fences, not by this value.
func (r AgentRouteRef) AcceptsIncarnation(value string) bool {
	return value != "" && (value == r.FullIncarnation() || value == r.Incarnation())
}

func (r AgentRouteRef) Same(other AgentRouteRef) bool {
	return r.AgentUID != "" && r.PaneUID != "" && r.Generation != "" && r.authority != nil &&
		r.AgentUID == other.AgentUID && r.PaneUID == other.PaneUID && r.Generation == other.Generation &&
		r.authority.sameAuthority(other.authority)
}

// CodexRouteAuthority consumes the existing composite authority unchanged.
// It has no ownership of app-server lifecycle, upgrades, or epoch allocation.
type CodexRouteAuthority struct {
	ThreadID  string
	Authority CodexAuthorityRef
}

func (CodexRouteAuthority) Provider() string   { return "codex" }
func (CodexRouteAuthority) providerAuthority() {}
func (a CodexRouteAuthority) sameAuthority(other ProviderAuthorityRef) bool {
	b, ok := other.(CodexRouteAuthority)
	return ok && a.ThreadID != "" && a.ThreadID == b.ThreadID && a.Authority.Authorizes(b.Authority)
}

// ProcessIdentity uses the kernel's process birth identity, not a PID alone.
// Start is OS-qualified and includes the boot identity where birth is relative.
type ProcessIdentity struct {
	PID      int    `json:"pid"`
	OwnerUID uint32 `json:"ownerUID"`
	Start    string `json:"start"`
}

func (p ProcessIdentity) Valid() bool {
	return p.PID > 0 && p.Start != "" && len(p.Start) <= 160 && !strings.ContainsAny(p.Start, "\r\n\x00")
}

// ClaudeAuthorityRef has a session/process/registration lease namespace, not
// Codex connection or binding epochs. LeaseProcess is the private helper which
// retains the actual endpoint and credential only in its memory.
type ClaudeAuthorityRef struct {
	SessionID              string          `json:"sessionId"`
	Process                ProcessIdentity `json:"process"`
	RegistrationGeneration string          `json:"registrationGeneration"`
	LeaseProcess           ProcessIdentity `json:"leaseProcess"`
}

func (ClaudeAuthorityRef) Provider() string   { return "claude" }
func (ClaudeAuthorityRef) providerAuthority() {}
func (a ClaudeAuthorityRef) Valid() bool {
	return ValidCodexIdentityToken(a.SessionID) && a.Process.Valid() &&
		ValidCodexIdentityToken(a.RegistrationGeneration) && a.LeaseProcess.Valid()
}
func (a ClaudeAuthorityRef) sameAuthority(other ProviderAuthorityRef) bool {
	b, ok := other.(ClaudeAuthorityRef)
	return ok && a.Valid() && b.Valid() && a == b
}

// ResolveAgentRoute uses only exact managed ownership. Runtime liveness remains
// adapter evidence; a Registry snapshot alone never proves a live endpoint.
func ResolveAgentRoute(reg Registry, agentUID string) (AgentRouteRef, string) {
	return resolveAgentRoute(reg, agentUID, true)
}

// ClaudeProcessRouteEvidence is non-durable host evidence. The verifier must
// prove its host instance and exact owned process birth, generation and session
// against the live Handle. A self-asserted payload is never sufficient.
type ClaudeProcessRouteEvidence struct {
	HostInstance, PaneUID, Generation, SessionID string
	Process, HostProcess                         ProcessIdentity
	Registration                                 ClaudeRegistration
}

// ResolveProcessClaudeRoute is an internal process-only seam. Public callers
// keep ResolveAgentRoute's tmux requirement until foreground activation.
func ResolveProcessClaudeRoute(reg Registry, agentUID string, evidence ClaudeProcessRouteEvidence,
	verify func(ClaudeProcessRouteEvidence) bool) (AgentRouteRef, string) {
	refused := func() (AgentRouteRef, string) { return AgentRouteRef{}, "process Claude authority is unavailable" }
	pane, ok := reg.Pane(evidence.PaneUID)
	if !ok || pane.Status.Activation.Process == nil {
		return refused()
	}
	binding := pane.Status.Activation.Process.Binding
	activation, provider, current := reg.CurrentProcessActivation(binding)
	agent, _ := reg.Agent(agentUID)
	authority := evidence.Registration.Authority
	if !current || provider != "claude" || agent == nil || agent.Status.Phase != PhaseRunning || binding.AgentUID != agentUID ||
		!processClaudeEvidenceMatches(binding, activation, evidence) || !processClaudeSessionMatches(pane.Status.ProcessSession, binding, evidence.SessionID, false) ||
		verify == nil || !verify(evidence) {
		return refused()
	}
	return AgentRouteRef{AgentUID: agentUID, PaneUID: evidence.PaneUID, Generation: evidence.Generation, authority: authority}, ""

}

func processClaudeEvidenceMatches(binding ProcessBinding, activation ProcessActivation, e ClaudeProcessRouteEvidence) bool {
	a := e.Registration.Authority
	return e.HostInstance == binding.HostInstanceID && e.Generation == binding.Generation && e.Process == activation.Child && e.HostProcess == activation.HostProcess &&
		e.Registration.Ready && a.Valid() && a.Process == e.Process && a.SessionID == e.SessionID
}

func processClaudeSessionMatches(session *ProcessSessionRecord, binding ProcessBinding, sessionID string, allowReserved bool) bool {
	return session != nil && session.Provider == "claude" && session.Binding == binding && (session.SessionID == sessionID || (allowReserved && session.SessionID == ""))
}

// CodexProcessRouteEvidence is a non-durable authority for one dedicated
// host child. It never borrows the shared broker's composite epochs.
type CodexProcessRouteEvidence struct {
	HostInstance, PaneUID, Generation, ThreadID, Connection string
	Process, HostProcess                                    ProcessIdentity
}

func (CodexProcessRouteEvidence) Provider() string   { return "codex" }
func (CodexProcessRouteEvidence) providerAuthority() {}
func (e CodexProcessRouteEvidence) Valid() bool {
	return e.HostInstance != "" && e.PaneUID != "" && e.Generation != "" && ValidCodexIdentityToken(e.ThreadID) && e.Connection != "" && e.Process.Valid() && e.HostProcess.Valid()
}
func (e CodexProcessRouteEvidence) sameAuthority(other ProviderAuthorityRef) bool {
	b, ok := other.(CodexProcessRouteEvidence)
	return ok && e.Valid() && b.Valid() && e == b
}

// ResolveProcessCodexRoute is internal preparation. Registry ownership and a
// live exact Handle proof are both required; the public resolver stays tmux-only.
func ResolveProcessCodexRoute(reg Registry, agentUID string, e CodexProcessRouteEvidence, verify func(CodexProcessRouteEvidence) bool) (AgentRouteRef, string) {
	refused := func() (AgentRouteRef, string) { return AgentRouteRef{}, "process Codex authority is unavailable" }
	pane, ok := reg.Pane(e.PaneUID)
	if !ok || pane.Status.Activation.Process == nil || !e.Valid() {
		return refused()
	}
	binding := pane.Status.Activation.Process.Binding
	activation, provider, current := reg.CurrentProcessActivation(binding)
	agent, found := reg.Agent(agentUID)
	expected := CodexProcessRouteEvidence{HostInstance: binding.HostInstanceID, PaneUID: binding.PaneUID, Generation: binding.Generation, ThreadID: e.ThreadID, Connection: binding.OperationID, Process: activation.Child, HostProcess: activation.HostProcess}
	if !current || !found || provider != "codex" || agent.Status.Phase != PhaseRunning || binding.AgentUID != agentUID ||
		expected != e ||
		!processActivationSessionMatches(pane.Status.ProcessSession, binding, "codex", e.ThreadID, false) || verify == nil || !verify(e) {
		return refused()
	}

	return AgentRouteRef{AgentUID: agentUID, PaneUID: e.PaneUID, Generation: e.Generation, authority: e}, ""
}

// AntigravityProcessRouteEvidence is a non-durable authority for the ACP session
// of one dedicated host child.
type AntigravityProcessRouteEvidence struct {
	HostInstance, PaneUID, Generation, SessionID, Connection string
	Process, HostProcess                                     ProcessIdentity
}

func (AntigravityProcessRouteEvidence) Provider() string   { return "antigravity" }
func (AntigravityProcessRouteEvidence) providerAuthority() {}
func (e AntigravityProcessRouteEvidence) Valid() bool {
	return e.HostInstance != "" && e.PaneUID != "" && e.Generation != "" && e.SessionID != "" && e.Connection != "" && e.Process.Valid() && e.HostProcess.Valid()
}
func (e AntigravityProcessRouteEvidence) sameAuthority(other ProviderAuthorityRef) bool {
	b, ok := other.(AntigravityProcessRouteEvidence)
	return ok && e.Valid() && e == b
}

// ResolveProcessAntigravityRoute reads the one current activation of a process
// Antigravity Agent and requires verify, a check with its live host, to accept
// it. An Antigravity Agent in tmux has no route.
func ResolveProcessAntigravityRoute(reg Registry, agentUID string, verify func(AntigravityProcessRouteEvidence, ProcessBinding) bool) (AgentRouteRef, string) {
	refused := func() (AgentRouteRef, string) {
		return AgentRouteRef{}, "process Antigravity authority is unavailable"
	}
	agent, found := reg.Agent(agentUID)
	if !found || agent.Status.Phase != PhaseRunning {
		return refused()
	}
	pane, found := reg.Pane(agent.Status.PaneRef)
	if found && pane.Spec.Runtime.EffectiveKind() == RuntimeTmux {
		return AgentRouteRef{}, "Antigravity Agent messages require the process host"
	}
	if !found || pane.Status.Activation.Process == nil || pane.Status.ProcessSession == nil {
		return refused()
	}
	binding, session := pane.Status.Activation.Process.Binding, pane.Status.ProcessSession.SessionID
	activation, provider, current := reg.CurrentProcessActivation(binding)
	e := AntigravityProcessRouteEvidence{HostInstance: binding.HostInstanceID, PaneUID: pane.Metadata.UID, Generation: binding.Generation, SessionID: session, Connection: binding.OperationID, Process: activation.Child, HostProcess: activation.HostProcess}
	if !current || provider != "antigravity" || binding.AgentUID != agentUID || binding.PaneUID != e.PaneUID || !e.Valid() ||
		!processActivationSessionMatches(pane.Status.ProcessSession, binding, provider, session, false) || verify == nil || !verify(e, binding) {
		return refused()
	}
	return AgentRouteRef{AgentUID: agentUID, PaneUID: e.PaneUID, Generation: e.Generation, authority: e}, ""
}

// CodexCompositeAuthorityUnavailableReason is the route refusal a Codex Agent
// without a current composite authority produces. It is exported so the
// message path can recognize the one reason worth explaining further without
// re-spelling it.
const CodexCompositeAuthorityUnavailableReason = "Codex composite authority is unavailable"

func resolveAgentRoute(reg Registry, agentUID string, requireRuntime bool) (AgentRouteRef, string) {
	agent, ok := reg.Agent(agentUID)
	if !ok || agent.Status.Phase != PhaseRunning || agent.Status.PaneRef == "" {
		return AgentRouteRef{}, "no current Running Agent activation"
	}
	pane, ok := reg.Pane(agent.Status.PaneRef)
	if !ok || pane.Spec.Role != PaneRoleAgent || pane.Metadata.OwnerRef == nil ||
		pane.Metadata.OwnerRef.Kind != KindAgent || pane.Metadata.OwnerRef.UID != agentUID ||
		pane.Status.Activation.AgentUID != agentUID {
		return AgentRouteRef{}, "managed activation ownership mismatch"
	}
	activation := pane.Status.Activation
	if activation.Generation == "" || (requireRuntime && activation.RuntimeID == "") {
		return AgentRouteRef{}, "managed activation identity is incomplete"
	}
	ref := AgentRouteRef{AgentUID: agentUID, PaneUID: pane.Metadata.UID, Generation: activation.Generation}
	switch agent.Spec.Provider {
	case "codex":
		binding := activation.Codex
		durable := agent.Status.SessionRef
		if binding == nil || binding.Authority == nil || !binding.Authority.Valid() || binding.ThreadID == "" ||
			durable == nil || durable.Provider != "codex" || durable.Codex == nil || durable.Codex.ThreadID != binding.ThreadID ||
			durable.Codex.Endpoint == nil || !durable.Codex.Endpoint.Same(binding.Authority.Endpoint()) {
			return AgentRouteRef{}, CodexCompositeAuthorityUnavailableReason
		}
		ref.authority = CodexRouteAuthority{ThreadID: binding.ThreadID, Authority: *binding.Authority}
	case "claude":
		binding := activation.Claude
		if binding == nil || binding.Registration == nil || !binding.Registration.Authority.Valid() ||
			binding.RegistrationGeneration != binding.Registration.Authority.RegistrationGeneration ||
			binding.RegistrationSessionID != binding.Registration.Authority.SessionID ||
			binding.Process != binding.Registration.Authority.Process || !binding.Registration.Ready {
			return AgentRouteRef{}, ClaudeRegistrationUnavailableReason
		}
		ref.authority = binding.Registration.Authority
	default:
		return AgentRouteRef{}, "provider has no endpoint adapter"
	}
	return ref, ""
}
