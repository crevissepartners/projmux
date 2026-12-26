package app

import (
	"context"
	"io"
	"slices"
	"time"

	"github.com/crevissepartners/projmux/internal/cli"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// recordingProjectStop wraps the headless half of `stop project` with the
// lifecycle records of each Agent it is about to stop: a `requested` line
// before stop runs, so before its deadline starts, and a `settled` line by what
// stop confirmed. The caller is judged once for the whole command. Only the
// command records; the SDK and the UI surfaces that share the executor do not.
func (c *projectLifecycleCommand) recordingProjectStop(stop projectProcessStopper, stderr io.Writer) projectProcessStopper {
	return func(ctx context.Context, store *resourceStore, projectUID string) ([]cli.ReceiptResource, error) {
		settle := c.requestProjectStop(store, projectUID, stderr)
		stopped, err := stop(ctx, store, projectUID)
		settle(stopped)
		return stopped, err
	}
}

// requestProjectStop writes the `requested` lines and returns what writes the
// `settled` ones. A record that cannot be written costs one stderr line for the
// whole command.
func (c *projectLifecycleCommand) requestProjectStop(store *resourceStore, projectUID string, stderr io.Writer) func([]cli.ReceiptResource) {
	nothing := func([]cli.ReceiptResource) {}
	if store == nil || store.stateDir == nil {
		return nothing
	}
	// A Registry that cannot be read is the stop's own refusal to make.
	registry, err := store.load()
	if err != nil {
		return nothing
	}
	targets := runningProjectProcessAgents(registry, projectUID)
	if len(targets) == 0 {
		return nothing
	}
	sources := c.actorSources
	sources.lookupEnv = c.lookupEnv
	if sources.runner == nil && c.switcher != nil && c.switcher.tmuxRunner != nil {
		sources.runner = c.switcher.tmuxRunner
	}
	actor := sources.observe(&registry)
	write := func(record intmetadata.AgentLifecycleRecord) {
		if !intmetadata.RecordAgentLifecycle(store.stateDir, record, stderr) {
			stderr = nil
		}
	}
	records := make([]intmetadata.AgentLifecycleRecord, 0, len(targets))
	for _, target := range targets {
		record := intmetadata.AgentLifecycleRecord{
			SchemaVersion: intmetadata.AgentLifecycleRecordSchemaVersion,
			Operation:     intmetadata.AgentLifecycleStop,
			Via:           intmetadata.AgentLifecycleViaCLI,
			Actor:         actor,
			Agent:         intmetadata.AgentLifecycleTarget{UID: target.agent.Metadata.UID, Name: target.agent.Metadata.Name},
			Before:        agentLifecycleRun(registry, target.agent.Metadata.UID),
			Reason:        lifecycleReasonStopProject,
		}
		// A missing operation id is reported by the writer.
		record.OperationID, _ = newCreateOperationID()
		records = append(records, record)
		record.Phase, record.At = intmetadata.AgentLifecycleRequested, time.Now().UTC()
		write(record)
	}
	return func(stopped []cli.ReceiptResource) {
		after, err := store.load()
		for _, record := range records {
			record.Phase, record.At, record.Result = intmetadata.AgentLifecycleSettled, time.Now().UTC(), intmetadata.AgentLifecycleFailed
			if slices.ContainsFunc(stopped, func(resource cli.ReceiptResource) bool { return resource.UID == record.Agent.UID }) {
				record.Result = intmetadata.AgentLifecycleSucceeded
			}
			run := intmetadata.AgentLifecycleRun{}
			if err == nil {
				run = agentLifecycleRun(after, record.Agent.UID)
			}
			record.After = &run
			write(record)
		}
	}
}
