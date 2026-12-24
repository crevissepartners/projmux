package diagnostics

import (
	"fmt"
	"strings"
	"time"
)

// agentGoalEvent records that a headless Codex Agent's goal was left as it was
// when projmux meant to register or pause it. It never carries the objective.
const agentGoalEvent = "agent.goal"

var agentGoalCodes = stringSet(
	"goal.register.too-long", "goal.register.refused", "goal.register.no-reply", "goal.register.no-time",
	"goal.pause.refused", "goal.pause.no-reply", "goal.pause.no-time",
)

// RecordAgentGoal appends one best-effort record. An operation and cause
// outside the closed set, or a UID that is not strictly shaped, is dropped.
func (r *LifecycleRecorder) RecordAgentGoal(operation, cause, agentUID, paneUID string) {
	if r == nil {
		return
	}
	event := Event{At: r.now().UTC().Format(time.RFC3339Nano), Level: "info", Component: "agent", Event: agentGoalEvent, Result: "error", RunID: r.runID, Version: r.version, MuxBackend: r.muxBackend,
		Code: strings.Join([]string{"goal", operation, cause}, "."), AgentUID: agentUID, PaneUID: paneUID}
	if validateAgentGoalEvent(event) != nil {
		return
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	r.append(event)
}

func validateAgentGoalEvent(event Event) error {
	if _, ok := agentGoalCodes[event.Code]; !ok || !validTeardownUID(event.AgentUID, "agent-") || !validTeardownUID(event.PaneUID, "pane-") {
		return fmt.Errorf("invalid agent goal identity or code")
	}
	// Comparing the complete shape keeps new fields from leaking into this family.
	expected := Event{At: event.At, Level: "info", Component: "agent", Event: agentGoalEvent, Result: "error", RunID: event.RunID, Version: event.Version, MuxBackend: event.MuxBackend, Code: event.Code, AgentUID: event.AgentUID, PaneUID: event.PaneUID}
	if event != expected {
		return fmt.Errorf("invalid agent goal shape")
	}
	return nil
}
