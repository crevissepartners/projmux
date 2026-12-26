package processhost

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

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

func (c *codexAdapter) expectThread(thread string) {
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	c.expected = thread
}

// foreignThreadLocked reports a frame of a thread other than the owned one. A
// frame naming no thread, or read before the owned thread is known, is not.
func (c *codexAdapter) foreignThreadLocked(n codexappserver.Notification) bool {
	owned := c.p.session
	if owned == "" {
		owned = c.expected
	}
	if owned == "" {
		return false
	}
	var identity struct {
		ThreadID string `json:"threadId"`
	}
	if json.Unmarshal(n.Params, &identity) != nil {
		return false
	}
	// Only thread/started names its thread in an object instead.
	if identity.ThreadID == "" && n.Method == "thread/started" {
		var started struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		if json.Unmarshal(n.Params, &started) != nil {
			return false
		}
		identity.ThreadID = started.Thread.ID
	}
	return identity.ThreadID != "" && identity.ThreadID != owned
}

const (
	// refusalNoticeSlots bounds the notices running at once; more are dropped.
	refusalNoticeSlots = 8
	// refusalNoticeDrain is how long the end of the conversation waits for
	// them, past the operational log's own lock wait.
	refusalNoticeDrain = 500 * time.Millisecond
)

// refusalNotices runs SubagentRefused off the notification reader, which must
// not wait on a locked log.
type refusalNotices struct {
	running sync.WaitGroup
	count   int  // guarded by p.mu
	closed  bool // guarded by p.mu
}

func (c *codexAdapter) noticeRefusedLocked(kind SubagentRequest) {
	notice := c.p.launch.adapter.(CodexConfig).SubagentRefused
	notices := &c.refusalNotices
	if notice == nil || notices.closed || notices.count >= refusalNoticeSlots {
		return
	}
	notices.count++
	notices.running.Go(func() {
		defer func() {
			c.p.mu.Lock()
			notices.count--
			c.p.mu.Unlock()
		}()
		notice(kind)
	})
}

// closeRefusalNotices starts no further notice and waits a bounded time for the
// running ones.
func (c *codexAdapter) closeRefusalNotices() {
	c.p.mu.Lock()
	c.refusalNotices.closed = true
	c.p.mu.Unlock()
	done := make(chan struct{})
	go func() {
		c.refusalNotices.running.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(refusalNoticeDrain):
	}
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
	c.noticeRefusedLocked(kind)
	return nil
}
