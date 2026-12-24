package projmux

import (
	"context"

	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/services/resources"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// deletedProcessPane answers what a direct resume or relaunch finds for an
// Agent whose headless Pane row was deleted. With commit it puts a restorable
// row back and returns the reloaded registry; without it, as on a DryRun, the
// registry returned carries the row in memory only.
func (c *Client) deletedProcessPane(ctx context.Context, reg metadata.Registry, agentUID string, commit bool) (metadata.Registry, mutationruntime.DeletedProcessPane, error) {
	path := store.PathFor(c.paths.StateDir)
	projected, state := mutationruntime.ProjectDeletedProcessPane(reg, path, agentUID)
	if state != mutationruntime.DeletedProcessPaneRestorable || !commit {
		return projected, state, nil
	}
	if err := ctx.Err(); err != nil {
		return reg, state, err
	}
	if err := mutationruntime.RestoreDeletedProcessPane(path, agentUID); err != nil {
		return reg, state, resumeRefusal(err)
	}
	reloaded, err := resources.Load(c.paths)
	if err != nil {
		return reg, state, resourceRefusal(err)
	}
	return reloaded, state, nil
}

// deletedProcessPaneRefusal is the refusal for an Agent that records a deleted
// headless Pane which no retirement evidence can restore.
func deletedProcessPaneRefusal(reg metadata.Registry, agentUID string) error {
	err := mutationruntime.DeletedProcessPaneRefusal(reg, agentUID)
	return &Refusal{Code: Code(mutationruntime.ProcessResumeNotResumable), AgentUID: agentUID, message: err.Error(), cause: err}
}
