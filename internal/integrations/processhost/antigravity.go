package processhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
)

// AntigravityCommand uses cached authentication through the unmodified CLI.
// Never opt out of permission checks or pass profile content in argv.
func AntigravityCommand(path, dir string, env []string) Command {
	return Command{Path: path, Dir: dir, Args: []string{"acp"}, Env: providerEnv(env, envPolicy{})}
}

// GrokCommand runs the Grok CLI's ACP agent with its cached sign-in. A leader
// is a shared daemon no host owns, and remote settings can turn it on, so it is
// refused here. Hooks Grok imports from Claude Code would report this Agent as
// a Claude one.
func GrokCommand(path, dir string, env []string) Command {
	return Command{Path: path, Dir: dir, Args: slices.Clone(grokArgs), Env: append(providerEnv(env, grokEnv), "GROK_CLAUDE_HOOKS_ENABLED=false")}
}

var grokArgs = []string{"agent", "--no-leader", "stdio"}

// Exec is the command outside a host, for a short read that owns its child.
func (c Command) Exec() *exec.Cmd {
	// #nosec G204 -- the caller supplies a resolved executable and argv; no shell.
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Dir, cmd.Env = c.Dir, c.Env
	return cmd
}

type AntigravityConfig struct {
	// Provider is empty for Antigravity, or grok: the same ACP host drives both.
	Provider                    string
	Model, Effort, Instructions string
	// Enable only when an owner can present and answer requests.
	Permissions bool
	Questions   bool
}

func (cfg AntigravityConfig) grok() bool { return cfg.Provider == antigravity.GrokName }

// label names the provider in host text.
func (cfg AntigravityConfig) label() string {
	if cfg.grok() {
		return "grok"
	}
	return "agy"
}

func (cfg AntigravityConfig) clone() adapterConfig { return cfg }
func (cfg AntigravityConfig) newAdapter(p *Handle) providerAdapter {
	return &agyAdapter{p: p, config: cfg}
}

// Expose only lifecycle operations, not Handle's Claude control writers.
type agyLifecycle interface {
	Observe(Binding) (Snapshot, error)
	Events(Binding, uint64) ([]Event, Snapshot, error)
	Stop(Binding) error
	Wait(context.Context, Binding) (Snapshot, error)
	Changed(Binding) (<-chan struct{}, error)
	CheckGeneration(context.Context, Binding) error
	ValidateAuthority(context.Context, Authority) error
	ProviderStartRejected(Binding) bool
	SupervisorNotStarted(Binding) bool
}

type AntigravityHandle struct {
	agyLifecycle
	adapter *agyAdapter
}

// A rejected launch may leave no handle and therefore no rollback proof.
func (h *AntigravityHandle) SupervisorNotStarted(b Binding) bool {
	return h != nil && h.agyLifecycle != nil && h.agyLifecycle.SupervisorNotStarted(b)
}

func (h *AntigravityHandle) ProviderStartRejected(b Binding) bool {
	return h != nil && h.agyLifecycle != nil && h.agyLifecycle.ProviderStartRejected(b)
}

func (h *Host) StartAntigravity(ctx context.Context, launch Launch, cfg AntigravityConfig) (*AntigravityHandle, error) {
	provider, args := antigravity.AgentName, []string{"acp"}
	if cfg.grok() {
		provider, args = antigravity.GrokName, grokArgs
	} else if cfg.Provider != "" && cfg.Provider != provider {
		return nil, errors.New("unknown ACP provider")
	}
	if !filepath.IsAbs(launch.Command.Dir) || !slices.Equal(launch.Command.Args, args) {
		return nil, fmt.Errorf("expected %s %s with absolute working directory", cfg.label(), strings.Join(args, " "))
	}
	launch.provider, launch.adapter = provider, cfg
	p, err := h.Start(ctx, launch)
	if p == nil {
		return nil, err
	}
	return &AntigravityHandle{p, p.adapter.(*agyAdapter)}, err
}

func (h *Host) ResumeAntigravity(ctx context.Context, launch Launch, cfg AntigravityConfig, record SessionRecord) (*AntigravityHandle, error) {
	provider := antigravity.AgentName
	if cfg.grok() {
		provider = antigravity.GrokName
	}
	launch, err := h.prepareResume(launch, record, provider)
	if err != nil {
		return nil, err
	}
	if !antigravity.IsUUIDLike(record.Session) {
		return nil, ErrResumeRefused
	}
	p, err := h.StartAntigravity(ctx, launch, cfg)
	if err != nil {
		return p, fmt.Errorf("%w: %w", ErrResumeRefused, err)
	}
	return p, nil
}

type agyAdapter struct {
	p             *Handle
	config        AntigravityConfig
	stream        io.Closer
	client        *antigravity.ACP
	session       antigravity.Session
	started       bool
	replyOverflow atomic.Bool
	// Protected by p.mu. A prompt response can race every other response.
	steers, pending int
	primary         json.RawMessage
	writing         chan struct{}
	control         bool // a direct decision or interrupt owns admission, not stdout
	early           []agyEarlyEvent
	earlyControls   int
	earlyBytes      int
	earlyGap        bool
	replies         chan agyReply
	controls        map[string]agyControl
	expiring        int
	autoCancelling  map[string]bool
	// Rejected controls have no token. Their IDs survive the reply and
	// initial prompt admission, but never cross into a subsequent turn.
	cancelledIDs   map[string]bool
	cancelledBytes int
}

// ACP bounds its own lines, including a separate image budget only
// during history replay. Do not buffer the same frame twice.
type agyStream struct{ *ownedStream }

func (s agyStream) Read(buf []byte) (int, error) { return s.reader.Read(buf) }

// Only ACP image prompts can exceed the normal frame limit. Give the
// reader an extra interval to start draining, then refresh on progress.
// Keep the entire write below the five-second local control deadline.
// The adapter serializes whole frames, including all these chunks.
func (s agyStream) WriteImage(b []byte) (int, error) {
	if len(b) > s.limit+antigravity.ImageFrameAllowance {
		return 0, errors.New("ACP image exceeds host limit")
	}
	start := time.Now()
	// A successful first chunk may only mean the pipe had spare capacity.
	initial := start.Add(2 * s.write)
	end := start.Add(4 * time.Second)
	written := 0
	for len(b) > 0 {
		deadline := time.Now().Add(s.write)
		if deadline.Before(initial) {
			deadline = initial
		}
		if deadline.After(end) {
			deadline = end
		}
		if err := s.in.SetWriteDeadline(deadline); err != nil {
			return written, err
		}
		chunk := b[:min(len(b), 64<<10)]
		n, err := s.in.Write(chunk)
		written += n
		if err != nil {
			return written, err
		}
		if n != len(chunk) {
			return written, io.ErrShortWrite
		}
		b = b[n:]
	}
	return written, nil
}

func (a *agyAdapter) attach(stream io.ReadWriteCloser) {
	if owned, ok := stream.(*ownedStream); ok {
		stream = agyStream{owned}
	}
	a.stream = stream
	a.client = antigravity.NewACP(stream, a.p.host.limits.FrameBytes)
	a.client.StrayReplies = a.config.grok()
}

func (a *agyAdapter) initialize(ctx context.Context) (err error) {
	// Run wakes Open before readOutput can report a failed handshake.
	// Preserve the reason even when the disconnect races the binding commit.
	defer func() {
		if (errors.Is(err, io.ErrClosedPipe) || errors.Is(err, ErrClosed)) && a.replyOverflow.Load() {
			err = errAgyReplyOverflow
		}
	}()
	p := a.p
	ctx, cancel := context.WithTimeout(ctx, p.host.limits.Startup)
	defer cancel()
	cfg := antigravity.SessionConfig{Directory: p.launch.Command.Dir, Model: a.config.Model, Effort: a.config.Effort, Instructions: a.config.Instructions, Questions: a.config.Questions, Grok: a.config.grok()}
	if record := p.launch.resume; record != nil {
		cfg.LoadID = record.Session
	}
	session, err := a.client.Open(ctx, cfg)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state != "starting" {
		return ErrClosed
	}
	select {
	case <-a.client.Done():
		return ErrClosed
	case <-p.statusDone:
		return ErrClosed
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.host.tx.Commit(ctx, p.launch.Binding, session.ID); err != nil {
		return fmt.Errorf("binding CAS: %w", err)
	}
	// The child can disconnect while the binding transaction is in flight.
	select {
	case <-a.client.Done():
		return ErrClosed
	case <-p.statusDone:
		return ErrClosed
	default:
	}
	a.session = session
	p.session, p.state = session.ID, "ready"
	p.emitLocked("ready", nil, nil)
	return nil
}

func (a *agyAdapter) readOutput() {
	p := a.p
	defer a.stream.Close()
	// Never make the sole output reader wait for the input writer.
	// Bound both the queued IDs and the number of reply goroutines.
	a.replies = make(chan agyReply, p.host.limits.Requests)
	go a.sendReplies()
	err := a.client.Run(a.onEvent)
	close(a.replies)
	if errors.Is(err, os.ErrClosed) {
		// A descendant can retain stdout past the owned child's Wait. The
		// supervisor drain closes the reader then; that is not protocol loss.
		select {
		case <-p.statusDone:
			return
		default:
		}
	}
	if errors.Is(err, io.EOF) {
		timer := time.NewTimer(p.host.limits.Grace)
		defer timer.Stop()
		select {
		case <-p.statusDone:
			return
		case <-timer.C:
		}
	}
	p.mu.Lock()
	active := p.state == "ready"
	p.mu.Unlock()
	if active {
		if errors.Is(err, errAgyDuplicateControl) {
			p.protocolFailure(errAgyDuplicateControl)
		} else if errors.Is(err, errAgyHistoryFull) {
			p.protocolFailure(errAgyHistoryFull)
		} else if errors.Is(err, errAgyReplyOverflow) {
			p.protocolFailure(errAgyReplyOverflow)
		} else {
			p.protocolFailure(errors.New(a.config.label() + " ACP connection lost"))
		}
	}
}

// Turn admits one initial or subsequent host input. The launch's current
// guidance accompanies only the first non-error prompt, never
// a replayed message. The caller's context bounds admission, not the turn.
func (h *AntigravityHandle) Turn(ctx context.Context, authority Authority, operation, prompt string) error {
	_, err := h.submit(ctx, authority, operation, "", prompt, nil, UserTurnStart)
	return err
}

// Deliver sends one extra ACP prompt on the observed turn, or (for automatic
// delivery only) starts while idle. A successful write is not an ACP reply.
func (h *AntigravityHandle) Deliver(ctx context.Context, authority Authority, operation, expected, prompt string, steerOnly bool) (UserTurnDelivery, error) {
	var mode UserTurnMode
	if steerOnly {
		mode = UserTurnSteer
	}
	return h.submit(ctx, authority, operation, expected, prompt, nil, mode)
}

// agyPeer delivers another Agent's message: it starts a turn while idle or
// joins the running one, and is only busy, never stale, while neither can be.
const agyPeer UserTurnMode = "peer"

// DeliverPeer sends one peer message. ErrBusy and a result without
// WriteAttempted both prove that nothing was written.
func (h *AntigravityHandle) DeliverPeer(ctx context.Context, authority Authority, operation, content string) (UserTurnDelivery, error) {
	return h.submit(ctx, authority, operation, "", content, nil, agyPeer)
}

// SupportsImages reports the capability negotiated by this generation.
func (h *AntigravityHandle) SupportsImages() bool {
	a := h.adapter
	a.p.mu.Lock()
	defer a.p.mu.Unlock()
	return !a.config.grok() && a.session.Server.Capabilities.Prompt.Image
}

// ImageTurn uses the same admission fence as Turn and Deliver. An empty
// mode is automatic delivery; a missing attachment is never text fallback.
func (h *AntigravityHandle) ImageTurn(ctx context.Context, authority Authority, operation, expected, prompt string, images [][]byte, mode UserTurnMode) (UserTurnDelivery, error) {
	if len(images) == 0 || (mode != "" && mode != UserTurnStart && mode != UserTurnSteer) {
		return UserTurnDelivery{}, ErrStale
	}
	if err := antigravity.ValidateImages(images); err != nil {
		return UserTurnDelivery{}, err
	}
	return h.submit(ctx, authority, operation, expected, prompt, images, mode)
}

func (h *AntigravityHandle) submit(ctx context.Context, authority Authority, operation, expected, prompt string, images [][]byte, mode UserTurnMode) (UserTurnDelivery, error) {
	var d UserTurnDelivery
	a := h.adapter
	p := a.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admitLocked(ctx, authority); err != nil {
		return d, err
	}
	if p.state != "ready" || p.session == "" {
		return d, ErrClosed
	}
	// Grok takes one prompt at a time here: no images and no input to a
	// running turn.
	if a.config.grok() && len(images) > 0 {
		return d, antigravity.ErrImagesUnsupported
	}
	if a.config.grok() && mode != UserTurnStart {
		return d, ErrStale
	}
	if len(images) > 0 && !a.session.Server.Capabilities.Prompt.Image {
		return d, antigravity.ErrImagesUnsupported
	}
	if a.control || a.writing != nil || len(p.requests) != 0 || a.expiring != 0 {
		return d, ErrBusy
	}
	if operation == "" || len(operation) > 256 || p.usedTurns[operation] {
		return d, ErrStale
	}
	if mode == agyPeer {
		// The turn lasts until its joined prompts end, so a finished first
		// prompt alone does not close it.
		if p.interrupt != "" || a.promptsDoneLocked() || a.steers+1 >= p.host.limits.Events {
			return d, ErrBusy
		}
	} else if mode != UserTurnStart && (p.turn != expected || p.interrupt != "" || a.primary != nil) {
		return d, ErrStale
	}
	if p.activeCriticalLocked() >= p.host.limits.Events {
		return d, ErrBusy
	}
	if p.turn != "" {
		if mode == UserTurnStart {
			return d, ErrBusy
		}
		// Keep the original operation fenced until every reply arrives.
		if a.steers+1 >= p.host.limits.Events {
			return d, ErrStale
		}
		d = UserTurnDelivery{WriteAttempted: true, Mode: UserTurnSteer, Operation: operation, TurnID: p.turn}
		if err := a.promptLocked(ctx, prompt, images, func(result json.RawMessage, rpcErr *antigravity.RPCError) error {
			return a.finish(d.TurnID, operation, result, rpcErr)
		}); err != nil {
			// A primary response received during a failed write no longer
			// has to wait for this supplemental prompt.
			if a.promptsDoneLocked() {
				// The failed steer did not add a pending reply. This is
				// not the reader goroutine, so do not enqueue on replies.
				err = errors.Join(err, a.cancelControlsLocked(false))
			}
			a.drainLocked()
			return d, err
		}
		a.steers++
		a.pending++
		p.fenceOperationLocked(operation)
		return d, nil
	}
	if mode == UserTurnSteer {
		return d, ErrBusy
	}
	d = UserTurnDelivery{WriteAttempted: true, Mode: UserTurnStart, Operation: operation, TurnID: operation}
	text := a.session.PromptText(prompt, !a.started)
	if err := a.promptLocked(ctx, text, images, func(result json.RawMessage, rpcErr *antigravity.RPCError) error {
		return a.finish(operation, "", result, rpcErr)
	}); err != nil {
		return d, err
	}
	p.beginTurnLocked(operation, TurnOriginHost)
	p.emitLocked("turn-started", nil, nil)
	for _, event := range a.early {
		if event.pending != nil {
			a.publishControlLocked(*event.pending)
		} else {
			p.emitLocked("provider-event", event.update, nil)
		}
	}
	if a.earlyGap {
		p.emitLocked("stream-gap", nil, nil)
	}
	a.clearEarlyLocked()
	return d, nil
}

// Keep one admission reserved, but allow observations and the ACP reader
// to drain earlier responses and output while stdin is backpressured.
// A response to this particular write cannot run ahead of its admission.
func (a *agyAdapter) promptLocked(ctx context.Context, text string, images [][]byte, complete func(json.RawMessage, *antigravity.RPCError) error) error {
	sent := make(chan struct{})
	a.writing = sent
	a.p.mu.Unlock()
	err := a.client.Prompt(ctx, a.session, text, images, func(result json.RawMessage, rpcErr *antigravity.RPCError) error {
		<-sent
		return complete(result, rpcErr)
	})
	a.p.mu.Lock()
	a.writing = nil
	close(sent)
	if err == nil && a.p.state != "ready" {
		err = ErrClosed
	}
	if err != nil {
		count, early := a.earlyControls, a.early
		if count > 0 {
			err = errors.Join(err, a.earlyControlFailureLocked(early))
		}
		a.clearEarlyLocked()
		if a.p.turn == "" {
			a.clearCancelledLocked()
		}
	}
	return err
}

// Interrupt writes a notification, not a completion. Only the responses
// to all prompts can release the turn; final updates can still arrive.
func (h *AntigravityHandle) Interrupt(ctx context.Context, authority Authority, turn string) error {
	a := h.adapter
	p := a.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.admitLocked(ctx, authority); err != nil {
		return err
	}
	if p.state != "ready" || turn == "" || turn != p.turn || p.interrupt != "" {
		return ErrStale
	}
	if a.control || a.writing != nil || a.promptsDoneLocked() {
		return ErrBusy
	}
	a.control = true
	session := p.session
	p.mu.Unlock()
	err := a.client.Notify(ctx, "session/cancel", map[string]string{"sessionId": session})
	p.mu.Lock()
	if err == nil {
		p.interrupt = turn
	}
	return a.finishControlLocked(err)
}

type agyEarlyEvent struct {
	update  json.RawMessage
	pending *agyPendingControl
}

func (a *agyAdapter) clearEarlyLocked() {
	a.earlyControls = 0
	a.early = nil
	a.earlyBytes = 0
	a.earlyGap = false
}

var errAgyHistoryFull = errors.New("agy ACP cancellation history full")
var errAgyDuplicateControl = errors.New("agy ACP duplicate control request ID")
var errAgyReplyOverflow = errors.New("agy ACP reply queue full")

type agyReply struct {
	id            json.RawMessage
	autoKey       string
	cancellations []agyCancellation
}

func (a *agyAdapter) sendReplies() {
	for reply := range a.replies {
		var err error
		if len(reply.cancellations) > 0 {
			for _, cancellation := range reply.cancellations {
				err = a.cancelRequest(cancellation)
				if err != nil {
					break
				}
			}
		} else {
			err = a.client.RejectUnknown(context.Background(), reply.id)
		}
		if err != nil {
			select {
			case <-a.client.Done():
			default:
				_ = a.stream.Close()
			}
			return
		}
		if len(reply.cancellations) > 0 {
			a.p.mu.Lock()
			delete(a.autoCancelling, reply.autoKey)
			a.expiring--
			a.drainLocked()
			a.p.mu.Unlock()
		}
	}
}

func (a *agyAdapter) onEvent(e antigravity.ACPEvent) error {
	if e.ID != nil {
		if e.Method != "session/request_permission" && e.Method != "elicitation/create" {
			return a.queueReply(agyReply{id: e.ID})
		}
		a.p.mu.Lock()
		defer a.p.mu.Unlock()
		return a.receiveControlLocked(e)
	}
	if e.Method != "session/update" {
		return nil
	}
	var params struct {
		SessionID string          `json:"sessionId"`
		Update    json.RawMessage `json:"update"`
	}
	if json.Unmarshal(e.Params, &params) != nil || params.SessionID == "" || len(params.Update) == 0 {
		return ErrStale
	}
	p := a.p
	p.mu.Lock()
	defer p.mu.Unlock()
	// Load replay and session-wide notices must not open a turn.
	if p.state != "ready" || (p.turn == "" && a.writing == nil) {
		return nil
	}
	if params.SessionID != p.session {
		// Grok reports its subagents' own sessions on the same stream. Their
		// result returns in the parent's tool call, so they are not shown.
		if a.config.grok() {
			return nil
		}
		return ErrStale
	}
	if p.turn == "" {
		// Initial output can race the returning write. Keep draining the
		// pipe, but publish only after successful admission, in wire order.
		if a.earlyGap || len(a.early) >= p.host.limits.Events || len(params.Update) > p.host.limits.FrameBytes-a.earlyBytes {
			a.earlyGap = true
		} else {
			a.early = append(a.early, agyEarlyEvent{update: params.Update})
			a.earlyBytes += len(params.Update)
		}
		return nil
	}
	p.emitLocked("provider-event", params.Update, nil)
	return nil
}

func (a *agyAdapter) finish(operation, steer string, result json.RawMessage, rpcErr *antigravity.RPCError) error {
	p := a.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state != "ready" {
		return nil
	}
	if operation != p.turn {
		return ErrStale
	}
	var end struct {
		StopReason string `json:"stopReason"`
	}
	if rpcErr != nil {
		result, _ = json.Marshal(map[string]any{"error": rpcErr})
	} else {
		if json.Unmarshal(result, &end) != nil || end.StopReason == "" {
			return ErrStale
		}
		// ACP excludes a refused prompt from subsequent context.
		// A cancelled initial turn may not have retained its guidance either.
		if steer == "" && end.StopReason != "refusal" && end.StopReason != "cancelled" {
			a.started = true
		}
	}
	if steer != "" {
		a.pending--
		raw, _ := json.Marshal(map[string]any{"operation": steer, "stopReason": end.StopReason, "error": rpcErr})
		p.emitLocked("steer-result", raw, nil)
	} else {
		a.primary = result
	}
	if !a.control && a.promptsDoneLocked() {
		if err := a.cancelControlsLocked(true); err != nil {
			return err
		}
	}
	a.drainLocked()
	return nil
}

// A primary result alone does not finish a turn: an admitted steer
// can still issue permission requests until its own response arrives.
func (a *agyAdapter) promptsDoneLocked() bool {
	return a.primary != nil && a.pending == 0 && a.writing == nil
}

func (a *agyAdapter) drainLocked() {
	p := a.p
	if p.state != "ready" || a.control || !a.promptsDoneLocked() || a.expiring != 0 {
		return
	}
	p.expireLocked()
	p.emitLocked("turn-result", a.primary, nil)
	a.primary = nil
	a.steers = 0
	p.endTurnLocked()
	a.clearCancelledLocked()
	p.interrupt = ""
	p.trimCriticalLocked()
	if completed := p.launch.TurnCompleted; completed != nil && completed.Notify != nil {
		go completed.Notify(p.launch.Binding)
	}
}
