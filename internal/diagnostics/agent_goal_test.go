package diagnostics

import (
	"path/filepath"
	"testing"
)

func TestRecordAgentGoalKeepsClosedShape(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), LogFileName))
	recorder := NewLifecycleRecorder(store, "run-fixture", "test", MuxBackend())
	recorder.RecordAgentGoal("register", "refused", "agent-fixture", "pane-fixture")
	recorder.RecordAgentGoal("pause", "too-long", "agent-fixture", "pane-fixture")
	recorder.RecordAgentGoal("register", "ship the fix", "agent-fixture", "pane-fixture")
	recorder.RecordAgentGoal("register", "refused", "not-a-uid", "pane-fixture")
	events, err := store.Read()
	if err != nil || len(events) != 1 {
		t.Fatalf("events: %+v %v", events, err)
	}
	got := events[0]
	if got.Event != "agent.goal" || got.Code != "goal.register.refused" || got.AgentUID != "agent-fixture" || got.PaneUID != "pane-fixture" || got.Result != "error" || got.Message != "" {
		t.Fatalf("event: %+v", got)
	}
}
