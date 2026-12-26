package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// wakeSelfFixture is one stopped, resumable process Agent beside a second
// Agent, with no claim yet.
func wakeSelfFixture(t *testing.T, provider string) (*agentCommand, *intmetadata.Store, string, string) {
	t.Helper()
	store, binding := sessionBindingFixture(t, provider)
	other := ""
	if _, _, err := store.UpdateConvergent(func(reg *coremetadata.Registry) error {
		recordFixtureWait(t, reg, binding.Pane)
		agent, _ := reg.Agent(binding.Agent)
		created, err := (coremetadata.Mutator{Now: time.Now, NewUID: func(coremetadata.Kind) (string, error) { return "agent-wake-other", nil }, DirExists: func(string) (bool, error) { return true, nil }}).CreateAgent(reg, agent.Metadata.OwnerUID(), coremetadata.CreateAgentOptions{Provider: provider, OperationID: "op-other"})
		other = created.Metadata.UID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	state := filepath.Dir(filepath.Dir(store.Path()))
	command := &agentCommand{
		loadRegistry:  store.LoadReadOnly,
		messagePaths:  agentMessagePaths{registryPath: store.Path(), loadRegistry: store.LoadReadOnly},
		messageStore:  messagestore.NewStore(state),
		messageRoute:  liveAgentMessageRouteResolver{registryPath: store.Path()},
		messageNow:    time.Now,
		messageNewRef: newCoordinationRef,
	}
	return command, store, binding.Agent, other
}

func wakeSelfClaim(t *testing.T, c *agentCommand, uid string) *deferredProcessClaim {
	t.Helper()
	claim, err := c.claimDeferredProcessAgent(context.Background(), processAgentResumeOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: uid}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = claim.Close() })
	return claim
}

func wakeSelfSend(t *testing.T, c *agentCommand, source, target string, extra ...string) error {
	t.Helper()
	args := append([]string{"message", "send", "uid:" + target, "--source", "uid:" + source}, extra...)
	_, _, err := runRoute(t, c, append(args, "--", "notice")...)
	return err
}

func TestWakeSelfNoticeIsHeldForTheLiveClaim(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			c, _, uid, _ := wakeSelfFixture(t, provider)
			claim := wakeSelfClaim(t, c, uid)
			for range 2 {
				if err := wakeSelfSend(t, c, uid, uid); err != nil {
					t.Fatal(err)
				}
			}
			held, err := claim.held()
			if err != nil || len(held) != 2 {
				t.Fatalf("held=%d %v", len(held), err)
			}
			retired := deferredMessageRoute(claim.record)
			for _, record := range held {
				if record.Envelope.Source != retired || record.Envelope.Target != retired {
					t.Fatalf("routes: %+v %+v", record.Envelope.Source, record.Envelope.Target)
				}
			}
		})
	}
}

// A sleeping Agent's own notice is the only thing admitted: every other send
// without a live source route keeps its refusal and leaves no record.
func TestWakeSelfKeepsEveryOtherRefusal(t *testing.T) {
	for _, name := range []string{"no-claim", "stop-requested", "registry-mismatch", "dead-claimant", "another-target", "explicit-reply"} {
		t.Run(name, func(t *testing.T) {
			c, _, uid, other := wakeSelfFixture(t, aiModeClaude)
			target, extra := uid, []string(nil)
			if name != "no-claim" {
				claim := wakeSelfClaim(t, c, uid)
				record := claim.record
				switch name {
				case "stop-requested":
					record.StopRequested = true
				case "registry-mismatch":
					record.Session = "another-session"
				case "dead-claimant":
					record.Process.Start += "-different-birth"
				case "another-target":
					target = other
				case "explicit-reply":
					extra = []string{"--reply-to", "message-original"}
				}
				if err := writeDeferredClaim(claim.path, record); err != nil {
					t.Fatal(err)
				}
			}
			err := wakeSelfSend(t, c, uid, target, extra...)
			if err == nil || !strings.Contains(err.Error(), "source Agent is not eligible") {
				t.Fatalf("refusal: %v", err)
			}
			for _, agent := range []string{uid, other} {
				held, err := c.messageStore.(*messagestore.Store).DeferredFor(agent, deferredHoldReason)
				if err != nil || len(held) != 0 {
					t.Fatal("refused send left a record", err)
				}
			}
		})
	}
}

func TestWakeSelfQuestionAnswerIsHeldForTheLiveClaim(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			c, store, uid, _ := wakeSelfFixture(t, provider)
			questions := agentquestion.NewStore(t.TempDir()).CLIAsyncStore()
			question, err := questions.Create(uid, json.RawMessage(`[{"question":"Which?","options":[{"label":"yes"}]}]`), time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = questions.Resolve(question.ID, uid, map[string]string{"Which?": "yes"}, ""); err != nil {
				t.Fatal(err)
			}
			dispatch := func() agentquestion.CLIAsyncRecord {
				t.Helper()
				if err := c.dispatchQuestionOutbox(context.Background(), questions); err != nil {
					t.Fatal(err)
				}
				records, err := questions.List(uid)
				if err != nil || len(records) != 1 {
					t.Fatal(records, err)
				}
				return records[0]
			}
			held := func() []messagestore.Record {
				t.Helper()
				records, err := c.messageStore.(*messagestore.Store).DeferredFor(uid, deferredHoldReason)
				if err != nil {
					t.Fatal(err)
				}
				return records
			}
			if got := dispatch(); got.Parts[0].State != "pending" || len(held()) != 0 {
				t.Fatalf("stopped Agent without a claim: %+v", got.Parts)
			}
			claim := wakeSelfClaim(t, c, uid)
			for range 2 {
				if got := dispatch(); got.Parts[0].State != "accepted" || !got.Pending() {
					t.Fatalf("answer not held: %+v", got.Parts)
				}
			}
			records := held()
			if len(records) != 1 || records[0].Envelope.Target != deferredMessageRoute(claim.record) || !strings.Contains(records[0].Envelope.Payload, "yes") {
				t.Fatalf("held: %+v", records)
			}
			// The wake delivers that one record; the outbox only observes it.
			record := records[0]
			if _, _, err = c.messageStore.Apply(record.Envelope.MessageRef, coremessage.Event{Kind: coremessage.EventDeliver, MessageRef: record.Envelope.MessageRef, ConversationRef: record.Envelope.ConversationRef, Target: record.Envelope.Target, Reason: "provider-resume-first-frame", ObservedAt: time.Now().UTC()}); err != nil {
				t.Fatal(err)
			}
			if got := dispatch(); got.Outcome != "delivered" {
				t.Fatalf("outcome: %+v", got)
			}
			if reg, err := store.LoadReadOnly(); err != nil {
				t.Fatal(err)
			} else if agent, _ := reg.Agent(uid); agent.Status.Phase != coremetadata.PhaseOffline {
				t.Fatal("outbox changed the Agent")
			}
		})
	}
}
