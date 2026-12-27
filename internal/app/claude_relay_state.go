package app

import (
	"strings"
	"time"

	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
)

// claudeRelayState is what one endpoint worker leaves to the next: how each
// message ended and which replies are reserved, until each expires. It holds no
// message content, since the durable store keeps the originals. The process
// between two workers passes it on unread.
type claudeRelayState struct {
	Messages map[string]claudeRelayMessage `json:",omitempty"`
	Replies  map[string]claudeRelayReply   `json:",omitempty"`
}

type claudeRelayMessage struct {
	Delivery agentdelivery.Delivery
	claudeRelayReply
}

type claudeRelayReply struct {
	Deadline time.Time
	Reserved bool   `json:",omitempty"`
	ReplyRef string `json:",omitempty"`
}

// A mark names the outcome that becomes unknown if its worker ends now.
const (
	claudeRelaySubmitMark = "submit:"
	claudeRelayReplyMark  = "reply:"
)

func (r claudeReplyReservation) relayed(deadline time.Time) claudeRelayReply {
	return claudeRelayReply{Deadline: deadline, Reserved: r.replyReserved, ReplyRef: r.replyRef}
}

// restore takes over from an earlier worker. unknown holds the marks a worker
// ended on: that message was perhaps written, or that reply perhaps committed,
// so neither is ever tried again.
func (h *claudeCoordinationHub) restore(state claudeRelayState, unknown []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	h.storeReplies = make(map[string]*claudeReplyReservation)
	carry := func(ref string, value claudeRelayMessage) {
		h.messages[ref] = &claudeCoordinationMessage{carried: true, delivery: value.Delivery,
			envelope:               claudeCoordinationEnvelope{MessageRef: ref, Deadline: value.Deadline},
			claudeReplyReservation: claudeReplyReservation{replyReserved: value.Reserved, replyRef: value.ReplyRef}}
	}
	for ref, value := range state.Messages {
		if value.Deadline.After(now) {
			carry(ref, value)
		}
	}
	for ref, value := range state.Replies {
		if value.Deadline.After(now) {
			h.storeReplies[ref] = &claudeReplyReservation{replyReserved: value.Reserved, replyRef: value.ReplyRef, deadline: value.Deadline}
		}
	}
	// The mark carries no deadline, so it lasts as long as any message can.
	deadline := now.Add(coremessage.MaxTTL)
	for _, mark := range unknown {
		if ref, ok := strings.CutPrefix(mark, claudeRelaySubmitMark); ok {
			carry(ref, claudeRelayMessage{Delivery: agentdelivery.Delivery{MessageRef: ref, State: agentdelivery.StateFailed,
				WaiterRef: newCoordinationRef("push"), Reason: "delivery-outcome-unknown", Ambiguous: true},
				claudeRelayReply: claudeRelayReply{Deadline: deadline}})
		} else if ref, ok := strings.CutPrefix(mark, claudeRelayReplyMark); ok {
			if message := h.messages[ref]; message != nil {
				message.replyReserved = true
			} else {
				h.storeReplies[ref] = &claudeReplyReservation{replyReserved: true, deadline: deadline}
			}
		}
	}
}

// saveLocked is the state the next worker restores. h.mu is held.
func (h *claudeCoordinationHub) saveLocked() claudeRelayState {
	now := h.now()
	state := claudeRelayState{Messages: make(map[string]claudeRelayMessage), Replies: make(map[string]claudeRelayReply)}
	for ref, message := range h.messages {
		if message.envelope.Deadline.After(now) {
			state.Messages[ref] = claudeRelayMessage{Delivery: message.delivery, claudeRelayReply: message.relayed(message.envelope.Deadline)}
		}
	}
	for ref, reservation := range h.storeReplies {
		if (reservation.replyReserved || reservation.replyRef != "") && reservation.deadline.After(now) {
			state.Replies[ref] = reservation.relayed(reservation.deadline)
		}
	}
	return state
}
