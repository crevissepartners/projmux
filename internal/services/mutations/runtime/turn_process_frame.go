package runtime

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// The one frame a process turn writes to its owner host, and the size judgement
// made on it before anything is sent. CallProcessTurn and both judgements build
// the frame here and encode it with the encoder that sends it.

const (
	processTurnOperationPrefix = "op-"
	processTurnOperationBytes  = 8
)

// ProcessTurnInputTooLarge is the refusal code of an input that does not fit
// the owner host's control frame.
const ProcessTurnInputTooLarge = "turn-input-too-large"

// processTurnPane is the Pane whose process session a turn of a addresses.
func processTurnPane(reg metadata.Registry, a metadata.Agent) (*metadata.Pane, bool) {
	pane, ok := reg.Pane(a.Status.PaneRef)
	if !ok || pane.Status.ProcessSession == nil {
		return nil, false
	}
	return pane, true
}

// processTurnActivation is the current activation of b, held by a's provider.
func processTurnActivation(reg metadata.Registry, a metadata.Agent, b metadata.ProcessBinding) (metadata.ProcessActivation, string, bool) {
	activation, provider, ok := reg.CurrentProcessActivation(b)
	if !ok || provider != a.Spec.Provider {
		return metadata.ProcessActivation{}, "", false
	}
	return activation, provider, true
}

// processTurnAction is the owner host's word for one turn action.
func processTurnAction(action string) string {
	switch action {
	case "start":
		return "turn"
	case "steer":
		return "user-steer"
	case "deliver":
		return "user-deliver"
	}
	return action
}

func processTurnSession(provider string, session *metadata.ProcessSessionRecord) string {
	if provider == "codex" {
		return session.ThreadID
	}
	return session.SessionID
}

func newProcessTurnEnvelope(b metadata.ProcessBinding, session, turn, action, operation, prompt string) processTurnEnvelope {
	binding := processhost.Binding{Host: b.HostInstanceID, Project: b.ProjectUID, Window: b.WindowUID, Agent: b.AgentUID, Pane: b.PaneUID, Generation: b.Generation, Operation: b.OperationID}
	return processTurnEnvelope{Foreground: &processTurnRequest{Authority: processhost.Authority{Binding: binding, Connection: b.OperationID, Session: session}, Action: action, Operation: operation, Prompt: prompt, Turn: turn}}
}

func processTurnFrameFits(request processTurnEnvelope) error {
	if _, err := localipc.MarshalJSON(request); err != nil {
		return turnFailure(ProcessTurnInputTooLarge, fmt.Errorf("%s: input does not fit the %d byte control frame", ProcessTurnInputTooLarge, localipc.MaxFrameBytes))
	}
	return nil
}

// processTurnOperationPlaceholder has the length of every turn operation id.
func processTurnOperationPlaceholder() string {
	return processTurnOperationPrefix + strings.Repeat("0", hex.EncodedLen(processTurnOperationBytes))
}

// CheckProcessTurnInput reports whether text, sent to the Agent as reg records
// it, fits the control frame. It judges size only: it reads nothing, and a turn
// can still be refused for any other reason. A recorded binding that names
// another Agent or Pane than the one asked about is stale: reg may be a
// degraded snapshot, and another Agent's activation must not be measured.
func CheckProcessTurnInput(reg metadata.Registry, a metadata.Agent, action, text string) error {
	if action != "start" && action != "steer" && action != "deliver" {
		return turnFailure("turn-invalid-input", errors.New("unknown turn action"))
	}
	pane, ok := processTurnPane(reg, a)
	if !ok {
		return processhost.ErrStale
	}
	session := pane.Status.ProcessSession
	if session.Binding.AgentUID != a.Metadata.UID || session.Binding.PaneUID != pane.Metadata.UID {
		return processhost.ErrStale
	}
	_, provider, ok := processTurnActivation(reg, a, session.Binding)
	if !ok {
		return processhost.ErrStale
	}
	return processTurnFrameFits(newProcessTurnEnvelope(session.Binding, processTurnSession(provider, session), session.TurnID, processTurnAction(action), processTurnOperationPlaceholder(), text))
}

// widestNewProcessBinding is a binding with every identifier as long as a
// process Agent create makes it.
func widestNewProcessBinding() metadata.ProcessBinding {
	id := func(n int) string { return strings.Repeat("x", n) }
	operation := id(intmetadata.OperationIDLen)
	return metadata.ProcessBinding{
		HostInstanceID: operation, OperationID: operation,
		ProjectUID: id(metadata.UIDLen(metadata.KindProject)),
		WindowUID:  id(metadata.UIDLen(metadata.KindWindow)),
		AgentUID:   id(metadata.UIDLen(metadata.KindAgent)),
		PaneUID:    id(metadata.UIDLen(metadata.KindPane)),
		Generation: id(metadata.GenerationLen()),
	}
}

// CheckNewProcessAgentTurnInput applies the same frame rule to a first turn
// start of an Agent that does not exist yet, with identifiers as long as a
// create makes them and a session id of MaxClaudeSessionID bytes. Its answer
// covers a session id that JSON encodes without escapes (Claude issues UUIDs)
// and uids and generations of the generators' length, the reused Project and
// Window included; the host and the Registry admit wider ones, which are not
// covered. A create itself writes its first message to the provider without
// this frame and accepts longer ones.
func CheckNewProcessAgentTurnInput(text string) error {
	session := strings.Repeat("s", processhost.MaxClaudeSessionID)
	return processTurnFrameFits(newProcessTurnEnvelope(widestNewProcessBinding(), session, "", processTurnAction("start"), processTurnOperationPlaceholder(), text))
}
