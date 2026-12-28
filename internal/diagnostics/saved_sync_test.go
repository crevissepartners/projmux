package diagnostics

import (
	"path/filepath"
	"testing"
)

func TestQuestionsSyncClosedVocabularyAndShape(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "operations.jsonl"))
	recorder := NewLifecycleRecorder(store, "op-fixture", "test", MuxBackend())
	for _, kind := range []string{"unreadable", "close"} {
		recorder.RecordQuestionsSync("agent-fixture", kind, false)
	}
	recorder.RecordQuestionsSync("agent-fixture", "", true)
	recorder.RecordQuestionsSync("agent-fixture", "private prompt", false)
	events, err := store.Read()
	if err != nil || len(events) != 3 {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	for name, mutate := range map[string]func(*Event){
		"raw content":    func(e *Event) { e.Message = "private prompt" },
		"unknown error":  func(e *Event) { e.Code = "questions.sync.secret" },
		"invalid uid":    func(e *Event) { e.AgentUID = "/private/path" },
		"foreign field":  func(e *Event) { e.Generation = "gen-fixture" },
		"invalid result": func(e *Event) { e.Result = "success" },
	} {
		t.Run(name, func(t *testing.T) {
			event := events[0]
			mutate(&event)
			if err := store.Append(event); err == nil {
				t.Fatal("unsafe shape accepted")
			}
		})
	}
}

func TestApprovalsSyncClosedVocabularyAndShape(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "operations.jsonl"))
	recorder := NewLifecycleRecorder(store, "op-fixture", "test", MuxBackend())
	recorder.RecordApprovalsSync("agent-fixture", false)
	recorder.RecordApprovalsSync("agent-fixture", true)
	recorder.RecordApprovalsSync("/private/path", false)
	events, err := store.Read()
	if err != nil || len(events) != 2 || events[0].Code != "approvals.sync.unreadable" || events[1].Code != "approvals.sync.recovered" {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	for name, mutate := range map[string]func(*Event){
		"raw content":    func(e *Event) { e.Message = "private command" },
		"unknown error":  func(e *Event) { e.Code = "approvals.sync.close" },
		"question code":  func(e *Event) { e.Code = "questions.sync.unreadable" },
		"invalid result": func(e *Event) { e.Result = "success" },
	} {
		t.Run(name, func(t *testing.T) {
			event := events[0]
			mutate(&event)
			if err := store.Append(event); err == nil {
				t.Fatal("unsafe shape accepted")
			}
		})
	}
}
