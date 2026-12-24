package app

import (
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// deletedProcessPane answers what a direct `agent resume` or `agent relaunch`
// finds for an Agent whose headless Pane row was deleted. With commit it puts a
// restorable row back and returns the reloaded registry; without it, as on a
// dry run, the registry returned carries the row in memory only.
func (c *agentCommand) deletedProcessPane(registry coremetadata.Registry, agentUID string, commit bool) (coremetadata.Registry, mutationruntime.DeletedProcessPane, error) {
	projected, state := mutationruntime.ProjectDeletedProcessPane(registry, c.messagePaths.registryPath, agentUID)
	if state != mutationruntime.DeletedProcessPaneRestorable || !commit {
		return projected, state, nil
	}
	if err := mutationruntime.RestoreDeletedProcessPane(c.messagePaths.registryPath, agentUID); err != nil {
		return registry, state, MapMetadataError(err)
	}
	reloaded, err := c.loadRegistry()
	if err != nil {
		return registry, state, MapMetadataError(err)
	}
	return reloaded, state, nil
}

// previewingDeletedProcessPane returns a per-call copy whose registry reads
// carry agentUID's restorable row, so a dry run plans as the real run would.
func (c *agentCommand) previewingDeletedProcessPane(agentUID string) *agentCommand {
	view := *c
	view.loadRegistry = func() (coremetadata.Registry, error) {
		registry, err := c.loadRegistry()
		if err != nil {
			return registry, err
		}
		projected, _ := mutationruntime.ProjectDeletedProcessPane(registry, c.messagePaths.registryPath, agentUID)
		return projected, nil
	}
	return &view
}
