package diagnostics

import (
	"path/filepath"
	"testing"
)

func TestRecordAgentSubagentRefusalKeepsClosedShape(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), LogFileName))
	recorder := NewLifecycleRecorder(store, "run-fixture", "test", MuxBackend())
	recorder.RecordAgentSubagentRefusal("command", "agent-fixture", "pane-fixture")
	recorder.RecordAgentSubagentRefusal("rm -rf /", "agent-fixture", "pane-fixture")
	recorder.RecordAgentSubagentRefusal("command", "not-a-uid", "pane-fixture")
	events, err := store.Read()
	if err != nil || len(events) != 1 {
		t.Fatalf("events: %+v %v", events, err)
	}
	got := events[0]
	if got.Event != "agent.subagent" || got.Code != "subagent.refused.command" || got.AgentUID != "agent-fixture" || got.PaneUID != "pane-fixture" || got.Result != "success" || got.Message != "" {
		t.Fatalf("event: %+v", got)
	}
}
