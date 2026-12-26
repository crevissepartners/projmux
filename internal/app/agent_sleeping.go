package app

import (
	"slices"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// A sleeping Agent is an Offline process Agent whose deferred claim is waiting:
// a message wakes it in the same conversation, so it is not a stopped Agent.

// agentStatusSleeping replaces the runtime status of a sleeping Agent in the
// human `get agents` and `describe agent` output. It is never stored and never
// written to structured output.
const agentStatusSleeping selector.Status = "sleeping"

// agentClaim is what its deferred claim says about one Agent.
type agentClaim uint8

const (
	// agentClaimNone keeps nothing: the Agent is judged as before.
	agentClaimNone agentClaim = iota
	agentClaimSleeping
	// agentClaimWaking is a sleeping Agent's claimant holding a selected input.
	agentClaimWaking
	// agentClaimUnreadable is a claim file that answers nothing, so no bulk
	// cleanup may delete on it.
	agentClaimUnreadable
)

// agentClaimLookup judges one Agent's claim. A nil lookup reads no claim.
type agentClaimLookup func(coremetadata.Registry, coremetadata.Agent) agentClaim

func (l agentClaimLookup) judge(registry coremetadata.Registry, agent coremetadata.Agent) agentClaim {
	if l == nil {
		return agentClaimNone
	}
	return l(registry, agent)
}

// claimableProcessAgent keeps claim reads to the Agents a claim can name, so a
// list costs no file read for any other Agent.
func claimableProcessAgent(registry coremetadata.Registry, agent coremetadata.Agent) bool {
	return agent.Status.Phase == coremetadata.PhaseOffline && holdsProcessPane(registry, agent)
}

// holdsProcessPane reports an Agent with exactly one process Pane.
func holdsProcessPane(registry coremetadata.Registry, agent coremetadata.Agent) bool {
	pane, ambiguous := mutationruntime.ProcessAgentPane(registry, agent.Metadata.UID)
	return pane != nil && !ambiguous
}

// newAgentClaimLookup reads claims under the state root stateDir names. A store
// with no state root holds no claim.
func newAgentClaimLookup(stateDir func() (string, error)) agentClaimLookup {
	if stateDir == nil {
		return nil
	}
	return func(registry coremetadata.Registry, agent coremetadata.Agent) agentClaim {
		if !claimableProcessAgent(registry, agent) {
			return agentClaimNone
		}
		state, err := stateDir()
		if err != nil {
			return agentClaimUnreadable
		}
		uid := agent.Metadata.UID
		// An owner between its stop and its claim is about to be asleep: no
		// cleanup may delete on the gap. Asked before the claim is read, so a
		// claim published meanwhile is not missed.
		if mutationruntime.SleepInProgress(store.PathFor(state), registry, uid, mutationruntime.KernelProcessIdentity(nil)) {
			return agentClaimSleeping
		}
		record, err := mutationruntime.ReadDeferredClaim(mutationruntime.DeferredClaimPath(store.PathFor(state), uid))
		if err != nil {
			return agentClaimUnreadable
		}
		live, match := mutationruntime.DeferredClaimLive(record), mutationruntime.DeferredClaimMatches(record, registry, uid)
		if mutationruntime.DeferredClaimWaiting(record, agent.Spec.Provider, live, match) {
			return agentClaimSleeping
		}
		record.Inflight = ""
		if mutationruntime.DeferredClaimWaiting(record, agent.Spec.Provider, live, match) {
			return agentClaimWaking
		}
		return agentClaimNone
	}
}

// lockAgentClaims holds the claim guard of every listed process Agent, whatever
// its phase, since it may stop and wait before the re-selection. No claim starts between a locked re-selection and its commit. A claimant
// takes its guard before it reads the Registry, so this is taken before the
// Registry transaction. Paths are locked in one order.
func lockAgentClaims(stateDir func() (string, error), registry coremetadata.Registry, uids []string) (func(), error) {
	release := func() {}
	if stateDir == nil {
		return release, nil
	}
	var claimable []string
	for _, uid := range uids {
		if agent, ok := registry.Agent(uid); ok && holdsProcessPane(registry, *agent) {
			claimable = append(claimable, uid)
		}
	}
	if len(claimable) == 0 {
		return release, nil
	}
	state, err := stateDir()
	if err != nil {
		return release, err
	}
	paths := make([]string, 0, len(claimable))
	for _, uid := range claimable {
		paths = append(paths, mutationruntime.DeferredClaimPath(store.PathFor(state), uid))
	}
	slices.Sort(paths)
	for _, path := range slices.Compact(paths) {
		unlock, err := mutationruntime.LockDeferredClaim(path)
		if err != nil {
			release()
			return func() {}, err
		}
		previous := release
		release = func() { unlock(); previous() }
	}
	return release, nil
}

// markSleepingAgents returns matches with the status of every sleeping Agent
// replaced. The input is not modified.
func markSleepingAgents(matches []selector.Match, registry coremetadata.Registry, claims agentClaimLookup) []selector.Match {
	out := slices.Clone(matches)
	for i := range out {
		if agent, ok := registry.Agent(out[i].UID); ok && claims.judge(registry, *agent) == agentClaimSleeping {
			out[i].Status = agentStatusSleeping
		}
	}
	return out
}
