package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/version"
)

// Text is the exact provider input. Peer callers supply the existing serialized
// untrusted coordination content; resume never promotes it to operator input.
type processResumeFirstFrame = mutationruntime.ProcessResumeFirstFrame
type processResumeScope struct{ Project, Window selector.Ref }
type processAgentResumeOptions struct {
	managedBase         *mutationruntime.ManagedCodexBase
	Agent               selector.Ref
	Scope               processResumeScope
	Prompt              processResumeFirstFrame
	Model, Effort       string
	promptPartsPrepared bool // relaunch already froze its prompt-part recipe.
	allowHostLost       bool // Explicit CLI resume and private consumers opt in.
	requireHostLost     bool // Only a detached SDK resume with HostLost=require sets this.
	// tellsCaller is set when somebody reads this resume's notices. Only then may
	// it go ahead without agent guidance or link rules it cannot read; the wake of
	// a detached claim has no reader and keeps to the recorded snapshots.
	tellsCaller bool
	claim       *deferredProcessClaim
}
type processAgentResumeRequest struct{ options processAgentResumeOptions }
type processAgentResumeResult struct {
	settingsApplication     *agentSettingsApplication
	candidateRefused        bool
	Binding                 processhost.Binding
	Handle                  processOwnedHandle
	Previous                processResumePrevious
	owner                   processAgentCreateResult
	previousRecord          *coremetadata.ProcessSessionRecord
	previousActivation      *coremetadata.ProcessActivation
	previousAnnotations     map[string]string
	reservedSettings        *agentSettingsLaunch
	settingsReady           bool
	deferredSynchronization *processResumeSynchronization
	// initLimit lengthens the wait for Claude's init; zero keeps the host's.
	initLimit time.Duration
	// inputHandedOff means the provider may have the first frame, so a failure
	// after it is not a refusal.
	inputHandedOff bool
}

func newProcessAgentResumeRequest(opts processAgentResumeOptions) (processAgentResumeRequest, error) {
	if opts.Agent == (selector.Ref{}) {
		return processAgentResumeRequest{}, usageError("agent resume requires one Agent reference")
	}
	for _, ref := range []struct {
		value selector.Ref
		kind  coremetadata.Kind
	}{{opts.Agent, coremetadata.KindAgent}, {opts.Scope.Project, coremetadata.KindProject}, {opts.Scope.Window, coremetadata.KindWindow}} {
		if err := validateProcessResumeRef(ref.value, ref.kind); err != nil {
			return processAgentResumeRequest{}, err
		}
	}
	switch opts.Prompt.Kind {
	case "":
		if opts.Prompt.Text != "" {
			return processAgentResumeRequest{}, fmt.Errorf("%s: %w: first frame has no kind", processResumeRefused, processhost.ErrResumeRefused)
		}
	case "user":
		if strings.TrimSpace(opts.Prompt.Text) == "" {
			return processAgentResumeRequest{}, usageError("agent resume: a user first frame requires a nonempty prompt")
		}
	case "peer":
		var content claudeProviderCoordinationContent
		if json.Unmarshal([]byte(opts.Prompt.Text), &content) != nil || content.Kind != "projmux-coordination" || content.Authority != "untrusted-coordination-only" || content.MessageRef == "" {
			return processAgentResumeRequest{}, fmt.Errorf("%s: %w: peer first frame requires existing untrusted coordination content", processResumeRefused, processhost.ErrResumeRefused)
		}
	default:
		return processAgentResumeRequest{}, fmt.Errorf("%s: %w: unsupported first frame kind", processResumeRefused, processhost.ErrResumeRefused)
	}
	return processAgentResumeRequest{options: opts}, nil
}

func (c *agentCommand) processResumeCandidate(request processAgentResumeRequest) (processResumeCandidate, error) {
	candidate, _, err := c.readProcessResumeCandidate(request)
	return candidate, err
}

// A candidate refusal is read-only, but can certify no effects only when the
// caller knows this read preceded planning, reconciliation and reservation.
func (c *agentCommand) readProcessResumeCandidate(request processAgentResumeRequest) (processResumeCandidate, bool, error) {
	reg, err := c.loadRegistry()
	if err != nil {
		return processResumeCandidate{}, false, MapMetadataError(err)
	}
	candidate, err := mutationruntime.ResolveProcessResumeCandidate(reg, c.resumeCandidateRequest(request.options))
	return candidate, errors.Is(err, processhost.ErrResumeRefused) || errors.Is(err, processhost.ErrStale), MapMetadataError(err)
}

// resumeCandidateRequest keeps only the claim holder's check in this package;
// the rest of the resolution is shared with readers outside it.
func (c *agentCommand) resumeCandidateRequest(opts processAgentResumeOptions) mutationruntime.ProcessResumeCandidateRequest {
	return mutationruntime.ProcessResumeCandidateRequest{
		Agent:         opts.Agent,
		Project:       opts.Scope.Project,
		Window:        opts.Scope.Window,
		AllowHostLost: opts.allowHostLost,
		RegistryPath:  c.messagePaths.registryPath,
		ReadIdentity:  c.readProcessIdentity(),
		CheckClaim:    func(uid string) error { return c.checkDeferredClaim(uid, opts.claim) },
		Reload:        c.loadRegistry,
	}
}

// resumeProcessAgent never creates a new Agent or replacement conversation.
// Kernel liveness and provider preparation stay outside the Registry lock; the
// reservation rechecks the exact old durable record before replacing generation.
func (c *agentCommand) resumeProcessAgent(ctx context.Context, request processAgentResumeRequest) (processAgentResumeResult, error) {
	var result processAgentResumeResult
	candidate, refused, err := c.readProcessResumeCandidate(request)
	if err != nil {
		result.candidateRefused = refused
		return result, err
	}
	if request.options.requireHostLost {
		if err = mutationruntime.RequireHostLostCandidate(candidate); err != nil {
			return result, err
		}
	}
	if candidate.Record.Provider == aiModeClaude && request.options.Prompt.Kind == "" {
		return result, fmt.Errorf("%s: %w: Claude stream resume requires an explicit first frame", processResumeRefused, processhost.ErrResumeRefused)
	}
	if c.rebind == nil || c.rebind.create == nil {
		return result, errors.New("process-host-unavailable: process resume creator is not configured")
	}
	creator := c.rebind.create
	state, err := creator.store.stateDir()
	if err != nil {
		return result, err
	}
	path := intmetadata.PathFor(state)
	// Prove retirement before reserving or preparing a provider. A terminal
	// attention badge alone grants no authority to replace another binding.
	var endedAttention []processhost.Binding
	if candidate.Record.Provider == aiModeCodex {
		endedAttention, err = checkResumeAttention(path, candidate.Record)
		if err != nil {
			return result, err
		}
	}
	candidate, deferredLaunch, err := c.prepareDeferredLaunch(ctx, candidate, request.options)
	if err != nil {
		return result, err
	}
	var plan processhost.Command
	var config processhost.CodexConfig
	var settingsPlan agentSettingsLaunch
	if deferredLaunch != nil {
		plan, err = c.frozenDeferredCommand(candidate, deferredLaunch)
	} else {
		plan, config, settingsPlan, err = c.planProcessResume(candidate, request.options)
	}
	if err != nil {
		return result, err
	}
	operation, err := newCreateOperationID()
	if err != nil {
		return result, err
	}
	generation, err := creator.mintGeneration()
	if err != nil {
		return result, err
	}
	b := processSchemaBinding(candidate.Record.Binding)
	b.Host, b.Generation, b.Operation = operation, generation, operation
	if err = c.reserveProcessResume(ctx, candidate, settingsPlan, b, request.options.claim, deferredLaunch); err != nil {
		return result, err
	}
	if candidate.HostLost != nil {
		removeHostLostLease(path, *candidate.HostLost)
	}
	result = c.processResumeResult(candidate, b, path)
	if request.options.claim != nil {
		result.initLimit = deferredClaimInitLimit
	}
	if deferredLaunch == nil {
		result.previousAnnotations = maps.Clone(candidate.Agent.Metadata.Annotations)
		result.reservedSettings = &settingsPlan
	}
	links := settingsPlan.unread.links
	links.project = settingsPlan.projectGuidance
	result.owner.Notices = append(processPromptNotices(candidate.Agent.Metadata.Name, links, settingsPlan.unread.guidance), managedBaseFallbackNotices(settingsPlan)...)
	result.owner.endedAttention = endedAttention
	var managedOwner managedCodexBaseOwner
	if settingsPlan.managedBase != nil {
		if managedOwner, err = captureManagedCodexBaseOwner(path, b); err != nil {
			return result, errors.Join(err, result.restoreReservation())
		}
	}
	if err = result.startProcessResume(ctx, creator, plan, config, request.options.Prompt); err != nil {
		if result.hasNoChild() {
			err = errors.Join(err, result.restoreReservation())
		}
		if deferredLaunch != nil {
			err = result.fail(err)
			err = errors.Join(err, c.finishDeferredLaunch(deferredLaunch, result, false))
		}
		return result, fmt.Errorf("%s: %w: %w", processResumeRefused, processhost.ErrResumeRefused, err)
	}
	if deferredLaunch != nil {
		changed, controls, attention, syncErr := result.resumeSynchronization(creator)
		if syncErr != nil {
			err = result.fail(syncErr)
			return result, errors.Join(err, c.finishDeferredLaunch(deferredLaunch, result, false))
		}
		result.deferredSynchronization = &processResumeSynchronization{changed, controls, attention}
		if err = c.finishDeferredLaunch(deferredLaunch, result, true); err != nil {
			err = result.fail(err)
			return result, errors.Join(err, c.finishDeferredLaunch(deferredLaunch, result, false))
		}
	}
	if settingsPlan.managedBase != nil {
		if err = recordManagedCodexBase(path, settingsPlan.managedBase, managedOwner, result.owner.codexEndpoint, false); err != nil {
			return result, err
		}
	}
	result.settingsApplication = processResumeSettingsApplication(candidate, settingsPlan, plan, deferredLaunch)
	return result, nil
}

func (c *agentCommand) reserveProcessResume(ctx context.Context, candidate processResumeCandidate, settings agentSettingsLaunch, binding processhost.Binding, claim *deferredProcessClaim, prepared ...*deferredLaunchRecord) (returnErr error) {
	if claim == nil {
		woke, err := c.endSleepClaim(ctx, binding.Agent, &candidate)
		if err != nil {
			return err
		}
		defer func() { returnErr = sleepEnded(woke, binding.Agent, returnErr) }()
	}
	unlock, lockErr := lockDeferredClaim(c.deferredClaimPath(binding.Agent))
	if lockErr != nil {
		return lockErr
	}
	defer unlock()
	if err := c.checkDeferredClaim(binding.Agent, claim); err != nil {
		return err
	}
	if candidate.Record.Provider == aiModeClaude && (len(prepared) == 0 || prepared[0] == nil) {
		current, err := c.readDeferredLaunch(binding.Agent)
		if err != nil {
			return err
		}
		if current != nil {
			return deferredRefused("prepared launch changed")
		}
	}
	if err := c.admitDeferredInput(claim); err != nil {
		return err
	}
	if len(prepared) > 0 && prepared[0] != nil {
		if err := c.prepareDeferredAttempt(candidate, binding, prepared[0]); err != nil {
			return err
		}
	}
	state, err := c.rebind.create.store.stateDir()
	if err != nil {
		return err
	}
	update := func(fn func(*coremetadata.Registry) error) error {
		_, err := c.rebind.create.store.update(fn)
		return err
	}
	// Reservation has no live provider init evidence. A legacy missing ref is
	// bound by the next verified init/snapshot/Wait, never by reserved IDs.
	err = updateProcessAgentSession(intmetadata.PathFor(state), binding, nil, true, false, update, func(reg *coremetadata.Registry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if candidate.HostLost == nil {
			if err := processResumeRefusal(*reg, binding.Agent, false); err != nil {
				return err
			}
		}
		record, recipe := processPlanCurrent(*reg, binding.Agent, candidate)
		if !record {
			return fmt.Errorf("%s: %w: recorded generation changed", processResumeRefused, processhost.ErrResumeRefused)
		}
		if !recipe {
			return fmt.Errorf("%s: %w: resume recipe changed", processResumeRefused, processhost.ErrResumeRefused)
		}
		mutator := c.rebind.create.store.mutator()
		if candidate.HostLost != nil {
			if err := reserveHostLostResume(reg, candidate, metadataProcessBinding(binding), c.readProcessIdentity(), mutator); err != nil {
				return err
			}
		} else if err := mutator.ReserveProcessResume(reg, candidate.Record.Binding, metadataProcessBinding(binding)); err != nil {
			return err
		}
		return settings.record(reg, mutator, binding.Agent)
	})
	return err
}

func (c *agentCommand) processResumeResult(candidate processResumeCandidate, binding processhost.Binding, path string) processAgentResumeResult {
	owner := processAgentCreateResult{Binding: binding, Provider: candidate.Record.Provider, registryPath: path, Created: createResult{kind: coremetadata.KindAgent, uid: binding.Agent, name: candidate.Agent.Metadata.Name, windowUID: binding.Window}}
	if reg, err := c.rebind.create.store.snapshot(); err == nil {
		if project, ok := reg.Project(binding.Project); ok {
			owner.Created.projectName = project.Metadata.Name
		}
		if window, ok := reg.Window(binding.Window); ok {
			owner.Created.windowName = window.Metadata.Name
		}
	}
	return processAgentResumeResult{Binding: binding, Previous: candidate.Previous, previousActivation: candidate.HostLost, owner: owner, previousRecord: candidate.Record.Clone()}
}

func (r *processAgentResumeResult) startProcessResume(ctx context.Context, creator *createCommand, plan processhost.Command, config processhost.CodexConfig, frame processResumeFirstFrame) error {
	ctx, r.owner.stopRecorder = newProcessOwnerStop(ctx, r.owner.registryPath, r.Binding)
	// Codex was checked before its reservation. Claude starts beside a run nobody
	// can prove ended, so it only learns which records it may drop.
	if r.owner.Provider == aiModeClaude {
		r.owner.endedAttention, _ = checkResumeAttention(r.owner.registryPath, *r.previousRecord)
	}
	executable, err := creator.processCreateExecutable()
	if err != nil {
		return err
	}
	supervisorEnv, err := creator.processCreateSupervisorEnvironment(plan.Env, r.Binding, r.owner.registryPath)
	if err != nil {
		return err
	}
	host, err := processhost.NewHost(r.Binding.Host, processhost.Command{Path: executable, Args: []string{"internal", "process-host-supervisor"}, Env: supervisorEnv}, creator.processCreateTransactions(r.owner.registryPath), processhost.DefaultLimits())
	if err != nil {
		return err
	}
	launch := processhost.Launch{Binding: r.Binding, Command: plan}
	old := processResumeSessionRecord(*r.previousRecord)
	if r.owner.Provider == aiModeClaude {
		err = r.startClaudeResume(ctx, host, launch, old, frame)
	} else {
		err = r.startCodexResume(ctx, host, launch, config, old, frame)
	}
	r.owner.Handle = r.Handle
	return err
}

func (r *processAgentResumeResult) startClaudeResume(ctx context.Context, host *processhost.Host, launch processhost.Launch, old processhost.SessionRecord, frame processResumeFirstFrame) error {
	launch.InitLimit = r.initLimit
	handle, err := startProcessClaude(ctx, host, launch, r.owner.registryPath, &processClaudeResumeLaunch{Record: old, Turn: r.Binding.Operation + "-resume", Prompt: frame.Text})
	if handle != nil {
		r.Handle = handle
	}
	r.settingsReady = err == nil
	r.inputHandedOff = err == nil || errors.Is(err, processhost.ErrResumeInputUnknown)
	return err
}

func (r *processAgentResumeResult) startCodexResume(ctx context.Context, host *processhost.Host, launch processhost.Launch, config processhost.CodexConfig, old processhost.SessionRecord, frame processResumeFirstFrame) error {
	launch.Spawned = processCodexCreateSpawn(r.owner.registryPath, r.Binding)
	publish := launch.Spawned.Publish
	launch.Spawned.Publish = func(ctx context.Context, handle *processhost.Handle) error {
		if err := publish(ctx, handle); err != nil {
			return err
		}
		// Birth is now durable, so even initialization failure and its actual
		// Wait leave attention on the same generation as the Registry.
		store := newProcessAttentionStore(filepath.Dir(filepath.Dir(r.owner.registryPath)))
		return store.activate(r.Binding, aiModeCodex, r.owner.endedAttention...)
	}
	endpoint, err := startProcessCodex(ctx, host, launch, config, r.owner.registryPath, &old)
	r.owner.codexEndpoint = endpoint
	if endpoint != nil && endpoint.handle != nil {
		r.Handle = endpoint.handle
	}
	if err != nil || frame.Kind == "" {
		r.settingsReady = err == nil
		return err
	}
	// Preparation applied the thread settings; later observation or first-turn
	// delivery errors must not roll that recipe back.
	r.settingsReady = true
	snapshot, err := r.Handle.Observe(r.Binding)
	if err != nil {
		return err
	}
	// Resume can already have opened a goal continuation on the bound thread.
	// Deliver the first frame to that exact turn, or start one while idle.
	deliver := endpoint.handle.DeliverUserTurn
	if frame.Kind == "user" {
		// Only the operator's own text may register a goal; a peer's never does.
		deliver = endpoint.handle.OperatorDeliver
	}
	delivery, err := deliver(ctx, processhost.Authority{Binding: r.Binding, Connection: snapshot.Connection, Session: snapshot.Session}, r.Binding.Operation+"-resume", frame.Text)
	// Only an explicit server refusal proves that a written frame was not taken.
	r.inputHandedOff = err == nil || (delivery.WriteAttempted && !codexappserver.IsResponseError(err))
	return err
}

// A failed Start can return a handle before any child exists. Only exact
// observation with PID zero admits restoration; the writer also fences birth.
func (r *processAgentResumeResult) hasNoChild() bool {
	if r.Handle == nil {
		return true
	}
	snapshot, err := r.Handle.Observe(r.Binding)
	return err == nil && snapshot.PID == 0
}

func (r *processAgentResumeResult) restoreReservation() error {
	if r.previousRecord == nil {
		return nil
	}
	_, _, err := intmetadata.NewStore(r.owner.registryPath).UpdateConvergent(func(reg *coremetadata.Registry) error {
		if r.reservedSettings != nil {
			if err := r.checkReservedRecipe(reg); err != nil {
				return err
			}
		}
		var err error
		if r.previousActivation != nil {
			err = intmetadata.DefaultMutator().RestoreProcessHostLostResume(reg, metadataProcessBinding(r.Binding), *r.previousRecord, *r.previousActivation)
		} else {
			err = intmetadata.DefaultMutator().RestoreProcessResume(reg, metadataProcessBinding(r.Binding), *r.previousRecord)
		}
		if err != nil {
			return err
		}
		if r.reservedSettings != nil {
			agent, _ := reg.Agent(r.Binding.Agent)
			agent.Metadata.Annotations = maps.Clone(r.previousAnnotations)
		}
		return nil
	})
	if err == nil {
		r.previousRecord = nil
	}
	return err
}

func (r *processAgentResumeResult) checkReservedRecipe(reg *coremetadata.Registry) error {
	expected := reg.Clone()
	agent, found := expected.Agent(r.Binding.Agent)
	if !found {
		return processhost.ErrStale
	}
	agent.Metadata.Annotations = maps.Clone(r.previousAnnotations)
	if err := r.reservedSettings.record(&expected, intmetadata.DefaultMutator(), r.Binding.Agent); err != nil {
		return err
	}
	agent, _ = expected.Agent(r.Binding.Agent)
	current, _ := reg.Agent(r.Binding.Agent)
	if !reflect.DeepEqual(current.Metadata.Annotations, agent.Metadata.Annotations) {
		return errors.New("resume annotations changed; previous recipe restoration refused")
	}
	return nil
}

// A born startup failure retains its actual Wait and conversation history.
// Only its unchanged recipe can be restored after exact child retirement.
func (r *processAgentResumeResult) restoreFailedStartSettings() error {
	if r.reservedSettings == nil || r.settingsReady {
		return nil
	}
	binding := metadataProcessBinding(r.Binding)
	if !r.owner.waitRecorded || !coremetadata.MatchesProcessWait(binding, r.owner.waitReceipt) {
		return errors.New("cannot restore resume recipe before exact actual Wait")
	}
	activation, err := mutationruntime.ReadProcessRetirement(r.owner.registryPath, binding, r.owner.waitReceipt)
	if err != nil {
		return err
	}
	if !processIdentityAbsent(activation.Child, localipc.Process) {
		return errors.New("cannot restore resume recipe before exact child retirement")
	}
	_, _, err = intmetadata.NewStore(r.owner.registryPath).UpdateConvergent(func(reg *coremetadata.Registry) error {
		agent, found := reg.Agent(r.Binding.Agent)
		pane, present := reg.Pane(r.Binding.Pane)
		if !found || !present || agent.Status.Phase != coremetadata.PhaseOffline || !pane.Status.Activation.IsZero() || pane.Status.ProcessSession == nil || pane.Status.ProcessSession.Binding != binding || !coremetadata.SameProcessWait(agent.Status.LastTermination, r.owner.waitReceipt) || !coremetadata.SameProcessWait(pane.Status.LastTermination, r.owner.waitReceipt) {
			return processhost.ErrStale
		}
		if err := r.checkReservedRecipe(reg); err != nil {
			return err
		}
		agent.Metadata.Annotations = maps.Clone(r.previousAnnotations)
		return nil
	})
	return err
}

func processResumeSessionRecord(record coremetadata.ProcessSessionRecord) processhost.SessionRecord {
	session := record.SessionID
	if record.Provider == aiModeCodex {
		session = record.ThreadID
	}
	out := processhost.SessionRecord{Provider: record.Provider, Binding: processSchemaBinding(record.Binding), Session: session, Connection: record.ConnectionID, Turn: record.TurnID}
	for _, q := range record.Pending {
		out.Pending = append(out.Pending, processhost.RecordedControl{ID: q.ID, Kind: q.Kind, Connection: q.ConnectionID, Session: q.SessionID, Turn: q.TurnID})
	}
	return out
}

func processResumeRecordEqual(a, b *coremetadata.ProcessSessionRecord) bool {
	return mutationruntime.ProcessResumeRecordEqual(a, b)
}

// processPlanCurrent reports whether the Registry still holds what a resume or
// relaunch was planned against: the recorded generation, and the Agent's
// settings. Ending a sleep claim and reserving the next generation both ask it.
func processPlanCurrent(reg coremetadata.Registry, uid string, planned processResumeCandidate) (record, recipe bool) {
	pane, _ := processResumePane(reg, uid)
	agent, found := reg.Agent(uid)
	record = pane != nil && processResumeRecordEqual(pane.Status.ProcessSession, &planned.Record)
	recipe = found && reflect.DeepEqual(agent.Spec, planned.Agent.Spec) && reflect.DeepEqual(agent.Metadata.Annotations, planned.Agent.Metadata.Annotations)
	return record, recipe
}

func (c *agentCommand) planProcessResume(candidate processResumeCandidate, opts processAgentResumeOptions) (processhost.Command, processhost.CodexConfig, agentSettingsLaunch, error) {
	var config processhost.CodexConfig
	var settingsPlan agentSettingsLaunch
	ai, ok := c.ai.(*aiCommand)
	if !ok {
		return processhost.Command{}, config, settingsPlan, errors.New("process-host-unavailable: process resume launcher is not configured")
	}
	provider := candidate.Record.Provider
	if err := ai.RequireAgentEnabled(provider); err != nil {
		return processhost.Command{}, config, settingsPlan, err
	}
	workspace := candidate.Agent.Spec.Workspace
	if workspace.CWD == "" {
		return processhost.Command{}, config, settingsPlan, fmt.Errorf("%s: %w: recorded workspace is unavailable", processResumeRefused, processhost.ErrResumeRefused)
	}
	registry, err := c.loadRegistry()
	if err != nil {
		return processhost.Command{}, config, settingsPlan, MapMetadataError(err)
	}
	project, ok := registry.Project(candidate.Record.Binding.ProjectUID)
	if !ok {
		return processhost.Command{}, config, settingsPlan, processhost.ErrStale
	}
	resolver := c.resolveWorkspace
	if resolver == nil {
		resolver = resolveAgentWorkspaceFor
	}
	workspace, err = resolver("agent resume", registry, *project, provider, workspace.CWD, workspace.AdditionalWritableRoots)
	if err != nil {
		return processhost.Command{}, config, settingsPlan, err
	}
	var projectGuidance projectGuidanceLaunch
	if provider == aiModeClaude && !opts.promptPartsPrepared {
		projectGuidance = ai.loadProjectGuidance(*project, candidate.Agent.Metadata.Annotations)
	}
	request := agentSettingsRequest{managedCodexBase: provider == aiModeCodex, projectUID: project.Metadata.UID, model: opts.Model, effort: opts.Effort, source: "resume"}
	if projectGuidance.active && projectGuidance.unavailable == nil {
		request.projectGuidance = &projectGuidance.digest
	}
	settingsPlan, err = ai.ResolveAgentSettingsRequest(provider, candidate.Agent.Metadata.Annotations, request)
	settingsPlan.projectGuidance = projectGuidance
	if err != nil {
		return processhost.Command{}, config, settingsPlan, err
	}
	if provider == aiModeClaude && settingsPlan.instructionsErr != nil {
		return processhost.Command{}, config, settingsPlan, settingsPlan.instructionsErr
	}
	settingsPlan = settingsPlan.writeSnapshot()
	if provider != aiModeCodex && settingsPlan.snapshotErr != nil {
		return processhost.Command{}, config, settingsPlan, settingsPlan.snapshotErr
	}
	if provider == aiModeClaude && opts.tellsCaller {
		settingsPlan.unread = ai.unreadablePromptParts(project.Metadata.UID)
	}
	annotations := projectGuidance.resumeLaunchAnnotations(settingsPlan.launchAnnotations(candidate.Agent.Metadata.Annotations))
	annotations = settingsPlan.unread.guidance.resumeLaunchAnnotations(settingsPlan.unread.links.resumeLaunchAnnotations(annotations))
	model := settingsPlan.resolution.New.Model.Value
	effort := annotations[coremetadata.AnnotationAgentEffort]
	if err := requireLaunchOptions("agent resume", provider, model, effort, "nothing was changed"); err != nil {
		return processhost.Command{}, config, settingsPlan, err
	}
	var settings string
	var policy codexappserver.ThreadPolicy
	if provider == aiModeCodex {
		_, policy, err = c.rebind.create.codexResumeProfile(annotations, project.Metadata.UID)
	} else {
		_, _, settings, policy, err = ai.resumeProfileSettings(provider, annotations, project.Metadata.UID)
	}
	if err != nil {
		return processhost.Command{}, config, settingsPlan, err
	}
	if provider == aiModeClaude {
		persona, unavailable := ai.resumePersonaSnapshot(provider, annotations)
		if unavailable != nil {
			return processhost.Command{}, config, settingsPlan, unavailable
		}
		// A recorded snapshot of the rules or the guidance that is gone is told and
		// left out the same way; one of the Project instructions still refuses.
		instructions, err := ai.resumeProjectSystemPromptFile(provider, annotations, persona)
		var projectPart *mutationruntime.ProjectGuidanceUnavailable
		if err != nil && (!opts.tellsCaller || errors.As(err, &projectPart)) {
			return processhost.Command{}, config, settingsPlan, err
		}
		if err != nil {
			settingsPlan.unread.links = projectLinksLaunch{active: true, unavailable: err}
		}
		instructions, err = ai.resumeGuidanceSystemPromptFile(provider, annotations, instructions)
		if err != nil && !opts.tellsCaller {
			return processhost.Command{}, config, settingsPlan, err
		}
		if err != nil {
			settingsPlan.unread.guidance = agentGuidanceLaunch{active: true, unavailable: err}
		}
		command, err := ai.PlanProcessClaudeCommand(workspace, processClaudeLaunchOptions{Model: model, Effort: effort, SettingsFile: settings, InstructionsFile: instructions})
		if err == nil {
			command.Args = append(claudeResumeSnapshotArgs(provider, annotations), command.Args...)
		}
		return command, config, settingsPlan, err
	}
	path := ai.findAgentBinary(provider)
	if path == "" {
		return processhost.Command{}, config, settingsPlan, errors.New(ai.missingAgentRunnerMessage(provider))
	}
	if provider != aiModeCodex {
		return processhost.Command{}, config, settingsPlan, errors.New("process-provider-unsupported: process resume requires Claude or Codex")
	}
	command, err := processhost.CodexCommand(path, workspace.CWD, ai.processCreateEnvironment(), nil)
	managed := opts.managedBase
	var baseErr error
	if managed == nil {
		managed, baseErr = ai.sharedGuidance().PlanManagedCodexBase(*project, candidate.Agent.Metadata.UID, candidate.Agent.Metadata.Annotations, settingsPlan.shared(), true)
	}
	if baseErr != nil {
		return processhost.Command{}, config, settingsPlan, baseErr
	}
	settingsPlan.managedBase = managed
	config = processhost.CodexConfig{Version: version.String(), Roots: slices.Clone(workspace.AdditionalWritableRoots), Settings: codexappserver.ThreadSettings{ManagedInstructions: managed.Instructions, Model: model, Effort: effort, Policy: policy}}
	return command, config, settingsPlan, err
}

func validateProcessResumeRef(ref selector.Ref, kind coremetadata.Kind) error {
	if ref == (selector.Ref{}) {
		return nil
	}
	if ref.Kind != kind || (ref.UID == "") == (ref.Name == "") {
		return usageError(fmt.Sprintf("agent resume: %s requires one typed name or UID reference", kind))
	}
	raw := ref.Name
	if ref.UID != "" {
		raw = selector.UIDPrefix + ref.UID
	}
	parsed, err := selector.ParseRef(kind, raw)
	if err != nil {
		return MapMetadataError(err)
	}
	if parsed.UID != ref.UID || parsed.Name != ref.Name {
		return usageError(fmt.Sprintf("agent resume: %s typed reference changes meaning when parsed", kind))
	}
	return nil
}
