package processhost

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
)

// One owned app-server serves one conversation, so a frame naming another thread
// comes from a thread that conversation spawned, or from a helper of Codex
// itself. It never changes the conversation's state, and it never stops the
// provider. A request among them is refused: nothing is granted to a thread the
// user does not see.

// SubagentRequest is the closed set of what a spawned thread was refused.
type SubagentRequest string

const (
	SubagentRequestCommand     SubagentRequest = "command"
	SubagentRequestFileChange  SubagentRequest = "file-change"
	SubagentRequestPermissions SubagentRequest = "permissions"
	SubagentRequestElicitation SubagentRequest = "elicitation"
	SubagentRequestOther       SubagentRequest = "other"
)

// foreignThreadLocked reports a frame of a thread other than the owned one. A
// frame naming no thread, or read before the owned thread is known, is not.
func (c *codexAdapter) foreignThreadLocked(n codexappserver.Notification) bool {
	if c.p.session == "" {
		return false
	}
	var identity struct {
		ThreadID string `json:"threadId"`
		Thread   struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(n.Params, &identity) != nil {
		return false
	}
	if identity.ThreadID == "" && n.Method == "thread/started" {
		identity.ThreadID = identity.Thread.ID
	}
	return identity.ThreadID != "" && identity.ThreadID != c.p.session
}

// refuseForeignLocked answers a spawned thread's request once, never with a
// grant, so that thread goes on. A frame that asks nothing is dropped. An answer
// that cannot be written is a connection failure.
func (c *codexAdapter) refuseForeignLocked(n codexappserver.Notification) error {
	if n.RequestID == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.p.host.limits.Write)
	defer cancel()
	kind, result := SubagentRequestOther, any(nil)
	switch n.Method {
	case "item/commandExecution/requestApproval":
		kind, result = SubagentRequestCommand, map[string]string{"decision": string(codexappserver.DecisionDecline)}
	case "item/fileChange/requestApproval":
		kind, result = SubagentRequestFileChange, map[string]string{"decision": string(codexappserver.DecisionDecline)}
	case "item/permissions/requestApproval":
		kind, result = SubagentRequestPermissions, map[string]any{"permissions": map[string]any{}, "scope": "turn"}
	case "mcpServer/elicitation/request":
		kind, result = SubagentRequestElicitation, map[string]string{"action": "decline"}
	}
	var err error
	if result != nil {
		err = c.client.RespondServerRequest(ctx, n.RawRequestID, result)
	} else {
		err = c.client.RefuseServerRequest(ctx, n.RawRequestID, "projmux does not answer requests of a spawned thread")
	}
	if errors.Is(err, codexappserver.ErrResponseAlreadySent) {
		return nil
	}
	if err != nil {
		return err
	}
	if notice := c.p.launch.adapter.(CodexConfig).SubagentRefused; notice != nil {
		notice(kind)
	}
	return nil
}
