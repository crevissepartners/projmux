package projmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	"github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/internal/services/mutations"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const (
	// CodeResumeProcessUnsupported remains exported for source compatibility.
	CodeResumeProcessUnsupported Code = "resume-process-unsupported"
	// CodeResumeNativeCodexUnsupported remains available for source compatibility.
	CodeResumeNativeCodexUnsupported Code = "resume-native-codex-unsupported"
	CodeResumeNativeCodexUnavailable Code = "resume-native-codex-unavailable"
	CodeResumePhaseNotResumable      Code = "resume-phase-not-resumable"
	CodeResumePlanInvalid            Code = "resume-plan-invalid"
	CodeResumeRequestInvalid         Code = "resume-request-invalid"
	CodeResumeExecutionFailed        Code = "resume-execution-failed"
	CodeProfileResumeUnavailable     Code = "profile-resume-unavailable"
	CodeReplyOnlyLaunchFixed         Code = "reply-only-launch-fixed"
)

// ResumeAgent uses the CLI's shared tmux transaction or explicit detached
// process startup. Tmux cancellation prevents admission only. Process startup
// cancellation rolls back; after success the detached owner outlives the caller.
// Success does not imply a provider response.
func (c *Client) ResumeAgent(ctx context.Context, req core.ResumeAgentRequest) (core.ResumeAgentResult, error) {
	return c.resumeAgent(ctx, req, tmux.ExecRunner{})
}
func (c *Client) resumeAgent(ctx context.Context, req core.ResumeAgentRequest, runner mutationruntime.TmuxCommandRunner) (core.ResumeAgentResult, error) {
	var result core.ResumeAgentResult
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if strings.TrimSpace(req.Ref) == "" {
		return result, &Refusal{Code: CodeSelectorInvalid, message: "ResumeAgentRequest.Ref must name one Agent"}
	}
	query, err := mutationQuery(core.KindAgent, req.Ref, req.Project, req.Window, "ResumeAgentRequest")
	if err != nil {
		return result, resourceRefusal(err)
	}
	// A DryRun takes no SocketPath at all, which previewProcessResume refuses.
	if !req.DryRun && req.SocketPath != "" && !filepath.IsAbs(req.SocketPath) {
		return result, &Refusal{Code: CodeRuntimeRequestInvalid, message: "ResumeAgentRequest.SocketPath must be absolute"}
	}
	if c.pathsErr != nil {
		return result, resourceRefusal(c.pathsErr)
	}
	reg, err := resources.Load(c.paths)
	if err != nil {
		return result, resourceRefusal(err)
	}
	agent, process, err := resumeTarget(reg, query)
	if err != nil {
		return result, err
	}
	if !process {
		// The row is written back by resumeProcessAgent, right before its effect.
		projected, state, err := c.deletedProcessPane(ctx, reg, agent.Metadata.UID, false)
		if err != nil {
			return result, err
		}
		if state == mutationruntime.DeletedProcessPaneUnproven {
			if req.DryRun {
				return c.previewProcessResume(ctx, req, agent.Metadata.UID, reg)
			}
			return result, deletedProcessPaneRefusal(reg, agent.Metadata.UID)
		}
		if state == mutationruntime.DeletedProcessPaneRestorable {
			reg = projected
			if agent, process, err = resumeTarget(reg, query); err != nil {
				return result, err
			}
		}
	}
	if process {
		if req.DryRun {
			return c.previewProcessResume(ctx, req, agent.Metadata.UID, reg)
		}
		return c.resumeProcessAgent(ctx, req, *agent, reg)
	}
	if req.DryRun {
		return result, resumeDryRunNeedsProcess(agent.Metadata.UID)
	}
	if req.Detach || req.WaitForPeer || req.Prompt != "" || req.Binding != (core.ProcessBinding{}) || req.HostLost != "" {
		return result, &Refusal{Code: CodeResumeRequestInvalid, message: "ResumeAgentRequest process inputs require a process Agent"}
	}
	fields := mutationruntime.AgentInputFields{Prefix: "ResumeAgentRequest"}
	plan, stage, err := mutationruntime.JudgeResumeAgent(mutationruntime.ResumeAgentJudgment{
		ResumeAgentPreparation: mutationruntime.ResumeAgentPreparation{Spelling: "agent resume", Registry: reg, Agent: agent, AfterPlan: resumeStoredCodexRoute},
		Fields:                 fields,
		Model:                  req.Model,
		Effort:                 req.Effort,
		DialogueReplyOnly:      req.DialogueReplyOnly,
	})
	if err != nil {
		if stage == mutationruntime.ResumeAgentPlan {
			return result, &Refusal{Code: CodeResumePlanInvalid, message: err.Error(), cause: err}
		}
		return result, resumeRefusal(err)
	}
	socket := req.SocketPath
	if socket == "" {
		socket = c.runtimeSocketPath
	}
	if c.projmuxExecutable == "" || !filepath.IsAbs(c.projmuxExecutable) {
		return result, &Refusal{Code: CodeExecutableInvalid, message: "Options.ProjmuxExecutable must name an absolute projmux executable"}
	}
	info, err := os.Stat(c.projmuxExecutable)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return result, &Refusal{Code: CodeExecutableInvalid, message: "Options.ProjmuxExecutable must name an existing executable file", cause: err}
	}
	return c.resumeAgentPlan(ctx, plan, socket, runner)
}

// resumeStoredCodexRoute refuses a stored Codex route up front, which only the
// SDK does; the CLI refuses it later inside its rebind.
func resumeStoredCodexRoute(plan mutationruntime.AgentResumePlan) error {
	if plan.Provider != "codex" {
		return nil
	}
	if routeErr := mutationruntime.ValidateStoredCodexNativeResumeRoute(plan.Ref); routeErr != nil {
		return mutationruntime.NativeResumePreparationRefusal("agent resume", routeErr)
	}
	return nil
}

// resumeAgentPlan keeps the existing rebind transaction shared with relaunch.
// Its caller owns selection and admission; it never infers a current Agent.
func (c *Client) resumeAgentPlan(ctx context.Context, plan mutationruntime.AgentResumePlan, socket string, runner mutationruntime.TmuxCommandRunner) (core.ResumeAgentResult, error) {
	result, application, err := c.resumeAgentPlanWithApplication(ctx, plan, socket, runner)
	// Only a fully successful resume reports it; a later projection or receipt
	// failure leaves the result without one, like every other failure.
	if err == nil {
		result.SettingsApplication = publicSettingsApplication(application)
	}
	return result, err
}

// resumeAgentPlanWithApplication also returns the settings application the
// CLI reports for the same resume; it is nil until the transaction commits.
func (c *Client) resumeAgentPlanWithApplication(ctx context.Context, plan mutationruntime.AgentResumePlan, socket string, runner mutationruntime.TmuxCommandRunner) (result core.ResumeAgentResult, application *mutationruntime.AgentSettingsApplication, err error) {
	execution, transaction := mutationruntime.NewSDKCreate(c.paths, socket, c.projectShell, c.projmuxExecutable, c.projectSessionName, runner, c.createDiscoveryRoots)
	transaction.Outcomes = c.createOutcomes()
	planner := &mutationruntime.SDKAgentPlanner{Paths: c.paths, HomeDir: c.discoveryHome, Shell: c.projectShell, Executable: c.projmuxExecutable, Environment: c.agentEnvironment, Store: transaction.Store, Runtime: execution.Runtime}
	if err := planner.RequireEnabled(plan.Provider); err != nil {
		return result, application, resumeRefusal(err)
	}
	planner.Initialize()
	paths := func() (config.Paths, error) { return c.paths, nil }
	guidance := &mutationruntime.GuidanceService{Paths: paths}
	launch := &mutationruntime.ResumeLaunchService{Command: planner.Command, Paths: paths, Guidance: guidance, MissingBinary: func(p string) string { return "selected runner is not installed: " + p }}
	prep := mutationruntime.AgentResumePreparation{Plan: launch.PlanAgentResume, PlanWithModel: launch.PlanAgentResumeWithModel, Dialogue: func(w metadata.AgentWorkspace, id string) (string, []string, error) {
		return planner.Command.PlanDialogueLaunch(w, id, func() (string, error) { return c.projmuxExecutable, nil })
	}, PlanLinks: guidance.PlanProjectLinks, PlanGuidance: guidance.PlanAgentGuidance, ResolveSettings: func(p string, a map[string]string, q mutationruntime.AgentSettingsRequest) (mutationruntime.AgentSettingsLaunch, error) {
		return mutationruntime.ResolveAgentSettings(c.paths, p, a, q)
	}}
	// Snapshot preparation and transaction follow the last caller Context check.
	if err := ctx.Err(); err != nil {
		return result, application, err
	}
	var prepared mutationruntime.PreparedAgentResume
	var native *mutationruntime.SDKNativeSession
	var nativeExecution *mutationruntime.NativeCodexResumeExecution
	if plan.Provider == "codex" {

		native, err = planner.NativeSession()
		if err != nil {
			return result, application, &Refusal{Code: CodeResumeNativeCodexUnavailable, message: err.Error(), cause: err}
		}
		var route mutationruntime.NativeCodexRoute
		var settings codexappserver.ThreadSettings
		nativeCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		prepared, route, settings, err = mutationruntime.PrepareNativeCodexResume(nativeCtx, "agent resume", plan, paths, func(ctx context.Context, ref *metadata.AgentSessionRef, agentRef string) (mutationruntime.NativeCodexRoute, error) {
			return mutationruntime.ResolveNativeCodexResumeRoute(ctx, ref, agentRef, native.Resolve)
		}, native.Plan)
		cancel()
		native.Route = route
		nativeExecution = &mutationruntime.NativeCodexResumeExecution{Spelling: "agent resume", AgentUID: plan.AgentUID, ConversationID: plan.ConversationID, Route: route, Settings: settings, ManagedBase: prepared.Settings.ManagedBase, Resume: native.Resume, Plan: native.Plan}
	} else {
		prepared, err = prep.Prepare("agent resume", plan)
	}
	if err != nil {
		return result, application, resumeRefusal(err)
	}
	if err := ctx.Err(); err != nil {
		return result, application, err
	}
	machine := &mutationruntime.AgentResumeExecution{Execution: execution, ResolveWorkspace: mutationruntime.ResolveAgentWorkspaceFor, Record: prepared.Record, Layered: prepared.Settings.Layered}
	machine.Handoff = machine.HandOffResumedPaneName
	if nativeExecution != nil {
		machine.PrepareLaunch = nativeExecution.PrepareLaunch
	}
	machine.Bind = func(ctx context.Context, _ *metadata.Registry, _ metadata.Pane, _ mutationruntime.SuperviseSpec, id, cwd, title string) error {
		binding := mutationruntime.AgentPaneBinding{PaneID: id, Provider: plan.Provider, ContextDir: cwd, Title: title, Topic: plan.Topic, TopicManual: strings.TrimSpace(plan.Topic) != "", ConversationID: plan.ConversationID}
		if nativeExecution != nil {
			binding.ThreadID = nativeExecution.ThreadID
			binding.NativeCodex = true
		}
		return planner.Launch.BindAgentPaneOnRoute(ctx, execution.Runtime.Runner, binding)
	}
	var out mutationruntime.AgentResumeResult
	if err := transaction.Transact(mutationruntime.CreateKindResume, machine.Operation("agent resume", plan, prepared.Title, prepared.Argv, &out), execution.ExactProjectOwnershipGuard(plan.ProjectUID)); err != nil {
		return result, application, resumeRefusal(err)
	}
	workspace := plan.Workspace
	if workspace.CWD == "" {
		workspace.CWD = plan.ProjectRoot
	}
	application = mutationruntime.PreparedAgentSettingsApplication(mutationruntime.AgentApplicationSource{ModelArg: prepared.Settings.Model(plan.ModelOverride), NativeReady: nativeExecution != nil && nativeExecution.ThreadID != "", ReplyOnly: plan.DialogueReplyOnly, Provider: plan.Provider, Host: "tmux", Settings: prepared.Settings, Resumed: prepared.Resumed, Guidance: prepared.Guidance, Links: prepared.Links, Workspace: workspace, Annotations: plan.LaunchAnnotations()})
	var observerNotices []string
	if native != nil {
		observerNotices = native.ObserveResume(plan.AgentUID, out, nativeExecution.ThreadID)
	}
	projection, err := c.createProjection(socket, core.KindAgent, mutationruntime.ShellCreateResource{UID: plan.AgentUID})
	if err != nil {
		return result, application, err
	}
	result.Projection = projection
	result.Agent = projection.Items[0].(core.Agent)
	result.PaneID = out.PaneID
	result.Notices = prepared.Notices
	if managed := prepared.Settings.ManagedBase; managed != nil {
		if notice := managed.Notice(); notice != "" {
			result.Notices = append(result.Notices, notice)
		}
	}
	result.Notices = append(result.Notices, observerNotices...)
	if out.NameReason != "" {
		result.Notices = append([]string{mutationruntime.AgentPaneNameNotice(plan.AgentName, out.NameReason)}, result.Notices...)
	}
	result.Notices = append(plan.SharedConversationNotices("agent resume"), result.Notices...)
	after, err := resources.Load(c.paths)
	if err != nil {
		return result, application, resourceRefusal(err)
	}
	record := mutationruntime.ResumeReceipt(after, plan.AgentUID, out.PaneUID)
	if record.APIVersion == "" {
		return result, application, &Refusal{Code: CodeResumeExecutionFailed, message: "committed resume resources changed before receipt projection"}
	}
	if err := unregisterCopy(record, &result.Receipt); err != nil {
		return result, application, err
	}
	return result, application, nil
}
func resumeRefusal(err error) error {
	if err == nil {
		return nil
	}
	var failure *mutations.Failure
	if errors.As(err, &failure) {
		return &Refusal{Code: Code(failure.Code), message: err.Error(), cause: err}
	}
	var route *mutationruntime.NativeCodexRouteError
	if errors.As(err, &route) {
		return &Refusal{Code: CodeResumeNativeCodexUnavailable, message: err.Error(), cause: err}
	}
	var profile *mutationruntime.ProfileResumeError
	if errors.As(err, &profile) {
		return &Refusal{Code: CodeProfileResumeUnavailable, message: err.Error(), cause: err}
	}
	var agent *mutationruntime.AgentCreateRefusal
	if errors.As(err, &agent) {
		return &Refusal{Code: Code(agent.Reason), message: err.Error(), cause: err}
	}
	return &Refusal{Code: CodeResumeExecutionFailed, message: err.Error(), cause: err}
}
