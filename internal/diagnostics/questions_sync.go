package diagnostics

import (
	"fmt"
	"time"
)

const questionsSyncEvent = "agent.questions.sync"

// RecordQuestionsSync records why an owner starts to synchronize saved
// questions again, and that it caught up. The owner supplies a closed
// classification; raw errors never enter the log.
func (r *LifecycleRecorder) RecordQuestionsSync(agentUID, kind string, recovered bool) {
	if r == nil {
		return
	}
	event := Event{At: r.now().UTC().Format(time.RFC3339Nano), Level: "error", Component: "agent", Event: questionsSyncEvent, Result: "error", RunID: r.runID, Version: r.version, MuxBackend: r.muxBackend, AgentUID: agentUID, Code: "questions.sync." + kind}
	if recovered {
		event.Level, event.Result, event.Code = "info", "success", "questions.sync.recovered"
	}
	if validateQuestionsSyncEvent(event) != nil {
		return
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	r.append(event)
}

func validateQuestionsSyncEvent(event Event) error {
	switch event.Code {
	case "questions.sync.unreadable", "questions.sync.close":
		if event.Level != "error" || event.Result != "error" {
			return fmt.Errorf("invalid questions sync failure")
		}
	case "questions.sync.recovered":
		if event.Level != "info" || event.Result != "success" {
			return fmt.Errorf("invalid questions sync recovery")
		}
	default:
		return fmt.Errorf("invalid questions sync classification")
	}
	if !validTeardownUID(event.AgentUID, "agent-") {
		return fmt.Errorf("invalid questions sync identity")
	}
	expected := Event{At: event.At, Level: event.Level, Component: "agent", Event: questionsSyncEvent, Result: event.Result, RunID: event.RunID, Version: event.Version, MuxBackend: event.MuxBackend, AgentUID: event.AgentUID, Code: event.Code}
	if event != expected {
		return fmt.Errorf("invalid questions sync shape")
	}
	return nil
}
