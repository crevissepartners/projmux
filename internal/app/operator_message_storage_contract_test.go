package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
)

func TestOperatorSendPreservesStoreAndHistoryRoutes(t *testing.T) {
	f := newHoldFixture(t)
	state := t.TempDir()
	f.store = messagestore.NewStore(state)
	f.cmd.messageStore, f.adapter.store = f.store, f.store

	const caller = "fixture-console"
	const ref = "message-operator-original"
	const payload = "  line one\nline two\tλ  "
	origin, err := coremessage.OperatorOrigin(caller)
	if err != nil {
		t.Fatal(err)
	}
	target := publicMessageRoute(f.route)
	// The next accepted write reclaims this terminal record without sleeping.
	f.now = f.now.Add(-72 * time.Hour)
	result, err := sendOperatorFixture(f.cmd, caller, "uid:"+f.claudeUID, ref, payload, time.Minute)
	if err != nil || result.Receipt.MessageRef != ref || result.Receipt.Delivery.State != coremessage.StateDelivered {
		t.Fatalf("Claude send = %+v, %v", result, err)
	}
	record, found, err := f.store.Get(ref)
	if err != nil || !found {
		t.Fatalf("stored %s: found=%t err=%v", ref, found, err)
	}
	env := record.Envelope
	if env.Origin != origin || env.Source != (coremessage.Route{}) || env.Target != target ||
		env.Authority != coremessage.OperatorAuthority() || env.ReplyTo != "" || env.Payload != payload ||
		env.ConversationRef != conversationRefFor(ref) || record.Adapter != "claude-coordination" {
		t.Fatalf("stored operator record = %+v", record)
	}
	if len(f.adapter.submits) != 1 || f.adapter.submits[0] != ref {
		t.Fatalf("Claude dispatches = %v", f.adapter.submits)
	}

	f.now = f.now.Add(72 * time.Hour)
	const next = "message-operator-next"
	if _, err := sendOperatorFixture(f.cmd, caller, "uid:"+f.claudeUID, next, "next", time.Minute); err != nil {
		t.Fatal(err)
	}
	archive, err := messagestore.ReadArchive(state)
	if err != nil || archive.Skipped != 0 || len(archive.History) != 1 ||
		len(archive.Records) != 1 || archive.Records[0].Envelope.MessageRef != next {
		t.Fatalf("reclaim archive = %+v, %v", archive, err)
	}
	history := archive.History[0]
	// Reclaimed history keeps the Agent/provider edge, not the live Pane,
	// activation generation or incarnation used to fence delivery.
	historyTarget := coremessage.Route{AgentUID: target.AgentUID, Provider: "claude"}
	if history.MessageRef != ref || history.Origin != origin || history.Source != (coremessage.Route{}) || history.Target != historyTarget ||
		history.ConversationRef != env.ConversationRef || history.ReplyTo != "" || history.State != coremessage.StateDelivered ||
		history.PayloadBytes != len(payload) || history.PayloadSHA256 != coremessage.PayloadSHA256(payload) {
		t.Fatalf("reclaim journal = %+v", history)
	}
}

func TestOperatorCodexRefusalLeavesStoreAndJournalUnchanged(t *testing.T) {
	f := newCodexPushFixture(t)
	// Give an erroneous acceptance a terminal record to reclaim. The archive
	// must have no new journal row, not just no record under the requested ref.
	const ref = "message-operator-refused"
	old := coremessage.Envelope{
		Version: coremessage.Version, MessageRef: "message-old-peer", ConversationRef: "conversation-old-peer",
		Source: f.route, Target: f.route, Authority: coremessage.PeerAuthority(), Payload: "existing",
		AcceptedAt: f.clock.Add(-72 * time.Hour), Deadline: f.clock.Add(-72*time.Hour + time.Minute),
	}
	if _, _, err := f.store.PutAccepted(old, "codex-inbox"); err != nil {
		t.Fatal(err)
	}
	if _, changed, err := f.store.Apply(old.MessageRef, coremessage.Event{Kind: coremessage.EventDeliver,
		MessageRef: old.MessageRef, ConversationRef: old.ConversationRef, Target: old.Target,
		ObservedAt: old.AcceptedAt.Add(time.Second)}); err != nil || !changed {
		t.Fatalf("seed terminal record: changed=%t err=%v", changed, err)
	}
	read := func() string {
		t.Helper()
		return string(readCoordinationContractFile(t, f.store.Path()))
	}
	before := read()
	f.cmd.messageRoute = operatorUnreachedRoute{t: t}
	result, err := sendOperatorFixture(f.cmd, "fixture-console", "uid:"+f.target.Metadata.UID, ref, "refuse me", time.Minute)
	if !errors.Is(err, coremessage.ErrOperatorOriginTargetNotClaude) || result.Receipt.MessageRef != "" {
		t.Fatalf("Codex send = %+v, %v", result, err)
	}
	if f.binding.calls != 0 || len(f.calls) != 0 {
		t.Fatalf("refused send reached control: bindings=%d calls=%v", f.binding.calls, f.calls)
	}
	if after := read(); after != before {
		t.Fatal("refused send changed the store")
	}
	for _, name := range []string{"history.jsonl", "history.jsonl.1"} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(f.store.Path()), name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("refused send left journal %s: %v", name, err)
		}
	}
}
