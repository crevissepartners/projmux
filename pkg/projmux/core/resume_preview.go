package core

// AgentResumePreview is what a resume of one process Agent would decide from the
// stored records and kernel identities, without any effect. It is the value
// `agent resume --dry-run -o json` prints and ResumeAgentRequest.DryRun returns.
type AgentResumePreview struct {
	AgentUID string `json:"agentUID"`
	// Resumable reports that the stored records admit this resume. It does not
	// check the provider binary, workspace, profile or instructions, so a real
	// resume can still refuse for those.
	Resumable bool `json:"resumable"`
	// Code is the existing resume refusal token, and Reason the refusal text.
	// Both are empty when Resumable.
	Code   string `json:"code,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Binding is the generation recorded on the Agent's process Pane. It is zero
	// when no single process Pane records one.
	Binding ProcessBinding `json:"binding"`
	// ConversationID is the recorded Claude session or Codex thread.
	ConversationID string `json:"conversationID,omitempty"`
	// HostLost reports an admitted resume of an Agent whose recorded host and
	// provider are both absent.
	HostLost bool `json:"hostLost"`
	// PromptRequired reports that this resume needs a first user prompt.
	PromptRequired bool `json:"promptRequired"`
}

// PreviewResumeRequest asks for the resume preview of several process Agents.
type PreviewResumeRequest struct {
	// Refs follow ResumeAgentRequest.Ref, one Agent each.
	Refs     []string
	// HostLost applies to every Ref, as ResumeAgentRequest.HostLost does.
	HostLost ResumeHostLostPolicy
}
