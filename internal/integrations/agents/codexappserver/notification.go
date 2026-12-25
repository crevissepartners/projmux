package codexappserver

import "encoding/json"

// Notification is one server-initiated app-server message. Method is the
// bounded protocol discriminator. Params must be decoded by the capability
// consumer and must never be copied to diagnostics or durable state verbatim.
type Notification struct {
	Method       string
	Params       json.RawMessage
	RequestID    string
	RawRequestID json.RawMessage
	// Reply is this process's own bookkeeping, not part of the message: the
	// success reply of a marked request that reached the wire before this
	// message and after the one before it. A server request is serialized whole
	// into its control token, so it stays out of the JSON.
	Reply *MarkedReply `json:"-"`
}

// MarkedReply is the success reply of a request sent with a reply mark. It takes
// no place of its own in the notification backlog: the next message carries it,
// and a later marked reply arriving before that message replaces it.
type MarkedReply struct {
	Mark   uint64
	Result json.RawMessage
}
