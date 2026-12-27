package diagnostics

import (
	"fmt"
	"time"
)

// agentSleepEvent records that the owner of a headless Claude Agent put its
// idle provider to sleep, woke it, or failed to leave a waiting claim behind.
// It names the Agent and Pane and never message or conversation text.
const agentSleepEvent = "agent.sleep"

var agentSleepResults = map[string]string{"sleep.asleep": "success", "sleep.woken": "success", "sleep.failed": "error", agentSleepHandoverCode: "error"}

// agentSleepHandoverCode marks a step that failed while an owner took over the
// provider a waiting claim woke. Its disposition names the step.
const agentSleepHandoverCode = "sleep.handover-failed"

var agentSleepHandoverSteps = stringSet("deliver", "clear-inflight", "synchronization", "settle-input", "hold-late", "release-lock", "observe", "record-snapshot", "read-registry", "session-snapshot", "target-route", "address-held", "held-release", "close-claim")

// agentSleepForced marks a sleep whose provider only a kill ended.
const agentSleepForced = "forced-stop"

// RecordAgentSleep records one outcome: asleep, forced (asleep, after the
// provider had to be killed), woken or failed.
func (r *LifecycleRecorder) RecordAgentSleep(outcome, agentUID, paneUID string) {
	if r == nil {
		return
	}
	disposition := ""
	if outcome == "forced" {
		outcome, disposition = "asleep", agentSleepForced
	}
	r.recordAgentSleepEvent("sleep."+outcome, disposition, agentUID, paneUID)
}

// RecordAgentSleepHandover records the step of a woken provider's takeover
// that failed. It carries no error text.
func (r *LifecycleRecorder) RecordAgentSleepHandover(step, agentUID, paneUID string) {
	if r == nil {
		return
	}
	r.recordAgentSleepEvent(agentSleepHandoverCode, step, agentUID, paneUID)
}

func (r *LifecycleRecorder) recordAgentSleepEvent(code, disposition, agentUID, paneUID string) {
	event := Event{At: r.now().UTC().Format(time.RFC3339Nano), Level: "info", Component: "agent", Event: agentSleepEvent, Result: agentSleepResults[code], RunID: r.runID, Version: r.version, MuxBackend: r.muxBackend, Code: code, Disposition: disposition, AgentUID: agentUID, PaneUID: paneUID}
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
	if event.Code == "sleep.asleep" && event.Disposition == agentSleepForced {
		expected.Disposition = agentSleepForced
	}
	if event.Code == agentSleepHandoverCode {
		if _, ok := agentSleepHandoverSteps[event.Disposition]; !ok {
			return fmt.Errorf("invalid agent sleep handover step")
		}
		expected.Disposition = event.Disposition
	}
	if event != expected {
		return fmt.Errorf("invalid agent sleep shape")
	}
	return nil
}
