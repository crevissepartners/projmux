package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// EndUnregisteredSleepers ends the detached processes that kept the given
// Agents asleep, once the Registry no longer names those Agents: no message can
// reach them any more, so nothing would wake or end such a process. removed is
// the Registry as it was right before the commit, and the only judge of what
// slept. A running provider, and a claim held by a foreground command, are left
// alone.
func EndUnregisteredSleepers(ctx context.Context, registryPath string, removed coremetadata.Registry, agentUIDs []string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ProcessAgentStopTimeout)
	defer cancel()
	failures := make([]error, len(agentUIDs))
	var stops sync.WaitGroup
	for i, uid := range agentUIDs {
		agent, found := removed.Agent(uid)
		pane, ambiguous := ProcessAgentPane(removed, uid)
		if !found || ambiguous || pane == nil || pane.Status.ProcessSession == nil || agent.Status.Phase != coremetadata.PhaseOffline || !pane.Status.Activation.IsZero() {
			continue
		}
		stops.Go(func() {
			stopper := ProcessAgentStopper{RegistryPath: registryPath, Load: func() (coremetadata.Registry, error) { return removed.Clone(), nil }}
			// An owner still going to sleep publishes its claim first, or finds
			// its Agent gone and ends.
			if _, err := stopper.awaitSleep(ctx, removed, uid); err != nil {
				failures[i] = err
				return
			}
			claim, err := ReadDeferredClaim(DeferredClaimPath(registryPath, uid))
			if err != nil || !claim.Detached || !DeferredClaimLive(claim) || !DeferredClaimMatches(claim, removed, uid) {
				failures[i] = err
				return
			}
			if err := stopper.StopExact(ctx, removed, agent.Clone(), pane.Clone()); err != nil {
				failures[i] = fmt.Errorf("process %d still keeps unregistered agent uid:%s asleep: %w", claim.Process.PID, uid, err)
			}
		})
	}
	stops.Wait()
	return errors.Join(failures...)
}
