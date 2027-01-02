package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/crevissepartners/projmux/internal/core/profile"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
)

// topologyAgentLauncher is the provider-launch seam the closed-Project topology
// replay consumes.
//
// It is the union of the two launch seams `create agent` already owns -- the
// fresh-conversation one on agentLauncher and the resume one on
// agentResumeLauncher -- and nothing else. Replay is not a third way to start a
// provider: it picks one of the two existing launches per Agent and hands the
// argv to the topology materializer, so an option grammar or a Settings gate
// written down once cannot be spelled a second way here.
type topologyAgentLauncher interface {
	// RequireAgentEnabled applies the Settings enabled-agents gate. Reopening a
	// Project does not re-enable a provider the operator switched off.
	RequireAgentEnabled(provider string) error
	// PlanAgentLaunch builds the fresh-conversation argv. Replay passes no
	// payload: reopening a Project is not the moment to re-send an initial task.
	PlanAgentLaunch(provider string, workspace coremetadata.AgentWorkspace, payload []string) (title string, argv []string, err error)
	// PlanAgentResume builds the provider resume argv for one stored
	// conversation id, from the Agent's annotations with the settings its
	// layers resolve to, and the link rules and guidance it launches with, in
	// place -- the annotations `agent resume` hands the same seam. A launch
	// whose layers pass a model asks the optional agentResumeModelLauncher.
	PlanAgentResume(provider string, workspace coremetadata.AgentWorkspace, conversationID string, annotations map[string]string) (agentResumeLaunch, error)
	BindAgentPaneOnRoute(context.Context, tmuxCommandRunner, agentPaneBinding) error
}

// The aiCommand is the production implementation of both halves already.
var _ topologyAgentLauncher = (*aiCommand)(nil)

// registryTopologyAgentPlan is one Agent this pass will bring back.
//
// The argv is fixed at plan time, before the Registry lock is taken and before
// the first tmux mutation, exactly like the shell Pane half of the plan. An
// Agent whose launch cannot be constructed therefore never reaches the plan at
// all: it is reported as a notice and the rest of the topology still converges.
type registryTopologyAgentPlan struct {
	agent coremetadata.Agent
	// provider is the launch discriminator: the session ref's provider when the
	// Agent is resumed, otherwise the Agent's declared spec.provider.
	provider string
	// conversationID is the Registry `status.sessionRef` conversation this Pane
	// rejoins. Empty means this launch starts a new conversation, and the reason
	// it does was disclosed as a notice at plan time.
	conversationID string
	title          string
	argv           []string
	cwd            string
	// releaseUIDs are managed Pane uids the Agent still records although none of
	// them is live in the selected Project. They are proven unclaimed
	// server-wide by the owner guard and released before the new Pane is
	// attached, so a stale registry row cannot orphan a Pane.
	releaseUIDs []string
	// reusePaneUID is the retained managed Pane identity this replay binds again.
	// It is used for an Agent Window anchor so materialization never deletes the
	// required anchor and mints a replacement UID.
	reusePaneUID string
	// paneName is the non-automatic name the new Pane carries from one of the
	// released rows, chosen by selectAgentPaneNameHandoff. Empty means the new
	// Pane gets its automatic name.
	paneName string
	// resumed is the planned resume launch; materialization records the
	// digest of the profile it re-applied, if any.
	resumed agentResumeLaunch
	// links is the Project label link rules the launch reads; materialization
	// records them, with the snapshot mode off, when they changed.
	links projectLinksLaunch
	// guidance is the agent guidance the launch reads; materialization
	// records it the same way.
	guidance agentGuidanceLaunch
	// settings are the layered settings the launch runs with, resolved the
	// way `agent resume` resolves them; materialization records them.
	settings agentSettingsLaunch
}

// decideTopologyAgentContinueEligibility admits only a current managed activation
// after an unplanned stop. Runtime liveness and foreign UID claims are checked
// separately by the topology observer and owner guard, including under the lock.
// A missing receipt is distinct from a malformed one; it still needs an exact
// retained activation, never a phase or recycled runtime handle alone.
func decideTopologyAgentContinueEligibility(registry coremetadata.Registry, agent coremetadata.Agent) (bool, diagnostics.TopologyAgentReason, string) {
	switch agent.Status.Phase {
	case coremetadata.PhaseRunning:
		if strings.TrimSpace(agent.Status.PaneRef) == "" {
			return false, diagnostics.TopologyAgentActivationUnproven, "the pre-projection Running Agent has no exact paneRef"
		}
	case coremetadata.PhaseOffline, coremetadata.PhaseFailed:
		if agent.Status.PaneRef != "" {
			return false, diagnostics.TopologyAgentActivationUnproven, "the projected " + string(agent.Status.Phase) + " Agent still records a current paneRef"
		}
	default:
		return false, diagnostics.TopologyAgentPhaseIneligible, "phase " + string(agent.Status.Phase) + " is not a retained Running, Offline, or Failed activation"
	}

	receipt := agent.Status.LastTermination
	paneUID := agent.Status.PaneRef
	if receipt != nil {
		if code, reason := topologyContinueTerminationReason(*receipt); code != "" {
			return false, code, reason
		}
		if receipt.AgentUID != agent.Metadata.UID || strings.TrimSpace(receipt.PaneUID) == "" ||
			strings.TrimSpace(receipt.Generation) == "" || receipt.ObservedAt.IsZero() {
			return false, diagnostics.TopologyAgentActivationUnproven, "termination evidence lacks the exact Agent, Pane, generation, or observation"
		}
		if agent.Status.Phase == coremetadata.PhaseRunning && paneUID != receipt.PaneUID {
			return false, diagnostics.TopologyAgentActivationUnproven, "the pre-projection Running Agent no longer binds the termination evidence Pane"
		}
		paneUID = receipt.PaneUID
	} else if paneUID == "" {
		// Released Agents have no paneRef. Require one retained owned Pane, not
		// the newest timestamp or the first pane in Registry/runtime order.
		panes := registry.PanesOf(agent.Metadata.UID)
		if len(panes) != 1 {
			return false, diagnostics.TopologyAgentActivationUnproven, "no termination evidence and no unique retained managed Pane activation"
		}
		paneUID = panes[0].Metadata.UID
	}
	pane, ok := registry.Pane(paneUID)
	if !ok {
		return false, diagnostics.TopologyAgentActivationUnproven, "retained Pane " + paneUID + " is not in the Registry"
	}
	if pane.Metadata.OwnerRef == nil || pane.Metadata.OwnerRef.Kind != coremetadata.KindAgent ||
		pane.Metadata.OwnerRef.UID != agent.Metadata.UID || pane.Spec.Role != coremetadata.PaneRoleAgent {
		return false, diagnostics.TopologyAgentActivationUnproven, "retained Pane is not the Agent's managed Pane"
	}
	activation := pane.Status.Activation
	if strings.TrimSpace(activation.Generation) == "" || activation.AgentUID != agent.Metadata.UID ||
		strings.TrimSpace(activation.OperationID) == "" || activation.StartedAt.IsZero() ||
		(receipt != nil && activation.Generation != receipt.Generation) {
		return false, diagnostics.TopologyAgentActivationUnproven, "termination evidence is not for the retained Pane's current Agent activation generation"
	}
	if !sameTopologyTerminationEvidence(pane.Status.LastTermination, receipt) {
		return false, diagnostics.TopologyAgentTerminationInvalid, "Agent and retained Pane do not carry the same exact termination evidence"
	}
	return true, "", ""
}

// topologyContinueTerminationReason validates the consumer's evidence boundary
// without changing receipt production or sticky intent. Reconcile has no wait
// status or operation receipt; supervisors carry either an exit or a signal.
func topologyContinueTerminationReason(receipt coremetadata.TerminationEvidence) (diagnostics.TopologyAgentReason, string) {
	pairing := false
	switch receipt.Source {
	case coremetadata.TerminationSourceControlAction:
		pairing = receipt.Classification == coremetadata.TerminationInterrupted || receipt.Classification == coremetadata.TerminationIntentional
	case coremetadata.TerminationSourceSupervisor:
		pairing = receipt.Classification == coremetadata.TerminationNormal || receipt.Classification == coremetadata.TerminationKilled || receipt.Classification == coremetadata.TerminationAbnormal
	case coremetadata.TerminationSourceReconcile:
		pairing = receipt.Classification == coremetadata.TerminationUnknown
	}
	if !pairing {
		return diagnostics.TopologyAgentTerminationInvalid, fmt.Sprintf("termination evidence has unsupported source/classification %q/%q", receipt.Source, receipt.Classification)
	}
	if receipt.Classification == coremetadata.TerminationIntentional || receipt.Classification == coremetadata.TerminationNormal {
		return diagnostics.TopologyAgentTerminationExcluded, fmt.Sprintf("termination evidence %s/%s excludes automatic Continue replay", receipt.Source, receipt.Classification)
	}
	validShape := receipt.ExitCode == nil && receipt.Signal == ""
	switch receipt.Source {
	case coremetadata.TerminationSourceControlAction:
		validShape = validShape && strings.TrimSpace(receipt.OperationID) != ""
	case coremetadata.TerminationSourceSupervisor:
		signal := strings.TrimSpace(receipt.Signal)
		validShape = (receipt.ExitCode != nil && signal == "") || (receipt.ExitCode == nil && signal != "")
		code := 0
		if receipt.ExitCode != nil {
			code = *receipt.ExitCode
			validShape = validShape && code >= 0
		}
		validShape = validShape && coremetadata.ClassifyProcessExit(code, signal) == receipt.Classification
	}
	if !validShape {
		return diagnostics.TopologyAgentTerminationInvalid, fmt.Sprintf("termination evidence %s/%s has an invalid intent or wait-status shape", receipt.Source, receipt.Classification)
	}
	return "", ""
}

func sameTopologyTerminationEvidence(left, right *coremetadata.TerminationEvidence) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	if left.Source != right.Source || left.Classification != right.Classification ||
		!left.ObservedAt.Equal(right.ObservedAt) || left.PaneUID != right.PaneUID ||
		left.AgentUID != right.AgentUID || left.Generation != right.Generation ||
		left.Signal != right.Signal || left.OperationID != right.OperationID {
		return false
	}
	if left.ExitCode == nil || right.ExitCode == nil {
		return left.ExitCode == nil && right.ExitCode == nil
	}
	return *left.ExitCode == *right.ExitCode
}

// topologyAgentResumeDecision is the pure verdict about one stored Agent: which
// provider its Pane launches, and which conversation -- if any -- that launch
// rejoins.
//
// The only replay identifier is Registry `status.sessionRef`. No provider
// conversation store is read, and `ClaudeSessionRef.TranscriptPath` in
// particular is never consulted.
type topologyAgentResumeDecision struct {
	provider       string
	conversationID string
	// reason is why this Agent is not resumed. It is empty exactly when
	// conversationID is non-empty.
	reason string
	code   diagnostics.TopologyAgentReason
}

// decideTopologyAgentResume folds one Agent's stored session ref into a launch
// decision.
//
// Every branch that cannot produce a conversation id answers with a reason so
// the caller can refuse with it. An eligible Continue Agent must resume a
// recorded conversation exactly.
func decideTopologyAgentResume(agent coremetadata.Agent) topologyAgentResumeDecision {
	declared := strings.TrimSpace(agent.Spec.Provider)
	ref := agent.Status.SessionRef
	if ref.Empty() {
		// Continue never starts a fresh conversation in place of a missing one,
		// so the skip names the verb that does, as `agent resume` refuses.
		provider := declared
		if provider == "" {
			provider = "<provider>"
		}
		return topologyAgentResumeDecision{
			provider: declared,
			code:     diagnostics.TopologyAgentSessionRefMissing,
			reason: "no provider session ref is recorded; projmux records one the first time that Agent's provider hook fires. " +
				"To start a new conversation instead, run `projmux create agent --provider " + provider + "`, which mints a new Agent",
		}
	}
	provider := strings.TrimSpace(ref.Provider)
	if provider == "" {
		return topologyAgentResumeDecision{
			provider: declared,
			code:     diagnostics.TopologyAgentSessionRefInvalid,
			reason:   "the recorded session ref carries no provider discriminator",
		}
	}
	conversation := strings.TrimSpace(ref.ConversationID())
	if conversation == "" {
		return topologyAgentResumeDecision{
			provider: declared,
			code:     diagnostics.TopologyAgentSessionRefMissing,
			reason:   "the recorded " + provider + " session ref carries no conversation id",
		}
	}
	// spec.provider is cross-checked only when the Agent declares one, matching
	// `agent resume`. A mismatch is never resolved by guessing which side is
	// right: Continue refuses it.
	if declared != "" && declared != provider {
		return topologyAgentResumeDecision{
			provider: declared,
			code:     diagnostics.TopologyAgentSessionRefMismatch,
			reason: fmt.Sprintf("it is a %s Agent but its session ref is a %s conversation",
				declared, provider),
		}
	}
	return topologyAgentResumeDecision{provider: provider, conversationID: conversation}
}

// planTopologyWindowAgents fixes the Agent half of one Window's plan.
//
// An Agent whose managed Pane is already live is not this pass's work and
// produces neither an item nor a notice, which is what keeps a repeat run a
// Registry-write-free no-op.
func planTopologyWindowAgents(
	plan *registryTopologyPlan,
	registry coremetadata.Registry,
	project coremetadata.Project,
	window coremetadata.Window,
	windowOrder int,
	live []observedTopologyPane,
	launcher topologyAgentLauncher,
	anchorPaneUID string,
) []registryTopologyAgentPlan {
	liveUIDs := map[string]bool{}
	for _, pane := range live {
		if pane.uid != "" {
			liveUIDs[pane.uid] = true
		}
	}
	var out []registryTopologyAgentPlan
	for order, agent := range registry.AgentsOf(window.Metadata.UID) {
		label := window.Metadata.Name + "/" + agent.Metadata.Name
		if pane, ok := registry.Pane(agent.Status.PaneRef); ok && plan.processes.Declares(*pane) {
			continue
		}
		materialized := false
		var release []string
		reusePaneUID := ""
		for _, pane := range registry.PanesOf(agent.Metadata.UID) {
			if liveUIDs[pane.Metadata.UID] {
				materialized = true
				break
			}
			if pane.Metadata.UID == anchorPaneUID && agent.Status.PaneRef == pane.Metadata.UID {
				reusePaneUID = pane.Metadata.UID
				continue
			}
			release = append(release, pane.Metadata.UID)
		}
		if materialized {
			continue
		}
		if eligible, code, reason := decideTopologyAgentContinueEligibility(registry, agent); !eligible {
			plan.noteAgent(label, code, reason)
			continue
		}
		if !coremetadata.CanTransitionAgent(agent.Status.Phase, coremetadata.PhaseRunning) {
			plan.noteAgent(label, diagnostics.TopologyAgentPhaseIneligible, "phase "+string(agent.Status.Phase)+" cannot move to Running")
			continue
		}
		work, ok := planTopologyAgentReplay(plan, project, agent, label, launcher)
		if !ok {
			continue
		}
		work.releaseUIDs = release
		work.reusePaneUID = reusePaneUID
		if reusePaneUID == "" {
			// The released rows are exactly the Agent's non-live old Pane rows,
			// and the owner guard proves them live nowhere before any release.
			handoff := selectAgentPaneNameHandoff(registry, agent, release)
			work.paneName = handoff.name
			if handoff.reason != "" {
				plan.notices = append(plan.notices, agentPaneNameNotice(label, handoff.reason))
			}
		}
		plan.addItem(windowOrder*1000+500+order, coremetadata.KindAgent, label, agent.Metadata.UID, "materialize")
		out = append(out, work)
	}
	return out
}

// planTopologyAgentReplay builds one Agent's launch, or explains why it has
// none.
//
// The order is the point: every refusal that costs nothing -- an unconfigured
// seam, an Agent with no provider at all, a provider the operator switched off,
// a workspace directory that is gone -- is answered before any provider argv is
// built, and the argv itself is built before the caller has created a single
// resource.
func planTopologyAgentReplay(
	plan *registryTopologyPlan,
	project coremetadata.Project,
	agent coremetadata.Agent,
	label string,
	launcher topologyAgentLauncher,
) (registryTopologyAgentPlan, bool) {
	if launcher == nil {
		plan.noteAgent(label, diagnostics.TopologyAgentProviderUnavailable, "the Agent provider launcher is not configured on this route")
		return registryTopologyAgentPlan{}, false
	}
	decision := decideTopologyAgentResume(agent)
	if decision.conversationID == "" {
		plan.noteAgent(label, decision.code, "no exact conversation can be resumed: "+decision.reason)
		return registryTopologyAgentPlan{}, false
	}
	// ConversationID selects the populated union member, so check that the
	// member really belongs to the discriminator before passing it onward.
	ref := agent.Status.SessionRef
	validRef := false
	switch decision.provider {
	case "claude":
		validRef = ref.Claude != nil && ref.Codex == nil && ref.Antigravity == nil && ref.Grok == nil
	case "codex":
		validRef = ref.Codex != nil && ref.Claude == nil && ref.Antigravity == nil && ref.Grok == nil
	case "antigravity":
		validRef = ref.Antigravity != nil && ref.Claude == nil && ref.Codex == nil && ref.Grok == nil
	case "grok":
		validRef = ref.Grok != nil && ref.Claude == nil && ref.Codex == nil && ref.Antigravity == nil
	}
	if !validRef {
		plan.noteAgent(label, diagnostics.TopologyAgentSessionRefInvalid, "the recorded session ref has an unsupported provider or mismatched provider member")
		return registryTopologyAgentPlan{}, false
	}
	if decision.provider == "" {
		plan.noteAgent(label, diagnostics.TopologyAgentProviderUnavailable, "neither the Agent nor its session ref names a provider")
		return registryTopologyAgentPlan{}, false
	}
	if err := launcher.RequireAgentEnabled(decision.provider); err != nil {
		plan.noteAgent(label, diagnostics.TopologyAgentProviderUnavailable, err.Error())
		return registryTopologyAgentPlan{}, false
	}
	cwd := strings.TrimSpace(agent.Spec.Workspace.CWD)
	if cwd == "" {
		cwd = project.Spec.Root
	}
	if reason := validateMaterializeDirectory(cwd, "Agent cwd"); reason != "" {
		plan.noteAgent(label, diagnostics.TopologyAgentWorkspaceUnavailable, reason)
		return registryTopologyAgentPlan{}, false
	}
	workspace := agent.Spec.Workspace
	workspace.CWD = cwd

	work := registryTopologyAgentPlan{agent: agent, provider: decision.provider, cwd: cwd}
	// The rules are the replayed Project's, the one that owns the Agent's
	// Window, read now and compared with the digest the Agent records.
	work.links = planProjectLinksWith(launcher, decision.provider, project, agent.Metadata.Annotations)
	// So is the agent guidance, compared with the digest the Agent records.
	work.guidance = planAgentGuidanceWith(launcher, decision.provider, agent.Metadata.Annotations)
	// The settings come from the layers, exactly as on `agent resume`: the
	// overrides, then the profile as it is now. A profile that is gone or
	// invalid leaves them unlayered, so the seam below refuses the replay of
	// this Agent exactly as it did before layers existed.
	if resolver, ok := launcher.(agentSettingsResolver); ok {
		request := (agentSettingsRequest{projectUID: project.Metadata.UID}).withPromptParts(work.guidance, work.links)
		if resolved, err := resolver.ResolveAgentSettingsRequest(decision.provider, agent.Metadata.Annotations, request); err == nil {
			work.settings = resolved.writeSnapshot()
		} else if profile.ReasonOf(err) == profile.ReasonOutOfScope {
			plan.noteAgent(label, diagnostics.TopologyAgentProviderUnavailable, err.Error())
			return registryTopologyAgentPlan{}, false
		}
	}
	launchAnnotations := work.guidance.resumeLaunchAnnotations(work.links.resumeLaunchAnnotations(work.settings.launchAnnotations(agent.Metadata.Annotations)))
	var launch agentResumeLaunch
	var err error
	switch model := work.settings.model(""); {
	case work.settings.snapshotErr != nil:
		err = work.settings.snapshotErr
	case model != "":
		// The model the layers pass, the way the `agent resume` rebind does.
		withModel, ok := launcher.(agentResumeModelLauncher)
		if !ok {
			err = errors.New("the resume launcher cannot pass --model")
			break
		}
		launch, err = withModel.PlanAgentResumeWithModel(decision.provider, workspace, decision.conversationID, launchAnnotations, model)
	default:
		launch, err = launcher.PlanAgentResume(decision.provider, workspace, decision.conversationID, launchAnnotations)
	}
	if err != nil {
		plan.noteAgent(label, diagnostics.TopologyAgentResumePrepareFailed, fmt.Sprintf("the %s provider could not build the required exact resume launch for conversation %s: %v",
			decision.provider, decision.conversationID, err))
		return registryTopologyAgentPlan{}, false
	}
	// A persona that cannot be re-passed is disclosed, not skipped: the Agent
	// is still restored, only without its persona.
	if notice := launch.personaNotice(label); notice != "" {
		plan.notices = append(plan.notices, notice)
	}
	// So is a recorded effort the resume could not re-pass.
	if notice := launch.effortNotice(label); notice != "" {
		plan.notices = append(plan.notices, notice)
	}
	// And Project label link rules the launch could not pass.
	if notice := cmp.Or(work.links.notice(label), launch.projectLinksNotice(label)); notice != "" {
		plan.notices = append(plan.notices, notice)
	}
	// And agent guidance the launch could not pass.
	if notice := cmp.Or(work.guidance.notice(label), launch.agentGuidanceNotice(label)); notice != "" {
		plan.notices = append(plan.notices, notice)
	}
	// And instructions the layers ask for that the launch does not pass.
	if notice := work.settings.notice(label); notice != "" {
		plan.notices = append(plan.notices, notice)
	}
	work.conversationID, work.title, work.argv = decision.conversationID, launch.title, launch.argv
	work.resumed = launch
	return work, true
}

// replayTopologyWindowAgents materializes the Agent half of one Window.
//
// It runs on the same anchor, the same activation ledger, the same
// ownership-checked adoption, and the same rollback as the Window's shell Panes,
// because a replayed Agent Pane is an ordinary managed Pane that happens to
// carry a provider argv.
func replayTopologyWindowAgents(
	ctx context.Context,
	runtime *materializer,
	registry *coremetadata.Registry,
	mutator coremetadata.Mutator,
	launcher topologyAgentLauncher,
	work *registryTopologyWindowPlan,
	anchorID, sessionID, windowID string,
	ledger *RuntimeLedger,
	newGeneration func() (string, error),
	operationID string,
) (map[string]string, error) {
	bindings := map[string]string{}
	for ai := range work.agents {
		replay := &work.agents[ai]
		if launcher == nil {
			return nil, errors.New("topology Agent replay launcher is not configured")
		}
		// A stale managed Pane row is released before the new one is attached.
		// The owner guard has already proven none of these uids is live anywhere
		// on this socket, so this removes a Registry row and never a live pane.
		// The canonical Pane delete is what does it, so the Agent lands Offline
		// through the same transition an operator's `delete pane` produces
		// rather than through a second, replay-only path.
		for _, paneUID := range replay.releaseUIDs {
			if _, ok := registry.Pane(paneUID); !ok {
				continue
			}
			if err := mutator.DeletePane(registry, paneUID); err != nil {
				return nil, MapMetadataError(err)
			}
		}
		var pane coremetadata.Pane
		var err error
		if replay.reusePaneUID != "" {
			pane, err = mutator.RebindAgentPane(registry, replay.agent.Metadata.UID, replay.reusePaneUID)
		} else {
			// The released rows gave their name reservations up above, so the
			// carried name is free for the new Pane.
			var nameReason string
			pane, nameReason, err = attachAgentPaneWithName(registry, mutator, replay.agent.Metadata.UID, replay.cwd, replay.paneName, operationID)
			if nameReason != "" && runtime.Warn != nil {
				fmt.Fprintln(runtime.Warn, agentPaneNameNotice(work.window.Metadata.Name+"/"+replay.agent.Metadata.Name, nameReason))
			}
		}
		if err != nil {
			return nil, MapMetadataError(err)
		}
		// The layered settings are recorded with their sources, in the same
		// order and the same transaction as on `agent resume`.
		if err := replay.settings.record(registry, mutator, replay.agent.Metadata.UID); err != nil {
			return nil, err
		}
		if err := recordResumedProfileDigest(registry, mutator, replay.agent.Metadata.UID, replay.resumed); err != nil {
			return nil, err
		}
		if err := replay.links.record(registry, mutator, replay.agent.Metadata.UID); err != nil {
			return nil, err
		}
		if err := replay.guidance.record(registry, mutator, replay.agent.Metadata.UID); err != nil {
			return nil, err
		}
		activation, err := issuePaneActivation(newGeneration, registry, mutator, pane.Metadata.UID, replay.agent.Metadata.UID, operationID)
		if err != nil {
			return nil, err
		}
		paneID, splitErr := runtime.SplitPane(ctx, anchorID, defaultPlacement, replay.cwd,
			runtime.SupervisedLaunch(ctx, activation, replay.argv), nil)
		if paneID != "" {
			if adoptErr := AdoptCreatedPane(ctx, runtime, paneID, sessionID, windowID, pane, ledger); adoptErr != nil {
				return nil, errors.Join(splitErr, adoptErr)
			}
			observeActivationRuntime(registry, mutator, activation, paneID, runtime.Warn)
		}
		if splitErr != nil {
			return nil, splitErr
		}
		bindings[pane.Metadata.UID] = paneID
		runtime.EqualizeSplitLayout(ctx, anchorID, defaultPlacement)
		if err := launcher.BindAgentPaneOnRoute(ctx, runtime.Runner, agentPaneBinding{
			PaneID: paneID, Provider: replay.provider, ContextDir: replay.cwd, Title: replay.title,
			Topic:          replay.agent.Metadata.Annotations[coremetadata.AnnotationAgentTopic],
			TopicManual:    strings.TrimSpace(replay.agent.Metadata.Annotations[coremetadata.AnnotationAgentTopic]) != "",
			ConversationID: replay.conversationID,
		}); err != nil {
			return nil, err
		}
	}
	return bindings, nil
}
