package app

import (
	"context"
	"strings"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/cli"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// deletedProcessPane answers what a direct `agent resume` or `agent relaunch`
// finds for an Agent whose headless Pane row was deleted. It writes nothing: a
// restorable row is carried by the returned registry in memory only.
func (c *agentCommand) deletedProcessPane(registry coremetadata.Registry, agentUID string) (coremetadata.Registry, mutationruntime.DeletedProcessPane) {
	return mutationruntime.ProjectDeletedProcessPane(registry, c.messagePaths.registryPath, agentUID)
}

// commitDeletedProcessPane writes back the row of an Agent deletedProcessPane
// found restorable and returns the committed registry. Only the transaction
// judges the evidence: what was read earlier does not decide here, so evidence
// gone since then refuses instead of leaving the Agent to the tmux path. The
// registry is not read again, so a row deleted right after the transaction does
// not turn the Agent into a tmux one either: the process path refuses it.
func (c *agentCommand) commitDeletedProcessPane(agentUID string) (coremetadata.Registry, error) {
	registry, err := mutationruntime.RestoreDeletedProcessPane(context.Background(), c.messagePaths.registryPath, agentUID)
	if err != nil {
		return coremetadata.Registry{}, MapMetadataError(err)
	}
	return registry, nil
}

// refuseResumeBeforeRestore refuses, with the wording of the resume itself, a
// request that cannot run on the restored process Pane whatever the Registry
// holds. Later refusals, such as a missing provider binary, can still leave the
// restored Offline row behind.
func refuseResumeBeforeRestore(flags resourceQueryFlags, projected coremetadata.Registry, agentUID, model, effort string, waitForPeer bool, prompt []string) error {
	mode, err := resolveLifecycleProjection("agent resume", flags.output)
	if err != nil {
		return usageError(err.Error())
	}
	if mode == cli.OutputModePaneID {
		return usageError("agent resume: process agents do not have a pane-id output")
	}
	if waitForPeer && len(prompt) > 0 {
		return usageError("agent resume: --wait-for-peer cannot be combined with a prompt")
	}
	agent, ok := projected.Agent(agentUID)
	if !ok {
		return nil
	}
	if !waitForPeer && agent.Spec.Provider == aiModeClaude && strings.TrimSpace(strings.Join(prompt, " ")) == "" {
		return usageError("agent resume: process Claude requires -- <prompt>; stream-json emits init only after the first user frame")
	}
	if aiprovider.IsACP(agent.Spec.Provider) && waitForPeer {
		return usageError("agent resume: " + acpLabel(agent.Spec.Provider) + " does not support --wait-for-peer")
	}
	return (mutationruntime.AgentInputFields{}).RequireLaunchValues("agent resume", model, effort, "nothing was changed")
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
