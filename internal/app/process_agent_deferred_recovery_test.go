package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A rename that succeeded before the directory sync failed leaves the woken
// generation on disk and the retired one in memory. The claim is still this
// owner's: it goes on and addresses what it holds.
func TestProcessWakeHandoverKeepsAClaimItMayHaveMoved(t *testing.T) {
	f := newHandoverFixture(t, aiModeCodex)
	f.woken()
	f.recordRun(f.result.Binding.Generation, "thread")
	f.claim.carryWait = 10 * time.Millisecond
	store := &stuckStore{Store: f.store, stuck: map[string]bool{"waiting-peer": true}}
	f.c.messageStore = store
	left := f.claim.carry(context.Background(), f.result)
	if left == nil {
		t.Fatal("the hold was addressed at once")
	}
	writes := 0
	f.claim.fault = func(at string) error {
		if at != "claim-synced" {
			return nil
		}
		if writes++; writes == 1 {
			return errors.New("directory sync failed")
		}
		return nil
	}
	store.heal()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	f.claim.carryOn(ctx, f.result, left)
	// The write that failed, and the one that syncs it again.
	if writes != 2 {
		t.Fatalf("the claim was written %d times", writes)
	}
	if got := f.record("waiting-peer").Envelope.Target.ActivationGeneration; got != f.result.Binding.Generation {
		t.Fatalf("the hold is addressed to %s", got)
	}
	if got := f.claim.record.Binding.Generation; got != f.result.Binding.Generation {
		t.Fatalf("the owner still names %s", got)
	}
}

// An owner that only writes addresses runs no input: what a person sends it
// meanwhile ends at once as busy, not when the claim closes.
func TestProcessWakeHandoverRefusesInputWhileItOnlyAddresses(t *testing.T) {
	f := newHandoverFixture(t, aiModeCodex)
	ctx, cancel := context.WithCancel(context.Background())
	f.claim.carryWait = time.Hour
	_, done := f.carrying(ctx)
	defer func() { cancel(); f.ended(done) }()
	// The person's own command reads the store apart from the owner.
	person, _ := deferredClaimFixture(t)
	person.messagePaths, person.loadRegistry, person.messageStore = f.c.messagePaths, f.c.loadRegistry, f.store
	unlock, err := lockDeferredClaim(f.claim.path)
	if err != nil {
		t.Fatal(err)
	}
	input, handled, err := person.acceptDeferredUserTurn(f.claim.record.Agent, "new input")
	unlock()
	if err != nil || !handled || input == nil {
		t.Fatalf("not admitted: handled %t, %v", handled, err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		got, err := person.readDeferredInput(f.claim.record.Agent)
		if err != nil || got == nil {
			t.Fatal(got, err)
		}
		if got.Phase == "settled" {
			if got.Success || got.Unknown || got.Reason != "busy" {
				t.Fatalf("settled as %+v", got)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the input still waits: %s", got.Phase)
		}
	}
}
