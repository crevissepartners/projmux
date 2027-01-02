package processhost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
)

// Provider IDs and selectable option IDs never become control tokens.
type agyControl struct {
	id            json.RawMessage
	question      bool
	allow, reject antigravity.PermissionResult
}

type agyCancellation struct {
	id       json.RawMessage
	question bool
}

func (a *agyAdapter) cancelRequest(c agyCancellation) error {
	if c.question {
		return a.client.Reply(context.Background(), c.id, antigravity.FormResult{Action: "cancel"})
	}
	return a.client.Reply(context.Background(), c.id, antigravity.CancelPermission())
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
	a.p.appendDiagnosticLocked([]byte(a.config.label() + " ACP " + reason + "\n"))
}

func (a *agyAdapter) receiveControlLocked(e antigravity.ACPEvent) error {
	key, err := a.controlKeyLocked(e.ID)
	if err != nil {
		return err
	}
	question := e.Method == "elicitation/create"
	if (question && a.config.Questions) || (!question && a.config.Permissions) {
		if retained, err := a.retainControlLocked(e, key, question); retained || err != nil {
			return err
		}
	}
	// A prompt in flight is already a turn for ID reuse purposes.
	// Keep a bounded history independent of the pending request limit.
	// Never evict an ID and risk writing a second reply in this turn.
	if a.p.turn != "" || a.writing != nil {
		if len(a.cancelledIDs) >= 4096 || len(key) > (1<<20)-a.cancelledBytes {
			return errAgyHistoryFull
		}
		if a.cancelledIDs == nil {
			a.cancelledIDs = make(map[string]bool)
		}
		a.cancelledIDs[key] = true
		a.cancelledBytes += len(key)
	}
	// Also fence replies outside a turn and during failed admission.
	if err := a.queueReply(agyReply{autoKey: key, cancellations: []agyCancellation{{id: e.ID, question: question}}}); err != nil {
		return err
	}
	if a.autoCancelling == nil {
		a.autoCancelling = make(map[string]bool)
	}
	a.autoCancelling[key] = true
	a.expiring++
	return nil
}

func (a *agyAdapter) clearCancelledLocked() {
	clear(a.cancelledIDs)
	a.cancelledBytes = 0
}

func (a *agyAdapter) controlKeyLocked(raw json.RawMessage) (string, error) {
	p := a.p
	// Normalize escaped string IDs, keeping the JSON type distinct.
	key := string(raw)
	if raw[0] == '"' {
		var id string
		if json.Unmarshal(raw, &id) != nil {
			return "", ErrStale
		}
		key = "s:" + id
	} else if key == "-0" {
		key = "0"
	}
	// Before admission the handle still carries the previous turn's
	// history. Only requests staged for this prompt count against it.
	used := p.usedRequests
	if p.turn == "" {
		used = nil
	}
	duplicate := used[key] || a.autoCancelling[key] || a.cancelledIDs[key]
	for _, event := range a.early {
		if event.pending != nil && event.pending.key == key {
			duplicate = true
			break
		}
	}
	if duplicate {
		a.rejectionLocked("duplicate control request ID")
		return "", errAgyDuplicateControl
	}
	return key, nil
}

func (a *agyAdapter) retainControlLocked(e antigravity.ACPEvent, key string, question bool) (bool, error) {
	p := a.p
	if p.state != "ready" || (p.turn == "" && a.writing == nil) || p.interrupt != "" || a.promptsDoneLocked() {
		return false, nil
	}
	used := p.usedRequests
	if p.turn == "" {
		used = nil
	}
	// Reserve both pending and expiry events, and the start event
	// that has not yet been published during a first prompt write.
	reserved := p.activeCriticalLocked() + len(p.requests) + 2*a.earlyControls
	if p.turn == "" {
		reserved++
	}
	if len(e.ID) > 256 || len(p.requests)+a.earlyControls >= p.host.limits.Requests ||
		len(used)+a.earlyControls >= p.host.limits.Events ||
		reserved+2 >= p.host.limits.Events {
		return false, nil
	}
	pending, ok := a.parseControlLocked(e, key, question)
	if !ok {
		return false, nil
	}
	if p.turn == "" {
		// A first prompt write releases p.mu. Stage only validated, bounded
		// requests in wire order; never issue a token before admission.
		a.early = append(a.early, agyEarlyEvent{pending: &pending})
		a.earlyControls++
	} else {
		a.publishControlLocked(pending)
	}
	return true, nil
}

func (a *agyAdapter) parseControlLocked(e antigravity.ACPEvent, key string, question bool) (agyPendingControl, bool) {
	p := a.p
	if question {
		input, ok := antigravity.FormInput(e.Params, p.session)
		if ok {
			if _, err := AntigravityQuestionDisplay(input); err != nil {
				p.emitLocked("question-rejected", json.RawMessage(`{"reason":"question display exceeds 16 KiB"}`), nil)
				return agyPendingControl{}, false
			}
		}
		return agyPendingControl{key: key, tool: "elicitation/create", input: input, choices: agyControl{id: e.ID, question: true}}, ok
	}
	const maxInput = 32 << 10
	const oversized = "permission request exceeds 32 KiB"
	if len(e.Params) > maxInput {
		a.rejectionLocked(oversized)
		return agyPendingControl{}, false
	}
	session := p.session
	if a.config.grok() {
		// A Grok subagent can ask under its own session. This child serves one
		// conversation, and the reply is bound to the request ID.
		var asked struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(e.Params, &asked) == nil && antigravity.IsUUIDLike(asked.SessionID) {
			session = asked.SessionID
		}
	}
	parsed, ok := antigravity.ParsePermission(e.Params, session)
	if !ok {
		return agyPendingControl{}, false
	}
	allow, canAllow := parsed.SelectOnce(true)
	reject, canReject := parsed.SelectOnce(false)
	input, err := json.Marshal(struct {
		ToolCall json.RawMessage `json:"toolCall"`
		Allow    bool            `json:"allowOnce"`
		Reject   bool            `json:"rejectOnce"`
	}{parsed.ToolCall, canAllow, canReject})
	if err != nil {
		return agyPendingControl{}, false
	}
	if len(input) > maxInput {
		a.rejectionLocked(oversized + " after encoding")
		return agyPendingControl{}, false
	}
	tool := parsed.Title
	if strings.TrimSpace(tool) == "" {
		tool = parsed.ToolCallID
	}
	// The 64 KiB control frame also carries the complete toolCall in
	// base64-encoded Input. Bound only the redundant JSON display label.
	if label, _ := json.Marshal(tool); len(label) > 1024 {
		tool = "Antigravity tool"
		if a.config.grok() {
			tool = "Grok tool"
		}
	}
	return agyPendingControl{key: key, tool: tool, input: input, choices: agyControl{id: e.ID, allow: allow, reject: reject}}, true

}

type agyPendingControl struct {
	key, tool string
	input     json.RawMessage
	choices   agyControl
}

func (a *agyAdapter) publishControlLocked(pending agyPendingControl) {
	p := a.p
	req := Request{ID: "agy-" + strconv.FormatUint(p.seq+1, 10), Connection: p.connection, Session: p.session, Turn: p.turn, Kind: "permission", Tool: pending.tool, Input: pending.input}
	if pending.choices.question {
		req.Kind = "question"
	}
	if a.controls == nil {
		a.controls = make(map[string]agyControl)
	}
	a.controls[req.ID] = pending.choices
	p.requests[req.ID] = req
	p.usedRequests[pending.key] = true
	p.emitLocked("control-pending", nil, &req)
}

// A final prompt result may arrive while a control write is blocked.
// Publish the decision first, then cancel remaining requests before idle.
func (a *agyAdapter) finishControlLocked(err error) error {
	if a.p.state == "ready" && (a.p.interrupt != "" || a.promptsDoneLocked()) {
		err = errors.Join(err, a.cancelControlsLocked(false))
	}
	a.control = false
	a.drainLocked()
	return err
}

// Only the reader may enqueue. A foreground caller owns admission or
// a finished prompt, and can write directly outside the host lock.
func (a *agyAdapter) cancelControlsLocked(reader bool) error {
	p := a.p
	if len(a.controls) == 0 {
		return nil
	}
	var ids []agyCancellation
	for _, id := range p.requestIDsLocked() {
		if perm, ok := a.controls[id]; ok {
			ids = append(ids, agyCancellation{id: perm.id, question: perm.question})
		}
	}
	clear(a.controls)
	p.expireLocked()
	if len(ids) == 0 {
		return nil
	}
	if reader {
		return a.queueCancellationsLocked(ids)
	}
	a.expiring++
	p.mu.Unlock()
	defer func() { p.mu.Lock(); a.expiring-- }()
	for _, cancellation := range ids {
		if err := a.cancelRequest(cancellation); err != nil {
			return fmt.Errorf("cancel control: %w", err)
		}
	}
	return nil
}

func (a *agyAdapter) queueCancellationsLocked(ids []agyCancellation) error {
	if err := a.queueReply(agyReply{cancellations: ids}); err != nil {
		return err
	}
	a.expiring++
	return nil
}

// A local refusal can leave the connection open. The submitting goroutine
// cannot enqueue on the reader-owned channel. Fence admission but release
// the host lock so incoming events can drain while we write cancellations.
func (a *agyAdapter) earlyControlFailureLocked(early []agyEarlyEvent) error {
	a.expiring++
	a.p.mu.Unlock()
	defer func() { a.p.mu.Lock(); a.expiring--; a.drainLocked() }()
	for _, event := range early {
		if event.pending != nil {
			if err := a.cancelRequest(agyCancellation{id: event.pending.choices.id, question: event.pending.choices.question}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c agyControl) result(pending Request, response Response, expire bool) (any, bool) {
	if c.question {
		if pending.Kind != "question" || response.Allow {
			return nil, false
		}
		if expire {
			return antigravity.FormResult{Action: "cancel"}, true
		}
		if response.Deny != "" {
			return antigravity.FormResult{Action: "decline"}, response.Deny == "decline" && response.Answers == nil
		}
		return antigravity.AcceptForm(pending.Input, response.Answers)
	}
	if pending.Kind != "permission" {
		return nil, false
	}
	if expire {
		return antigravity.CancelPermission(), true
	}
	if response.Answers != nil || response.Allow == (response.Deny != "") {
		return nil, false
	}
	selected := c.reject
	if response.Allow {
		selected = c.allow
	}
	return selected, selected.Outcome.Outcome == "selected" && selected.Outcome.OptionID != ""
}

// RespondControl submits exactly one offered permission decision or form
// response. A successful write does not establish provider consumption.
func (h *AntigravityHandle) RespondControl(ctx context.Context, auth Authority, token Request, response Response) error {
	return h.writeControl(ctx, auth, token, response, false)
}

// ExpireControl cancels a pending prompt without selecting an option.
func (h *AntigravityHandle) ExpireControl(ctx context.Context, auth Authority, token Request) error {
	return h.writeControl(ctx, auth, token, Response{}, true)
}

func (h *AntigravityHandle) QuestionsEnabled() bool {
	return h != nil && h.adapter != nil && h.adapter.config.Questions
}

func (h *AntigravityHandle) PermissionsEnabled() bool {
	return h != nil && h.adapter != nil && h.adapter.config.Permissions
}

func (h *AntigravityHandle) writeControl(ctx context.Context, auth Authority, token Request, response Response, expire bool) error {
	a := h.adapter
	p := a.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admitLocked(ctx, auth); err != nil {
		return err
	}
	pending, ok := p.requests[token.ID]
	choice, held := a.controls[token.ID]
	if !ok || !held || p.state != "ready" || p.interrupt != "" || p.turn != pending.Turn || token.Turn != pending.Turn || token.Session != pending.Session || token.Connection != pending.Connection || pending.Kind != token.Kind || token.Tool != pending.Tool || !bytes.Equal(token.Input, pending.Input) {
		return ErrStale
	}
	if a.control || a.writing != nil || a.promptsDoneLocked() {
		return ErrBusy
	}
	selected, valid := choice.result(pending, response, expire)
	if !valid {
		if choice.question {
			return ErrInvalidAnswer
		}
		return ErrStale
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Commit before the deadline-bound write: cancellation by the caller
	// cannot strand a consumed token, and an uncertain write cannot replay.
	a.control = true
	delete(a.controls, token.ID)
	// Leave request evidence until the write returns so an intervening
	// process exit can still expire it before publishing the terminal event.
	p.mu.Unlock()
	err := a.client.Reply(context.WithoutCancel(ctx), choice.id, selected)
	p.mu.Lock()
	if _, live := p.requests[token.ID]; !live {
		return a.finishControlLocked(ErrClosed)
	}
	delete(p.requests, token.ID)
	if err != nil {
		p.emitLocked("control-expired", nil, &pending)
		return a.finishControlLocked(responseLost(err))
	}
	if expire {
		p.emitLocked("control-expired", nil, &pending)
	} else {
		p.emitLocked("control-answered", nil, &pending)
	}
	return a.finishControlLocked(nil)
}
