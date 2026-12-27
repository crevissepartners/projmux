package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// SDK StartTurn hand-over cases that need no claimant process: the refusals,
// and how a wait ends. The claim names this test process, so nothing takes the
// input unless the case stands in for the claimant. Real claimants are in
// agent_relaunch_deferred_test.go.

// waitingClaim writes a claim in state and creates the guard's lock file, so a
// refusal can be compared byte for byte.
func (f turnClaimFixture) waitingClaim(t *testing.T, state string) {
	t.Helper()
	path := f.claim(t, state)
	unlock, err := lockDeferredClaim(path)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func (f turnClaimFixture) handOver(ctx context.Context, edit func(*core.TurnRequest)) (core.TurnResult, error) {
	req := core.TurnRequest{Ref: "uid:" + f.uid, Text: "input", AllowDeferredFirstInput: true}
	if edit != nil {
		edit(&req)
	}
	return f.sdk.StartTurn(ctx, req)
}

func requireTurnCode(t *testing.T, result core.TurnResult, err error, code projmux.Code, unknown bool) {
	t.Helper()
	var refusal *projmux.Refusal
	if !errors.As(err, &refusal) || refusal.Code != code || result.Accepted || result.OutcomeUnknown != unknown {
		t.Fatalf("want %s unknown=%t, got %+v %v", code, unknown, result, err)
	}
}

func TestSDKStartTurnDeferredRefusalsLeaveNoTrace(t *testing.T) {
	for _, tc := range []struct {
		name, claim string
		edit        func(*core.TurnRequest)
		code        projmux.Code
	}{
		{"no claim", "none", nil, projmux.CodeTurnDeferredNotWaiting},
		{"stop requested", "stop-requested", nil, projmux.CodeTurnDeferredNotWaiting},
		{"dead claimant", "dead", nil, projmux.CodeTurnDeferredNotWaiting},
		{"other binding", "live", func(r *core.TurnRequest) { r.Binding = core.ProcessBinding{Generation: "other"} }, projmux.CodeTurnStale},
		{"other generation", "live", func(r *core.TurnRequest) { r.Generation = "other" }, projmux.CodeTurnStale},
		{"blank text", "live", func(r *core.TurnRequest) { r.Text = " " }, projmux.CodeTurnInvalidInput},
		{"via", "live", func(r *core.TurnRequest) { r.Via = "dashboard" }, projmux.CodeTurnInvalidInput},
		{"too long", "live", func(r *core.TurnRequest) { r.Text = strings.Repeat("x", mutationruntime.DeferredUserInputMaxBytes+1) }, "turn-input-too-large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTurnClaimFixture(t, "claude", false)
			f.waitingClaim(t, tc.claim)
			before := f.files(t)
			result, err := f.handOver(context.Background(), tc.edit)
			requireTurnCode(t, result, err, tc.code, false)
			if after := f.files(t); !reflect.DeepEqual(before, after) {
				t.Fatal("refusal changed state")
			}
		})
	}
}

// An opted-in start records the input for the waiting claim's conversation,
// for either provider.
func TestSDKStartTurnDeferredRecordsTheConversation(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			f := newTurnClaimFixture(t, provider, false)
			f.waitingClaim(t, "live")
			// Nothing takes the input, so the caller ends the wait once it is
			// recorded.
			bounded, done := context.WithTimeout(context.Background(), 10*time.Second)
			defer done()
			ctx, cancel := context.WithCancel(bounded)
			defer cancel()
			go func() {
				for bounded.Err() == nil {
					if input, err := f.cmd.readDeferredInput(f.uid); err == nil && input != nil {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				cancel()
			}()
			result, err := f.handOver(ctx, nil)
			if !errors.Is(err, context.Canceled) || result.Accepted || result.OutcomeUnknown {
				t.Fatalf("unclaimed wait %+v %v", result, err)
			}
			input, err := f.cmd.readDeferredInput(f.uid)
			if err != nil || input == nil || input.Session != "conversation" || input.Phase != "settled" {
				t.Fatalf("recorded input %+v %v", input, err)
			}
		})
	}
}

// The claimant reads the person's input and the held messages one after the
// other. An input recorded between those reads still starts the provider, ahead
// of a message accepted after it.
func TestDeferredInputRecordedBetweenTheClaimantsReadsGoesFirst(t *testing.T) {
	for _, tc := range []struct{ provider, adapter string }{{"claude", "claude-coordination"}, {"codex", "codex-inbox"}} {
		t.Run(tc.provider, func(t *testing.T) {
			f := newTurnClaimFixture(t, tc.provider, false)
			// No provider may start: nothing but the fixture's tools is on the path.
			t.Setenv("PATH", filepath.Dir(f.tmux))
			t.Setenv("HOME", t.TempDir())
			t.Setenv("CODEX_HOME", t.TempDir())
			f.waitingClaim(t, "live")
			record, err := readDeferredClaim(f.cmd.deferredClaimPath(f.uid))
			if err != nil {
				t.Fatal(err)
			}
			store := messagestore.NewStore(f.paths.StateDir)
			claim := &deferredProcessClaim{command: f.cmd, record: record, path: f.cmd.deferredClaimPath(f.uid)}
			claim.fault = func(step string) error {
				if step != "held-read" {
					return nil
				}
				claim.fault = nil
				unlock, err := lockDeferredClaim(claim.path)
				if err != nil {
					return err
				}
				defer unlock()
				if _, handled, err := f.cmd.acceptDeferredUserTurn(f.uid, "first"); err != nil || !handled {
					return errors.Join(errors.New("input not accepted"), err)
				}
				now := time.Now().UTC()
				route := deferredMessageRoute(record)
				source := route
				source.AgentUID, source.PaneUID = "source-agent", "source-pane"
				_, _, err = store.PutDeferred(coremessage.Envelope{Version: coremessage.Version, MessageRef: "later-peer", ConversationRef: "later-conversation", Source: source, Target: route, Authority: coremessage.PeerAuthority(), Payload: "later", AcceptedAt: now, Deadline: now.Add(time.Minute)}, tc.adapter)
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			// The fixture has no provider to start, so the wake itself fails.
			if _, err = claim.WaitPeer(ctx); err == nil {
				t.Fatal("a provider started in the fixture")
			}
			input, err := f.cmd.readDeferredInput(f.uid)
			if err != nil || input == nil || input.Phase != "settled" || input.Reason == "busy" {
				t.Fatalf("the earlier input gave way to the later message: %+v %v", input, err)
			}
			peer, found, err := store.Get("later-peer")
			if err != nil || !found || peer.Delivery.State != coremessage.StateHeld {
				t.Fatalf("later message %+v %v", peer.Delivery, err)
			}
		})
	}
}

func TestSDKStartTurnDeferredEarlierInputWins(t *testing.T) {
	for _, first := range []string{"user", "peer"} {
		t.Run(first, func(t *testing.T) {
			f := newTurnClaimFixture(t, "claude", false)
			f.waitingClaim(t, "live")
			claim, err := readDeferredClaim(f.cmd.deferredClaimPath(f.uid))
			if err != nil {
				t.Fatal(err)
			}
			if first == "user" {
				if _, handled, err := f.cmd.acceptDeferredUserTurn(f.uid, "terminal first"); err != nil || !handled {
					t.Fatal("terminal input not accepted", handled, err)
				}
			} else {
				now := time.Now().UTC()
				route := deferredMessageRoute(claim)
				source := route
				source.AgentUID, source.PaneUID = "source-agent", "source-pane"
				envelope := coremessage.Envelope{Version: coremessage.Version, MessageRef: "held-peer", ConversationRef: "held-conversation", Source: source, Target: route, Authority: coremessage.PeerAuthority(), Payload: "peer", AcceptedAt: now, Deadline: now.Add(time.Minute)}
				if _, _, err = messagestore.NewStore(f.paths.StateDir).PutDeferred(envelope, "claude-coordination"); err != nil {
					t.Fatal(err)
				}
			}
			before, err := f.cmd.readDeferredInput(f.uid)
			if err != nil {
				t.Fatal(err)
			}
			result, sdkErr := f.handOver(context.Background(), nil)
			requireTurnCode(t, result, sdkErr, projmux.CodeTurnBusy, false)
			after, err := f.cmd.readDeferredInput(f.uid)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("earlier input changed", after, err)
			}
		})
	}
}

// Each case stands in for the claimant: it waits for the recorded input, leaves
// it in the named state and, where asked, cancels the caller.
func TestSDKStartTurnDeferredWaitEndings(t *testing.T) {
	settle := func(success, unknown bool, turn, reason string) func(*deferredUserInput) {
		return func(input *deferredUserInput) { input.Settle(success, unknown, turn, reason) }
	}
	take := func(input *deferredUserInput) { input.Phase = "inflight" }
	for _, tc := range []struct {
		name          string
		claimant      func(*deferredUserInput)
		cancel        bool
		code          projmux.Code
		unknown       bool
		success       bool
		cause         error
		phaseReason   string
		recordUnknown bool
	}{
		{name: "cancelled before take", cancel: true, cause: context.Canceled, phaseReason: "caller-cancelled"},
		{name: "cancelled after take", claimant: take, cancel: true, code: projmux.CodeTurnTransportUncertain, unknown: true, phaseReason: "caller-cancelled", recordUnknown: true},
		{name: "success recorded as cancelled", claimant: settle(true, false, "turn-resume", ""), cancel: true, success: true},
		{name: "ended before write", claimant: settle(false, false, "", "owner-ended"), code: projmux.CodeTurnDeferredNotDelivered, phaseReason: "owner-ended"},
		{name: "outcome unknown", claimant: settle(false, true, "", "provider-handoff-outcome-unknown"), code: projmux.CodeTurnTransportUncertain, unknown: true, phaseReason: "provider-handoff-outcome-unknown", recordUnknown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTurnClaimFixture(t, "claude", false)
			f.waitingClaim(t, "live")
			bounded, done := context.WithTimeout(context.Background(), 10*time.Second)
			defer done()
			ctx, cancel := context.WithCancel(bounded)
			defer cancel()
			stood := make(chan error, 1)
			go func() {
				stood <- func() error {
					for {
						// The claim guard is free once the SDK recorded the input.
						unlock, err := lockDeferredClaim(f.cmd.deferredClaimPath(f.uid))
						if err != nil {
							return err
						}
						input, err := f.cmd.readDeferredInput(f.uid)
						if err == nil && input != nil {
							if tc.claimant != nil {
								tc.claimant(input)
								err = f.cmd.writeDeferredInput(input)
							}
							if tc.cancel {
								cancel()
							}
							unlock()
							return err
						}
						unlock()
						if err != nil {
							return err
						}
						select {
						case <-bounded.Done():
							return bounded.Err()
						case <-time.After(10 * time.Millisecond):
						}
					}
				}()
			}()
			result, err := f.handOver(ctx, nil)
			if standErr := <-stood; standErr != nil {
				t.Fatal(standErr)
			}
			switch {
			case tc.success:
				if err != nil || !result.Accepted || result.OutcomeUnknown || result.Operation != "turn-resume" || result.Mode != "start" || !result.Process || result.Generation != "" {
					t.Fatalf("success %+v %v", result, err)
				}
				return
			case tc.cause != nil:
				if !errors.Is(err, tc.cause) || result.Accepted || result.OutcomeUnknown {
					t.Fatalf("cancelled %+v %v", result, err)
				}
			default:
				requireTurnCode(t, result, err, tc.code, tc.unknown)
			}
			input, readErr := f.cmd.readDeferredInput(f.uid)
			if readErr != nil || input == nil || input.Phase != "settled" || input.Success || input.Text != "" || input.Unknown != tc.recordUnknown || input.Reason != tc.phaseReason {
				t.Fatalf("record %+v %v", input, readErr)
			}
		})
	}
}

// The caller's earlier deadline ends the wait and cancels an untaken input.
func TestSDKStartTurnDeferredCallerDeadline(t *testing.T) {
	f := newTurnClaimFixture(t, "claude", false)
	f.waitingClaim(t, "live")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	result, err := f.handOver(ctx, nil)
	if !errors.Is(err, context.DeadlineExceeded) || result.Accepted || result.OutcomeUnknown {
		t.Fatalf("deadline %+v %v", result, err)
	}
	input, err := f.cmd.readDeferredInput(f.uid)
	if err != nil || input == nil || input.Phase != "settled" || input.Reason != "deadline-expired" || input.Unknown {
		t.Fatalf("record %+v %v", input, err)
	}
}

// The held peer lookup waits for the message store only up to its bound, and
// nothing is recorded for a caller that left while it waited.
func TestSDKStartTurnDeferredLockedMessageStore(t *testing.T) {
	for _, tc := range []struct {
		name   string
		leaves bool
	}{{name: "caller leaves during the lookup", leaves: true}, {name: "store stays locked"}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTurnClaimFixture(t, "claude", false)
			f.waitingClaim(t, "live")
			path := messagestore.NewStore(f.paths.StateDir).Path() + ".flock"
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
				t.Fatal(err)
			}
			limit := 10 * time.Second
			if tc.leaves {
				limit = 200 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			released := make(chan error, 1)
			if tc.leaves {
				go func() {
					<-ctx.Done()
					released <- syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
				}()
			}
			result, err := f.handOver(ctx, nil)
			if tc.leaves {
				if unlockErr := <-released; unlockErr != nil {
					t.Fatal(unlockErr)
				}
				if !errors.Is(err, context.DeadlineExceeded) || result.Accepted || result.OutcomeUnknown {
					t.Fatalf("left %+v %v", result, err)
				}
			} else {
				requireTurnCode(t, result, err, projmux.CodeTurnBusy, false)
			}
			if input, err := f.cmd.readDeferredInput(f.uid); err != nil || input != nil {
				t.Fatalf("record %+v %v", input, err)
			}
		})
	}
}

// A cancel that cannot take the claim guard records nothing: the call reports
// an unknown outcome and the claimant can still take the input afterwards.
func TestSDKStartTurnDeferredCancelUnrecordedStaysTakeable(t *testing.T) {
	f := newTurnClaimFixture(t, "claude", false)
	f.waitingClaim(t, "live")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan deferredHandOver, 1)
	go func() {
		result, err := f.handOver(ctx, nil)
		done <- deferredHandOver{result, err}
	}()
	bounded, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	processCLIUntil(t, bounded, func() bool {
		input, err := f.cmd.readDeferredInput(f.uid)
		if err != nil {
			t.Fatal(err)
		}
		return input != nil && input.Phase == "pending"
	})
	path := f.cmd.deferredClaimPath(f.uid)
	unlock, err := lockDeferredClaim(path)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	got := <-done
	left, readErr := f.cmd.readDeferredInput(f.uid)
	unlock()
	requireTurnCode(t, got.result, got.err, projmux.CodeTurnTransportUncertain, true)
	if readErr != nil || left == nil || left.Phase != "pending" {
		t.Fatalf("record %+v %v", left, readErr)
	}
	record, err := readDeferredClaim(path)
	if err != nil {
		t.Fatal(err)
	}
	claim := &deferredProcessClaim{command: f.cmd, record: record, path: path}
	if taken, err := claim.takeDeferredInput(context.Background()); err != nil || taken == nil {
		t.Fatalf("take %+v %v", taken, err)
	}
}
