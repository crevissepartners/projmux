package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/services/mutations"
)

// DeleteRoute names which of the three delete paths a resolved plan takes.
type DeleteRoute string

const (
	// DeleteRouteTmux is the tmux path: exact transport, live preflight, and the
	// shared DeleteExecutor.
	DeleteRouteTmux DeleteRoute = "tmux"
	// DeleteRouteProcessAgent is a plan of process runtime Agents. It has no tmux
	// half and is deleted one exact uid at a time.
	DeleteRouteProcessAgent DeleteRoute = "process-agent"
	// DeleteRouteProcessVirtual is a plan of process Windows or process Panes
	// whose descendants are all process Panes. It has no tmux half either.
	DeleteRouteProcessVirtual DeleteRoute = "process-virtual"
)

// DeleteStage names how far JudgeDelete got when it returned an error, so a
// caller can adapt the refusal of the stage that failed.
type DeleteStage int

const (
	// DeleteStageNone is a judgment that reached its end.
	DeleteStageNone DeleteStage = iota
	// DeleteStageTransport is the exact tmux server resolution.
	DeleteStageTransport
	// DeleteStagePreflight is the live Window or Pane preflight, and the check
	// that a live runtime is configured at all.
	DeleteStagePreflight
	// DeleteStageAdmit is the caller's Admit hook.
	DeleteStageAdmit
)

// PlanDelete expands a resolution into its cascade plan and applies the Registry
// deletion protection. The returned plan is usable even when protection refuses.
func PlanDelete(reg coremetadata.Registry, kind coremetadata.Kind, resolution selector.Resolution) (DeletePlan, error) {
	plan := DeletePlan(mutations.BuildDeletePlan(reg, kind, resolution))
	return plan, mutations.ValidateDeleteProtection(reg, mutations.DeletePlan(plan))
}

// ClassifyDeleteRoute decides which path a resolved plan takes. The process
// shapes are disjoint (one is an Agent plan, the other never is), so the order
// of the two checks does not change an answer.
func ClassifyDeleteRoute(reg coremetadata.Registry, plan DeletePlan) DeleteRoute {
	switch {
	case IsVirtualProcessPlan(reg, plan):
		return DeleteRouteProcessVirtual
	case IsProcessAgentPlan(reg, plan):
		return DeleteRouteProcessAgent
	default:
		return DeleteRouteTmux
	}
}

// ProcessAgentPlanIsExact reports whether a process Agent plan names exactly one
// Agent by exact uid, the only shape a process Agent delete admits.
func ProcessAgentPlanIsExact(plan DeletePlan) bool {
	return plan.ExactUID && len(plan.Targets) == 1
}

// DeleteWindowPreflight is the live Window half a judgment pins and asks.
type DeleteWindowPreflight interface {
	UseExactTarget(TmuxTransport)
	Preflight(context.Context, coremetadata.Registry, DeletePlan) (WindowLiveDeletePlan, error)
}

// DeletePanePreflight is the live Pane half a judgment pins and asks.
type DeletePanePreflight interface {
	UseExactTarget(TmuxTransport)
	Preflight(context.Context, coremetadata.Registry, DeletePlan) (PaneLiveDeletePlan, error)
}

// DeleteJudgeInput is everything JudgeDelete reads. The caller has resolved the
// selector and validated protection; Plan carries ExactUID.
type DeleteJudgeInput struct {
	Registry coremetadata.Registry
	Plan     DeletePlan
	// Spelling prefixes the transport refusal, e.g. "delete window".
	Spelling string
	// Socket and SocketPath are the explicit exact-target flags. LookupEnv is the
	// CLI's inherited route; nil reads no ambient context, as the SDK requires.
	Socket, SocketPath string
	LookupEnv          func(string) string
	// Window and Pane are the live runtimes of a tmux route. A nil one refuses
	// before any inventory when the plan needs it.
	Window DeleteWindowPreflight
	Pane   DeletePanePreflight
	// Classifier reads the process Agents a tmux Window plan holds. Nil skips it.
	Classifier *ProcessAgentDeleter
	// Admit refuses a plan after its live preflight and before anything else is
	// read. Nil admits.
	Admit func(DeleteJudgment) error
}

// DeleteJudgment is the outcome of JudgeDelete. A process route carries only
// its Route: its transport is never consulted, and its classification stays with
// the caller, which reads the Registry at its own point.
type DeleteJudgment struct {
	Route DeleteRoute
	// Target is the one tmux server the live half addresses.
	Target TmuxTransport
	Window WindowLiveDeletePlan
	Pane   PaneLiveDeletePlan
	// Held lists the process Agents a tmux Window plan stops, best effort: one
	// whose classification cannot be read is refused later by the executor.
	Held []ProcessDeleteTarget
	// NeedsConfirmation reports whether the tmux route needs a confirmation.
	NeedsConfirmation bool
}

// JudgeDelete is the one place a resolved delete plan is judged: which path it
// takes, which exact tmux server its live half addresses, what that server holds
// for it, and whether it needs confirmation. The CLI and the SDK both call it and
// keep only their own selection, refusal vocabulary, prompt and output.
func JudgeDelete(ctx context.Context, in DeleteJudgeInput) (DeleteJudgment, DeleteStage, error) {
	out := DeleteJudgment{Route: ClassifyDeleteRoute(in.Registry, in.Plan)}
	if out.Route != DeleteRouteTmux {
		return out, DeleteStageNone, nil
	}
	target, err := ResolveDeleteTarget(in.Spelling, in.Socket, in.SocketPath, in.LookupEnv)
	if err != nil {
		return out, DeleteStageTransport, err
	}
	out.Target = target
	kind := in.Plan.Kind
	if kind == coremetadata.KindWindow {
		if in.Window == nil {
			return out, DeleteStagePreflight, errors.New("delete window: live tmux deletion is not configured")
		}
		in.Window.UseExactTarget(target)
		out.Window, err = in.Window.Preflight(ctx, in.Registry, in.Plan)
	} else {
		if in.Pane == nil {
			return out, DeleteStagePreflight, fmt.Errorf("delete %s: live tmux deletion is not configured", strings.ToLower(string(kind)))
		}
		in.Pane.UseExactTarget(target)
		out.Pane, err = in.Pane.Preflight(ctx, in.Registry, in.Plan)
	}
	if err != nil {
		return out, DeleteStagePreflight, err
	}
	if in.Admit != nil {
		if err := in.Admit(out); err != nil {
			return out, DeleteStageAdmit, err
		}
	}
	if kind == coremetadata.KindWindow && in.Classifier != nil {
		for _, uid := range ProcessDeleteAgentUIDs(in.Registry, in.Plan) {
			if t, err := in.Classifier.Classify(in.Registry, uid); err == nil {
				out.Held = append(out.Held, t)
			}
		}
	}
	out.NeedsConfirmation = NeedsDeleteConfirmation(in.Plan, out.Pane)
	return out, DeleteStageNone, nil
}

// DeleteExecutorSpec is the seams one delete wires into the shared executor.
type DeleteExecutorSpec struct {
	Kind    coremetadata.Kind
	Windows WindowDeleteRuntime
	Panes   PaneDeleteRuntime
	// Process stops the running process Agents of a Window plan. It is attached
	// to a Window delete only; the executor reads it for nothing else.
	Process        *ProcessAgentDeleter
	Mutate         func(coremetadata.Kind, []string, func(*coremetadata.Registry, coremetadata.Mutator) error) error
	Update         func(func(*coremetadata.Registry) error) (coremetadata.Registry, error)
	Mutator        func() coremetadata.Mutator
	StateDir       func() (string, error)
	NewOperationID func() (string, error)
	Actor          func(*coremetadata.Registry) mutations.DeletionActor
	Via            mutations.DeletionVia
	Warnings       io.Writer
	MapError       func(error) error
	Allow          func(coremetadata.Registry, DeletePlan) error
}

// NewDeleteExecutor assembles the shared admitted transaction of one delete.
func NewDeleteExecutor(spec DeleteExecutorSpec) *DeleteExecutor {
	e := &DeleteExecutor{
		Windows:        spec.Windows,
		Panes:          spec.Panes,
		Mutate:         spec.Mutate,
		Update:         spec.Update,
		Mutator:        spec.Mutator,
		StateDir:       spec.StateDir,
		NewOperationID: spec.NewOperationID,
		Actor:          spec.Actor,
		Via:            spec.Via,
		Warnings:       spec.Warnings,
		MapError:       spec.MapError,
		Allow:          spec.Allow,
	}
	if spec.Kind == coremetadata.KindWindow {
		e.Process = spec.Process
	}
	return e
}

// DeleteSeam is the Pane half of the shared executor for this runtime, with no
// self-kill hooks.
func (r *TmuxPaneDeleteRuntime) DeleteSeam() PaneDeleteRuntime {
	return PaneDeleteRuntime{Preflight: r.Preflight, PrepareReplacements: r.PrepareReplacements, RollbackReplacements: r.RollbackReplacements, Kill: r.Kill, KillAll: r.KillAll}
}
