package app

import (
	"context"
	"errors"
	"fmt"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"os"
	"sync"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

const deferredHoldReason = "target-awaiting-resume"

type deferredClaimRecord = mutationruntime.DeferredClaimRecord

type deferredProcessClaim struct {
	mu             sync.Mutex
	inputOperation string
	// lifetime, while set, is the owner's context for the handover that follows
	// a first input: that input's time limit does not bound what was held.
	lifetime     context.Context
	launchDigest string
	command      *agentCommand
	options      processAgentResumeOptions
	record       deferredClaimRecord
	path         string
	// slept marks, in memory only, a claim an idle owner put itself to sleep
	// behind: it also holds late records of its retired route.
	slept bool
	// uncarried marks a woken Codex claim whose holds may still name its retired
	// generation: its file stays for the next claim to address them.
	uncarried bool
	// fault fails one handover step in a test; it is nil in the product.
	fault func(step string) error
}

func (claim *deferredProcessClaim) faultAt(step string) error {
	if claim.fault == nil {
		return nil
	}
	return claim.fault(step)
}

func (c *agentCommand) deferredClaimPath(uid string) string {
	return mutationruntime.DeferredClaimPath(c.messagePaths.registryPath, uid)
}

func lockDeferredClaim(path string) (func(), error) { return mutationruntime.LockDeferredClaim(path) }
func readDeferredClaim(path string) (deferredClaimRecord, error) {
	return mutationruntime.ReadDeferredClaim(path)
}
func writeDeferredClaim(path string, record deferredClaimRecord) error {
	return mutationruntime.WriteDeferredClaim(path, record)
}
func deferredClaimLive(record deferredClaimRecord) bool {
	return mutationruntime.DeferredClaimLive(record)
}

func deferredClaimOwned() error {
	return fmt.Errorf("%s: %w: deferred process Agent has a live claimant", processResumeOwned, processhost.ErrResumeRefused)
}

func deferredClaimIdentityEqual(a, b deferredClaimRecord) bool {
	return mutationruntime.DeferredClaimIdentityEqual(a, b)
}

// checkDeferredClaim shares the claim gate with readers outside this package.
// Only the in-memory ownership of a held claim is checked here.
func (c *agentCommand) checkDeferredClaim(uid string, claim *deferredProcessClaim) error {
	var held *deferredClaimRecord
	if claim != nil {
		if claim.command != c {
			return fmt.Errorf("%s: %w: deferred claim changed", processResumeRefused, processhost.ErrResumeRefused)
		}
		held = &claim.record
	}
	return mutationruntime.CheckDeferredClaim(c.messagePaths.registryPath, uid, held)
}

func (c *agentCommand) claimDeferredProcessAgent(ctx context.Context, options processAgentResumeOptions, replacement ...bool) (*deferredProcessClaim, error) {
	return c.claimDeferredProcessAgentWithRefusal(ctx, options, nil, replacement...)
}

func (c *agentCommand) claimDeferredProcessAgentWithRefusal(ctx context.Context, options processAgentResumeOptions, candidateRefused *bool, replacement ...bool) (*deferredProcessClaim, error) {
	request, err := newProcessAgentResumeRequest(options)
	if err != nil {
		return nil, err
	}
	candidate, refused, err := c.readProcessResumeCandidate(request)
	if err != nil {
		if candidateRefused != nil {
			*candidateRefused = refused
		}
		return nil, err
	}
	explicit := len(replacement) > 0 && replacement[0]
	candidate, prepared, err := c.prepareDeferredLaunchMode(ctx, candidate, options, explicit)
	if err != nil {
		return nil, err
	}
	path := c.deferredClaimPath(candidate.Agent.Metadata.UID)
	if path == "" {
		return nil, errors.New("process-host-unavailable: deferred claim store unavailable")
	}
	unlock, err := lockDeferredClaim(path)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	old, err := readDeferredClaim(path)
	if err != nil {
		return nil, err
	}
	if deferredClaimLive(old) {
		return nil, fmt.Errorf("%w; it is already waiting for a message, so there is nothing to do", deferredClaimOwned())
	}
	if explicit {
		current, e := c.readDeferredLaunch(candidate.Agent.Metadata.UID)
		if e != nil {
			return nil, e
		}
		if deferredLaunchDigest(current) != deferredLaunchDigest(prepared) {
			return nil, deferredRefused("replacement launch changed")
		}
	}
	// Re-read under the guard: ordinary resume reservations take this same lock.
	candidate, err = c.processResumeCandidate(request)
	if err != nil {
		return nil, err
	}
	if old.Inflight != "" {
		if record, found, e := c.messageStore.Get(old.Inflight); e != nil {
			return nil, e
		} else if found && !record.Delivery.State.Terminal() {
			ended, e := c.terminalCoordination(record, "fail", "provider-handoff-outcome-unknown", true, nil)
			if e != nil {
				return nil, e
			}
			// The store can ignore the outcome: a new claim would drop the
			// only record that this frame may have been sent.
			if !ended.Delivery.State.Terminal() {
				return nil, deferredRefused("the outcome of an earlier message is not recorded yet; retry shortly")
			}
		}
	}
	identity, _, err := localipc.Process(os.Getpid())
	if err != nil {
		return nil, err
	}
	nonce, err := newCreateOperationID()
	if err != nil {
		return nil, err
	}
	claim := &deferredProcessClaim{command: c, options: options, path: path, launchDigest: deferredLaunchDigest(prepared), record: deferredClaimRecord{Version: 1, Agent: candidate.Agent.Metadata.UID, Binding: candidate.Record.Binding, Provider: candidate.Record.Provider, Session: candidate.Record.SessionID, Thread: candidate.Record.ThreadID, Process: identity, Nonce: nonce, Detached: processOwnerMode(ctx) == processHostOwnerDetached}}
	// Before the old claim file, the proof, is replaced.
	if err = c.adoptDeferred(old, claim.record); err != nil {
		return nil, err
	}
	if err = writeDeferredClaim(path, claim.record); err != nil {
		return nil, err
	}
	if err = c.reclaimDeferredInput(claim.record); err != nil {
		return nil, errors.Join(err, removeDeferredState(path))
	}
	return claim, nil
}

// adoptDeferred addresses to a new claim what an ended claim of the same Codex
// conversation still holds for its retired generation: a takeover that could
// not address it left that claim file behind. A held message was never handed
// to a provider, so it is still sent only once.
func (c *agentCommand) adoptDeferred(old, next deferredClaimRecord) error {
	if old.Nonce == "" || old.Provider != aiModeCodex || next.Provider != old.Provider || old.Agent != next.Agent || old.Thread == "" || old.Thread != next.Thread || old.Binding.PaneUID != next.Binding.PaneUID || old.Binding.Generation == next.Binding.Generation {
		return nil
	}
	store, ok := c.messageStore.(interface {
		DeferredFor(string, string) ([]messagestore.Record, error)
		ReaddressDeferred(string, coremessage.Route, coremessage.Route, string, time.Time) (messagestore.Record, error)
	})
	if !ok {
		return errors.New("process-host-unavailable: deferred message store unavailable")
	}
	held, err := store.DeferredFor(next.Agent, deferredHoldReason)
	if err != nil {
		return err
	}
	from, to := deferredMessageRoute(old), deferredMessageRoute(next)
	for _, record := range held {
		if record.Envelope.Target != from || record.HandoffObserved || record.Delivery.OutcomeUnknown || !record.Envelope.Deadline.After(c.messageClock()) {
			continue
		}
		if _, err = store.ReaddressDeferred(record.Envelope.MessageRef, from, to, deferredHoldReason, c.messageClock()); err != nil {
			return errors.Join(deferredRefused("an earlier message cannot be addressed to this claim yet; retry shortly"), err)
		}
	}
	return nil
}

func (claim *deferredProcessClaim) Close() error {
	unlock, err := lockDeferredClaim(claim.path)
	if err != nil {
		return err
	}
	defer unlock()
	record, err := readDeferredClaim(claim.path)
	if err != nil {
		return err
	}
	if record.Nonce != claim.record.Nonce {
		return nil
	}
	// Keep an unsettled write witness across claimant death/close.
	if record.Inflight != "" {
		return nil
	}
	if err = claim.command.closeDeferredInput(claim.record); err != nil {
		return err
	}
	if claim.uncarried {
		return nil
	}
	return os.Remove(claim.path)
}

// closeLeftoverClaim removes a claim file this process left behind for an
// earlier generation, when closing it failed after a wake. Such a file is live
// for as long as its owner, so the claim of a sleep would be refused by it
// after the provider had stopped. It reports false while the file remains.
func (c *agentCommand) closeLeftoverClaim(binding processhost.Binding) bool {
	path := c.deferredClaimPath(binding.Agent)
	if path == "" {
		return true
	}
	record, err := readDeferredClaim(path)
	if err != nil {
		return false
	}
	if record.Nonce == "" {
		return true
	}
	identity, _, err := localipc.Process(os.Getpid())
	if err != nil {
		return false
	}
	// Another claimant's file is for claim admission to judge, and a file of
	// this generation is the waiting claim itself.
	if record.Process != identity || record.Binding == metadataProcessBinding(binding) {
		return true
	}
	claim := &deferredProcessClaim{command: c, path: path, record: record}
	kept, err := claim.settleInflight()
	return err == nil && kept == "" && claim.Close() == nil
}

// Explicit reply acceptance runs under the producer's target claim guard.
// The helper reads its private proof; source authority remains the broker's
// ordinary live-route check and all explicit-reply gates stay in place.
func deferredReplyTargetCurrent(registryPath string, registry coremetadata.Registry, route coremessage.Route) bool {
	c := &agentCommand{messagePaths: agentMessagePaths{registryPath: registryPath}}
	record, err := readDeferredClaim(c.deferredClaimPath(route.AgentUID))
	return err == nil && deferredClaimLive(record) && processResumeCandidateToken(registry, route.AgentUID) == "" && deferredClaimMatches(record, registry, route.AgentUID) && deferredMessageRoute(record) == route
}
