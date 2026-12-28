package diagnostics

import (
	"fmt"
	"strings"
	"time"
)

const (
	questionsSyncEvent = "agent.questions.sync"
	approvalsSyncEvent = "agent.approvals.sync"
	controlsSyncEvent  = "agent.controls.sync"
)

// RecordQuestionsSync records why an owner starts to synchronize saved
// questions again, and that it caught up. The owner supplies a closed
// classification; raw errors never enter the log.
func (r *LifecycleRecorder) RecordQuestionsSync(agentUID, kind string, recovered bool) {
	r.recordSavedSync(questionsSyncEvent, agentUID, kind, recovered)
}

// RecordApprovalsSync records that an owner starts to read its saved approval
// file again because it cannot be read, and that it caught up.
func (r *LifecycleRecorder) RecordApprovalsSync(agentUID string, recovered bool) {
	r.recordSavedSync(approvalsSyncEvent, agentUID, "unreadable", recovered)
}

// RecordControlsSync records why an owner tries a synchronization again whose
// failure proved nothing about its run, and that it caught up. The owner
// supplies a closed classification; raw errors never enter the log.
func (r *LifecycleRecorder) RecordControlsSync(agentUID, kind string, recovered bool) {
	r.recordSavedSync(controlsSyncEvent, agentUID, kind, recovered)
}

func (r *LifecycleRecorder) recordSavedSync(name, agentUID, kind string, recovered bool) {
	if r == nil {
		return
	}
	event := Event{At: r.now().UTC().Format(time.RFC3339Nano), Level: "error", Component: "agent", Event: name, Result: "error", RunID: r.runID, Version: r.version, MuxBackend: r.muxBackend, AgentUID: agentUID, Code: savedSyncCode(name, kind)}
	if recovered {
		event.Level, event.Result, event.Code = "info", "success", savedSyncCode(name, "recovered")
	}
	if validateSavedSyncEvent(event) != nil {
		return
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	r.append(event)
}

// savedSyncCode is the event name without its component, then kind.
func savedSyncCode(name, kind string) string {
	return strings.TrimPrefix(name, "agent.") + "." + kind
}

func validateSavedSyncEvent(event Event) error {
	switch {
	case event.Event != controlsSyncEvent && event.Code == savedSyncCode(event.Event, "unreadable"),
		event.Event == questionsSyncEvent && event.Code == savedSyncCode(event.Event, "close"),
		event.Event == controlsSyncEvent && (event.Code == savedSyncCode(event.Event, "lock-timeout") ||
			event.Code == savedSyncCode(event.Event, "io") || event.Code == savedSyncCode(event.Event, "unverified")):
		if event.Level != "error" || event.Result != "error" {
			return fmt.Errorf("invalid saved sync failure")
		}
	case event.Code == savedSyncCode(event.Event, "recovered"):
		if event.Level != "info" || event.Result != "success" {
			return fmt.Errorf("invalid saved sync recovery")
		}
	default:
		return fmt.Errorf("invalid saved sync classification")
	}
	if !validTeardownUID(event.AgentUID, "agent-") {
		return fmt.Errorf("invalid saved sync identity")
	}
	expected := Event{At: event.At, Level: event.Level, Component: "agent", Event: event.Event, Result: event.Result, RunID: event.RunID, Version: event.Version, MuxBackend: event.MuxBackend, AgentUID: event.AgentUID, Code: event.Code}
	if event != expected {
		return fmt.Errorf("invalid saved sync shape")
	}
	return nil
}
