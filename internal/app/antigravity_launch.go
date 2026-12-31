package app

import (
	"errors"
	"fmt"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/projectlinks"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

func (c *aiCommand) PlanProcessAntigravityCommand(workspace coremetadata.AgentWorkspace) (processhost.Command, error) {
	if len(workspace.AdditionalWritableRoots) != 0 {
		return processhost.Command{}, errors.New("additional writable roots are not supported by Antigravity ACP")
	}
	path := c.findAgentBinary(aiModeAntigravity)
	if path == "" {
		return processhost.Command{}, errors.New(c.missingAgentRunnerMessage(aiModeAntigravity))
	}
	return processhost.AntigravityCommand(path, workspace.CWD, c.processCreateEnvironment()), nil
}

func (c *createCommand) prepareAntigravityLaunch(plan *processAgentCreatePlan) error {
	planner, ok := c.agents.(interface {
		PlanProcessAntigravityCommand(coremetadata.AgentWorkspace) (processhost.Command, error)
		PlanProcessAgentGuidance() agentGuidanceLaunch
		codexProjectLinksPlanner
	})
	if !ok {
		return errors.New("process Antigravity launcher is not configured")
	}
	command, err := planner.PlanProcessAntigravityCommand(plan.workspace)
	if err != nil {
		return err
	}
	plan.command = command
	// Reuse the in-memory project layers, not Claude's composite file.
	plan.flags.projectLinks = planner.PlanCodexProjectLinks(plan.project)
	plan.flags.agentGuidance = planner.PlanProcessAgentGuidance()
	if err := errors.Join(plan.flags.agentGuidance.unavailable, plan.flags.projectLinks.unavailable, plan.flags.projectLinks.project.unavailable); err != nil {
		return fmt.Errorf("%s: cannot load Antigravity guidance: %w; nothing was created", canonicalCreateAgent, err)
	}
	return nil
}

// Identity depends on the reservation, not the caller or the ACP session.
func antigravityConfig(flags resourceCreateFlags, uid string) processhost.AntigravityConfig {
	rest := flags.projectLinks.developerInstructions(flags.personaLaunch.content)
	guidance := flags.agentGuidance.shared()
	if guidance.On() {
		identity := fmt.Sprintf("Your projmux Agent UID is %s. Use --creator uid:%s when creating agents and --source uid:%s when sending agent messages.", uid, uid, uid)
		if rest != "" {
			identity += projectlinks.CompositeSeparator + rest
		}
		rest = identity
	}
	return processhost.AntigravityConfig{Permissions: true, Questions: true, Model: flags.model, Effort: flags.effort, Instructions: guidance.DeveloperInstructions(rest)}
}
