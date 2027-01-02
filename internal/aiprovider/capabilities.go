package aiprovider

import (
	"slices"
	"strings"
)

// AgentSupportMode is the closed static implementation class of one Agent
// action for one provider. It says what the binary implements; it does not say
// whether a particular live Agent is currently eligible to run the action.
type AgentSupportMode string

const (
	SupportGenericRegistry AgentSupportMode = "generic-registry"
	SupportProviderResume  AgentSupportMode = "provider-resume"
	SupportNativeExact     AgentSupportMode = "native-exact-control"
	SupportProviderHook    AgentSupportMode = "provider-hook"
	SupportReadOnlyAdapter AgentSupportMode = "read-only-adapter"
	SupportCoordination    AgentSupportMode = "coordination-broker"
	SupportUnsupported     AgentSupportMode = "unsupported"
)

// CompletionPrecision records the strongest completion evidence the current
// implementation can associate with an action. It is deliberately separate
// from support mode: a hook write, a provider launch, and an exact native turn
// are all supported operations, but they do not complete at the same boundary.
type CompletionPrecision string

const (
	CompletionNone              CompletionPrecision = "none"
	CompletionRegistryRead      CompletionPrecision = "registry-read"
	CompletionRegistryCommit    CompletionPrecision = "registry-commit"
	CompletionProviderLaunch    CompletionPrecision = "provider-launch"
	CompletionExactTurn         CompletionPrecision = "exact-turn"
	CompletionExactApproval     CompletionPrecision = "exact-approval"
	CompletionPlanPreview       CompletionPrecision = "plan-preview"
	CompletionLocalConfigCommit CompletionPrecision = "local-config-commit"
	CompletionProviderSnapshot  CompletionPrecision = "provider-snapshot"
	CompletionBrokerAccepted    CompletionPrecision = "broker-accepted"
	CompletionTargetClaim       CompletionPrecision = "target-self-claim"
	CompletionDeliveryReceipt   CompletionPrecision = "delivery-receipt"
	CompletionInteractionIdle   CompletionPrecision = "interaction-idle"
	CompletionProcessWait       CompletionPrecision = "process-wait"
)

// AgentCapabilityCell is one and only one provider cell for an action.
type AgentCapabilityCell struct {
	Provider            ID                  `json:"provider"`
	Mode                AgentSupportMode    `json:"mode"`
	CompletionPrecision CompletionPrecision `json:"completionPrecision"`
}

// AgentAction describes one leaf action in the provider-neutral Agent
// vocabulary. Callable false reserves a future vocabulary cell without adding
// a parser node or executable placeholder.
type AgentAction struct {
	ID       string                `json:"action"`
	Group    string                `json:"group"`
	Route    string                `json:"route,omitempty"`
	Callable bool                  `json:"callable"`
	Cells    []AgentCapabilityCell `json:"-"`
}

var providerOrder = []ID{Codex, Claude, Antigravity, Grok}

func cells(mode AgentSupportMode, precision CompletionPrecision) []AgentCapabilityCell {
	out := make([]AgentCapabilityCell, 0, len(providerOrder))
	for _, provider := range AgentProviders() {
		out = append(out, AgentCapabilityCell{Provider: provider, Mode: mode, CompletionPrecision: precision})
	}
	return out
}

func codexOnly(precision CompletionPrecision) []AgentCapabilityCell {
	out := make([]AgentCapabilityCell, 0, len(providerOrder))
	for _, provider := range AgentProviders() {
		cell := AgentCapabilityCell{Provider: provider, Mode: SupportUnsupported, CompletionPrecision: CompletionNone}
		if provider == Codex {
			cell.Mode = SupportNativeExact
			cell.CompletionPrecision = precision
		}
		out = append(out, cell)
	}
	return out
}

// claudeOnly marks Claude supported with mode and every other provider an
// explicit unsupported cell.
func claudeOnly(mode AgentSupportMode, precision CompletionPrecision) []AgentCapabilityCell {
	out := make([]AgentCapabilityCell, 0, len(providerOrder))
	for _, provider := range AgentProviders() {
		cell := AgentCapabilityCell{Provider: provider, Mode: SupportUnsupported, CompletionPrecision: CompletionNone}
		if provider == Claude {
			cell.Mode = mode
			cell.CompletionPrecision = precision
		}
		out = append(out, cell)
	}
	return out
}

// integrationCells follows the registry: a provider without managed hooks is an
// explicit unsupported cell.
func integrationCells(precision CompletionPrecision) []AgentCapabilityCell {
	out := cells(SupportProviderHook, precision)
	for i := range out {
		if metadata, ok := Lookup(string(out[i].Provider)); !ok || !metadata.Integrate.Supported {
			out[i].Mode, out[i].CompletionPrecision = SupportUnsupported, CompletionNone
		}
	}
	return out
}

// codexAndACPTurnCells adds the ACP providers named to Codex. Grok is left out
// of input to a running turn.
func codexAndACPTurnCells(acp ...ID) []AgentCapabilityCell {
	out := codexOnly(CompletionExactTurn)
	for i := range out {
		if slices.Contains(acp, out[i].Provider) {
			out[i].Mode = SupportNativeExact
			out[i].CompletionPrecision = CompletionExactTurn
		}
	}
	return out
}

func questionCells(precision CompletionPrecision) []AgentCapabilityCell {
	out := claudeOnly(SupportProviderHook, precision)
	for i := range out {
		if out[i].Provider == Codex || out[i].Provider == Antigravity {
			out[i].Mode = SupportNativeExact
			out[i].CompletionPrecision = precision
		}
	}
	return out
}

// questionSettingCells leaves out Antigravity: its forms are always held, so the
// per-Agent compatibility commands have never had anything to change there.
func questionSettingCells() []AgentCapabilityCell {
	out := questionCells(CompletionRegistryCommit)
	for i := range out {
		if out[i].Provider == Antigravity {
			out[i].Mode, out[i].CompletionPrecision = SupportUnsupported, CompletionNone
		}
	}
	return out
}

func sessionListCells() []AgentCapabilityCell {
	out := claudeOnly(SupportProviderHook, CompletionRegistryRead)
	for i := range out {
		if out[i].Provider == Codex || out[i].Provider == Antigravity {
			out[i].Mode = SupportNativeExact
			out[i].CompletionPrecision = CompletionRegistryRead
		}
	}
	return out
}

// usageAdapters marks only registry providers with a usage adapter as
// supported; the rest are explicit unsupported cells.
func usageAdapters(precision CompletionPrecision) []AgentCapabilityCell {
	out := make([]AgentCapabilityCell, 0, len(providerOrder))
	for _, provider := range AgentProviders() {
		cell := AgentCapabilityCell{Provider: provider, Mode: SupportUnsupported, CompletionPrecision: CompletionNone}
		if metadata, ok := Lookup(string(provider)); ok && metadata.UsageSupported && metadata.UsageModel == string(provider) {
			cell.Mode = SupportReadOnlyAdapter
			cell.CompletionPrecision = precision
		}
		out = append(out, cell)
	}
	return out
}

func coordination(precision CompletionPrecision, providers ...ID) []AgentCapabilityCell {
	out := make([]AgentCapabilityCell, 0, len(providerOrder))
	for _, provider := range AgentProviders() {
		cell := AgentCapabilityCell{Provider: provider, Mode: SupportUnsupported, CompletionPrecision: CompletionNone}
		if slices.Contains(providers, provider) {
			cell.Mode = SupportCoordination
			cell.CompletionPrecision = precision
		}
		out = append(out, cell)
	}
	return out
}

// agentActions is the authoritative action x provider matrix. The first nine
// groups are the current public `projmux agent` groups. message and wait are
// provider-neutral coordination actions; unsupported provider directions stay
// explicit cells rather than falling through to another transport.
var agentActions = []AgentAction{
	{ID: "status.get", Group: "status", Route: "agent status", Callable: true, Cells: cells(SupportGenericRegistry, CompletionRegistryRead)},
	{ID: "status.set", Group: "status", Route: "agent status", Callable: true, Cells: cells(SupportGenericRegistry, CompletionRegistryCommit)},
	{ID: "topic.get", Group: "topic", Route: "agent topic", Callable: true, Cells: cells(SupportGenericRegistry, CompletionRegistryRead)},
	{ID: "topic.set", Group: "topic", Route: "agent topic", Callable: true, Cells: cells(SupportGenericRegistry, CompletionRegistryCommit)},
	{ID: "topic.clear", Group: "topic", Route: "agent topic", Callable: true, Cells: cells(SupportGenericRegistry, CompletionRegistryCommit)},
	{ID: "stop", Group: "stop", Route: "agent stop", Callable: true, Cells: cells(SupportNativeExact, CompletionProcessWait)},
	{ID: "mark-offline", Group: "mark-offline", Route: "agent mark-offline", Callable: true, Cells: cells(SupportGenericRegistry, CompletionRegistryCommit)},
	{ID: "resume", Group: "resume", Route: "agent resume", Callable: true, Cells: cells(SupportProviderResume, CompletionProviderLaunch)},
	{ID: "relaunch", Group: "relaunch", Route: "agent relaunch", Callable: true, Cells: cells(SupportProviderResume, CompletionProviderLaunch)},
	{ID: "instructions.attach", Group: "instructions", Route: "agent instructions attach", Callable: true, Cells: claudeOnly(SupportProviderResume, CompletionProviderLaunch)},
	{ID: "instructions.detach", Group: "instructions", Route: "agent instructions detach", Callable: true, Cells: claudeOnly(SupportProviderResume, CompletionProviderLaunch)},
	{ID: "persona.attach", Group: "persona", Route: "agent instructions attach", Callable: true, Cells: claudeOnly(SupportProviderResume, CompletionProviderLaunch)},
	{ID: "persona.detach", Group: "persona", Route: "agent instructions detach", Callable: true, Cells: claudeOnly(SupportProviderResume, CompletionProviderLaunch)},
	{ID: "turn.start", Group: "turn", Route: "agent turn start", Callable: true, Cells: codexAndACPTurnCells(Antigravity, Grok)},
	{ID: "turn.steer", Group: "turn", Route: "agent turn steer", Callable: true, Cells: codexAndACPTurnCells(Antigravity)},
	{ID: "turn.deliver", Group: "turn", Route: "agent turn deliver", Callable: true, Cells: codexAndACPTurnCells(Antigravity)},
	{ID: "turn.interrupt", Group: "turn", Route: "agent turn interrupt", Callable: true, Cells: codexAndACPTurnCells(Antigravity, Grok)},
	{ID: "approval.review", Group: "approval", Route: "agent approval review", Callable: true, Cells: codexOnly(CompletionExactApproval)},
	{ID: "review", Group: "review", Route: "agent review", Callable: true, Cells: codexOnly(CompletionExactTurn)},
	{ID: "integrate.install", Group: "integrate", Route: "agent integrate", Callable: true, Cells: integrationCells(CompletionLocalConfigCommit)},
	{ID: "integrate.remove", Group: "integrate", Route: "agent integrate", Callable: true, Cells: integrationCells(CompletionLocalConfigCommit)},
	{ID: "integrate.dry-run", Group: "integrate", Route: "agent integrate", Callable: true, Cells: integrationCells(CompletionPlanPreview)},
	{ID: "usage", Group: "usage", Route: "agent usage", Callable: true, Cells: usageAdapters(CompletionProviderSnapshot)},
	{ID: "message.send", Group: "message", Route: "agent message send", Callable: true, Cells: coordination(CompletionBrokerAccepted, Codex, Claude, Antigravity)},
	{ID: "message.status", Group: "message", Route: "agent message status", Callable: true, Cells: coordination(CompletionDeliveryReceipt, Codex, Claude, Antigravity)},
	{ID: "wait.idle", Group: "wait", Route: "agent wait", Callable: true, Cells: cells(SupportGenericRegistry, CompletionInteractionIdle)},
	{ID: "question.enable", Group: "question", Route: "agent question enable", Callable: true, Cells: questionSettingCells()},
	{ID: "question.disable", Group: "question", Route: "agent question disable", Callable: true, Cells: questionSettingCells()},
	{ID: "question.list", Group: "question", Route: "agent question list", Callable: true, Cells: questionCells(CompletionRegistryRead)},
	{ID: "question.answer", Group: "question", Route: "agent question answer", Callable: true, Cells: questionCells(CompletionLocalConfigCommit)},
	{ID: "sessions.list", Group: "sessions", Route: "agent sessions list", Callable: true, Cells: sessionListCells()},
}

// IntegrationTarget is a target accepted by `agent integrate`. tmux-bell is a
// provider-independent event source, so Provider is empty for that row.
type IntegrationTarget struct {
	ID       string `json:"id"`
	Provider ID     `json:"provider,omitempty"`
}

var integrationTargets = []IntegrationTarget{
	{ID: string(Codex), Provider: Codex},
	{ID: string(Claude), Provider: Claude},
	{ID: string(Antigravity), Provider: Antigravity},
	{ID: "tmux-bell"},
}

// AgentActions returns a defensive copy in stable documentation order.
func AgentActions() []AgentAction {
	out := make([]AgentAction, len(agentActions))
	for i, action := range agentActions {
		action.Cells = slices.Clone(action.Cells)
		out[i] = action
	}
	return out
}

// AgentProviders returns the closed provider dimension in projection order.
func AgentProviders() []ID { return slices.Clone(providerOrder) }

// UsageTargets returns the provider adapters plus the provider-neutral fan-out
// token advertised by `agent usage --model`. Providers without a usage adapter
// are still accepted by the command (they print unsupported guidance) but are
// not advertised.
func UsageTargets() []string {
	out := make([]string, 0, len(providerOrder)+1)
	for _, provider := range providerOrder {
		if metadata, ok := Lookup(string(provider)); ok && metadata.UsageSupported && metadata.UsageModel == string(provider) {
			out = append(out, string(provider))
		}
	}
	return append(out, "all")
}

// AgentGroups returns the current callable groups in public help order.
func AgentGroups() []string {
	var groups []string
	for _, action := range agentActions {
		if !action.Callable || slices.Contains(groups, action.Group) {
			continue
		}
		groups = append(groups, action.Group)
	}
	return groups
}

// LookupAgentCapability returns the unique cell for action and provider.
func LookupAgentCapability(actionID string, provider ID) (AgentAction, AgentCapabilityCell, bool) {
	actionID = strings.TrimSpace(actionID)
	for _, action := range agentActions {
		if action.ID != actionID {
			continue
		}
		for _, cell := range action.Cells {
			if cell.Provider == provider {
				action.Cells = slices.Clone(action.Cells)
				return action, cell, true
			}
		}
		return AgentAction{}, AgentCapabilityCell{}, false
	}
	return AgentAction{}, AgentCapabilityCell{}, false
}

// IntegrationTargets returns the exact accepted target inventory.
func IntegrationTargets() []IntegrationTarget { return slices.Clone(integrationTargets) }

// IntegrationCommand returns the canonical install spelling for a catalogued
// target. Empty means the target is not part of the public integration set.
func IntegrationCommand(targetID string) string {
	targetID = strings.TrimSpace(targetID)
	for _, target := range IntegrationTargets() {
		if target.ID == targetID {
			return "projmux agent integrate " + target.ID
		}
	}
	return ""
}
