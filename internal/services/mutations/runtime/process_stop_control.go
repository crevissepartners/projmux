package runtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/crevissepartners/projmux/internal/aiprovider"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/mutations"
)

var ErrProcessStopUnsupported = errors.New("process-host-unsupported-action")

// Only the Stop fields of the existing private foreground protocol are needed.
// The host still owns admission and writes actual Wait evidence.
type processStopRequest struct {
	Authority                       processhost.Authority
	Action, Operation, Prompt, Turn string
	PauseGoal                       bool     `json:",omitempty"`
	Accept                          []string `json:",omitempty"`
}
type processStopEnvelope struct{ Foreground *processStopRequest }
type processStopResponse struct {
	Accepted, Stale, Busy, Closed, Unsupported bool
	DeleteRefusal                              string
	NotIdle                                    *processhost.IdleReport
}

// processBindingOwnedBy reports whether the Binding names exactly this Agent
// and Pane. A stop must never act on, or accept exit evidence of, a Binding
// that belongs to another Agent or Pane.
func processBindingOwnedBy(b coremetadata.ProcessBinding, agent coremetadata.Agent, pane coremetadata.Pane) bool {
	return b.AgentUID == agent.Metadata.UID && b.PaneUID == pane.Metadata.UID
}

// CallProcessAgentStop asks the owner for a person's explicit stop, which also
// pauses the provider's active goal. Internal cleanup must not use it.
func CallProcessAgentStop(ctx context.Context, registryPath string, reg coremetadata.Registry, agent coremetadata.Agent) error {
	return callProcessAgentStopAction(ctx, registryPath, reg, agent, processStopRequest{Action: "stop", PauseGoal: true})
}
func callProcessAgentStopAction(ctx context.Context, registryPath string, reg coremetadata.Registry, agent coremetadata.Agent, request processStopRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pane, found := reg.Pane(agent.Status.PaneRef)
	if !found || pane.Status.ProcessSession == nil {
		return processhost.ErrStale
	}
	session := pane.Status.ProcessSession
	if !processBindingOwnedBy(session.Binding, agent, *pane) {
		return processhost.ErrStale
	}
	activation, provider, ok := reg.CurrentProcessActivation(session.Binding)
	if !ok || provider != agent.Spec.Provider {
		return processhost.ErrStale
	}
	name := "/host.sock"
	if aiprovider.IsACP(provider) {
		name = "/agy-host.sock"
	}
	if provider == "codex" {
		name = "/codex-host.sock"
	}
	socket := claudeadapter.ActivationLeaseDir(registryPath, pane.Metadata.UID, session.Binding.Generation) + name
	identity, err := localipc.InspectOwnedSocket(socket)
	if err != nil {
		return fmt.Errorf("process-host-unavailable: %w", err)
	}
	var nonce [8]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return err
	}
	b := session.Binding
	binding := processhost.Binding{Host: b.HostInstanceID, Project: b.ProjectUID, Window: b.WindowUID, Agent: b.AgentUID, Pane: b.PaneUID, Generation: b.Generation, Operation: b.OperationID}
	sessionID := session.SessionID
	if provider == "codex" {
		sessionID = session.ThreadID
	}
	request.Authority = processhost.Authority{Binding: binding, Connection: b.OperationID, Session: sessionID}
	request.Operation, request.Turn = "op-"+hex.EncodeToString(nonce[:]), session.TurnID
	var result processStopResponse
	err = localipc.ExchangeOwnedJSON(ctx, socket, identity, activation.HostProcess, processStopEnvelope{Foreground: &request}, &result)
	if errors.Is(err, localipc.ErrSocketReplaced) {
		err = processhost.ErrStale
	}
	if err != nil {
		return fmt.Errorf("process-host-unavailable: %w", err)
	}
	switch {
	case result.DeleteRefusal != "":
		return &mutations.Failure{Code: mutations.CodeAgentProtected, Cause: errors.New(result.DeleteRefusal)}
	case result.Accepted:
		return nil
	case result.NotIdle != nil:
		return &processhost.NotIdleError{Report: *result.NotIdle}
	case result.Busy:
		return processhost.ErrBusy
	case result.Closed:
		return processhost.ErrClosed
	case result.Unsupported:
		return fmt.Errorf("%w: the agent's process owner does not implement this action; relaunch the agent to run a current owner", ErrProcessStopUnsupported)
	default:
		return processhost.ErrStale
	}
}
