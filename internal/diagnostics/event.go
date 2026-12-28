// Package diagnostics provides the private, bounded operational event journal.
// Its schema is deliberately closed: callers cannot attach arbitrary metadata.
package diagnostics

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxMessageRunes = 512

// Event is the complete on-disk operational event schema. It intentionally has
// no argv, environment, routing, payload, or generic metadata field.
type Event struct {
	At                 string `json:"at"`
	Level              string `json:"level"`
	Component          string `json:"component"`
	Event              string `json:"event"`
	Result             string `json:"result"`
	DurationMS         int64  `json:"duration_ms"`
	RunID              string `json:"run_id"`
	Version            string `json:"version"`
	MuxBackend         string `json:"mux_backend"`
	Command            string `json:"command,omitempty"`
	Subcommand         string `json:"subcommand,omitempty"`
	Kind               string `json:"kind,omitempty"`
	Message            string `json:"message,omitempty"`
	Operation          string `json:"operation,omitempty"`
	Code               string `json:"code,omitempty"`
	Source             string `json:"source,omitempty"`
	Transition         string `json:"transition,omitempty"`
	Disposition        string `json:"disposition,omitempty"`
	Provider           string `json:"provider,omitempty"`
	Category           string `json:"category,omitempty"`
	Route              string `json:"route,omitempty"`
	AIKind             string `json:"ai_kind,omitempty"`
	AIResult           string `json:"ai_result,omitempty"`
	ResourceResult     string `json:"resource_result,omitempty"`
	Failure            string `json:"failure,omitempty"`
	WindowCount        *int   `json:"window_count,omitempty"`
	PaneCount          *int   `json:"pane_count,omitempty"`
	ShellRecipeCount   *int   `json:"shell_recipe_count,omitempty"`
	AgentRecipeCount   *int   `json:"agent_recipe_count,omitempty"`
	StartupRecipeCount *int   `json:"startup_recipe_count,omitempty"`
	ResumedCount       *int   `json:"resumed_count,omitempty"`
	SkippedCount       *int   `json:"skipped_count,omitempty"`
	ItemCount          *int   `json:"item_count,omitempty"`
	LockHeldMS         *int64 `json:"lock_held_ms,omitempty"`
	Decision           string `json:"decision,omitempty"`
	Classification     string `json:"classification,omitempty"`
	WindowUID          string `json:"window_uid,omitempty"`
	PaneUID            string `json:"pane_uid,omitempty"`
	AgentUID           string `json:"agent_uid,omitempty"`
	// Only agent.owner.stop carries these private owner identity fields.
	Generation string `json:"generation,omitempty"`
	OwnerPID   int    `json:"owner_pid,omitempty"`
	OwnerPPID  int    `json:"owner_ppid,omitempty"`
	ParentComm string `json:"parent_comm,omitempty"`
	// WaitMS is how long one Registry lock acquisition waited; only
	// registry.lock.acquisition carries it.
	WaitMS *int64 `json:"wait_ms,omitempty"`
	// The create phase fields split one create.outcome's lock_held_ms into the
	// stages of its Registry mutation, and SpawnToReleaseMS is the part of it
	// after the first supervised child spawn. Only create.outcome carries them.
	PhaseGuardMS           *int64 `json:"phase_guard_ms,omitempty"`
	PhaseFirstReconcileMS  *int64 `json:"phase_first_reconcile_ms,omitempty"`
	PhaseOperationMS       *int64 `json:"phase_operation_ms,omitempty"`
	PhaseSecondReconcileMS *int64 `json:"phase_second_reconcile_ms,omitempty"`
	PhaseReproveMS         *int64 `json:"phase_reprove_ms,omitempty"`
	PhaseStoreWriteMS      *int64 `json:"phase_store_write_ms,omitempty"`
	SpawnToReleaseMS       *int64 `json:"spawn_to_release_ms,omitempty"`
	// The apply breakdown fields are carried by a tmux.apply lifecycle.outcome
	// alone. The step fields are one per applyStepTable row, present only for
	// a step the apply entered; the lock fields total every Registry lock
	// acquisition of the apply and describe the one it held longest.
	StepKeymapMigrationMS    *int64 `json:"step_keymap_migration_ms,omitempty"`
	StepHookFileMigrationMS  *int64 `json:"step_hook_file_migration_ms,omitempty"`
	StepRetiredFileReclaimMS *int64 `json:"step_retired_file_reclaim_ms,omitempty"`
	StepRouteBindMS          *int64 `json:"step_route_bind_ms,omitempty"`
	StepBellHookMigrationMS  *int64 `json:"step_bell_hook_migration_ms,omitempty"`
	StepConfigWriteMS        *int64 `json:"step_config_write_ms,omitempty"`
	StepKeySequenceRetireMS  *int64 `json:"step_key_sequence_retire_ms,omitempty"`
	StepSourceFileMS         *int64 `json:"step_source_file_ms,omitempty"`
	StepRouteMarkerMS        *int64 `json:"step_route_marker_ms,omitempty"`
	StepExhaustedReplayMS    *int64 `json:"step_exhausted_replay_ms,omitempty"`
	StepConvergeMS           *int64 `json:"step_converge_ms,omitempty"`
	LockAcquisitionCount     *int   `json:"lock_acquisition_count,omitempty"`
	LockWaitTotalMS          *int64 `json:"lock_wait_total_ms,omitempty"`
	LockHeldTotalMS          *int64 `json:"lock_held_total_ms,omitempty"`
	LongestLockKind          string `json:"longest_lock_kind,omitempty"`
	LongestLockStep          string `json:"longest_lock_step,omitempty"`
	LongestLockWaitMS        *int64 `json:"longest_lock_wait_ms,omitempty"`
	LongestLockHeldMS        *int64 `json:"longest_lock_held_ms,omitempty"`
	LongestLockObserveMS     *int64 `json:"longest_lock_observe_ms,omitempty"`
	LongestLockPlanMS        *int64 `json:"longest_lock_plan_ms,omitempty"`
	LongestLockCommitMS      *int64 `json:"longest_lock_commit_ms,omitempty"`
	LongestLockStoreWriteMS  *int64 `json:"longest_lock_store_write_ms,omitempty"`
	// DialStage is the closed stage at which reaching the Codex broker was
	// refused; only a codex.broker.refusal of operation ensure carries it.
	DialStage string `json:"dial_stage,omitempty"`
}

// NewRunID creates one opaque correlation ID for a process invocation.
func NewRunID() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err == nil {
		return hex.EncodeToString(value[:])
	}
	return fmt.Sprintf("%x-%x", time.Now().UnixNano(), os.Getpid())
}

// MuxBackend returns the supported backend enum for operational events.
func MuxBackend() string {
	return "tmux"
}

// SanitizeMessage removes terminal controls, abbreviates the user's home
// directory, and bounds the result. Error kind remains a separate field.
func SanitizeMessage(message, home string) string {
	if home != "" {
		home = strings.TrimRight(home, `/\`)
		if home != "" {
			message = strings.ReplaceAll(message, home, "~")
		}
	}
	var b strings.Builder
	lastSpace := false
	for _, r := range strings.ToValidUTF8(message, "�") {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		if unicode.IsSpace(r) {
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		b.WriteRune(r)
		lastSpace = false
	}
	clean := strings.TrimSpace(b.String())
	if utf8.RuneCountInString(clean) <= maxMessageRunes {
		return clean
	}
	runes := []rune(clean)
	return string(runes[:maxMessageRunes-1]) + "…"
}

var (
	// warn is accepted by the schema and by the log filter, but only
	// registry.lock.acquisition may carry it; validateEventShape refuses it on
	// every other family.
	allowedLevels     = stringSet("info", "warn", "error")
	allowedComponents = stringSet("cli", "runtime", "session-state", "notify", "focus", "ai", "resource", "usage", "topology", "create", "agent", "registry", "mutation", codexBrokerComponent)
	allowedEvents     = stringSet("command.outcome", "lifecycle.start", "lifecycle.outcome", sessionStateOutcomeEvent, "notify.transition", "focus.transition", "ai.watcher.transition", "ai.ingest.outcome", "resource.sampler.outcome", "usage.collect.outcome", "topology.outcome", "topology.agent.skipped", teardownDecisionEvent, ownerStopEvent, agentGoalEvent, agentSubagentEvent, agentSleepEvent, attentionSyncEvent, questionsSyncEvent, approvalsSyncEvent, controlsSyncEvent, surfaceUnshownEvent, createOutcomeEvent, agentMessageForeignSourceEvent, codexObserverFallbackEvent, claudeRegistrationEvent, claudeHandoffRouteEvent, registryLockAcquisitionEvent, codexBrokerRefusalEvent, mutationLockSummaryEvent, mutationLockWaitEvent)
	allowedResults    = stringSet("started", "success", "error")
	allowedKinds      = stringSet("usage", "exit", "runtime")
	allowedBackends   = stringSet("tmux")
	allowedOperations = stringSet(
		string(OperationSessionCreate),
		string(OperationSessionAttach),
		string(OperationSessionSwitch),
		string(OperationSessionKill),
		string(OperationTmuxApply),
		string(OperationSessionStateSave),
		string(OperationSessionStateAutosave),
		string(OperationSessionStateRestore),
		string(OperationSessionStateDelete),
	)
	allowedCodes = stringSet(
		string(CodeSessionCreateFailed),
		string(CodeSessionAttachFailed),
		string(CodeSessionSwitchFailed),
		string(CodeSessionKillFailed),
		string(CodeSessionTmuxSocketUnreachable),
		string(CodeSessionTmuxExit),
		string(CodeSessionTmuxPermission),
		string(CodeSessionTmuxNotFound),
		string(CodeSessionTmuxRunner),
		string(CodeTmuxApplyFailed),
		string(CodeTmuxApplySocketUnreachable),
		string(CodeTmuxApplyReloadFailed),
		string(CodeTmuxApplyReloadSkipped),
		string(CodeSessionStateSaveFailed),
		string(CodeSessionStateAutosaveFailed),
		string(CodeSessionStateRestoreFailed),
		string(CodeSessionStateDeleteFailed),
		string(CodeNotifyEnqueueFailed),
		string(CodeNotifyDeliveryFailed),
		string(CodeNotifyDeliveryUnavailable),
		string(CodeFocusResolveFailed),
		string(CodeFocusInventoryFailed),
		string(CodeFocusDispatchFailed),
		string(CodeFocusWindowFailed),
		string(CodeFocusPaneFailed),
		string(CodeFocusOutputFailed),
		string(CodeFocusRequestFailed),
	)
	allowedSessionStateSources = stringSet(
		string(SessionStateSourceManual),
		string(SessionStateSourceSettingsLatest),
		string(SessionStateSourceSettingsNamed),
		string(SessionStateSourceAutosave),
		string(SessionStateSourceStartupLatest),
		string(SessionStateSourceStartupNamed),
		string(SessionStateSourcePrune),
	)
	allowedTransitions  = stringSet(string(TransitionNotifyEnqueue), string(TransitionNotifyDelivery), string(TransitionFocusRequest))
	allowedDispositions = stringSet(
		string(DispositionQueued), string(DispositionDeduplicated), string(DispositionDelivered), string(DispositionSuppressed),
		string(DispositionFocused), string(DispositionNotifyOnly), string(DispositionSessionOnly), string(DispositionWindowOnly), string(DispositionFailed),
	)
	allowedProviders = stringSet(
		string(ProviderClaude), string(ProviderCodex), string(ProviderAntigravity), string(ProviderAI), string(ProviderK8s), string(ProviderGit),
		string(ProviderExternal), string(ProviderProjmux), string(ProviderOther),
	)
	allowedAIProviders = stringSet(string(ProviderCodex), string(ProviderClaude), string(ProviderAntigravity), string(ProviderTmuxBell), string(ProviderAI))
	allowedCategories  = stringSet(
		string(CategoryApprovalRequired), string(CategoryInputRequired), string(CategoryResponseComplete), string(CategoryError),
		string(CategorySubagentStopped), string(CategoryTeammateWaiting), string(CategorySelectionRequired), string(CategoryConfirmationRequired),
		string(CategorySessionReady), string(CategorySegmentClick), string(CategoryToastClick), string(CategoryRowSelect), string(CategoryGroupSelect),
		string(CategoryReplyReady), string(CategoryBusyCleared), string(CategoryCustom), string(CategoryOther),
	)
	allowedRoutes = stringSet(
		string(RouteQueue), string(RouteHook), string(RouteNotifySend), string(RouteWSLToast), string(RouteWSLNotifySend),
		string(RouteDisabled), string(RouteDedupe), string(RouteVisiblePane), string(RouteFocusDirect), string(RouteFocusQueue), string(RouteFocusToast),
	)
	allowedAIKinds = stringSet(
		string(AIKindWatcher), string(AIKindPayload), string(AIKindPrompt), string(AIKindPermission), string(AIKindStop),
		string(AIKindNotification), string(AIKindTool), string(AIKindSession), string(AIKindCompact), string(AIKindSubagent),
		string(AIKindTeammate), string(AIKindStatusline), string(AIKindInvocation), string(AIKindLifecycle), string(AIKindBell), string(AIKindUnknown),
	)
	allowedAIResults = stringSet(
		string(AIResultStarted), string(AIResultPaneGone), string(AIResultHookActive), string(AIResultIgnored), string(AIResultFailed),
	)
	allowedAIFailures = stringSet(
		string(AIFailurePayloadInvalid), string(AIFailurePayloadRead), string(AIFailurePayloadOversized), string(AIFailureTargetInvalid),
		string(AIFailureTargetUnmatched), string(AIFailureUnsupportedEvent), string(AIFailureRoute), string(AIFailureWatcherLaunch),
	)
	allowedResourceSources = stringSet(
		string(ResourceSourceSampler), string(ResourceSourceInventory), string(ResourceSourceProjectDiscovery), string(ResourceSourceRefresh),
	)
	allowedResourceResults = stringSet(
		string(ResourceResultUnavailable), string(ResourceResultPartial), string(ResourceResultStale), string(ResourceResultError), string(ResourceResultScanBudgetExceeded),
	)
	allowedUsageProviders = stringSet(
		string(ProviderClaude), string(ProviderCodex), string(ProviderAntigravity), string(ProviderOther),
		string(ProviderProjmux),
	)
	allowedUsageFailures = stringSet(
		string(UsageFailureCollect), string(UsageFailureRowsSkipped),
		string(UsageFailureAppServerUnavailable), string(UsageFailureAppServerUnsupported),
		string(UsageFailureAccountUnsupported), string(UsageFailureAppServerTimeout),
		string(UsageFailureAppServerProtocol), string(UsageFailureAppServerDisconnected),
		string(UsageFailureCredentialsUnavailable), string(UsageFailureCredentialsTokenEmpty),
		string(UsageFailureAuthRejected), string(UsageFailureRateLimited),
		string(UsageFailureHTTPStatus), string(UsageFailureNetwork), string(UsageFailureResponseInvalid),
		string(UsageFailureStateLockTimeout), string(UsageFailureHistoryWrite), string(UsageFailureRefresh),
	)
	allowedUsageSources = stringSet(
		string(UsageSourceAppServer), string(UsageSourceRollout), string(UsageSourceLastKnownGood),
	)
	allowedSurfaceSites     = surfaceSiteSet()
	allowedResourceFailures = stringSet(
		string(ResourceFailureSampleUnavailable), string(ResourceFailureSamplePartial), string(ResourceFailureSampleStale), string(ResourceFailureInventory),
		string(ResourceFailureProjectDiscovery), string(ResourceFailureCollection), string(ResourceFailureScanBudget),
	)
)

func sanitizeEvent(in Event, home string, policies ...*MutationLockPolicy) (Event, error) {
	var policy *MutationLockPolicy
	if len(policies) > 0 {
		policy = policies[0]
	}
	out := in
	if _, ok := allowedLevels[out.Level]; !ok {
		return Event{}, fmt.Errorf("invalid diagnostics level")
	}
	if _, ok := allowedComponents[out.Component]; !ok {
		return Event{}, fmt.Errorf("invalid diagnostics component")
	}
	if _, ok := allowedEvents[out.Event]; !ok {
		return Event{}, fmt.Errorf("invalid diagnostics event")
	}
	if _, ok := allowedResults[out.Result]; !ok {
		return Event{}, fmt.Errorf("invalid diagnostics result")
	}
	if err := validateEventShape(out, policy); err != nil {
		return Event{}, err
	}
	if _, ok := allowedBackends[out.MuxBackend]; !ok {
		return Event{}, fmt.Errorf("invalid diagnostics mux backend")
	}
	if out.Kind != "" {
		if _, ok := allowedKinds[out.Kind]; !ok {
			return Event{}, fmt.Errorf("invalid diagnostics error kind")
		}
	}
	if out.At == "" {
		return Event{}, fmt.Errorf("missing diagnostics timestamp")
	}
	if _, err := time.Parse(time.RFC3339Nano, out.At); err != nil {
		return Event{}, fmt.Errorf("invalid diagnostics timestamp")
	}
	if out.RunID == "" || len(out.RunID) > 96 || !safeIdentifier(out.RunID) {
		return Event{}, fmt.Errorf("invalid diagnostics run id")
	}
	if out.DurationMS < 0 {
		out.DurationMS = 0
	}
	if len(out.Version) > 64 || !safeVersion(out.Version) {
		return Event{}, fmt.Errorf("invalid diagnostics version")
	}
	class := classifyRecorded([]string{out.Command, out.Subcommand})
	if out.Command != "" && class.Command != out.Command {
		return Event{}, fmt.Errorf("unsafe diagnostics command")
	}
	if out.Subcommand != "" && class.Subcommand != out.Subcommand {
		return Event{}, fmt.Errorf("unsafe diagnostics subcommand")
	}
	out.Message = SanitizeMessage(out.Message, home)
	return out, nil
}

func validateEventShape(event Event, policies ...*MutationLockPolicy) error {
	var policy *MutationLockPolicy
	if len(policies) > 0 {
		policy = policies[0]
	}
	if event.Event == mutationLockSummaryEvent || event.Event == mutationLockWaitEvent {
		return validateMutationLockEvent(event, policy)
	}
	if event.Component == "mutation" {
		return fmt.Errorf("mutation lock fields on unrelated event")
	}
	// Checked before any family's own validator returns, so every family but
	// the tmux.apply lifecycle.outcome refuses the apply breakdown fields.
	if err := validateApplyBreakdown(event); err != nil {
		return err
	}
	if event.Event == questionsSyncEvent || event.Event == approvalsSyncEvent || event.Event == controlsSyncEvent {
		return validateSavedSyncEvent(event)
	}
	if event.Event == attentionSyncEvent {
		return validateAttentionSyncEvent(event)
	}
	if event.Event == ownerStopEvent {
		return validateOwnerStopEvent(event)
	}
	if event.Generation != "" || event.OwnerPID != 0 || event.OwnerPPID != 0 || event.ParentComm != "" {
		return fmt.Errorf("owner stop fields on unrelated event")
	}
	if event.Event == codexBrokerRefusalEvent {
		return validateCodexBrokerRefusalEvent(event)
	}
	if event.Component == codexBrokerComponent || event.DialStage != "" {
		return fmt.Errorf("codex broker refusal fields on unrelated event")
	}
	if event.Event == registryLockAcquisitionEvent {
		return validateRegistryLockEvent(event)
	}
	if event.Level == "warn" || event.Component == "registry" || event.WaitMS != nil {
		return fmt.Errorf("registry lock fields on unrelated event")
	}
	if event.Event == agentMessageForeignSourceEvent {
		return validateAgentMessageForeignSourceEvent(event)
	}
	if event.Event == agentGoalEvent {
		return validateAgentGoalEvent(event)
	}
	if event.Event == agentSubagentEvent {
		return validateAgentSubagentEvent(event)
	}
	if event.Event == agentSleepEvent {
		return validateAgentSleepEvent(event)
	}
	if event.Event == codexObserverFallbackEvent {
		return validateCodexObserverFallbackEvent(event)
	}
	if event.Event == claudeRegistrationEvent {
		return validateClaudeRegistrationEvent(event)
	}
	if event.Event == claudeHandoffRouteEvent {
		return validateClaudeHandoffRouteEvent(event)
	}
	if event.Component == "agent" || event.AgentUID != "" {
		return fmt.Errorf("agent message fields on unrelated event")
	}
	if event.Event == createOutcomeEvent {
		return validateCreateOutcomeEvent(event)
	}
	if event.Component == "create" || event.LockHeldMS != nil || event.hasCreatePhaseFields() {
		return fmt.Errorf("create fields on unrelated event")
	}
	if event.Event == teardownDecisionEvent {
		return validateTeardownDecisionEvent(event)
	}
	if event.hasTeardownFields() {
		return fmt.Errorf("teardown decision fields on unrelated event")
	}
	if event.Event == "topology.outcome" || event.Event == "topology.agent.skipped" {
		return validateTopologyEvent(event)
	}
	if event.hasTopologyCounts() {
		return fmt.Errorf("topology counts on unrelated event")
	}
	switch event.Event {
	case "command.outcome":
		if event.Result == "started" || event.Operation != "" || event.Code != "" || event.Source != "" || event.hasCounts() || event.hasNotifyFocusFields() || event.hasAIFields() || event.hasResourceFields() {
			return fmt.Errorf("invalid command outcome shape")
		}
	case "lifecycle.start":
		if event.Result != "started" || event.Level != "info" || event.Operation == "" || event.Code != "" || event.Kind != "" || event.Message != "" || event.Command != "" || event.Subcommand != "" || event.Source != "" || event.hasCounts() || event.hasNotifyFocusFields() || event.hasAIFields() || event.hasResourceFields() {
			return fmt.Errorf("invalid lifecycle start shape")
		}
		if !runtimeOperation(Operation(event.Operation)) {
			return fmt.Errorf("invalid lifecycle operation")
		}
	case "lifecycle.outcome":
		if event.Result == "started" || event.Operation == "" || event.Command != "" || event.Subcommand != "" || event.Message != "" || event.Source != "" || event.hasCounts() || event.hasNotifyFocusFields() || event.hasAIFields() || event.hasResourceFields() {
			return fmt.Errorf("invalid lifecycle outcome shape")
		}
		if event.Result == "error" && (event.Level != "error" || event.Kind != "runtime" || event.Code == "") {
			return fmt.Errorf("invalid lifecycle error shape")
		}
		if event.Result == "success" && (event.Level != "info" || event.Kind != "") {
			return fmt.Errorf("invalid lifecycle success shape")
		}
		if event.Result == "success" && event.Code != "" && event.Code != string(CodeTmuxApplyReloadSkipped) {
			return fmt.Errorf("invalid lifecycle success code")
		}
		if event.Result == "error" && event.Code == string(CodeTmuxApplyReloadSkipped) {
			return fmt.Errorf("invalid lifecycle error code")
		}
		if !runtimeOperation(Operation(event.Operation)) {
			return fmt.Errorf("invalid lifecycle operation")
		}
		if !operationAcceptsCode(Operation(event.Operation), Code(event.Code)) {
			return fmt.Errorf("invalid lifecycle operation code")
		}
	case sessionStateOutcomeEvent:
		if event.Component != "session-state" || event.Result == "started" || event.Operation == "" || event.Command != "" || event.Subcommand != "" || event.Message != "" || event.hasNotifyFocusFields() || event.hasAIFields() || event.hasResourceFields() {
			return fmt.Errorf("invalid session-state outcome shape")
		}
		if event.Source != "" {
			if _, ok := allowedSessionStateSources[event.Source]; !ok {
				return fmt.Errorf("invalid session-state source")
			}
		}
		operation := Operation(event.Operation)
		if !sessionStateOperation(operation) {
			return fmt.Errorf("invalid session-state operation")
		}
		if event.Result == "error" {
			if event.Level != "error" || event.Kind != "runtime" || event.Code != string(sessionStateFailureCode(operation)) || event.hasCounts() {
				return fmt.Errorf("invalid session-state error shape")
			}
		} else if event.Result == "success" {
			if event.Level != "info" || event.Kind != "" || event.Code != "" {
				return fmt.Errorf("invalid session-state success shape")
			}
			if operation == OperationSessionStateAutosave {
				return fmt.Errorf("invalid session-state autosave success")
			}
			if operation == OperationSessionStateDelete {
				if event.ItemCount == nil || event.hasSnapshotCounts() {
					return fmt.Errorf("invalid session-state delete counts")
				}
			} else if event.ItemCount != nil || !event.hasAllSnapshotCounts() {
				return fmt.Errorf("invalid session-state snapshot counts")
			}
		}
		if !event.nonNegativeCounts() {
			return fmt.Errorf("invalid session-state count")
		}
	case "notify.transition", "focus.transition":
		if event.Command != "" || event.Subcommand != "" || event.Message != "" || event.Operation != "" || event.Source != "" || event.hasCounts() || event.hasAIFields() || event.hasResourceFields() {
			return fmt.Errorf("invalid notify/focus transition shape")
		}
		if _, ok := allowedTransitions[event.Transition]; !ok {
			return fmt.Errorf("invalid notify/focus transition")
		}
		if _, ok := allowedDispositions[event.Disposition]; !ok {
			return fmt.Errorf("invalid notify/focus disposition")
		}
		if _, ok := allowedProviders[event.Provider]; !ok {
			return fmt.Errorf("invalid notify/focus provider")
		}
		if _, ok := allowedCategories[event.Category]; !ok {
			return fmt.Errorf("invalid notify/focus category")
		}
		if _, ok := allowedRoutes[event.Route]; !ok {
			return fmt.Errorf("invalid notify/focus route")
		}
		if event.Event == "notify.transition" {
			if event.Component != "notify" || event.Transition == string(TransitionFocusRequest) {
				return fmt.Errorf("invalid notify transition family")
			}
		} else if event.Component != "focus" || event.Transition != string(TransitionFocusRequest) {
			return fmt.Errorf("invalid focus transition family")
		}
		if !notifyFocusTupleMatches(event) {
			return fmt.Errorf("invalid notify/focus transition tuple")
		}
		if event.Disposition == string(DispositionFailed) {
			if event.Level != "error" || event.Result != "error" || event.Kind != "runtime" || event.Code == "" {
				return fmt.Errorf("invalid notify/focus error shape")
			}
		} else if event.Level != "info" || event.Result != "success" || event.Kind != "" || event.Code != "" {
			return fmt.Errorf("invalid notify/focus success shape")
		}
		if !notifyFocusCodeMatches(event) {
			return fmt.Errorf("invalid notify/focus code")
		}
	case "ai.watcher.transition", "ai.ingest.outcome":
		if event.Component != "ai" || event.Command != "" || event.Subcommand != "" || event.Message != "" || event.Operation != "" || event.Code != "" || event.Source != "" || event.hasCounts() || event.Transition != "" || event.Disposition != "" || event.Category != "" || event.Route != "" || event.hasResourceFields() {
			return fmt.Errorf("invalid ai diagnostic shape")
		}
		if _, ok := allowedAIProviders[event.Provider]; !ok {
			return fmt.Errorf("invalid ai provider")
		}
		if _, ok := allowedAIKinds[event.AIKind]; !ok {
			return fmt.Errorf("invalid ai event kind")
		}
		if _, ok := allowedAIResults[event.AIResult]; !ok {
			return fmt.Errorf("invalid ai result")
		}
		if event.Failure != "" {
			if _, ok := allowedAIFailures[event.Failure]; !ok {
				return fmt.Errorf("invalid ai failure")
			}
		}
		if !aiTupleMatches(event) {
			return fmt.Errorf("invalid ai diagnostic tuple")
		}
	case surfaceUnshownEvent:
		// A committed mutation whose result line was lost. The record exists to
		// be counted, so it carries nothing but the seam that owed the line.
		if event.Component != "runtime" || event.Level != "error" || event.Result != "error" || event.Kind != "runtime" ||
			event.Command != "" || event.Subcommand != "" || event.Message != "" || event.Operation != "" || event.Code != "" ||
			event.hasCounts() || event.hasNotifyFocusFields() || event.hasAIFields() || event.hasResourceFields() {
			return fmt.Errorf("invalid surface unshown shape")
		}
		if _, ok := allowedSurfaceSites[event.Source]; !ok {
			return fmt.Errorf("invalid surface unshown site")
		}
	case "resource.sampler.outcome":
		if event.Component != "resource" || event.Command != "" || event.Subcommand != "" || event.Message != "" || event.Operation != "" || event.Code != "" || event.hasCounts() || event.hasNotifyFocusFields() || event.AIKind != "" || event.AIResult != "" {
			return fmt.Errorf("invalid resource diagnostic shape")
		}
		if _, ok := allowedResourceSources[event.Source]; !ok {
			return fmt.Errorf("invalid resource source")
		}
		if _, ok := allowedResourceResults[event.ResourceResult]; !ok {
			return fmt.Errorf("invalid resource result")
		}
		if _, ok := allowedResourceFailures[event.Failure]; !ok {
			return fmt.Errorf("invalid resource failure")
		}
		if !resourceTupleMatches(event) {
			return fmt.Errorf("invalid resource diagnostic tuple")
		}
	case "usage.collect.outcome":
		if event.Component != "usage" || event.Command != "" || event.Subcommand != "" || event.Message != "" ||
			event.Operation != "" || event.Code != "" || event.hasCounts() ||
			event.Transition != "" || event.Disposition != "" || event.Category != "" || event.Route != "" ||
			event.AIKind != "" || event.AIResult != "" || event.hasResourceFields() {
			return fmt.Errorf("invalid usage diagnostic shape")
		}
		if _, ok := allowedUsageProviders[event.Provider]; !ok {
			return fmt.Errorf("invalid usage provider")
		}
		if _, ok := allowedUsageFailures[event.Failure]; !ok {
			return fmt.Errorf("invalid usage failure")
		}
		if event.Source != "" {
			if _, ok := allowedUsageSources[event.Source]; !ok {
				return fmt.Errorf("invalid usage source")
			}
		}
		if !usageTupleMatches(event) {
			return fmt.Errorf("invalid usage diagnostic tuple")
		}
	}
	if event.Operation != "" {
		if _, ok := allowedOperations[event.Operation]; !ok {
			return fmt.Errorf("invalid diagnostics operation")
		}
	}
	if event.Code != "" {
		if _, ok := allowedCodes[event.Code]; !ok {
			return fmt.Errorf("invalid diagnostics code")
		}
	}
	return nil
}

func notifyFocusTupleMatches(event Event) bool {
	disposition := Disposition(event.Disposition)
	route := Route(event.Route)
	switch Transition(event.Transition) {
	case TransitionNotifyEnqueue:
		if route != RouteQueue {
			return false
		}
		return disposition == DispositionQueued || disposition == DispositionDeduplicated || disposition == DispositionFailed
	case TransitionNotifyDelivery:
		switch route {
		case RouteDisabled, RouteDedupe, RouteVisiblePane:
			return disposition == DispositionSuppressed
		case RouteHook, RouteNotifySend, RouteWSLToast, RouteWSLNotifySend:
			return disposition == DispositionDelivered || disposition == DispositionFailed
		default:
			return false
		}
	case TransitionFocusRequest:
		switch route {
		case RouteFocusDirect, RouteFocusQueue, RouteFocusToast:
			switch disposition {
			case DispositionFocused, DispositionNotifyOnly, DispositionSessionOnly, DispositionWindowOnly, DispositionFailed:
				return true
			}
		}
	}
	return false
}

func notifyFocusCodeMatches(event Event) bool {
	code := Code(event.Code)
	if event.Disposition != string(DispositionFailed) {
		return code == ""
	}
	switch event.Transition {
	case string(TransitionNotifyEnqueue):
		return code == CodeNotifyEnqueueFailed
	case string(TransitionNotifyDelivery):
		if code == CodeNotifyDeliveryUnavailable {
			return event.Route == string(RouteNotifySend)
		}
		return code == CodeNotifyDeliveryFailed
	case string(TransitionFocusRequest):
		switch code {
		case CodeFocusResolveFailed, CodeFocusInventoryFailed, CodeFocusDispatchFailed, CodeFocusWindowFailed, CodeFocusPaneFailed, CodeFocusOutputFailed, CodeFocusRequestFailed:
			return true
		}
	}
	return false
}

func runtimeOperation(operation Operation) bool {
	switch operation {
	case OperationSessionCreate, OperationSessionAttach, OperationSessionSwitch, OperationSessionKill, OperationTmuxApply:
		return true
	default:
		return false
	}
}

func (event Event) hasSnapshotCounts() bool {
	return event.WindowCount != nil || event.PaneCount != nil || event.ShellRecipeCount != nil || event.AgentRecipeCount != nil || event.StartupRecipeCount != nil
}

func (event Event) hasAllSnapshotCounts() bool {
	return event.WindowCount != nil && event.PaneCount != nil && event.ShellRecipeCount != nil && event.AgentRecipeCount != nil && event.StartupRecipeCount != nil
}

func (event Event) hasTopologyCounts() bool {
	return event.ResumedCount != nil || event.SkippedCount != nil
}
func (event Event) hasCounts() bool {
	return event.hasSnapshotCounts() || event.ItemCount != nil || event.hasTopologyCounts()
}

func (event Event) hasNotifyFocusFields() bool {
	return event.Transition != "" || event.Disposition != "" || event.Provider != "" || event.Category != "" || event.Route != ""
}

func (event Event) hasAIFields() bool {
	return event.AIKind != "" || event.AIResult != "" || event.Failure != ""
}

func (event Event) hasResourceFields() bool { return event.ResourceResult != "" }

// hasCreatePhaseFields reports any of the create.outcome lock breakdown
// fields, which no other family may carry.
func (event Event) hasCreatePhaseFields() bool {
	for _, value := range event.createPhaseFields() {
		if value != nil {
			return true
		}
	}
	return event.SpawnToReleaseMS != nil
}

// createPhaseFields lists the phase fields in CreatePhase order.
func (event Event) createPhaseFields() [createPhaseCount]*int64 {
	return [createPhaseCount]*int64{
		event.PhaseGuardMS, event.PhaseFirstReconcileMS, event.PhaseOperationMS,
		event.PhaseSecondReconcileMS, event.PhaseReproveMS, event.PhaseStoreWriteMS,
	}
}

func (event Event) nonNegativeCounts() bool {
	for _, value := range []*int{event.WindowCount, event.PaneCount, event.ShellRecipeCount, event.AgentRecipeCount, event.StartupRecipeCount, event.ItemCount, event.ResumedCount, event.SkippedCount} {
		if value != nil && *value < 0 {
			return false
		}
	}
	return true
}

func operationAcceptsCode(operation Operation, code Code) bool {
	if code == "" {
		return true
	}
	switch operation {
	case OperationSessionCreate:
		// Ensure/restore may create and then activate the session.
		return code == CodeSessionCreateFailed || code == CodeSessionAttachFailed || code == CodeSessionSwitchFailed || sessionTmuxFailureCode(code)
	case OperationSessionAttach:
		// Attached-session kill flows first move to a fallback, then kill.
		return code == CodeSessionAttachFailed || code == CodeSessionKillFailed || sessionTmuxFailureCode(code)
	case OperationSessionSwitch:
		// In-tmux kill flows first move to a fallback, then kill.
		return code == CodeSessionSwitchFailed || code == CodeSessionKillFailed
	case OperationSessionKill:
		// Auto-attach may prune, ensure/create a fallback, then activate it.
		return code == CodeSessionKillFailed || code == CodeSessionCreateFailed || code == CodeSessionAttachFailed || code == CodeSessionSwitchFailed
	case OperationTmuxApply:
		return code == CodeTmuxApplyFailed || code == CodeTmuxApplySocketUnreachable || code == CodeTmuxApplyReloadFailed || code == CodeTmuxApplyReloadSkipped
	default:
		return false
	}
}

func sessionTmuxFailureCode(code Code) bool {
	switch code {
	case CodeSessionTmuxSocketUnreachable, CodeSessionTmuxExit, CodeSessionTmuxPermission, CodeSessionTmuxNotFound, CodeSessionTmuxRunner:
		return true
	default:
		return false
	}
}

// ValidLevel reports whether value is in the stable severity allowlist.
func ValidLevel(value string) bool {
	_, ok := allowedLevels[value]
	return ok
}

func safeIdentifier(value string) bool {
	for _, r := range value {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func safeVersion(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) || unicode.IsSpace(r) || r == '/' || r == '\\' {
			return false
		}
	}
	return true
}

func stringSet(values ...string) map[string]struct{} {
	out := make(map[string]struct{}, len(values))
	for _, value := range values {
		out[value] = struct{}{}
	}
	return out
}
