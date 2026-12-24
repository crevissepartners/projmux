package app

import (
	"context"
	"strings"

	"github.com/crevissepartners/projmux/internal/cli"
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
	if err := mutationruntime.RestoreDeletedProcessPane(context.Background(), c.messagePaths.registryPath, agentUID); err != nil {
		return registry, state, MapMetadataError(err)
	}
	reloaded, err := c.loadRegistry()
	if err != nil {
		return registry, state, MapMetadataError(err)
	}
	return reloaded, state, nil
}

// refuseResumeBeforeRestore refuses, with the wording of the resume itself, a
// request that cannot run on the restored process Pane whatever the Registry
// holds. Later refusals, such as a missing provider binary, can still leave the
// restored Offline row behind.
func refuseResumeBeforeRestore(flags resourceQueryFlags, projected coremetadata.Registry, agentUID, model, effort string, dialogueReplyOnly, waitForPeer bool, prompt []string) error {
	mode, err := resolveLifecycleProjection("agent resume", flags.output)
	if err != nil {
		return usageError(err.Error())
	}
	if mode == cli.OutputModePaneID {
		return usageError("agent resume: process agents do not have a pane-id output")
	}
	if waitForPeer && (len(prompt) > 0 || dialogueReplyOnly) {
		return usageError("agent resume: --wait-for-peer cannot be combined with a prompt or --dialogue-reply-only")
	}
	if dialogueReplyOnly {
		return usageError("agent resume: process agents do not support --dialogue-reply-only")
	}
	agent, ok := projected.Agent(agentUID)
	if !ok {
		return nil
	}
	if !waitForPeer && agent.Spec.Provider == aiModeClaude && strings.TrimSpace(strings.Join(prompt, " ")) == "" {
		return usageError("agent resume: process Claude requires -- <prompt>; stream-json emits init only after the first user frame")
	}
	return requireLaunchOptions("agent resume", agent.Spec.Provider, model, effort, false, "nothing was changed")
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
