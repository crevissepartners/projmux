package app

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// freezeDeferredClaudeLaunch is a fixture: it freezes a Claude deferred launch
// without a first input, so tests can drive the frozen-launch engine that
// relaunch preparation and peer waits use. An existing plan is validated and
// returned unchanged.
func (c *agentCommand) freezeDeferredClaudeLaunch(ctx context.Context, opts processAgentResumeOptions) (agentHostTransferResult, error) {
	if c.rebind == nil || c.rebind.create == nil {
		return agentHostTransferResult{}, errors.New("agent resume: process resume creator is not configured")
	}
	if opts.Prompt != (processResumeFirstFrame{}) || opts.claim != nil {
		return agentHostTransferResult{}, errors.New("agent resume: preparation requires no first input or claim")
	}
	if err := ctx.Err(); err != nil {
		return agentHostTransferResult{}, err
	}
	request, err := newProcessAgentResumeRequest(opts)
	if err != nil {
		return agentHostTransferResult{}, err
	}
	candidate, err := c.processResumeCandidate(request)
	if err != nil {
		return agentHostTransferResult{}, err
	}
	if candidate.Record.Provider != aiModeClaude {
		return agentHostTransferResult{}, errors.New("agent resume: no-firstinput preparation requires Claude")
	}
	candidate, prepared, err := c.prepareDeferredLaunch(ctx, candidate, opts)
	if err != nil {
		return agentHostTransferResult{}, err
	}
	if prepared != nil {
		if _, err = c.frozenDeferredCommand(candidate, prepared); err != nil {
			return agentHostTransferResult{}, err
		}
		if err = ctx.Err(); err != nil {
			return agentHostTransferResult{}, err
		}
		return agentHostTransferResult{State: agentProcessPrepared, Result: agentRelaunchResult{AgentUID: candidate.Agent.Metadata.UID, PaneUID: candidate.Pane.Metadata.UID, NewPaneUID: candidate.Pane.Metadata.UID, Provider: aiModeClaude, CurrentHost: "process", TargetHost: "process", Action: "resume", Phase: coremetadata.PhaseOffline, SettingsApplication: frozenAgentSettingsApplication(prepared, true)}, Prepared: processPreparedProjection(prepared)}, nil
	}
	reg, err := c.loadRegistry()
	if err != nil {
		return agentHostTransferResult{}, err
	}
	call := *c
	call.processResumeHostLost = opts.allowHostLost && candidate.HostLost != nil
	source, found := reg.Agent(candidate.Agent.Metadata.UID)
	sourcePane, ambiguous := processResumePane(reg, candidate.Agent.Metadata.UID)
	if !found || ambiguous || sourcePane == nil || !processResumeRecordEqual(sourcePane.Status.ProcessSession, &candidate.Record) || !reflect.DeepEqual(source.Spec, candidate.Agent.Spec) || !reflect.DeepEqual(source.Metadata.Annotations, candidate.Agent.Metadata.Annotations) || (candidate.HostLost != nil && !reflect.DeepEqual(sourcePane.Status.Activation.Process, candidate.HostLost)) {
		return agentHostTransferResult{}, deferredRefused("preparation source changed")
	}
	result, err := call.runOwnedProcessRelaunch(ctx, reg, source.Clone(), agentRelaunchRequest{agentRef: "uid:" + candidate.Agent.Metadata.UID, model: opts.Model, effort: opts.Effort})
	if err != nil && call.processResumeHostLost && !strings.HasPrefix(err.Error(), processResumeRefused+":") && !strings.HasPrefix(err.Error(), processResumeNotResumable+":") && !strings.HasPrefix(err.Error(), processResumeOwned+":") {
		err = fmt.Errorf("%s: %w", processResumeRefused, err)
	}
	if err == nil {
		result.Result.Action = "resume"
	}
	return result, err
}
