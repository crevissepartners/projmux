package core

import (
	"encoding/json"
	"time"
)

// AgentProcessBinding names one provider process generation of a process
// Agent: the host instance, the Pane and the generation. A Binding built from
// a GraphProcessKey is only a request, never authority: ReadAgentProcess and
// ReadAgentProcessEvents compare it again with the live Host and Generation,
// and a read never follows a newer generation.
type AgentProcessBinding struct {
	Host       string `json:"host"`
	Pane       string `json:"pane"`
	Generation string `json:"generation"`
}

// IsZero reports an unset Binding, which asks for the current one.
func (b AgentProcessBinding) IsZero() bool { return b == AgentProcessBinding{} }

// AgentProcessRequest selects one exact process Agent ("uid:<agent>"). A zero
// Binding reads the current generation once and returns its Binding; pass that
// Binding to later reads.
type AgentProcessRequest struct {
	Agent   string
	Binding AgentProcessBinding

	// OwnerSocket is the owner socket identity a caller observed before
	// (AgentProcessSnapshot.OwnerSocket). A zero Inode skips the check;
	// otherwise a current socket whose Device or Inode differs is refused as
	// a replaced owner socket (Refusal.Reason).
	OwnerSocket AgentProcessSocket
}

// AgentProcessSocket is the kernel identity of an owner's control socket. It
// tells a replaced socket from the one a caller saw before and is not a
// credential.
type AgentProcessSocket struct {
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
}

// AgentProcessEventsRequest reads the events after the sequence After. Wait
// is how long a long poll waits for a new event when none follows After: zero
// reads once, and any value is capped at the owner read deadline (5s), the
// budget the call's owner reads share.
type AgentProcessEventsRequest struct {
	Agent   string
	Binding AgentProcessBinding
	After   uint64
	Wait    time.Duration
}

// AgentProcessExit is the provider's actual Wait evidence.
type AgentProcessExit struct {
	Code   int    `json:"code"`
	Signal string `json:"signal,omitempty"`
}

// AgentProcessCompaction is a context compaction a provider is running.
// StartedAt is when the owner observed its start, in UTC.
type AgentProcessCompaction struct {
	StartedAt time.Time `json:"startedAt"`
}

// AgentProcessSnapshot is one observation of a process Agent's generation.
// Running reports a provider turn in progress and Pending the number of open
// control requests; read their display IDs with ListQuestions and
// ListApprovals. Attention is the Registry interaction projection the CLI
// shows, empty when the Agent has none. Sequence is the last event sequence
// of the snapshot an event batch carries; ReadAgentProcess leaves it zero.
// Protocol and Actions are the control protocol version and the supported
// actions the owner advertised, empty in a final Snapshot. Running is the
// owner's Turn value, so a turn can be interrupted when Protocol >= 1,
// Running and Actions contains "interrupt". OwnerSocket is the identity of the
// owner socket this ReadAgentProcess read, nil in a final Snapshot and in an
// event batch's Snapshot.
// Compaction is set while the provider compacts its context and nil otherwise,
// including in a final Snapshot and from an owner that predates the field.
// Exit is set only from actual Wait evidence. Provider session and connection
// identifiers, request content and control credentials never appear here;
// read session IDs with ListAgentSessions.
type AgentProcessSnapshot struct {
	Binding     AgentProcessBinding `json:"binding"`
	Provider    string              `json:"provider"`
	State       string              `json:"state"`
	Running     bool                `json:"running,omitempty"`
	Protocol    int                 `json:"protocol,omitempty"`
	Actions     []string            `json:"actions,omitempty"`
	Pending     int                 `json:"pending,omitempty"`
	Attention   string              `json:"attention,omitempty"`
	OwnerMode   string              `json:"ownerMode,omitempty"`
	Host        ProcessIdentity     `json:"host"`
	Child       ProcessIdentity     `json:"child"`
	OwnerSocket *AgentProcessSocket `json:"ownerSocket,omitempty"`
	Sequence    uint64              `json:"sequence,omitempty"`
	Exit        *AgentProcessExit   `json:"exit,omitempty"`

	Compaction *AgentProcessCompaction `json:"compaction,omitempty"`
}

// AgentProcessEvent is one provider event. Payload is JSON with the same value
// as the provider's own frame. The owner's answer frame re-encodes it, which
// compacts whitespace and may escape HTML characters such as < > &, so compare
// it as a JSON value, never byte for byte. An event without a provider frame
// (stream-gap, exit and the like) has no Payload. A Claude frame over the host's
// line limit is not kept: its Payload holds only the frame's small identifying
// fields and a "projmux_dropped" object. It never carries projmux
// control requests. For Antigravity and Grok, a provider-event carries params.update
// from ACP session/update; turn-result carries the prompt result or a
// code-only error. Exit is set on a provider exit event.
type AgentProcessEvent struct {
	Sequence uint64            `json:"sequence"`
	Kind     string            `json:"kind"`
	Payload  json.RawMessage   `json:"payload,omitempty"`
	Exit     *AgentProcessExit `json:"exit,omitempty"`
}

// AgentProcessEventBatch is one bounded read. Events are ascending and follow
// the request's After; Next is the last returned sequence and the next read's
// After. Gap reports that the host dropped events after After (its
// "stream-gap" event is in Events); resynchronize from Snapshot. More reports
// that the answer frame left events for the next read; it is not a Gap.
// Omitted lists the returned events whose Payload did not fit one answer frame
// and was removed; their identity and Exit are kept. Terminal reports a
// generation that ended with its final Snapshot.
type AgentProcessEventBatch struct {
	Binding  AgentProcessBinding  `json:"binding"`
	Events   []AgentProcessEvent  `json:"events,omitempty"`
	Snapshot AgentProcessSnapshot `json:"snapshot"`
	Next     uint64               `json:"next"`
	Gap      bool                 `json:"gap,omitempty"`
	More     bool                 `json:"more,omitempty"`
	Terminal bool                 `json:"terminal,omitempty"`
	Omitted  []uint64             `json:"omitted,omitempty"`
}
