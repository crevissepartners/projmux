package processhost

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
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
