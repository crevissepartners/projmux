package app

import (
	"context"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

func (c *deleteCommand) deleteExecutor(kind coremetadata.Kind, target tmuxTransport) *mutationruntime.DeleteExecutor {
	spec := mutationruntime.DeleteExecutorSpec{
		Kind:           kind,
		Windows:        c.windows,
		NewOperationID: c.newOperationID,
		MapError:       MapMetadataError,
		Via:            c.deletionVia(),
		Actor:          func(r *coremetadata.Registry) DeletionActor { return c.observeDeletionActor(target, r) },
	}
	if c.store != nil {
		spec.Process = c.windowProcessDeleter().shared()
		spec.Mutate = c.store.mutate
		spec.Update = c.store.update
		spec.Mutator = c.store.mutator
		spec.StateDir = c.store.stateDir
	}
	if c.panes != nil {
		spec.Panes = mutationruntime.PaneDeleteRuntime{Preflight: c.panes.preflight, PrepareReplacements: c.panes.prepareReplacements, RollbackReplacements: c.panes.rollbackReplacements, Kill: c.panes.kill, TombstoneSelfKill: c.panes.tombstoneSelfKill, RestoreSelfKill: c.panes.restoreSelfKill}
		if batch, ok := c.panes.(interface {
			KillAll(context.Context, []paneLiveDeleteTarget) (int, error)
		}); ok {
			spec.Panes.KillAll = batch.KillAll
		}
	}
	return mutationruntime.NewDeleteExecutor(spec)
}

// windowProcessDeleter is the process Agent deleter a Window delete uses to
// stop the running process providers its plan removes.
func (c *deleteCommand) windowProcessDeleter() *processAgentDeleter {
	d := c.processDeleter
	if d == nil {
		d = newProcessAgentDeleter()
	}
	d.store, d.via = c.store, c.deletionVia()
	return d
}

// deletePanePreflight is the live Pane half the shared judgment pins and asks:
// this command's Pane runtime, bound to its route anchor when it has one.
type deletePanePreflight struct {
	panes  paneDeleteRuntime
	anchor string
}

func (p deletePanePreflight) UseExactTarget(target tmuxTransport) {
	p.panes.useExactTarget(target)
	if anchored, ok := p.panes.(interface{ UseRouteAnchor(string) }); ok {
		anchored.UseRouteAnchor(p.anchor)
	}
}

func (p deletePanePreflight) Preflight(ctx context.Context, registry coremetadata.Registry, plan deletePlan) (paneLiveDeletePlan, error) {
	return p.panes.preflight(ctx, registry, plan)
}
