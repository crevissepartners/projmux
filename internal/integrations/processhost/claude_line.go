package processhost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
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
	// droppedLiteralBytes bounds a number or literal once its digit runs are cut.
	droppedLiteralBytes = 64
)

// claudeLines splits provider stdout into lines in bounded memory.
type claudeLines struct {
	reader *bufio.Reader
	limit  int
	line   []byte
}

// droppedLine replaces a line of limit bytes or more. Fields is empty when the
// line was not one readable JSON object. Unreadable names a field the protocol
// reads that was present but could not be retained.
type droppedLine struct {
	size       int
	fields     map[string]any
	unreadable string
	// nullStatus keeps an explicit null status, which ends a compaction where
	// an absent one says nothing.
	nullStatus bool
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

// marker is the frame the host reads in place of the line.
func (d droppedLine) marker(limit int) ([]byte, error) {
	fields := d.fields
	if d.nullStatus {
		fields = maps.Clone(fields)
		fields["status"] = nil
	}
	return d.encode(limit, fields)
}

// payload is the marker an event retains. Like any frame it stays below limit,
// giving up identifying fields before the error state of a result.
func (d droppedLine) payload(limit int) ([]byte, error) {
	var encoded []byte
	for _, keys := range [][]string{nil, {"type", "subtype", "status", "is_error"}, {"is_error"}, {}} {
		fields := d.fields
		if keys != nil {
			fields = make(map[string]any)
			for _, key := range keys {
				if value, ok := d.fields[key]; ok {
					fields[key] = value
				}
			}
		}
		var err error
		if encoded, err = d.encode(limit, fields); err != nil || len(encoded) < limit {
			return encoded, err
		}
	}
	return encoded, nil
}

func (d droppedLine) encode(limit int, fields map[string]any) ([]byte, error) {
	marker := map[string]any{"projmux_dropped": map[string]any{"reason": droppedLineReason, "bytes": d.size, "limit": limit}}
	maps.Copy(marker, fields)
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
	skim, ok := skimFrame(source)
	for {
		source.chunk = nil
		if _, more := source.peek(); !more {
			break
		}
	}
	if source.err != nil {
		return nil, source.err
	}
	dropped := &droppedLine{size: source.size}
	if ok {
		dropped.fields, dropped.unreadable = skim.result()
		dropped.nullStatus = *skim.nullStatus
	}
	return dropped, nil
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

// skimKind says what a retained path must hold.
type skimKind int

const (
	// skimControl is a string the protocol reads for identity or control. A
	// value that cannot be retained makes the frame malformed.
	skimControl skimKind = iota + 1
	// skimHint is a string whose unreadable value is ignored.
	skimHint
	skimBool
	// skimControlObject and skimHintObject are followed into their members.
	skimControlObject
	skimHintObject
)

// skimPaths names the retained fields: never a message, a result text or a
// tool input.
var skimPaths = map[string]skimKind{
	"type": skimControl, "subtype": skimControl, "session_id": skimControl, "request_id": skimControl,
	"status": skimHint, "is_error": skimBool, "parent_tool_use_id": skimHint,
	"request": skimControlObject, "request.subtype": skimControl, "request.tool_name": skimControl,
	"response": skimControlObject, "response.subtype": skimControl, "response.request_id": skimControl,
	"event": skimHintObject, "event.type": skimHint, "event.message": skimHintObject, "event.message.id": skimHint,
}

type frameSkim struct {
	fields map[string]any
	// rejected holds the paths whose present value was not retained.
	rejected map[string]bool
	// nullStatus says the last root status was an explicit null. It is the only
	// null remembered, so a line naming many null members retains nothing more.
	nullStatus *bool
}

// skimFrame walks one JSON object and keeps only the fields in skimPaths.
func skimFrame(s *lineSource) (frameSkim, bool) {
	skim := frameSkim{fields: make(map[string]any), rejected: make(map[string]bool), nullStatus: new(bool)}
	if c, ok := s.token(); !ok || c != '{' || !skim.object(s, "") {
		return skim, false
	}
	_, trailing := s.token()
	return skim, !trailing
}

func (k frameSkim) result() (map[string]any, string) {
	// An unreadable parent is not a root frame: forget the root-only event.
	if k.rejected["parent_tool_use_id"] {
		delete(k.fields, "event")
	}
	var unreadable []string
	for path := range k.rejected {
		if kind := skimPaths[path]; kind == skimControl || kind == skimControlObject {
			unreadable = append(unreadable, path)
		}
	}
	if len(unreadable) == 0 {
		return k.fields, ""
	}
	return k.fields, slices.Min(unreadable)
}

// object follows the object at path, which is the top level or a known
// container; its depth is therefore bounded by skimPaths.
func (k frameSkim) object(s *lineSource, path string) bool {
	s.chunk = s.chunk[1:]
	if s.expect('}') {
		return true
	}
	for {
		if c, ok := s.token(); !ok || c != '"' {
			return false
		}
		raw, ok := skimString(s, true)
		if !ok || !s.expect(':') || !k.member(s, skimMember(path, raw)) {
			return false
		}
		if !s.expect(',') {
			return s.expect('}')
		}
	}
}

// skimMember names a member; "-" is never retained.
func skimMember(parent string, raw []byte) string {
	var key string
	if raw == nil || parent == "-" || json.Unmarshal(raw, &key) != nil || strings.Contains(key, ".") {
		return "-"
	}
	if parent == "" {
		return key
	}
	return parent + "." + key
}

func (k frameSkim) member(s *lineSource, path string) bool {
	c, ok := s.token()
	if !ok {
		return false
	}
	kind := skimPaths[path]
	switch c {
	case '{', '[':
		if c == '{' && (kind == skimControlObject || kind == skimHintObject) {
			return k.object(s, path)
		}
		k.reject(path)
		return skipNested(s)
	case '"':
		wanted := kind == skimControl || kind == skimHint
		raw, ok := skimString(s, wanted)
		var value string
		if wanted && raw != nil && json.Unmarshal(raw, &value) == nil {
			k.keep(path, value)
		} else {
			k.reject(path)
		}
		return ok
	}
	literal, ok := skimLiteral(s)
	switch {
	case !ok:
		return false
	case literal == "null": // absent, as in a decoded frame
		if path == "status" {
			*k.nullStatus = true
		}
	case kind == skimBool && (literal == "true" || literal == "false"):
		k.keep(path, literal == "true")
	default:
		k.reject(path)
	}
	return true
}

// skimLiteral consumes a number or literal of any length. Only the first two
// digits of each run are held, which leaves its validity unchanged.
func skimLiteral(s *lineSource) (string, bool) {
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	var literal []byte
	for {
		c, ok := s.peek()
		if !ok || !strings.ContainsRune("+-.0123456789Eaeflnrstu", rune(c)) {
			break
		}
		s.chunk = s.chunk[1:]
		n := len(literal)
		if n >= 2 && digit(c) && digit(literal[n-1]) && digit(literal[n-2]) {
			continue
		}
		if n == droppedLiteralBytes {
			return "", false
		}
		literal = append(literal, c)
	}
	return string(literal), json.Valid(literal)
}

// skipNested passes an object or array nothing is retained from, at any depth
// and in constant memory. It checks its strings and that its brackets close.
func skipNested(s *lineSource) bool {
	depth := 0
	for {
		c, ok := s.peek()
		if !ok {
			return false
		}
		if c == '"' {
			if _, ok := skimString(s, false); !ok {
				return false
			}
			continue
		}
		s.chunk = s.chunk[1:]
		switch c {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return true
			}
		}
	}
}

func (k frameSkim) reject(path string) {
	if _, known := skimPaths[path]; !known {
		return
	}
	k.rejected[path] = true
	*k.nullStatus = *k.nullStatus && path != "status"
	k.put(path, nil)
}

func (k frameSkim) keep(path string, value any) {
	delete(k.rejected, path)
	*k.nullStatus = *k.nullStatus && path != "status"
	k.put(path, value)
}

// put sets or, for a nil value, removes the field at path.
func (k frameSkim) put(path string, value any) {
	object := k.fields
	for {
		parent, rest, nested := strings.Cut(path, ".")
		if !nested {
			break
		}
		child, ok := object[parent].(map[string]any)
		if !ok {
			if value == nil {
				return
			}
			child = make(map[string]any)
			object[parent] = child
		}
		object, path = child, rest
	}
	if value == nil {
		delete(object, path)
		return
	}
	object[path] = value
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
	payload, err := line.payload(limit)
	if err != nil {
		return err
	}
	kind := line.text("type")
	p.mu.Lock()
	p.appendDiagnosticLocked(fmt.Appendf(nil, "\nprojmux: dropped provider output line over the %d byte frame limit: type=%.64q bytes=%d\n", limit, kind, line.size))
	switch {
	case line.unreadable != "":
		p.mu.Unlock()
		return fmt.Errorf("malformed Claude frame: unreadable %s", line.unreadable)
	case kind == "":
		defer p.mu.Unlock()
		p.idle.lineUnknown = true
		// It could have been the init, so the output was not seen whole.
		p.outputIncomplete = true
		if p.state == "starting" || p.state == "ready" {
			p.emitLocked("provider-event", payload, nil)
		}
		return nil
	case kind == "control_request":
		defer p.mu.Unlock()
		return p.denyDroppedLocked(line, payload)
	}
	p.mu.Unlock()
	return p.consumeFrame(marker, payload)
}

// denyDroppedLocked answers a permission request whose tool input was dropped.
// An allow answer returns the stored input to Claude as the input to run, so a
// request without its whole input is never offered and can only be denied. A
// deny that cannot be sent would leave Claude waiting on a request nobody can
// answer, so it stops the provider; nothing is retried.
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
	if err := p.admitOwnershipLocked(context.Background(), p.launch.Binding); err != nil {
		return fmt.Errorf("oversize control request not denied: %w", err)
	}
	if err := p.writeLocked(context.Background(), response); err != nil {
		p.appendDiagnosticLocked(fmt.Appendf(nil, "\nprojmux: dropped control_request was not answered: %v\n", err))
		// A failed or uncertain write already moved the lifetime to stopping.
		if p.state == "starting" || p.state == "ready" {
			return fmt.Errorf("oversize control request not denied: %w", err)
		}
	}
	return nil
}
