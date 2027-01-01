package app

import (
	"context"
	"errors"
	"fmt"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"io"
	"os"
	"sync"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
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
	// inherited names, in memory only, the first input a dead claimant left and
	// this claim took over.
	inherited string
	// slept marks, in memory only, a claim an idle owner put itself to sleep
	// behind: it also holds late records of its retired route.
	slept bool
	// parked names what was held when an earlier wake of this sleep failed. It
	// is delivered with the next wake but starts none.
	parked map[string]bool
	// woke is set once a wake began, and tried names what was held then.
	woke  bool
	tried map[string]bool
	// waker is the message that starts the wake under way, which can be a later
	// one than the oldest held message that is sent first.
	waker *coremessage.Envelope
	// stderr takes the line of a wake record that cannot be written.
	stderr io.Writer
	// carryWait is how long an owner waits before it first tries again to
	// address the holds of a stopped wake; zero is the product's wait. Only a
	// test shortens it.
	carryWait time.Duration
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

// deferredStopError is a held claim's gate refusing because a stop was asked of
// that very claim, as a delete asks it without a signal. It reads and matches as
// the refusal it is.
type deferredStopError struct{ cause error }

func (e *deferredStopError) Error() string { return e.cause.Error() }
func (e *deferredStopError) Unwrap() error { return e.cause }

// deferredStopEnded reports that a waiting claim ended without a provider only
// because a stop was asked of it: the gate refused for the stop, or the wake was
// cancelled before the provider was born. A stop met inside another failure is
// that failure.
func deferredStopEnded(err error) bool {
	_, stopped := err.(*deferredStopError)
	return stopped || err == context.Canceled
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
	err := mutationruntime.CheckDeferredClaim(c.messagePaths.registryPath, uid, held)
	if err == nil || held == nil {
		return err
	}
	// The caller may hold the claim guard, so the file is read without it.
	if record, readErr := readDeferredClaim(claim.path); readErr == nil && record.StopRequested && deferredClaimIdentityEqual(record, *held) {
		return &deferredStopError{cause: err}
	}
	return err
}

func (c *agentCommand) claimDeferredProcessAgent(ctx context.Context, options processAgentResumeOptions, replacement ...bool) (*deferredProcessClaim, error) {
	return c.claimDeferredProcessAgentWithRefusal(ctx, options, nil, replacement...)
}

func (c *agentCommand) claimDeferredProcessAgentWithRefusal(ctx context.Context, options processAgentResumeOptions, candidateRefused *bool, replacement ...bool) (*deferredProcessClaim, error) {
	return c.claimDeferredProcess(ctx, options, false, candidateRefused, replacement...)
}

func (c *agentCommand) claimDeferredProcess(ctx context.Context, options processAgentResumeOptions, parked bool, candidateRefused *bool, replacement ...bool) (*deferredProcessClaim, error) {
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
	claim := &deferredProcessClaim{command: c, options: options, path: path, launchDigest: deferredLaunchDigest(prepared), record: deferredClaimRecord{Version: 1, Agent: candidate.Agent.Metadata.UID, Binding: candidate.Record.Binding, Provider: candidate.Record.Provider, Session: candidate.Record.SessionID, Thread: candidate.Record.ThreadID, Process: identity, Nonce: nonce, Detached: processOwnerMode(ctx) == processHostOwnerDetached, Parked: parked, Visible: localipc.SeesAllProcesses()}}
	if err = writeDeferredClaim(path, claim.record); err != nil {
		return nil, err
	}
	if err = c.reclaimDeferredInput(claim.record); err != nil {
		return nil, errors.Join(err, removeDeferredState(path))
	}
	// Nothing was accepted for this claim yet: the guard is still held.
	if input, e := c.readDeferredInput(claim.record.Agent); e != nil {
		return nil, errors.Join(e, removeDeferredState(path))
	} else if input != nil && input.Phase == "pending" {
		claim.inherited = input.Operation
	}
	return claim, nil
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
