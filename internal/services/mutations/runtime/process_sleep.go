package runtime

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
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
	// This is read by previews, so it changes nothing.
	if !messagestore.NewStore(filepath.Dir(filepath.Dir(registryPath))).TargetDispatchHeld(uid) {
		return false
	}
	// The claim is read after the lock: an owner publishes it before it unlocks,
	// so a false answer never hides a claim published meanwhile.
	record, err := ReadDeferredClaim(DeferredClaimPath(registryPath, uid))
	return err == nil && !DeferredClaimLive(record)
}

// SleepClaim returns the waiting claim the owner of uid made by putting it to
// sleep: the process that hosted the retired provider holds it. A claim a
// person made is another process. An explicit resume or relaunch ends the
// former and is refused by the latter.
func SleepClaim(registryPath string, registry coremetadata.Registry, uid string) (DeferredClaimRecord, bool) {
	pane, _ := ProcessAgentPane(registry, uid)
	if pane == nil || pane.Status.ProcessSession == nil {
		return DeferredClaimRecord{}, false
	}
	record, err := ReadDeferredClaim(DeferredClaimPath(registryPath, uid))
	if err != nil || !record.Detached || record.StopRequested || !DeferredClaimLive(record) || !DeferredClaimMatches(record, registry, uid) {
		return DeferredClaimRecord{}, false
	}
	owner, err := ReadProcessRetirement(registryPath, record.Binding, pane.Status.LastTermination)
	return record, err == nil && record.Process == owner.HostProcess
}

// awaitAnotherSleep waits while another owner puts uid to sleep, so that a
// resume judges the claim that follows, and keeps the generation it was given.
func awaitAnotherSleep(req ProcessResumeCandidateRequest, registry coremetadata.Registry, uid string) (coremetadata.Registry, error) {
	pane, _ := ProcessAgentPane(registry, uid)
	if pane == nil || pane.Status.ProcessSession == nil {
		return registry, nil
	}
	binding := pane.Status.ProcessSession.Binding
	// An owner claims its own sleeping generation while it holds the lock.
	if owner, err := ReadProcessRetirement(req.RegistryPath, binding, pane.Status.LastTermination); err != nil || owner.HostProcess.PID == os.Getpid() {
		return registry, nil
	}
	stopper := ProcessAgentStopper{RegistryPath: req.RegistryPath, Load: req.Reload, ReadIdentity: req.ReadIdentity}
	ctx, cancel := context.WithTimeout(context.Background(), ProcessAgentStopTimeout)
	defer cancel()
	later, err := stopper.awaitSleep(ctx, registry, uid)
	if err != nil {
		return registry, err
	}
	if after, _ := ProcessAgentPane(later, uid); after == nil || after.Status.ProcessSession == nil || after.Status.ProcessSession.Binding != binding {
		return registry, processhost.ErrStale
	}
	return later, nil
}

// leftBySleep reports the Offline generation a sleep left of the given Pane,
// waiting while its Wait is not recorded yet and the dispatch lock is held.
func (s *ProcessAgentStopper) leftBySleep(ctx context.Context, uid string, pane coremetadata.Pane) (coremetadata.Registry, coremetadata.Agent, coremetadata.Pane, bool) {
	ticker := time.NewTicker(ProcessAgentStopPoll)
	defer ticker.Stop()
	for {
		// The lock is probed before the read: a free lock then a Running
		// Registry is a failure that no sleep explains.
		unlock, lockErr := messagestore.NewStore(filepath.Dir(filepath.Dir(s.RegistryPath))).LockTargetDispatch(uid, time.Millisecond)
		if lockErr == nil {
			unlock()
		}
		later, err := s.Load()
		if err != nil {
			break
		}
		agent, found := later.Agent(uid)
		current, ok := later.Pane(pane.Metadata.UID)
		if !found || !ok || current.Status.ProcessSession == nil || current.Status.ProcessSession.Binding != pane.Status.ProcessSession.Binding {
			break
		}
		if agent.Status.Phase == coremetadata.PhaseOffline {
			// Asked before the claim is read, so a claim published meanwhile
			// is not missed.
			if SleepInProgress(s.RegistryPath, later, uid, s.identityReader()) {
				return later, agent.Clone(), current.Clone(), true
			}
			record, recordErr := ReadDeferredClaim(DeferredClaimPath(s.RegistryPath, uid))
			if recordErr == nil && DeferredClaimLive(record) {
				return later, agent.Clone(), current.Clone(), true
			}
			break
		}
		if lockErr == nil || ctx.Err() != nil {
			break
		}
		<-ticker.C
	}
	return coremetadata.Registry{}, coremetadata.Agent{}, coremetadata.Pane{}, false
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
