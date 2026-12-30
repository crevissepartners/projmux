package app

import (
	"context"
	"errors"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

func (ai *aiCommand) planAntigravityResume(candidate processResumeCandidate, opts processAgentResumeOptions, project coremetadata.Project, workspace coremetadata.AgentWorkspace) (processhost.Command, processResumeConfig, agentSettingsLaunch, error) {
	var config processResumeConfig
	var settings agentSettingsLaunch
	if opts.promptPartsPrepared || opts.claim != nil || opts.Prompt.Kind == "peer" {
		return processhost.Command{}, config, settings, processhost.ErrResumeRefused
	}
	command, err := ai.PlanProcessAntigravityCommand(workspace)
	if err != nil {
		return processhost.Command{}, config, settings, err
	}
	config.acp, settings, err = ai.resolveAntigravitySettings(candidate.Agent.Metadata, project, mutationruntime.AgentSettingsRequest{Model: opts.Model, Effort: opts.Effort, Source: "resume"}, "agent resume")
	if err != nil {
		return processhost.Command{}, config, settings, err
	}
	settings = settings.writeSnapshot()
	return command, config, settings, settings.snapshotErr
}

// Resolve once, but defer snapshot writes until the caller commits to launching.
func (ai *aiCommand) resolveAntigravitySettings(a coremetadata.ObjectMeta, project coremetadata.Project, request mutationruntime.AgentSettingsRequest, spelling string) (processhost.AntigravityConfig, agentSettingsLaunch, error) {
	var config processhost.AntigravityConfig
	var settings agentSettingsLaunch
	guidance := ai.PlanProcessAgentGuidance()
	links := ai.PlanCodexProjectLinks(project)
	if err := errors.Join(guidance.unavailable, links.unavailable, links.project.unavailable); err != nil {
		return config, settings, err
	}
	guidance.recorded = a.Annotations[coremetadata.AnnotationAgentGuidanceDigest]
	links.recorded = a.Annotations[coremetadata.AnnotationAgentProjectLinkRulesDigest]
	links.project.recorded = a.Annotations[coremetadata.AnnotationAgentProjectGuidanceDigest]
	request.ProcessAntigravity, request.ProjectUID = true, project.Metadata.UID
	request = request.WithPromptParts(guidance.shared(), links.shared())
	resolved, err := mutationruntime.ResolveAgentSettingsWithPaths(ai.processCreatePaths, aiModeAntigravity, a.Annotations, request)
	if err != nil {
		return config, settings, localResumeError(err)
	}
	if resolved.InstructionsErr != nil {
		return config, settings, resolved.InstructionsErr
	}
	next := resolved.Resolution.New
	if err := (mutationruntime.AgentInputFields{}).RequireLaunchValues(spelling, next.Model.Value, next.Effort.Value, "nothing was changed"); err != nil {
		return config, settings, err
	}
	settings = localAgentSettingsLaunch(resolved)
	settings.guidance, settings.links = guidance, links
	config = antigravityConfig(resourceCreateFlags{agentGuidance: guidance, projectLinks: links, model: next.Model.Value, effort: next.Effort.Value, personaLaunch: personaLaunch{content: resolved.ACPInstructions}}, a.UID)
	return config, settings, nil
}

func (r *processAgentResumeResult) startAntigravityResume(ctx context.Context, host *processhost.Host, launch processhost.Launch, cfg processhost.AntigravityConfig, old processhost.SessionRecord, frame processResumeFirstFrame) error {
	h, err := startProcessAntigravity(ctx, host, launch, cfg, r.owner.registryPath, &old)
	if h != nil {
		r.Handle = h
	}
	r.settingsReady = err == nil
	if err != nil || frame.Kind == "" {
		return err
	}
	// A transport failure after admission may have written the prompt.
	r.inputHandedOff = true
	return h.Turn(ctx, processhost.Authority{Binding: r.Binding, Connection: r.Binding.Operation, Session: old.Session}, r.Binding.Operation+"-resume", frame.Text)
}

// ACP applies model and effort at load. Prompt layers are not launch arguments:
// until first input they are pending, and a write alone cannot prove acceptance.
func projectACPSettings(application *agentSettingsApplication, cfg processhost.AntigravityConfig, sent bool) {
	for i := range application.Entries {
		entry := &application.Entries[i]
		switch entry.Setting {
		case "model", "effort":
			v := cfg.Model
			if entry.Setting == "effort" {
				v = cfg.Effort
			}
			if v != "" {
				entry.Status, entry.Reason, entry.Value = "delivered", "thread-settings-ready", &v
			}
		case "instructions", "agent-guidance", "project-guidance", "link-rules":
			entry.Status, entry.Reason = "unobserved", "application-unobserved"
			if !sent && cfg.Instructions != "" {
				entry.Status, entry.Reason = "pending", "first-input-required"
			}
		}
	}
}
