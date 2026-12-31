package agentmessages

import (
	"context"
	"encoding/json"
	"errors"
	message "github.com/crevissepartners/projmux/internal/core/agentmessage"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	claude "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
	"syscall"
)

func resolveLiveRoute(ctx context.Context, path string, reg metadata.Registry, a metadata.Agent, target bool) (metadata.AgentRouteRef, error) {
	if err := ctx.Err(); err != nil {
		return metadata.AgentRouteRef{}, err
	}
	pane, found := reg.Pane(a.Status.PaneRef)
	var route metadata.AgentRouteRef
	var reason string
	if a.Spec.Provider == "antigravity" {
		return ResolveProcessAntigravity(ctx, path, reg, a.Metadata.UID)
	}
	if found && pane.Metadata.OwnerUID() == a.Metadata.UID && pane.Spec.Runtime.EffectiveKind() == metadata.RuntimeProcess {
		if a.Spec.Provider == "codex" {
			return resolveProcessCodex(ctx, path, reg, a)
		}
		if a.Spec.Provider == "claude" {
			route, reason = ResolveProcessClaude(ctx, path, reg, a)
		} else {
			route, reason = metadata.ResolveAgentRoute(reg, a.Metadata.UID)
		}
	} else {
		route, reason = metadata.ResolveAgentRoute(reg, a.Metadata.UID)
	}
	if reason != "" {
		return metadata.AgentRouteRef{}, StaleClaudeRoute(errors.New(reason))
	}
	if route.Authority().Provider() == "claude" {
		refused := func(outcome claude.ProbeOutcome, probe string) error {
			err := probeError(outcome, probe)
			if outcome == claude.ProbeStale {
				return StaleClaudeRoute(err)
			}
			return err
		}
		if err := refused(claude.ClassifyRegistrationLease(path, route), "registration lease probe"); err != nil {
			return metadata.AgentRouteRef{}, err
		}
		if target {
			if err := refused(claude.ClassifyCoordinationEligibility(path, route), "coordination eligibility probe"); err != nil {
				return metadata.AgentRouteRef{}, err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return metadata.AgentRouteRef{}, err
	}
	return route, nil
}

func schemaBinding(b metadata.ProcessBinding) processhost.Binding {
	return processhost.Binding{Host: b.HostInstanceID, Project: b.ProjectUID, Window: b.WindowUID, Agent: b.AgentUID, Pane: b.PaneUID, Generation: b.Generation, Operation: b.OperationID}
}

type peerForeground struct {
	Authority          processhost.Authority
	Action, MessageRef string
}
type peerForegroundEnvelope struct{ Foreground *peerForeground }
type peerForegroundResult struct {
	Accepted, Stale, Busy, Closed, Unsupported bool
	// Unjudged: the host proved nothing and wrote nothing.
	Unjudged bool
	Receipt  *json.RawMessage
}

// ProcessHostGone reports the failed exchanges that prove a process host is not
// there: its socket is missing or replaced, another process answers it, or
// nothing listens. A host that was late, lost its answer or could not be read
// proves nothing.
func ProcessHostGone(err error) bool {
	return !errors.Is(err, localipc.ErrPeerUnread) && !errors.Is(err, processhost.ErrNotJudged) &&
		(errors.Is(err, localipc.ErrSocketReplaced) || errors.Is(err, processhost.ErrStale) ||
			errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT))
}

// ProcessPushUndecided reports that a push to a process host proved nothing and
// wrote nothing: the host said so, or the push failed before it was sent. A lost
// answer is not such an end.
func ProcessPushUndecided(unjudged bool, err error) bool {
	if err == nil {
		return unjudged
	}
	return errors.Is(err, processhost.ErrNotJudged) || localipc.NotSent(err) && !ProcessHostGone(err)
}

func exchangeCodex(ctx context.Context, path string, e metadata.CodexProcessRouteEvidence, req peerForeground) (peerForegroundResult, error) {
	return exchangeProcess(ctx, claude.ActivationLeaseDir(path, e.PaneUID, e.Generation)+"/codex-host.sock", e.HostProcess, req)
}

func exchangeProcess(ctx context.Context, socket string, host metadata.ProcessIdentity, req peerForeground) (peerForegroundResult, error) {
	identity, err := localipc.InspectOwnedSocket(socket)
	if err != nil {
		return peerForegroundResult{}, localipc.ErrSocketReplaced
	}
	bounded, cancel := context.WithTimeout(ctx, localipc.Deadline)
	defer cancel()
	var result peerForegroundResult
	err = localipc.ExchangeOwnedJSON(bounded, socket, identity, host, peerForegroundEnvelope{&req}, &result)
	return result, err
}
func resolveProcessCodex(ctx context.Context, path string, reg metadata.Registry, a metadata.Agent) (metadata.AgentRouteRef, error) {
	pane, found := reg.Pane(a.Status.PaneRef)
	if !found || pane.Status.ProcessSession == nil {
		return metadata.AgentRouteRef{}, processhost.ErrStale
	}
	session := pane.Status.ProcessSession
	b := session.Binding
	activation, provider, current := reg.CurrentProcessActivation(b)
	if !current || provider != "codex" {
		return metadata.AgentRouteRef{}, processhost.ErrStale
	}
	evidence := metadata.CodexProcessRouteEvidence{HostInstance: b.HostInstanceID, PaneUID: b.PaneUID, Generation: b.Generation, ThreadID: session.ThreadID, Connection: b.OperationID, Process: activation.Child, HostProcess: activation.HostProcess}
	undecided := false
	route, reason := metadata.ResolveProcessCodexRoute(reg, a.Metadata.UID, evidence, func(e metadata.CodexProcessRouteEvidence) bool {
		result, err := exchangeCodex(ctx, path, e, peerForeground{Action: "validate", Authority: processhost.Authority{Binding: schemaBinding(b), Session: e.ThreadID, Connection: e.Connection}})
		undecided = err != nil && !ProcessHostGone(err) || err == nil && result.Unjudged
		return err == nil && result.Accepted
	})
	if undecided {
		if err := ctx.Err(); err != nil {
			return metadata.AgentRouteRef{}, err
		}
		return metadata.AgentRouteRef{}, ProbeUnansweredError{Provider: "codex", Probe: "process host check"}
	}
	if reason != "" {
		return route, errors.New(reason)
	}
	return route, nil
}

// ResolveProcessAntigravity proves the route of one process Antigravity Agent
// with its live host. It only reads. A host that did not answer proves nothing
// and is a ProbeUnansweredError.
func ResolveProcessAntigravity(ctx context.Context, path string, reg metadata.Registry, uid string) (metadata.AgentRouteRef, error) {
	undecided := false
	route, reason := metadata.ResolveProcessAntigravityRoute(reg, uid, func(e metadata.AntigravityProcessRouteEvidence, b metadata.ProcessBinding) bool {
		result, err := exchangeAntigravity(ctx, path, e, peerForeground{Action: "validate", Authority: processhost.Authority{Binding: schemaBinding(b), Session: e.SessionID, Connection: e.Connection}})
		undecided = err != nil && !ProcessHostGone(err) || err == nil && result.Unjudged
		return err == nil && result.Accepted
	})
	if undecided {
		if err := ctx.Err(); err != nil {
			return metadata.AgentRouteRef{}, err
		}
		return metadata.AgentRouteRef{}, ProbeUnansweredError{Provider: "antigravity", Probe: "process host check"}
	}
	if reason != "" {
		return route, errors.New(reason)
	}
	return route, nil
}

func exchangeAntigravity(ctx context.Context, path string, e metadata.AntigravityProcessRouteEvidence, req peerForeground) (peerForegroundResult, error) {
	return exchangeProcess(ctx, runtimeservice.ProcessHostSocket("antigravity", path, e.PaneUID, e.Generation), e.HostProcess, req)
}

// PushProcessAntigravity asks the target's owner to deliver one accepted record.
// An owner that cannot take input now, as while a question waits, wrote nothing:
// the record is held and its release asks again.
func (s Service) PushProcessAntigravity(ctx context.Context, r store.Record, route metadata.AgentRouteRef) (store.Record, error) {
	evidence, exact := route.Authority().(metadata.AntigravityProcessRouteEvidence)
	if !exact {
		return s.terminal(r, message.EventStale, "stale-binding", false, processhost.ErrStale)
	}
	return s.pushProcess(ctx, r, route, evidence.SessionID, evidence.Connection, claudeHoldReasonTurnActive, func(ctx context.Context, req peerForeground) (peerForegroundResult, error) {
		return exchangeAntigravity(ctx, s.RegistryPath, evidence, req)
	})
}

func (s Service) pushProcessCodex(ctx context.Context, r store.Record, route metadata.AgentRouteRef) (store.Record, error) {
	evidence, exact := route.Authority().(metadata.CodexProcessRouteEvidence)
	if !exact {
		return s.terminal(r, message.EventStale, "stale-binding", false, processhost.ErrStale)
	}
	return s.pushProcess(ctx, r, route, evidence.ThreadID, evidence.Connection, "", func(ctx context.Context, req peerForeground) (peerForegroundResult, error) {
		return exchangeCodex(ctx, s.RegistryPath, evidence, req)
	})
}

// pushProcess hands one record to a process host. A busy host refuses it, or
// holds it for busyHold when the provider names one.
func (s Service) pushProcess(ctx context.Context, r store.Record, route metadata.AgentRouteRef, session, connection, busyHold string, exchange func(context.Context, peerForeground) (peerForegroundResult, error)) (store.Record, error) {
	reg, err := s.LoadRegistry()
	if err != nil {
		return r, err
	}
	pane, found := reg.Pane(route.PaneUID)
	if !found || pane.Status.ProcessSession == nil {
		return s.terminal(r, message.EventStale, "stale-binding", false, processhost.ErrStale)
	}
	hold := func(reason string) (store.Record, error) {
		held, _, err := s.Store.Apply(r.Envelope.MessageRef, s.event(r, message.EventHold, reason, false))
		if err != nil {
			return r, err
		}
		return held, nil
	}
	request := peerForeground{Action: "peer-message", MessageRef: r.Envelope.MessageRef, Authority: processhost.Authority{Binding: schemaBinding(pane.Status.ProcessSession.Binding), Session: session, Connection: connection}}
	result, err := exchange(ctx, request)
	undecided := func() bool { return ProcessPushUndecided(result.Unjudged, err) }
	if undecided() && PauseRecheck(ctx) {
		result, err = exchange(ctx, request)
	}
	if undecided() {
		return hold(HoldReasonUnconfirmed)
	}
	if err != nil {
		return s.terminal(r, message.EventFail, "delivery-outcome-unknown", true, err)
	}
	if !result.Accepted || result.Receipt == nil {
		if result.Unsupported {
			return s.terminal(r, message.EventRefuse, "peer-injection-unsupported", false, errors.New("process-host-unsupported-action"))
		}
		if result.Stale {
			return s.terminal(r, message.EventStale, "stale-binding", false, processhost.ErrStale)
		}
		if result.Busy && busyHold != "" {
			return hold(busyHold)
		}
		if result.Busy {
			return s.terminal(r, message.EventRefuse, "host-busy", false, processhost.ErrBusy)
		}
		return s.terminal(r, message.EventFail, "delivery-outcome-unknown", true, errors.New("process message receipt unavailable"))
	}
	updated, err := s.acceptedReceipt(r.Envelope, r.Envelope.MessageRef, "process-peer-receipt-unavailable")
	if err != nil {
		return r, err
	}
	return updated, nil
}

type claudeLookupRequest struct {
	Binding processhost.Binding
	Session string
	Lookup  bool
}
type claudeLookupResult struct {
	Process      metadata.ProcessIdentity
	Valid        bool
	Binding      processhost.Binding
	Registration *metadata.ClaudeRegistration
	// RegistrationGeneration outlives a cleared Registration.
	RegistrationGeneration string
}

// ResolveProcessClaude proves the route of one process Claude Agent: the
// recorded provider process, its host, and the registration that host holds
// now. It only reads. An SDK send and agent capabilities share it, and a CLI send
// makes the same checks.
func ResolveProcessClaude(ctx context.Context, path string, reg metadata.Registry, a metadata.Agent) (metadata.AgentRouteRef, string) {
	refused := func() (metadata.AgentRouteRef, string) {
		return metadata.AgentRouteRef{}, "process Claude authority is unavailable"
	}
	pane, ok := reg.Pane(a.Status.PaneRef)
	if !ok || pane.Status.Activation.Process == nil || pane.Status.ProcessSession == nil {
		return refused()
	}
	binding := pane.Status.Activation.Process.Binding
	current, provider, valid := reg.CurrentProcessActivation(binding)
	if !valid || provider != "claude" {
		return refused()
	}
	process, supervisor, err := localipc.Process(current.Child.PID)
	if err != nil || process != current.Child {
		return refused()
	}
	_, hostPID, err := localipc.Process(supervisor)
	if err != nil {
		return refused()
	}
	host, _, err := localipc.Process(hostPID)
	if err != nil || host != current.HostProcess {
		return refused()
	}
	socket := claude.ActivationLeaseDir(path, pane.Metadata.UID, binding.Generation) + "/host.sock"
	identity, err := localipc.InspectOwnedSocket(socket)
	if err != nil {
		return refused()
	}
	lookup := func() (*metadata.ClaudeRegistration, error) {
		bounded, cancel := context.WithTimeout(ctx, localipc.Deadline)
		defer cancel()
		var result claudeLookupResult
		err := localipc.ExchangeOwnedJSON(bounded, socket, identity, host, claudeLookupRequest{Binding: schemaBinding(binding), Session: pane.Status.ProcessSession.SessionID, Lookup: true}, &result)
		if err != nil {
			return nil, err
		}
		if !result.Valid || result.Process != process || result.Binding != schemaBinding(binding) || result.Registration == nil || !result.Registration.Ready {
			return nil, processhost.ErrStale
		}
		return result.Registration, nil
	}
	// Match the CLI proof and resolver's two independent registration reads.
	if _, err := lookup(); err != nil {
		return refused()
	}
	registration, err := lookup()
	if err != nil {
		return refused()
	}
	evidence := metadata.ClaudeProcessRouteEvidence{HostInstance: binding.HostInstanceID, PaneUID: binding.PaneUID, Generation: binding.Generation, SessionID: pane.Status.ProcessSession.SessionID, Process: process, HostProcess: host, Registration: *registration}
	return metadata.ResolveProcessClaudeRoute(reg, a.Metadata.UID, evidence, func(e metadata.ClaudeProcessRouteEvidence) bool {
		live, err := lookup()
		return err == nil && *live == e.Registration
	})
}
