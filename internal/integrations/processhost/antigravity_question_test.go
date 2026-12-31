package processhost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
)

func agyQuestionFixture(t *testing.T) (*agyAdapter, *permissionWire, antigravity.ACPEvent, antigravity.ACPEvent) {
	t.Helper()
	wire := new(permissionWire)
	p := &Handle{state: "ready", session: agyID, turn: "first", host: testHost(t, nil), requests: map[string]Request{}, usedRequests: map[string]bool{}}
	a := &agyAdapter{p: p, config: AntigravityConfig{Permissions: true}, client: antigravity.NewACP(wire, 1<<20), replies: make(chan agyReply, 8)}
	var b bytes.Buffer
	emitTestPermission(json.NewEncoder(&b), 91)
	var permission antigravity.ACPEvent
	if err := json.Unmarshal(b.Bytes(), &permission); err != nil {
		t.Fatal(err)
	}
	q := antigravity.ACPEvent{ID: json.RawMessage("91"), Method: "elicitation/create", Params: json.RawMessage(`{"sessionId":"` + agyID + `","mode":"form","message":"Choose","requestedSchema":{"type":"object","properties":{"q1":{"type":"string"}}}}`)}
	return a, wire, permission, q
}

func TestAntigravityQuestionDuplicate(t *testing.T) {
	a, _, permission, q := agyQuestionFixture(t)
	if err := a.onEvent(permission); err != nil || len(a.p.requests) != 1 {
		t.Fatal(err)
	}
	if err := a.onEvent(q); !errors.Is(err, errAgyDuplicateControl) || len(a.replies) != 0 {
		t.Fatal("duplicate would receive a second response", err)
	}
}

func TestAntigravityQuestionIDSpace(t *testing.T) {
	for _, mode := range []string{"active", "early", "disabled", "automatic", "escaped"} {
		t.Run(mode, func(t *testing.T) {
			a, _, permission, q := agyQuestionFixture(t)
			a.config.Questions = mode != "disabled"
			if mode == "early" {
				a.p.turn = ""
				a.writing = make(chan struct{})
			}
			if mode == "automatic" {
				q.Params = nil
			}
			if mode == "escaped" {
				q.ID = json.RawMessage(`"\u0061"`)
				permission.ID = json.RawMessage(`"a"`)
			}
			if err := a.onEvent(q); err != nil {
				t.Fatal(err)
			}
			if err := a.onEvent(permission); !errors.Is(err, errAgyDuplicateControl) {
				t.Fatal(err)
			}
		})
	}
}

func TestAntigravityQuestionExpiry(t *testing.T) {
	a, wire, permission, q := agyQuestionFixture(t)
	a.config.Questions = true
	q.ID = json.RawMessage(`"91"`)
	for _, e := range []antigravity.ACPEvent{permission, q} {
		if err := a.onEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	if len(a.p.requests) != 2 {
		t.Fatal(a.p.requests)
	}
	var found bool
	for _, r := range a.p.requests {
		if r.Kind == "question" {
			found = true
			if r.Turn != "first" || r.Session != agyID || r.ID == "91" || bytes.Contains(r.Input, []byte("sessionId")) || !bytes.Contains(r.Input, []byte("Choose")) {
				t.Fatal(r)
			}
		}
	}
	if !found {
		t.Fatal("no pending question")
	}
	if err := a.finish("first", "", json.RawMessage(`{"stopReason":"end_turn"}`), nil); err != nil {
		t.Fatal(err)
	}
	close(a.replies)
	a.sendReplies()
	if len(a.p.requests) != 0 || a.p.turn != "" || bytes.Count(wire.Bytes(), []byte(`"action":"cancel"`)) != 1 || bytes.Count(wire.Bytes(), []byte("cancelled")) != 1 {
		t.Fatal(wire.String())
	}
}

func TestAntigravityQuestionAdmissionFailure(t *testing.T) {
	a, wire, _, q := agyQuestionFixture(t)
	a.config.Questions = true
	a.p.turn = ""
	a.writing = make(chan struct{})
	if err := a.onEvent(q); err != nil || len(a.early) != 1 || len(a.p.requests) != 0 {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	a.p.mu.Lock()
	err := a.promptLocked(ctx, "ask", nil, nil)
	a.p.mu.Unlock()
	if !errors.Is(err, context.Canceled) || len(a.early) != 0 || !bytes.Contains(wire.Bytes(), []byte(`"action":"cancel"`)) {
		t.Fatal(err, wire.String())
	}
}

func oversizedQuestionDisplay(t *testing.T) json.RawMessage {
	t.Helper()
	var q antigravity.ACPEvent
	fields := map[string]any{}
	for i := 1; i <= 16; i++ {
		fields["q"+strconv.Itoa(i)] = map[string]string{"type": "string"}
	}
	q.Params, _ = json.Marshal(map[string]any{"sessionId": agyID, "mode": "form", "message": string(bytes.Repeat([]byte("x"), 15700)), "requestedSchema": map[string]any{"type": "object", "properties": fields}})
	if _, ok := antigravity.FormInput(q.Params, agyID); !ok {
		t.Fatal("fixture must fit before display conversion")
	}
	return q.Params
}

func TestAntigravityQuestionRejectionCapacity(t *testing.T) {
	a, _, permission, q := agyQuestionFixture(t)
	a.config.Questions = true
	a.p.host.limits.Events = 16
	bad := q
	bad.Params = oversizedQuestionDisplay(t)
	for i := 0; i < 2*a.p.host.limits.Events; i++ {
		bad.ID = json.RawMessage(strconv.Itoa(1000 + i))
		if err := a.onEvent(bad); err != nil {
			t.Fatal(err)
		}
		close(a.replies)
		a.sendReplies()
		a.replies = make(chan agyReply, 8)
	}
	q.ID = json.RawMessage("92")
	for _, e := range []antigravity.ACPEvent{permission, q} {
		if err := a.onEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	if len(a.p.requests) != 2 || len(a.replies) != 0 || len(a.p.events) > a.p.host.limits.Events {
		t.Fatalf("after repeated rejections: pending=%d queued=%d events=%d", len(a.p.requests), len(a.replies), len(a.p.events))
	}
}

func TestAntigravityQuestionNotHeld(t *testing.T) {
	for _, mode := range []string{"disabled", "idle", "other-session", "url", "invalid-field", "oversized", "oversized-display"} {
		t.Run(mode, func(t *testing.T) {
			a, wire, _, q := agyQuestionFixture(t)
			a.config.Questions = mode != "disabled"
			switch mode {
			case "idle":
				a.p.turn = ""
			case "other-session":
				a.p.session = "other"
			case "url":
				q.Params = bytes.Replace(q.Params, []byte("form"), []byte("url"), 1)
			case "invalid-field":
				q.Params = bytes.Replace(q.Params, []byte("string"), []byte("object"), 1)
			case "oversized-display":
				q.Params = oversizedQuestionDisplay(t)
			case "oversized":
				q.Params = bytes.Replace(q.Params, []byte("Choose"), bytes.Repeat([]byte("x"), 16<<10), 1)
			}
			if err := a.onEvent(q); err != nil {
				t.Fatal(err)
			}
			if mode == "oversized-display" {
				if len(a.p.events) != 1 || a.p.events[0].Kind != "question-rejected" || string(a.p.events[0].Raw) != `{"reason":"question display exceeds 16 KiB"}` {
					t.Fatal("missing bounded display rejection")
				}
			}
			close(a.replies)
			a.sendReplies()
			if len(a.p.requests) != 0 || len(a.autoCancelling) != 0 || !bytes.Contains(wire.Bytes(), []byte(`"action":"cancel"`)) {
				t.Fatal(wire.String())
			}
		})
	}
}

func TestAntigravityQuestionAfterAutoReply(t *testing.T) {
	for _, early := range []bool{false, true} {
		a, wire, permission, q := agyQuestionFixture(t)
		if early {
			a.p.turn = ""
			a.writing = make(chan struct{})
		}
		if err := a.onEvent(q); err != nil {
			t.Fatal(err)
		}
		close(a.replies)
		a.sendReplies()
		if !bytes.Contains(wire.Bytes(), []byte(`"action":"cancel"`)) {
			t.Fatal(wire.String())
		}
		if early {
			a.writing = nil
			a.p.usedTurns = map[string]bool{}
			a.p.beginTurnLocked("admitted", TurnOriginHost)
			a.clearEarlyLocked()
		}
		if err := a.onEvent(permission); !errors.Is(err, errAgyDuplicateControl) || len(a.p.requests) != 0 {
			t.Errorf("early=%t: reused cancelled question ID: %v", early, err)
		}
	}
}

func TestAntigravityQuestionCancelledIDLifetime(t *testing.T) {
	for _, failed := range []bool{true, false} {
		a, _, permission, q := agyQuestionFixture(t)
		if failed {
			a.p.turn = ""
			a.writing = make(chan struct{})
		}
		if err := a.onEvent(q); err != nil {
			t.Fatal(err)
		}
		close(a.replies)
		a.sendReplies()
		if failed {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			a.p.mu.Lock()
			err := a.promptLocked(ctx, "ask", nil, nil)
			a.p.mu.Unlock()
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		} else if err := a.finish("first", "", json.RawMessage(`{"stopReason":"end_turn"}`), nil); err != nil {
			t.Fatal(err)
		}
		if a.p.turn != "" || len(a.cancelledIDs) != 0 || a.cancelledBytes != 0 {
			t.Fatal("stale history")
		}
		a.p.turn = "second"
		if err := a.onEvent(permission); err != nil || len(a.p.requests) != 1 {
			t.Fatal(err)
		}
	}
}

func TestAntigravityQuestionDuringFailedWrite(t *testing.T) {
	a, _, permission, q := agyQuestionFixture(t)
	a.config.Questions = true
	a.p.turn = ""
	a.writing = make(chan struct{})
	if err := a.onEvent(q); err != nil {
		t.Fatal(err)
	}
	g := &agyDecisionGate{entered: make(chan struct{}), release: make(chan struct{})}
	a.client = antigravity.NewACP(g, 1<<20)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	done := make(chan error, 1)
	go func() {
		a.p.mu.Lock()
		defer a.p.mu.Unlock()
		done <- a.promptLocked(ctx, "ask", nil, nil)
	}()
	select {
	case <-g.entered:
	case <-time.After(3 * time.Second):
		close(g.release)
		t.Fatal("no cancellation")
	}
	err := a.onEvent(permission)
	close(g.release)
	if writeErr := <-done; !errors.Is(writeErr, context.Canceled) || !errors.Is(err, errAgyDuplicateControl) {
		t.Fatal(writeErr, err)
	}
}

func TestAntigravityQuestionHistoryFence(t *testing.T) {
	for _, mode := range []string{"idle", "steer", "count", "bytes"} {
		t.Run(mode, func(t *testing.T) {
			a, _, permission, q := agyQuestionFixture(t)
			if mode == "idle" {
				a.p.turn = ""
			}
			if mode == "count" {
				a.cancelledIDs = map[string]bool{}
				for i := range 4096 {
					a.cancelledIDs["s:"+strconv.Itoa(i)] = true
				}
			}
			if mode == "bytes" {
				a.cancelledBytes = 1 << 20
			}
			err := a.onEvent(q)
			if mode == "count" || mode == "bytes" {
				if err == nil || err.Error() != "agy ACP cancellation history full" {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if mode == "idle" {
				if len(a.cancelledIDs) != 0 {
					t.Fatal("idle cancellation consumed turn history")
				}
				if err := a.onEvent(permission); !errors.Is(err, errAgyDuplicateControl) {
					t.Fatal(err)
				}
				return
			}
			close(a.replies)
			a.sendReplies()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			a.p.mu.Lock()
			err = a.promptLocked(ctx, "extra", nil, nil)
			a.p.mu.Unlock()
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if err := a.onEvent(permission); !errors.Is(err, errAgyDuplicateControl) {
				t.Fatal("steer failure lost history", err)
			}
		})
	}
}

func TestAntigravityQuestionHistoryFailure(t *testing.T) {
	for _, mode := range []string{"count", "bytes"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			launch := agyLaunch(t, "new")
			b := launch.Binding
			h, err := testHost(t, nil).StartAntigravity(ctx, launch, AntigravityConfig{})
			if err != nil {
				t.Fatal(err)
			}
			a := h.adapter
			// Pre-fill the budget so a single automatic cancellation hits the limit.
			a.p.mu.Lock()
			if mode == "bytes" {
				a.cancelledBytes = 1 << 20
			} else {
				a.cancelledIDs = map[string]bool{}
				for i := range 4096 {
					a.cancelledIDs["s:"+strconv.Itoa(i)] = true
				}
			}
			a.p.mu.Unlock()
			// The provider can close the stream before Turn returns.
			_ = h.Turn(ctx, Authority{Binding: b, Connection: b.Operation, Session: agyID}, "turn1", "permission")
			end, err := h.Wait(ctx, b)
			if err != nil || end.Failure != "agy ACP cancellation history full" {
				t.Fatalf("failure=%q err=%v", end.Failure, err)
			}
		})
	}
}
