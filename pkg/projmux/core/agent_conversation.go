package core

import "encoding/json"

// AgentConversation is one past conversation of an Antigravity Agent and matches
// agent sessions read JSON. Updates are ACP session/update objects, oldest
// first: the shape of a provider-event payload of ReadAgentProcessEvents.
type AgentConversation struct {
	AgentUID  string            `json:"agentUID"`
	AgentName string            `json:"agentName"`
	Provider  string            `json:"provider"`
	SessionID string            `json:"sessionId"`
	Updates   []json.RawMessage `json:"updates"`
	// Omitted counts older updates left out to bound the result.
	Omitted int `json:"omitted"`
}
