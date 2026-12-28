package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
)

func TestClaudeExplicitReplyRejectsForeignStaleAndAlteredCorrelationBeforeCommit(t *testing.T) {
	fixture := newClaudeCoordinationTestFixture(t)
	now := time.Now().UTC()
	original := dialogueForRoute("message-correlated", fixture.route, now)
	for _, tc := range []struct {
		name   string
		mutate func(*coremessage.Envelope)
	}{
		{"foreign ref", func(e *coremessage.Envelope) { e.ReplyTo = "message-foreign" }},
		{"foreign original source", func(e *coremessage.Envelope) { e.Target.AgentUID = "agent-other" }},
		{"stale source generation", func(e *coremessage.Envelope) { e.Source.ActivationGeneration = "old" }},
		{"stale target incarnation", func(e *coremessage.Envelope) { e.Target.Incarnation = "old" }},
		{"altered conversation", func(e *coremessage.Envelope) { e.ConversationRef = "conversation-foreign" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub := clockedPushHub(now)
			broker := &failingClaudeDialogueBroker{}
			poster := &providerPosterRecorder{outcome: claudeProviderPostOutcome{FullFrameWritten: true, WroteAny: true}}
			if got := hub.submitPush(original, broker, poster); got.State != agentdelivery.StateDelivered {
				t.Fatalf("original not delivered: %+v", got)
			}
			reply := explicitTestReply(*original.BrokerEnvelope, "answer")
			tc.mutate(&reply)
			if got := hub.commitExplicitReply(reply, fixture.route, broker); got.Kind != "reply-refused" || broker.replies != 0 {
				t.Fatalf("reply=%+v commits=%d", got, broker.replies)
			}
		})
	}
}

func TestClaudeExplicitMultipleRequestsAndHumanOverlapSelectOnlyNamedOriginal(t *testing.T) {
	fixture := newClaudeCoordinationTestFixture(t)
	now := time.Now().UTC()
	hub := clockedPushHub(now)
	broker := &failingClaudeDialogueBroker{}
	poster := &providerPosterRecorder{outcome: claudeProviderPostOutcome{FullFrameWritten: true, WroteAny: true}}
	a := dialogueForRoute("message-a", fixture.route, now)
	b := dialogueForRoute("message-b", fixture.route, now)
	hub.submitPush(a, broker, poster)
	hub.userPromptAt(1)
	hub.submitPush(b, broker, poster)
	hub.userPromptAt(2)
	for _, original := range []coremessage.Envelope{*b.BrokerEnvelope, *a.BrokerEnvelope} {
		reply := explicitTestReply(original, "chosen reply")
		if got := hub.commitExplicitReply(reply, fixture.route, broker); got.Kind != "reply-accepted" {
			t.Fatalf("reply=%+v", got)
		}
		reply.MessageRef += "-second"
		if got := hub.commitExplicitReply(reply, fixture.route, broker); got.Kind != "reply-refused" {
			t.Fatalf("duplicate=%+v", got)
		}
	}
	if broker.replies != 2 {
		t.Fatalf("commits=%d", broker.replies)
	}
}

// A reply that saw the full frame may arrive before the provider write
// returns. It waits for the delivery record instead of finding no original.
func TestClaudePushPublishesOriginalBeforeConcurrentExplicitReply(t *testing.T) {
	fixture := newClaudeCoordinationTestFixture(t)
	now := time.Now().UTC()
	hub := clockedPushHub(now)
	original := dialogueForRoute("message-concurrent-reply", fixture.route, now)
	broker := &failingClaudeDialogueBroker{}
	poster := &providerBarrierPoster{started: make(chan struct{}), release: make(chan struct{}), outcome: claudeProviderPostOutcome{FullFrameWritten: true, WroteAny: true}}
	pushed := make(chan agentdelivery.Delivery, 1)
	go func() { pushed <- hub.submitPush(original, broker, poster) }()
	<-poster.started
	if hub.mu.TryLock() {
		hub.mu.Unlock()
		close(poster.release)
		<-pushed
		t.Fatal("reply could observe an unpublished original after the provider write")
	}
	replied := make(chan claudeCoordinationResponse, 1)
	go func() {
		replied <- hub.commitExplicitReply(explicitTestReply(*original.BrokerEnvelope, "answer"), fixture.route, broker)
	}()
	close(poster.release)
	if got := <-pushed; got.State != agentdelivery.StateDelivered {
		t.Fatalf("delivery=%+v", got)
	}
	if got := <-replied; got.Kind != "reply-accepted" || broker.replies != 1 || poster.callCount() != 1 {
		t.Fatalf("reply=%+v commits=%d", got, broker.replies)
	}
}

func TestClaudeExplicitReplyUnsupportedTargetCannotCorruptStore(t *testing.T) {
	root := t.TempDir()
	store := messagestore.NewStore(root)
	original := dialogueEnvelope("message-original", time.Now().Add(time.Minute)).BrokerEnvelope
	original.Source.Provider = "claude"
	if _, _, err := store.PutAccepted(*original, "claude-coordination"); err != nil {
		t.Fatal(err)
	}
	contents := map[string]string{}
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			data, _ := os.ReadFile(path)
			contents[path] = string(data)
		}
		return err
	})
	broker := &liveClaudeDialogueBroker{store: store}
	if _, err := broker.CommitReply(*original, explicitTestReply(*original, "reply")); err == nil {
		t.Fatal("unsupported target accepted")
	}
	for path, before := range contents {
		after, err := os.ReadFile(path)
		if err != nil || string(after) != before {
			t.Fatal("rejected reply changed durable store")
		}
	}
	if _, found, err := store.Get(original.MessageRef); err != nil || !found {
		t.Fatal("store became malformed")
	}
}
