package projmux

import (
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// SameConversation reports whether a and b, such as an Agent's
// status.sessionRef read at two times, point at the same conversation, by the
// rule the CLI applies. ObservedAt does not take part, and neither do a Codex
// ref's HasStartedTurn, Lifecycle and HandoverResume. Two nil refs are the
// same, one nil ref is not. It reads nothing and grants no authority.
func SameConversation(a, b *core.AgentSessionRef) bool {
	return internalSessionRef(a).SameConversation(internalSessionRef(b))
}

// internalSessionRef copies the fields the comparison reads, as they are. A
// JSON round trip would rewrite invalid UTF-8 and so could change the answer.
func internalSessionRef(ref *core.AgentSessionRef) *metadata.AgentSessionRef {
	if ref == nil {
		return nil
	}
	out := &metadata.AgentSessionRef{Provider: ref.Provider}
	if ref.Claude != nil {
		claude := metadata.ClaudeSessionRef(*ref.Claude)
		out.Claude = &claude
	}
	if ref.Codex != nil {
		out.Codex = &metadata.CodexSessionRef{ThreadID: ref.Codex.ThreadID, SessionID: ref.Codex.SessionID}
		if ref.Codex.Endpoint != nil {
			endpoint := metadata.CodexEndpointRef(*ref.Codex.Endpoint)
			out.Codex.Endpoint = &endpoint
		}
	}
	if ref.Antigravity != nil {
		antigravity := metadata.AntigravitySessionRef(*ref.Antigravity)
		out.Antigravity = &antigravity
	}
	if ref.Grok != nil {
		grok := metadata.GrokSessionRef(*ref.Grok)
		out.Grok = &grok
	}
	return out
}
