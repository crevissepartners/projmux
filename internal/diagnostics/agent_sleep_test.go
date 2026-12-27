package diagnostics

import (
	"path/filepath"
	"testing"
)

func TestRecordAgentSleepHandoverNamesOnlyAKnownStep(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), LogFileName))
	r := NewLifecycleRecorder(store, "run-sleep", "test", "tmux")
	r.RecordAgentSleepHandover("target-route", "agent-fixture", "pane-fixture")
	r.RecordAgentSleepHandover("lease-peer-mismatch: secret text", "agent-fixture", "pane-fixture")
	r.RecordAgentSleepHandover("", "agent-fixture", "pane-fixture")
	events, err := store.Read()
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %+v, %v", events, err)
	}
	if got := events[0]; got.Event != "agent.sleep" || got.Code != "sleep.handover-failed" || got.Result != "error" || got.Disposition != "target-route" || got.Message != "" {
		t.Fatalf("event = %+v", got)
	}
	r.RecordAgentSleepHandover("address-held", "agent-fixture", "pane-fixture")
	if events, err = store.Read(); err != nil || len(events) != 2 || events[1].Disposition != "address-held" {
		t.Fatalf("events = %+v, %v", events, err)
	}
}

func TestRecordAgentSleepKeepsOnlyIdentityAndOutcome(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), LogFileName))
	r := NewLifecycleRecorder(store, "run-sleep", "test", "tmux")
	r.RecordAgentSleep("asleep", "agent-fixture", "pane-fixture")
	r.RecordAgentSleep("woken", "agent-fixture", "pane-fixture")
	r.RecordAgentSleep("failed", "agent-fixture", "pane-fixture")
	r.RecordAgentSleep("other", "agent-fixture", "pane-fixture")
	r.RecordAgentSleep("asleep", "not an agent", "pane-fixture")
	r.RecordAgentSleep("forced", "agent-fixture", "pane-fixture")
	events, err := store.Read()
	if err != nil || len(events) != 4 || events[3].Code != "sleep.asleep" || events[3].Disposition != "forced-stop" {
		t.Fatalf("events = %+v, %v", events, err)
	}
	for i, want := range []string{"sleep.asleep success", "sleep.woken success", "sleep.failed error"} {
		if events[i].Disposition != "" {
			t.Fatalf("event %d marked = %+v", i, events[i])
		}
		got := events[i]
		if got.Event != "agent.sleep" || got.Code+" "+got.Result != want || got.AgentUID != "agent-fixture" || got.Message != "" {
			t.Fatalf("event %d = %+v", i, got)
		}
	}
}
