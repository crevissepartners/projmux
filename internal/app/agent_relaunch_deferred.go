package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// Only same-location Claude relaunch calls this consumer. Host transfer keeps
// its own prompt requirement and never enters the deferred claim path.
func (c *agentCommand) startDeferredRelaunch(ctx context.Context, cancel context.CancelFunc, candidate processResumeCandidate, request agentRelaunchRequest, recipe processRelaunchRecipe, launch processRelaunchLaunch, result agentRelaunchResult, stdout, stderr io.Writer) (returnErr error) {
	record, err := c.planDeferredRelaunchRecord(candidate, recipe, launch, true)
	if err != nil {
		return err
	}
	woke, err := c.endSleepClaim(ctx, record.Agent, &candidate)
	if err != nil {
		return err
	}
	defer func() { returnErr = sleepEnded(woke, record.Agent, returnErr) }()
	// Acquire uses the same guard and identity checks as ordinary deferred resume.
	claim, err := c.claimDeferredProcessAgent(ctx, c.processRelaunchResumeOptions(record.Agent), true)
	if err != nil {
		return err
	}
	defer func() { _ = claim.Close() }()
	var previous *deferredLaunchRecord
	if detachedRelaunchSession(ctx) != nil {
		previous, err = c.readDeferredLaunch(record.Agent)
		if err != nil {
			return err
		}
	}
	if err = c.commitDeferredRelaunch(ctx, claim, candidate, record); err != nil {
		if detachedRelaunchSession(ctx) != nil {
			return errors.Join(err, claim.Close(), c.rollbackDetachedRelaunchClaim(record, previous))
		}
		return err
	}
	result.SettingsApplication = frozenAgentSettingsApplication(record, true)
	// An SDK Prepare request freezes the same ownerless recipe as the typed
	// in-process consumer; every other detached request keeps its waiting claim.
	session := detachedRelaunchSession(ctx)
	if session != nil && !request.prepare {
		return session.finishClaim(ctx, cancel, c, claim, record, previous, result, request)
	}
	if c.hostTransferResult != nil {
		refuse := func(cause error) error {
			if session != nil {
				return errors.Join(cause, c.rollbackDetachedRelaunchClaim(record, previous))
			}
			return cause
		}
		// Prepared has no child, waiter or standby claimant. A Close failure
		// remains a failure; it cannot be acknowledged as successful preparation.
		if err = claim.Close(); err != nil {
			return refuse(err)
		}
		// A detached session has no admission bridge to remove.
		if (session == nil && !c.hostTransferResult.stopAdmission()) || ctx.Err() != nil || c.hostTransferContext.Err() != nil {
			return refuse(context.Canceled)
		}
		result.Phase = coremetadata.PhaseOffline
		result.NewPaneUID = record.Retired.Binding.PaneUID
		c.hostTransferResult.Result = result
		c.hostTransferResult.Prepared = processPreparedProjection(record)
		if session != nil {
			// The SDK reports Prepared as finishClaim reports a waiting claim.
			c.hostTransferResult.Result.Outcome = personaOutcomeResumed
			if result.Restart {
				c.hostTransferResult.Result.Outcome = personaOutcomeRestarted
			}
			proof := preparedResumeProjection(candidate, record)
			c.hostTransferResult.proof = &proof
			c.hostTransferResult.rollback = func() error { return c.rollbackDetachedRelaunchClaim(record, previous) }
		}
		return nil
	}
	output := stdout
	if request.json {
		output = stderr
	}
	if _, err = fmt.Fprintf(output, "agent uid:%s pane uid:%s runtime=process foreground=claimed\n", record.Agent, record.Retired.Binding.PaneUID); err != nil {
		return err
	}
	writeAgentFirstInputNotice(stderr, !request.json)
	writeRelaunchLifecycleNotices(stderr, request)
	processStartStdinEOF(ctx, cancel)
	claim.stderr = stderr
	owned, err := claim.WaitPeer(ctx)
	if err != nil {
		if owned.Handle == nil && errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	changed, controls, attention, err := owned.resumeSynchronization(c.rebind.create)
	if err != nil {
		return owned.fail(err)
	}
	result.Outcome = personaOutcomeResumed
	if recipe.restart.running {
		result.Outcome = personaOutcomeRestarted
	}
	result.SettingsApplication = owned.settingsApplication
	result.NewPaneUID = owned.Binding.Pane
	if err = writeAgentRelaunchResult(stdout, request, result); err != nil {
		return owned.fail(err)
	}
	if _, err = fmt.Fprintf(stderr, "agent uid:%s pane uid:%s runtime=process foreground=owned\n", owned.Binding.Agent, owned.Binding.Pane); err != nil {
		return owned.fail(err)
	}
	// stdin is already watched above; the owner loop remains the B1 Wait path.
	return runProcessRelaunchOwner(ctx, cancel, &owned, processRelaunchSynchronization{changed, controls, attention}, nil)
}

func (c *agentCommand) commitDeferredRelaunch(ctx context.Context, claim *deferredProcessClaim, candidate processResumeCandidate, record *deferredLaunchRecord) error {
	unlock, err := lockDeferredClaim(claim.path)
	if err != nil {
		return err
	}
	defer unlock()
	if err = c.checkDeferredClaim(record.Agent, claim); err != nil {
		return err
	}
	reg, err := c.loadRegistry()
	if err != nil {
		return err
	}
	agent, found := reg.Agent(record.Agent)
	pane, ambiguous := processResumePane(reg, record.Agent)
	if !found || ambiguous || pane == nil || !processResumeRecordEqual(pane.Status.ProcessSession, &candidate.Record) || !reflect.DeepEqual(agent.Spec, candidate.Agent.Spec) || !reflect.DeepEqual(agent.Metadata.Annotations, candidate.Agent.Metadata.Annotations) {
		return deferredRefused("relaunch source changed before configuration commit")
	}
	current, err := c.readDeferredLaunch(record.Agent)
	if err != nil {
		return err
	}
	if deferredLaunchDigest(current) != claim.launchDigest {
		return deferredRefused("replacement launch changed before commit")
	}
	if err = writeDeferredState(c.deferredStatePath("deferred-launches", record.Agent), record); err != nil {
		return err
	}
	// A crash between these writes is repaired only by the exact old/new proof.
	if err = c.reconcileDeferredLaunch(ctx, record, c.processResumeHostLost); err != nil {
		return err
	}
	if err = c.carryDeferredInput(claim); err != nil {
		return err
	}
	return c.reclaimDeferredInput(claim.record)
}

func (c *agentCommand) planDeferredRelaunchRecord(candidate processResumeCandidate, recipe processRelaunchRecipe, launch processRelaunchLaunch, deferred bool) (*deferredLaunchRecord, error) {
	files, err := deferredLaunchFiles(launch.command.Args)
	if err != nil {
		return nil, err
	}
	planned := coremetadata.Registry{Agents: []coremetadata.Agent{candidate.Agent.Clone()}}
	mutator := c.rebind.create.store.mutator()
	if err = launch.settings.record(&planned, mutator, candidate.Agent.Metadata.UID); err != nil {
		return nil, err
	}
	if err = recipe.guidance.record(&planned, mutator, candidate.Agent.Metadata.UID); err != nil {
		return nil, err
	}
	if err = recipe.links.record(&planned, mutator, candidate.Agent.Metadata.UID); err != nil {
		return nil, err
	}
	updated, _ := planned.Agent(candidate.Agent.Metadata.UID)
	if deferred {
		updated.Spec.Workspace = recipe.workspace
	}
	command := launch.command
	command.Env = nil
	return &deferredLaunchRecord{Version: 1, Agent: candidate.Agent.Metadata.UID, Retired: *candidate.Record.Clone(), HostLost: candidate.HostLost, OldSpec: candidate.Agent.Spec, NewSpec: updated.Spec, OldAnnotations: candidate.Agent.Metadata.Annotations, NewAnnotations: updated.Metadata.Annotations, Command: command, Files: files, Model: recipe.restart.settings.resolution.New.Model.Value, Effort: recipe.restart.settings.resolution.New.Effort.Value}, nil
}
