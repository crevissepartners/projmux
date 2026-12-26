package diagnostics

import (
	"fmt"
	"time"
)

// agentSleepEvent records that the owner of a headless Claude Agent put its
// idle provider to sleep, woke it, or failed to leave a waiting claim behind.
// It names the Agent and Pane and never message or conversation text.
const agentSleepEvent = "agent.sleep"

var agentSleepResults = map[string]string{"sleep.asleep": "success", "sleep.woken": "success", "sleep.failed": "error"}

// RecordAgentSleep records one outcome: asleep, woken or failed.
func (r *LifecycleRecorder) RecordAgentSleep(outcome, agentUID, paneUID string) {
	if r == nil {
		return
	}
	code := "sleep." + outcome
	event := Event{At: r.now().UTC().Format(time.RFC3339Nano), Level: "info", Component: "agent", Event: agentSleepEvent, Result: agentSleepResults[code], RunID: r.runID, Version: r.version, MuxBackend: r.muxBackend, Code: code, AgentUID: agentUID, PaneUID: paneUID}
	if validateAgentSleepEvent(event) != nil {
		return
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	r.append(event)
}

func validateAgentSleepEvent(event Event) error {
	result, ok := agentSleepResults[event.Code]
	if !ok || !validTeardownUID(event.AgentUID, "agent-") || !validTeardownUID(event.PaneUID, "pane-") {
		return fmt.Errorf("invalid agent sleep identity or code")
	}
	// Comparing the complete shape keeps new fields from leaking into this family.
	expected := Event{At: event.At, Level: "info", Component: "agent", Event: agentSleepEvent, Result: result, RunID: event.RunID, Version: event.Version, MuxBackend: event.MuxBackend, Code: event.Code, AgentUID: event.AgentUID, PaneUID: event.PaneUID}
	if event != expected {
		return fmt.Errorf("invalid agent sleep shape")
	}
	return nil
}
