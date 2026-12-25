package codexappserver

import "encoding/json"

// Notification is one server-initiated app-server message. Method is the
// bounded protocol discriminator. Params must be decoded by the capability
// consumer and must never be copied to diagnostics or durable state verbatim.
//
// A nonzero ReplyMark is not a server message. It stands for the success reply
// of the request sent with that mark, at the reply's wire position among the
// server's messages, with the reply's result as Params. Only a caller that sends
// a marked request receives one.
type Notification struct {
	Method       string
	Params       json.RawMessage
	RequestID    string
	RawRequestID json.RawMessage
	// ReplyMark is this process's own bookkeeping. A server request is
	// serialized whole into its control token, so it stays out of the JSON.
	ReplyMark uint64 `json:"-"`
}
