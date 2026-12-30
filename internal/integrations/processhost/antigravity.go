package processhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
)

// AntigravityCommand uses cached authentication through the unmodified CLI.
// Never opt out of permission checks or pass profile content in argv.
func AntigravityCommand(path, dir string, env []string) Command {
	return Command{Path: path, Dir: dir, Args: []string{"acp"}, Env: providerEnv(env, envPolicy{})}
}

type AntigravityConfig struct {
	Model, Effort, Instructions string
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
	if !filepath.IsAbs(launch.Command.Dir) || len(launch.Command.Args) != 1 || launch.Command.Args[0] != "acp" {
		return nil, errors.New("expected agy acp with absolute working directory")
	}
	launch.provider, launch.adapter = antigravity.AgentName, cfg
	p, err := h.Start(ctx, launch)
	if p == nil {
		return nil, err
	}
	return &AntigravityHandle{p, p.adapter.(*agyAdapter)}, err
}

func (h *Host) ResumeAntigravity(ctx context.Context, launch Launch, cfg AntigravityConfig, record SessionRecord) (*AntigravityHandle, error) {
	launch, err := h.prepareResume(launch, record, antigravity.AgentName)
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
	p       *Handle
	config  AntigravityConfig
	stream  io.Closer
	client  *antigravity.ACP
	session antigravity.Session
	started bool
	// Protected by p.mu. A prompt response can race every other response.
	steers, pending int
	primary         json.RawMessage
}

// ACP bounds its own lines, including a separate image budget only
// during history replay. Do not buffer the same frame twice.
type agyStream struct{ *ownedStream }

func (s agyStream) Read(buf []byte) (int, error) { return s.reader.Read(buf) }

func (a *agyAdapter) attach(stream io.ReadWriteCloser) {
	if owned, ok := stream.(*ownedStream); ok {
		owned.extraWrite = antigravity.ImageFrameAllowance
		stream = agyStream{owned}
	}
	a.stream = stream
	a.client = antigravity.NewACP(stream, a.p.host.limits.FrameBytes)
}

func (a *agyAdapter) initialize(ctx context.Context) error {
	p := a.p
	ctx, cancel := context.WithTimeout(ctx, p.host.limits.Startup)
	defer cancel()
	cfg := antigravity.SessionConfig{Directory: p.launch.Command.Dir, Model: a.config.Model, Effort: a.config.Effort, Instructions: a.config.Instructions}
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
	err := a.client.Run(a.onEvent)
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
		p.protocolFailure(errors.New("agy ACP connection lost"))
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
	if operation == "" || len(operation) > 256 || p.usedTurns[operation] {
		return d, ErrStale
	}
	if mode != UserTurnStart && (p.turn != expected || p.interrupt != "" || a.primary != nil) {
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
		if err := a.client.Prompt(ctx, a.session, prompt, images, func(result json.RawMessage, rpcErr *antigravity.RPCError) error {
			return a.finish(d.TurnID, operation, result, rpcErr)
		}); err != nil {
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
	if err := a.client.Prompt(ctx, a.session, text, images, func(result json.RawMessage, rpcErr *antigravity.RPCError) error {
		return a.finish(operation, "", result, rpcErr)
	}); err != nil {
		return d, err
	}
	p.beginTurnLocked(operation, TurnOriginHost)
	p.emitLocked("turn-started", nil, nil)
	return d, nil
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
	if err := a.client.Notify(ctx, "session/cancel", map[string]string{"sessionId": p.session}); err != nil {
		return err
	}
	p.interrupt = turn
	return nil
}

func (a *agyAdapter) onEvent(e antigravity.ACPEvent) error {
	if e.ID != nil {
		return a.client.RejectUnknown(context.Background(), e.ID)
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
	// Never turn load replay or session-wide notices into a live turn.
	if p.state != "ready" || p.turn == "" {
		return nil
	}
	if params.SessionID != p.session {
		return ErrStale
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
	if a.primary == nil || a.pending != 0 {
		return nil
	}
	p.expireLocked()
	p.emitLocked("turn-result", a.primary, nil)
	a.primary = nil
	a.steers = 0
	p.endTurnLocked()
	p.interrupt = ""
	p.trimCriticalLocked()
	if completed := p.launch.TurnCompleted; completed != nil && completed.Notify != nil {
		go completed.Notify(p.launch.Binding)
	}
	return nil
}
