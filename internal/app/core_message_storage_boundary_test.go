package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/pkg/projmux"
)

// TestMessageArchiveReadsStoredDeliveryEvidence leaves real stored records
// accepted, held, delivered or failed and reads the state, reason, unknown
// outcome and terminal time back through the SDK. The terminal time is when the
// terminal event was observed; accepted and held records have none.
func TestMessageArchiveReadsStoredDeliveryEvidence(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "state")
	store := messagestore.NewStore(state)
	client, err := projmux.NewClient(projmux.Options{HomeDir: root, StateDir: state, ConfigDir: filepath.Join(root, "config")})
	if err != nil {
		t.Fatal(err)
	}
	route := func(agent, provider string) coremessage.Route {
		return coremessage.Route{AgentUID: agent, PaneUID: "pane-" + agent, ActivationGeneration: "generation-1",
			Provider: provider, Incarnation: "incarnation-" + agent}
	}
	cases := []struct {
		ref     string
		event   coremessage.EventKind
		reason  string
		unknown bool
		want    coremessage.State
	}{
		{ref: "message-accepted", want: coremessage.StateAccepted},
		{ref: "message-held", event: coremessage.EventHold, reason: "target-turn-active", want: coremessage.StateHeld},
		{ref: "message-delivered", event: coremessage.EventDeliver, reason: "provider-native-peer-joined", want: coremessage.StateDelivered},
		{ref: "message-failed", event: coremessage.EventFail, reason: "provider-write-failed", want: coremessage.StateFailed},
		{ref: "message-unknown", event: coremessage.EventFail, reason: "broker-handoff-persist-failed", unknown: true, want: coremessage.StateFailed},
	}
	now := time.Now().UTC()
	observed := now.Add(time.Second)
	envelopes := map[string]coremessage.Envelope{}
	for _, tc := range cases {
		envelope := coremessage.Envelope{
			Version: coremessage.Version, MessageRef: tc.ref, ConversationRef: conversationRefFor(tc.ref),
			Source: route("agent-source", "claude"), Target: route("agent-target", "codex"),
			Authority: coremessage.PeerAuthority(), Payload: "body of " + tc.ref,
			AcceptedAt: now, Deadline: now.Add(time.Hour),
		}
		envelopes[tc.ref] = envelope
		if _, created, err := store.PutAccepted(envelope, "codex-inbox"); err != nil || !created {
			t.Fatalf("accept %s: created=%t err=%v", tc.ref, created, err)
		}
		if tc.event == "" {
			continue
		}
		if _, changed, err := store.Apply(tc.ref, coremessage.Event{Kind: tc.event, MessageRef: tc.ref,
			ConversationRef: envelope.ConversationRef, Target: envelope.Target, Reason: tc.reason,
			OutcomeUnknown: tc.unknown, ObservedAt: observed}); err != nil || !changed {
			t.Fatalf("apply %s: changed=%t err=%v", tc.ref, changed, err)
		}
	}

	before := readCoordinationContractFile(t, store.Path())
	archive, err := client.ReadMessageArchive(context.Background())
	if err != nil || len(archive.Records) != len(cases) || len(archive.History) != 0 || archive.Skipped != 0 {
		t.Fatalf("archive = %+v, %v", archive, err)
	}
	for i, tc := range cases {
		got, envelope := archive.Records[i], envelopes[tc.ref]
		var terminalAt time.Time
		if tc.want == coremessage.StateDelivered || tc.want == coremessage.StateFailed {
			terminalAt = observed
		}
		if got.MessageRef != tc.ref || got.ConversationRef != envelope.ConversationRef || got.Operator ||
			got.Source.AgentUID != envelope.Source.AgentUID || got.Source.Incarnation != envelope.Source.Incarnation ||
			got.Target.AgentUID != envelope.Target.AgentUID || got.Target.ActivationGeneration != envelope.Target.ActivationGeneration ||
			got.Payload != envelope.Payload || got.PayloadBytes != len(envelope.Payload) ||
			got.Delivery.MessageRef != tc.ref || string(got.Delivery.State) != string(tc.want) ||
			got.Delivery.Reason != tc.reason || got.Delivery.OutcomeUnknown != tc.unknown ||
			!got.Delivery.AcceptedAt.Equal(now) || !got.Delivery.TerminalAt.Equal(terminalAt) {
			t.Fatalf("%s = %+v", tc.ref, got)
		}
		record, found, err := store.Get(tc.ref)
		if err != nil || !found || record.Envelope.Version != coremessage.Version ||
			record.Envelope.Authority != coremessage.PeerAuthority() {
			t.Fatalf("stored %s = %+v, found=%t err=%v", tc.ref, record, found, err)
		}
	}
	if string(before) != string(readCoordinationContractFile(t, store.Path())) {
		t.Fatal("archive read changed the message store")
	}
}
