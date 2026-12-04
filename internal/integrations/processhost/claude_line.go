package processhost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// A Claude stdout line of FrameBytes or more is read to its newline without
// being retained. What remains of it is a marker: the few small fields the
// stream protocol needs, plus why and how much was dropped. The marker is a
// frame of the same shape, so it takes the same branches as the line would.
const (
	droppedLineReason = "frame-limit"
	// droppedFieldBytes bounds one retained field as encoded on the wire.
	droppedFieldBytes = 1024
	// droppedDepth bounds the nesting followed while looking for fields.
	droppedDepth = 1000
)

// claudeLines splits provider stdout into lines in bounded memory.
type claudeLines struct {
	reader *bufio.Reader
	limit  int
	line   []byte
}

// droppedLine replaces a line of limit bytes or more. Fields is empty when the
// line was not one readable JSON object.
type droppedLine struct {
	size   int
	fields map[string]any
}

func (d droppedLine) text(path string) string {
	object, key := d.fields, path
	if parent, child, nested := strings.Cut(path, "."); nested {
		object, _ = d.fields[parent].(map[string]any)
		key = child
	}
	value, _ := object[key].(string)
	return value
}

func (d droppedLine) marker(limit int) ([]byte, error) {
	marker := map[string]any{"projmux_dropped": map[string]any{"reason": droppedLineReason, "bytes": d.size, "limit": limit}}
	for key, value := range d.fields {
		marker[key] = value
	}
	return json.Marshal(marker)
}

// next returns the next line without its newline, or the replacement of a line
// that does not fit. The returned line is valid until the following call. An
// unterminated last line is returned before io.EOF.
func (r *claudeLines) next() ([]byte, *droppedLine, error) {
	r.line = r.line[:0]
	for {
		part, err := r.reader.ReadSlice('\n')
		ended := len(part) > 0 && part[len(part)-1] == '\n'
		if ended {
			part = part[:len(part)-1]
		}
		r.line = append(r.line, part...)
		more := errors.Is(err, bufio.ErrBufferFull)
		if err != nil && !more && !errors.Is(err, io.EOF) {
			return nil, nil, err
		}
		if len(r.line) >= r.limit {
			dropped, err := r.drop(ended || errors.Is(err, io.EOF))
			return nil, dropped, err
		}
		switch {
		case ended:
			return r.line, nil, nil
		case more:
		case len(r.line) > 0:
			return r.line, nil, nil
		default:
			return nil, nil, io.EOF
		}
	}
}

// drop reads the rest of an oversize line, keeping only its small fields.
func (r *claudeLines) drop(complete bool) (*droppedLine, error) {
	source := &lineSource{reader: r.reader, chunk: r.line, size: len(r.line), end: complete}
	fields, ok := skimFrame(source)
	for {
		source.chunk = nil
		if _, more := source.peek(); !more {
			break
		}
	}
	if source.err != nil {
		return nil, source.err
	}
	if !ok {
		fields = nil
	}
	return &droppedLine{size: source.size, fields: fields}, nil
}

// lineSource yields the bytes of one line, chunk by chunk, and counts them.
type lineSource struct {
	reader *bufio.Reader
	chunk  []byte
	size   int
	end    bool
	err    error
}

func (s *lineSource) peek() (byte, bool) {
	for len(s.chunk) == 0 {
		if s.end {
			return 0, false
		}
		part, err := s.reader.ReadSlice('\n')
		if len(part) > 0 && part[len(part)-1] == '\n' {
			part, s.end = part[:len(part)-1], true
		} else if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			s.end = true
			if !errors.Is(err, io.EOF) {
				s.err = err
			}
		}
		s.size += len(part)
		s.chunk = part
	}
	return s.chunk[0], true
}

func (s *lineSource) take() (byte, bool) {
	c, ok := s.peek()
	if ok {
		s.chunk = s.chunk[1:]
	}
	return c, ok
}

// token returns the next byte that is not JSON whitespace.
func (s *lineSource) token() (byte, bool) {
	for {
		c, ok := s.peek()
		if !ok || c != ' ' && c != '\t' && c != '\r' {
			return c, ok
		}
		s.chunk = s.chunk[1:]
	}
}

func (s *lineSource) expect(want byte) bool {
	c, ok := s.token()
	if ok && c == want {
		s.chunk = s.chunk[1:]
		return true
	}
	return false
}

// skimFrame walks one JSON object and returns only the fields the Claude
// stream protocol reads: never a message, a result text or a tool input.
func skimFrame(s *lineSource) (map[string]any, bool) {
	fields := make(map[string]any)
	if c, ok := s.token(); !ok || c != '{' || !skimValue(s, fields, "", 0) {
		return nil, false
	}
	_, trailing := s.token()
	return fields, !trailing
}

// skimPaths names the retained fields and the JSON kind each must have.
var skimPaths = map[string]string{
	"type": "string", "subtype": "string", "session_id": "string", "request_id": "string",
	"status": "string", "is_error": "bool", "parent_tool_use_id": "string",
	"request.subtype": "string", "request.tool_name": "string",
	"response.subtype": "string", "response.request_id": "string",
}

func skimValue(s *lineSource, fields map[string]any, path string, depth int) bool {
	c, ok := s.token()
	if !ok || depth > droppedDepth {
		return false
	}
	switch c {
	case '{':
		s.chunk = s.chunk[1:]
		if s.expect('}') {
			return true
		}
		for {
			if c, ok := s.token(); !ok || c != '"' {
				return false
			}
			raw, ok := skimString(s, true)
			if !ok || !s.expect(':') {
				return false
			}
			if !skimValue(s, fields, skimPath(path, depth, raw), depth+1) {
				return false
			}
			if !s.expect(',') {
				return s.expect('}')
			}
		}
	case '[':
		s.chunk = s.chunk[1:]
		if s.expect(']') {
			return true
		}
		for {
			if !skimValue(s, fields, "-", depth+1) {
				return false
			}
			if !s.expect(',') {
				return s.expect(']')
			}
		}
	case '"':
		wanted := skimPaths[path] == "string"
		raw, ok := skimString(s, wanted)
		var value string
		if ok && wanted && raw != nil && json.Unmarshal(raw, &value) == nil {
			skimKeep(fields, path, value)
		}
		return ok
	default:
		var literal []byte
		for {
			c, ok := s.peek()
			if !ok || !strings.ContainsRune("+-.0123456789Eaeflnrstu", rune(c)) {
				break
			}
			s.chunk = s.chunk[1:]
			if len(literal) == droppedFieldBytes {
				return false
			}
			literal = append(literal, c)
		}
		if !json.Valid(literal) {
			return false
		}
		if value := string(literal); skimPaths[path] == "bool" && (value == "true" || value == "false") {
			skimKeep(fields, path, value == "true")
		}
		return true
	}
}

// skimPath names a member by the two levels skimPaths uses; "-" is never kept.
func skimPath(parent string, depth int, raw []byte) string {
	var key string
	if raw == nil || json.Unmarshal(raw, &key) != nil || strings.Contains(key, ".") {
		return "-"
	}
	switch {
	case depth == 0:
		return key
	case depth == 1 && (parent == "request" || parent == "response"):
		return parent + "." + key
	}
	return "-"
}

func skimKeep(fields map[string]any, path string, value any) {
	parent, child, nested := strings.Cut(path, ".")
	if !nested {
		fields[path] = value
		return
	}
	object, ok := fields[parent].(map[string]any)
	if !ok {
		object = make(map[string]any)
		fields[parent] = object
	}
	object[child] = value
}

// skimString consumes one string. It returns the encoded string only when keep
// is set and it fits droppedFieldBytes.
func skimString(s *lineSource, keep bool) ([]byte, bool) {
	var raw []byte
	add := func(c byte) {
		if !keep {
			return
		}
		if len(raw) == droppedFieldBytes {
			keep, raw = false, nil
			return
		}
		raw = append(raw, c)
	}
	quote, ok := s.take()
	if !ok || quote != '"' {
		return nil, false
	}
	add(quote)
	for {
		if !keep {
			// Most of an oversize line is one long string: pass its plain bytes.
			plain := 0
			for plain < len(s.chunk) && s.chunk[plain] >= 0x20 && s.chunk[plain] != '"' && s.chunk[plain] != '\\' {
				plain++
			}
			s.chunk = s.chunk[plain:]
		}
		c, ok := s.take()
		if !ok || c < 0x20 {
			return nil, false
		}
		add(c)
		switch c {
		case '"':
			return raw, true
		case '\\':
			escaped, ok := s.take()
			if !ok || !strings.ContainsRune(`"\/bfnrtu`, rune(escaped)) {
				return nil, false
			}
			add(escaped)
			if escaped != 'u' {
				continue
			}
			for range 4 {
				hex, ok := s.take()
				if !ok || !strings.ContainsRune("0123456789abcdefABCDEF", rune(hex)) {
					return nil, false
				}
				add(hex)
			}
		}
	}
}

// consumeDropped handles a line of FrameBytes or more. Its size alone never
// stops the provider: the marker takes the branch of the frame it replaces.
func (p *Handle) consumeDropped(line droppedLine) error {
	limit := p.host.limits.FrameBytes
	marker, err := line.marker(limit)
	if err != nil {
		return err
	}
	kind := line.text("type")
	p.mu.Lock()
	p.appendDiagnosticLocked(fmt.Appendf(nil, "\nprojmux: dropped provider output line over the %d byte frame limit: type=%.64q bytes=%d\n", limit, kind, line.size))
	switch kind {
	case "":
		defer p.mu.Unlock()
		if p.state == "starting" || p.state == "ready" {
			p.emitLocked("provider-event", marker, nil)
		}
		return nil
	case "control_request":
		defer p.mu.Unlock()
		return p.denyDroppedLocked(line, marker)
	}
	p.mu.Unlock()
	return p.consume(marker)
}

// denyDroppedLocked answers a permission request whose tool input was dropped.
// An allow answer returns the stored input to Claude as the input to run, so a
// request without its whole input is never offered and can only be denied.
func (p *Handle) denyDroppedLocked(line droppedLine, marker []byte) error {
	// The first user frame is written outside mu; no other writer may overlap.
	for p.firstInputWriting {
		if p.changed == nil {
			p.changed = make(chan struct{})
		}
		changed := p.changed
		p.mu.Unlock()
		<-changed
		p.mu.Lock()
	}
	if p.state != "starting" && p.state != "ready" {
		return nil
	}
	if session := line.text("session_id"); session != "" && p.session != "" && session != p.session {
		return errors.New("provider session changed")
	}
	id := line.text("request_id")
	if p.session == "" || id == "" {
		return errors.New("unbound control request")
	}
	if line.text("request.subtype") != "can_use_tool" || line.text("request.tool_name") == "" {
		return errors.New("unsupported control request")
	}
	p.providerTurnFrameLocked()
	if p.usedRequests[id] {
		return nil
	}
	if len(p.usedRequests) >= p.host.limits.Events {
		return errors.New("control request capacity exceeded")
	}
	p.usedRequests[id] = true
	p.emitLocked("provider-event", marker, nil)
	message := fmt.Sprintf("projmux denied this tool call: its request was %d bytes, over the host's %d byte frame limit, so it could not be shown or approved. Send a smaller input.", line.size, p.host.limits.FrameBytes)
	response := map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": id, "response": map[string]any{"behavior": "deny", "message": message}}}
	err := p.admitOwnershipLocked(context.Background(), p.launch.Binding)
	if err == nil {
		// A failed write already moved the lifetime to stopping.
		err = p.writeLocked(context.Background(), response)
	}
	if err != nil {
		p.appendDiagnosticLocked(fmt.Appendf(nil, "\nprojmux: dropped control_request was not answered: %v\n", err))
	}
	return nil
}
