package processhost

import (
	"bytes"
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

// Reasons are fixed host text, never provider data or RPC identifiers.
func (a *agyAdapter) rejectionLocked(reason string) {
	raw, _ := json.Marshal(map[string]string{"reason": reason})
	a.p.emitLocked("permission-rejected", raw, nil)
	a.p.appendDiagnosticLocked([]byte("agy ACP " + reason + "\n"))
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
		a.rejectionLocked("duplicate permission request ID")
		return false, errAgyDuplicatePermission
	}
	const maxInput = 32 << 10
	const oversized = "permission request exceeds 32 KiB"
	if len(e.Params) > maxInput {
		a.rejectionLocked(oversized)
		return false, nil
	}
	if len(e.ID) > 256 || len(p.requests) >= p.host.limits.Requests || len(p.usedRequests) >= p.host.limits.Events || p.activeCriticalLocked()+len(p.requests)+2 >= p.host.limits.Events {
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
	if err != nil {
		return false, nil
	}
	if len(input) > maxInput {
		a.rejectionLocked(oversized + " after encoding")
		return false, nil
	}
	tool := parsed.Title
	if tool == "" {
		tool = parsed.ToolCallID
	}
	// The 64 KiB control frame also carries the complete toolCall in
	// base64-encoded Input. Bound only the redundant JSON display label.
	if label, _ := json.Marshal(tool); len(label) > 1024 {
		tool = "Antigravity tool"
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

// RespondPermission submits exactly one offered, non-persistent decision.
// A successful write is not proof that the provider performed the operation.
func (h *AntigravityHandle) RespondPermission(ctx context.Context, auth Authority, token Request, response Response) error {
	a := h.adapter
	p := a.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admitLocked(ctx, auth); err != nil {
		return err
	}
	pending, ok := p.requests[token.ID]
	choice, held := a.permissions[token.ID]
	if !ok || !held || p.state != "ready" || p.interrupt != "" || p.turn != pending.Turn || token.Turn != pending.Turn || token.Session != pending.Session || token.Connection != pending.Connection || token.Kind != "permission" || pending.Kind != token.Kind || token.Tool != pending.Tool || !bytes.Equal(token.Input, pending.Input) {
		return ErrStale
	}
	if a.writing != nil {
		return ErrBusy
	}
	if response.Answers != nil || response.Allow == (response.Deny != "") {
		return ErrStale
	}
	selected := choice.reject
	if response.Allow {
		selected = choice.allow
	}
	if selected.Outcome.Outcome != "selected" || selected.Outcome.OptionID == "" {
		return ErrStale
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Commit before the deadline-bound write: cancellation by the caller
	// cannot strand a consumed token, and an uncertain write cannot replay.
	delete(p.requests, token.ID)
	delete(a.permissions, token.ID)
	if err := a.client.Reply(context.WithoutCancel(ctx), choice.id, selected); err != nil {
		p.emitLocked("control-expired", nil, &pending)
		return responseLost(err)
	}
	p.emitLocked("control-answered", nil, &pending)
	return nil
}
