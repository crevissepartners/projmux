package app

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	"github.com/crevissepartners/projmux/internal/core/notify"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
)

const wakeNoticePayload = "wake-notice-secret-payload"

type wakeNoticeCase struct {
	expired, cancelled, stopped, queueBroken bool
}

// runWakeNotice fails one claimed resume (the fixture has no provider to start)
// and returns the message's end state, the resume error and the notify queue.
func runWakeNotice(t *testing.T, tc wakeNoticeCase) (coremessage.Delivery, string, *notify.Store) {
	t.Helper()
	c, opts := deferredClaimFixture(t)
	now := time.Now().UTC()
	deadline := now.Add(time.Minute)
	if tc.expired {
		// Accepted by the claim's clock, already past for the resume context.
		now, deadline = now.Add(-time.Hour), now.Add(-time.Second)
		c.messageNow = func() time.Time { return now }
	}
	claim, err := c.claimDeferredProcessAgent(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = claim.Close() })
	store := c.messageStore.(*messagestore.Store)
	route := deferredMessageRoute(claim.record)
	record, _, err := store.PutDeferred(coremessage.Envelope{Version: coremessage.Version, MessageRef: "wake-notice", ConversationRef: "wake-notice-conversation", Source: route, Target: route, Authority: coremessage.PeerAuthority(), Payload: wakeNoticePayload, AcceptedAt: now, Deadline: deadline}, "claude-coordination")
	if err != nil {
		t.Fatal(err)
	}
	text, err := deferredPeerText(record)
	if err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Dir(filepath.Dir(c.messagePaths.registryPath))
	queue := notify.NewStore(filepath.Join(stateDir, notify.NotifyFileName))
	if tc.queueBroken {
		if err = os.MkdirAll(queue.Path(), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if tc.stopped {
		current, readErr := readDeferredClaim(claim.path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		current.StopRequested = true
		if err = writeDeferredClaim(claim.path, current); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if tc.cancelled {
		cancel()
	}
	_, resumeErr := claim.Resume(ctx, processResumeFirstFrame{Kind: "peer", Text: text})
	if resumeErr == nil {
		t.Fatal("resume without a provider succeeded")
	}
	got, found, err := store.Get(record.Envelope.MessageRef)
	if err != nil || !found {
		t.Fatal("held record", err)
	}
	return got.Delivery, strings.ReplaceAll(resumeErr.Error(), stateDir, "STATE"), queue
}

func TestWakeFailureLeavesOneNotice(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup wakeNoticeCase
		state coremessage.State
	}{
		{"refused", wakeNoticeCase{}, coremessage.StateFailed},
		{"deadline", wakeNoticeCase{expired: true}, coremessage.StateExpired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			delivery, _, queue := runWakeNotice(t, tc.setup)
			if delivery.State != tc.state {
				t.Fatalf("delivery = %+v", delivery)
			}
			entries, err := queue.List()
			if err != nil || len(entries) != 1 {
				t.Fatalf("notices = %+v %v", entries, err)
			}
			raw, err := json.Marshal(entries[0])
			if err != nil || strings.Contains(string(raw), wakeNoticePayload) {
				t.Fatalf("notice carries the message body: %s %v", raw, err)
			}
			// A person can remove the row although its Pane is not live.
			command := &notifyCommand{store: queue}
			if err = command.runAck("notification ack", []string{entries[0].ID}, io.Discard, io.Discard); err != nil {
				t.Fatal(err)
			}
			if entries, err = queue.List(); err != nil || len(entries) != 0 {
				t.Fatalf("notice after ack = %+v %v", entries, err)
			}
		})
	}
}

func TestWakeCancelledByAPersonLeavesNoNotice(t *testing.T) {
	for name, setup := range map[string]wakeNoticeCase{"cancelled": {cancelled: true}, "stop-requested": {stopped: true}} {
		t.Run(name, func(t *testing.T) {
			delivery, _, queue := runWakeNotice(t, setup)
			entries, err := queue.List()
			if err != nil || len(entries) != 0 || delivery.State != coremessage.StateHeld {
				t.Fatalf("delivery = %+v notices = %+v %v", delivery, entries, err)
			}
		})
	}
}

func TestWakeNoticeQueueFailureChangesNothing(t *testing.T) {
	want, wantErr, _ := runWakeNotice(t, wakeNoticeCase{})
	got, gotErr, _ := runWakeNotice(t, wakeNoticeCase{queueBroken: true})
	if got.State != want.State || got.Reason != want.Reason || got.OutcomeUnknown != want.OutcomeUnknown || gotErr != wantErr {
		t.Fatalf("delivery = %+v (want %+v)\nerr = %s\nwant %s", got, want, gotErr, wantErr)
	}
}
