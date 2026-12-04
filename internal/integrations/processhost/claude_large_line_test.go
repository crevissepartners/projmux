package processhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// largeLineFixture writes one provider line larger than the host's frame limit
// for a "large:<kind>:<bytes>" prompt. The payload is generated, never read from
// a file. The maps encode with sorted keys, so "request_id", "session_id" and
// "type" follow the large value on the wire.
func largeLineFixture(encoder *json.Encoder, prompt string, result func()) bool {
	spec, ok := strings.CutPrefix(prompt, "large:")
	if !ok {
		return false
	}
	kind, size, _ := strings.Cut(spec, ":")
	n, err := strconv.Atoi(size)
	if err != nil {
		panic(err)
	}
	large := strings.Repeat("A", n)
	switch kind {
	case "user":
		_ = encoder.Encode(map[string]any{"type": "user", "session_id": "session", "parent_tool_use_id": nil, "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "content": large}}}})
		result()
	case "result":
		_ = encoder.Encode(map[string]any{"type": "result", "subtype": "success", "is_error": false, "session_id": "session", "result": large})
	case "failed-result":
		_ = encoder.Encode(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": "session", "result": large})
	case "unknown":
		_ = encoder.Encode(map[string]any{"type": "command_lifecycle", "session_id": "session", "detail": large})
		result()
	case "control":
		// No result here: the turn ends only after the host answers.
		_ = encoder.Encode(map[string]any{"type": "control_request", "request_id": "large-request", "request": map[string]any{"subtype": "can_use_tool", "tool_name": "Write", "input": map[string]any{"content": large}}})
	case "garbage":
		_, _ = fmt.Println(large)
		result()
	default:
		panic(kind)
	}
	return true
}

type droppedPayload struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	IsError *bool  `json:"is_error"`
	Dropped struct {
		Reason string `json:"reason"`
		Bytes  int    `json:"bytes"`
		Limit  int    `json:"limit"`
	} `json:"projmux_dropped"`
}

func droppedEvent(t *testing.T, p *Handle, kind string) (droppedPayload, []byte) {
	t.Helper()
	for _, event := range eventsOf(p, kind) {
		var line droppedPayload
		if json.Unmarshal(event.Raw, &line) == nil && line.Dropped.Reason != "" {
			return line, event.Raw
		}
	}
	t.Fatalf("no %s event marks a dropped line", kind)
	return droppedPayload{}, nil
}

// settle waits for the turn to close and fails if the line cost the process.
func settle(t *testing.T, p *Handle) Snapshot {
	t.Helper()
	s := observeUntil(t, p, func(s Snapshot) bool { return s.State == "exited" || s.State == "ready" && s.Turn == "" })
	if s.State != "ready" || s.Failure != "" || s.Exit != nil || hasEvent(p, "protocol-error") {
		t.Fatalf("large line stopped the provider: state=%s failure=%q", s.State, s.Failure)
	}
	return s
}

// usableAfter proves the next turn, a question answer and an interrupt work.
func usableAfter(t *testing.T, p *Handle) {
	t.Helper()
	turn(t, p, "after-ordinary", "ordinary")
	settle(t, p)
	turn(t, p, "after-question", "question")
	s := observeUntil(t, p, func(s Snapshot) bool { return len(s.Pending) == 1 })
	if err := p.Respond(context.Background(), authority(p), s.Pending[0], Response{Answers: map[string]string{"Color?": "blue"}}); err != nil {
		t.Fatal(err)
	}
	settle(t, p)
	turn(t, p, "after-interrupt", "interrupt")
	if err := p.Interrupt(context.Background(), authority(p), "after-interrupt"); err != nil {
		t.Fatal(err)
	}
	observeUntil(t, p, func(Snapshot) bool { return hasEvent(p, "interrupt-ack") })
}

func TestClaudeLargeProviderLineKeepsRunning(t *testing.T) {
	// 1 MiB is the default frame limit; 2 and 8 MiB are tool results of the
	// size a photo produces.
	for _, size := range []int{1 << 20, 2 << 20, 8 << 20} {
		for _, tc := range []struct{ kind, event, frame, subtype string }{
			{"user", "output", "user", ""},
			{"result", "turn-result", "result", "success"},
			{"failed-result", "turn-result", "result", "error_during_execution"},
			{"unknown", "provider-event", "command_lifecycle", ""},
		} {
			t.Run(fmt.Sprintf("%s/%d", tc.kind, size), func(t *testing.T) {
				p := start(t, testHost(t, nil), "normal")
				bound(t, p)
				turn(t, p, "large", fmt.Sprintf("large:%s:%d", tc.kind, size))
				s := settle(t, p)
				line, raw := droppedEvent(t, p, tc.event)
				limit := DefaultLimits().FrameBytes
				if line.Type != tc.frame || line.Subtype != tc.subtype || line.Dropped.Reason != "frame-limit" || line.Dropped.Bytes <= size || line.Dropped.Limit != limit || len(raw) > 1024 {
					t.Fatalf("dropped marker (%d bytes): %+v", len(raw), line)
				}
				if tc.event == "turn-result" && (line.IsError == nil || *line.IsError != (tc.kind == "failed-result")) {
					t.Fatalf("result marker lost its error state: %s", raw)
				}
				if !strings.Contains(s.Diagnostic, "dropped provider output line") || len(s.Diagnostic) > DefaultLimits().DiagnosticBytes {
					t.Fatalf("diagnostic: %q", s.Diagnostic)
				}
				for _, event := range events(p) {
					if len(event.Raw) >= limit {
						t.Fatalf("%s event retained %d bytes", event.Kind, len(event.Raw))
					}
				}
				usableAfter(t, p)
			})
		}
	}
}

func TestClaudeLargeControlRequestIsDeniedNotTruncated(t *testing.T) {
	for _, size := range []int{1 << 20, 8 << 20} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			p := start(t, testHost(t, nil), "normal")
			bound(t, p)
			turn(t, p, "large", fmt.Sprintf("large:control:%d", size))
			s := settle(t, p)
			if len(s.Pending) != 0 || hasEvent(p, "control-pending") {
				t.Fatalf("a request without its input was offered for an answer: %+v", s.Pending)
			}
			// The fixture echoes the control response it received on stdin.
			var response map[string]any
			for _, event := range eventsOf(p, "output") {
				var frame struct {
					Echo struct {
						Response struct {
							ID       string         `json:"request_id"`
							Response map[string]any `json:"response"`
						} `json:"response"`
					} `json:"response_echo"`
				}
				if json.Unmarshal(event.Raw, &frame) == nil && frame.Echo.Response.ID == "large-request" {
					response = frame.Echo.Response.Response
				}
			}
			message, _ := response["message"].(string)
			if len(response) != 2 || response["behavior"] != "deny" || !strings.Contains(message, "limit") {
				t.Fatalf("control response: %v", response)
			}
			line, _ := droppedEvent(t, p, "provider-event")
			if line.Type != "control_request" || line.Dropped.Bytes <= size {
				t.Fatalf("dropped marker: %+v", line)
			}
			if !strings.Contains(s.Diagnostic, "control_request") {
				t.Fatalf("diagnostic: %q", s.Diagnostic)
			}
			usableAfter(t, p)
		})
	}
}

func TestClaudeLargeUnreadableLineIsDropped(t *testing.T) {
	p := start(t, testHost(t, nil), "normal")
	bound(t, p)
	turn(t, p, "large", fmt.Sprintf("large:garbage:%d", 2<<20))
	s := settle(t, p)
	line, _ := droppedEvent(t, p, "provider-event")
	if line.Type != "" || line.Dropped.Bytes != 2<<20 || !strings.Contains(s.Diagnostic, "dropped provider output line") {
		t.Fatalf("dropped marker: %+v diagnostic %q", line, s.Diagnostic)
	}
	usableAfter(t, p)
}

// largeFrameFixture writes one oversize frame on its own, for a
// "fixture-large" request, without any other frame around it.
func largeFrameFixture(encoder *json.Encoder, request map[string]any) {
	large := strings.Repeat("A", 2<<20)
	result := func() map[string]any {
		return map[string]any{"type": "result", "subtype": "success", "session_id": "session", "result": large}
	}
	var frame map[string]any
	switch request["kind"] {
	case "message-start", "subagent-message-start":
		frame = map[string]any{"type": "stream_event", "session_id": "session", "parent_tool_use_id": nil, "event": map[string]any{"type": "message_start", "message": map[string]any{"id": "large-model-message", "content": large}}}
		if request["kind"] == "subagent-message-start" {
			frame["parent_tool_use_id"] = "tool"
		}
	case "control":
		frame = map[string]any{"type": "control_request", "request_id": "unsent", "request": map[string]any{"subtype": "can_use_tool", "tool_name": "Write", "input": map[string]any{"content": large}}}
	case "number-session":
		frame = result()
		frame["session_id"] = 7
	case "long-session":
		frame = result()
		frame["session_id"] = strings.Repeat("s", 4096)
	case "object-request-id":
		frame = map[string]any{"type": "control_cancel_request", "request_id": map[string]any{"id": "x"}, "detail": large}
	case "deep-result":
		frame = result()
		frame["tool_use_result"] = json.RawMessage(strings.Repeat("[", 2000) + strings.Repeat("]", 2000))
	case "long-number-result":
		frame = result()
		frame["duration"] = json.RawMessage(strings.Repeat("7", 4096))
	case "wide-result":
		frame = result()
		frame["subtype"] = strings.Repeat("w", 300)
		frame["is_error"] = true
	default:
		panic(request["kind"])
	}
	if err := encoder.Encode(frame); err != nil {
		panic(err)
	}
}

func largeFrame(t *testing.T, p *Handle, kind string) {
	t.Helper()
	fixtureFrame(t, p, map[string]any{"type": "fixture-large", "kind": kind})
}

// held opens a turn the fixture leaves running.
func held(t *testing.T, p *Handle) {
	t.Helper()
	bound(t, p)
	turn(t, p, "held", "hold")
}

func TestClaudeLargeMessageStartReleasesJoins(t *testing.T) {
	p := start(t, testHost(t, nil), "normal")
	held(t, p)
	observeUntil(t, p, func(Snapshot) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.turnOpen
	})
	if _, err := p.UserInput(context.Background(), authority(p), "join", "joined input"); err != nil {
		t.Fatal(err)
	}
	largeFrame(t, p, "subagent-message-start")
	observeUntil(t, p, func(Snapshot) bool { return len(eventsOf(p, "output")) == 1 })
	if hasEvent(p, "joined-inputs-consumed") {
		t.Fatal("a subagent message start released the join")
	}
	largeFrame(t, p, "message-start")
	observeUntil(t, p, func(Snapshot) bool { return hasEvent(p, "joined-inputs-consumed") })
}

func TestClaudeLargeUnsentDenyStopsExplicitly(t *testing.T) {
	var abandoned atomic.Bool
	p := start(t, testHost(t, func(tx *Transactions, _ *Limits) {
		tx.Current = func(context.Context, Binding) error {
			if abandoned.Load() {
				return errors.New("fixture ownership refused")
			}
			return nil
		}
	}), "normal")
	bound(t, p)
	abandoned.Store(true)
	largeFrame(t, p, "control")
	s := observeUntil(t, p, func(s Snapshot) bool { return s.State == "exited" })
	if !strings.Contains(s.Failure, "fixture ownership refused") || len(s.Pending) != 0 {
		t.Fatalf("unsent deny: %q %+v", s.Failure, s.Pending)
	}
}

func TestClaudeLargeUnreadableIdentityIsMalformed(t *testing.T) {
	for _, kind := range []string{"number-session", "long-session", "object-request-id"} {
		t.Run(kind, func(t *testing.T) {
			p := start(t, testHost(t, nil), "normal")
			held(t, p)
			before := len(eventsOf(p, "turn-result"))
			largeFrame(t, p, kind)
			s := observeUntil(t, p, func(s Snapshot) bool { return s.State == "exited" })
			if !strings.Contains(s.Failure, "malformed Claude frame") || len(eventsOf(p, "turn-result")) != before {
				t.Fatalf("unreadable identity: %q", s.Failure)
			}
		})
	}
}

func TestClaudeLargeSkippedValuesKeepTheResult(t *testing.T) {
	for _, kind := range []string{"deep-result", "long-number-result"} {
		t.Run(kind, func(t *testing.T) {
			p := start(t, testHost(t, nil), "normal")
			held(t, p)
			largeFrame(t, p, kind)
			settle(t, p)
			line, _ := droppedEvent(t, p, "turn-result")
			if line.Type != "result" || line.Subtype != "success" {
				t.Fatalf("dropped marker: %+v", line)
			}
		})
	}
}

func TestClaudeLargeMarkerStaysUnderSmallLimit(t *testing.T) {
	const limit = 256
	p := start(t, testHost(t, func(_ *Transactions, l *Limits) { l.FrameBytes = limit }), "normal")
	held(t, p)
	largeFrame(t, p, "wide-result")
	settle(t, p)
	line, raw := droppedEvent(t, p, "turn-result")
	if line.IsError == nil || !*line.IsError {
		t.Fatalf("reduced marker lost its error state: %s", raw)
	}
	for _, event := range events(p) {
		if len(event.Raw) >= limit {
			t.Fatalf("%s event retained %d bytes under a %d byte limit", event.Kind, len(event.Raw), limit)
		}
	}
}
