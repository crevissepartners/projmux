package runtime

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
)

// SleepInProgress reports that a headless owner stopped the Agent's provider
// to put it to sleep and has not published its waiting claim yet: the Agent is
// Offline behind a recorded Wait, the owner that recorded it still runs, no
// claim is live and the Agent's dispatch lock is held. A busy lock alone is a
// send under way, and a live owner alone may hold its provider's lifetime for a
// typed consumer; neither is a sleep.
func SleepInProgress(registryPath string, registry coremetadata.Registry, uid string, read ProcessIdentityReader) bool {
	agent, found := registry.Agent(uid)
	pane, ambiguous := ProcessAgentPane(registry, uid)
	if !found || ambiguous || pane == nil || pane.Status.ProcessSession == nil || agent.Status.Phase != coremetadata.PhaseOffline || !pane.Status.Activation.IsZero() {
		return false
	}
	activation, err := ReadProcessRetirement(registryPath, pane.Status.ProcessSession.Binding, pane.Status.LastTermination)
	if err != nil || ProcessIdentityAbsent(activation.HostProcess, read) {
		return false
	}
	if record, err := ReadDeferredClaim(DeferredClaimPath(registryPath, uid)); err != nil || DeferredClaimLive(record) {
		return false
	}
	unlock, err := messagestore.NewStore(filepath.Dir(filepath.Dir(registryPath))).LockTargetDispatch(uid, time.Millisecond)
	if err != nil {
		return true
	}
	unlock()
	return false
}

// afterSleeps lets every Agent of a delete that is going to sleep reach its
// claim before the delete judges it. It runs outside the Registry lock.
func (d *ProcessAgentDeleter) afterSleeps(registry coremetadata.Registry, plan DeletePlan) (coremetadata.Registry, error) {
	stopper := ProcessAgentStopper{RegistryPath: d.RegistryPath, Load: d.Load, ReadIdentity: d.ReadIdentity}
	ctx, cancel := context.WithTimeout(context.Background(), ProcessAgentStopTimeout)
	defer cancel()
	for _, uid := range agentsUnder(registry, plan.Uids()) {
		var err error
		if registry, err = stopper.awaitSleep(ctx, registry, uid); err != nil {
			return registry, err
		}
	}
	return registry, nil
}

// agentsUnder lists the Agents a delete of uids reaches: one named itself, or
// through its Pane, Window or Project.
func agentsUnder(registry coremetadata.Registry, uids []string) []string {
	var out []string
	for _, agent := range registry.Agents {
		window, pane := agent.Metadata.OwnerUID(), agent.Status.PaneRef
		project := ""
		if owner, ok := registry.Window(window); ok {
			project = owner.Metadata.OwnerUID()
		}
		if slices.ContainsFunc(uids, func(uid string) bool {
			return uid != "" && (uid == agent.Metadata.UID || uid == pane || uid == window || uid == project)
		}) {
			out = append(out, agent.Metadata.UID)
		}
	}
	return out
}

// awaitSleep waits, within ctx, while the Agent is going to sleep and returns
// the Registry read after it. Past ctx the caller proceeds as it always did.
func (s *ProcessAgentStopper) awaitSleep(ctx context.Context, registry coremetadata.Registry, uid string) (coremetadata.Registry, error) {
	ticker := time.NewTicker(ProcessAgentStopPoll)
	defer ticker.Stop()
	for SleepInProgress(s.RegistryPath, registry, uid, s.identityReader()) {
		select {
		case <-ctx.Done():
			return registry, nil
		case <-ticker.C:
		}
		var err error
		if registry, err = s.Load(); err != nil {
			return registry, err
		}
	}
	return registry, nil
}
