package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
)

// deferredClaimInitLimit is how long a waiting claim gives Claude to send init
// when it wakes. Nobody sits in front of that wake, and a busy host or a slow
// SessionStart hook can pass the ordinary ten seconds, which fails the message
// and leaves the Agent without a claim. The message deadline still applies.
const deferredClaimInitLimit = time.Minute

type processResumeSynchronization struct {
	changed   func(processhost.Snapshot) error
	controls  func(context.Context) error
	attention func() error
}

func agentMessageHeldReceiptAction(receipt agentMessageReceipt) string {
	return agentmessages.HeldReceiptAction(receipt)
}

func (claim *deferredProcessClaim) held() ([]messagestore.Record, error) {
	store, ok := claim.command.messageStore.(interface {
		DeferredFor(string, string) ([]messagestore.Record, error)
	})
	if !ok {
		return nil, errors.New("process-host-unavailable: deferred message store unavailable")
	}
	return store.DeferredFor(claim.record.Agent, deferredHoldReason)
}

// heldRefs names what the claim holds, and is nil when that cannot be read.
func (claim *deferredProcessClaim) heldRefs() map[string]bool {
	held, err := claim.held()
	if err != nil {
		return nil
	}
	refs := make(map[string]bool, len(held))
	for _, record := range held {
		refs[record.Envelope.MessageRef] = true
	}
	return refs
}

// WaitPeer checks once immediately, then sleeps on a ticker. It owns no
// detached worker, provider process or broker while waiting.
func (claim *deferredProcessClaim) WaitPeer(ctx context.Context) (processAgentResumeResult, error) {
	defer startLostHostSweep(ctx, claim.command.messagePaths.registryPath, processGenerationSchedule{})()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return processAgentResumeResult{}, err
		}
		if err := claim.command.checkDeferredClaim(claim.record.Agent, claim); err != nil {
			return processAgentResumeResult{}, err
		}
		if result, handled, err := claim.resumeDeferredInput(ctx); handled || err != nil {
			return result, err
		}
		if err := claim.faultAt("held-read"); err != nil {
			return processAgentResumeResult{}, err
		}
		held, err := claim.held()
		if err != nil {
			return processAgentResumeResult{}, err
		}
		// Only a message that no failed wake has met starts one. The oldest held
		// message still goes first.
		var oldest *messagestore.Record
		var fresh *messagestore.Record
		for i, record := range held {
			if !record.Envelope.Deadline.After(claim.command.messageClock()) {
				if _, _, err = claim.command.messageStore.Status(record.Envelope.MessageRef, claim.command.messageClock()); err != nil {
					return processAgentResumeResult{}, err
				}
				continue
			}
			if record.Envelope.Target != deferredMessageRoute(claim.record) {
				if _, err = claim.command.terminalCoordination(record, coremessage.EventStale, "stale-binding", false, nil); err != nil {
					return processAgentResumeResult{}, err
				}
				continue
			}
			if oldest == nil {
				oldest = &held[i]
			}
			if !claim.parked[record.Envelope.MessageRef] {
				fresh = &held[i]
				break
			}
		}
		if fresh != nil {
			text, err := deferredPeerText(*oldest)
			if err != nil {
				return processAgentResumeResult{}, err
			}
			// A person's input recorded since the read above was accepted before
			// this message, and none can be recorded behind a held one.
			if result, handled, err := claim.resumeDeferredInput(ctx); handled || err != nil {
				return result, err
			}
			claim.waker = &fresh.Envelope
			result, err := claim.Resume(ctx, processResumeFirstFrame{Kind: "peer", Text: text})
			claim.waker = nil
			// The oldest one ended since it was chosen: nothing was tried, and the
			// next round chooses again.
			if !errors.Is(err, errOldestHeldChanged) {
				return result, err
			}
		}
		select {
		case <-ctx.Done():
			return processAgentResumeResult{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

// errOldestHeldChanged refuses a peer frame that is not, or no longer, the
// oldest message the claim holds.
var errOldestHeldChanged = fmt.Errorf("%s: %w: peer frame is not the oldest claimed deferred envelope", processResumeRefused, processhost.ErrResumeRefused)

// Resume is the in-process operator path. Its first frame stays a user frame;
// queued peers follow through their ordinary provider delivery adapter.
func (claim *deferredProcessClaim) Resume(ctx context.Context, frame processResumeFirstFrame) (processAgentResumeResult, error) {
	if !claim.mu.TryLock() {
		return processAgentResumeResult{}, deferredClaimOwned()
	}
	defer claim.mu.Unlock()
	if frame.Kind == "peer" {
		held, err := claim.held()
		if err != nil {
			return processAgentResumeResult{}, err
		}
		for _, record := range held {
			if record.Envelope.Target != deferredMessageRoute(claim.record) || !record.Envelope.Deadline.After(claim.command.messageClock()) {
				continue
			}
			text, err := deferredPeerText(record)
			if err != nil {
				return processAgentResumeResult{}, err
			}
			if text != frame.Text {
				break
			}
			return claim.resume(ctx, frame, &record)
		}
		return processAgentResumeResult{}, errOldestHeldChanged
	}
	return claim.resume(ctx, frame, nil)
}

func (claim *deferredProcessClaim) markInflight(ref string) error {
	unlock, err := lockDeferredClaim(claim.path)
	if err != nil {
		return err
	}
	defer unlock()
	record, err := readDeferredClaim(claim.path)
	if err != nil {
		return err
	}
	if ref == "" {
		// Stop prevents birth, but the same exact owner must still clear a
		// cancelled pre-birth selection or a settled delivery witness. This
		// cannot admit input, clear StopRequested, or touch a replacement claim.
		if !deferredClaimIdentityEqual(record, claim.record) || !deferredClaimLive(record) {
			return deferredRefused("deferred claim changed before inflight cleanup")
		}
	} else if err = claim.command.checkDeferredClaim(claim.record.Agent, claim); err != nil {
		return err
	}
	if ref != "" && record.Inflight != "" {
		return deferredClaimOwned()
	}
	record.Inflight = ref
	return writeDeferredClaim(claim.path, record)
}

func deferredPeerText(record messagestore.Record) (string, error) {
	if record.Envelope.Target.Provider == aiModeCodex {
		return codexCoordinationContent(record.Envelope)
	}
	// The renderer needs only the durable broker envelope, not live authority.
	return providerCoordinationContent(claudeCoordinationEnvelope{BrokerEnvelope: &record.Envelope})
}

func (claim *deferredProcessClaim) resume(ctx context.Context, frame processResumeFirstFrame, first *messagestore.Record) (processAgentResumeResult, error) {
	if err := ctx.Err(); err != nil {
		return processAgentResumeResult{}, err
	}
	c := claim.command
	claim.woke, claim.tried = true, claim.heldRefs()
	if first != nil {
		text, err := deferredPeerText(*first)
		if err != nil {
			return processAgentResumeResult{}, err
		}
		frame = processResumeFirstFrame{Kind: "peer", Text: text}
		if err = claim.markInflight(first.Envelope.MessageRef); err != nil {
			if !claim.stopAsked(claim.record.Binding) {
				claim.pushWakeFailureNotice()
			}
			return processAgentResumeResult{}, err
		}
	}
	resumeCtx := ctx
	cancelResume := func() {}
	if first != nil {
		resumeCtx, cancelResume = context.WithDeadline(ctx, first.Envelope.Deadline)
	}
	defer cancelResume()
	options := claim.options
	options.claim, options.Prompt = claim, frame
	request, err := newProcessAgentResumeRequest(options)
	var result processAgentResumeResult
	if err == nil {
		result, err = c.resumeProcessAgent(resumeCtx, request)
	}
	if err != nil {
		noChild := result.hasNoChild()
		err = result.fail(err)
		// A durable exact Stop fence can precede signal/context observation.
		// Only an undispatched peer and a pre-birth, unmodified conversation
		// may be released as cancellation; handoff evidence remains unknown.
		cancelled := ctx.Err()
		if noChild && result.previousRecord == nil && cancelled == nil {
			stopped, stopErr := claim.preBirthStopRequested()
			if stopErr != nil {
				return result, errors.Join(err, stopErr)
			}
			if stopped {
				cancelled = context.Canceled
			}
		}
		if first != nil {
			current, found, readErr := c.messageStore.Get(first.Envelope.MessageRef)
			if readErr != nil || !found {
				return result, errors.Join(err, readErr, messagestore.ErrNotFound)
			}
			first.HandoffObserved = current.HandoffObserved
			first.Delivery = current.Delivery
		}
		undispatched := first == nil || (!result.inputHandedOff && !first.HandoffObserved && !first.Delivery.OutcomeUnknown && !first.Delivery.State.Terminal())
		if noChild && cancelled != nil && result.previousRecord == nil && undispatched {
			if first != nil {
				if clearErr := claim.markInflight(""); clearErr != nil {
					return result, clearErr
				}
			}
			result.Handle = nil
			return result, cancelled
		}
		if first != nil {
			kind, reason := coremessage.EventFail, processResumeRefused
			unknown := first.HandoffObserved || first.Delivery.OutcomeUnknown
			// A passed message deadline stays expired even after the write:
			// nothing sends a message again once its deadline passed.
			expired := !unknown && resumeCtx.Err() == context.DeadlineExceeded && ctx.Err() == nil
			unknown = unknown || (!expired && result.inputHandedOff)
			if unknown {
				reason = "provider-handoff-outcome-unknown"
			} else if expired {
				kind, reason = coremessage.EventExpire, "deadline-expired"
			}
			if !unknown && !expired && !first.Delivery.State.Terminal() {
				// The provider was never given it, so it stays held in its place.
				err = errors.Join(err, retryHandover(ctx, func() error { return claim.markInflight("") }))
			} else {
				ended, applyErr := c.terminalCoordination(*first, kind, reason, unknown, nil)
				err = errors.Join(err, applyErr)
				// An outcome the store ignored leaves the frame inflight: unsettled,
				// so it is not sent again.
				if applyErr == nil && ended.Delivery.State.Terminal() {
					err = errors.Join(err, claim.markInflight(""))
				}
			}
			claim.pushWakeFailureNotice()
		}
		// A provider that was born leaves its own generation as the last one of
		// the conversation, which the Registry never lets it replace. The next
		// claim looks for what is still held there.
		if !noChild && result.previousRecord != nil {
			if claim.lifetime != nil {
				ctx = claim.lifetime
			}
			if left := claim.carry(ctx, result); left != nil {
				claim.carryOn(ctx, result, left)
			}
		}
		return result, err
	}
	if claim.lifetime != nil {
		ctx = claim.lifetime
	}
	return claim.takeOver(ctx, first, result)
}

// takeOver hands the started provider over and then records the message that
// woke it. A handover that stops the provider is a failed wake, so it records
// nothing.
func (claim *deferredProcessClaim) takeOver(ctx context.Context, first *messagestore.Record, result processAgentResumeResult) (processAgentResumeResult, error) {
	started := time.Now().UTC()
	result, err := claim.handover(ctx, first, result)
	if err != nil || first == nil {
		return result, err
	}
	waker := claim.waker
	if waker == nil {
		waker = &first.Envelope
	}
	claim.recordMessageWake(*waker, started, result)
	return result, nil
}

// handover takes over a provider whose init proved the original conversation.
// A step that fails is tried again. A running Claude provider is then not
// stopped for it: what still waits goes to the ordinary release, and only a
// missing synchronization stops it. Codex has no ordinary release, so there a
// step that keeps failing stops the provider. What a stopped provider was not
// given waits for the next claim.
func (claim *deferredProcessClaim) handover(ctx context.Context, first *messagestore.Record, result processAgentResumeResult) (processAgentResumeResult, error) {
	c := claim.command
	keep := claim.record.Provider == aiModeClaude
	attempt := func(step string, run func() error) error {
		return retryHandover(ctx, func() error {
			if err := claim.faultAt(step); err != nil {
				return err
			}
			return run()
		})
	}
	stop := func(step string, cause error) error {
		claim.reportHandover(result, step)
		// Before the stop, so that nothing still addressed to the retired
		// generation is judged against the stopped one.
		var left *carryLeft
		if ctx.Err() == nil {
			left = claim.carry(ctx, result)
			claim.pushWakeFailureNotice()
		}
		err := result.fail(fmt.Errorf("resume handover %s: %w", step, cause))
		// The provider is stopped; only then does the claim wait to write.
		if left != nil {
			claim.carryOn(ctx, result, left)
		}
		return err
	}
	// Persist delivery before clearing its crash witness, so no new claimant can
	// duplicate it.
	undelivered := false
	if first != nil {
		err := attempt("deliver", func() error {
			record, _, err := c.messageStore.Apply(first.Envelope.MessageRef, c.publicMessageEvent(*first, coremessage.EventDeliver, "provider-resume-first-frame", false))
			// The store ignores an outcome observed before the acceptance, as
			// after a clock step, and reports no error: the record is still open.
			if err == nil && !record.Delivery.State.Terminal() {
				return errors.New("delivery was not recorded")
			}
			return err
		})
		if err != nil {
			if !keep {
				return result, stop("deliver", err)
			}
			undelivered = true
			claim.reportHandover(result, "deliver")
			// The provider has the frame the store still holds: at least its
			// deadline must then end it as an unknown outcome.
			if marker, ok := c.messageStore.(interface {
				MarkHandoff(string) (messagestore.Record, bool, error)
			}); ok {
				_, _, _ = marker.MarkHandoff(first.Envelope.MessageRef)
			}
		} else if err = attempt("clear-inflight", func() error { return claim.markInflight("") }); err != nil {
			if !keep {
				return result, stop("clear-inflight", err)
			}
			claim.reportHandover(result, "clear-inflight")
		}
	}
	var synchronization processResumeSynchronization
	if err := attempt("synchronization", func() (err error) {
		synchronization.changed, synchronization.controls, synchronization.attention, err = result.resumeSynchronization(c.rebind.create)
		return err
	}); err != nil {
		// Nothing could show what the provider asks, so it is stopped.
		return result, stop("synchronization", err)
	}
	result.deferredSynchronization = &synchronization
	if err := attempt("settle-input", func() error {
		return c.settleDeferredInput(claim, true, false, result.Binding.Operation+"-resume", "")
	}); err != nil {
		if !keep {
			return result, stop("settle-input", err)
		}
		// Close settles what is still pending.
		claim.reportHandover(result, "settle-input")
	}
	if undelivered {
		// A release would find the delivered frame still held and send it again.
		claim.handOver(ctx, result)
	} else if err := claim.drainRetrying(ctx, result); err != nil && err != ctx.Err() {
		step := "held-release"
		var failed *handoverFailure
		if errors.As(err, &failed) {
			step = failed.step
		}
		if !keep {
			return result, stop(step, err)
		}
		// Even a stale generation does not stop the provider here: the owned
		// Wait judges a replaced generation, an ending owner and an exit.
		claim.reportHandover(result, step)
		if errors.Is(err, processhost.ErrStale) {
			claim.endHeld(coremessage.EventStale, "stale-binding")
		} else {
			claim.handOver(ctx, result)
		}
	}
	if err := attempt("close-claim", claim.Close); err != nil {
		if !keep {
			return result, stop("close-claim", err)
		}
		claim.reportHandover(result, "close-claim")
	}
	return result, nil
}

// handoverRetries and handoverFirstWait bound the retries of one handover step
// to about a second and a half of waiting.
const (
	handoverRetries   = 5
	handoverFirstWait = 100 * time.Millisecond
)

// retryHandover runs a step until it succeeds, the tries run out or ctx ends.
func retryHandover(ctx context.Context, step func() error) error {
	wait := handoverFirstWait
	for try := 1; ; try++ {
		err := step()
		if err == nil || try == handoverRetries {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(wait):
		}
		wait *= 2
	}
}

// drainRetrying tries a Codex drain again while it fails before anything is
// submitted. A Claude drain hands what is left to the ordinary release instead.
func (claim *deferredProcessClaim) drainRetrying(ctx context.Context, result processAgentResumeResult) error {
	wait := handoverFirstWait
	for try := 1; ; try++ {
		err := claim.drain(ctx, result)
		var failed *handoverFailure
		if claim.record.Provider == aiModeClaude || try == handoverRetries || !errors.As(err, &failed) ||
			failed.step == "held-release" || errors.Is(err, processhost.ErrStale) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		wait *= 2
	}
}

// carryLeft is what a stopped wake could not address yet: the holds of the
// retired route from, to be addressed to the woken route to, and the latest
// deadline among them when they could last be listed.
type carryLeft struct {
	from, to coremessage.Route
	until    time.Time
}

// carry addresses what a claim still holds to the woken generation, which has
// ended or is about to stop: the next claim looks there. The frame that was being sent is
// ended or stays inflight, and either way is not offered again. It returns what
// is left when that cannot be written, and nil otherwise.
func (claim *deferredProcessClaim) carry(ctx context.Context, result processAgentResumeResult) *carryLeft {
	left := &carryLeft{from: deferredMessageRoute(claim.record)}
	left.to = left.from
	left.to.ActivationGeneration = result.Binding.Generation
	// The settlement comes first: a late record must not be held while it is
	// unknown which one was being sent.
	if retryHandover(ctx, func() (err error) {
		_, err = claim.settleInflight()
		return err
	}) == nil {
		// A late record that cannot be held does not keep the held ones behind.
		_ = retryHandover(ctx, func() error { return claim.holdLate(agentMessageReleaseLockWait) })
	}
	if retryHandover(ctx, func() error { return claim.address(left) }) == nil {
		return nil
	}
	return left
}

// address writes the woken route on every live hold of the retired one. One
// record that cannot be written does not keep the others behind.
func (claim *deferredProcessClaim) address(left *carryLeft) error {
	store, ok := claim.command.messageStore.(interface {
		ReaddressDeferred(string, coremessage.Route, coremessage.Route, string, time.Time) (messagestore.Record, error)
	})
	if !ok {
		return errors.New("process-host-unavailable: deferred release store unavailable")
	}
	skip, err := claim.settleInflight()
	if err != nil {
		return err
	}
	held, err := claim.held()
	if err != nil {
		return err
	}
	var failed []error
	var until time.Time
	for _, record := range held {
		if record.Envelope.MessageRef == skip || record.Envelope.Target != left.from || !record.Envelope.Deadline.After(claim.command.messageClock()) {
			continue
		}
		if _, err = store.ReaddressDeferred(record.Envelope.MessageRef, left.from, left.to, deferredHoldReason, claim.command.messageClock()); err != nil {
			failed = append(failed, err)
			if record.Envelope.Deadline.After(until) {
				until = record.Envelope.Deadline
			}
		}
	}
	if !until.IsZero() {
		left.until = until
	}
	return errors.Join(failed...)
}

// carryFirstWait and carryMaxWait pace the tries of a stopped wake.
const (
	carryFirstWait = time.Second
	carryMaxWait   = 30 * time.Second
	// carryStopPoll is as often as a sleeping claim looks for a stop.
	carryStopPoll = 500 * time.Millisecond
)

// carryOn keeps the claim of a stopped wake while its holds cannot be
// addressed. Only this owner knows that both generations ran one conversation,
// so it stays the live claimant, which no other claim or resume can replace
// without ending it, and moves to the woken generation, where stop and delete
// find it. It ends when everything is addressed, nothing left can still be
// delivered, a stop is asked, or the owner ends.
func (claim *deferredProcessClaim) carryOn(ctx context.Context, result processAgentResumeResult, left *carryLeft) {
	wait := claim.carryWait
	if wait <= 0 {
		wait = carryFirstWait
	}
	woken := metadataProcessBinding(result.Binding)
	// However this ends, nothing here runs what a person sent meanwhile.
	defer claim.refuseInput()
	for ctx.Err() == nil {
		claim.refuseInput()
		ended, err := claim.claimWoken(result)
		if ended || (err == nil && claim.address(left) == nil) {
			return
		}
		if !left.until.IsZero() && !left.until.After(claim.command.messageClock()) {
			return
		}
		// A delete writes its stop into the claim and signals nobody, so the
		// claim is read while the next try waits.
		for next := time.Now().Add(wait); time.Now().Before(next); {
			select {
			case <-ctx.Done():
				return
			case <-time.After(min(carryStopPoll, time.Until(next))):
			}
			if claim.stopAsked(woken) {
				return
			}
			claim.refuseInput()
		}
		wait = min(2*wait, carryMaxWait)
	}
}

// refuseInput ends a person's input that waits on a claim which only writes
// addresses now: the one that woke this run, and any sent since. What cannot be
// written is tried again at the next look, and closing the claim ends it.
func (claim *deferredProcessClaim) refuseInput() {
	c := claim.command
	_ = c.settleDeferredInput(claim, false, true, "", processResumeRefused)
	unlock, err := lockDeferredClaim(claim.path)
	if err != nil {
		return
	}
	defer unlock()
	input, err := c.readDeferredInput(claim.record.Agent)
	if err != nil || input == nil || input.Phase != "pending" || input.Nonce != claim.record.Nonce || input.Process != claim.record.Process {
		return
	}
	input.Settle(false, false, "", "busy")
	_ = c.writeDeferredInput(input)
}

// owns reports whether a claim record is still this claimant's. The file may
// already name the woken generation when the write that moved it failed after
// the rename.
func (claim *deferredProcessClaim) owns(record deferredClaimRecord, woken coremetadata.ProcessBinding) bool {
	moved := claim.record
	moved.Binding = woken
	return deferredClaimIdentityEqual(record, claim.record) || deferredClaimIdentityEqual(record, moved)
}

// stopAsked reports a stop written into the claim, or a claim file that is now
// another claimant's. A file that cannot be read says neither.
func (claim *deferredProcessClaim) stopAsked(woken coremetadata.ProcessBinding) bool {
	record, err := readDeferredClaim(claim.path)
	return err == nil && (record.StopRequested || !claim.owns(record, woken))
}

// claimWoken writes the woken generation into the claim file. ended reports
// that the claim is another claimant's or that a stop was asked of it.
func (claim *deferredProcessClaim) claimWoken(result processAgentResumeResult) (ended bool, err error) {
	unlock, err := lockDeferredClaim(claim.path)
	if err != nil {
		return false, err
	}
	defer unlock()
	record, err := readDeferredClaim(claim.path)
	if err != nil {
		return false, err
	}
	woken := metadataProcessBinding(result.Binding)
	if !claim.owns(record, woken) || record.StopRequested {
		return true, nil
	}
	// Written again while memory still names the retired generation, so that a
	// write of unknown outcome is synced.
	if record.Binding == woken && claim.record.Binding == woken {
		return false, nil
	}
	record.Binding = woken
	if err = writeDeferredClaim(claim.path, record); err == nil {
		err = claim.faultAt("claim-synced")
	}
	if err != nil {
		return false, err
	}
	claim.record.Binding = woken
	return false, nil
}

// handoverFailure names the release step a failure came from.
type handoverFailure struct {
	step  string
	cause error
}

func (f *handoverFailure) Error() string { return f.step + ": " + f.cause.Error() }
func (f *handoverFailure) Unwrap() error { return f.cause }

func (claim *deferredProcessClaim) reportHandover(result processAgentResumeResult, step string) {
	if recorder := result.owner.stopRecorder; recorder != nil {
		recorder.journal.RecordAgentSleepHandover(step, result.Binding.Agent, result.Binding.Pane)
	}
}

// settleInflight ends the record the claim was submitting, which may have
// reached the provider. It returns the ref that could not be ended. An error
// means nobody can tell what was being sent: the claim file cannot be read, or
// another claimant wrote it, whose submission is not this claim's to end.
func (claim *deferredProcessClaim) settleInflight() (string, error) {
	record, err := readDeferredClaim(claim.path)
	if err != nil {
		return "", err
	}
	// A claim file that is gone or another claimant's says nothing about what
	// this claim was sending, so this is judged before the inflight record.
	if !deferredClaimIdentityEqual(record, claim.record) {
		return "", deferredRefused("deferred claim changed before inflight cleanup")
	}
	if record.Inflight == "" {
		return "", nil
	}
	ref, c := record.Inflight, claim.command
	message, found, err := c.messageStore.Get(ref)
	if err != nil {
		return ref, nil
	}
	if found && !message.Delivery.State.Terminal() {
		ended, endErr := c.terminalCoordination(message, coremessage.EventFail, "provider-handoff-outcome-unknown", true, nil)
		if endErr != nil || !ended.Delivery.State.Terminal() {
			return ref, nil
		}
	}
	if claim.markInflight("") != nil {
		return ref, nil
	}
	return "", nil
}

// handOver gives what the claim still holds to the ordinary release of the
// woken generation, which retries and waits on its own. An owner that is ending
// or a provider that has exited keeps the records for the owned Wait to judge.
func (claim *deferredProcessClaim) handOver(ctx context.Context, result processAgentResumeResult) {
	if ctx.Err() != nil {
		return
	}
	if result.Handle != nil {
		if snapshot, err := result.Handle.Observe(result.Binding); err == nil && snapshot.Exit != nil {
			return
		}
	}
	c := claim.command
	// Records stay held while it is unknown which of them was being sent: a
	// release could send that one again.
	var skip string
	if err := retryHandover(ctx, func() (err error) {
		skip, err = claim.settleInflight()
		return err
	}); err != nil {
		claim.pushWakeFailureNotice()
		return
	}
	// A late record that cannot be held does not keep the held ones waiting.
	if err := retryHandover(ctx, func() error { return claim.holdLate(agentMessageReleaseLockWait) }); err != nil {
		claim.reportHandover(result, "hold-late")
	}
	old := deferredMessageRoute(claim.record)
	next := old
	next.ActivationGeneration = result.Binding.Generation
	// A write can report an error after it took effect, and the retry then finds
	// nothing to move: any failed try may have left records for the release.
	handed, unsure := 0, false
	err := retryHandover(ctx, func() error {
		store, ok := c.messageStore.(interface {
			ReleaseDeferred(old, next coremessage.Route, reason, skip string, now time.Time) (int, error)
		})
		if !ok {
			return errors.New("process-host-unavailable: deferred release store unavailable")
		}
		var err error
		handed, err = store.ReleaseDeferred(old, next, claudeHoldReasonTurnActive, skip, c.messageClock())
		unsure = unsure || err != nil
		return err
	})
	if (handed > 0 || unsure) && c.messageRelease != nil {
		// A launch that fails leaves them to the next turn end's release.
		_ = c.messageRelease(claim.record.Agent)
	}
	if err != nil {
		claim.pushWakeFailureNotice()
	}
}

// endHeld ends every record the claim still holds, so its sender learns now.
func (claim *deferredProcessClaim) endHeld(kind coremessage.EventKind, reason string) {
	// With the submission unknown the records are left to their deadline: an
	// end written now could call a delivered one undelivered.
	skip, err := claim.settleInflight()
	if err != nil {
		return
	}
	held, err := claim.held()
	if err != nil {
		return
	}
	for _, record := range held {
		if record.Envelope.MessageRef != skip {
			_, _ = claim.command.terminalCoordination(record, kind, reason, false, nil)
		}
	}
}

func (claim *deferredProcessClaim) drain(ctx context.Context, result processAgentResumeResult) (failure error) {
	// The step a failure came from. The end of ctx stays as it is: the caller
	// compares it.
	at := "hold-late"
	defer func() {
		if failure != nil && failure != ctx.Err() {
			failure = &handoverFailure{step: at, cause: failure}
		}
	}()
	c := claim.command
	// Dispatch is taken and freed before release: the lock order.
	if err := claim.faultAt(at); err != nil {
		return err
	}
	if err := claim.holdLate(agentMessageReleaseLockWait); err != nil {
		return err
	}
	// Deferred and ordinary held release share one target queue. Hold this
	// before listing/readdressing so neither can submit a stale held snapshot.
	at = "release-lock"
	if err := claim.faultAt(at); err != nil {
		return err
	}
	unlock, err := c.lockDeferredRelease(ctx, claim.record.Agent)
	if err != nil {
		return err
	}
	defer unlock()
	// With nothing held there is nothing to address: the owned Wait records the
	// session and judges the generation itself.
	if claim.record.Provider == aiModeClaude {
		if held, heldErr := claim.held(); heldErr == nil && len(held) == 0 {
			return nil
		}
	}
	at = "observe"
	if err := claim.faultAt(at); err != nil {
		return err
	}
	snapshot, err := result.Handle.Observe(result.Binding)
	if err != nil {
		return err
	}
	at = "record-snapshot"
	if err := claim.faultAt(at); err != nil {
		return err
	}
	if err = result.owner.recordProcessSnapshot(snapshot); err != nil {
		return err
	}
	at = "read-registry"
	if err := claim.faultAt(at); err != nil {
		return err
	}
	registry, err := c.readMessageRegistry()
	if err != nil {
		return err
	}
	at = "session-snapshot"
	if err := claim.faultAt(at); err != nil {
		return err
	}
	pane, _ := processResumePane(registry, claim.record.Agent)
	if pane == nil || pane.Status.ProcessSession == nil {
		return fmt.Errorf("resume session snapshot unavailable: %w", processhost.ErrStale)
	}
	session := pane.Status.ProcessSession
	if session.Binding != metadataProcessBinding(result.Binding) || session.SessionID != claim.record.Session || session.ThreadID != claim.record.Thread {
		return fmt.Errorf("resume session snapshot differs: %w", processhost.ErrStale)
	}
	target, found := registry.Agent(claim.record.Agent)
	if !found {
		return processhost.ErrStale
	}
	at = "target-route"
	if err := claim.faultAt(at); err != nil {
		return err
	}
	route, err := c.resolveMessageTargetRoute(registry, *target)
	if err != nil {
		return err
	}
	// Nothing is submitted until the addresses are written, so a Codex drain
	// that fails here is tried again.
	at = "address-held"
	if err := claim.faultAt(at); err != nil {
		return err
	}
	old, next := deferredMessageRoute(claim.record), publicMessageRoute(route)
	if old.AgentUID != next.AgentUID || old.PaneUID != next.PaneUID || old.Provider != next.Provider || old.Incarnation != next.Incarnation {
		return fmt.Errorf("resume route differs from retired conversation: %w", processhost.ErrStale)
	}
	store, ok := c.messageStore.(interface {
		ReaddressDeferred(string, coremessage.Route, coremessage.Route, string, time.Time) (messagestore.Record, error)
	})
	if !ok {
		return errors.New("process-host-unavailable: deferred release store unavailable")
	}
	held, err := claim.held()
	if err != nil {
		return err
	}
	// Address all unsubmitted holds before waiting. If the owner ends this
	// generation, the next claimant can match the new retired binding.
	for i, record := range held {
		if record.Envelope.Target != old || !record.Envelope.Deadline.After(c.messageClock()) {
			continue
		}
		held[i], err = store.ReaddressDeferred(record.Envelope.MessageRef, old, next, deferredHoldReason, c.messageClock())
		if err != nil {
			return err
		}
	}
	synchronize := processSnapshotSynchronizer(result.deferredSynchronization.changed, func(snapshot processhost.Snapshot) error {
		if len(snapshot.Pending) > 0 {
			return result.deferredSynchronization.controls(context.WithoutCancel(ctx))
		}
		return nil
	})
	at = "held-release"
	if err := claim.faultAt(at); err != nil {
		return err
	}
release:
	for _, record := range held {
		if err = ctx.Err(); err != nil {
			return err
		}
		if !record.Envelope.Deadline.After(c.messageClock()) {
			_, _, err = c.messageStore.Status(record.Envelope.MessageRef, c.messageClock())
			if err != nil {
				return err
			}
			continue
		}
		if record.Envelope.Target != next {
			_, err = c.terminalCoordination(record, coremessage.EventStale, "stale-binding", false, nil)
			if err != nil {
				return err
			}
			continue
		}
		for {
			snapshot, observeErr := result.Handle.Observe(result.Binding)
			if observeErr != nil {
				return observeErr
			}
			if !record.Envelope.Deadline.After(c.messageClock()) {
				_, _, err = c.messageStore.Status(record.Envelope.MessageRef, c.messageClock())
				if err != nil {
					return err
				}
				continue release
			}
			// The owned Wait that follows keeps retrying what proves nothing.
			if err = synchronize(snapshot); processRunEnded(err) {
				return err
			}
			if snapshot.Turn == "" {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(20 * time.Millisecond):
			}
		}
		// Persist the crash witness before submitting. A dead
		// claimant is never permission to resend a potentially written frame.
		if err = c.releaseDeferredPeer(ctx, record, claim.markInflight, func() error {
			snapshot, err := result.Handle.Observe(result.Binding)
			if err != nil {
				return err
			}
			if err = synchronize(snapshot); processRunEnded(err) {
				return err
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// A short lock attempt preserves owner cancellation while using the ordinary
// release's existing lock and total wait bound.
func (c *agentCommand) lockDeferredRelease(ctx context.Context, uid string) (func(), error) {
	locker, ok := c.messageStore.(agentMessageReleaseLocker)
	if !ok {
		return nil, errors.New("process-host-unavailable: deferred release lock unavailable")
	}
	end := time.Now().Add(agentMessageReleaseLockWait)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		unlock, err := locker.LockTargetRelease(uid, 20*time.Millisecond)
		if err == nil {
			return unlock, nil
		}
		if !errors.Is(err, messagestore.ErrBusy) || !time.Now().Before(end) {
			return nil, err
		}
	}
}

// The caller holds the target release lock. Judge the oldest held record with
// the ordinary release path, which does not hold it behind later queued peers.
// Only a proved zero-write hold can be retried; terminal/unknown outcomes retain
// their existing meaning. Persist a crash witness around each possible write.
func (c *agentCommand) releaseDeferredPeer(ctx context.Context, record messagestore.Record, mark func(string) error, syncStep func() error) error {
	backoff := 20 * time.Millisecond
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if syncStep != nil {
			if err := syncStep(); err != nil {
				return err
			}
		}
		current, found, err := c.messageStore.Get(record.Envelope.MessageRef)
		if err != nil || !found {
			return errors.Join(err, messagestore.ErrNotFound)
		}
		if current.Delivery.State.Terminal() {
			return nil
		}
		if !current.Envelope.Deadline.After(c.messageClock()) {
			_, _, err = c.messageStore.Status(current.Envelope.MessageRef, c.messageClock())
			return err
		}
		if err = mark(current.Envelope.MessageRef); err != nil {
			return err
		}
		outcome, _, err := c.releaseHeldMessage(current)
		if err != nil {
			return err
		}
		settled, found, err := c.messageStore.Get(current.Envelope.MessageRef)
		if err != nil || !found {
			return errors.Join(err, messagestore.ErrNotFound)
		}
		if settled.Delivery.State.Terminal() {
			return mark("")
		}
		if settled.Delivery.State != coremessage.StateHeld || settled.HandoffObserved || (outcome != heldReleaseBlocked && outcome != heldReleaseUndecidable) {
			return fmt.Errorf("%s: deferred release did not settle", processResumeRefused)
		}
		if err = mark(""); err != nil {
			return err
		}
		// Busy does not retire accepted work. Bound polling load while retaining
		// its existing message deadline and immediate context cancellation.
		pause := min(backoff, settled.Envelope.Deadline.Sub(c.messageClock()))
		backoff = min(2*backoff, 500*time.Millisecond)
		if pause > 0 {
			if err = c.sleepMessage(ctx, pause); err != nil {
				return err
			}
		}
	}
}

// The caller has proved no child and no previous-record replacement. Read Stop
// under the reservation guard; a replacement/stale owner cannot lend its fence.
func (claim *deferredProcessClaim) preBirthStopRequested() (bool, error) {
	unlock, err := lockDeferredClaim(claim.path)
	if err != nil {
		return false, err
	}
	defer unlock()
	record, err := readDeferredClaim(claim.path)
	if err != nil {
		return false, err
	}
	return record.StopRequested && deferredClaimIdentityEqual(record, claim.record) && deferredClaimLive(record), nil
}
