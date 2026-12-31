package projmux

import (
	"context"
	"errors"
	"os/exec"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const (
	// CodeSessionsSessionNotFound means the Agent's session list does not hold
	// the requested conversation.
	CodeSessionsSessionNotFound Code = "sessions-session-not-found"
	// CodeSessionsReadFailed means the provider could not replay it, for example
	// because it is not installed or not signed in.
	CodeSessionsReadFailed Code = "sessions-read-failed"
)

// ReadAgentConversationRequest names one Agent by name or uid: ref and one
// SessionID of its ListAgentSessions rows, or its current one when empty.
type ReadAgentConversationRequest struct{ Agent, SessionID string }

// ReadAgentConversation reads one past conversation of an Antigravity Agent, as
// agent sessions read does. It starts a private provider process, asks it to
// load the conversation, and ends it; it sends no prompt and changes nothing.
// The Agent may be running or stopped. Other providers are refused with
// CodeSessionsProviderUnsupported: their rows carry a transcript path instead.
func (c *Client) ReadAgentConversation(ctx context.Context, input ReadAgentConversationRequest) (core.AgentConversation, error) {
	if err := ctx.Err(); err != nil {
		return core.AgentConversation{}, err
	}
	if input.Agent == "" {
		return core.AgentConversation{}, &Refusal{Code: CodeSelectorInvalid, message: "agent sessions read requires <agent-ref>"}
	}
	ref, err := selector.ParseRef(metadata.KindAgent, input.Agent)
	if err != nil {
		return core.AgentConversation{}, resourceRefusal(selectorInputError(err, "ReadAgentConversationRequest.Agent"))
	}
	read, err := c.agentSessionsService().ReadConversation(ctx, selector.Query{Agents: []selector.Ref{ref}}, input.SessionID, func(workspace metadata.AgentWorkspace) (*exec.Cmd, error) {
		planner := &mutationruntime.SDKAgentPlanner{Paths: c.paths, HomeDir: c.discoveryHome, Shell: c.projectShell, Environment: c.agentEnvironment}
		planner.Store = &mutationruntime.CreateStore{}
		planner.Initialize()
		path := planner.Command.FindAgentBinary("antigravity")
		if path == "" {
			return nil, errors.New("selected runner is not installed: antigravity")
		}
		return processhost.AntigravityCommand(path, workspace.CWD, c.processCreateContext.Environment).Exec(), nil
	})
	if err != nil {
		return core.AgentConversation{}, sessionReadRefusal(err)
	}
	return core.AgentConversation(read), nil
}
