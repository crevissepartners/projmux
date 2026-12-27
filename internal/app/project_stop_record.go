package app

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/crevissepartners/projmux/internal/cli"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// recordingProjectStop wraps the headless half of `stop project` with the
// lifecycle records of each Agent it is about to stop: a `requested` line
// before its deadline starts, and a `settled` line by what stop confirmed. The
// Agents are the ones the stop itself chose, so the lines name the generations
// it acts on. The caller is judged once for the whole command. Only the command
// records; the SDK and the UI surfaces that share the executor do not.
func (c *projectLifecycleCommand) recordingProjectStop(stop projectProcessStopper, stderr io.Writer) projectProcessStopper {
	return func(ctx context.Context, store *resourceStore, projectUID string) ([]cli.ReceiptResource, error) {
		var settle func([]cli.ReceiptResource)
		ctx = mutationruntime.ObserveProjectStopTargets(ctx, func(registry coremetadata.Registry, targets []mutationruntime.ProjectProcessStopTarget) {
			settle = c.requestProjectStop(store, registry.Clone(), targets, stderr)
		})
		ctx = mutationruntime.ObserveProjectStopUnrecorded(ctx, func(err error) {
			_, _ = fmt.Fprintf(stderr, "agents are stopped, but the explicit stop mark was not recorded: %s\n", strings.ReplaceAll(err.Error(), "\n", "; "))
		})
		stopped, err := stop(ctx, store, projectUID)
		if settle != nil {
			settle(stopped)
		}
		return stopped, err
	}
}

// requestProjectStop writes the `requested` lines and returns what writes the
// `settled` ones. A record that cannot be written costs one stderr line for the
// whole command.
func (c *projectLifecycleCommand) requestProjectStop(store *resourceStore, registry coremetadata.Registry, targets []mutationruntime.ProjectProcessStopTarget, stderr io.Writer) func([]cli.ReceiptResource) {
	if store == nil || store.stateDir == nil {
		return nil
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
			Agent:         intmetadata.AgentLifecycleTarget{UID: target.Agent.Metadata.UID, Name: target.Agent.Metadata.Name},
			Before:        agentLifecycleRun(registry, target.Agent.Metadata.UID),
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
