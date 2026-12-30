package processhost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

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
	if err := a.onEvent(q); !errors.Is(err, errAgyDuplicatePermission) || len(a.replies) != 0 {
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
			if err := a.onEvent(permission); !errors.Is(err, errAgyDuplicatePermission) {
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

func TestAntigravityQuestionNotHeld(t *testing.T) {
	for _, mode := range []string{"disabled", "idle", "other-session", "url", "oversized"} {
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
			case "oversized":
				q.Params = bytes.Replace(q.Params, []byte("Choose"), bytes.Repeat([]byte("x"), 16<<10), 1)
			}
			if err := a.onEvent(q); err != nil {
				t.Fatal(err)
			}
			close(a.replies)
			a.sendReplies()
			if len(a.p.requests) != 0 || len(a.autoCancelling) != 0 || !bytes.Contains(wire.Bytes(), []byte(`"action":"cancel"`)) {
				t.Fatal(wire.String())
			}
		})
	}
}
