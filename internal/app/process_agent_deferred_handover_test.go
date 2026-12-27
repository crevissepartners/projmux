package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/notify"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// handoverHandle answers Observe for a woken provider that never needed a Wait.
type handoverHandle struct{ processOwnedHandle }

func (handoverHandle) Observe(processhost.Binding) (processhost.Snapshot, error) {
	return processhost.Snapshot{State: "starting"}, nil
}

// handoverFixture is a claim whose provider init proved the conversation: its
// first peer is the inflight first frame and a second one still waits.
type handoverFixture struct {
	t        *testing.T
	c        *agentCommand
	claim    *deferredProcessClaim
	result   processAgentResumeResult
	store    *messagestore.Store
	first    messagestore.Record
	waiting  messagestore.Record
	released []string
	state    string
}

func newHandoverFixture(t *testing.T, provider ...string) *handoverFixture {
	t.Helper()
	c, options := deferredClaimFixture(t)
	claim, err := c.claimDeferredProcessAgent(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = claim.Close() })
	f := &handoverFixture{t: t, c: c, claim: claim, store: c.messageStore.(*messagestore.Store), state: filepath.Dir(filepath.Dir(c.messagePaths.registryPath))}
	c.messagePaths.loadRegistry = c.loadRegistry
	c.rebind = &agentRebinder{}
	c.messageRelease = func(uid string) error {
		f.released = append(f.released, uid)
		return nil
	}
	// Another provider takes the claim over before anything is addressed to it.
	// The claim file and the claimant agree on it.
	if len(provider) > 0 {
		claim.record.Provider = provider[0]
		if provider[0] == aiModeCodex {
			claim.record.Session, claim.record.Thread = "", "thread"
		}
		if err = writeDeferredClaim(claim.path, claim.record); err != nil {
			t.Fatal(err)
		}
	}
	route := deferredMessageRoute(claim.record)
	now := time.Now().UTC()
	put := func(ref string, at time.Duration) messagestore.Record {
		envelope := coremessage.Envelope{Version: coremessage.Version, MessageRef: ref, ConversationRef: ref + "-conversation", Source: route, Target: route, Authority: coremessage.PeerAuthority(), Payload: ref, AcceptedAt: now.Add(at), Deadline: now.Add(time.Hour)}
		adapter := "claude-coordination"
		if route.Provider == aiModeCodex {
			adapter = "codex-inbox"
		}
		record, _, err := f.store.PutDeferred(envelope, adapter)
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	// Both were accepted in the past: an outcome is never observed before its
	// acceptance.
	f.first, f.waiting = put("first-peer", -2*time.Second), put("waiting-peer", -time.Second)
	if err = claim.markInflight(f.first.Envelope.MessageRef); err != nil {
		t.Fatal(err)
	}
	binding := processSchemaBinding(claim.record.Binding)
	_, recorder := newProcessOwnerStop(context.Background(), c.messagePaths.registryPath, binding)
	f.result = processAgentResumeResult{Binding: binding, Handle: handoverHandle{},
		owner:                   processAgentCreateResult{Binding: binding, Provider: claim.record.Provider, registryPath: c.messagePaths.registryPath, stopRecorder: recorder},
		deferredSynchronization: &processResumeSynchronization{changed: func(processhost.Snapshot) error { return nil }, controls: func(context.Context) error { return nil }, attention: func() error { return nil }}}
	// The handle answers the handover only: a stopped provider is judged by the
	// error, so nothing waits for it.
	return f
}

// woken gives the woken provider a generation of its own, as a real wake does:
// what still waits then names a retired generation until it is addressed.
func (f *handoverFixture) woken() {
	f.result.Binding.Generation = "woken-generation"
	f.result.owner.Binding = f.result.Binding
}

// failAt fails every attempt of one handover step.
func (f *handoverFixture) failAt(step string, cause error) {
	f.claim.fault = func(at string) error {
		if at == step {
			return cause
		}
		return nil
	}
}

func (f *handoverFixture) handover() error {
	f.t.Helper()
	first := f.first
	if f.claim.record.Provider != aiModeClaude {
		f.result.Handle = nil
	}
	_, err := f.claim.handover(context.Background(), &first, f.result)
	return err
}

func (f *handoverFixture) record(ref string) messagestore.Record {
	f.t.Helper()
	record, found, err := f.store.Get(ref)
	if err != nil || !found {
		f.t.Fatal("record is gone", ref, err)
	}
	return record
}

// steps lists the handover steps the journal recorded as failed.
func (f *handoverFixture) steps() []string {
	f.t.Helper()
	events, err := diagnostics.NewStore(filepath.Join(f.state, diagnostics.LogDirName, diagnostics.LogFileName)).Read()
	if err != nil {
		return nil
	}
	var steps []string
	for _, event := range events {
		if event.Code == "sleep.handover-failed" {
			steps = append(steps, event.Disposition)
		}
	}
	return steps
}

// handedOver requires that the waiting peer now waits for the ordinary release
// of the woken generation, and that the claim will not send it.
func (f *handoverFixture) handedOver() {
	f.t.Helper()
	record := f.record(f.waiting.Envelope.MessageRef)
	if record.Delivery.State != coremessage.StateHeld || record.Delivery.Reason != claudeHoldReasonTurnActive || record.HandoffObserved {
		f.t.Fatalf("waiting peer: %+v", record.Delivery)
	}
	if held, err := f.claim.held(); err != nil || len(held) != 0 {
		f.t.Fatal("the claim still holds", held, err)
	}
	if got := record.Envelope.Target.ActivationGeneration; got != f.result.Binding.Generation {
		f.t.Fatal("the waiting peer names generation", got)
	}
	if !slices.Equal(f.released, []string{f.claim.record.Agent}) {
		f.t.Fatal("ordinary release was not started once:", f.released)
	}
}

// A file or store step that keeps failing after delivery leaves the woken
// provider running and names itself in the journal.
func TestProcessWakeHandoverKeepsTheProviderWhenAStoreStepFails(t *testing.T) {
	for _, step := range []string{"deliver", "clear-inflight", "settle-input", "close-claim"} {
		t.Run(step, func(t *testing.T) {
			f := newHandoverFixture(t)
			// Nothing else waits, so no release is involved.
			if _, err := f.c.terminalCoordination(f.waiting, coremessage.EventFail, processResumeRefused, false, nil); err != nil {
				t.Fatal(err)
			}
			f.failAt(step, errors.New("store is busy"))
			if err := f.handover(); err != nil {
				t.Fatal("the provider was stopped:", err)
			}
			if got := f.steps(); !slices.Equal(got, []string{step}) {
				t.Fatal("journal:", got)
			}
			if step == "deliver" && !f.record(f.first.Envelope.MessageRef).HandoffObserved {
				t.Fatal("an undelivered record would expire as never handed off")
			}
		})
	}
}

// A release step that fails leaves the provider running and hands what still
// waits to the ordinary release. The record that was inflight is not sent again.
func TestProcessWakeHandoverHandsHeldPeersToTheOrdinaryRelease(t *testing.T) {
	for _, step := range []string{"hold-late", "release-lock", "observe", "record-snapshot", "read-registry", "session-snapshot", "target-route"} {
		t.Run(step, func(t *testing.T) {
			f := newHandoverFixture(t)
			f.woken()
			cause := errors.New("store is busy")
			if step == "target-route" {
				// The release gets past the session check, which needs the
				// woken generation recorded.
				f.recordRun(f.result.Binding.Generation, "")
				cause = errors.New("lease-peer-mismatch")
			}
			f.failAt(step, cause)
			if err := f.handover(); err != nil {
				t.Fatal("the provider was stopped:", err)
			}
			f.handedOver()
			if got := f.steps(); !slices.Equal(got, []string{step}) {
				t.Fatal("journal:", got)
			}
		})
	}
}

// A release that could have written a record never hands it over again.
func TestProcessWakeHandoverNeverHandsOverTheInflightPeer(t *testing.T) {
	f := newHandoverFixture(t)
	f.claim.fault = func(at string) error {
		if at != "target-route" {
			return nil
		}
		if err := f.claim.markInflight(f.waiting.Envelope.MessageRef); err != nil {
			t.Error(err)
		}
		return errors.New("release failed after a possible write")
	}
	if err := f.handover(); err != nil {
		t.Fatal("the provider was stopped:", err)
	}
	if record := f.record(f.waiting.Envelope.MessageRef); !record.Delivery.State.Terminal() || !record.Delivery.OutcomeUnknown {
		t.Fatalf("inflight peer: %+v", record.Delivery)
	}
	if len(f.released) != 0 {
		t.Fatal("released with nothing to release")
	}
}

// Without the claim file nobody knows which record was being sent, so none is
// handed over.
func TestProcessWakeHandoverHandsNothingOverAnUnreadableClaim(t *testing.T) {
	f := newHandoverFixture(t)
	f.claim.fault = func(at string) error {
		if at != "target-route" {
			return nil
		}
		if err := f.claim.markInflight(f.waiting.Envelope.MessageRef); err != nil {
			t.Error(err)
		}
		if err := os.WriteFile(f.claim.path, []byte("not a claim"), 0o600); err != nil {
			t.Error(err)
		}
		return errors.New("release failed after a possible write")
	}
	if err := f.handover(); err != nil {
		t.Fatal("the provider was stopped:", err)
	}
	f.untouched()
}

// A claim file another claimant wrote names its own submission.
func TestProcessWakeHandoverLeavesAnotherClaimsInflightPeer(t *testing.T) {
	f := newHandoverFixture(t)
	f.claim.fault = func(at string) error {
		if at != "target-route" {
			return nil
		}
		other := f.claim.record
		other.Nonce, other.Inflight = "another-claim", f.waiting.Envelope.MessageRef
		if err := writeDeferredClaim(f.claim.path, other); err != nil {
			t.Error(err)
		}
		return errors.New("release failed")
	}
	if err := f.handover(); err != nil {
		t.Fatal("the provider was stopped:", err)
	}
	f.untouched()
}

// A claim file that is gone, or another claimant's, is not evidence that
// nothing was being sent: nothing is handed over and nothing is ended.
func TestProcessWakeHandoverLeavesWhatItsClaimFileNoLongerShows(t *testing.T) {
	for _, what := range []string{"missing", "another claimant's"} {
		for _, then := range []string{"hand over", "end"} {
			t.Run(what+"/"+then, func(t *testing.T) {
				f := newHandoverFixture(t)
				cause := errors.New("release failed")
				if then == "end" {
					cause = processhost.ErrStale
				}
				f.claim.fault = func(at string) error {
					if at != "target-route" {
						return nil
					}
					var err error
					if what == "missing" {
						err = os.Remove(f.claim.path)
					} else {
						other := f.claim.record
						other.Nonce = "another-claim"
						err = writeDeferredClaim(f.claim.path, other)
					}
					if err != nil {
						t.Error(err)
					}
					return cause
				}
				if err := f.handover(); err != nil {
					t.Fatal("the provider was stopped:", err)
				}
				f.untouched()
			})
		}
	}
}

// committedThenFails is a store whose first release is written and then reports
// an error, as a failed directory sync after the rename does.
type committedThenFails struct {
	*messagestore.Store
	failed bool
}

func (s *committedThenFails) ReleaseDeferred(old, next coremessage.Route, reason, skip string, now time.Time) (int, error) {
	moved, err := s.Store.ReleaseDeferred(old, next, reason, skip, now)
	if err == nil && moved > 0 && !s.failed {
		s.failed = true
		return 0, errors.New("directory sync failed")
	}
	return moved, err
}

// The retry finds nothing left to move, and the records that did move still need
// the ordinary release.
func TestProcessWakeHandoverReleasesAfterAWriteThatReportedAnError(t *testing.T) {
	f := newHandoverFixture(t)
	f.c.messageStore = &committedThenFails{Store: f.store}
	f.failAt("release-lock", errors.New("store is busy"))
	if err := f.handover(); err != nil {
		t.Fatal("the provider was stopped:", err)
	}
	f.handedOver()
}

// A clock that stepped back makes the store ignore an outcome without an error.
// The record is then still unsettled, so it is never handed over.
func TestProcessWakeHandoverNeverHandsOverAFrameItsStoreDidNotEnd(t *testing.T) {
	for _, path := range []string{"deliver", "settle"} {
		t.Run(path, func(t *testing.T) {
			f := newHandoverFixture(t)
			before := f.first.Envelope.AcceptedAt.Add(-time.Second)
			f.c.messageNow = func() time.Time { return before }
			if path == "deliver" {
				f.failAt("release-lock", errors.New("store is busy"))
				if err := f.handover(); err != nil {
					t.Fatal("the provider was stopped:", err)
				}
			} else {
				f.claim.handOver(context.Background(), f.result)
			}
			first := f.record(f.first.Envelope.MessageRef)
			if first.Envelope.Target != f.first.Envelope.Target || first.Delivery.Reason != deferredHoldReason {
				t.Fatalf("submitted frame moved to the ordinary release: %+v", first.Delivery)
			}
		})
	}
}

// A failed resume clears the inflight record only once the store ended it: a
// written frame whose outcome a stepped-back clock made the store ignore stays
// inflight, so it is not sent again. One a refusal never gave the provider is
// held again, for the next claim.
func TestProcessResumeFailureKeepsAnUnendedFrameInflight(t *testing.T) {
	for _, written := range []bool{true, false} {
		t.Run(map[bool]string{true: "written, clock stepped back", false: "refused"}[written], func(t *testing.T) {
			c, options := deferredClaimFixture(t)
			claim, err := c.claimDeferredProcessAgent(context.Background(), options)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = claim.Close() })
			store := c.messageStore.(*messagestore.Store)
			route := deferredMessageRoute(claim.record)
			now := time.Now().UTC()
			record, _, err := store.PutDeferred(coremessage.Envelope{Version: coremessage.Version, MessageRef: "unended-peer", ConversationRef: "unended-conversation", Source: route, Target: route, Authority: coremessage.PeerAuthority(), Payload: "peer", AcceptedAt: now, Deadline: now.Add(time.Hour)}, "claude-coordination")
			if err != nil {
				t.Fatal(err)
			}
			want := ""
			if written {
				if _, _, err = store.MarkHandoff(record.Envelope.MessageRef); err != nil {
					t.Fatal(err)
				}
				c.messageNow = func() time.Time { return now.Add(-time.Second) }
				want = record.Envelope.MessageRef
			}
			text, err := deferredPeerText(record)
			if err != nil {
				t.Fatal(err)
			}
			// The fixture has no provider to start, so the resume fails.
			if _, err = claim.Resume(context.Background(), processResumeFirstFrame{Kind: "peer", Text: text}); err == nil {
				t.Fatal("resume without a provider succeeded")
			}
			current, err := readDeferredClaim(claim.path)
			if err != nil || current.Inflight != want {
				t.Fatalf("inflight %q, want %q: %v", current.Inflight, want, err)
			}
			got, _, err := store.Get(record.Envelope.MessageRef)
			if err != nil || got.Delivery.State.Terminal() || !written && got.Delivery.State != coremessage.StateHeld {
				t.Fatalf("delivery = %+v %v", got.Delivery, err)
			}
		})
	}
}

// A new claimant that cannot record the outcome of what a dead one was sending
// makes no claim, so the inflight record is not lost and the frame not sent
// again. Once the clock is back the same call ends it as unknown.
func TestProcessDeferredClaimKeepsADeadClaimsUnendedFrame(t *testing.T) {
	c, options := deferredClaimFixture(t)
	claim, err := c.claimDeferredProcessAgent(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	store := c.messageStore.(*messagestore.Store)
	route := deferredMessageRoute(claim.record)
	now := time.Now().UTC()
	const ref = "dead-inflight-peer"
	if _, _, err = store.PutDeferred(coremessage.Envelope{Version: coremessage.Version, MessageRef: ref, ConversationRef: ref + "-conversation", Source: route, Target: route, Authority: coremessage.PeerAuthority(), Payload: "peer", AcceptedAt: now, Deadline: now.Add(time.Hour)}, "claude-coordination"); err != nil {
		t.Fatal(err)
	}
	if err = claim.markInflight(ref); err != nil {
		t.Fatal(err)
	}
	dead, err := readDeferredClaim(claim.path)
	if err != nil {
		t.Fatal(err)
	}
	dead.Process.Start += "-dead"
	if err = writeDeferredClaim(claim.path, dead); err != nil {
		t.Fatal(err)
	}
	c.messageNow = func() time.Time { return now.Add(-time.Second) }
	if refused, err := c.claimDeferredProcessAgent(context.Background(), options); err == nil {
		t.Cleanup(func() { _ = refused.Close() })
		t.Fatal("claimed over a frame whose outcome is not recorded")
	} else if !errors.Is(err, processhost.ErrResumeRefused) {
		t.Fatal("refusal:", err)
	}
	if kept, err := readDeferredClaim(claim.path); err != nil || kept.Nonce != dead.Nonce || kept.Inflight != ref {
		t.Fatalf("dead claim: %+v %v", kept, err)
	}
	c.messageNow = func() time.Time { return now.Add(time.Second) }
	replacement, err := c.claimDeferredProcessAgent(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = replacement.Close() })
	got, _, err := store.Get(ref)
	if err != nil || got.Delivery.State != coremessage.StateFailed || !got.Delivery.OutcomeUnknown {
		t.Fatalf("inflight peer: %+v %v", got.Delivery, err)
	}
}

// untouched requires that the waiting peer was neither ended nor handed over.
func (f *handoverFixture) untouched() {
	f.t.Helper()
	record := f.record(f.waiting.Envelope.MessageRef)
	if record.Delivery.State != coremessage.StateHeld || record.Delivery.Reason != deferredHoldReason || len(f.released) != 0 {
		f.t.Fatalf("waiting peer: %+v released %v", record.Delivery, f.released)
	}
}

// A stale generation ends what waits and leaves the Wait to judge the provider.
func TestProcessWakeHandoverEndsHeldPeersOfAStaleGeneration(t *testing.T) {
	f := newHandoverFixture(t)
	f.failAt("session-snapshot", processhost.ErrStale)
	if err := f.handover(); err != nil {
		t.Fatal("the provider was stopped:", err)
	}
	if record := f.record(f.waiting.Envelope.MessageRef); record.Delivery.State != coremessage.StateStale || record.Delivery.Reason != "stale-binding" {
		t.Fatalf("waiting peer: %+v", record.Delivery)
	}
}

// Without its synchronization an owner cannot show what the provider asks, so
// it still stops the provider. The waiting peer stays held for the next claim.
func TestProcessWakeHandoverStopsWithoutSynchronization(t *testing.T) {
	f := newHandoverFixture(t)
	f.woken()
	f.failAt("synchronization", errors.New("attention store is broken"))
	f.result.Handle = nil
	if err := f.handover(); err == nil {
		t.Fatal("kept a provider nobody can answer")
	}
	if record := f.record(f.waiting.Envelope.MessageRef); record.Delivery.State != coremessage.StateHeld || record.Delivery.Reason != deferredHoldReason ||
		record.Envelope.Target.ActivationGeneration != f.result.Binding.Generation {
		t.Fatalf("waiting peer: %+v target %+v", record.Delivery, record.Envelope.Target)
	}
	if got := f.steps(); !slices.Equal(got, []string{"synchronization"}) {
		t.Fatal("journal:", got)
	}
}

// A takeover tried again finds the attention row its earlier try wrote.
func TestProcessWakeSynchronizationAcceptsItsOwnAttentionRow(t *testing.T) {
	f := newHandoverFixture(t)
	if err := newProcessAttentionStore(f.state).activate(f.result.Binding, aiModeClaude, ""); err != nil {
		t.Fatal(err)
	}
	result := f.result
	result.deferredSynchronization = nil
	result.previousBinding = f.result.Binding
	result.previousBinding.Generation = "earlier"
	// The fixture's handle is no real one, so the control after the row fails.
	_, _, _, err := result.resumeSynchronization(&createCommand{})
	if err == nil || errors.Is(err, processhost.ErrStale) {
		t.Fatal("its own row was taken for another generation's:", err)
	}
}

// A provider that dies while it starts moves the Registry on and writes no
// attention row, so the row stays a generation behind the one a resume names.
// The Pane's newest generation takes the row over; any other is still refused.
func TestProcessResumeSynchronizationTakesOverARowLeftBehind(t *testing.T) {
	for _, newest := range []bool{true, false} {
		t.Run(map[bool]string{true: "newest generation", false: "superseded generation"}[newest], func(t *testing.T) {
			f := newHandoverFixture(t)
			registry, err := f.c.loadRegistry()
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err = intmetadata.NewStore(f.c.messagePaths.registryPath).UpdateConvergent(func(current *coremetadata.Registry) error {
				*current = registry.Clone()
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			result := f.result
			result.deferredSynchronization = nil
			result.previousBinding = f.result.Binding
			result.previousBinding.Generation = "died-while-starting"
			left := f.result.Binding
			left.Generation, left.Operation = "before-it", "before-it"
			attention := newProcessAttentionStore(f.state)
			if err := attention.activate(left, aiModeClaude, ""); err != nil {
				t.Fatal(err)
			}
			if !newest {
				result.Binding.Generation = "superseded"
			}
			// The fixture's handle is no real one, so the control after the row fails.
			_, _, _, err = result.resumeSynchronization(&createCommand{})
			records, readErr := attention.read()
			if readErr != nil {
				t.Fatal(readErr)
			}
			row := records[f.result.Binding.Pane].Binding
			if newest && (errors.Is(err, processhost.ErrStale) || row != result.Binding) {
				t.Fatalf("newest generation: %v, row %+v", err, row)
			}
			if !newest && (!errors.Is(err, processhost.ErrStale) || row != left) {
				t.Fatalf("superseded generation: %v, row %+v", err, row)
			}
		})
	}
}

// Codex has no ordinary release: a step that keeps failing stops its provider.
// What was not handed to it is addressed to the stopped generation, where the
// next claim looks, and the frame it was given is never offered again.
func TestProcessWakeHandoverStopsCodexAndKeepsWhatItWasNotGiven(t *testing.T) {
	for _, step := range []string{"deliver", "clear-inflight", "synchronization", "settle-input", "hold-late", "release-lock", "observe"} {
		t.Run(step, func(t *testing.T) {
			f := newHandoverFixture(t, aiModeCodex)
			f.woken()
			tries := 0
			f.claim.fault = func(at string) error {
				if at != step {
					return nil
				}
				tries++
				return errors.New("store is busy")
			}
			if err := f.handover(); err == nil {
				t.Fatal("the provider was not stopped")
			}
			if tries != handoverRetries {
				t.Fatal("tries:", tries)
			}
			if got := f.steps(); !slices.Equal(got, []string{step}) {
				t.Fatal("journal:", got)
			}
			next := deferredMessageRoute(f.claim.record)
			next.ActivationGeneration = f.result.Binding.Generation
			record := f.record(f.waiting.Envelope.MessageRef)
			// An Agent's own notice names the retired generation as its source too.
			if record.Delivery.State != coremessage.StateHeld || record.Delivery.Reason != deferredHoldReason || record.HandoffObserved || record.Envelope.Target != next || record.Envelope.Source != next {
				t.Fatalf("waiting peer: %+v target %+v", record.Delivery, record.Envelope.Target)
			}
			if first := f.record(f.first.Envelope.MessageRef); !first.Delivery.State.Terminal() {
				t.Fatalf("the frame the provider was given can be sent again: %+v", first.Delivery)
			}
			if len(f.released) != 0 {
				t.Fatal("ordinary release was started:", f.released)
			}
			notices, err := os.ReadFile(filepath.Join(f.state, notify.NotifyFileName))
			if err != nil || !strings.Contains(string(notices), ":wake") {
				t.Fatalf("nobody was told: %v %s", err, notices)
			}
		})
	}
}

func TestProcessWakeHandoverRetriesACodexStepThatRecovers(t *testing.T) {
	for _, step := range []string{"deliver", "clear-inflight", "settle-input"} {
		t.Run(step, func(t *testing.T) {
			f := newHandoverFixture(t, aiModeCodex)
			tries := 0
			f.claim.fault = func(at string) error {
				// The fixture has no provider to hand the held peer to, so the
				// takeover ends at the release, past the step under test.
				if at == "release-lock" {
					return errors.New("no release here")
				}
				if at != step {
					return nil
				}
				if tries++; tries < 3 {
					return errors.New("store is busy")
				}
				return nil
			}
			if err := f.handover(); err == nil || !strings.Contains(err.Error(), "release-lock") {
				t.Fatal("did not get past the step:", err)
			}
			if got := f.steps(); tries != 3 || !slices.Equal(got, []string{"release-lock"}) {
				t.Fatal("tries and journal:", tries, got)
			}
		})
	}
}
