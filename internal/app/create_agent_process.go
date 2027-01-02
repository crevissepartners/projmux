package app

import (
	"context"
	"errors"
	"fmt"
	"github.com/crevissepartners/projmux/internal/aiprovider"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"time"

	"github.com/crevissepartners/projmux/internal/cli"
	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/notify"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/hooks"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// The CLI and SDK use the same validated, owned creation request.
type processAgentCreateOptions = mutationruntime.ProcessAgentCreateOptions
type processAgentCreateRequest struct{ options processAgentCreateOptions }

// Owner lifetime, actual Wait and plain user turns are shared; answer writers
// remain private to each provider's typed control bridge.
type processOwnedHandle interface {
	Observe(processhost.Binding) (processhost.Snapshot, error)
	Events(processhost.Binding, uint64) ([]processhost.Event, processhost.Snapshot, error)
	Wait(context.Context, processhost.Binding) (processhost.Snapshot, error)
	Stop(processhost.Binding) error
	Turn(context.Context, processhost.Authority, string, string) error
}

type processAgentCreateResult struct {
	// Notices disclose optional prompt parts omitted by this launch.
	Notices       []string
	Created       createResult
	createdWindow bool
	outputWindow  bool
	Binding       processhost.Binding
	// endedAttention names runs whose attention records this one drops.
	endedAttention []processhost.Binding
	Handle         processOwnedHandle
	Provider       string
	codexEndpoint  *codexProcessEndpoint
	registryPath   string
	// reservedActivation is the Agent activation that the reservation wrote: an
	// initial task makes it pending before any provider exists.
	reservedActivation coremetadata.AgentActivation
	waitReceipt        *coremetadata.TerminationEvidence
	waitRecorded       bool
	recorded           *processRecordedSnapshot
	// lockTimeout is the last snapshot record's ErrLockTimeout.
	lockTimeout error
	creator     creatorRecord
	// generationChecks spaces owned Wait generation checks; zero is the default.
	generationChecks processGenerationSchedule
	stopRecorder     *processOwnerStopRecorder
}

func newProcessAgentCreateRequest(opts processAgentCreateOptions) (processAgentCreateRequest, error) {
	req, err := mutationruntime.NewProcessAgentCreateRequest(opts)
	return processAgentCreateRequest{options: req.Options}, err
}

type processClaudeLaunchOptions struct{ Model, Effort, InstructionsFile, SettingsFile string }

// Every newly planned headless Claude launch explicitly selects auto. Deferred
// launches freeze this argument with the rest of their immutable recipe.
const processClaudePermissionMode = mutationruntime.ProcessClaudePermissionMode

// Process launch uses the same provider grammar and resolved setting files as
// tmux. The initial task travels over stream input, never the provider argv.
// Headless permission policy is shared by create, resume and relaunch callers.
func (c *aiCommand) PlanProcessClaudeCommand(workspace coremetadata.AgentWorkspace, opts processClaudeLaunchOptions) (processhost.Command, error) {
	path := c.findAgentBinary(aiModeClaude)
	if path == "" {
		return processhost.Command{}, fmt.Errorf("%s", c.missingAgentRunnerMessage(aiModeClaude))
	}
	args, err := providerLaunchArgs(aiModeClaude, workspace, nil)
	if err != nil {
		return processhost.Command{}, err
	}
	resolved := append(claudeLaunchOptionArgs(opts.Model, opts.Effort, opts.InstructionsFile), claudeSettingsArgs(opts.SettingsFile)...)
	resolved = append(resolved, "--permission-mode", processClaudePermissionMode)
	resolved = append(resolved, args...)
	env := c.processCreateEnvironment()
	prepend := filepath.Dir(path)
	hasPath := false
	for i, value := range env {
		if strings.HasPrefix(value, "PATH=") {
			hasPath = true
			env[i] = "PATH=" + prepend + string(os.PathListSeparator) + strings.TrimPrefix(value, "PATH=")
		}
	}
	if !hasPath {
		env = append(env, "PATH="+prepend)
	}
	return processhost.ClaudeCommand(path, workspace.CWD, env, resolved)
}

type processAgentCreatePlan struct {
	project   coremetadata.Project
	window    coremetadata.Window
	workspace coremetadata.AgentWorkspace
	flags     resourceCreateFlags
	command   processhost.Command
}

type processClaudeCommandPlanner interface {
	PlanProcessClaudeCommand(coremetadata.AgentWorkspace, processClaudeLaunchOptions) (processhost.Command, error)
}

// startProcessAgent is the shared typed creation entry. Provider and filesystem
// preparation happens before the pure Registry reservation transaction.
func (c *createCommand) startProcessAgent(ctx context.Context, request processAgentCreateRequest) (processAgentCreateResult, error) {
	plan, err := c.planProcessAgent(request.options)
	if err != nil {
		return processAgentCreateResult{}, err
	}
	stateDir, err := c.store.stateDir()
	if err != nil {
		return processAgentCreateResult{}, err
	}
	operation, err := newCreateOperationID()
	if err != nil {
		return processAgentCreateResult{}, err
	}
	generation, err := c.mintGeneration()
	if err != nil {
		return processAgentCreateResult{}, err
	}
	result, err := c.reserveProcessAgent(ctx, plan, request.options, operation, generation)
	if err != nil {
		return result, err
	}
	path := intmetadata.PathFor(stateDir)
	result.registryPath = path
	ctx, result.stopRecorder = newProcessOwnerStop(ctx, path, result.Binding)
	if notice := plan.flags.projectLinks.notice(result.Created.name); notice != "" {
		result.Notices = append(result.Notices, notice)
	}
	executable, err := c.processCreateExecutable()
	if err != nil {
		return result, err
	}
	supervisorEnv, err := c.processCreateSupervisorEnvironment(plan.command.Env, result.Binding, path)
	if err != nil {
		return result, err
	}
	transactions := c.processCreateTransactions(path)
	host, err := processhost.NewHost(result.Binding.Host, processhost.Command{Path: executable, Args: []string{"internal", "process-host-supervisor"}, Env: supervisorEnv}, transactions, processhost.DefaultLimits())
	if err != nil {
		return result, err
	}
	launch := processhost.Launch{Binding: result.Binding, Command: plan.command}
	if aiprovider.IsACP(result.Provider) {
		cfg := acpConfig(result.Provider, plan.flags, result.Binding.Agent)
		var handle *processhost.AntigravityHandle
		handle, err = startProcessAntigravity(ctx, host, launch, cfg, path, nil)
		if handle != nil {
			result.Handle = handle
		}
	} else if result.Provider == aiModeCodex {
		launch.Spawned = processCodexCreateSpawn(path, result.Binding)
		cfg := processCodexCreateConfig(plan, result.Binding.Agent)
		paths, pathsErr := c.processCreatePaths()
		if pathsErr != nil {
			return result, pathsErr
		}
		managed, prepareErr := mutationruntime.PrepareManagedCodexBase(paths, result.Binding.Agent, cfg.Settings.ManagedInstructions.Base, nil, errors.Join(plan.flags.agentGuidance.unavailable, plan.flags.projectLinks.unavailable, plan.flags.projectLinks.project.unavailable))
		if prepareErr != nil {
			return result, prepareErr
		}
		cfg.Settings.ManagedInstructions = managed.Instructions
		managed.Instructions.Legacy = false
		managedOwner, captureErr := captureManagedCodexBaseOwner(path, result.Binding)
		if captureErr != nil {
			return result, captureErr
		}
		result.codexEndpoint, err = startProcessCodex(ctx, host, launch, cfg, path, nil)
		if err == nil {
			err = recordManagedCodexBase(path, managed, managedOwner, result.codexEndpoint, true)
		}
		if result.codexEndpoint != nil && result.codexEndpoint.handle != nil {
			result.Handle = result.codexEndpoint.handle
		}
	} else {
		var handle *processhost.Handle
		handle, err = startProcessClaude(ctx, host, launch, path, nil)
		if handle != nil {
			result.Handle = handle
		}
	}
	return result, err
}

func (c *createCommand) planProcessAgent(opts processAgentCreateOptions) (processAgentCreatePlan, error) {
	var plan processAgentCreatePlan
	if c.agents == nil || c.store == nil || c.store.stateDir == nil {
		return plan, errors.New("process creator is not configured")
	}
	flags := processCreateFlags(opts)
	registry, err := c.store.snapshot()
	if err != nil {
		return plan, err
	}
	plan.project, plan.window, err = resolveProcessCreateScope(registry, opts)
	if err != nil {
		return plan, err
	}
	flags.profileProjectUID = plan.project.Metadata.UID
	provider, err := c.resolveCreateProvider(canonicalCreateAgent, "", flags)
	if err != nil {
		return plan, err
	}
	if err = mutationruntime.RequireProcessProvider(provider); err != nil {
		return plan, err
	}
	flags.provider = provider
	if err = c.agents.RequireAgentEnabled(provider); err != nil {
		return plan, err
	}
	if err = c.resolveCreateProfile(canonicalCreateAgent, provider, &flags); err != nil {
		return plan, err
	}
	if err = c.refuseMissingRoot(plan.project); err != nil {
		return plan, err
	}
	resolver := c.resolveWorkspace
	if resolver == nil {
		resolver = resolveAgentWorkspace
	}
	plan.workspace, err = resolver(registry, plan.project, provider, flags.cwd, flags.addDirs)
	if err != nil {
		return plan, err
	}
	plan.flags = flags
	err = c.prepareProcessCreateLaunch(&plan, provider)
	return plan, err
}

func processCreateFlags(opts processAgentCreateOptions) resourceCreateFlags {
	flags := resourceCreateFlags{host: "process", name: opts.Name, provider: opts.Provider, providerSet: opts.Provider != "", model: opts.Model, effort: opts.Effort, cwd: opts.CWD, cwdSet: opts.CWD != "", addDirs: opts.AddDirs, persona: opts.Persona, profile: opts.Profile, payload: opts.Payload}
	if opts.Instructions != "" {
		flags.persona = opts.Instructions
		flags.personaOption = "instructions"
	} else if opts.Persona != "" {
		flags.personaOption = "persona"
	}
	for key, value := range opts.Labels {
		flags.labels = append(flags.labels, key+"="+value)
	}
	return flags
}

func (c *createCommand) prepareProcessCreateLaunch(plan *processAgentCreatePlan, provider string) error {
	flags := &plan.flags
	if aiprovider.IsACP(provider) {
		if err := (mutationruntime.AgentInputFields{}).RequireLaunchValues(canonicalCreateAgent, flags.model, flags.effort, "nothing was created"); err != nil {
			return err
		}
	} else if err := requireClaudeLaunchOptions(canonicalCreateAgent, provider, *flags); err != nil {
		return err
	}
	if flags.persona != "" {
		launch, err := c.prepareProcessPersona(flags.persona, flags.personaOption)
		if err != nil {
			return err
		}
		flags.personaLaunch = launch
	}
	if err := c.prepareProfileSettings(canonicalCreateAgent, provider, flags); err != nil {
		return err
	}
	if aiprovider.IsACP(provider) {
		return c.prepareACPLaunch(plan, provider)
	}
	c.prepareProjectLinks(provider, plan.project, flags)
	c.prepareProcessAgentGuidance(flags)
	if provider == aiModeCodex {
		return c.prepareProcessCodexLaunch(plan)
	}
	planner, ok := c.agents.(processClaudeCommandPlanner)
	if !ok {
		return errors.New("process Claude launcher is not configured")
	}
	instructions := flags.personaLaunch.snapshot.Path
	if flags.projectLinks.systemPromptFile != "" {
		instructions = flags.projectLinks.systemPromptFile
	}
	if flags.agentGuidance.systemPromptFile != "" {
		instructions = flags.agentGuidance.systemPromptFile
	}
	command, err := planner.PlanProcessClaudeCommand(plan.workspace, processClaudeLaunchOptions{Model: flags.model, Effort: flags.effort, InstructionsFile: instructions, SettingsFile: flags.profileLaunch.settings})
	if err != nil {
		return err
	}
	plan.command = command
	return nil
}

func resolveProcessCreateScope(reg coremetadata.Registry, opts processAgentCreateOptions) (coremetadata.Project, coremetadata.Window, error) {
	return mutationruntime.ResolveProcessCreateScope(reg, opts)
}

func (c *createCommand) reserveProcessAgent(ctx context.Context, plan processAgentCreatePlan, opts processAgentCreateOptions, operation, generation string) (processAgentCreateResult, error) {
	var result processAgentCreateResult
	_, err := c.store.update(func(reg *coremetadata.Registry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		project, window, err := resolveProcessCreateScope(*reg, opts)
		if err != nil {
			return err
		}
		if project.Metadata.UID != plan.project.Metadata.UID || !reflect.DeepEqual(project.Spec, plan.project.Spec) || window.Metadata.UID != plan.window.Metadata.UID {
			return errors.New("process creation scope changed during preparation")
		}
		mutator := c.store.mutator()
		creator, err := c.decideCreator(ctx, canonicalCreateAgent, reg, opts.Creator)
		if err != nil {
			return err
		}
		annotations := plan.flags.agentGuidance.withCreateAnnotation(plan.flags.projectLinks.withCreateAnnotation(withCreateSettingSources(plan.flags, plan.flags.profileLaunch.withAnnotations(withModelAnnotation(plan.flags.model, withEffortAnnotation(plan.flags.effort, plan.flags.personaLaunch.withAnnotations(creator.annotations())))))))
		provider := plan.flags.provider
		if provider == "" {
			provider = aiModeClaude
		}
		agentOpts := coremetadata.CreateAgentOptions{Name: opts.Name, Provider: provider, Labels: opts.Labels, Annotations: annotations, Workspace: plan.workspace, Activation: activationStateForPayload(opts.Payload), OperationID: operation}
		var agent coremetadata.Agent
		var pane coremetadata.Pane
		createdWindow := window.Metadata.UID == ""
		if createdWindow {
			window, agent, pane, err = mutator.CreateProcessWindow(reg, project.Metadata.UID, *opts.NewWindow, agentOpts, coremetadata.ProcessBinding{HostInstanceID: operation, Generation: generation, OperationID: operation})
		} else {
			agent, err = mutator.CreateAgent(reg, window.Metadata.UID, agentOpts)
			if err == nil {
				pane, err = mutator.AttachAgentPane(reg, agent.Metadata.UID, coremetadata.BootstrapPane{Name: derivedAgentPaneName(agent.Metadata.Name), CWD: plan.workspace.CWD, Labels: opts.Labels}, operation)
			}
		}
		if err != nil {
			return err
		}
		creator.forAgent(reg, agent.Metadata.UID).annotatePane(reg, pane)
		binding := processhost.Binding{Host: operation, Project: project.Metadata.UID, Window: window.Metadata.UID, Agent: agent.Metadata.UID, Pane: pane.Metadata.UID, Generation: generation, Operation: operation}
		// CreateProcessWindow reserves the binding atomically with its anchor.
		if !createdWindow {
			if err := mutator.ReserveProcessBinding(reg, metadataProcessBinding(binding)); err != nil {
				return err
			}
		}
		result = processAgentCreateResult{createdWindow: createdWindow, outputWindow: opts.NewWindow != nil && opts.Window == (selector.Ref{}), Created: createResult{kind: coremetadata.KindAgent, uid: agent.Metadata.UID, name: agent.Metadata.Name, projectName: project.Metadata.Name, windowName: window.Metadata.Name, windowUID: window.Metadata.UID}, Binding: binding, Provider: provider, creator: creator, reservedActivation: agent.Status.Activation}
		return nil
	})
	if errors.Is(err, coremetadata.ErrNameConflict) {
		// Keep the cause: the startup handshake reports its code.
		return result, usageErrorFor(err.Error(), err)
	}
	return result, MapMetadataError(err)
}

func (c *createCommand) processCreateTransactions(path string) processhost.Transactions {
	store := intmetadata.NewStore(path)
	current := func(ctx context.Context, b processhost.Binding) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		reg, err := store.LoadReadOnlyReused()
		if err != nil {
			return err
		}
		pane, ok := reg.Pane(b.Pane)
		if !ok || pane.Status.ProcessSession == nil || pane.Status.ProcessSession.Binding != metadataProcessBinding(b) {
			return processhost.ErrStale
		}
		agent, ok := reg.Agent(b.Agent)
		if !ok || agent.Status.PaneRef != b.Pane || (agent.Status.Phase != coremetadata.PhasePending && agent.Status.Phase != coremetadata.PhaseRunning) {
			return processhost.ErrStale
		}
		return nil
	}
	return processhost.Transactions{Reserve: current, Current: current, Commit: func(ctx context.Context, b processhost.Binding, session string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := updateProcessAgentSession(path, b, nil, false, true, nil, func(reg *coremetadata.Registry) error {
			activation, _, ok := reg.CurrentProcessActivation(metadataProcessBinding(b))
			if !ok {
				return processhost.ErrStale
			}
			return intmetadata.DefaultMutator().RecordProcessActivation(reg, activation, session)
		})
		return err
	}}
}

// Unchanged snapshots skip projections; pending store answers still need consumption.
func processSnapshotSynchronizer(changed, unchanged func(processhost.Snapshot) error) func(processhost.Snapshot) error {
	var previous processhost.Snapshot
	seen := false
	return func(snapshot processhost.Snapshot) error {
		if seen && reflect.DeepEqual(previous, snapshot) {
			return unchanged(snapshot)
		}
		if err := changed(snapshot); err != nil {
			return err
		}
		previous, seen = snapshot, true
		return nil
	}
}

// processRecordedSnapshot is the part of a ready snapshot that
// recordProcessSnapshot persists: session identity, current turn, and pending
// control identities.
type processRecordedSnapshot struct {
	State, Session, Connection, Turn string
	Pending                          []coremetadata.ProcessRecordedControl
}

func processRecordedFields(snapshot processhost.Snapshot) processRecordedSnapshot {
	recorded := processRecordedSnapshot{State: snapshot.State, Session: snapshot.Session, Connection: snapshot.Connection, Turn: snapshot.Turn}
	for _, request := range snapshot.Pending {
		recorded.Pending = append(recorded.Pending, processRecordedControl(request))
	}
	return recorded
}

func processRecordedControl(request processhost.Request) coremetadata.ProcessRecordedControl {
	return coremetadata.ProcessRecordedControl{ID: request.ID, Kind: request.Kind, ConnectionID: request.Connection, SessionID: request.Session, TurnID: request.Turn}
}

// processOwnedRecheck is the owned Wait synchronization window. Handle changes
// are coalesced into one synchronization per window, as the poll wrote them;
// it also bounds how long a change nobody reports stays unsynchronized: an
// answer another process stores for a pending control, and every change of a
// Handle without change notification.
const processOwnedRecheck = 100 * time.Millisecond

// processSavedControlRetry spaces the synchronizations of an owner with no
// pending control while the last one left something undone.
const processSavedControlRetry = time.Second

// processChangeHandle is an owned Handle that reports its Snapshot changes.
type processChangeHandle interface {
	Changed(processhost.Binding) (<-chan struct{}, error)
}

// waitProcessAgent owns shutdown and persists only actual supervisor Wait.
// It wakes for child exit, the end of ctx, a Handle change (synchronized at
// the end of its coalescing window), and a recheck only while a control is
// pending or the last synchronization left something undone: an idle owner does
// not wake.
// When ctx ends it keeps synchronizing for one more recheck interval and
// synchronizes once more before it stops the provider, as the poll it replaces
// did, so a first turn that has just started still records its conversation.
// Cancellation closes only this Handle's dedicated lifetime.
// A Handle that can check its generation also wakes on a backed-off schedule
// to ask the Registry whether it still holds the generation: only when it does
// not does the owner stop the provider, and then records no Wait for it.
func (r *processAgentCreateResult) waitProcessAgent(ctx context.Context, syncSnapshot func(processhost.Snapshot) error) (processhost.Snapshot, error) {
	return r.waitProcessAgentWithAttention(ctx, syncSnapshot, nil)
}

func (r *processAgentCreateResult) waitProcessAgentWithAttention(ctx context.Context, syncSnapshot func(processhost.Snapshot) error, attention func() error) (processhost.Snapshot, error) {
	if r.Handle == nil {
		return processhost.Snapshot{}, errors.New("process host was not started")
	}
	if r.stopRecorder == nil {
		_, r.stopRecorder = newProcessOwnerStop(ctx, r.registryPath, r.Binding)
	}
	type waitResult struct {
		snapshot processhost.Snapshot
		err      error
	}
	exited := make(chan waitResult, 1)
	waitCtx, cancelWait := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelWait()
	go func() {
		snapshot, err := r.Handle.Wait(waitCtx, r.Binding)
		exited <- waitResult{snapshot, err}
	}()
	changes, _ := r.Handle.(processChangeHandle)
	generations, _ := r.Handle.(processGenerationHandle)
	// One attention write may be in flight. Its bounded IO never holds the
	// owner loop up; snapshot bursts coalesce while it runs. Only a failed
	// projection schedules retries, so a caught-up idle owner stays asleep.
	var attentionDone <-chan error
	var retryAttention <-chan time.Time
	attentionDirty, attentionFailed := false, false
	// These are set while saved questions, saved approvals or anything else
	// wait for another synchronization.
	retryingQuestions, retryingApprovals, retryingUnverified := false, false, false
	var attentionSnapshot processhost.Snapshot
	attentionSeen := false
	startAttention := func() {
		if attention == nil || attentionDone != nil || ctx.Err() != nil {
			return
		}
		attentionDirty, retryAttention = false, nil
		done := make(chan error, 1)
		attentionDone = done
		go func() { done <- attention() }()
	}
	var failure, abandoned error
	var coalesce, recheck, grace, cleanup, check <-chan time.Time
	var changed <-chan struct{}
	var checked chan error
	var interval time.Duration
	// startCheck schedules the next generation check. The check runs beside
	// the loop, so a slow Registry read never delays exit or a stop.
	startCheck := func() {
		if generations != nil {
			interval = r.generationChecks.next(interval)
			check = time.After(interval)
		}
	}
	// An abandoned generation's actual Wait is no receipt (CAS failure).
	finish := func(result waitResult) (processhost.Snapshot, error) {
		if abandoned != nil {
			return result.snapshot, errors.Join(abandoned, failure, result.err)
		}
		reason := diagnostics.OwnerStopOther
		if result.snapshot.Exit != nil {
			reason = diagnostics.OwnerStopProviderExit
		}
		r.stopRecorder.record(reason)
		return r.finishWait(result.snapshot, result.err, failure)
	}
	// subscribe precedes every Observe, so a change after Observe still wakes.
	subscribe := func() (err error) {
		if changes != nil {
			changed, err = changes.Changed(r.Binding)
		}
		return err
	}
	lifetime := ctx.Done()
	// A lifetime that already ended stops at once, without synchronizing.
	ending := ctx.Err() != nil
	dirty := false
	if syncSnapshot != nil && !ending {
		// The first synchronization comes one recheck interval after the
		// ownership line, as the first poll did, so a launch settles before
		// the owner writes; it subscribes then.
		recheck = time.After(processOwnedRecheck)
	}
	if !ending {
		startCheck()
	}
	for {
		select {
		case result := <-exited:
			return finish(result)
		default:
		}
		if dirty {
			// One synchronization covers every change reported so far.
			coalesce = nil
			if err := subscribe(); err != nil {
				return processhost.Snapshot{}, errors.Join(failure, err)
			}
			snapshot, err := r.Handle.Observe(r.Binding)
			if err != nil {
				return snapshot, errors.Join(failure, err)
			}
			dirty, recheck = false, nil
			switch snapshot.State {
			case "stopping", "exited", "unknown":
				// The provider is going away; controls and attention close after
				// its Wait, as when the poll found the child gone first.
				continue
			}
			failure = syncSnapshot(snapshot)
			// Only proof that this run is over stops the provider. A failure
			// that proves nothing decides nothing, and is synchronized again
			// until it succeeds.
			questions, approvals := savedQuestionsRetryable(failure), savedApprovalsUnreadable(failure)
			unverified := failure != nil && (errors.Is(failure, processhost.ErrNotJudged) || !questions && !approvals)
			retry := failure != nil && !processRunEnded(failure)
			if retry || failure == nil {
				if questions != retryingQuestions {
					r.stopRecorder.recordSavedQuestions(failure, !questions)
					retryingQuestions = questions
				}
				if approvals != retryingApprovals {
					r.stopRecorder.recordSavedApprovals(!approvals)
					retryingApprovals = approvals
				}
				if unverified != retryingUnverified {
					r.stopRecorder.recordUnverified(failure, !unverified)
					retryingUnverified = unverified
				}
			}
			// The last synchronization has no next one that would report it.
			if retry && (!unverified || !ending) {
				failure = nil
			}
			if failure == nil && !ending && (!attentionSeen || !reflect.DeepEqual(attentionSnapshot, snapshot)) {
				attentionSnapshot, attentionSeen = snapshot, true
				attentionDirty = true
				if retryAttention == nil {
					startAttention()
				}
			}
			if changes == nil || len(snapshot.Pending) > 0 {
				recheck = time.After(processOwnedRecheck)
			} else if retry {
				recheck = time.After(processSavedControlRetry)
			}
			continue
		}
		if (ending || failure != nil || abandoned != nil) && cleanup == nil {
			reason := diagnostics.OwnerStopOther
			if abandoned != nil {
				reason = diagnostics.OwnerStopGeneration
			} else if ending {
				reason = processContextStopReason(ctx)
			}
			r.stopRecorder.record(reason)
			failure = errors.Join(failure, r.Handle.Stop(r.Binding))
			cleanup = time.After(3*processhost.DefaultLimits().Grace + 2*processhost.DefaultLimits().Write)
			lifetime, changed, coalesce, recheck, grace, check, checked = nil, nil, nil, nil, nil, nil, nil
			attentionDone, retryAttention = nil, nil
		}
		select {
		case result := <-exited:
			return finish(result)
		case <-lifetime:
			lifetime = nil
			if syncSnapshot == nil {
				ending = true
			} else {
				grace = time.After(processOwnedRecheck)
			}
		case <-grace:
			grace, dirty, ending = nil, true, true
		case <-changed:
			changed, coalesce = nil, time.After(processOwnedRecheck)
		case <-coalesce:
			coalesce, dirty = nil, true
		case <-recheck:
			recheck, dirty = nil, true
		case <-check:
			check, checked = nil, make(chan error, 1)
			go func(checked chan<- error) { checked <- r.checkGeneration(waitCtx, generations) }(checked)
		case err := <-checked:
			checked = nil
			if processRunEnded(err) {
				abandoned = fmt.Errorf("%w: %w", errProcessGenerationAbandoned, err)
				continue
			}
			startCheck()
		case err := <-attentionDone:
			attentionDone = nil
			if processRunEnded(err) {
				failure = err
			} else if err != nil {
				if !attentionFailed {
					r.stopRecorder.journal.RecordAttentionSync(r.Binding.Agent, processAttentionErrorKind(err), false)
				}
				attentionFailed = true
				retryAttention = time.After(processAttentionRetryInterval)
			} else {
				if attentionFailed {
					r.stopRecorder.journal.RecordAttentionSync(r.Binding.Agent, "", true)
				}
				attentionFailed = false
				if attentionDirty && !ending {
					startAttention()
				}
			}
		case <-retryAttention:
			retryAttention = nil
			if !ending {
				startAttention()
			}
		case <-cleanup:
			return processhost.Snapshot{}, errors.Join(failure, errors.New("owned process Wait cleanup exceeded its bound"))
		}
	}
}

// finishWait persists an actual Wait; a Wait error is returned with failure.
func (r *processAgentCreateResult) finishWait(snapshot processhost.Snapshot, err, failure error) (processhost.Snapshot, error) {
	if err != nil {
		return snapshot, errors.Join(failure, err)
	}
	return snapshot, errors.Join(failure, r.persistProcessWait(snapshot))
}

func (r *processAgentCreateResult) persistProcessWait(snapshot processhost.Snapshot) error {
	if snapshot.Binding != r.Binding {
		return processhost.ErrStale
	}
	if r.waitRecorded {
		return nil
	}
	receipt, ok := snapshot.Termination(time.Now().UTC())
	if !ok {
		return errors.New("owned supervisor Wait evidence is unavailable")
	}
	if r.waitReceipt == nil {
		r.waitReceipt = receipt.Clone()
	} else {
		receipt = *r.waitReceipt.Clone()
	}
	journal, err := terminationJournalForRegistryPath(r.registryPath)
	if err != nil {
		return err
	}
	// Durability precedes the Registry transaction. If the owner dies between
	// these operations, normal receipt convergence can still see the actual Wait.
	if err = journal.append(receipt); err != nil {
		return err
	}
	err = updateProcessAgentSession(r.registryPath, r.Binding, nil, true, snapshot.Session != "", nil, func(reg *coremetadata.Registry) error {
		activation, _, current := reg.CurrentProcessActivation(metadataProcessBinding(r.Binding))
		if !current {
			return processhost.ErrStale
		}
		// SessionStart can reserve a Claude id before stream init. Actual Wait
		// proves this child never initialized; do not turn that reservation into
		// a resumable conversation or a future backfill source.
		agent, _ := reg.Agent(r.Binding.Agent)
		pane, _ := reg.Pane(r.Binding.Pane)
		if r.Provider == aiModeClaude && snapshot.Session == "" && agent.Status.SessionRef == nil && pane.Status.ProcessSession.History == nil {
			pane.Status.ProcessSession.SessionID = ""
		}
		if err := mutationruntime.WriteProcessRetirement(r.registryPath, activation, &receipt); err != nil {
			return err
		}
		return intmetadata.DefaultMutator().RecordProcessWait(reg, activation, receipt)
	})
	r.waitRecorded = err == nil
	return err
}

// recordProcessSnapshot persists the ready session record. It opens a Registry
// transaction only when a recorded field differs from the last committed
// record, so streaming Sequence and diagnostic updates never do.
func (r *processAgentCreateResult) recordProcessSnapshot(snapshot processhost.Snapshot) error {
	if snapshot.State != "ready" || snapshot.Session == "" {
		return nil
	}
	fields := processRecordedFields(snapshot)
	if r.recorded != nil && reflect.DeepEqual(*r.recorded, fields) {
		return nil
	}
	record := coremetadata.ProcessSessionRecord{Provider: aiModeClaude, Binding: metadataProcessBinding(r.Binding), SessionID: snapshot.Session, ConnectionID: snapshot.Connection, TurnID: snapshot.Turn, ResumeState: coremetadata.ProcessResumeUnknown}
	if aiprovider.IsACP(r.Provider) {
		record.Provider = r.Provider
	}
	if r.Provider == aiModeCodex {
		record.Provider, record.SessionID, record.ThreadID = aiModeCodex, "", snapshot.Session
	}
	for _, request := range snapshot.Pending {
		record.Pending = append(record.Pending, processRecordedControl(request))
	}
	if r.lockTimeout != nil && intmetadata.NewStore(r.registryPath).LockHeld() {
		return r.lockTimeout
	}
	err := updateProcessAgentSession(r.registryPath, r.Binding, nil, true, snapshot.Session != "", nil, func(reg *coremetadata.Registry) error {
		activation, _, current := reg.CurrentProcessActivation(record.Binding)
		if !current {
			return processhost.ErrStale
		}
		mutator := intmetadata.DefaultMutator()
		if err := mutator.RecordProcessSession(reg, activation, record); err != nil {
			return err
		}
		agent, _ := reg.Agent(r.Binding.Agent)
		if agent.Status.Activation.State == coremetadata.ActivationPending {
			_, err := mutator.SetAgentActivation(reg, r.Binding.Agent, coremetadata.ActivationAcknowledged, string(coremetadata.InteractionSourceProviderControl), "")
			return err
		}
		return nil
	})
	r.lockTimeout = nil
	if err == nil {
		r.recorded = &fields
	} else if errors.Is(err, intmetadata.ErrLockTimeout) {
		r.lockTimeout = err
	}
	return err
}

func (c *createCommand) rollbackProcessAgent(result *processAgentCreateResult) error {
	unstarted := result.Handle == nil
	switch handle := result.Handle.(type) {
	case *processhost.AntigravityHandle:
		unstarted = handle.ProviderStartRejected(result.Binding) || handle.SupervisorNotStarted(result.Binding)
	case *processhost.Handle:
		unstarted = handle != nil && (handle.ProviderStartRejected(result.Binding) || handle.SupervisorNotStarted(result.Binding))
	case *processhost.CodexHandle:
		unstarted = handle.ProviderStartRejected(result.Binding) || handle.SupervisorNotStarted(result.Binding)
	}
	// A startup that ends between the birth of its provider and the record of
	// that birth has an actual Wait, but no activation to record it for.
	unrecorded := false
	if !unstarted {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		snapshot, err := result.waitProcessAgent(ctx, nil)
		_, ended := snapshot.Termination(time.Time{})
		unrecorded = processRunEnded(err) && ended && snapshot.Binding == result.Binding
		if err != nil && !unrecorded {
			return processCreateCleanupError(*result, err)
		}
	}
	var before coremetadata.Registry
	var retained error
	after, err := c.store.update(func(reg *coremetadata.Registry) error {
		before = reg.Clone()
		pane, ok := reg.Pane(result.Binding.Pane)
		if !ok || pane.Status.ProcessSession == nil || pane.Status.ProcessSession.Binding != metadataProcessBinding(result.Binding) {
			return processhost.ErrStale
		}
		agent, exists := reg.Agent(result.Binding.Agent)
		if unstarted || unrecorded {
			// Without a recorded provider only this untouched reservation can be
			// removed. A concurrent activation, conversation or receipt remains
			// protected.
			record := pane.Status.ProcessSession
			window, windowExists := reg.Window(result.Binding.Window)
			_, projectExists := reg.Project(result.Binding.Project)
			if !exists || !windowExists || !projectExists || window.Metadata.OwnerUID() != result.Binding.Project || agent.Metadata.OwnerUID() != result.Binding.Window ||
				agent.Status.PaneRef != result.Binding.Pane || pane.Metadata.OwnerUID() != result.Binding.Agent || len(reg.PanesOf(result.Binding.Agent)) != 1 ||
				pane.Spec.Runtime.EffectiveKind() != coremetadata.RuntimeProcess || record.Provider != agent.Spec.Provider ||
				agent.Status.Phase != coremetadata.PhasePending || !result.reservationActivation(agent.Status.Activation) || !pane.Status.Activation.IsZero() ||
				agent.Status.SessionRef != nil || agent.Status.LastTermination != nil || pane.Status.LastTermination != nil ||
				record.SessionID != "" || record.ThreadID != "" || record.ConnectionID != "" || record.TurnID != "" || record.History != nil || len(record.Pending) != 0 {
				return processhost.ErrStale
			}
			for _, other := range reg.Agents {
				if other.Metadata.UID != result.Binding.Agent && other.Status.PaneRef == result.Binding.Pane {
					return processhost.ErrStale
				}
			}
		} else if !pane.Status.Activation.IsZero() || pane.Status.LastTermination == nil {
			return processhost.ErrStale
		}
		if exists && coremetadata.AgentProtected(*agent) {
			retained = coremetadata.AgentProtectionError(*agent)
			if unstarted {
				// No provider was spawned. Keep the reservation Offline without inventing
				// a supervisor Wait receipt for a process that never existed.
				agent.Status.Phase = coremetadata.PhaseOffline
				agent.Status.Reason = "process create rollback retained protected unstarted Agent"
			} else if unrecorded {
				agent.Status.Phase = coremetadata.PhaseOffline
				agent.Status.Reason = "process create rollback retained protected Agent; its provider ended before it was recorded"
			}
			return nil
		}
		if result.createdWindow {
			window, ok := reg.Window(result.Binding.Window)
			if !ok || !reg.IsVirtualWindow(window.Metadata.UID) || window.Spec.AnchorPaneRef != result.Binding.Pane || len(reg.PanesOf(window.Metadata.UID)) != 0 || len(reg.PanesOf(result.Binding.Agent)) != 1 || len(reg.AgentsOf(window.Metadata.UID)) != 1 {
				return processhost.ErrStale
			}
			return c.store.mutator().DeleteWindow(reg, result.Binding.Window)
		}
		return c.store.mutator().DeleteAgent(reg, result.Binding.Agent)
	})
	if err != nil {
		return processCreateCleanupError(*result, err)
	}
	intmetadata.RecordAutomaticRemovals(c.store.stateDir, before, after, "process-create-rollback", os.Stderr)
	if retained != nil {
		return processCreateCleanupError(*result, retained)
	}
	return nil
}

// reservationActivation reports an Agent activation that nothing has changed
// since the reservation.
func (r *processAgentCreateResult) reservationActivation(current coremetadata.AgentActivation) bool {
	return current.IsZero() || current == r.reservedActivation
}

func processCreateCleanupError(result processAgentCreateResult, cause error) error {
	state := processCreateRuntimeUnknown
	if result.waitRecorded {
		state = processCreateRuntimeOffline
	}
	text := fmt.Errorf("runtime=%s; remaining agent uid:%s pane uid:%s; inspect with projmux describe agent uid:%s; cleanup: projmux delete agent uid:%s: %w", state, result.Binding.Agent, result.Binding.Pane, result.Binding.Agent, result.Binding.Agent, cause)
	if result.createdWindow {
		text = fmt.Errorf("%w; remaining window uid:%s; inspect with projmux describe window uid:%s; cleanup: projmux delete window uid:%s", text, result.Binding.Window, result.Binding.Window, result.Binding.Window)
	}
	return newProcessCreateError(text, state, processCreateRemainingRefs(result))
}

func processCLIRequest(flags resourceCreateFlags) (processAgentCreateRequest, cli.OutputMode, error) {
	mode, err := resolveLifecycleProjection(canonicalCreateAgent, flags.output)
	if err != nil {
		return processAgentCreateRequest{}, mode, err
	}
	if mode == cli.OutputModePaneID || processCreateUnsupportedScope(flags) {
		return processAgentCreateRequest{}, mode, usageError("create agent --host process requires exactly one Agent and Window; pane-id, tmux placement/anchors, fan-out, and interactive modes are unavailable")
	}
	labels, err := labelMap(flags.labels)
	if err != nil {
		return processAgentCreateRequest{}, mode, MapMetadataError(err)
	}
	opts := processAgentCreateOptions{Provider: flags.provider, Name: flags.name, CWD: flags.cwd, Model: flags.model, Effort: flags.effort, Instructions: flags.persona, Profile: flags.profile, Creator: flags.creator, Payload: flags.payload, AddDirs: flags.addDirs, Labels: labels}
	if len(flags.projects) == 1 {
		opts.Project, err = selector.ParseRef(coremetadata.KindProject, flags.projects[0])
		if err != nil {
			return processAgentCreateRequest{}, mode, MapMetadataError(err)
		}
	}
	if len(flags.windows) == 1 {
		opts.Window, err = selector.ParseRef(coremetadata.KindWindow, flags.windows[0])
		if err != nil {
			return processAgentCreateRequest{}, mode, MapMetadataError(err)
		}
	}
	if flags.createWindow {
		opts.NewWindow = &coremetadata.BootstrapWindow{Name: opts.Window.Name, Labels: labels}
	}
	if flags.processWindow {
		opts.NewWindow = &coremetadata.BootstrapWindow{Name: flags.name, Labels: labels}
		opts.Name = ""
	}
	request, err := newProcessAgentCreateRequest(opts)
	return request, mode, err
}

func (c *createCommand) runProcessAgentCLI(flags resourceCreateFlags, stdout, stderr io.Writer) error {
	request, mode, err := processCLIRequest(flags)
	if err != nil {
		return err
	}
	if flags.detach {
		return c.runDetachedProcessCreate(request, mode, stdout, stderr)
	}
	ctx, cancel := processForegroundLifetime()
	defer cancel()
	result, err := c.startProcessAgent(ctx, request)
	if err != nil {
		return c.failProcessCreate(&result, err)
	}
	if err = c.runProcessPostCreate(ctx, result, stderr); err != nil {
		return c.failProcessCreate(&result, &mutationruntime.ProcessPostCreateHookFailure{Cause: err})
	}
	control, err := c.newProcessCreateControl(result)
	if err != nil {
		return c.failProcessCreate(&result, err)
	}
	if err = submitProcessInitialPrompt(ctx, result, flags.payload); err != nil {
		return c.failProcessCreate(&result, err)
	}
	result.creator.report(stderr)
	if err = c.writeProcessCreateResult(stdout, stderr, mode, result); err != nil {
		return c.failProcessCreate(&result, err)
	}
	recoverQuestionOutbox([]string{"create", "agent"})
	return waitCreatedProcessAgent(ctx, cancel, &result, control, processStdinEOFTrigger, stderr)
}

func waitCreatedProcessAgent(ctx context.Context, cancel context.CancelFunc, result *processAgentCreateResult, control processCreateControl, trigger processOwnerTrigger, stderr io.Writer) error {
	return processOwnedWait{owner: result, binding: result.Binding, changed: func(snapshot processhost.Snapshot) error {
		return synchronizeProcessRun(result, snapshot, func() error { return control.syncControls(context.WithoutCancel(ctx)) })
	}, controls: control.syncControls, attention: func() error { return control.attention.sync(result.Handle, result.Binding) },
		endedElsewhere: true, fail: func(err error) error { return processCreateCleanupError(*result, err) }}.run(ctx, cancel, trigger, stderr)
}

func (c *createCommand) failProcessCreate(result *processAgentCreateResult, cause error) error {
	if result.Binding.Agent == "" {
		return newProcessCreateError(cause, processCreateRuntimeNone, processCreateRemaining{})
	}
	if err := c.rollbackProcessAgent(result); err != nil {
		var cleanup *processCreateError
		if errors.As(err, &cleanup) {
			return newProcessCreateError(errors.Join(cause, err), cleanup.Runtime, cleanup.Remaining)
		}
		return newProcessCreateError(errors.Join(cause, err), processCreateRuntimeUnknown, processCreateRemainingRefs(*result))
	}
	return newProcessCreateError(fmt.Errorf("%w; remaining: none", cause), processCreateRuntimeNone, processCreateRemaining{})
}

func (c *createCommand) runProcessPostCreate(ctx context.Context, result processAgentCreateResult, stderr io.Writer) error {
	runner := c.processCreateHookRunner()
	if runner == nil {
		return nil
	}
	runner.ProjectHookPrompt = nil
	runner.Logger, runner.PromptWriter = stderr, stderr
	reg, err := c.store.snapshot()
	if err != nil {
		return err
	}
	agent, ok := reg.Agent(result.Binding.Agent)
	if !ok {
		return processhost.ErrStale
	}
	_, err = runner.Run(ctx, hooks.EventPostCreate, hooks.Context{Runtime: hooks.RuntimeProcess, CWD: agent.Spec.Workspace.CWD, Socket: defaultAppSocket})
	return err
}

func (c *createCommand) newProcessClaudeControl(result processAgentCreateResult) (*claudeProcessControl, error) {
	handle, ok := result.Handle.(*processhost.Handle)
	if !ok {
		return nil, errors.New("process Claude handle is unavailable")
	}
	paths, err := c.processCreatePaths()
	if err != nil {
		return nil, err
	}
	paths.StateDir = filepath.Dir(filepath.Dir(result.registryPath))
	attention := newProcessAttentionStore(paths.StateDir)
	if err = attention.activate(result.Binding, aiModeClaude, result.endedAttention...); err != nil {
		return nil, err
	}
	control := &claudeProcessControl{questionAnswering: func() config.AgentQuestionAnswering { return questionAnsweringFromPaths(paths) }, handle: handle, binding: result.Binding, questions: agentquestion.NewStore(paths.StateDir), approvals: agentapproval.NewStore(paths.StateDir), now: time.Now,
		questionWindow: c.processCreateQuestionWindow(paths), approvalWindow: c.processCreateApprovalWindow(paths),
		attention: &processAttentionProjection{store: attention, queue: notify.NewDefaultStore(paths)}}
	processQuestionCallbacks.Store(result.Binding, processQuestionCallback(control.exactQuestions))
	return control, nil
}

func submitProcessInitialPrompt(ctx context.Context, result processAgentCreateResult, payload []string) error {
	if len(payload) == 0 {
		return nil
	}
	snapshot, err := result.Handle.Observe(result.Binding)
	if err != nil {
		return err
	}
	send := result.Handle.Turn
	if codex, ok := result.Handle.(*processhost.CodexHandle); ok {
		send = codex.OperatorTurn
	}
	return send(ctx, processhost.Authority{Binding: result.Binding, Connection: snapshot.Connection, Session: snapshot.Session}, result.Binding.Operation+"-initial", strings.Join(payload, " "))
}

func (c *createCommand) writeProcessCreateResult(stdout, stderr io.Writer, mode cli.OutputMode, result processAgentCreateResult, detached ...bool) error {
	if err := writeSplitCWDNotices(stderr, result.Notices); err != nil {
		return err
	}
	if mode != cli.OutputModeNone {
		ownership := stderr
		if mode == cli.OutputModeDefault {
			ownership = stdout
		}
		if _, err := fmt.Fprintf(ownership, "agent uid:%s pane uid:%s runtime=process foreground=%s\n", result.Binding.Agent, result.Binding.Pane, processCreateOwnershipMode(detached)); err != nil {
			return err
		}
	}
	if result.outputWindow {
		created := result.Created
		created.kind, created.uid, created.name = coremetadata.KindWindow, result.Binding.Window, result.Created.windowName
		return c.writeResults(stdout, canonicalCreateWindow, mode, coremetadata.KindWindow, []createResult{created})
	}
	return c.writeResults(stdout, canonicalCreateAgent, mode, coremetadata.KindAgent, []createResult{result.Created})
}

func processWaitExit(snapshot processhost.Snapshot) error {
	if snapshot.Exit == nil {
		return errors.New("owned process has no actual Wait exit")
	}
	code := snapshot.Exit.Code
	if snapshot.Exit.Signal != "" {
		names := map[string]syscall.Signal{"HUP": syscall.SIGHUP, "INT": syscall.SIGINT, "TERM": syscall.SIGTERM, "KILL": syscall.SIGKILL}
		sig, ok := names[snapshot.Exit.Signal]
		if !ok {
			for candidate := syscall.Signal(1); candidate < 128; candidate++ {
				if candidate.String() == snapshot.Exit.Signal {
					sig, ok = candidate, true
					break
				}
			}
		}
		if !ok {
			return errors.New("owned process Wait signal is invalid")
		}
		code = 128 + int(sig)
	}
	if code == 0 {
		return nil
	}
	return superviseExitError{code: code}
}

func processCreateUnsupportedScope(flags resourceCreateFlags) bool {
	return len(flags.projects) > 1 || len(flags.windows) > 1 || len(flags.panes) > 0 || len(flags.selectors) > 0 || flags.allWindows || flags.placementSet || flags.cwdFrom != "" || flags.interactiveOnly
}

func processCreateOwnershipMode(detached []bool) string {
	if len(detached) > 0 && detached[0] {
		return "detached"
	}
	return "owned"
}
