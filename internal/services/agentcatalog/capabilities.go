// Package agentcatalog shares read-only provider and Agent projections between CLI and SDK.
package agentcatalog

import (
	"context"
	"slices"
	"strings"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	claude "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

type Probes struct {
	Lease         func(string, coremetadata.AgentRouteRef) bool
	Qualification func(string, coremetadata.AgentRouteRef) bool
	ProcessAlive  func(coremetadata.ProcessIdentity) bool
	// ProcessRoute proves a process Claude's route with its live host. The
	// Registry alone never resolves one: a process Pane has no tmux runtime.
	ProcessRoute func(string, coremetadata.Registry, coremetadata.Agent) (coremetadata.AgentRouteRef, string)
}

func DefaultProbes() Probes {
	return Probes{Lease: claude.RegistrationLease, Qualification: claude.CoordinationEligible, ProcessAlive: ProcessAlive, ProcessRoute: ProcessClaudeRoute}
}

// ProcessClaudeRoute is the route proof an SDK message send makes.
func ProcessClaudeRoute(registryPath string, registry coremetadata.Registry, agent coremetadata.Agent) (coremetadata.AgentRouteRef, string) {
	return agentmessages.ResolveProcessClaude(context.Background(), registryPath, registry, agent)
}
func ProcessAlive(process coremetadata.ProcessIdentity) bool {
	if !process.Valid() {
		return false
	}
	observed, _, err := localipc.Process(process.PID)
	return err == nil && observed == process
}
func (p Probes) Project(registry coremetadata.Registry, agent coremetadata.Agent, provider aiprovider.ID, registryPath string) Capabilities {
	projection := Exact(registry, agent, provider)
	if provider == aiprovider.Claude {
		route, reason := p.claudeRoute(registry, agent, registryPath)
		projection.Runtime.Coordination = p.coordination(registry, agent, registryPath, route, reason)
		sourceReady := reason == "" && registryPath != "" && p.Lease(registryPath, route)
		for i := range projection.Capabilities {
			e := &projection.Capabilities[i]
			if e.Action != "message.send" && e.Action != "message.status" {
				continue
			}
			e.Available = &sourceReady
			e.Evidence = "local-registration-lease"
			if sourceReady {
				e.Reason = "exact Claude source registration lease is ready"
			} else {
				e.Reason = "exact Claude source registration lease is stale or unavailable"
			}
		}
	}
	return projection
}

type Capabilities struct {
	Provider     aiprovider.ID `json:"provider"`
	Agent        *Agent        `json:"agent,omitempty"`
	Runtime      *Runtime      `json:"runtimeEligibility,omitempty"`
	Capabilities []Capability  `json:"capabilities"`
}

type Agent struct {
	UID   string                  `json:"uid"`
	Name  string                  `json:"name"`
	Phase coremetadata.AgentPhase `json:"phase"`
}

type Runtime struct {
	Ready                bool          `json:"registryReady"`
	Evidence             string        `json:"evidence"`
	LiveVerified         bool          `json:"liveVerified"`
	Reason               string        `json:"reason"`
	PaneUID              string        `json:"paneUID,omitempty"`
	PaneRuntimeID        string        `json:"paneRuntimeID,omitempty"`
	ActivationGeneration string        `json:"activationGeneration,omitempty"`
	RouteIncarnation     string        `json:"routeIncarnation,omitempty"`
	StateDomainID        string        `json:"stateDomainID,omitempty"`
	EndpointGenerationID string        `json:"endpointGenerationID,omitempty"`
	BrokerRuntimeID      string        `json:"brokerRuntimeID,omitempty"`
	ConnectionEpoch      uint64        `json:"connectionEpoch,omitempty"`
	BindingEpoch         uint64        `json:"bindingEpoch,omitempty"`
	Coordination         *Coordination `json:"coordination,omitempty"`
}

type Coordination struct {
	Eligible bool   `json:"eligible"`
	Evidence string `json:"evidence"`
	Reason   string `json:"reason"`
	Recovery string `json:"recovery,omitempty"`
}

type Capability struct {
	Action              string                         `json:"action"`
	Group               string                         `json:"group"`
	Callable            bool                           `json:"callable"`
	Mode                aiprovider.AgentSupportMode    `json:"mode"`
	CompletionPrecision aiprovider.CompletionPrecision `json:"completionPrecision"`
	Available           *bool                          `json:"available,omitempty"`
	Evidence            string                         `json:"evidence,omitempty"`
	Reason              string                         `json:"reason,omitempty"`
}

func Static(provider aiprovider.ID) Capabilities {
	projection := Capabilities{Provider: provider}
	for _, action := range aiprovider.AgentActions() {
		_, cell, ok := aiprovider.LookupAgentCapability(action.ID, provider)
		if !ok {
			continue
		}
		projection.Capabilities = append(projection.Capabilities, Capability{
			Action: action.ID, Group: action.Group, Callable: action.Callable,
			Mode: cell.Mode, CompletionPrecision: cell.CompletionPrecision,
		})
	}
	return projection
}

func Exact(registry coremetadata.Registry, agent coremetadata.Agent, provider aiprovider.ID) Capabilities {
	projection := Static(provider)
	projection.Agent = &Agent{UID: agent.Metadata.UID, Name: agent.Metadata.Name, Phase: agent.Status.Phase}
	runtime := RuntimeEligibility(registry, agent)
	projection.Runtime = &runtime
	for i := range projection.Capabilities {
		available, reason := ActionEligibility(registry, agent, projection.Capabilities[i].Action, projection.Capabilities[i].Mode)
		projection.Capabilities[i].Available = &available
		projection.Capabilities[i].Evidence = "registry"
		projection.Capabilities[i].Reason = reason
	}
	return projection
}

func RuntimeEligibility(registry coremetadata.Registry, agent coremetadata.Agent) Runtime {
	runtime := Runtime{Evidence: "registry", Reason: "agent has no current Running Pane binding"}
	if agent.Status.Phase != coremetadata.PhaseRunning || strings.TrimSpace(agent.Status.PaneRef) == "" {
		return runtime
	}
	pane, ok := registry.Pane(agent.Status.PaneRef)
	if !ok || pane.Metadata.OwnerRef == nil || pane.Metadata.OwnerRef.Kind != coremetadata.KindAgent || pane.Metadata.OwnerRef.UID != agent.Metadata.UID {
		runtime.Reason = "current Pane ownership is not exact"
		return runtime
	}
	runtime.PaneUID = pane.Metadata.UID
	runtime.PaneRuntimeID = pane.Status.Activation.RuntimeID
	runtime.ActivationGeneration = pane.Status.Activation.Generation
	if pane.Spec.Runtime.EffectiveKind() == coremetadata.RuntimeProcess {
		if !currentProcessActivation(registry, agent, *pane) {
			runtime.Reason = "current Pane activation identity is incomplete"
			return runtime
		}
		runtime.Ready = true
		runtime.Reason = "current Registry activation is ready; mutating commands revalidate live provider authority"
		return runtime
	}
	if runtime.PaneRuntimeID == "" || runtime.ActivationGeneration == "" || pane.Status.Activation.AgentUID != agent.Metadata.UID {
		runtime.Reason = "current Pane activation identity is incomplete"
		return runtime
	}
	runtime.Ready = true
	runtime.Reason = "current Registry activation is ready; mutating commands revalidate live provider authority"
	if route, reason := coremetadata.ResolveAgentRoute(registry, agent.Metadata.UID); reason == "" {
		runtime.RouteIncarnation = route.Incarnation()
	}
	if pane.Status.Activation.Codex != nil && pane.Status.Activation.Codex.Authority != nil {
		authority := pane.Status.Activation.Codex.Authority
		runtime.StateDomainID = authority.StateDomainID
		runtime.EndpointGenerationID = authority.EndpointGenerationID
		runtime.BrokerRuntimeID = authority.BrokerRuntimeID
		runtime.ConnectionEpoch = authority.ConnectionEpoch
		runtime.BindingEpoch = authority.BindingEpoch
	}
	return runtime
}

func ActionEligibility(registry coremetadata.Registry, agent coremetadata.Agent, action string, mode aiprovider.AgentSupportMode) (bool, string) {
	if mode == aiprovider.SupportUnsupported {
		return false, "unsupported by provider"
	}
	if aiprovider.IsACP(agent.Spec.Provider) {
		switch action {
		case "stop", "mark-offline", "relaunch", "turn.start", "turn.steer", "turn.deliver", "turn.interrupt",
			"question.list", "question.answer", "message.send", "message.status":
			return acpProcessEligibility(registry, agent, action)
		case "sessions.list":
			return true, "recorded conversations need no live Agent"
		}
	}
	if strings.HasPrefix(action, "integrate.") || strings.HasPrefix(action, "app-server.") || action == "usage" {
		return true, "action is not bound to one Agent runtime"
	}
	switch action {
	case "status.set":
		if agent.Status.Phase != coremetadata.PhaseRunning || strings.TrimSpace(agent.Status.PaneRef) == "" {
			return false, "requires a Running Agent with a current managed Pane"
		}
	case "stop":
		pane, ok := registry.Pane(agent.Status.PaneRef)
		if !ok || pane.Spec.Runtime.EffectiveKind() != coremetadata.RuntimeProcess || pane.Status.ProcessSession == nil {
			return false, "requires a process Agent"
		}
		if pane.Status.Activation.IsZero() && agent.Status.Phase == coremetadata.PhaseOffline && coremetadata.MatchesProcessWait(pane.Status.ProcessSession.Binding, pane.Status.LastTermination) && coremetadata.SameProcessWait(pane.Status.LastTermination, agent.Status.LastTermination) {
			return true, "exact process Wait is already recorded"
		}
		if pane.Status.Activation.Process == nil || agent.Status.Phase != coremetadata.PhaseRunning {
			return false, "requires a live process owner or exact stopped Wait evidence"
		}
		return true, "exact process generation requires durable Wait confirmation"
	case "resume":
		if !slices.Contains([]coremetadata.AgentPhase{coremetadata.PhaseOffline, coremetadata.PhaseFailed}, agent.Status.Phase) {
			return false, "requires an Offline or Failed Agent"
		}
		if agent.Status.SessionRef == nil || agent.Status.SessionRef.Provider != agent.Spec.Provider || agent.Status.SessionRef.ConversationID() == "" {
			return false, "provider conversation identity is unavailable"
		}
	case "persona.attach", "persona.detach", "relaunch":
		if agent.Status.Phase != coremetadata.PhaseRunning && !slices.Contains([]coremetadata.AgentPhase{coremetadata.PhaseOffline, coremetadata.PhaseFailed}, agent.Status.Phase) {
			return false, "requires a Running, Offline, or Failed Agent"
		}
		if agent.Status.SessionRef == nil || agent.Status.SessionRef.ConversationID() == "" {
			return false, "provider conversation identity is unavailable"
		}
	case "review":
		if reason := ReviewReason(registry, agent); reason != "" {
			return false, reason
		}
	case "message.send", "message.status":
		if _, reason := coremetadata.ResolveAgentRoute(registry, agent.Metadata.UID); reason != "" {
			return false, reason
		}
	case "wait.idle":
		if reason := ActivationReason(registry, agent); reason != "" {
			return false, reason
		}
	default:
		if mode == aiprovider.SupportNativeExact {
			if reason := ControlReason(registry, agent); reason != "" {
				return false, reason
			}
		}
	}
	return true, "eligible from current Registry evidence"
}

func providerLabel(a coremetadata.Agent) string {
	if provider, ok := aiprovider.Lookup(a.Spec.Provider); ok {
		return provider.DisplayName
	}
	return a.Spec.Provider
}

// The ACP host owns a generation and a session, not a Codex broker epoch.
// This reports only Registry evidence; commands still check the live owner.
func acpProcessEligibility(reg coremetadata.Registry, a coremetadata.Agent, action string) (bool, string) {
	pane, ambiguous := mutationruntime.ProcessAgentPane(reg, a.Metadata.UID)
	if ambiguous || pane == nil || pane.Metadata.UID != a.Status.PaneRef || pane.Status.ProcessSession == nil {
		return false, "requires an exact " + providerLabel(a) + " process Pane"
	}
	record := pane.Status.ProcessSession
	b := record.Binding
	if record.Provider != a.Spec.Provider || b.AgentUID != a.Metadata.UID || b.PaneUID != pane.Metadata.UID {
		return false, "process session binding does not match the Agent"
	}
	if action == "question.list" && a.Status.Phase != coremetadata.PhaseRunning {
		return true, "saved question history needs no current process generation"
	}
	offline := a.Status.Phase == coremetadata.PhaseOffline && pane.Status.Activation.IsZero()
	waited := offline && coremetadata.MatchesProcessWait(b, pane.Status.LastTermination) && coremetadata.SameProcessWait(pane.Status.LastTermination, a.Status.LastTermination)
	current := a.Status.Phase == coremetadata.PhaseRunning && currentProcessActivation(reg, a, *pane)
	if action == "stop" {
		if waited {
			return true, "exact process Wait is already recorded"
		}
		if current {
			return true, "exact process generation requires durable Wait confirmation"
		}
		return false, "requires a live process owner or exact stopped Wait evidence"
	}
	lost := reg.ProcessHostLostOffline(pane.Metadata.UID)
	if action == "mark-offline" && lost {
		return true, "lost process host already retired"
	}
	if !aiprovider.ValidAntigravityConversationID(record.SessionID) || record.ConnectionID == "" || record.ConnectionID != b.OperationID {
		return false, "requires a recorded ACP session on this generation"
	}
	if action == "mark-offline" && current {
		return true, "execution requires proof that both owner and child are absent"
	}
	if ref := a.Status.SessionRef; ref != nil && (ref.Provider != record.Provider || ref.ConversationID() != record.SessionID) {
		return false, "ACP session does not match the durable conversation"
	}
	if action == "relaunch" && (waited || lost) && record.ResumeState == coremetadata.ProcessResumable {
		return true, "recorded ACP session can be loaded by a new owner"
	}
	if !current {
		return false, "requires a current " + providerLabel(a) + " process generation"
	}
	if (action == "turn.interrupt" || action == "turn.steer") && record.TurnID == "" {
		return false, "requires an active process turn"
	}
	if action == "turn.start" && record.TurnID != "" {
		return false, "a process turn is already active"
	}
	return true, "eligible from current Registry evidence"
}

func ActivationReason(registry coremetadata.Registry, agent coremetadata.Agent) string {
	if agent.Status.Phase != coremetadata.PhaseRunning || agent.Status.PaneRef == "" {
		return "requires a Running Agent with a current managed Pane"
	}
	pane, ok := registry.Pane(agent.Status.PaneRef)
	if ok && pane.Spec.Runtime.EffectiveKind() == coremetadata.RuntimeProcess {
		if currentProcessActivation(registry, agent, *pane) {
			return ""
		}
		return "managed Agent activation identity is incomplete"
	}
	if !ok || pane.Spec.Role != coremetadata.PaneRoleAgent || pane.Metadata.OwnerRef == nil ||
		pane.Metadata.OwnerRef.Kind != coremetadata.KindAgent || pane.Metadata.OwnerRef.UID != agent.Metadata.UID ||
		pane.Status.Activation.AgentUID != agent.Metadata.UID || pane.Status.Activation.Generation == "" || pane.Status.Activation.RuntimeID == "" {
		return "managed Agent activation identity is incomplete"
	}
	return ""
}

func currentProcessActivation(registry coremetadata.Registry, agent coremetadata.Agent, pane coremetadata.Pane) bool {
	if pane.Status.ProcessSession == nil {
		return false
	}
	binding := pane.Status.ProcessSession.Binding
	if binding.AgentUID != agent.Metadata.UID || binding.PaneUID != agent.Status.PaneRef {
		return false
	}
	_, provider, ok := registry.CurrentProcessActivation(binding)
	return ok && provider == agent.Spec.Provider && provider == pane.Status.ProcessSession.Provider
}

func ReviewReason(registry coremetadata.Registry, agent coremetadata.Agent) string {
	if agent.Status.Phase != coremetadata.PhaseRunning || agent.Status.PaneRef == "" {
		return "requires a Running Agent with a current managed Pane"
	}
	if agent.Status.SessionRef == nil || agent.Status.SessionRef.Provider != string(aiprovider.Codex) || agent.Status.SessionRef.Codex == nil || strings.TrimSpace(agent.Status.SessionRef.Codex.ThreadID) == "" {
		return "exact Codex thread identity is unavailable"
	}
	pane, ok := registry.Pane(agent.Status.PaneRef)
	if !ok || pane.Metadata.OwnerRef == nil || pane.Metadata.OwnerRef.Kind != coremetadata.KindAgent || pane.Metadata.OwnerRef.UID != agent.Metadata.UID || pane.Status.Activation.Generation == "" {
		return "exact managed Pane generation is unavailable"
	}
	return ""
}

func ControlReason(registry coremetadata.Registry, agent coremetadata.Agent) string {
	if reason := ReviewReason(registry, agent); reason != "" {
		return reason
	}
	pane, _ := registry.Pane(agent.Status.PaneRef)
	if pane.Spec.Runtime.EffectiveKind() == coremetadata.RuntimeProcess {
		// Process controls use the current owned process binding, not tmux's
		// broker epochs. This is Registry eligibility only; execution still
		// revalidates the live process authority.
		if agent.Spec.Provider != string(aiprovider.Codex) || !currentProcessActivation(registry, agent, *pane) {
			return "current process activation identity is unavailable"
		}
		if pane.Status.ProcessSession.ThreadID != agent.Status.SessionRef.Codex.ThreadID {
			return "process thread does not match the durable Agent thread"
		}
		return ""
	}
	if pane.Status.Activation.Codex == nil || pane.Status.Activation.Codex.Authority == nil || !pane.Status.Activation.Codex.Authority.Valid() {
		return "exact Codex connection and binding epoch is unavailable"
	}
	if pane.Status.Activation.Codex.ThreadID != agent.Status.SessionRef.Codex.ThreadID {
		return "Codex activation thread does not match the durable Agent thread"
	}
	if agent.Status.SessionRef.Codex.Endpoint == nil || !agent.Status.SessionRef.Codex.Endpoint.Same(pane.Status.Activation.Codex.Authority.Endpoint()) {
		return "Codex activation epoch does not match the durable endpoint"
	}
	return ""
}

// runningProcessClaude reports a Running Agent whose own Pane is a process Pane.
func runningProcessClaude(registry coremetadata.Registry, agent coremetadata.Agent) bool {
	if agent.Spec.Provider != string(aiprovider.Claude) || agent.Status.Phase != coremetadata.PhaseRunning {
		return false
	}
	pane, ok := registry.Pane(agent.Status.PaneRef)
	return ok && pane.Metadata.OwnerUID() == agent.Metadata.UID && pane.Spec.Runtime.EffectiveKind() == coremetadata.RuntimeProcess
}

func (p Probes) claudeRoute(registry coremetadata.Registry, agent coremetadata.Agent, registryPath string) (coremetadata.AgentRouteRef, string) {
	if runningProcessClaude(registry, agent) {
		return p.ProcessRoute(registryPath, registry, agent)
	}
	return coremetadata.ResolveAgentRoute(registry, agent.Metadata.UID)
}

func (p Probes) coordination(registry coremetadata.Registry, agent coremetadata.Agent, registryPath string, route coremetadata.AgentRouteRef, reason string) *Coordination {
	projection := &Coordination{Evidence: "local-registration-lease"}
	process := runningProcessClaude(registry, agent)
	if reason != "" {
		projection.Reason = reason
		projection.Recovery = claudeRouteNextAction(registry, agent, registryPath)
		if process {
			projection.Recovery = processClaudeNextAction(registry, agent)
			return projection
		}
		// A missing registration is three different situations with three
		// different next actions. Say which shape this is and what actually
		// re-registers it.
		if shape := p.RegistrationShape(registry, agent); reason == coremetadata.ClaudeRegistrationUnavailableReason && shape.Diagnosis() != "" {
			projection.Reason = reason + "; " + claudeRegistrationDiagnosis(agent, shape)
			projection.Recovery = claudeRegistrationNextAction(shape, agent.Metadata.UID)
		}
		return projection
	}
	if registryPath == "" || !p.Lease(registryPath, route) {
		projection.Reason = "Claude registration lease is stale or unavailable"
		projection.Recovery = claudeLeaseProbeNextAction(agent)
		if process {
			projection.Recovery = processClaudeNextAction(registry, agent)
		}
		return projection
	}
	if !p.Qualification(registryPath, route) {
		projection.Reason = "Claude coordination is unqualified for the exact running provider version"
		projection.Recovery = claudeUnqualifiedNextAction(agent)
		if process {
			projection.Reason = "process Claude did not confirm that it can receive a message"
			projection.Recovery = processClaudeNextAction(registry, agent)
		}
		return projection
	}
	projection.Eligible = true
	projection.Evidence = "helper-memory-exact-version-qualification"
	projection.Reason = "exact local registration and current-version qualification are ready for coordination delivery"
	if process {
		projection.Reason = "the live process host confirmed the current registration, and this Claude can receive messages"
	}
	return projection
}

// claudeRouteNextAction answers the route reasons that are not a missing
// registration: the Agent is not Running, or the Registry's own record of its
// activation does not hold together.
func claudeRouteNextAction(registry coremetadata.Registry, agent coremetadata.Agent, registryPath string) string {
	uid := agent.Metadata.UID
	switch agent.Status.Phase {
	case coremetadata.PhaseOffline, coremetadata.PhaseFailed:
		return claudeStoppedNextAction(registry, agent, registryPath)
	case coremetadata.PhaseRunning:
		return "read the recorded activation with projmux describe agent uid:" + uid + " -o json, then re-run projmux agent capabilities uid:" + uid + " -o json; do not end a session that still answers on this reading alone"
	default:
		return "wait until this Agent is Running, then re-run projmux agent capabilities uid:" + uid + " -o json"
	}
}

// claudeStoppedNextAction reads the records resume itself reads. A process
// Agent's conversation is in its Pane's process session, and its SessionRef can
// be empty; a tmux Agent's is in SessionRef. Resume requires a prompt for a
// process Claude and refuses one for a tmux Claude. A process Agent whose Pane
// row was deleted is still a process Agent when the deletion left evidence.
func claudeStoppedNextAction(registry coremetadata.Registry, agent coremetadata.Agent, registryPath string) string {
	uid := agent.Metadata.UID
	const replace = "this Agent is not running and has no recorded conversation to resume; create a replacement Agent"
	const continues = " continues the same Agent and conversation"
	resume := "this Agent is not running; projmux agent resume uid:" + uid
	check := "this Agent is not running and its record does not say that it can be resumed; projmux agent resume uid:" + uid + " --dry-run checks that and changes nothing"
	registry, deleted := mutationruntime.ProjectDeletedProcessPane(registry, registryPath, uid)
	pane, ambiguous := mutationruntime.ProcessAgentPane(registry, uid)
	if ambiguous || deleted == mutationruntime.DeletedProcessPaneUnproven {
		return check
	}
	if pane == nil {
		if agent.Status.SessionRef == nil || agent.Status.SessionRef.ConversationID() == "" {
			return replace
		}
		return resume + continues
	}
	session := pane.Status.ProcessSession
	switch {
	case session != nil && session.SessionID == "":
		return replace
	case session != nil && session.ResumeState == coremetadata.ProcessResumable:
		return resume + " -- <prompt>" + continues + ". If projmux get agents shows it as sleeping, send the message instead: it is held and wakes the Agent"
	default:
		return check
	}
}

// processClaudeNextAction answers a Running process Claude whose live host did
// not prove it. A host that is gone and one that is too busy to answer inside
// the fixed deadline look the same here, so it names the retry first. After
// that, mark-offline is safe to name: it refuses unless the host is gone. It
// also refuses an activation with no recorded conversation, which nothing can
// resume.
func processClaudeNextAction(registry coremetadata.Registry, agent coremetadata.Agent) string {
	uid := agent.Metadata.UID
	next := "re-run projmux agent capabilities uid:" + uid + " -o json after about a minute, because a busy host can miss the fixed deadline. If it still fails, "
	pane, ok := registry.Pane(agent.Status.PaneRef)
	if ok && pane.Status.ProcessSession != nil && pane.Status.ProcessSession.SessionID != "" && pane.Status.ProcessSession.ConnectionID == pane.Status.ProcessSession.Binding.OperationID {
		next += "run projmux agent mark-offline uid:" + uid + ", which refuses while the host or its Claude process is alive, and then projmux agent resume uid:" + uid + " -- <prompt> to continue the same conversation"
	} else {
		next += "read projmux describe agent uid:" + uid + " -o json; no conversation is recorded for this activation, so if its process is gone, create a replacement Agent"
	}
	return next + ". Do not end a session that still answers."
}

// claudeLeaseProbeNextAction answers the branch whose registration is present
// in the Registry and whose live lease probe did not come back.
//
// This is not the missing-registration case wearing different words. The route
// resolved, so classifyAgentClaudeRegistration reports ready and has no next
// action to lend. What failed is a probe with four fixed 200ms deadlines
// (probeClaudeRegistrationLease in claude_endpoint.go), and under load those
// expire while the helper is alive: the measured instance retried a minute
// later and was delivered. Telling that operator to restart or re-register a
// session that never lost its registration destroys a live Agent to fix
// nothing, so this names a retry and a liveness read instead.
func claudeLeaseProbeNextAction(agent coremetadata.Agent) string {
	next := "the Registry still holds this Agent's registration, so the live probe did not answer inside its fixed deadline rather than the session losing its lease: re-run projmux agent capabilities uid:" + agent.Metadata.UID + " -o json after about a minute, because that probe has been measured to answer on a later attempt while the helper stayed alive under load"
	if agent.Status.PaneRef != "" {
		next += "; read the recorded lease process with projmux describe pane uid:" + agent.Status.PaneRef + " -o json (status.activation.claude.registration.authority.leaseProcess) and confirm that pid is still on the host"
	}
	return next + ". Do not re-register or restart this Claude session: the registration this projection read is not the thing that failed, and ending the session throws away the activation the retry needs."
}

// claudeUnqualifiedNextAction answers the branch whose lease is ready and whose
// helper did not confirm that this Claude can receive a message. A current
// helper always confirms it, so the helper is from another projmux version and
// a restart is what replaces it. The advice names --model because a relaunch
// without a setting leaves a Running Agent whose settings match as it is.
func claudeUnqualifiedNextAction(agent coremetadata.Agent) string {
	return "the registration lease is ready, but the helper that holds it did not confirm that this Claude can receive a message; it was probably started by another projmux version. Run `projmux agent relaunch uid:" + agent.Metadata.UID + " --model <model>` with the model it should use, to start a new helper on the same conversation; without --model a relaunch with nothing to change leaves the old helper running."
}

func (p Probes) RegistrationShape(registry coremetadata.Registry, agent coremetadata.Agent) coremetadata.ClaudeRegistrationShape {
	if agent.Spec.Provider != string(aiprovider.Claude) || agent.Status.PaneRef == "" {
		return coremetadata.ClaudeRegistrationReady
	}
	pane, ok := registry.Pane(agent.Status.PaneRef)
	if !ok {
		return coremetadata.ClaudeRegistrationReady
	}
	alive := false
	if binding := pane.Status.Activation.Claude; binding != nil {
		alive = p.ProcessAlive(binding.Process)
	}
	return coremetadata.ClassifyClaudeRegistration(*pane, alive)
}

// claudeRegistrationNextAction is what actually works for one shape.
//
// Every sentence here was measured rather than guessed: `agent resume`, for
// one, refuses a Running Agent.
func claudeRegistrationNextAction(shape coremetadata.ClaudeRegistrationShape, agentUID string) string {
	switch shape {
	case coremetadata.ClaudeRegistrationNeverStarted:
		return "install the registration hook with `projmux agent integrate claude`, then make that session run SessionStart again: start a new Claude session in its Pane, or let this one exit and run `projmux agent resume uid:" + agentUID + "` to rebind the same Agent UID"
	case coremetadata.ClaudeRegistrationLost:
		return "the hook is installed and the provider process is still alive, so one new SessionStart re-registers it: start a new Claude session in its Pane; neither an Agent recreation nor a rebind is needed"
	case coremetadata.ClaudeRegistrationSessionGone:
		return "nothing can re-register this session, because the process that would run SessionStart is gone; run `projmux agent resume uid:" + agentUID + "` once the Agent is no longer Running, or create a replacement Agent"
	default:
		return ""
	}
}

// claudeRegistrationDiagnosis names which Agent has no lease and why, without
// naming a command. It is the half that belongs in a `reason` field.
func claudeRegistrationDiagnosis(agent coremetadata.Agent, shape coremetadata.ClaudeRegistrationShape) string {
	diagnosis := shape.Diagnosis()
	if diagnosis == "" {
		return ""
	}
	var builder strings.Builder
	builder.WriteString("agent/")
	builder.WriteString(agent.Metadata.Name)
	builder.WriteString(" uid:")
	builder.WriteString(agent.Metadata.UID)
	builder.WriteString(" ")
	builder.WriteString(diagnosis)
	return builder.String()
}
