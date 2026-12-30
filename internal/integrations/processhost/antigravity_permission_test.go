package processhost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func permissionFixture(in *bufio.Scanner, out *json.Encoder, text string, id int) {
	params := map[string]any{"sessionId": agyID, "toolCall": map[string]string{"toolCallId": "edit1", "title": "Edit"}, "options": []any{
		map[string]string{"kind": "allow_always", "name": "Allow", "optionId": "permanent"},
		map[string]string{"kind": "reject_once", "name": "Reject", "optionId": "temporary"},
	}}
	_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": "rpc-id", "method": "session/request_permission", "params": params})
	if text == "abandon" {
		_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]string{"stopReason": "end_turn"}})
	} else {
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
	choices := h.adapter.permissions[token.ID]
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
