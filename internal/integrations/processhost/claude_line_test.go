package processhost

import (
	"bufio"
	"errors"
	"io"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func linesOf(input io.Reader, limit int) *claudeLines {
	return &claudeLines{reader: bufio.NewReaderSize(input, 16), limit: limit}
}

func TestClaudeLinesBoundaryAndFraming(t *testing.T) {
	const limit = 64
	fits := `"` + strings.Repeat("a", limit-3) + `"`
	over := `"` + strings.Repeat("b", limit-2) + `"`
	lines := linesOf(strings.NewReader(fits+"\n"+over+"\n\nnext\n"+over+"\ntail"), limit)
	want := []struct {
		line    string
		dropped int
	}{{line: fits}, {dropped: limit}, {line: ""}, {line: "next"}, {dropped: limit}, {line: "tail"}}
	for i, expected := range want {
		line, dropped, err := lines.next()
		if err != nil {
			t.Fatal(i, err)
		}
		if expected.dropped != 0 {
			if dropped == nil || dropped.size != expected.dropped || dropped.fields != nil {
				t.Fatalf("line %d: %q %+v", i, line, dropped)
			}
		} else if dropped != nil || string(line) != expected.line {
			t.Fatalf("line %d: %q %+v", i, line, dropped)
		}
	}
	if _, _, err := lines.next(); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	// An unterminated oversize line is still reported before EOF.
	lines = linesOf(strings.NewReader(over), limit)
	if _, dropped, err := lines.next(); err != nil || dropped == nil || dropped.size != limit {
		t.Fatal(dropped, err)
	}
	if _, _, err := lines.next(); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestClaudeLinesReadFailure(t *testing.T) {
	broken := errors.New("broken stream")
	for _, head := range []string{"{", `{"type":"` + strings.Repeat("a", 200)} {
		lines := linesOf(io.MultiReader(strings.NewReader(head), failingReader{broken}), 64)
		if line, dropped, err := lines.next(); !errors.Is(err, broken) || line != nil || dropped != nil {
			t.Fatal(string(line), dropped, err)
		}
	}
}

func TestClaudeDroppedLineKeepsOnlySmallFields(t *testing.T) {
	large := strings.Repeat("a", 4096)
	for _, tc := range []struct {
		name, line string
		want       map[string]any
	}{
		{"fields after the large value", `{"message":{"type":"nested","content":["` + large + `",{"session_id":"nested"},-1.5e3,null,true,{},[]]},"request_id":"r1","session_id":"s","is_error":true,"parent_tool_use_id":null,"type":"user"}`,
			map[string]any{"type": "user", "session_id": "s", "request_id": "r1", "is_error": true}},
		{"request and response members", " {\"request\" : {\"input\":{\"tool_name\":\"nested\",\"content\":\"\\\"" + large + "\\\\\"},\"subtype\":\"can_use_tool\",\"tool_name\":\"Write\"},\"response\":{\"subtype\":\"success\",\"request_id\":\"i\"},\"type\":\"control_request\"}\r",
			map[string]any{"type": "control_request", "request": map[string]any{"subtype": "can_use_tool", "tool_name": "Write"}, "response": map[string]any{"subtype": "success", "request_id": "i"}}},
		{"oversize and mistyped fields", `{"type":"result","subtype":"` + large + `","session_id":7,"is_error":"yes","request.tool_name":"dotted","` + large + `":"key"}`,
			map[string]any{"type": "result"}},
		{"unterminated string", `{"type":"user","message":"` + large, nil},
		{"unclosed object", `{"type":"user","message":"` + large + `"`, nil},
		{"trailing data", `{"type":"user","message":"` + large + `"} {}`, nil},
		{"bad escape", `{"type":"user","message":"\q` + large + `"}`, nil},
		{"bad literal", `{"type":"user","count":1x,"message":"` + large + `"}`, nil},
		{"not an object", `["` + large + `"]`, nil},
		{"too deep", `{"a":` + strings.Repeat("[", droppedDepth+8) + strings.Repeat("]", droppedDepth+8) + `}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := linesOf(strings.NewReader(tc.line+"\nnext\n"), 64)
			_, dropped, err := lines.next()
			if err != nil || dropped == nil || dropped.size != len(tc.line) {
				t.Fatalf("%+v %v", dropped, err)
			}
			if !reflect.DeepEqual(dropped.fields, tc.want) {
				t.Fatalf("fields = %v, want %v", dropped.fields, tc.want)
			}
			if line, _, err := lines.next(); err != nil || string(line) != "next" {
				t.Fatalf("framing lost: %q %v", line, err)
			}
		})
	}
}

// repeatReader produces n copies of one byte without holding them.
type repeatReader struct{ n int }

func (r *repeatReader) Read(b []byte) (int, error) {
	if r.n == 0 {
		return 0, io.EOF
	}
	n := min(len(b), r.n)
	for i := range b[:n] {
		b[i] = 'a'
	}
	r.n -= n
	return n, nil
}

func TestClaudeLinesMemoryIsBoundedByTheLimitNotTheLine(t *testing.T) {
	limit := DefaultLimits().FrameBytes
	const size = 64 << 20
	input := io.MultiReader(strings.NewReader(`{"message":"`), &repeatReader{n: size}, strings.NewReader(`","type":"user"}`+"\n"))
	lines := &claudeLines{reader: bufio.NewReaderSize(input, 4096), limit: limit}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, dropped, err := lines.next()
	runtime.ReadMemStats(&after)
	if err != nil || dropped == nil || dropped.size <= size || dropped.text("type") != "user" {
		t.Fatalf("%+v %v", dropped, err)
	}
	// TotalAlloc counts every allocation, including each growth of the line
	// buffer, so it also bounds what was live at once.
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > uint64(16*limit) {
		t.Fatalf("reading a %d byte line allocated %d bytes", dropped.size, allocated)
	}
	if cap(lines.line) > 2*limit {
		t.Fatalf("retained line buffer = %d", cap(lines.line))
	}
}
