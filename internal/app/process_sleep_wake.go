package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// endSleepClaim ends the claim uid sleeps behind, right before an explicit
// resume or relaunch reserves the next generation. It reports whether it ended
// one. A claim with a message or input still to take is left to wake itself.
func (c *agentCommand) endSleepClaim(ctx context.Context, uid string, planned *processResumeCandidate) (bool, error) {
	path := c.messagePaths.registryPath
	// Only a detached claim can be a sleep: without one nothing else is read.
	if claim, err := readDeferredClaim(c.deferredClaimPath(uid)); err != nil || !claim.Detached {
		return false, nil
	}
	registry, err := c.loadRegistry()
	if err != nil {
		return false, err
	}
	record, asleep := mutationruntime.SleepClaim(path, registry, uid)
	if !asleep {
		return false, nil
	}
	agent, found := registry.Agent(uid)
	pane, _ := mutationruntime.ProcessAgentPane(registry, uid)
	if !found || pane == nil {
		return false, processhost.ErrStale
	}
	stopper := mutationruntime.ProcessAgentStopper{RegistryPath: path, Load: c.loadRegistry,
		ReadIdentity:       mutationruntime.ProcessIdentityReader(c.readProcessIdentity()),
		ExpectedClaimNonce: record.Nonce, ExpectedClaimOwner: record.Process,
		// Judged under the claim lock, which a sender holds to accept a message.
		ClaimStopAdmission: func(current coremetadata.Registry, apply func() error) error {
			// The claim read now may be a later generation's than the one the
			// command checked: only that one is this command's to end.
			if planned != nil {
				if record, recipe := processPlanCurrent(current, uid, *planned); !record || !recipe {
					return processhost.ErrStale
				}
			}
			if err := c.refuseWaking(uid); err != nil {
				return err
			}
			if err := apply(); err != nil {
				return err
			}
			mutationruntime.SignalProcessOwner(record.Process)
			return nil
		}}
	if err := stopper.StopExact(ctx, registry, agent.Clone(), pane.Clone()); err != nil {
		return false, err
	}
	return true, nil
}

// refuseWaking refuses while uid's claim has something to wake it for: ending
// it would leave that message or input behind. The caller holds the claim lock.
func (c *agentCommand) refuseWaking(uid string) error {
	// Accepted records count too: the sleeping owner publishes its claim before
	// it holds what was accepted while the provider stopped.
	store, ok := c.messageStore.(interface {
		Unsettled(string, time.Time) (int, error)
	})
	if !ok {
		return errors.New("process-host-unavailable: deferred message store unavailable")
	}
	pending, err := store.Unsettled(uid, c.messageClock())
	if err != nil {
		return err
	}
	claim, err := readDeferredClaim(c.deferredClaimPath(uid))
	if err != nil {
		return err
	}
	input, err := c.readDeferredInput(uid)
	if err != nil {
		return err
	}
	if claim.Parked && pending > 0 {
		return fmt.Errorf("%w: agent uid:%s holds messages after a wake that failed; send it a message or an input to wake it again, or run agent stop first, which leaves them to their deadlines", processhost.ErrBusy, uid)
	}
	if pending > 0 || claim.Inflight != "" || input != nil && input.Phase != "settled" {
		return fmt.Errorf("%w: agent uid:%s is waking for a message; retry shortly", processhost.ErrBusy, uid)
	}
	return nil
}

// sleepEnded names the way back after a failure that followed endSleepClaim:
// the Agent is offline and no message wakes it any more.
func sleepEnded(ended bool, uid string, err error) error {
	if !ended || err == nil {
		return err
	}
	return fmt.Errorf("agent uid:%s is offline and no longer asleep; recover with: projmux agent resume uid:%s --wait-for-peer --detach, or projmux agent resume uid:%s -- <prompt>: %w", uid, uid, uid, err)
}
