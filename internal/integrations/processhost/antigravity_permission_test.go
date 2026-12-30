package processhost

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
)

func permissionFixture(in *bufio.Scanner, out *json.Encoder, text string, id int) {
	params := map[string]any{"sessionId": agyID, "toolCall": map[string]string{"toolCallId": "edit1", "title": "Edit"}, "options": []any{
		map[string]string{"kind": "allow_always", "name": "Allow", "optionId": "permanent"},
		map[string]string{"kind": "reject_once", "name": "Reject", "optionId": "temporary"},
	}}
	if text == "oversize" {
		params["private"] = strings.Repeat("secret", 6000)
	}
	request := map[string]any{"jsonrpc": "2.0", "id": "rpc-id", "method": "session/request_permission", "params": params}
	_ = out.Encode(request)
	if text == "duplicate" {
		_ = out.Encode(request)
		time.Sleep(time.Hour)
	}
	if text == "broken-input" {
		time.Sleep(time.Hour)
	}
	if text == "abandon" {
		_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]string{"stopReason": "end_turn"}})
	} else if text != "oversize" {
		var notification struct{ Method string }
		if !in.Scan() || json.Unmarshal(in.Bytes(), &notification) != nil || notification.Method != "session/cancel" {
			os.Exit(61)
		}
	}
	var reply struct {
		ID     string
		Result struct {
			Outcome struct{ Outcome, OptionID string }
		}
	}
	if !in.Scan() || json.Unmarshal(in.Bytes(), &reply) != nil || reply.ID != "rpc-id" || reply.Result.Outcome.Outcome != "cancelled" || reply.Result.Outcome.OptionID != "" {
		os.Exit(62)
	}
	if text != "abandon" {
		_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]string{"stopReason": "cancelled"}})
	}
}

func TestAntigravityPermissionLifetime(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	launch := agyLaunch(t, "new")
	b := launch.Binding
	h, err := testHost(t, nil).StartAntigravity(ctx, launch, AntigravityConfig{Permissions: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Stop(b); _, _ = h.Wait(ctx, b) }()
	auth := Authority{Binding: b, Connection: b.Operation, Session: agyID}
	wait := func(pending bool) Snapshot {
		t.Helper()
		for {
			ch, err := h.Changed(b)
			if err != nil {
				t.Fatal(err)
			}
			s, err := h.Observe(b)
			if err != nil || s.State != "ready" {
				t.Fatal(s, err)
			}
			if pending && len(s.Pending) == 1 || !pending && s.Turn == "" && len(s.Pending) == 0 {
				return s
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-ch:
			}
		}
	}
	if err := h.Turn(ctx, auth, "turn1", "permission"); err != nil {
		t.Fatal(err)
	}
	token := wait(true).Pending[0]
	h.adapter.p.mu.Lock()
	choices := h.adapter.controls[token.ID]
	h.adapter.p.mu.Unlock()
	if choices.allow.Outcome.Outcome != "cancelled" || choices.reject.Outcome.OptionID != "temporary" {
		t.Fatal("owner retained the wrong choices")
	}
	if token.ID == "rpc-id" || token.Kind != "permission" || token.Tool != "Edit" || token.Turn != "turn1" || token.Session != agyID || token.Connection != b.Operation || !strings.Contains(string(token.Input), `"allowOnce":false,"rejectOnce":true`) {
		t.Fatal(token)
	}
	if _, err := h.Deliver(ctx, auth, "extra", "turn1", "append", true); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	stale := auth
	stale.Binding.Generation = "old"
	if err := h.Interrupt(ctx, stale, "turn1"); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if err := h.Interrupt(ctx, auth, "turn1"); err != nil {
		t.Fatal(err)
	}
	wait(false)
	if err := h.Turn(ctx, auth, "turn2", "abandon"); err != nil {
		t.Fatal(err)
	}
	wait(false)
	if err := h.Turn(ctx, auth, "turn3", "next"); err != nil {
		t.Fatal(err)
	}
	wait(false)
	events, _, err := h.Events(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, event := range events {
		if event.Kind == "control-pending" {
			ids = append(ids, event.Request.ID)
		}
		if event.Kind == "control-expired" {
			ids = append(ids, event.Request.ID)
		}
	}
	if len(ids) != 4 || ids[0] != ids[1] || ids[2] != ids[3] || ids[0] == ids[2] {
		t.Fatal(ids)
	}
}

func steerPermissionFixture(in *bufio.Scanner, out *json.Encoder, order string, primary int) {
	var steer struct {
		ID     int
		Method string
	}
	if !in.Scan() || json.Unmarshal(in.Bytes(), &steer) != nil || steer.Method != "session/prompt" {
		os.Exit(63)
	}
	first, last := primary, steer.ID
	if order == "steer-first" {
		first, last = last, first
	}
	for i, id := range []int{first, last} {
		params := map[string]any{"sessionId": agyID, "toolCall": map[string]string{"toolCallId": "call"}, "options": []any{map[string]string{"kind": "allow_once", "name": "Allow", "optionId": "once"}}}
		_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": 100 + i, "method": "session/request_permission", "params": params})
		_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]string{"stopReason": "end_turn"}})
	}
	seen := map[int]bool{}
	for range 2 {
		var reply struct {
			ID     int
			Result struct{ Outcome struct{ Outcome string } }
		}
		if !in.Scan() || json.Unmarshal(in.Bytes(), &reply) != nil || reply.Result.Outcome.Outcome != "cancelled" {
			os.Exit(64)
		}
		seen[reply.ID] = true
	}
	if !seen[100] || !seen[101] {
		os.Exit(65)
	}
}

func TestAntigravitySteeredPermissionLifetime(t *testing.T) {
	for _, order := range []string{"primary-first", "steer-first"} {
		t.Run(order, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			launch := agyLaunch(t, "new")
			b := launch.Binding
			h, err := testHost(t, nil).StartAntigravity(ctx, launch, AntigravityConfig{Permissions: true})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = h.Stop(b); _, _ = h.Wait(ctx, b) }()
			auth := Authority{Binding: b, Connection: b.Operation, Session: agyID}
			if err := h.Turn(ctx, auth, "initial", order); err != nil {
				t.Fatal(err)
			}
			if _, err := h.Deliver(ctx, auth, "extra", "initial", "append", true); err != nil {
				t.Fatal(err)
			}
			for {
				ch, err := h.Changed(b)
				if err != nil {
					t.Fatal(err)
				}
				events, s, err := h.Events(b, 0)
				if err != nil || s.State != "ready" {
					t.Fatal(s, err)
				}
				if s.Turn == "" {
					var kinds []string
					for _, e := range events {
						if e.Request != nil {
							kinds = append(kinds, e.Kind)
						}
					}
					if strings.Join(kinds, ",") != "control-pending,control-pending,control-expired,control-expired" {
						t.Fatal(kinds)
					}
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-ch:
				}
			}
		})
	}
}

func TestAntigravityPermissionWriteLoss(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	launch := agyLaunch(t, "new")
	b := launch.Binding
	h, err := testHost(t, nil).StartAntigravity(ctx, launch, AntigravityConfig{Permissions: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Stop(b); _, _ = h.Wait(ctx, b) }()
	auth := Authority{Binding: b, Connection: b.Operation, Session: agyID}
	if err := h.Turn(ctx, auth, "turn", "broken-input"); err != nil {
		t.Fatal(err)
	}
	var token Request
	for {
		ch, err := h.Changed(b)
		if err != nil {
			t.Fatal(err)
		}
		s, err := h.Observe(b)
		if err != nil || s.State != "ready" {
			t.Fatal(s, err)
		}
		if len(s.Pending) == 1 {
			token = s.Pending[0]
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ch:
		}
	}
	// Break the owner write end, not just the child's stdin: the
	// supervisor may still hold a reference to the read end.
	if err := h.adapter.stream.(agyStream).in.Close(); err != nil {
		t.Fatal(err)
	}
	decision := Response{Deny: "reject"}
	if err := h.RespondPermission(ctx, auth, token, decision); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	if err := h.RespondPermission(ctx, auth, token, decision); err == nil {
		t.Fatal("replayed lost answer")
	}
	events, s, err := h.Events(b, 0)
	if err != nil || len(s.Pending) != 0 {
		t.Fatal(s, err)
	}
	expired := 0
	for _, e := range events {
		if e.Kind == "control-answered" {
			t.Fatal("false acknowledgement")
		}
		if e.Kind == "control-expired" {
			expired++
		}
	}
	if expired != 1 {
		t.Fatal(expired)
	}
}

func TestAntigravityPermissionDiagnostics(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	launch := agyLaunch(t, "new")
	b := launch.Binding
	h, err := testHost(t, nil).StartAntigravity(ctx, launch, AntigravityConfig{Permissions: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Stop(b); _, _ = h.Wait(ctx, b) }()
	auth := Authority{Binding: b, Connection: b.Operation, Session: agyID}
	if err := h.Turn(ctx, auth, "turn1", "oversize"); err != nil {
		t.Fatal(err)
	}
	for {
		ch, err := h.Changed(b)
		if err != nil {
			t.Fatal(err)
		}
		s, err := h.Observe(b)
		if err != nil || s.State != "ready" || len(s.Pending) > 0 {
			t.Fatal("unexpected permission state", s.State, err)
		}
		if s.Turn == "" {
			if !strings.Contains(s.Diagnostic, "exceeds 32 KiB") || strings.Contains(s.Diagnostic, "secret") || strings.Contains(s.Diagnostic, "rpc-id") {
				t.Fatal("missing or unsafe size diagnostic")
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ch:
		}
	}
	// The duplicate can terminate the connection before admission returns.
	delivery, err := h.Deliver(ctx, auth, "turn2", "", "duplicate", false)
	if !delivery.WriteAttempted || (err != nil && !errors.Is(err, ErrClosed)) {
		t.Fatal(delivery, err)
	}
	end, err := h.Wait(ctx, b)
	if err != nil || end.Failure != "agy ACP duplicate permission request ID" {
		t.Fatal(end.Failure, err)
	}
	events, _, err := h.Events(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == "permission-rejected" && string(event.Raw) == `{"reason":"duplicate permission request ID"}` && event.Request == nil {
			return
		}
	}
	t.Fatal("missing duplicate ID diagnostic event")
}

func emitTestPermission(out *json.Encoder, id int) {
	_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/request_permission", "params": map[string]any{
		"sessionId": agyID, "toolCall": map[string]string{"toolCallId": "edit", "title": "Edit"},
		"options": []map[string]string{{"kind": "reject_once", "name": "Reject", "optionId": "deny"}},
	}})
}

func permissionBurstFixture(in *bufio.Scanner, out *json.Encoder, id int) {
	for i := range 32 {
		emitTestPermission(out, i+1)
	}
	// Hold the reply writer on a large method-not-found frame.
	for _, suffix := range []string{"a", "b"} {
		_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": strings.Repeat("x", 256<<10) + suffix, "method": "fixture/unknown"})
	}
	_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]string{"stopReason": "end_turn"}})
	for {
		if _, err := os.Stat("resume-read"); err == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	for range 2 {
		var reply struct{ Error struct{ Code int } }
		if !in.Scan() || json.Unmarshal(in.Bytes(), &reply) != nil || reply.Error.Code != -32601 {
			os.Exit(68)
		}
	}
	var seen [33]bool
	for range 32 {
		var reply struct {
			ID     int
			Result struct{ Outcome struct{ Outcome string } }
		}
		if !in.Scan() || json.Unmarshal(in.Bytes(), &reply) != nil || reply.ID < 1 || reply.ID > 32 || seen[reply.ID] || reply.Result.Outcome.Outcome != "cancelled" {
			os.Exit(69)
		}
		seen[reply.ID] = true
	}
}

func TestAntigravityPermissionBurst(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	launch := agyLaunch(t, "new")
	b := launch.Binding
	h, err := testHost(t, func(_ *Transactions, l *Limits) { l.Write = 3 * time.Second }).StartAntigravity(ctx, launch, AntigravityConfig{Permissions: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Stop(b); _, _ = h.Wait(ctx, b) }()
	auth := Authority{Binding: b, Connection: b.Operation, Session: agyID}
	if err := h.Turn(ctx, auth, "first", "burst"); err != nil {
		t.Fatal(err)
	}
	wait := func(expired bool) {
		t.Helper()
		for {
			ch, err := h.Changed(b)
			if err != nil {
				t.Fatal(err)
			}
			events, s, err := h.Events(b, 0)
			if err != nil || s.State != "ready" {
				t.Fatal(s.State, s.Failure, err)
			}
			if !expired && s.Turn == "" {
				return
			}
			count := 0
			for _, e := range events {
				if e.Kind == "control-expired" {
					count++
				}
			}
			if expired && count == 32 {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-ch:
			}
		}
	}
	wait(true)
	if err := h.Turn(ctx, auth, "blocked", "early"); !errors.Is(err, ErrBusy) {
		t.Fatal("turn fence", err)
	}
	if err := os.WriteFile(launch.Command.Dir+"/resume-read", nil, 0600); err != nil {
		t.Fatal(err)
	}
	wait(false)
	if err := h.Turn(ctx, auth, "second", "next"); err != nil {
		t.Fatal(err)
	}
	wait(false)
}

type permissionWire struct{ bytes.Buffer }

func (*permissionWire) Close() error { return nil }

func TestAntigravityPermissionPrewriteFailure(t *testing.T) {
	wire := new(permissionWire)
	p := &Handle{state: "ready", session: agyID, host: testHost(t, func(_ *Transactions, l *Limits) { l.Requests = 1 })}
	a := &agyAdapter{p: p, writing: make(chan struct{}), client: antigravity.NewACP(wire, 1<<20)}
	a.session.Server.Capabilities.Prompt.Image = true
	var frame struct{ ID, Params json.RawMessage }
	var input bytes.Buffer
	emitTestPermission(json.NewEncoder(&input), 91)
	if err := json.Unmarshal(input.Bytes(), &frame); err != nil {
		t.Fatal(err)
	}
	event := antigravity.ACPEvent{ID: frame.ID, Params: frame.Params}
	if ok, err := a.testRetainPermissionLocked(event); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := a.testRetainPermissionLocked(event); ok || !errors.Is(err, errAgyDuplicatePermission) {
		t.Fatal("duplicate", ok, err)
	}
	event.ID = json.RawMessage("92")
	if ok, err := a.testRetainPermissionLocked(event); ok || err != nil {
		t.Fatal("capacity", ok, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p.mu.Lock()
	err := a.promptLocked(ctx, "look", [][]byte{[]byte("GIF89a")}, nil)
	p.mu.Unlock()
	if !errors.Is(err, context.Canceled) || len(a.early) != 0 || len(p.requests) != 0 {
		t.Fatal(err)
	}
	var reply struct {
		ID     int
		Result struct{ Outcome struct{ Outcome string } }
	}
	if json.Unmarshal(wire.Bytes(), &reply) != nil || reply.ID != 91 || reply.Result.Outcome.Outcome != "cancelled" {
		t.Fatal("missing prewrite cancellation")
	}
}

func TestAntigravityPermissionAutomaticFence(t *testing.T) {
	wire := new(permissionWire)
	p := &Handle{state: "ready", session: agyID, turn: "first", host: testHost(t, nil)}
	a := &agyAdapter{p: p, client: antigravity.NewACP(wire, 1<<20), replies: make(chan agyReply, 3)}
	for _, id := range []string{"1", "2", "3"} {
		if err := a.onEvent(antigravity.ACPEvent{Method: "session/request_permission", ID: json.RawMessage(id)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.finish("first", "", json.RawMessage(`{"stopReason":"end_turn"}`), nil); err != nil {
		t.Fatal(err)
	}
	if p.turn != "first" {
		t.Fatal("released turn before automatic cancellation")
	}
	close(a.replies)
	a.sendReplies()
	if p.turn != "" || strings.Count(wire.String(), "cancelled") != 3 {
		t.Fatal("automatic cancellation failed")
	}
}

// The previous turn's ID history is not cleared until beginTurnLocked.
// A new prompt can already receive a request while its write returns.
func TestAntigravityPermissionEarlyIDReuse(t *testing.T) {
	p := &Handle{state: "ready", session: agyID, host: testHost(t, func(_ *Transactions, l *Limits) { l.Events = 4 }), usedRequests: map[string]bool{"91": true, "92": true, "93": true, "94": true}}
	a := &agyAdapter{p: p, writing: make(chan struct{})}
	var input bytes.Buffer
	emitTestPermission(json.NewEncoder(&input), 91)
	var frame struct{ ID, Params json.RawMessage }
	if err := json.Unmarshal(input.Bytes(), &frame); err != nil {
		t.Fatal(err)
	}
	event := antigravity.ACPEvent{ID: frame.ID, Params: frame.Params}
	if ok, err := a.testRetainPermissionLocked(event); !ok || err != nil {
		t.Fatal("previous turn leaked into admission", ok, err)
	}
	if ok, err := a.testRetainPermissionLocked(event); ok || !errors.Is(err, errAgyDuplicatePermission) {
		t.Fatal("accepted duplicate in same write", ok, err)
	}
}

func TestAntigravityUnownedQuestionFence(t *testing.T) {
	wire := new(permissionWire)
	p := &Handle{state: "ready", session: agyID, turn: "first", host: testHost(t, nil)}
	a := &agyAdapter{p: p, client: antigravity.NewACP(wire, 1<<20), replies: make(chan agyReply, 3)}
	for _, event := range []antigravity.ACPEvent{
		{Method: "elicitation/create"},
		{Method: "session/request_permission", ID: json.RawMessage("7")},
		{Method: "elicitation/create", ID: json.RawMessage(`"7"`), Params: json.RawMessage(`{"mode":"url","message":"private"}`)},
		{Method: "elicitation/create", ID: json.RawMessage("8"), Params: json.RawMessage(`{"mode":"form"}`)},
	} {
		if err := a.onEvent(event); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.finish("first", "", json.RawMessage(`{"stopReason":"end_turn"}`), nil); err != nil {
		t.Fatal(err)
	}
	if a.expiring != 3 || p.turn != "first" {
		t.Fatal("missing cancellation fence")
	}
	close(a.replies)
	a.sendReplies()
	if p.turn != "" || a.expiring != 0 {
		t.Fatal("turn remained fenced")
	}
	d := json.NewDecoder(bytes.NewReader(wire.Bytes()))
	for i, id := range []string{"7", `"7"`, "8"} {
		var reply struct{ ID, Result json.RawMessage }
		want := `{"action":"cancel"}`
		if i == 0 {
			want = `{"outcome":{"outcome":"cancelled"}}`
		}
		if d.Decode(&reply) != nil || string(reply.ID) != id || string(reply.Result) != want {
			t.Fatal(wire.String())
		}
	}
	if d.More() {
		t.Fatal("unexpected reply")
	}
}

func (a *agyAdapter) testRetainPermissionLocked(e antigravity.ACPEvent) (bool, error) {
	key, err := a.controlKeyLocked(e.ID)
	if err != nil {
		return false, err
	}
	return a.retainControlLocked(e, key, false)
}
