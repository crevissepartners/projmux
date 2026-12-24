package projmux

import (
	"context"
	"errors"

	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/services/resources"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// deletedProcessPane answers what a direct resume or relaunch finds for an
// Agent whose headless Pane row was deleted. It writes nothing: a restorable row
// is carried by the returned registry in memory only.
func (c *Client) deletedProcessPane(reg metadata.Registry, agentUID string) (metadata.Registry, mutationruntime.DeletedProcessPane) {
	return mutationruntime.ProjectDeletedProcessPane(reg, store.PathFor(c.paths.StateDir), agentUID)
}

// commitDeletedProcessPane writes a restorable row back, right before the first
// effect of a resume or relaunch that found it. An Agent that holds a Pane row is
// left as it is. Evidence that no longer restores the row refuses, and ctx bounds
// the wait for the Registry lock.
func (c *Client) commitDeletedProcessPane(ctx context.Context, agentUID string) error {
	reg, err := resources.Load(c.paths)
	if err != nil {
		return resourceRefusal(err)
	}
	if len(reg.PanesOf(agentUID)) != 0 {
		return nil
	}
	_, err = mutationruntime.RestoreDeletedProcessPane(ctx, store.PathFor(c.paths.StateDir), agentUID)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, processhost.ErrResumeRefused):
		return &Refusal{Code: Code(mutationruntime.ProcessResumeNotResumable), AgentUID: agentUID, message: err.Error(), cause: err}
	case ctx.Err() != nil && errors.Is(err, ctx.Err()):
		return err
	}
	return resumeRefusal(err)
}

// deletedProcessPaneRefusal is the refusal for an Agent that records a deleted
// headless Pane which no retirement evidence can restore.
func deletedProcessPaneRefusal(reg metadata.Registry, agentUID string) error {
	err := mutationruntime.DeletedProcessPaneRefusal(reg, agentUID)
	return &Refusal{Code: Code(mutationruntime.ProcessResumeNotResumable), AgentUID: agentUID, message: err.Error(), cause: err}
}
