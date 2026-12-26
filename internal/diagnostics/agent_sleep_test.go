package diagnostics

import (
	"path/filepath"
	"testing"
)

func TestRecordAgentSleepKeepsOnlyIdentityAndOutcome(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), LogFileName))
	r := NewLifecycleRecorder(store, "run-sleep", "test", "tmux")
	r.RecordAgentSleep("asleep", "agent-fixture", "pane-fixture")
	r.RecordAgentSleep("woken", "agent-fixture", "pane-fixture")
	r.RecordAgentSleep("failed", "agent-fixture", "pane-fixture")
	r.RecordAgentSleep("other", "agent-fixture", "pane-fixture")
	r.RecordAgentSleep("asleep", "not an agent", "pane-fixture")
	events, err := store.Read()
	if err != nil || len(events) != 3 {
		t.Fatalf("events = %+v, %v", events, err)
	}
	for i, want := range []string{"sleep.asleep success", "sleep.woken success", "sleep.failed error"} {
		got := events[i]
		if got.Event != "agent.sleep" || got.Code+" "+got.Result != want || got.AgentUID != "agent-fixture" || got.Message != "" {
			t.Fatalf("event %d = %+v", i, got)
		}
	}
}
