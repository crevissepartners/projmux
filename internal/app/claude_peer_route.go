package app

import (
	"context"
	"errors"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
)

// claudeRouteJudge resolves an Agent's route. A refusal that comes with an error
// without evidence judged nothing.
type claudeRouteJudge func(coremetadata.Registry, string) (coremetadata.AgentRouteRef, string, error)

// claudeHelperRouteJudge judges for a helper the routes that its resolver
// resolves.
func claudeHelperRouteJudge(bootstrap claudeEndpointBootstrap) claudeRouteJudge {
	if proof := bootstrap.ProcessProof; proof != nil {
		return processClaudeRouteJudge(bootstrap.RegistryPath, *proof)
	}
	return func(reg coremetadata.Registry, agentUID string) (coremetadata.AgentRouteRef, string, error) {
		if agentUID == bootstrap.AgentUID {
			route, reason := coremetadata.ResolveAgentRoute(reg, agentUID)
			return route, reason, nil
		}
		return judgeClaudePeerRoute(bootstrap.RegistryPath, reg, agentUID)
	}
}

// tmuxClaudeRouteResolver is a tmux Claude helper's resolver. Its own Agent is
// proved by its tmux registration alone; a peer may be process-hosted and
// shares the process helper's resolver.
func tmuxClaudeRouteResolver(registryPath, self string) func(coremetadata.Registry, string) (coremetadata.AgentRouteRef, string) {
	return func(reg coremetadata.Registry, agentUID string) (coremetadata.AgentRouteRef, string) {
		if agentUID == self {
			return coremetadata.ResolveAgentRoute(reg, agentUID)
		}
		return resolveClaudePeerRoute(registryPath, reg, agentUID)
	}
}

// resolveClaudePeerRoute proves another Agent's route at a Claude target
// helper, tmux or process alike. A tmux route is resolved first and exactly as
// before. A process-hosted Agent is then proved only by the
// same live recheck its own sends use: the exact provider process chain and
// registration for Claude, the host validate for Codex and Antigravity. The Registry alone
// selects the Agent; no envelope or payload value chooses the authority.
func resolveClaudePeerRoute(registryPath string, reg coremetadata.Registry, agentUID string) (coremetadata.AgentRouteRef, string) {
	route, reason, _ := judgeClaudePeerRoute(registryPath, reg, agentUID)
	return route, reason
}

// claudePeerCheckTime bounds one judgment of a message's other end. A helper
// makes up to three before its handoff, and its own answer must still reach a
// sender that waits localipc.Deadline.
const claudePeerCheckTime = localipc.Deadline / 4

func judgeClaudePeerRoute(registryPath string, reg coremetadata.Registry, agentUID string) (coremetadata.AgentRouteRef, string, error) {
	route, reason := coremetadata.ResolveAgentRoute(reg, agentUID)
	if reason == "" {
		return route, reason, nil
	}
	agent, found := reg.Agent(agentUID)
	if !found || !processAgentAnswers(reg, *agent) {
		return route, reason, nil
	}
	switch agent.Spec.Provider {
	case aiModeClaude:
		proof, err := judgeProcessClaudeProofBy(registryPath, reg, agentUID, time.Now().Add(claudePeerCheckTime))
		if err != nil || proof.Binding.Agent != agentUID {
			return coremetadata.AgentRouteRef{}, "process Claude authority is unavailable", err
		}
		return processClaudeRouteJudge(registryPath, proof)(reg, agentUID)
	case aiModeCodex:
		ctx, cancel := context.WithTimeout(context.Background(), claudePeerCheckTime)
		defer cancel()
		route, err := resolveLiveProcessCodexRoute(ctx, registryPath, reg, agentUID)
		if err != nil {
			if unanswered := (claudeProbeUnansweredError{}); !errors.As(err, &unanswered) {
				err = nil
			}
			return coremetadata.AgentRouteRef{}, "process Codex authority is unavailable", err
		}
		return route, "", nil
	case aiModeAntigravity:
		ctx, cancel := context.WithTimeout(context.Background(), claudePeerCheckTime)
		defer cancel()
		route, err := agentmessages.ResolveProcessAntigravity(ctx, registryPath, reg, agentUID)
		if err != nil {
			if unanswered := (claudeProbeUnansweredError{}); !errors.As(err, &unanswered) {
				err = ctx.Err()
			}
			return coremetadata.AgentRouteRef{}, "process Antigravity authority is unavailable", err
		}
		return route, "", nil
	}
	return route, reason, nil
}
