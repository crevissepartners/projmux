package app

import (
	"errors"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"

	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
)

const claudeNativePeerJoinedReason = "provider-native-peer-joined"

type claudeProviderCoordinationContent struct {
	Kind            string                 `json:"kind"`
	SchemaVersion   int                    `json:"schemaVersion"`
	Authority       string                 `json:"authority"`
	MessageRef      string                 `json:"messageRef"`
	ConversationRef string                 `json:"conversationRef"`
	ReplyTo         string                 `json:"replyTo,omitempty"`
	Source          any                    `json:"source"` // coordinationFrameRoute or coordinationFrameOrigin
	Target          coordinationFrameRoute `json:"target"`
	Payload         string                 `json:"payload"`
	SourceNotice    string                 `json:"sourceNotice"`
	ReplyAction     string                 `json:"replyAction"`
}

func providerCoordinationContent(envelope claudeCoordinationEnvelope, executable ...string) (string, error) {
	toolExecutable := ""
	if len(executable) == 1 {
		toolExecutable = executable[0]
	}
	return renderProviderCoordinationContent(envelope, toolExecutable, false)
}

// renderProviderCoordinationContent renders the frame content. sizeAsPeer
// keeps the peer replyAction on a self-anchored frame; only the sender's size
// pre-check asks for it, and the frame actually sent never does.
func renderProviderCoordinationContent(envelope claudeCoordinationEnvelope, executable string, sizeAsPeer bool) (string, error) {
	if envelope.BrokerEnvelope == nil {
		return "", errors.New("claude coordination broker envelope is unavailable")
	}
	return agentmessages.RenderClaudeContent(*envelope.BrokerEnvelope, executable, sizeAsPeer)
}

// submitPush is immediate. Only a proved busy process Claude reservation
// returns held for durable release; other results are terminal. Broker handoff
// persistence precedes the sole provider write. A known
// zero-byte failure is safe to report as non-ambiguous; any bytes without a
// full helper receipt are ambiguous and never retried.
func (h *claudeCoordinationHub) submitPush(envelope claudeCoordinationEnvelope, broker claudeDialogueBroker,
	poster claudeProviderPoster,
) agentdelivery.Delivery {
	h.mu.Lock()
	defer h.mu.Unlock()
	if existing := h.messages[envelope.MessageRef]; existing != nil {
		return existing.delivery
	}
	delivery, _ := agentdelivery.Reduce(agentdelivery.Delivery{}, agentdelivery.Event{
		Kind: agentdelivery.EventQueue, MessageRef: envelope.MessageRef,
	})
	message := &claudeCoordinationMessage{envelope: envelope, delivery: delivery}
	h.messages[envelope.MessageRef] = message
	if h.closed {
		message.delivery, _ = agentdelivery.Reduce(message.delivery, agentdelivery.Event{
			Kind: agentdelivery.EventStale, MessageRef: envelope.MessageRef, Reason: "helper-stale",
		})
		return message.delivery
	}
	if !envelope.Deadline.After(h.now()) {
		message.delivery, _ = agentdelivery.Reduce(message.delivery, agentdelivery.Event{
			Kind: agentdelivery.EventExpire, MessageRef: envelope.MessageRef, Reason: "ttl",
		})
		return message.delivery
	}
	// Delivery no longer waits for an explicit-reply qualification. A live
	// poster is the whole precondition; qualification now governs only the
	// reply path.
	if poster == nil {
		message.delivery, _ = agentdelivery.Reduce(message.delivery, agentdelivery.Event{
			Kind: agentdelivery.EventRefuse, MessageRef: envelope.MessageRef, Reason: "exact-provider-version-unqualified",
		})
		return message.delivery
	}
	content, err := providerCoordinationContent(envelope, h.replyExecutable)
	if err != nil {
		message.delivery, _ = agentdelivery.Reduce(message.delivery, agentdelivery.Event{
			Kind: agentdelivery.EventRefuse, MessageRef: envelope.MessageRef, Reason: "provider-frame-unsupported",
		})
		return message.delivery
	}
	// A process reservation must precede durable handoff: a busy host proves
	// zero writes, leaving the durable record safe for held release.
	processPoster, process := poster.(*processClaudeProviderPoster)
	joined := false
	// A fence proof that fails journals its end, and a check of this helper's
	// own that refuses journals its stage.
	journal, _ := broker.(claudeHandoffJournal)
	unjudged := false
	prove := func() bool { return broker.Current(*envelope.BrokerEnvelope) }
	if journal != nil {
		prove = func() bool {
			// Past the handoff the message cannot be brought again, so the one
			// more time is here.
			routeUnjudged := func(err error) bool { return errors.Is(err, errClaudeRouteUnjudged) }
			err := settleClaudeCheck(func() error { return journal.CurrentJournaled(*envelope.BrokerEnvelope) }, routeUnjudged)
			unjudged = routeUnjudged(err)
			return err == nil
		}
	}
	// retry answers a refusal that judged nothing and wrote nothing, neither to
	// the provider nor to the durable record. This helper forgets the message,
	// so that the sender may bring the same one again.
	retry := func(refusal agentdelivery.Delivery) agentdelivery.Delivery {
		delete(h.messages, envelope.MessageRef)
		refusal.Unjudged = true
		return refusal
	}
	refused := func(outcome claudeProviderPostOutcome) {
		if journal != nil && outcome.Refused != "" && envelope.BrokerEnvelope != nil {
			journal.RecordTargetRefusal(*envelope.BrokerEnvelope, outcome.Refused)
		}
	}
	// The fence both before the reservation and before the provider write.
	inTime := func() bool {
		if !envelope.Deadline.After(h.now()) {
			refused(claudeProviderPostOutcome{Refused: diagnostics.ClaudeHandoffStageDeadlinePassed})
			return false
		}
		return true
	}
	// The proof takes time, and a write may follow it at once.
	fence := func() bool { return inTime() && broker != nil && prove() && inTime() }
	if process {
		outcome, reserveErr := processPoster.reserve(content, fence, true)
		joined = outcome.Joined
		if reserveErr != nil {
			if outcome.Reason == claudeHoldReasonTurnActive {
				delete(h.messages, envelope.MessageRef) // retry only this proven zero-write refusal
				return agentdelivery.Delivery{MessageRef: envelope.MessageRef, State: agentdelivery.StateHeld, Reason: outcome.Reason}
			}
			refused(outcome)
			message.delivery = agentdelivery.Delivery{State: agentdelivery.StateFailed, MessageRef: envelope.MessageRef,
				WaiterRef: newCoordinationRef("push"), Reason: outcome.Reason}
			if unjudged || outcome.Unjudged {
				return retry(message.delivery)
			}
			return message.delivery
		}
	}
	handoffErr := errors.New("claude coordination broker is unavailable")
	if envelope.BrokerEnvelope != nil && broker != nil {
		handoffErr = broker.MarkHandoff(*envelope.BrokerEnvelope)
	}
	if handoffErr != nil {
		message.delivery, _ = agentdelivery.Reduce(message.delivery, agentdelivery.Event{
			Kind: agentdelivery.EventFail, MessageRef: envelope.MessageRef, Reason: "broker-handoff-persist-failed",
			OutcomeKnown: true,
		})
		if process {
			_ = processPoster.finish(content, claudeProviderPostOutcome{})
		}
		if errors.Is(handoffErr, errClaudeRouteUnjudged) {
			return retry(message.delivery)
		}
		return message.delivery
	}
	// Durable broker work may cross the deadline. Recheck at the final
	// pre-write boundary so an expired message can never reach the provider.
	if !envelope.Deadline.After(h.now()) {
		if process {
			_ = processPoster.finish(content, claudeProviderPostOutcome{})
		}
		message.delivery, _ = agentdelivery.Reduce(message.delivery, agentdelivery.Event{
			Kind: agentdelivery.EventExpire, MessageRef: envelope.MessageRef, Reason: "ttl-after-durable-handoff",
		})
		return message.delivery
	}
	handoffRef := newCoordinationRef("push")
	message.delivery, _ = agentdelivery.Reduce(message.delivery, agentdelivery.Event{
		Kind: agentdelivery.EventBeginHandoff, MessageRef: envelope.MessageRef, WaiterRef: handoffRef,
	})
	post := poster.Post
	if process {
		post = processPoster.postReserved
	}
	outcome, postErr := post(content, fence)
	refused(outcome)
	if postErr != nil || !outcome.FullFrameWritten {
		reason := outcome.Reason
		if outcome.WroteAny || outcome.FullFrameWritten {
			reason = "provider-handoff-outcome-unknown"
			if outcome.Reason == "provider-write-partial" && !outcome.FullFrameWritten {
				reason = outcome.Reason
			}
		} else if !knownClaudeProviderFailureReason(reason) {
			reason = "provider-prewrite-refused"
		}
		message.delivery, _ = agentdelivery.Reduce(message.delivery, agentdelivery.Event{
			Kind: agentdelivery.EventFail, MessageRef: envelope.MessageRef, WaiterRef: handoffRef,
			Reason: reason, OutcomeKnown: !outcome.WroteAny && !outcome.FullFrameWritten,
		})
		return message.delivery
	}
	var reasons []string
	if joined {
		reasons = []string{claudeNativePeerJoinedReason}
	}
	// The frame is written. A store too busy to record that changes nothing of
	// it: the sender records the answer, and a later status asks this helper.
	if err := broker.MarkDelivered(*envelope.BrokerEnvelope, h.now(), reasons...); err != nil && !errors.Is(err, messagestore.ErrBusy) {
		message.delivery, _ = agentdelivery.Reduce(message.delivery, agentdelivery.Event{
			Kind: agentdelivery.EventFail, MessageRef: envelope.MessageRef, WaiterRef: handoffRef,
			Reason: "broker-delivery-persist-failed",
		})
		return message.delivery
	}
	message.delivery, _ = agentdelivery.Reduce(message.delivery, agentdelivery.Event{
		Kind: agentdelivery.EventDeliver, MessageRef: envelope.MessageRef, WaiterRef: handoffRef,
		FullFrameWritten: true, HelperReceipt: true,
	})
	if joined {
		message.delivery.Reason = claudeNativePeerJoinedReason
	}
	return message.delivery
}
