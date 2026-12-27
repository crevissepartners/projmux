package codexappserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// clientName is the initialize clientInfo.name. The app server echoes it as
	// the product token of its userAgent, so it is also the attach-version prefix
	// strictEvidenceVersion accepts.
	clientName = "projmux"

	maxFrameBytes       = 1 << 20
	frameReaderBytes    = 4096
	notificationBacklog = 64
	writeCancelSettle   = 5 * time.Millisecond
)

var (
	ErrUnsupported = errors.New("codex app-server method unsupported")
	ErrProtocol    = errors.New("codex app-server protocol error")
	// ErrPayloadTooLarge marks one answer this process could not hold. It is
	// deliberately not ErrProtocol: the peer spoke correctly and the
	// connection is still framed, so exactly the requests that were waiting
	// end and everything else on the connection keeps running.
	ErrPayloadTooLarge = errors.New("codex app-server payload too large")
	ErrDisconnected    = errors.New("codex app-server disconnected")
	// ErrThreadNotDurable is the content-free classification of a stored
	// thread/resume refusal whose exact thread has no durable rollout yet.
	ErrThreadNotDurable = errors.New("codex app-server thread is not durably resumable")
	// ErrThreadAbsent is the content-free classification of an exact thread
	// identity the endpoint reports as absent.
	ErrThreadAbsent = errors.New("codex app-server thread is absent")
	// ErrEndpointChanged marks a route whose exact endpoint proof changed while
	// the payload-free readiness barrier was in progress.
	ErrEndpointChanged = errors.New("codex app-server endpoint changed")

	// ErrResponseAlreadySent marks a second attempt to answer one inbound
	// server request on the same connection. The response authority is
	// connection-scoped and is consumed by the first attempt, so the duplicate
	// is refused before any byte reaches the wire.
	ErrResponseAlreadySent = errors.New("codex app-server server request already answered")

	// ErrExperimentalRequired marks a request field that upstream accepts only
	// on a connection whose initialize negotiated the experimental API
	// capability. It always wraps ErrUnsupported so existing capability
	// classification keeps working.
	ErrExperimentalRequired = errors.New("codex app-server experimental API capability not negotiated")
)

type responseError struct {
	code int
	kind error
}

func (e *responseError) Error() string {
	switch {
	case errors.Is(e.kind, ErrUnsupported):
		return fmt.Sprintf("codex app-server response refused: unsupported (code %d)", e.code)
	case errors.Is(e.kind, ErrThreadNotDurable):
		return fmt.Sprintf("codex app-server response refused: thread-not-durable (code %d)", e.code)
	case errors.Is(e.kind, ErrThreadAbsent):
		return fmt.Sprintf("codex app-server response refused: thread-absent (code %d)", e.code)
	default:
		return fmt.Sprintf("codex app-server response refused: protocol-error (code %d)", e.code)
	}
}

func (e *responseError) Unwrap() error {
	if e.kind == ErrUnsupported {
		return ErrUnsupported
	}
	return ErrProtocol
}

func (e *responseError) Is(target error) bool {
	return target == e.Unwrap() || target == e.kind
}

// IsResponseError reports a well-formed JSON-RPC refusal from the server.
// It preserves existing error classifications while distinguishing a refused
// operation from a broken transport or malformed protocol message.
func IsResponseError(err error) bool {
	var response *responseError
	return errors.As(err, &response)
}

type readWriteCloser interface {
	io.Reader
	io.Writer
	io.Closer
}

type streamAborter interface {
	abort() error
}

// messageStream is a transport that already delimits whole messages. A stream
// that provides it is read message by message instead of scanned for
// newlines, which is what lets one over-long message be dropped without the
// reader losing its place in the byte stream.
type messageStream interface {
	readBoundedText(limit int) ([]byte, bool, error)
}

// Client is a minimal concurrent JSONL client for one initialized app-server
// connection. It owns request IDs, cancellation, response routing, and the
// bounded notification reader.
type Client struct {
	stream readWriteCloser
	peer   PeerIdentity

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan response
	// marks holds the reply mark of each pending request that asked for one.
	marks map[int64]uint64
	// reply is the marked reply the next notification will carry.
	reply   *MarkedReply
	events  chan Notification
	done    chan struct{}
	err     error
	version string
	once    sync.Once
	// sandbox and approval are what the last thread/start or thread/resume
	// answer named, in CanonicalSetting form. Guarded by mu.
	sandbox, approval string
	rollout           string // see ThreadRollout; guarded by mu

	closeOnce  sync.Once
	closeErr   error
	readerDone chan struct{}
	writers    sync.WaitGroup

	// answered is the connection-scoped response-once ledger for inbound
	// server requests. Entries are kind-tagged so the string id "1" and the
	// number id 1 stay distinct, and they are never released: at-most-once on
	// the wire outranks retrying an answer whose delivery is already unknown.
	answered map[string]struct{}
	// experimental records whether this connection's initialize negotiated the
	// upstream experimental API capability.
	experimental bool
	// oversized counts inbound messages dropped for exceeding the frame bound.
	oversized int
}

// PeerIdentity returns the kernel process-birth witness captured before the
// Unix transport was upgraded. Stdio proxy clients have no upstream peer
// witness and therefore return the zero value.
func (c *Client) PeerIdentity() PeerIdentity { return c.peer }

// NewClient starts a bounded reader over stream. The caller must Initialize
// before sending any other request.
func NewClient(stream readWriteCloser) *Client {
	return newClient(stream, notificationBacklog)
}

// NewProcessClient binds the owned process notification queue to its host's
// event limit. Other transports retain NewClient's existing 64-event bound.
func NewProcessClient(stream readWriteCloser, eventLimit int) *Client {
	if eventLimit <= 0 {
		eventLimit = notificationBacklog
	}
	return newClient(stream, eventLimit)
}

func newClient(stream readWriteCloser, eventLimit int) *Client {
	c := &Client{
		stream:   stream,
		nextID:   1,
		pending:  make(map[int64]chan response),
		marks:    make(map[int64]uint64),
		events:   make(chan Notification, eventLimit),
		done:     make(chan struct{}),
		answered: make(map[string]struct{}),

		readerDone: make(chan struct{}),
	}
	go c.readLoop()
	return c
}

// Notifications returns the bounded typed notification stream for this
// initialized connection. Params contains only the method payload bytes; a
// capability consumer must decode and immediately project them into its own
// safe domain type rather than persisting the raw payload.
func (c *Client) Notifications() <-chan Notification { return c.events }

// Initialize performs the required single initialize/initialized handshake
// without requesting the upstream experimental API capability.
func (c *Client) Initialize(ctx context.Context, version string) (string, error) {
	return c.initialize(ctx, version, false)
}

// InitializeExperimental performs the same single handshake and explicitly
// requests the upstream experimental API capability. Only a connection opened
// this way may carry experimental-only request fields such as additional
// writable workspace roots; every other connection refuses them before the
// wire instead of letting upstream reject the whole request.
func (c *Client) InitializeExperimental(ctx context.Context, version string) (string, error) {
	return c.initialize(ctx, version, true)
}

// NegotiatedVersion is the semantic version witnessed by this initialized wire.
// It is independent of PATH and daemon status probes made before the dial.
func (c *Client) NegotiatedVersion() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	match := versionPattern.FindStringSubmatch(c.version)
	if len(match) != 2 {
		return ""
	}
	return match[1]
}

// ExperimentalAPI reports whether this connection negotiated the experimental
// API capability during its initialize handshake.
func (c *Client) ExperimentalAPI() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.experimental
}

func (c *Client) initialize(ctx context.Context, version string, experimental bool) (string, error) {
	var result initializeResult
	params := initializeParams{ClientInfo: clientInfo{Name: clientName, Title: "Projmux", Version: safeVersion(version)}}
	if experimental {
		params.Capabilities = &initializeCapabilities{ExperimentalAPI: true}
	}
	err := c.Request(ctx, methodInitialize, params, &result)
	if err != nil {
		return "", err
	}
	if err := c.notify(ctx, methodInitialized, struct{}{}); err != nil {
		return "", err
	}
	negotiatedVersion := safeVersion(result.UserAgent)
	c.mu.Lock()
	c.version = negotiatedVersion
	c.experimental = experimental
	c.mu.Unlock()
	return negotiatedVersion, nil
}

// Request sends one request and waits until its matching response, local
// cancellation, disconnect, or protocol failure. Late responses to cancelled
// IDs are ignored.
func (c *Client) Request(ctx context.Context, method string, params, result any) error {
	return c.request(ctx, 0, method, params, result)
}

// request is Request, and for a nonzero mark also has the next notification
// carry the success reply. See Notification.Reply.
func (c *Client) request(ctx context.Context, mark uint64, method string, params, result any) (err error) {
	defer func() { err = withRequestFailure(method, err) }()
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return err
	}
	id := c.nextID
	c.nextID++
	wait := make(chan response, 1)
	c.pending[id] = wait
	if mark != 0 {
		c.marks[id] = mark
	}
	c.mu.Unlock()

	if err := c.writeJSONContext(ctx, wireRequest{Method: method, ID: id, Params: params}); err != nil {
		c.cancelPending(id)
		return err
	}

	select {
	case <-ctx.Done():
		c.cancelPending(id)
		return ctx.Err()
	case reply := <-wait:
		if reply.err != nil {
			return reply.err
		}
		if result == nil || len(reply.result) == 0 || string(reply.result) == "null" {
			return nil
		}
		if err := json.Unmarshal(reply.result, result); err != nil {
			return fmt.Errorf("%w: invalid response result", ErrProtocol)
		}
		return nil
	}
}

func (c *Client) abort() error {
	if aborter, ok := c.stream.(streamAborter); ok {
		return aborter.abort()
	}
	return c.stream.Close()
}

// Close terminates the connection, unblocks all pending requests, and joins
// the owned reader/writers before returning. It is safe to call concurrently.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		c.fail(ErrDisconnected)
		c.closeErr = c.stream.Close()
		<-c.readerDone
		c.writers.Wait()
	})
	return c.closeErr
}

func (c *Client) notify(ctx context.Context, method string, params any) error {
	return c.writeJSONContext(ctx, wireNotification{Method: method, Params: params})
}

func (c *Client) writeJSONContext(ctx context.Context, message any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Register under the same lock that closes admission, so Close can wait
	// for every writer without racing a new WaitGroup.Add.
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return err
	}
	c.writers.Add(1)
	c.mu.Unlock()
	writeDone := make(chan error, 1)
	go func() {
		defer c.writers.Done()
		writeDone <- c.writeJSON(message)
	}()
	select {
	case err := <-writeDone:
		return err
	case <-ctx.Done():
	}

	// A peer can finish reading just before cancellation while the writer is
	// waiting to be scheduled. Give that completed write one fixed, bounded
	// chance to settle so ordinary request cancellation keeps the connection
	// and ignores its late response.
	timer := time.NewTimer(writeCancelSettle)
	defer timer.Stop()
	select {
	case err := <-writeDone:
		if err != nil {
			return err
		}
		return ctx.Err()
	case <-timer.C:
	}

	_ = c.abort()
	c.fail(ErrDisconnected)
	// Closing the owned transport is the write-cancellation contract: it
	// unblocks the writer before this method returns, leaving no goroutine.
	<-writeDone
	return ctx.Err()
}

func (c *Client) writeJSON(message any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.mu.Lock()
	err := c.err
	c.mu.Unlock()
	if err != nil {
		return err
	}
	data, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("%w: encode request", ErrProtocol)
	}
	if len(data)+1 > maxFrameBytes {
		return fmt.Errorf("%w: request frame too large", ErrProtocol)
	}
	data = append(data, '\n')
	if _, err := c.stream.Write(data); err != nil {
		c.fail(ErrDisconnected)
		return ErrDisconnected
	}
	return nil
}

// readLoop consumes inbound frames until the connection ends.
//
// An answer larger than the frame bound ends that answer, not the connection.
// The broker multiplexes one upstream connection across every bound thread, so
// failing the connection here suspends every binding and forces a reconnect
// that re-issues the same oversized read; that is a cycle, not a recovery.
func (c *Client) readLoop() {
	defer close(c.readerDone)
	stream, framed := c.stream.(messageStream)
	reader := bufio.NewReaderSize(c.stream, frameReaderBytes)
	for {
		var (
			frame    []byte
			oversize bool
			err      error
		)
		if framed {
			frame, oversize, err = stream.readBoundedText(maxFrameBytes)
		} else {
			frame, oversize, err = readBoundedLine(reader, maxFrameBytes)
		}
		switch {
		case errors.Is(err, io.EOF):
			c.fail(ErrDisconnected)
			return
		case err != nil:
			c.fail(fmt.Errorf("%w: read frame", ErrProtocol))
			return
		case oversize:
			c.dropOversizedAnswer()
			continue
		}
		if err := c.routeFrame(frame); err != nil {
			c.fail(err)
			return
		}
	}
}

// readBoundedLine reads one newline-delimited frame, dropping a frame that
// exceeds limit instead of ending the stream. The trailing newline is always
// consumed, so a dropped frame leaves the reader on the next frame.
func readBoundedLine(reader *bufio.Reader, limit int) ([]byte, bool, error) {
	var frame []byte
	oversize := false
	for {
		chunk, err := reader.ReadSlice('\n')
		if !oversize && len(frame)+len(chunk) > limit {
			oversize = true
			frame = nil
		}
		if !oversize {
			frame = append(frame, chunk...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) && (oversize || len(frame) > 0) {
				return nil, false, io.EOF
			}
			return nil, false, err
		}
		if oversize {
			return nil, true, nil
		}
		return frame[:len(frame)-1], false, nil
	}
}

// dropOversizedAnswer ends every request that was waiting when an inbound
// message was dropped.
//
// The message was discarded before it could be parsed, so which request it
// answered is unknowable; every waiting request is therefore indeterminate.
// That is a bounded, request-scoped outcome, and the connection every other
// bound thread shares stays open.
func (c *Client) dropOversizedAnswer() {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return
	}
	c.oversized++
	pending := c.pending
	c.pending = make(map[int64]chan response)
	clear(c.marks)
	c.mu.Unlock()
	for _, wait := range pending {
		wait <- response{err: ErrPayloadTooLarge}
	}
}

// OversizedAnswers counts the inbound messages this connection dropped for
// exceeding the frame bound. It stays zero on a healthy connection and is the
// content-free witness that a drop happened without a disconnect.
func (c *Client) OversizedAnswers() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.oversized
}

func (c *Client) routeFrame(frame []byte) error {
	var envelope wireEnvelope
	if len(frame) == 0 || json.Unmarshal(frame, &envelope) != nil {
		return fmt.Errorf("%w: malformed JSON", ErrProtocol)
	}
	if envelope.Method != "" {
		if len(envelope.Result) != 0 || envelope.Error != nil {
			return fmt.Errorf("%w: invalid server message shape", ErrProtocol)
		}
		requestID, err := normalizeServerRequestID(envelope.ID)
		if err != nil {
			return err
		}
		event := Notification{
			Method: envelope.Method, Params: append(json.RawMessage(nil), envelope.Params...), RequestID: requestID,
			RawRequestID: append(json.RawMessage(nil), envelope.ID...),
		}
		c.mu.Lock()
		if c.err != nil {
			err := c.err
			c.mu.Unlock()
			return err
		}
		event.Reply = c.reply
		select {
		case c.events <- event:
			c.reply = nil
			c.mu.Unlock()
			return nil
		default:
			c.mu.Unlock()
			return fmt.Errorf("%w: notification backlog exceeded", ErrProtocol)
		}
	}
	if len(envelope.ID) == 0 || envelope.Method != "" || (len(envelope.Result) == 0) == (envelope.Error == nil) {
		return fmt.Errorf("%w: invalid message shape", ErrProtocol)
	}
	var id int64
	if err := json.Unmarshal(envelope.ID, &id); err != nil {
		return fmt.Errorf("%w: invalid response id", ErrProtocol)
	}
	c.mu.Lock()
	wait, ok := c.pending[id]
	if ok {
		delete(c.pending, id)
		if mark := c.marks[id]; mark != 0 {
			delete(c.marks, id)
			if envelope.Error == nil {
				// Only this reader enqueues, so the next notification is the
				// first one behind the reply on the wire.
				c.reply = &MarkedReply{Mark: mark, Result: append(json.RawMessage(nil), envelope.Result...)}
			}
		}
	}
	c.mu.Unlock()
	if !ok {
		return nil
	}
	if envelope.Error != nil {
		err := classifyResponseError(envelope.Error)
		wait <- response{err: err}
		return nil
	}
	wait <- response{result: append(json.RawMessage(nil), envelope.Result...)}
	return nil
}

func classifyResponseError(response *wireError) error {
	if response == nil {
		return ErrProtocol
	}
	if response.Code == -32601 {
		return &responseError{code: response.Code, kind: ErrUnsupported}
	}
	message := strings.ToLower(strings.Join(strings.Fields(response.Message), " "))
	switch {
	case strings.Contains(message, "no rollout found"):
		return &responseError{code: response.Code, kind: ErrThreadNotDurable}
	case strings.Contains(message, "thread not found"), strings.Contains(message, "thread id not found"),
		strings.Contains(message, "unknown thread"), strings.Contains(message, "could not find thread"):
		return &responseError{code: response.Code, kind: ErrThreadAbsent}
	default:
		return &responseError{code: response.Code}
	}
}

// RespondServerRequest writes one response using the exact scalar request id
// received from the server. It deliberately refuses reconstructed, object,
// array, null, fractional, and out-of-range ids before touching the wire, and
// it owns the connection-scoped response-once state: the first attempt for one
// id consumes that request's response authority, every later attempt on the
// same connection is refused with ErrResponseAlreadySent and writes zero bytes,
// and a disconnected or replaced connection refuses all of them.
func (c *Client) RespondServerRequest(ctx context.Context, rawID json.RawMessage, result any) error {
	key, err := serverRequestResponseKey(rawID)
	if err != nil {
		return err
	}
	if err := c.claimServerRequestResponse(key); err != nil {
		return err
	}
	return c.writeJSONContext(ctx, wireServerResponse{ID: append(json.RawMessage(nil), rawID...), Result: result})
}

// RefuseServerRequest writes one JSON-RPC error for a server request, under the
// same response-once rule as RespondServerRequest. It grants nothing.
func (c *Client) RefuseServerRequest(ctx context.Context, rawID json.RawMessage, message string) error {
	key, err := serverRequestResponseKey(rawID)
	if err != nil {
		return err
	}
	if err := c.claimServerRequestResponse(key); err != nil {
		return err
	}
	// -32600 is JSON-RPC's invalid request.
	return c.writeJSONContext(ctx, wireServerRefusal{ID: append(json.RawMessage(nil), rawID...), Error: wireError{Code: -32600, Message: message}})
}

// serverRequestResponseKey returns the connection-scoped response-once key for
// one raw server request id. The key keeps the wire kind so a string id and a
// numeric id that normalize to the same text remain two distinct requests.
func serverRequestResponseKey(raw json.RawMessage) (string, error) {
	normalized, err := normalizeServerRequestID(raw)
	if err != nil {
		return "", err
	}
	if normalized == "" {
		return "", fmt.Errorf("%w: missing server request id", ErrProtocol)
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return "string:" + normalized, nil
	}
	return "number:" + normalized, nil
}

func (c *Client) claimServerRequestResponse(key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	if _, done := c.answered[key]; done {
		return ErrResponseAlreadySent
	}
	c.answered[key] = struct{}{}
	return nil
}

func normalizeServerRequestID(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		text = strings.TrimSpace(text)
		if text == "" {
			return "", fmt.Errorf("%w: empty server request id", ErrProtocol)
		}
		return text, nil
	}
	var number json.Number
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&number); err != nil || strings.TrimSpace(number.String()) == "" {
		return "", fmt.Errorf("%w: invalid server request id", ErrProtocol)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("%w: server request id has trailing data", ErrProtocol)
	}
	if _, err := strconv.ParseInt(number.String(), 10, 64); err != nil {
		return "", fmt.Errorf("%w: server request id is not an int64", ErrProtocol)
	}
	return number.String(), nil
}

func (c *Client) cancelPending(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	delete(c.marks, id)
	c.mu.Unlock()
}

func (c *Client) fail(err error) {
	c.once.Do(func() {
		c.mu.Lock()
		c.err = err
		pending := c.pending
		c.pending = make(map[int64]chan response)
		clear(c.marks)
		close(c.done)
		close(c.events)
		c.mu.Unlock()
		for _, wait := range pending {
			wait <- response{err: err}
		}
	})
}
