package projmux

import (
	"context"
	"slices"

	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// ReadDeletionRecords reads the deletion records from the Client's captured
// StateDir: the deletions that were asked for and the rows of Agents projmux
// removed by itself (Via automatic, no actor uids). With an AgentUID it returns
// the rows that have that Agent among Targets or Affected; the actor is not
// matched, and a row that names nothing is returned only without an AgentUID.
//
// It takes no lock, creates nothing and observes no Registry, provider or tmux
// state. A missing file is empty. A line that does not decode or has another
// schema version counts toward Skipped. Unknown string values are returned as
// they are. A file that cannot be read is an error with no partial result.
// Cancellation is checked before and after the synchronous read.
func (c *Client) ReadDeletionRecords(ctx context.Context, request core.ReadRecordsRequest) (core.DeletionRecords, error) {
	if err := c.admitRecordRead(ctx); err != nil {
		return core.DeletionRecords{}, err
	}
	records, skipped, err := store.ReadDeletionRecords(c.paths.StateDir)
	if err != nil {
		return core.DeletionRecords{}, err
	}
	if err := ctx.Err(); err != nil {
		return core.DeletionRecords{}, err
	}
	out := core.DeletionRecords{Skipped: skipped}
	for _, record := range records {
		if request.AgentUID != "" && !deletionNames(record, request.AgentUID) {
			continue
		}
		public := core.DeletionRecord{SchemaVersion: record.SchemaVersion, At: record.At,
			Operation: record.Operation, OperationID: record.OperationID, Via: string(record.Via),
			Actor: publicRecordActor(record.Actor), Reason: record.Reason}
		for _, target := range record.Targets {
			public.Targets = append(public.Targets, core.DeletionRecordTarget{Kind: target.Kind, UID: target.UID, Name: target.Name})
		}
		for _, affected := range record.Affected {
			public.Affected = append(public.Affected, core.DeletionAffected{Kind: affected.Kind, UID: affected.UID, Name: affected.Name, Action: affected.Action})
		}
		out.Records = append(out.Records, public)
	}
	return out, nil
}

// ReadTerminationRecords reads the post-exit evidence journal from the Client's
// captured StateDir, with the read behavior of ReadDeletionRecords. Rows carry
// no schema version; a row whose known fields all hold zero values counts toward
// Skipped. It judges nothing: a row is evidence that was delivered, not the
// Agent's state.
func (c *Client) ReadTerminationRecords(ctx context.Context, request core.ReadRecordsRequest) (core.TerminationRecords, error) {
	if err := c.admitRecordRead(ctx); err != nil {
		return core.TerminationRecords{}, err
	}
	receipts, skipped, err := store.ReadTerminationReceipts(c.paths.StateDir)
	if err != nil {
		return core.TerminationRecords{}, err
	}
	if err := ctx.Err(); err != nil {
		return core.TerminationRecords{}, err
	}
	out := core.TerminationRecords{Skipped: skipped}
	for _, receipt := range receipts {
		if request.AgentUID == "" || receipt.AgentUID == request.AgentUID {
			out.Records = append(out.Records, *publicAgentTermination(&receipt))
		}
	}
	return out, nil
}

// ReadAgentLifecycleRecords reads the recorded stops, resumes and relaunches
// from the Client's captured StateDir, with the read behavior of
// ReadDeletionRecords. With an AgentUID it returns the rows that acted on that
// Agent; the actor is not matched.
func (c *Client) ReadAgentLifecycleRecords(ctx context.Context, request core.ReadRecordsRequest) (core.AgentLifecycleRecords, error) {
	if err := c.admitRecordRead(ctx); err != nil {
		return core.AgentLifecycleRecords{}, err
	}
	records, skipped, err := store.ReadAgentLifecycleRecords(c.paths.StateDir)
	if err != nil {
		return core.AgentLifecycleRecords{}, err
	}
	if err := ctx.Err(); err != nil {
		return core.AgentLifecycleRecords{}, err
	}
	out := core.AgentLifecycleRecords{Skipped: skipped}
	for _, record := range records {
		if request.AgentUID != "" && record.Agent.UID != request.AgentUID {
			continue
		}
		public := core.AgentLifecycleRecord{SchemaVersion: record.SchemaVersion, At: record.At,
			Phase: string(record.Phase), Operation: record.Operation, OperationID: record.OperationID, Via: record.Via,
			Actor:  publicRecordActor(record.Actor),
			Agent:  core.AgentLifecycleAgent{UID: record.Agent.UID, Name: record.Agent.Name},
			Before: core.AgentLifecycleRun{PaneUID: record.Before.PaneUID, Generation: record.Before.Generation},
			Result: record.Result, Reason: record.Reason}
		if record.After != nil {
			public.After = &core.AgentLifecycleRun{PaneUID: record.After.PaneUID, Generation: record.After.Generation}
		}
		out.Records = append(out.Records, public)
	}
	return out, nil
}

func (c *Client) admitRecordRead(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.pathsErr
}

func deletionNames(record store.DeletionRecord, agentUID string) bool {
	return slices.ContainsFunc(record.Targets, func(target store.DeletionTarget) bool { return target.UID == agentUID }) ||
		slices.ContainsFunc(record.Affected, func(affected store.DeletionAffected) bool { return affected.UID == agentUID })
}

func publicRecordActor(actor store.DeletionActor) core.RecordActor {
	return core.RecordActor{AgentUID: actor.AgentUID, PaneUID: actor.PaneUID, Basis: actor.Basis}
}
