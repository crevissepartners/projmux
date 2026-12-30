package processhost

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
)

// Provider IDs and selectable option IDs never become control tokens.
type agyPermission struct {
	id            json.RawMessage
	allow, reject antigravity.PermissionResult
}

// Only the ACP reader may enqueue; it also closes the queue.
func (a *agyAdapter) queueReply(reply agyReply) error {
	select {
	case a.replies <- reply:
		return nil
	default:
		a.replyOverflow.Store(true)
		return errAgyReplyOverflow
	}
}

func (a *agyAdapter) retainPermission(e antigravity.ACPEvent) (bool, error) {
	p := a.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state != "ready" || p.turn == "" || p.interrupt != "" || a.promptsDoneLocked() {
		return false, nil
	}
	// Normalize escaped string IDs, keeping the JSON type distinct.
	key := string(e.ID)
	if e.ID[0] == '"' {
		var id string
		if json.Unmarshal(e.ID, &id) != nil {
			return false, ErrStale
		}
		key = "s:" + id
	} else if key == "-0" {
		key = "0"
	}
	if p.usedRequests[key] {
		return false, ErrStale
	}
	if len(e.ID) > 256 || len(e.Params) > 32<<10 || len(p.requests) >= p.host.limits.Requests || len(p.usedRequests) >= p.host.limits.Events || p.activeCriticalLocked()+len(p.requests)+2 >= p.host.limits.Events {
		return false, nil
	}
	parsed, ok := antigravity.ParsePermission(e.Params, p.session)
	if !ok {
		return false, nil
	}
	allow, canAllow := parsed.SelectOnce(true)
	reject, canReject := parsed.SelectOnce(false)
	input, err := json.Marshal(struct {
		ToolCall json.RawMessage `json:"toolCall"`
		Allow    bool            `json:"allowOnce"`
		Reject   bool            `json:"rejectOnce"`
	}{parsed.ToolCall, canAllow, canReject})
	if err != nil || len(input) > 32<<10 {
		return false, nil
	}
	tool := parsed.Title
	if tool == "" {
		tool = parsed.ToolCallID
	}
	req := Request{ID: "agy-" + strconv.FormatUint(p.seq+1, 10), Connection: p.connection, Session: p.session, Turn: p.turn, Kind: "permission", Tool: tool, Input: input}
	if a.permissions == nil {
		a.permissions = make(map[string]agyPermission)
	}
	a.permissions[req.ID] = agyPermission{e.ID, allow, reject}
	p.requests[req.ID] = req
	p.usedRequests[key] = true
	p.emitLocked("control-pending", nil, &req)
	return true, nil
}

// A turn ends all its requests. The reader cannot block on a competing
// prompt write. Interrupt already serialized its write under the host lock.
func (a *agyAdapter) cancelPermissionsLocked(reader bool) error {
	p := a.p
	if len(a.permissions) == 0 {
		return nil
	}
	defer clear(a.permissions)
	defer p.expireLocked()
	for _, id := range p.requestIDsLocked() {
		perm, ok := a.permissions[id]
		if !ok {
			continue
		}
		reply := agyReply{id: perm.id, result: antigravity.CancelPermission(), expires: reader}
		if reader {
			if err := a.queueReply(reply); err != nil {
				return err
			}
			// Do not admit the next prompt ahead of a queued cancellation.
			a.expiring++
		} else if err := a.client.Reply(context.Background(), reply.id, reply.result); err != nil {
			return fmt.Errorf("cancel permission: %w", err)
		}
	}
	return nil
}
