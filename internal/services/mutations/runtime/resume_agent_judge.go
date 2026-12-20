package runtime

import (
	"fmt"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// ResumeAgentStage names the step of the tmux agent resume judgment that
// refused, so a caller can word or classify that one refusal without owning
// the order.
type ResumeAgentStage string

const (
	// ResumeAgentNone is a judgment that passed every step.
	ResumeAgentNone ResumeAgentStage = ""
	// ResumeAgentValidate is the model, effort and reply-only request check.
	ResumeAgentValidate ResumeAgentStage = "validate"
	// ResumeAgentPlan is the resume plan the registry cannot give: no session
	// ref, a mismatched provider, a surviving Pane, a missing owner chain, a
	// MissingRoot Project or a dangling anchor.
	ResumeAgentPlan ResumeAgentStage = "plan"
	// ResumeAgentAfterPlan is the caller's own step between the plan and the
	// owning Project.
	ResumeAgentAfterPlan ResumeAgentStage = "after-plan"
	// ResumeAgentProject is the owning Project the plan named but the registry
	// no longer holds.
	ResumeAgentProject ResumeAgentStage = "project"
	// ResumeAgentWorkspace is the Agent's effective workspace.
	ResumeAgentWorkspace ResumeAgentStage = "workspace"
)

// ResumeAgentWorkspaceResolver resolves the effective workspace of one resumed
// Agent against its owning Project.
type ResumeAgentWorkspaceResolver func(spelling string, registry coremetadata.Registry, owner coremetadata.Project, provider, cwd string, additional []string) (coremetadata.AgentWorkspace, error)

// ResumeAgentPreparation is what fixing one rebind of an Agent from the
// read-only registry reads.
type ResumeAgentPreparation struct {
	// Spelling is the resume spelling a refusal quotes.
	Spelling string
	Registry coremetadata.Registry
	Agent    *coremetadata.Agent
	// Retiring is the optional retiring-process flag BuildAgentResumePlan takes.
	Retiring []bool
	// ResolveWorkspace resolves the workspace; nil is ResolveAgentWorkspaceFor.
	ResolveWorkspace ResumeAgentWorkspaceResolver
	// AfterPlan is the caller's own step that runs on the plan before the
	// owning Project is read; nil is none. The SDK uses it to refuse a stored
	// Codex route the CLI refuses later.
	AfterPlan func(AgentResumePlan) error
}

// PrepareAgentResume fixes one rebind of an Agent from the read-only registry:
// the resume plan, the caller's own step, the owning Project, the Agent's
// effective workspace, and the reply-only activation it records. It reads the
// Registry snapshot and checks the real workspace paths (os.Stat and
// EvalSymlinks), and it writes and launches nothing. The first refusal wins and
// names its stage; nothing after it is read.
func PrepareAgentResume(in ResumeAgentPreparation) (AgentResumePlan, ResumeAgentStage, error) {
	plan, err := BuildAgentResumePlan(in.Spelling, in.Registry, in.Agent, in.Retiring...)
	if err != nil {
		return AgentResumePlan{}, ResumeAgentPlan, err
	}
	if in.AfterPlan != nil {
		if err := in.AfterPlan(plan); err != nil {
			return AgentResumePlan{}, ResumeAgentAfterPlan, err
		}
	}
	project, ok := in.Registry.Project(plan.ProjectUID)
	if !ok {
		return AgentResumePlan{}, ResumeAgentProject, fmt.Errorf("%s: owning Project %q disappeared", in.Spelling, plan.ProjectUID)
	}
	resolver := in.ResolveWorkspace
	if resolver == nil {
		resolver = ResolveAgentWorkspaceFor
	}
	plan.Workspace, err = resolver(in.Spelling, in.Registry, *project, plan.Provider, plan.Workspace.CWD, plan.Workspace.AdditionalWritableRoots)
	if err != nil {
		return AgentResumePlan{}, ResumeAgentWorkspace, err
	}
	// An Agent that records the reply-only activation is resumed into it
	// again, whichever command resumes it and whether or not it has a Pane.
	plan.DialogueReplyOnly = coremetadata.RecordsDialogueReplyOnly(in.Agent.Metadata.Annotations)
	return plan, ResumeAgentNone, nil
}

// ResumeAgentJudgment is what the judgment of one tmux agent resume reads.
type ResumeAgentJudgment struct {
	ResumeAgentPreparation
	// Fields spells the options a request refusal names.
	Fields AgentInputFields
	// Model and Effort are the launch overrides; DialogueReplyOnly is the
	// reply-only request.
	Model             string
	Effort            string
	DialogueReplyOnly bool
}

// JudgeResumeAgent is the one order of the refusals of a tmux agent resume
// before its first effect: the request check, then PrepareAgentResume, then
// the reply-only and launch override merge. It returns the plan the rebind
// takes. The CLI and the SDK both call it. Selection, the process and
// detached routes, the Usage block and the public refusal code stay with the
// caller.
func JudgeResumeAgent(in ResumeAgentJudgment) (AgentResumePlan, ResumeAgentStage, error) {
	if err := ValidateResumeAgent(in.Spelling, in.Agent, in.Model, in.Effort, in.DialogueReplyOnly, in.Fields); err != nil {
		return AgentResumePlan{}, ResumeAgentValidate, err
	}
	plan, stage, err := PrepareAgentResume(in.ResumeAgentPreparation)
	if err != nil {
		return AgentResumePlan{}, stage, err
	}
	plan.DialogueReplyOnly = plan.DialogueReplyOnly || in.DialogueReplyOnly
	plan.ModelOverride, plan.EffortOverride = in.Model, in.Effort
	return plan, ResumeAgentNone, nil
}
