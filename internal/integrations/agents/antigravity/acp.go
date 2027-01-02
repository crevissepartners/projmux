package antigravity

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
)

// ACP runs over the process owner's deadline-bound, duplex stream. Run is
// the sole reader; callbacks run in wire order and must not wait for a Call.
// A pending permission can be answered later, without blocking turn updates.
type ACP struct {
	// StrayReplies skips a response with a string ID, which is never one of
	// this client's. Grok sends one when it reloads its skills. Set it before Run.
	StrayReplies bool

	stream      io.ReadWriteCloser
	limit       int
	write       sync.Mutex
	mu          sync.Mutex
	next        uint64
	loadRequest uint64
	loadSession string
	pending     map[uint64]func(acpFrame) error
	done        chan struct{}
}

type acpFrame struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError keeps the provider code but not potentially sensitive diagnostics.
type RPCError struct {
	Code int `json:"code"`
}

func (e *RPCError) Error() string { return fmt.Sprintf("agy ACP error %d", e.Code) }

var errProtocol = errors.New("invalid agy ACP frame")

func NewACP(stream io.ReadWriteCloser, limit int) *ACP {
	return &ACP{stream: stream, limit: limit, pending: make(map[uint64]func(acpFrame) error), done: make(chan struct{})}
}

// Done closes on stream loss, including a failed write. It is not child exit evidence.
func (c *ACP) Done() <-chan struct{} { return c.done }

func (c *ACP) markDone() {
	c.mu.Lock()
	select {
	case <-c.done:
		c.mu.Unlock()
		return
	default:
		close(c.done)
	}
	c.mu.Unlock()
}

type ACPEvent struct {
	Method     string
	ID, Params json.RawMessage
}

// Run marks the connection done on return but leaves stream cleanup to
// the owner. Closing an owned stream also stops the supervised child, so
// the owner needs time to distinguish stdout EOF from actual process exit.
// A failed write still closes immediately to unblock a stalled reader.
func (c *ACP) Run(onEvent func(ACPEvent) error) error {
	defer c.markDone()
	reader := bufio.NewReaderSize(c.stream, min(4096, c.limit))
	for {
		line, err := c.readLine(reader)
		if err != nil {
			return err
		}
		if len(line) > c.limit {
			// Large inline history belongs only to the load, never a live event.
			if !isReplayImage(line, c.replaying(), c.limit) {
				return errProtocol
			}
			continue
		}
		var f acpFrame
		if json.Unmarshal(line, &f) != nil || f.Version != "2.0" {
			return errProtocol
		}
		if f.Method != "" {
			if f.Error != nil || f.Result != nil || (f.ID != nil && !validRPCID(f.ID)) {
				return errProtocol
			}
			if err := onEvent(ACPEvent{f.Method, f.ID, f.Params}); err != nil {
				return err
			}
			continue
		}
		if c.StrayReplies && len(f.ID) > 0 && f.ID[0] == '"' {
			continue
		}
		id, err := strconv.ParseUint(string(f.ID), 10, 64)
		if err != nil || (f.Error == nil) == (f.Result == nil) {
			return errProtocol
		}
		c.mu.Lock()
		complete := c.pending[id]
		c.forgetLocked(id)
		c.mu.Unlock()
		if complete != nil {
			if err := complete(f); err != nil {
				return err
			}
		} // A cancelled caller can leave a late reply.
	}
}

func (c *ACP) forgetLocked(id uint64) {
	delete(c.pending, id)
	if id == c.loadRequest {
		c.loadRequest, c.loadSession = 0, ""
	}
}

func validRPCID(id json.RawMessage) bool {
	if len(id) == 0 || !json.Valid(id) {
		return false
	}
	if id[0] == '"' {
		return true
	}
	_, err := strconv.ParseInt(string(id), 10, 64)
	return err == nil
}

func (c *ACP) send(ctx context.Context, v any) error {
	return c.sendBounded(ctx, v, c.limit)
}

func (c *ACP) sendBounded(ctx context.Context, v any, limit int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(v)
	if err != nil || len(data)+1 > limit {
		return errProtocol
	}
	c.write.Lock()
	defer c.write.Unlock()
	select {
	case <-c.done:
		return io.ErrClosedPipe
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Image frames use progress deadlines even below the text frame
	// limit. The same lock still serializes the entire JSON line.
	write := c.stream.Write
	if media, ok := c.stream.(interface{ WriteImage([]byte) (int, error) }); ok && limit > c.limit {
		write = media.WriteImage
	}
	n, err := write(append(data, '\n'))
	if err == nil && n != len(data)+1 {
		err = io.ErrShortWrite
	}
	if err != nil {
		c.markDone()
		_ = c.stream.Close()
	}
	return err
}

// begin registers the reply before the bounded write. Run calls complete
// synchronously in wire order, outside the client lock.
func (c *ACP) begin(ctx context.Context, method string, params any, allowance int, complete func(acpFrame) error) (func(), error) {
	c.mu.Lock()
	c.next++
	id := c.next
	if method == "session/load" {
		m, _ := params.(map[string]any)
		session, _ := m["sessionId"].(string)
		if c.loadSession != "" || session == "" {
			c.mu.Unlock()
			return nil, errProtocol
		}
		c.loadRequest, c.loadSession = id, session
	}
	c.pending[id] = complete
	c.mu.Unlock()
	forget := func() { c.mu.Lock(); c.forgetLocked(id); c.mu.Unlock() }
	// Encode in a single pass: a large image must not be marshaled once
	// for the payload and again as raw JSON for the envelope.
	frame := struct {
		Version string `json:"jsonrpc"`
		ID      uint64 `json:"id"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
	}{"2.0", id, method, params}
	if err := c.sendBounded(ctx, frame, c.limit+allowance); err != nil {
		forget()
		return nil, err
	}
	return forget, nil
}

// Prompt acknowledges only the write. The result follows the last update
// on the reader goroutine. On transport loss Done replaces outstanding replies.
func (c *ACP) Prompt(ctx context.Context, session Session, text string, images [][]byte, complete func(json.RawMessage, *RPCError) error) error {
	if len(images) > 0 && !session.Server.Capabilities.Prompt.Image {
		return ErrImagesUnsupported
	}
	blocks, allowance, err := imageBlocks(images)
	if err != nil {
		return err
	}
	prompt := []any{map[string]string{"type": "text", "text": text}}
	for _, block := range blocks {
		prompt = append(prompt, block)
	}
	params := map[string]any{"sessionId": session.ID, "prompt": prompt}
	_, err = c.begin(ctx, "session/prompt", params, allowance, func(f acpFrame) error { return complete(f.Result, f.Error) })
	return err
}

func (c *ACP) Call(ctx context.Context, method string, params, out any) error {
	return c.call(ctx, method, params, out, func() {})
}

// call runs replied on the reader, before any frame after the reply.
func (c *ACP) call(ctx context.Context, method string, params, out any, replied func()) error {
	ch := make(chan acpFrame, 1)
	forget, err := c.begin(ctx, method, params, 0, func(f acpFrame) error { replied(); ch <- f; return nil })
	if err != nil {
		return err
	}
	defer forget()
	var f acpFrame
	select {
	case f = <-ch:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		select {
		case f = <-ch:
		default:
			return io.ErrClosedPipe
		}
	}
	if f.Error != nil {
		return f.Error
	}
	if out != nil && json.Unmarshal(f.Result, out) != nil {
		return errProtocol
	}
	return nil
}

func (c *ACP) Reply(ctx context.Context, id json.RawMessage, result any) error {
	if !validRPCID(id) {
		return errProtocol
	}
	data, err := json.Marshal(result)
	if err != nil {
		return errProtocol
	}
	return c.send(ctx, acpFrame{Version: "2.0", ID: id, Result: data})
}

// Notify writes a one-way message such as session/cancel. It neither
// allocates a request ID nor waits for a server response.
func (c *ACP) Notify(ctx context.Context, method string, params any) error {
	payload, err := json.Marshal(params)
	if err != nil || method == "" {
		return errProtocol
	}
	return c.send(ctx, acpFrame{Version: "2.0", Method: method, Params: payload})
}

// RejectUnknown replies to unsupported requests without echoing provider
// content. Unknown notifications have no ID and require no response.
func (c *ACP) RejectUnknown(ctx context.Context, id json.RawMessage) error {
	if id == nil {
		return nil
	}
	if !validRPCID(id) {
		return errProtocol
	}
	return c.send(ctx, struct {
		Version string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Error   any             `json:"error"`
	}{"2.0", id, map[string]any{"code": -32601, "message": "Method not found"}})
}
