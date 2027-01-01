package agentmessage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// protectedEnvelope is a 24-hour message to one of targets Claude Agents. With
// at most 64 per target every one of them is reply-protected once delivered.
func protectedEnvelope(index, targets int) coremessage.Envelope {
	envelope := storeEnvelope(index)
	envelope.MessageRef = fmt.Sprintf("message-protected-%04d", index)
	envelope.Target.AgentUID = fmt.Sprintf("agent-target-%02d", index%targets)
	envelope.Target.Provider = "claude"
	envelope.AcceptedAt = storeTestNow.Add(-time.Hour).Add(time.Duration(index) * time.Second)
	envelope.Deadline = envelope.AcceptedAt.Add(24 * time.Hour)
	return envelope
}

func protectedRecords(t *testing.T, count, targets int) []Record {
	t.Helper()
	records := make([]Record, count)
	for i := range records {
		records[i] = capacityTerminalRecord(t, protectedEnvelope(i, targets), "claude-coordination", coremessage.EventDeliver, "delivered")
	}
	return records
}

func storedRefs(t *testing.T, store *Store) map[string]bool {
	t.Helper()
	refs := make(map[string]bool)
	for _, ref := range capacityStoreRefs(t, store) {
		refs[ref] = true
	}
	return refs
}

func TestProtectedCapacityNeverRefusesASend(t *testing.T) {
	t.Parallel()
	records := protectedRecords(t, 200, 8)
	var waiting []string
	for i := 200; i < maxRecords; i++ {
		// The waiting messages are the oldest, so age alone would pick them first.
		envelope := protectedEnvelope(i, 8)
		envelope.AcceptedAt = storeTestNow.Add(-2 * time.Hour)
		envelope.Deadline = envelope.AcceptedAt.Add(24 * time.Hour)
		records = append(records, capacityAcceptedRecord(t, envelope, "claude-coordination"))
		waiting = append(waiting, envelope.MessageRef)
	}
	store := deliveredCapacityStore(t, records)
	for i := 1000; i < 1300; i++ {
		envelope := protectedEnvelope(i, 8)
		if _, created, err := store.PutAccepted(envelope, "claude-coordination"); err != nil || !created {
			t.Fatalf("send %d into a full store: created=%t err=%v", i, created, err)
		}
		if _, _, err := store.Apply(envelope.MessageRef, coremessage.Event{Kind: coremessage.EventDeliver, MessageRef: envelope.MessageRef,
			ConversationRef: envelope.ConversationRef, Target: envelope.Target, Reason: "delivered", ObservedAt: envelope.AcceptedAt}); err != nil {
			t.Fatal(err)
		}
	}
	refs := storedRefs(t, store)
	for _, ref := range waiting {
		if !refs[ref] {
			t.Fatalf("waiting message %s was reclaimed", ref)
		}
	}
	// Nothing is lost: what left the store is in the history log, once.
	lines := readHistoryLines(t, store.historyPath())
	if want := maxRecords + 300 - len(refs); len(lines) != want {
		t.Fatalf("history lines = %d, want %d", len(lines), want)
	}
	for _, line := range lines {
		if state := historyString(t, line, "state"); state != string(coremessage.StateDelivered) {
			t.Fatalf("reclaimed a %s record", state)
		}
	}
}

func TestProtectedCapacityGivesUpTheOldestAndLeavesHeadroom(t *testing.T) {
	t.Parallel()
	store := deliveredCapacityStore(t, protectedRecords(t, maxRecords, 8))
	if _, _, err := store.PutAccepted(storeEnvelope(1), "codex-inbox"); err != nil {
		t.Fatal(err)
	}
	refs := storedRefs(t, store)
	if len(refs) != maxRecords-capacityHeadroom {
		t.Fatalf("records = %d, want %d", len(refs), maxRecords-capacityHeadroom)
	}
	for i := range maxRecords {
		if ref := protectedEnvelope(i, 8).MessageRef; refs[ref] != (i > capacityHeadroom) {
			t.Fatalf("%s stored = %t", ref, refs[ref])
		}
	}
}

func TestProtectedCapacityReplies(t *testing.T) {
	t.Parallel()
	records := protectedRecords(t, maxRecords, 8)
	store := deliveredCapacityStore(t, records)
	reply := func(original coremessage.Envelope, ref string) error {
		_, created, err := store.PutReply(original.MessageRef, ref, "answer", original.Target, original.Source, storeTestNow, original.Deadline)
		if err == nil && !created {
			return errors.New("replayed")
		}
		return err
	}
	// The oldest message is the first to go, but not while it is being answered.
	oldest := records[0].Envelope
	if err := reply(oldest, "message-reply-oldest"); err != nil {
		t.Fatalf("first reply in a store full of protected records: %v", err)
	}
	// A message that gave up its place can no longer be answered.
	if err := reply(records[1].Envelope, "message-reply-reclaimed"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reply to a reclaimed message = %v, want ErrNotFound", err)
	}
	// However far the store turns over, no second reply is ever admitted, under
	// a fresh ref or the same one, whether or not the first is still stored.
	stored := 0
	for i := range 300 {
		if _, _, err := store.PutAccepted(storeEnvelope(2000+i), "codex-inbox"); err != nil {
			if !errors.Is(err, ErrCapacity) {
				t.Fatal(err)
			}
			break // Only waiting messages are left.
		}
		refs := storedRefs(t, store)
		if refs[oldest.MessageRef] && !refs["message-reply-oldest"] {
			t.Fatal("the original outlived its reply")
		}
		if refs[oldest.MessageRef] {
			stored++
		}
		if err := reply(oldest, fmt.Sprintf("message-reply-again-%d", i)); err == nil {
			t.Fatalf("second reply admitted after %d sends", i)
		}
		if refs := storedRefs(t, store); !refs["message-reply-oldest"] {
			if err := reply(oldest, "message-reply-oldest"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("reclaimed reply sent again = %v, want ErrNotFound", err)
			}
		}
	}
	if stored == 0 || storedRefs(t, store)[oldest.MessageRef] {
		t.Fatalf("the original was seen stored %d times and must be gone at the end", stored)
	}
}

// One long exchange is one reply group. Its old messages go while the newest,
// which the peer is about to answer, stays.
func TestProtectedCapacityLongConversationKeepsItsNewest(t *testing.T) {
	t.Parallel()
	first := protectedEnvelope(0, 1)
	records := []Record{capacityTerminalRecord(t, first, "claude-coordination", coremessage.EventDeliver, "delivered")}
	for i := 1; i < maxRecords; i++ {
		previous := records[i-1].Envelope
		next := replyEnvelope(previous, fmt.Sprintf("message-chain-%03d", i), "turn", previous.Target, previous.Source,
			first.AcceptedAt.Add(time.Duration(i)*time.Second), first.Deadline)
		records = append(records, capacityTerminalRecord(t, next, "claude-coordination", coremessage.EventDeliver, "delivered"))
	}
	store := deliveredCapacityStore(t, records)
	newest := records[maxRecords-1].Envelope
	if _, created, err := store.PutReply(newest.MessageRef, "message-chain-answer", "answer", newest.Target, newest.Source,
		storeTestNow, newest.Deadline); err != nil || !created {
		t.Fatalf("answer to the newest turn: created=%t err=%v", created, err)
	}
	if refs := storedRefs(t, store); refs[first.MessageRef] || !refs["message-chain-200"] {
		t.Fatalf("first stored=%t, turn 200 stored=%t", refs[first.MessageRef], refs["message-chain-200"])
	}
}

func TestProtectedCapacityDeletedTargetKeepsNoPlace(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		registry []string
		gone     int // index of the one record that makes room, or -1 when protection is given up
	}{
		{"deleted target goes before older live ones", []string{"agent-target-00", "agent-target-01", "agent-target-02"}, 3},
		{"unknown Registry proves no deletion", nil, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateDir := t.TempDir()
			if tc.registry != nil {
				registry := coremetadata.NewRegistry()
				for _, uid := range tc.registry {
					registry.Agents = append(registry.Agents, coremetadata.Agent{Metadata: coremetadata.ObjectMeta{UID: uid, Name: uid}})
				}
				data, err := json.Marshal(registry)
				if err != nil {
					t.Fatal(err)
				}
				path := intmetadata.PathFor(stateDir)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			store := NewStore(stateDir)
			store.now = func() time.Time { return storeTestNow }
			seedStore(t, store, protectedRecords(t, maxRecords, 4))
			if _, _, err := store.PutAccepted(storeEnvelope(1), "codex-inbox"); err != nil {
				t.Fatal(err)
			}
			refs := storedRefs(t, store)
			if tc.gone < 0 {
				if refs[protectedEnvelope(0, 4).MessageRef] || !refs[protectedEnvelope(20, 4).MessageRef] {
					t.Fatal("without a Registry the oldest records go, whatever their target")
				}
				return
			}
			for i := range maxRecords {
				if ref := protectedEnvelope(i, 4).MessageRef; refs[ref] != (i != tc.gone) {
					t.Fatalf("%s stored = %t", ref, refs[ref])
				}
			}
		})
	}
}

func TestProtectedCapacityCoversTheByteLimit(t *testing.T) {
	t.Parallel()
	// Escaped payloads reach 2 MiB long before 256 records.
	payload := strings.Repeat("<", coremessage.MaxPayloadBytes)
	store := deliveredCapacityStore(t, nil)
	for i := range 200 {
		envelope := protectedEnvelope(i, 4)
		envelope.Payload = payload
		if _, _, err := store.PutAccepted(envelope, "claude-coordination"); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
		if _, _, err := store.Apply(envelope.MessageRef, coremessage.Event{Kind: coremessage.EventDeliver, MessageRef: envelope.MessageRef,
			ConversationRef: envelope.ConversationRef, Target: envelope.Target, Reason: "delivered", ObservedAt: envelope.AcceptedAt}); err != nil {
			t.Fatalf("deliver %d: %v", i, err)
		}
	}
}

// A Codex reply is accepted as any other message, after its original and its
// own ref were read without the lock. When both are reclaimed in between, the
// replay must not be taken for a new reply.
func TestReplyReplayIsNotAcceptedOnceItsOriginalIsReclaimed(t *testing.T) {
	t.Parallel()
	for _, deferred := range []bool{false, true} {
		records := protectedRecords(t, maxRecords-1, 8)
		original := records[0].Envelope
		reply := replyEnvelope(original, "message-codex-reply", "answer", original.Target, original.Source, storeTestNow, original.Deadline)
		store := deliveredCapacityStore(t, records)
		put := store.PutAccepted
		if deferred {
			put = store.PutDeferred
		}
		// Admitting the reply to a full store keeps the original it answers.
		if _, _, err := store.PutAccepted(storeEnvelope(1), "codex-inbox"); err != nil {
			t.Fatal(err)
		}
		if _, created, err := put(reply, "claude-coordination"); err != nil || !created {
			t.Fatalf("deferred=%t first reply: created=%t err=%v", deferred, created, err)
		}
		if refs := storedRefs(t, store); !refs[original.MessageRef] || refs[records[1].Envelope.MessageRef] {
			t.Fatal("making room for a reply did not keep its original")
		}
		if _, _, err := store.Apply(reply.MessageRef, coremessage.Event{Kind: coremessage.EventDeliver, MessageRef: reply.MessageRef,
			ConversationRef: reply.ConversationRef, Target: reply.Target, Reason: "delivered", ObservedAt: storeTestNow}); err != nil {
			t.Fatal(err)
		}
		for i := 0; storedRefs(t, store)[reply.MessageRef]; i++ {
			if _, _, err := store.PutAccepted(storeEnvelope(3000+i), "codex-inbox"); err != nil {
				t.Fatal(err)
			}
		}
		if _, created, err := put(reply, "claude-coordination"); !errors.Is(err, ErrNotFound) || created {
			t.Fatalf("deferred=%t replay after reclaim: created=%t err=%v", deferred, created, err)
		}
	}
}

// The size limit makes room only for what the store would really exceed.
func TestByteLimitReclaimsNothingWhileTheRecordFits(t *testing.T) {
	t.Parallel()
	records := protectedRecords(t, 4, 4)
	size := storeByteFrame + 2*outcomeByteRoom
	for _, record := range records {
		size += encodedRecordBytes(record)
	}
	if _, reclaimed := pruneRecords(records, storeTestNow, maxStoreBytes-size, nil); len(reclaimed) != 0 {
		t.Fatalf("reclaimed %d records that fit", len(reclaimed))
	}
	if _, reclaimed := pruneRecords(protectedRecords(t, 4, 4), storeTestNow, maxStoreBytes-size+2*outcomeByteRoom, nil); len(reclaimed) != 1 {
		t.Fatalf("reclaimed %d records, want the one in the way", len(reclaimed))
	}
}
