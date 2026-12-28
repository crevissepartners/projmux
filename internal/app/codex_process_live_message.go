package app

import (
	"context"
	"errors"
	"fmt"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
)

// A short-lived CLI validates the same exact host, kernel birth and provider
// authority as the owner. This never discovers or wakes an offline provider.
func resolveLiveProcessCodexRoute(ctx context.Context, path string, reg coremetadata.Registry, uid string) (coremetadata.AgentRouteRef, error) {
	agent, found := reg.Agent(uid)
	if !found {
		return coremetadata.AgentRouteRef{}, processhost.ErrStale
	}
	pane, hasPane := reg.Pane(agent.Status.PaneRef)
	if !found || !hasPane || pane.Status.ProcessSession == nil {
		return coremetadata.AgentRouteRef{}, processhost.ErrStale
	}
	session := pane.Status.ProcessSession
	activation, provider, current := reg.CurrentProcessActivation(session.Binding)
	if !current || provider != aiModeCodex {
		return coremetadata.AgentRouteRef{}, processhost.ErrStale
	}
	b := session.Binding
	evidence := coremetadata.CodexProcessRouteEvidence{HostInstance: b.HostInstanceID, PaneUID: b.PaneUID, Generation: b.Generation, ThreadID: session.ThreadID, Connection: b.OperationID, Process: activation.Child, HostProcess: activation.HostProcess}
	var failed error
	route, reason := coremetadata.ResolveProcessCodexRoute(reg, uid, evidence, func(e coremetadata.CodexProcessRouteEvidence) bool {
		result, err := callLiveProcessCodex(ctx, path, e, processForegroundRequest{Action: "validate", Authority: processhost.Authority{Binding: processSchemaBinding(b), Session: e.ThreadID, Connection: e.Connection}})
		failed = processCodexValidateRefusal(result, err)
		return failed == nil
	})
	if processhost.Unjudged(failed) {
		return coremetadata.AgentRouteRef{}, agentmessages.ProbeUnansweredError{Provider: aiModeCodex, Probe: "process host check"}
	}
	if reason != "" {
		return coremetadata.AgentRouteRef{}, errors.New(reason)
	}
	return route, nil
}

// processCodexValidateRefusal reads a host's answer to a validate request. Only
// an answer, or a host that is not there, is a proof.
func processCodexValidateRefusal(result processForegroundResult, err error) error {
	switch {
	case err != nil:
		return processHostExchangeRefusal(err)
	case result.Accepted:
		return nil
	case result.Unjudged:
		return processhost.ErrNotJudged
	}
	return processhost.ErrStale
}

// processHostExchangeRefusal reads a failed exchange with a process host. A host
// whose socket is gone, replaced or refuses the dial is proved stale; one that
// was late, lost its answer or could not be read is not.
func processHostExchangeRefusal(err error) error {
	if agentmessages.ProcessHostGone(err) {
		return processhost.ErrStale
	}
	return fmt.Errorf("%w: %w", processhost.ErrNotJudged, err)
}

func callLiveProcessCodex(ctx context.Context, path string, evidence coremetadata.CodexProcessRouteEvidence, request processForegroundRequest) (processForegroundResult, error) {
	socket := processCodexHostSocket(path, evidence.PaneUID, evidence.Generation)
	identity, err := localipc.InspectOwnedSocket(socket)
	if err != nil {
		return processForegroundResult{}, localipc.ErrSocketReplaced
	}
	return callProcessForeground(ctx, socket, identity, evidence.HostProcess, codexProcessExchange{Foreground: &request})
}

// Peer admission uses a separate read-only source service. Never fall back to
// the serial main service: reciprocal peer admissions would wait on each other.
func resolvePeerProcessCodexRoute(ctx context.Context, path string, reg coremetadata.Registry, uid string) (coremetadata.AgentRouteRef, error) {
	agent, found := reg.Agent(uid)
	if !found {
		return coremetadata.AgentRouteRef{}, processhost.ErrStale
	}
	pane, found := reg.Pane(agent.Status.PaneRef)
	if !found || pane.Status.ProcessSession == nil {
		return coremetadata.AgentRouteRef{}, processhost.ErrStale
	}
	session := pane.Status.ProcessSession
	activation, provider, current := reg.CurrentProcessActivation(session.Binding)
	if !current || provider != aiModeCodex {
		return coremetadata.AgentRouteRef{}, processhost.ErrStale
	}
	b := session.Binding
	evidence := coremetadata.CodexProcessRouteEvidence{HostInstance: b.HostInstanceID, PaneUID: b.PaneUID, Generation: b.Generation, ThreadID: session.ThreadID, Connection: b.OperationID, Process: activation.Child, HostProcess: activation.HostProcess}
	var failed error
	route, reason := coremetadata.ResolveProcessCodexRoute(reg, uid, evidence, func(e coremetadata.CodexProcessRouteEvidence) bool {
		socket := processCodexPeerSourceSocket(path, e.PaneUID, e.Generation)
		identity, err := localipc.InspectOwnedSocket(socket)
		if err != nil {
			return false
		}
		request := codexProcessExchange{Foreground: &processForegroundRequest{Action: "validate", Authority: processhost.Authority{Binding: processSchemaBinding(b), Session: e.ThreadID, Connection: e.Connection}}}
		var result processForegroundResult
		err = localipc.ExchangeOwnedJSON(ctx, socket, identity, e.HostProcess, request, &result)
		if failed = processCodexValidateRefusal(result, err); failed == nil {
			failed = ctx.Err()
		}
		return failed == nil
	})
	if processhost.Unjudged(failed) {
		return coremetadata.AgentRouteRef{}, failed
	}
	if reason != "" {
		return route, fmt.Errorf("%w: %s", processhost.ErrStale, reason)
	}
	return route, nil
}

func (c *agentCommand) pushProcessCodexCoordination(record messagestore.Record, route coremetadata.AgentRouteRef) (messagestore.Record, error) {
	reg, err := c.messagePaths.loadRegistry()
	if err != nil {
		return record, err
	}
	pane, found := reg.Pane(route.PaneUID)
	evidence, exact := route.Authority().(coremetadata.CodexProcessRouteEvidence)
	if !found || !exact || pane.Status.ProcessSession == nil {
		return c.terminalCoordination(record, coremessage.EventStale, "stale-binding", false, processhost.ErrStale)
	}
	request := processForegroundRequest{Action: "peer-message", MessageRef: record.Envelope.MessageRef, Authority: processhost.Authority{Binding: processSchemaBinding(pane.Status.ProcessSession.Binding), Session: evidence.ThreadID, Connection: evidence.Connection}}
	push := func() (processForegroundResult, error) {
		ctx, cancel := context.WithTimeout(context.Background(), localipc.Deadline)
		defer cancel()
		return callLiveProcessCodex(ctx, c.messagePaths.registryPath, evidence, request)
	}
	result, err := push()
	undecided := func() bool { return agentmessages.ProcessPushUndecided(result.Unjudged, err) }
	if undecided() && agentmessages.PauseRecheck(context.Background()) {
		result, err = push()
	}
	if undecided() {
		held, _, err := c.messageStore.Apply(record.Envelope.MessageRef, c.publicMessageEvent(record, coremessage.EventHold, agentmessages.HoldReasonUnconfirmed, false))
		if err != nil {
			return record, err
		}
		return held, nil
	}
	if err != nil {
		return c.terminalCoordination(record, coremessage.EventFail, "delivery-outcome-unknown", true, err)
	}
	if !result.Accepted || result.Receipt == nil {
		if result.Unsupported {
			return c.terminalCoordination(record, coremessage.EventRefuse, "peer-injection-unsupported", false, errProcessHostUnsupportedAction)
		}
		if result.Stale {
			return c.terminalCoordination(record, coremessage.EventStale, "stale-binding", false, processhost.ErrStale)
		}
		if result.Busy {
			return c.terminalCoordination(record, coremessage.EventRefuse, "host-busy", false, processhost.ErrBusy)
		}
		return c.terminalCoordination(record, coremessage.EventFail, "delivery-outcome-unknown", true, errors.New("process message receipt unavailable"))
	}
	updated, found, err := c.messageStore.Get(record.Envelope.MessageRef)
	if err != nil || !found {
		if err == nil {
			err = messagestore.ErrNotFound
		}
		return record, err
	}
	return updated, nil
}
