package app

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
)

// conversationRefFor is the conversation ref the message service derives from a
// first message, written out here so the stored value is checked, not reused.
func conversationRefFor(messageRef string) string {
	digest := sha256.Sum256([]byte(messageRef))
	return fmt.Sprintf("conversation-%x", digest[:18])
}

// providerPosterRecorder stands in for the provider socket: it honours the
// fence, records the content and answers with a fixed outcome.
type providerPosterRecorder struct {
	calls   int
	content string
	outcome claudeProviderPostOutcome
	err     error
}

func (p *providerPosterRecorder) Post(content string, fence func() bool) (claudeProviderPostOutcome, error) {
	if fence != nil && !fence() {
		return claudeProviderPostOutcome{}, errors.New("route stale")
	}
	p.calls++
	p.content = content
	return p.outcome, p.err
}

// providerBarrierPoster holds one provider write open until it is released.
type providerBarrierPoster struct {
	mu      sync.Mutex
	calls   int
	started chan struct{}
	release chan struct{}
	outcome claudeProviderPostOutcome
}

func (p *providerBarrierPoster) Post(string, func() bool) (claudeProviderPostOutcome, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	close(p.started)
	<-p.release
	return p.outcome, nil
}

func (p *providerBarrierPoster) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

// explicitTestReply is the reply that answers original in its own shape.
func explicitTestReply(original coremessage.Envelope, text string) coremessage.Envelope {
	return coremessage.Envelope{Version: coremessage.Version, MessageRef: "reply-" + original.MessageRef,
		ConversationRef: original.ConversationRef, ReplyTo: original.MessageRef, Source: original.Target, Target: original.Source,
		Authority: coremessage.PeerAuthority(), Payload: text, AcceptedAt: original.AcceptedAt, Deadline: original.Deadline}
}
