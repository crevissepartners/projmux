package runtime

import (
	"cmp"
	"fmt"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// RelaunchSurface names the caller of the relaunch route judgment. The CLI and
// the SDK read an Agent's process source differently, and the judgment keeps
// both readings instead of unifying them.
type RelaunchSurface int

const (
	// RelaunchSurfaceCLI is `agent relaunch`: exactly one process Pane of a
	// supported Agent is a process source, and the process runtime may
	// admit the relaunch itself.
	RelaunchSurfaceCLI RelaunchSurface = iota
	// RelaunchSurfaceSDK is Client.RelaunchAgent: any Pane of the process kind
	// is a process source, and every host move goes to the process route.
	RelaunchSurfaceSDK
)

// RelaunchRoute is the path one relaunch request takes.
type RelaunchRoute string

const (
	// RelaunchRouteTmux is the tmux relaunch: plan, then restart.
	RelaunchRouteTmux RelaunchRoute = "tmux"
	// RelaunchRouteProcess is the process relaunch. For the SDK it also carries
	// every host move and an unfinished Codex host transfer.
	RelaunchRouteProcess RelaunchRoute = "process"
	// RelaunchRouteHostChange is the CLI's execution host change (--host names
	// a host the Agent does not run on).
	RelaunchRouteHostChange RelaunchRoute = "host-change"
	// RelaunchRouteCodexHostTransfer is the CLI's recovery of an unfinished
	// Codex host transfer journal.
	RelaunchRouteCodexHostTransfer RelaunchRoute = "codex-host-transfer"
	// RelaunchRouteHandled is a request the CLI's process runtime admitted; the
	// admission's own error, if any, is the result.
	RelaunchRouteHandled RelaunchRoute = "handled"
)

// RelaunchRouteRefusal names a refusal the route judgment makes. The caller
// words it: the services own the decision, the surfaces own the text.
type RelaunchRouteRefusal int

const (
	// RelaunchRouteNoRefusal is a judgment that routed.
	RelaunchRouteNoRefusal RelaunchRouteRefusal = iota
	// RelaunchRefusalDetachNeedsProcess is a --detach whose destination is not
	// a process host (CLI).
	RelaunchRefusalDetachNeedsProcess
	// RelaunchRefusalPromptNeedsProcess is a first prompt on a tmux relaunch (CLI).
	RelaunchRefusalPromptNeedsProcess
	// RelaunchRefusalHostLostScope is an AllowHostLost that does not recover a
	// process Agent on its own host (SDK).
	RelaunchRefusalHostLostScope
	// RelaunchRefusalPrepareScope is a Prepare that is not a same-host process
	// Claude relaunch with Detach and an empty Prompt (SDK).
	RelaunchRefusalPrepareScope
	// RelaunchRefusalProcessInputs is a Detach, Prompt or Binding without a
	// process destination or source (SDK).
	RelaunchRefusalProcessInputs
)

// RelaunchRouteRequest is what the route judgment reads of one relaunch.
type RelaunchRouteRequest struct {
	Surface  RelaunchSurface
	Registry metadata.Registry
	Target   metadata.Agent
	// Host is the requested execution host, "" when omitted.
	Host   string
	Detach bool
	// PromptGiven is a prompt that is not the empty string; PromptHasText is
	// one with text beyond white space.
	PromptGiven, PromptHasText bool
	// BindingGiven is a process binding input (SDK).
	BindingGiven bool
	// AllowHostLost and Prepare are the SDK's two scope-limited modes.
	AllowHostLost, Prepare bool
	// PendingCodexTransfer reports an unfinished Codex host transfer journal.
	// It is asked only for a Codex Agent, at the point the surface orders it.
	PendingCodexTransfer func() (bool, error)
	// Admit is the CLI's process runtime admission of the relaunch. It is asked
	// only after every process route declined.
	Admit func() (handled bool, err error)
}

// RelaunchRouteVerdict is the route one request takes, or the refusal it meets.
type RelaunchRouteVerdict struct {
	Route   RelaunchRoute
	Refusal RelaunchRouteRefusal
	// ProcessSource is whether the surface read the Agent as having a process
	// source (SDK: any process Pane).
	ProcessSource bool
	// PendingTransfer is an unfinished Codex host transfer journal.
	PendingTransfer bool
}

// JudgeRelaunchRoute classifies one relaunch request into its path or its
// refusal, in the order its surface has always judged it. A non-nil error is a
// hook's: the journal read, or the admission's own result.
func JudgeRelaunchRoute(in RelaunchRouteRequest) (RelaunchRouteVerdict, error) {
	if in.Surface == RelaunchSurfaceSDK {
		return judgeSDKRelaunchRoute(in)
	}
	return judgeCLIRelaunchRoute(in)
}

func (in RelaunchRouteRequest) pending() (bool, error) {
	if in.Target.Spec.Provider != "codex" || in.PendingCodexTransfer == nil {
		return false, nil
	}
	return in.PendingCodexTransfer()
}

// RelaunchDetachNeedsProcess reports a detached relaunch whose destination is
// not a process host: the requested host, else the one the Agent runs on.
func RelaunchDetachNeedsProcess(reg metadata.Registry, agentUID, host string, detach bool) bool {
	return detach && cmp.Or(host, RelaunchCurrentHost(reg, agentUID)) != "process"
}

func judgeCLIRelaunchRoute(in RelaunchRouteRequest) (RelaunchRouteVerdict, error) {
	uid := in.Target.Metadata.UID
	current := RelaunchCurrentHost(in.Registry, uid)
	if RelaunchDetachNeedsProcess(in.Registry, uid, in.Host, in.Detach) {
		return RelaunchRouteVerdict{Refusal: RelaunchRefusalDetachNeedsProcess}, nil
	}
	// An offline source still has a tmux recipe. Its pending host-transfer
	// journal takes precedence over the ordinary same-host relaunch route.
	pending, err := in.pending()
	if err != nil {
		return RelaunchRouteVerdict{}, err
	}
	if pending {
		return RelaunchRouteVerdict{Route: RelaunchRouteCodexHostTransfer, PendingTransfer: true}, nil
	}
	if in.Host != "" && in.Host != current {
		return RelaunchRouteVerdict{Route: RelaunchRouteHostChange}, nil
	}
	if pane, ambiguous := ProcessAgentPane(in.Registry, uid); pane != nil && !ambiguous && (in.Target.Spec.Provider == "claude" || in.Target.Spec.Provider == "codex" || in.Target.Spec.Provider == "antigravity") {
		return RelaunchRouteVerdict{Route: RelaunchRouteProcess, ProcessSource: true}, nil
	}
	if in.Admit != nil {
		if handled, err := in.Admit(); handled {
			return RelaunchRouteVerdict{Route: RelaunchRouteHandled}, err
		}
	}
	if in.PromptGiven {
		return RelaunchRouteVerdict{Refusal: RelaunchRefusalPromptNeedsProcess}, nil
	}
	return RelaunchRouteVerdict{Route: RelaunchRouteTmux}, nil
}

func judgeSDKRelaunchRoute(in RelaunchRouteRequest) (RelaunchRouteVerdict, error) {
	processSource := false
	for _, p := range in.Registry.PanesOf(in.Target.Metadata.UID) {
		if p.Spec.Runtime.EffectiveKind() == metadata.RuntimeProcess {
			processSource = true
		}
	}
	// An unfinished Codex host transfer journal takes precedence over the
	// ordinary tmux relaunch, as in the CLI; only the executable's CLI code
	// refuses or recovers it.
	pending, err := in.pending()
	if err != nil {
		return RelaunchRouteVerdict{}, err
	}
	verdict := RelaunchRouteVerdict{ProcessSource: processSource, PendingTransfer: pending}
	if in.AllowHostLost && (!processSource || pending || (in.Host != "" && in.Host != "process")) {
		verdict.Refusal = RelaunchRefusalHostLostScope
		return verdict, nil
	}
	if in.Prepare && (!processSource || pending || metadata.NormalizeProvider(in.Target.Spec.Provider) != "claude" || in.PromptHasText || !in.Detach || (in.Host != "" && in.Host != "process")) {
		verdict.Refusal = RelaunchRefusalPrepareScope
		return verdict, nil
	}
	if processSource || pending || (in.Host != "" && in.Host != "tmux") {
		verdict.Route = RelaunchRouteProcess
		return verdict, nil
	}
	if in.Detach || in.PromptGiven || in.BindingGiven {
		verdict.Refusal = RelaunchRefusalProcessInputs
		return verdict, nil
	}
	verdict.Route = RelaunchRouteTmux
	return verdict, nil
}

// TmuxRelaunchRequest is what the tmux relaunch judgment reads. The hooks in
// Planning are the caller's resume prediction, settings resolution, Codex
// preflight and self target; Registry, Tokens and Refuse are set from the
// fields below.
type TmuxRelaunchRequest struct {
	Registry    metadata.Registry
	Target      metadata.Agent
	Interaction metadata.AgentInteractionKind
	// Fields words launch option errors the way the caller's input is named.
	Fields AgentInputFields
	// ProviderUnsupported is the refusal token of a provider that takes no
	// --model or --effort.
	ProviderUnsupported string
	// Settings carries the requested Model and Effort too: they are what the
	// launch options are checked on and what the plan resolves.
	Settings AgentSettingsRequest
	DryRun   bool
	Tokens   AgentRestartTokens
	Refuse   func(reason, detail string) error
	Planning AgentRestartPlanning
}

// TmuxRelaunchLaunchOptionsError carries an invalid --model or --effort so
// each caller words it, an adapter refusal or its own usage error.
type TmuxRelaunchLaunchOptionsError struct{ Err error }

func (e *TmuxRelaunchLaunchOptionsError) Error() string { return e.Err.Error() }
func (e *TmuxRelaunchLaunchOptionsError) Unwrap() error { return e.Err }

// TmuxRelaunchJudgment is a relaunch every gate before the stop allowed.
type TmuxRelaunchJudgment struct {
	// Plan is the read-only restart plan, Running, Pane and Settings filled in.
	Plan AgentRestartPlan
	// Disposition is unchanged, would-restart, would-resume, restarted or
	// resumed (AgentRestartPlan.RelaunchDisposition).
	Disposition string
	// ConfirmationRequired is Plan.ConfirmationRequired().
	ConfirmationRequired bool
}

// JudgeTmuxRelaunch runs the gates of a tmux relaunch in the order both
// surfaces have always run them: the provider, the launch options, the target,
// the plan, and the disposition. Nothing has changed when it returns, and every
// refusal is the caller's own Refuse, except an invalid launch option, which
// is a *TmuxRelaunchLaunchOptionsError.
func JudgeTmuxRelaunch(in TmuxRelaunchRequest) (TmuxRelaunchJudgment, error) {
	provider := RelaunchAgentProvider(in.Target)
	if provider != "claude" && provider != "codex" {
		return TmuxRelaunchJudgment{}, in.Refuse(in.ProviderUnsupported, fmt.Sprintf("is a %q Agent; --model and --effort apply only to --provider claude or codex", in.Target.Spec.Provider))
	}
	if err := in.Fields.RequireLaunchOptions("agent relaunch", provider, in.Settings.Model, in.Settings.Effort, "nothing was changed"); err != nil {
		return TmuxRelaunchJudgment{}, &TmuxRelaunchLaunchOptionsError{Err: err}
	}
	plan := AgentRestartPlan{Target: in.Target, Provider: provider, Interaction: in.Interaction}
	if err := plan.CheckTarget(in.Registry, in.Tokens, in.Refuse); err != nil {
		return TmuxRelaunchJudgment{}, err
	}
	planning := in.Planning
	planning.Registry, planning.Tokens, planning.Refuse = in.Registry, in.Tokens, in.Refuse
	if err := plan.Plan(in.Settings, planning); err != nil {
		return TmuxRelaunchJudgment{}, err
	}
	return TmuxRelaunchJudgment{
		Plan:                 plan,
		Disposition:          plan.RelaunchDisposition(in.Settings, in.DryRun),
		ConfirmationRequired: plan.ConfirmationRequired(),
	}, nil
}
