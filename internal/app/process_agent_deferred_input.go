package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/signal"
	"syscall"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

type deferredUserInput = mutationruntime.DeferredUserInput

const deferredUserDeadline = mutationruntime.DeferredUserDeadline

func (c *agentCommand) readDeferredInput(uid string) (*deferredUserInput, error) {
	return mutationruntime.ReadDeferredInput(c.messagePaths.registryPath, uid)
}

func (c *agentCommand) writeDeferredInput(input *deferredUserInput) error {
	return mutationruntime.WriteDeferredInput(c.messagePaths.registryPath, input)
}

// Guard is held by acquire/Close. A dead claimant's unsubmitted slot can move
// only within the same exact retired conversation and prepared configuration.
func (c *agentCommand) reclaimDeferredInput(claim deferredClaimRecord) error {
	input, err := c.readDeferredInput(claim.Agent)
	if err != nil || input == nil || input.Phase == "settled" {
		return err
	}
	launch, err := c.readDeferredLaunch(claim.Agent)
	if err != nil {
		return err
	}
	if input.Phase == "inflight" {
		input.Settle(false, true, "", "provider-handoff-outcome-unknown")
	} else if !input.Deadline.After(c.messageClock()) {
		input.Settle(false, false, "", "deadline-expired")
	} else if input.Binding != claim.Binding || input.Session != claim.Conversation() || input.Recipe != deferredLaunchDigest(launch) {
		input.Settle(false, false, "", "stale-binding")
	} else {
		input.Nonce, input.Process = claim.Nonce, claim.Process
	}
	return c.writeDeferredInput(input)
}

// A relaunch claims first and commits its launch after that, so the claim can
// accept an input in between. That input was sent to this relaunch: it follows
// the launch the claim commits. One a dead claimant left keeps its old recipe,
// which reclaimDeferredInput then judges. Guard is held by the commit.
func (c *agentCommand) carryDeferredInput(claim *deferredProcessClaim) error {
	input, err := c.readDeferredInput(claim.record.Agent)
	if err != nil || input == nil || input.Phase != "pending" || input.Operation == claim.inherited || !input.Matches(claim.record, claim.launchDigest) {
		return err
	}
	launch, err := c.readDeferredLaunch(claim.record.Agent)
	if err != nil {
		return err
	}
	input.Recipe = deferredLaunchDigest(launch)
	return c.writeDeferredInput(input)
}

func (c *agentCommand) closeDeferredInput(claim deferredClaimRecord) error {
	input, err := c.readDeferredInput(claim.Agent)
	if err != nil || input == nil || input.Phase != "pending" || input.Nonce != claim.Nonce {
		return err
	}
	input.Settle(false, false, "", "owner-ended")
	return c.writeDeferredInput(input)
}

// Reservation calls this under the ordinary claim guard. Go Resume keeps its
// user-first semantics; it defeats an unsubmitted CLI slot without submitting
// that slot too. An active mailbox handoff can only be consumed by its owner.
func (c *agentCommand) admitDeferredInput(claim *deferredProcessClaim) error {
	if claim == nil || !mutationruntime.TakesDeferredInput(claim.record.Provider) {
		return nil
	}
	input, err := c.readDeferredInput(claim.record.Agent)
	if err != nil || input == nil || input.Phase == "settled" {
		return err
	}
	if claim.inputOperation != "" {
		if input.Operation != claim.inputOperation || input.Phase != "inflight" || input.Nonce != claim.record.Nonce || input.Process != claim.record.Process || input.Binding != claim.record.Binding || input.Session != claim.record.Conversation() || !input.Deadline.After(c.messageClock()) {
			return deferredRefused("first user input authority expired or changed")
		}
		return nil
	}
	if input.Phase == "inflight" {
		return processhost.ErrBusy
	}
	input.Settle(false, false, "", "busy")
	return c.writeDeferredInput(input)
}

func (c *agentCommand) settleDeferredInput(claim *deferredProcessClaim, success, unknown bool, turn, reason string) error {
	if claim.inputOperation == "" {
		return nil
	}
	unlock, err := lockDeferredClaim(claim.path)
	if err != nil {
		return err
	}
	defer unlock()
	input, err := c.readDeferredInput(claim.record.Agent)
	if err != nil {
		return err
	}
	if input == nil || input.Operation != claim.inputOperation || input.Nonce != claim.record.Nonce || input.Process != claim.record.Process {
		return deferredRefused("first user input witness changed")
	}
	if input.Phase == "settled" {
		return nil
	}
	input.Settle(success, unknown, turn, reason)
	return c.writeDeferredInput(input)
}

// No new socket or daemon is involved. WaitPeer also checks this bounded slot;
// only this method enters its inflight state while holding the claim mutex.
func (claim *deferredProcessClaim) resumeDeferredInput(ctx context.Context) (processAgentResumeResult, bool, error) {
	if !mutationruntime.TakesDeferredInput(claim.record.Provider) {
		return processAgentResumeResult{}, false, nil
	}
	if !claim.mu.TryLock() {
		return processAgentResumeResult{}, true, deferredClaimOwned()
	}
	defer claim.mu.Unlock()
	input, err := claim.takeDeferredInput(ctx)
	if err != nil || input == nil {
		return processAgentResumeResult{}, false, err
	}
	claim.inputOperation, claim.lifetime = input.Operation, ctx
	defer func() { claim.inputOperation, claim.lifetime = "", nil }()
	bounded, cancel := context.WithDeadline(ctx, input.Deadline)
	defer cancel()
	result, err := claim.resume(bounded, processResumeFirstFrame{Kind: "user", Text: input.Text}, nil)
	if err != nil {
		err = errors.Join(err, claim.command.settleDeferredInput(claim, false, true, "", processResumeRefused))
	}
	return result, true, err
}

func (claim *deferredProcessClaim) takeDeferredInput(ctx context.Context) (*deferredUserInput, error) {
	c := claim.command
	unlock, err := lockDeferredClaim(claim.path)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = c.checkDeferredClaim(claim.record.Agent, claim); err != nil {
		return nil, err
	}
	input, err := c.readDeferredInput(claim.record.Agent)
	if err != nil || input == nil || input.Phase == "settled" {
		return nil, err
	}
	launch, err := c.readDeferredLaunch(claim.record.Agent)
	if err != nil {
		return nil, err
	}
	if input.Phase != "pending" || !input.Matches(claim.record, deferredLaunchDigest(launch)) {
		return nil, deferredRefused("deferred input proof changed")
	}
	if !input.Deadline.After(c.messageClock()) {
		input.Settle(false, false, "", "deadline-expired")
		return nil, c.writeDeferredInput(input)
	}
	input.Phase = "inflight"
	if err = c.writeDeferredInput(input); err != nil {
		return nil, err
	}
	return input, nil
}

func (c *agentCommand) startDeferredUserTurn(action string, reg coremetadata.Registry, agent coremetadata.Agent, text string, stdout io.Writer) (bool, error) {
	var unlock func()
	verdict, err := mutationruntime.JudgeDeferredFirstInput(mutationruntime.DeferredFirstInputJudgment{
		Action:   action,
		Registry: reg,
		Agent:    agent,
		ReadClaim: func() (deferredClaimRecord, error) {
			path := c.deferredClaimPath(agent.Metadata.UID)
			release, err := lockDeferredClaim(path)
			if err != nil {
				return deferredClaimRecord{}, err
			}
			unlock = release
			return readDeferredClaim(path)
		},
		Sleeping: func() bool {
			return mutationruntime.SleepInProgress(c.messagePaths.registryPath, reg, agent.Metadata.UID, mutationruntime.ProcessIdentityReader(c.readProcessIdentity()))
		},
	})
	if err != nil {
		if unlock != nil {
			unlock()
		}
		return true, err
	}
	if verdict.Lane != mutationruntime.DeferredFirstInputDeferred {
		if unlock != nil {
			unlock()
		}
		return false, nil
	}
	input, handled, err := c.acceptDeferredUserClaim(agent.Metadata.UID, text, verdict.Claim)
	unlock()
	if err != nil || !handled {
		return handled, err
	}
	signals, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithDeadline(signals, input.Deadline)
	defer cancel()
	current, ended, err := mutationruntime.AwaitDeferredInput(ctx, c.messagePaths.registryPath, input)
	if err != nil {
		return true, err
	}
	if ended {
		reason := "deadline-expired"
		if signals.Err() != nil {
			reason = "caller-cancelled"
		}
		return true, errors.Join(deferredRefused("first user input ended; inspect Agent before retrying"), c.cancelDeferredInput(input, reason))
	}
	if !current.Success {
		return true, deferredRefused(fmt.Sprintf("first user input %s (outcomeUnknown=%t); inspect Agent before retrying", current.Reason, current.Unknown))
	}
	return true, c.writeProcessTurn(stdout, agentActionSendTurn, agent, current.Turn)
}

// Caller holds the claim guard; the OS uid is the existing local host-turn
// permission boundary. A source Agent anchor is never operator authentication.
func (c *agentCommand) acceptDeferredUserTurn(uid, text string) (*deferredUserInput, bool, error) {
	claim, err := readDeferredClaim(c.deferredClaimPath(uid))
	if err != nil {
		return nil, true, err
	}
	if !mutationruntime.DeferredClaimStartsFirstInput(claim) {
		return nil, false, nil
	}
	return c.acceptDeferredUserClaim(uid, text, claim)
}

// acceptDeferredUserClaim carries the deferred lane once the judgment chose it
// for the claim read under the claim guard.
func (c *agentCommand) acceptDeferredUserClaim(uid, text string, claim deferredClaimRecord) (*deferredUserInput, bool, error) {
	input, err := mutationruntime.DeferredUserAdmission{
		RegistryPath: c.messagePaths.registryPath,
		Load:         c.loadRegistry,
		Now:          c.messageClock,
		NewOperation: newCreateOperationID,
		HeldPeer:     c.refuseHeldDeferredPeer,
	}.Accept(uid, text, claim)
	return input, true, err
}

func (c *agentCommand) refuseHeldDeferredPeer(claim deferredClaimRecord) error {
	if claim.Parked {
		return nil
	}
	store, ok := c.messageStore.(interface {
		DeferredFor(string, string) ([]messagestore.Record, error)
	})
	if !ok {
		return deferredRefused("deferred message store unavailable")
	}
	held, err := store.DeferredFor(claim.Agent, deferredHoldReason)
	if err != nil {
		return err
	}
	for _, record := range held {
		if record.Envelope.Deadline.After(c.messageClock()) && record.Envelope.Target == deferredMessageRoute(claim) {
			return processhost.ErrBusy
		}
	}
	return nil
}

func (c *agentCommand) cancelDeferredInput(want *deferredUserInput, reason string) error {
	return mutationruntime.CancelDeferredInput(c.messagePaths.registryPath, want, reason)
}
