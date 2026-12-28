package runtime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// ProcessDetachedRegistryLockWait is the code of an owner that gave its startup
// up in a long wait for the Registry lock. It is sent before that owner has
// cleaned up, so it says nothing about what is left.
const ProcessDetachedRegistryLockWait = "process-detached-registry-lock-wait"

var (
	errDetachedOwnerEnded         = errors.New("its owner has ended")
	errDetachedOwnerEndedUnproven = errors.New("its owner has ended and the Registry cannot be read")
)

// DetachedCreateCleanup is the caller's side of a failed detached create. It
// observes what the owner left and never changes it.
type DetachedCreateCleanup struct {
	Load func() (coremetadata.Registry, error)
	// Before is the Registry as it was before the owner started, and Name the
	// requested Agent name, if any. They narrow down a reservation that the
	// owner did not name.
	Before coremetadata.Registry
	Name   string
}

// Await returns once the owner has ended and its generation is rolled back. An
// Agent that the owner kept with its durable Wait remains too, and is passed
// over only if the caller's own refusal already names it. Otherwise it names what remains: at once when the owner
// has ended, since nobody else finishes its cleanup, and at the timeout when it
// has not. Sending TERM alone never establishes success. later delivers what
// the owner sends after the startup failed.
func (c DetachedCreateCleanup) Await(owner coremetadata.ProcessIdentity, ready ProcessDetachedReply, later <-chan ProcessDetachedReply) (processhost.Binding, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ProcessAgentStopTimeout)
	defer cancel()
	ticker := time.NewTicker(ProcessAgentStopPoll)
	defer ticker.Stop()
	binding, concluded, said := ready.Binding, detachedCreateConcluded(ready), ""
	for {
		// The owner writes nothing after its end, so the Registry is read last.
		gone := ProcessIdentityAbsent(owner, localipc.Process)
		if gone && later != nil {
			select {
			case reply := <-later:
				if reply.Error != "" {
					concluded, said = concluded || detachedCreateConcluded(reply), reply.Error
				}
				if binding == (processhost.Binding{}) {
					binding = reply.Binding
				}
				later = nil
			case <-ctx.Done():
			}
		}
		if gone && concluded && binding.Agent == "" {
			return binding, nil
		}
		reg, err := c.Load()
		if err == nil && binding.Agent == "" {
			binding = detachedOwnerBinding(reg, owner)
		}
		var unnamed []coremetadata.Pane
		if err == nil && binding.Agent == "" && !concluded {
			unnamed = c.unnamedReservations(reg)
		}
		if gone && err != nil {
			return binding, detachedCreateRemains(gone, owner, binding, nil, said, errDetachedOwnerEndedUnproven)
		}
		if gone {
			if detachedCreateSettled(reg, binding, detachedCreateConcluded(ready)) && len(unnamed) == 0 {
				return binding, nil
			}
			return binding, detachedCreateRemains(gone, owner, binding, unnamed, said, errDetachedOwnerEnded)
		}
		select {
		case <-ctx.Done():
			return binding, detachedCreateRemains(gone, owner, binding, unnamed, said, ctx.Err())
		case <-ticker.C:
		}
	}
}

// detachedCreateConcluded reports a refusal that the owner sent after its own
// cleanup, or before it reserved anything.
func detachedCreateConcluded(reply ProcessDetachedReply) bool {
	return reply.Error != "" && !strings.HasPrefix(reply.Error, ProcessDetachedRegistryLockWait)
}

// detachedOwnerBinding is the generation whose recorded host is this owner.
func detachedOwnerBinding(reg coremetadata.Registry, owner coremetadata.ProcessIdentity) processhost.Binding {
	for _, pane := range reg.Panes {
		if activation := pane.Status.Activation.Process; activation != nil && activation.HostProcess == owner && pane.Status.ProcessSession != nil && pane.Status.ProcessSession.Binding == activation.Binding {
			return processResumeHostBinding(activation.Binding)
		}
	}
	return processhost.Binding{}
}

func detachedCreateSettled(reg coremetadata.Registry, binding processhost.Binding, told bool) bool {
	if binding.Agent == "" {
		return true
	}
	agent, exists := reg.Agent(binding.Agent)
	pane, present := reg.Pane(binding.Pane)
	if told && exists && present && pane.Status.ProcessSession != nil && pane.Status.ProcessSession.Binding == processCreateSchemaBinding(binding) {
		return agent.Status.Phase == coremetadata.PhaseOffline && coremetadata.MatchesProcessWait(pane.Status.ProcessSession.Binding, pane.Status.LastTermination) && coremetadata.SameProcessWait(pane.Status.LastTermination, agent.Status.LastTermination)
	}
	return !exists && !present
}

// unnamedReservations are the process Agents reserved since the create began
// whose provider was never recorded. Nothing in the Registry tells which create
// reserved one, so they are only named, never removed.
func (c DetachedCreateCleanup) unnamedReservations(reg coremetadata.Registry) []coremetadata.Pane {
	return slices.DeleteFunc(slices.Clone(reg.Panes), func(pane coremetadata.Pane) bool {
		if pane.Status.ProcessSession == nil || !pane.Status.Activation.IsZero() || pane.Status.LastTermination != nil {
			return true
		}
		agent, ok := reg.Agent(pane.Metadata.OwnerUID())
		if !ok || agent.Status.Phase != coremetadata.PhasePending || (c.Name != "" && agent.Metadata.Name != c.Name) {
			return true
		}
		_, known := c.Before.Agent(agent.Metadata.UID)
		return known
	})
}

func detachedCreateRemains(gone bool, owner coremetadata.ProcessIdentity, binding processhost.Binding, unnamed []coremetadata.Pane, said string, cause error) error {
	if said != "" {
		cause = fmt.Errorf("%w; it said: %s", cause, said)
	}
	if binding.Agent != "" {
		// Only an owner that still runs can stop its provider.
		cleanup := "agent stop"
		if gone {
			cleanup = "delete agent"
		}
		return fmt.Errorf("process-detached-cleanup-unconfirmed: remaining agent uid:%s pane uid:%s; inspect with projmux describe agent uid:%s; cleanup: projmux %s uid:%s: %w", binding.Agent, binding.Pane, binding.Agent, cleanup, binding.Agent, cause)
	}
	var found strings.Builder
	for _, pane := range unnamed {
		agent := pane.Metadata.OwnerUID()
		fmt.Fprintf(&found, "possibly remaining agent uid:%s pane uid:%s, reserved since this create began and never started; inspect with projmux describe agent uid:%s; ", agent, pane.Metadata.UID, agent)
	}
	return fmt.Errorf("process-detached-cleanup-unconfirmed: %sinspect exact owner pid %d start %s: %w", &found, owner.PID, owner.Start, cause)
}
