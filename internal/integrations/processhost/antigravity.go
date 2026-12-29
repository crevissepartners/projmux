package processhost

import (
	"context"
	"errors"
	"fmt"
	"io"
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

type AntigravityHandle struct{ agyLifecycle }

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
	return &AntigravityHandle{p}, err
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
}

func (a *agyAdapter) attach(stream io.ReadWriteCloser) {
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
	err := a.client.Run(func(e antigravity.ACPEvent) error {
		// Load replay is not a live turn. No request can confer permission
		// before the owner has an admitted turn and a typed response writer.
		return a.client.RejectUnknown(context.Background(), e.ID)
	})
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
