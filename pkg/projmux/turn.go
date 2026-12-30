package projmux

import (
	"context"
	"errors"
	"fmt"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agentcontrol"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/integrations/tmuxexec"
	runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
	"os"
	"path/filepath"
	"strings"
)

const (
	CodeTurnInvalidInput        Code = "turn-invalid-input"
	CodeTurnProviderUnsupported Code = "turn-provider-unsupported"
	CodeTurnControlUnavailable  Code = "turn-control-unavailable"
	CodeTurnDeferredUnsupported Code = "turn-deferred-unsupported"
	// CodeTurnDeferredNotWaiting means no claimant waits for a first input:
	// the Agent already stopped, a stop was requested, or the claimant is
	// gone. Nothing was recorded.
	CodeTurnDeferredNotWaiting Code = "turn-deferred-not-waiting"
	// CodeTurnDeferredNotDelivered means the first input was recorded and
	// ended before any provider write.
	CodeTurnDeferredNotDelivered Code = "turn-deferred-not-delivered"
	CodeTurnBusy                 Code = "turn-in-progress"
	CodeTurnStale                Code = "stale-binding"
	CodeTurnTransportUncertain   Code = "turn-transport-uncertain"
)

// StartTurn submits one explicit input, refusing a busy native Codex turn.
func (c *Client) StartTurn(ctx context.Context, req core.TurnRequest) (core.TurnResult, error) {
	return c.turn(ctx, req, "start")
}

// SteerTurn targets a running Codex or process Antigravity turn; delivery remains unconfirmed.
func (c *Client) SteerTurn(ctx context.Context, req core.TurnRequest) (core.TurnResult, error) {
	return c.turn(ctx, req, "steer")
}

// DeliverTurn lets the existing epoch or owner choose start or steer once.
func (c *Client) DeliverTurn(ctx context.Context, req core.TurnRequest) (core.TurnResult, error) {
	return c.turn(ctx, req, "deliver")
}

// InterruptTurn requests cancellation; Claude requires caller-reported Via.
func (c *Client) InterruptTurn(ctx context.Context, req core.TurnRequest) (core.TurnResult, error) {
	return c.turn(ctx, req, "interrupt")
}
func (c *Client) turn(ctx context.Context, req core.TurnRequest, action string) (core.TurnResult, error) {
	var out core.TurnResult
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if strings.TrimSpace(req.Ref) == "" {
		return out, &Refusal{Code: CodeSelectorInvalid, message: "TurnRequest.Ref must name one Agent"}
	}
	query, err := mutationQuery(core.KindAgent, req.Ref, req.Project, req.Window, "TurnRequest")
	if err != nil {
		return out, resourceRefusal(err)
	}
	if c.pathsErr != nil {
		return out, resourceRefusal(c.pathsErr)
	}
	reg, err := resources.Load(c.paths)
	if err != nil {
		return out, resourceRefusal(err)
	}
	resolution, err := resources.Resolve(reg, metadata.RuntimeObservation{}, nil, metadata.KindAgent, query)
	if err == nil {
		err = resources.Enforce(selector.Target{Verb: selector.VerbReview, Kind: metadata.KindAgent}, query, resolution)
	}
	if err != nil {
		return out, resourceRefusal(err)
	}
	a, found := reg.Agent(resolution.Matches[0].UID)
	if !found {
		return out, turnRefusal(processhost.ErrStale, out)
	}
	out.AgentUID, out.PaneUID = a.Metadata.UID, a.Status.PaneRef
	var images [][]byte
	if req.Images != nil {
		images = *req.Images
		if len(images) == 0 {
			return out, &Refusal{Code: CodeTurnInvalidInput, AgentUID: out.AgentUID, message: "TurnRequest.Images must contain at least one image"}
		}
		if a.Spec.Provider != "antigravity" || action == "interrupt" {
			return out, &Refusal{Code: CodeTurnProviderUnsupported, AgentUID: out.AgentUID, message: "image input requires an Antigravity process turn"}
		}
	}
	storage := store.NewStore(store.PathFor(c.paths.StateDir))
	// A Claude or Codex start for a resumable Agent with a live claim is the command's
	// deferred first-input lane, which starts a provider lifetime. SDK input
	// enters it only on request, and then decides under the claim guard. Every
	// other call ignores the claim, as the command does.
	handOver := req.AllowDeferredFirstInput
	var unlock func()
	release := func() {
		if unlock != nil {
			unlock()
			unlock = nil
		}
	}
	defer release()
	claimRead := false
	verdict, err := runtime.JudgeDeferredFirstInput(runtime.DeferredFirstInputJudgment{
		Action:   action,
		Registry: reg,
		Agent:    *a,
		ReadClaim: func() (runtime.DeferredClaimRecord, error) {
			path := runtime.DeferredClaimPath(store.PathFor(c.paths.StateDir), a.Metadata.UID)
			if handOver {
				guard, err := runtime.LockDeferredClaimContext(ctx, path)
				if err != nil {
					return runtime.DeferredClaimRecord{}, err
				}
				unlock, claimRead = guard, true
			}
			return runtime.ReadDeferredClaim(path)
		},
		Sleeping: func() bool {
			return runtime.SleepInProgress(store.PathFor(c.paths.StateDir), reg, a.Metadata.UID, localipc.Process)
		},
	})
	if err != nil {
		return out, turnRefusal(err, out)
	}
	if verdict.Lane == runtime.DeferredFirstInputDeferred {
		if !handOver {
			return out, &Refusal{Code: CodeTurnDeferredUnsupported, AgentUID: a.Metadata.UID, message: "SDK turn control does not start a child-free deferred claim"}
		}
		return c.startDeferredTurn(ctx, req, *a, verdict.Claim, release)
	}
	if claimRead {
		return out, &Refusal{Code: CodeTurnDeferredNotWaiting, AgentUID: a.Metadata.UID, message: "no claimant waits for a first input"}
	}
	if pane, ok := reg.Pane(a.Status.PaneRef); ok {
		out.Generation = pane.Status.Activation.Generation
		if req.Generation != "" && req.Generation != out.Generation {
			return out, turnRefusal(processhost.ErrStale, out)
		}
		if req.Binding != (core.ProcessBinding{}) {
			var binding core.ProcessBinding
			if pane.Status.ProcessSession != nil {
				err = unregisterCopy(pane.Status.ProcessSession.Binding, &binding)
			}
			if err != nil {
				return out, err
			}
			if binding != req.Binding {
				return out, turnRefusal(processhost.ErrStale, out)
			}
		}
	} else if req.Generation != "" || req.Binding != (core.ProcessBinding{}) {
		return out, turnRefusal(processhost.ErrStale, out)
	}
	native := agentcontrol.Client{Runner: frozenTurnRunner{c}, StateDir: c.paths.StateDir, Transport: c.transport, LoadRegistry: storage.LoadReadOnly}
	service := runtime.TurnService{Control: native,
		RecordStart: func(ctx context.Context, b agentcontrol.Binding, r agentcontrol.Response) error {
			return runtime.RecordStartedTurn(b, r, func(apply func(*metadata.Registry, metadata.Mutator) error) error {
				_, err := storage.Update(func(reg *metadata.Registry) error { return apply(reg, metadata.Mutator{}) })
				return err
			})
		},
		Process: func(ctx context.Context, reg metadata.Registry, a metadata.Agent, r runtime.TurnRequest) (runtime.TurnResult, error) {
			return runtime.CallProcessTurn(ctx, store.PathFor(c.paths.StateDir), storage.LoadReadOnly, reg, a, r)
		},
		ClaudeInterrupt: func(ctx context.Context, reg metadata.Registry, a metadata.Agent, via string) (runtime.TurnResult, error) {
			return c.claudeTurnInterrupt(ctx, runtime.ClaudeTurnInterrupter{StateDir: c.paths.StateDir, Load: storage.LoadReadOnly}, reg, a, via)
		},
	}
	result, err := service.Execute(ctx, reg, *a, runtime.TurnRequest{Action: action, Text: req.Text, Via: req.Via, Images: images})
	out = core.TurnResult{AgentUID: result.AgentUID, PaneUID: result.PaneUID, Generation: result.Generation, ThreadID: result.ThreadID, TurnID: result.TurnID, Operation: result.Operation, Mode: result.Mode, Acceptance: result.Acceptance, Delivery: result.Delivery, RunningTurn: result.RunningTurn, Origin: result.Origin, Process: result.Process, Accepted: result.Accepted, OutcomeUnknown: result.OutcomeUnknown}
	return out, turnRefusal(err, out)
}

// claudeTurnInterrupt gives the tmux Claude interrupt the command's route and
// deadline. The app socket is first proven as the command proves it outside
// tmux. An explicit Options.SocketPath is the caller's exact server and is used
// as it is.
func (c *Client) claudeTurnInterrupt(ctx context.Context, interrupter runtime.ClaudeTurnInterrupter, reg metadata.Registry, a metadata.Agent, via string) (runtime.TurnResult, error) {
	ctx, cancel := context.WithTimeout(ctx, runtime.AgentControlTimeout)
	defer cancel()
	runner := cliTmuxRunner{frozenTurnRunner{c}}
	target := c.transport
	if c.runtimeSocketPath == "" {
		route, err := runtime.ResolveDefaultAppRuntimeMutationRoute(ctx, runner, "")
		if err != nil {
			return runtime.TurnResult{AgentUID: a.Metadata.UID, PaneUID: a.Status.PaneRef, Mode: "interrupt"}, fmt.Errorf("claude turn interrupt unavailable: resolve exact tmux socket: %w", err)
		}
		target = route.Target
	}
	interrupter.Runner = runtime.ExplicitTmuxRunner{Runner: runner, Target: target}
	return interrupter.Interrupt(ctx, reg, a, via)
}

type frozenTurnRunner struct{ c *Client }

func (r frozenTurnRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return r.run(ctx, nil, name, args...)
}

// run is Run with extra entries added to the captured environment.
func (r frozenTurnRunner) run(ctx context.Context, extra []string, name string, args ...string) ([]byte, error) {
	if name != "tmux" {
		return nil, fmt.Errorf("unsupported turn transport %q", name)
	}
	binary := ""
	for _, dir := range filepath.SplitList(r.c.agentEnvironment["PATH"]) {
		if !filepath.IsAbs(dir) {
			continue
		}
		path := filepath.Join(dir, "tmux")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			binary = path
			break
		}
	}
	if binary == "" {
		return nil, errors.New("tmux unavailable on captured PATH")
	}
	cmd := tmuxexec.CommandContext(ctx, binary, args...)
	cmd.Env = append([]string{"HOME=" + r.c.discoveryHome, "PATH=" + r.c.agentEnvironment["PATH"], "CODEX_HOME=" + r.c.agentEnvironment["CODEX_HOME"]}, extra...)
	return cmd.CombinedOutput()
}
func turnRefusal(err error, out core.TurnResult) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	code := CodeTurnControlUnavailable
	var failure *runtime.TurnFailure
	var refusal *agentcontrol.Refusal
	switch {
	case errors.As(err, &failure):
		code = Code(failure.Code)
	case errors.As(err, &refusal):
		code = Code(refusal.Code)
	case errors.Is(err, processhost.ErrStale):
		code = CodeTurnStale
	case errors.Is(err, processhost.ErrBusy):
		code = CodeTurnBusy
	case out.OutcomeUnknown:
		code = CodeTurnTransportUncertain
	}
	return &Refusal{Code: code, AgentUID: out.AgentUID, message: err.Error(), cause: err}
}
