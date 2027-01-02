package app

import (
	"errors"
	"fmt"

	"github.com/crevissepartners/projmux/internal/core/agentguidance"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/projectlinks"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

func (c *aiCommand) PlanProcessACPCommand(provider string, workspace coremetadata.AgentWorkspace) (processhost.Command, error) {
	if len(workspace.AdditionalWritableRoots) != 0 {
		return processhost.Command{}, fmt.Errorf("additional writable roots are not supported by %s ACP", acpLabel(provider))
	}
	path := c.findAgentBinary(provider)
	if path == "" && provider == providerGrok {
		return processhost.Command{}, errors.New(c.missingAgentRunnerMessage(provider) + "; install the Grok CLI so that `grok` is on PATH or in ~/.local/bin")
	}
	if path == "" {
		return processhost.Command{}, errors.New(c.missingAgentRunnerMessage(provider))
	}
	if provider == providerGrok {
		return processhost.GrokCommand(path, workspace.CWD, c.processCreateEnvironment()), nil
	}
	return processhost.AntigravityCommand(path, workspace.CWD, c.processCreateEnvironment()), nil
}

func acpLabel(provider string) string {
	if provider == providerGrok {
		return "Grok"
	}
	return "Antigravity"
}

func (c *createCommand) prepareACPLaunch(plan *processAgentCreatePlan, provider string) error {
	planner, ok := c.agents.(interface {
		PlanProcessACPCommand(string, coremetadata.AgentWorkspace) (processhost.Command, error)
		PlanProcessAgentGuidance() agentGuidanceLaunch
		codexProjectLinksPlanner
	})
	if !ok {
		return fmt.Errorf("process %s launcher is not configured", acpLabel(provider))
	}
	command, err := planner.PlanProcessACPCommand(provider, plan.workspace)
	if err != nil {
		return err
	}
	plan.command = command
	// Reuse the in-memory project layers, not Claude's composite file.
	plan.flags.projectLinks = planner.PlanCodexProjectLinks(plan.project)
	plan.flags.agentGuidance = planner.PlanProcessAgentGuidance()
	if err := errors.Join(plan.flags.agentGuidance.unavailable, plan.flags.projectLinks.unavailable, plan.flags.projectLinks.project.unavailable); err != nil {
		return fmt.Errorf("%s: cannot load %s guidance: %w; nothing was created", canonicalCreateAgent, acpLabel(provider), err)
	}
	return nil
}

// Identity depends on the reservation, not the caller or the ACP session.
func acpConfig(provider string, flags resourceCreateFlags, uid string) processhost.AntigravityConfig {
	rest := flags.projectLinks.developerInstructions(flags.personaLaunch.content)
	guidance := flags.agentGuidance.shared()
	if guidance.On() {
		identity := fmt.Sprintf("Your projmux Agent UID is %s. Use --creator uid:%s when creating agents and --source uid:%s when sending agent messages.", uid, uid, uid)
		if provider == providerGrok {
			guidance.Text = []byte(agentguidance.WithoutMessages(string(guidance.Text)))
			// Agent messages are not offered for Grok, so its UID is no source.
			identity = fmt.Sprintf("Your projmux Agent UID is %s. Use --creator uid:%s when creating agents. This provider cannot send or receive projmux agent messages.", uid, uid)
		}
		if rest != "" {
			identity += projectlinks.CompositeSeparator + rest
		}
		rest = identity
	}
	cfg := processhost.AntigravityConfig{Permissions: true, Questions: provider == aiModeAntigravity, Model: flags.model, Effort: flags.effort, Instructions: guidance.DeveloperInstructions(rest)}
	if provider != aiModeAntigravity {
		cfg.Provider = provider
	}
	return cfg
}
