package agentsessions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
	"github.com/crevissepartners/projmux/internal/integrations/agents/sessionhistory"
)

const (
	ReasonSessionNotFound = "sessions-session-not-found"
	ReasonReadFailed      = "sessions-read-failed"

	conversationReadTimeout = 60 * time.Second
)

// Conversation is one past conversation of an Agent. Updates are the provider's
// own update objects, oldest first, in the shape its live events carry.
type Conversation struct {
	AgentUID  string            `json:"agentUID"`
	AgentName string            `json:"agentName"`
	Provider  string            `json:"provider"`
	SessionID string            `json:"sessionId"`
	Updates   []json.RawMessage `json:"updates"`
	Omitted   int               `json:"omitted"`
}

// ReadConversation reads one conversation the Agent's own session list holds,
// by default its current one. plan returns the provider command of a workspace.
func (s Service) ReadConversation(ctx context.Context, query selector.Query, session string, plan func(metadata.AgentWorkspace) (*exec.Cmd, error)) (Conversation, error) {
	const spelling = "agent sessions read"
	agent, err := s.agent(ctx, query, spelling)
	if err != nil {
		return Conversation{}, err
	}
	if metadata.NormalizeProvider(agent.Spec.Provider) != sessionhistory.ProviderAntigravity {
		return Conversation{}, &Failure{Code: ReasonProviderUnsupported, Message: fmt.Sprintf("%s: agent/%s is a %q Agent; only --provider antigravity conversations are read this way (%s)", spelling, agent.Metadata.Name, agent.Spec.Provider, ReasonProviderUnsupported)}
	}
	if session == "" {
		session = agent.Status.SessionRef.ConversationID()
	}
	stateDir, err := s.stateDir(spelling)
	if err != nil {
		return Conversation{}, err
	}
	listed, err := sessionhistory.List(stateDir, agent)
	if err != nil {
		return Conversation{}, fmt.Errorf("%s: %w", spelling, err)
	}
	if session == "" || !slices.ContainsFunc(listed.Sessions, func(r sessionhistory.Record) bool { return r.SessionID == session }) {
		return Conversation{}, &Failure{Code: ReasonSessionNotFound, Message: fmt.Sprintf("%s: agent/%s has no recorded conversation %q; see agent sessions list (%s)", spelling, agent.Metadata.Name, session, ReasonSessionNotFound)}
	}
	ctx, cancel := context.WithTimeout(ctx, conversationReadTimeout)
	defer cancel()
	command, err := plan(agent.Spec.Workspace)
	var history antigravity.History
	if err == nil {
		history, err = antigravity.ReadHistory(ctx, command, session)
	}
	if errors.Is(err, context.Canceled) {
		return Conversation{}, err
	}
	if err != nil {
		return Conversation{}, &Failure{Code: ReasonReadFailed, Message: fmt.Sprintf("%s: agent/%s: %s (%s)", spelling, agent.Metadata.Name, conversationFailure(err), ReasonReadFailed)}
	}
	if history.Updates == nil {
		history.Updates = []json.RawMessage{}
	}
	return Conversation{AgentUID: agent.Metadata.UID, AgentName: agent.Metadata.Name, Provider: sessionhistory.ProviderAntigravity, SessionID: session, Updates: history.Updates, Omitted: history.Omitted}, nil
}

func conversationFailure(err error) string {
	var rpc *antigravity.RPCError
	if errors.As(err, &rpc) {
		switch rpc.Code {
		case -32000:
			return "Antigravity is not signed in; run agy login"
		case -32002:
			return "Antigravity no longer has this conversation"
		}
	}
	return err.Error()
}
