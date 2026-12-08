package projmux

import (
	"context"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// StopObservedProcessAgent stops only the exact process Agent identified by a
// complete, previously observed binding. If the initial Registry observation
// shows the Pane or session is gone or replaced, it succeeds without stopping
// anything. A missing Agent with the same binding requires an exact supervisor
// Wait on its Pane. Registry read failures remain errors, including on a
// canceled context. Cancellation prevents admission, but not bounded
// retirement after admission; an earlier caller deadline still applies.
func (c *Client) StopObservedProcessAgent(ctx context.Context, binding core.ProcessBinding) error {
	if c.pathsErr != nil {
		return &Refusal{Code: CodeRegistryUnavailable, message: c.pathsErr.Error(), cause: c.pathsErr}
	}
	return stopObservedProcessAgent(ctx, binding, mutationruntime.ProcessAgentStopper{
		RegistryPath: store.PathFor(c.paths.StateDir),
		Load:         func() (metadata.Registry, error) { return resources.Load(c.paths) },
	})
}

func stopObservedProcessAgent(ctx context.Context, binding core.ProcessBinding, stopper mutationruntime.ProcessAgentStopper) error {
	result := core.StopAgentResult{AgentUID: binding.AgentUID, PaneUID: binding.PaneUID, Binding: binding}
	if binding.HostInstanceID == "" || binding.ProjectUID == "" || binding.WindowUID == "" || binding.AgentUID == "" ||
		binding.PaneUID == "" || binding.Generation == "" || binding.OperationID == "" {
		return stopAgentRefusal(processhost.ErrStale, result)
	}
	load := stopper.Load
	reg, err := load()
	if err != nil {
		return causalResourceRefusal(err)
	}

	exact := metadata.ProcessBinding(binding)
	agent, pane, err := matchObservedProcessAgent(reg, exact)
	if err != nil || agent == nil {
		return stopAgentRefusal(err, result)
	}

	// Check exact ownership and uniqueness on the executor's existing reads.
	// Only the first observation can establish a no-op; a later loss of the
	// exact match is stale even when the previous generation has gone away.
	stopper.Load = func() (metadata.Registry, error) {
		current, err := load()
		if err != nil {
			return metadata.Registry{}, err
		}
		if agent, _, err := matchObservedProcessAgent(current, exact); err != nil || agent == nil {
			return metadata.Registry{}, processhost.ErrStale
		}
		return current, nil
	}
	err = stopper.StopExplicit(ctx, reg, agent.Clone(), pane.Clone())
	if _, ok := err.(*resources.Failure); ok {
		return causalResourceRefusal(err)
	}
	return stopAgentRefusal(err, result)
}

// A nil Agent with no error is evidence of absence or retirement, not an
// exact match and not authority to control any other Agent.
func matchObservedProcessAgent(reg metadata.Registry, binding metadata.ProcessBinding) (*metadata.Agent, *metadata.Pane, error) {
	// The degraded loader permits graph violations, including duplicate UIDs.
	// Do not infer deletion or replacement from an ambiguous first match.
	var pane *metadata.Pane
	for i := range reg.Panes {
		if reg.Panes[i].Metadata.UID == binding.PaneUID {
			if pane != nil {
				return nil, nil, processhost.ErrStale
			}
			pane = &reg.Panes[i]
		}
	}
	if pane == nil || pane.Status.ProcessSession == nil || pane.Status.ProcessSession.Binding != binding {
		return nil, nil, nil
	}
	owner := pane.Metadata.OwnerRef
	ownedPane, ambiguous := mutationruntime.ProcessAgentPane(reg, binding.AgentUID)
	if owner == nil || owner.Kind != metadata.KindAgent || owner.UID != binding.AgentUID || pane.Spec.Role != metadata.PaneRoleAgent ||
		ambiguous || ownedPane != pane {
		return nil, nil, processhost.ErrStale
	}

	var agent *metadata.Agent
	for i := range reg.Agents {
		if reg.Agents[i].Metadata.UID == binding.AgentUID {
			if agent != nil {
				return nil, nil, processhost.ErrStale
			}
			agent = &reg.Agents[i]
		}
	}
	if agent == nil {
		if metadata.MatchesProcessWait(binding, pane.Status.LastTermination) {
			return nil, nil, nil
		}
		return nil, nil, processhost.ErrStale
	}
	window := agent.Metadata.OwnerRef
	if window == nil || window.Kind != metadata.KindWindow || window.UID != binding.WindowUID || agent.Status.PaneRef != binding.PaneUID {
		return nil, nil, processhost.ErrStale
	}
	return agent, pane, nil
}
