package diagnostics

import (
	"fmt"
	"time"
)

// A spawned thread of a Codex Agent asks its client for permission the way the
// conversation itself does, and projmux refuses it without asking the user.
// This records that it happened and the kind of request, never its content.

const agentSubagentEvent = "agent.subagent"

var agentSubagentCodes = stringSet(
	"subagent.refused.command", "subagent.refused.file-change", "subagent.refused.permissions",
	"subagent.refused.elicitation", "subagent.refused.other",
)

// RecordAgentSubagentRefusal appends one best-effort record. A kind outside the
// closed set, or a UID that is not strictly shaped, is dropped.
func (r *LifecycleRecorder) RecordAgentSubagentRefusal(kind, agentUID, paneUID string) {
	if r == nil {
		return
	}
	event := Event{At: r.now().UTC().Format(time.RFC3339Nano), Level: "info", Component: "agent", Event: agentSubagentEvent, Result: "success", RunID: r.runID, Version: r.version, MuxBackend: r.muxBackend,
		Code: "subagent.refused." + kind, AgentUID: agentUID, PaneUID: paneUID}
	if validateAgentSubagentEvent(event) != nil {
		return
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	r.append(event)
}

func validateAgentSubagentEvent(event Event) error {
	if _, ok := agentSubagentCodes[event.Code]; !ok || !validTeardownUID(event.AgentUID, "agent-") || !validTeardownUID(event.PaneUID, "pane-") {
		return fmt.Errorf("invalid agent subagent identity or code")
	}
	// Comparing the complete shape keeps new fields from leaking into this family.
	expected := Event{At: event.At, Level: "info", Component: "agent", Event: agentSubagentEvent, Result: "success", RunID: event.RunID, Version: event.Version, MuxBackend: event.MuxBackend, Code: event.Code, AgentUID: event.AgentUID, PaneUID: event.PaneUID}
	if event != expected {
		return fmt.Errorf("invalid agent subagent shape")
	}
	return nil
}
