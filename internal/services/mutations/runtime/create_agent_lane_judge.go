package runtime

import "github.com/crevissepartners/projmux/internal/aiprovider"

// CreateAgentLaneStage names the step of the create agent lane judgment that
// refused, so a caller can word or decorate that one refusal without owning
// the order.
type CreateAgentLaneStage string

const (
	// CreateAgentLaneNone is a judgment that passed every step.
	CreateAgentLaneNone CreateAgentLaneStage = ""
	// CreateAgentLaneHost is a provider without a tmux launch on a tmux create.
	CreateAgentLaneHost CreateAgentLaneStage = "host"
	// CreateAgentLaneInteractiveOnly is --interactive-only on a provider with no
	// native thread to opt out of.
	CreateAgentLaneInteractiveOnly CreateAgentLaneStage = "interactive-only"
	// CreateAgentLaneLaunchOptions is a model or effort the provider
	// cannot take.
	CreateAgentLaneLaunchOptions CreateAgentLaneStage = "launch-options"
	// CreateAgentLanePersona is instructions the provider cannot take.
	CreateAgentLanePersona CreateAgentLaneStage = "persona"
	// CreateAgentLaneWorkspace is a --cwd or --add-dir value no state can rescue.
	CreateAgentLaneWorkspace CreateAgentLaneStage = "workspace"
	// CreateAgentLaneResolveProfile is the profile resolution itself.
	CreateAgentLaneResolveProfile CreateAgentLaneStage = "resolve-profile"
	// CreateAgentLaneRecheckLaunch is the launch option check of what the
	// resolved profile merged in.
	CreateAgentLaneRecheckLaunch CreateAgentLaneStage = "recheck-launch-options"
	// CreateAgentLaneRecheckPersona is the persona check of what the resolved
	// profile merged in.
	CreateAgentLaneRecheckPersona CreateAgentLaneStage = "recheck-persona"
)

// CreateAgentLanes is what the lane judgment of one tmux create agent reads.
type CreateAgentLanes struct {
	// Fields spells the options a refusal names.
	Fields AgentInputFields
	// Spelling is the create spelling a refusal quotes.
	Spelling string
	// Provider is the already resolved canonical provider.
	Provider string
	// Settings is the create's settings. The judgment hands it to
	// ResolveProfile, which merges the profile into it in place, and the
	// rechecks read the merged value.
	Settings *AgentSettingsFlags
	// Cwd and AddDirs are the stateless workspace values.
	Cwd     string
	AddDirs []string
	// ResolveProfile reads the profile and merges it into the settings; nil
	// leaves the settings as they are (a resume reads the recorded profile
	// itself).
	ResolveProfile func(*AgentSettingsFlags) error
}

// JudgeCreateAgentLanes is the one order of the argv-only refusals of a tmux
// create agent and of the profile resolution that follows them: host, interactive-only,
// launch options, persona, stateless workspace, profile resolution, and, when the profile applied a launch,
// the launch options and the persona again over what it merged in. The first
// refusal wins and names its stage; nothing after it is read.
//
// The CLI and the SDK both call it. Selection, the Usage block and the public
// refusal code stay with the caller.
func JudgeCreateAgentLanes(in CreateAgentLanes) (CreateAgentLaneStage, error) {
	settings := in.Settings
	fields := in.Fields
	validate := func() error {
		if aiprovider.IsACP(in.Provider) && settings.Host == "process" {
			return fields.RequireLaunchValues(in.Spelling, settings.Model, settings.Effort, "nothing was created")
		}
		return fields.RequireLaunchOptions(in.Spelling, in.Provider, settings.Model, settings.Effort, "nothing was created")
	}
	if settings.Host != "process" {
		if err := fields.RequireTmuxProvider(in.Spelling, in.Provider); err != nil {
			return CreateAgentLaneHost, err
		}
	}
	if err := fields.RequireInteractiveOnlyProvider(in.Spelling, in.Provider, settings.InteractiveOnly); err != nil {
		return CreateAgentLaneInteractiveOnly, err
	}
	if err := validate(); err != nil {
		return CreateAgentLaneLaunchOptions, err
	}
	if err := fields.RequirePersonaLane(in.Spelling, in.Provider, *settings); err != nil {
		return CreateAgentLanePersona, err
	}
	if err := RefuseStatelessAgentWorkspace(in.Provider, in.Cwd, in.AddDirs); err != nil {
		return CreateAgentLaneWorkspace, err
	}
	if in.ResolveProfile != nil {
		if err := in.ResolveProfile(settings); err != nil {
			return CreateAgentLaneResolveProfile, err
		}
	}
	if settings.ProfileLaunch.Active() {
		if err := validate(); err != nil {
			return CreateAgentLaneRecheckLaunch, err
		}
		if err := fields.RequirePersonaLane(in.Spelling, in.Provider, *settings); err != nil {
			return CreateAgentLaneRecheckPersona, err
		}
	}
	return CreateAgentLaneNone, nil
}
