package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// damageQuestionFile replaces a saved question file with bytes no reader
// accepts and returns the function that puts the saved bytes back.
func damageQuestionFile(t *testing.T, store *agentquestion.Store) (restore func()) {
	t.Helper()
	saved, err := os.ReadFile(store.Path())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	missing := err != nil
	if err = os.MkdirAll(filepath.Dir(store.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(store.Path(), []byte("malformed"), 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if raw, err := os.ReadFile(store.Path()); err != nil || string(raw) != "malformed" {
			t.Fatalf("the owner wrote over a file it could not read: %q %v", raw, err)
		}
		if missing {
			err = os.Remove(store.Path())
		} else {
			// Rename, so the running owner never reads half of the saved bytes.
			whole := store.Path() + ".restored"
			if err = os.WriteFile(whole, saved, 0o600); err == nil {
				err = os.Rename(whole, store.Path())
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// more returns once the owner has synchronized n further times, so it has read
// whatever the file holds now.
func (s *ownedWaitSyncs) more(t *testing.T, n int, description string) {
	t.Helper()
	seen, from := 0, s.count()
	s.until(t, from, description, func(processhost.Snapshot) bool { seen++; return seen > n })
}

// An owner that cannot read a saved question file keeps its provider: the
// question stays pending and undecided, other controls are still consumed, and
// the stored answer reaches the provider once the file reads again.
func TestProcessOwnedWaitKeepsProviderWithDamagedQuestionFile(t *testing.T) {
	t.Run(aiModeClaude, func(t *testing.T) {
		f := newProcessClaudeFixture(t, nil)
		result := &processAgentCreateResult{Binding: f.binding, Handle: f.handle, Provider: aiModeClaude, registryPath: f.path}
		syncs := newOwnedWaitSyncs()
		runOwnedWaitForTest(t, result, func(processhost.Snapshot) error { return f.control.syncControls(context.Background()) }, f.control.syncControls, syncs)
		f.turn(t, "first", "question")
		syncs.until(t, 0, "the pending question", func(s processhost.Snapshot) bool { return len(s.Pending) == 1 })
		q, err := f.control.questions.List(f.binding.Agent)
		if err != nil || len(q) != 1 {
			t.Fatalf("questions %v %v", q, err)
		}
		restore := damageQuestionFile(t, f.control.questions)
		syncs.more(t, 3, "a damaged question file")
		if s, err := f.handle.Observe(f.binding); err != nil || s.State != "ready" || s.Exit != nil || len(s.Pending) != 1 {
			t.Fatalf("the damaged file changed the provider: %+v %v", s, err)
		}
		restore()
		mark := syncs.count()
		if _, err = f.control.questions.Answer(q[0].ID, f.binding.Agent, map[string]string{"Color?": "blue"}); err != nil {
			t.Fatal(err)
		}
		syncs.until(t, mark, "the answered turn end", func(s processhost.Snapshot) bool { return s.Turn == "" && len(s.Pending) == 0 })
	})
	t.Run(aiModeCodex, func(t *testing.T) {
		f := newProcessCodexFixture(t, nil)
		b := f.endpoint.binding
		result := &processAgentCreateResult{Binding: b, Handle: f.endpoint.handle, Provider: aiModeCodex, codexEndpoint: f.endpoint, registryPath: f.path}
		syncs := newOwnedWaitSyncs()
		// The file is already damaged when the question arrives.
		restore := damageQuestionFile(t, f.control.questions)
		runOwnedWaitForTest(t, result, func(processhost.Snapshot) error { return f.control.syncControls(context.Background()) }, f.control.syncControls, syncs)
		f.turn(t, "first", "controls")
		syncs.until(t, 0, "both pending controls", func(s processhost.Snapshot) bool { return len(s.Pending) == 2 })
		a, err := f.control.approvals.List(b.Agent)
		if err != nil || len(a) != 1 {
			t.Fatalf("approvals %v %v", a, err)
		}
		mark := syncs.count()
		if _, err = f.control.approvals.Answer(a[0].ID, b.Agent, false, "fixture"); err != nil {
			t.Fatal(err)
		}
		syncs.until(t, mark, "the answered approval", func(s processhost.Snapshot) bool { return len(s.Pending) == 1 && s.Pending[0].Kind == "question" })
		syncs.more(t, 3, "a damaged question file")
		restore()
		syncs.more(t, 2, "the restored question file")
		q, err := f.control.questions.List(b.Agent)
		if err != nil || len(q) != 1 || q[0].State != agentquestion.StateWaiting {
			t.Fatalf("questions %v %v", q, err)
		}
		mark = syncs.count()
		if _, err = f.control.questions.Answer(q[0].ID, b.Agent, map[string]string{"q": `["blue"]`}); err != nil {
			t.Fatal(err)
		}
		syncs.until(t, mark, "the answered turn end", func(s processhost.Snapshot) bool { return s.Turn == "" && len(s.Pending) == 0 })
	})
	// An async question is no pending control, so only the owner's retry reads
	// the file again.
	t.Run("codex-async", func(t *testing.T) {
		f := newAsyncProcessFixture(t, nativeAppAsyncFrames[:2], true)
		b := f.endpoint.binding
		result := &processAgentCreateResult{Binding: b, Handle: f.endpoint.handle, Provider: aiModeCodex, codexEndpoint: f.endpoint, registryPath: f.path}
		syncs := newOwnedWaitSyncs()
		store := f.control.questions.AsyncStore()
		restore := damageQuestionFile(t, store)
		runOwnedWaitForTest(t, result, func(processhost.Snapshot) error { return f.control.syncControls(context.Background()) }, f.control.syncControls, syncs)
		f.turn(t, "first", "fixture")
		syncs.until(t, 0, "the async question", func(s processhost.Snapshot) bool { return len(s.AsyncQuestions) == 1 && s.Turn == "" })
		syncs.more(t, 1, "a damaged async question file")
		if s, err := f.endpoint.handle.Observe(b); err != nil || s.State != "ready" || s.Exit != nil {
			t.Fatalf("the damaged file changed the provider: %+v %v", s, err)
		}
		restore()
		deadline := time.Now().Add(10 * time.Second)
		for {
			records, err := store.List(b.Agent)
			if err == nil && len(records) == 1 && records[0].State == agentquestion.StateWaiting {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the restored file never received the question: %v %v", records, err)
			}
			time.Sleep(10 * time.Millisecond)
		}
		syncs.idle(t, result.Handle, b)
	})
}

// A question that ends while its file cannot be read is closed once it can be,
// so its record does not stay waiting.
func TestProcessControlClosesEndedQuestionAfterDamage(t *testing.T) {
	f := newProcessClaudeFixture(t, nil)
	ctx := context.Background()
	f.turn(t, "first", "question")
	snap := f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 1 })
	if err := f.control.syncControls(ctx); err != nil {
		t.Fatal(err)
	}
	q, err := f.control.questions.List(f.binding.Agent)
	if err != nil || len(q) != 1 {
		t.Fatalf("questions %v %v", q, err)
	}
	restore := damageQuestionFile(t, f.control.questions)
	authority := processhost.Authority{Binding: f.binding, Connection: snap.Connection, Session: snap.Session}
	if err = f.handle.Respond(ctx, authority, snap.Pending[0], processhost.Response{Answers: map[string]string{"Color?": "blue"}}); err != nil {
		t.Fatal(err)
	}
	f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 0 && s.Turn == "" })
	if err = f.control.syncControls(ctx); !savedQuestionsUnreadable(err) {
		t.Fatalf("damaged close: %v", err)
	}
	// A list in between does not forget it either.
	if _, err = f.control.exactQuestions(ctx, processQuestionRequest{Binding: f.binding}); !savedQuestionsUnreadable(err) {
		t.Fatalf("damaged list: %v", err)
	}
	restore()
	if err = f.control.syncControls(ctx); err != nil {
		t.Fatal(err)
	}
	if record, found, err := f.control.questions.Get(q[0].ID); err != nil || !found || record.State != agentquestion.StateClosed || len(f.control.records) != 0 {
		t.Fatalf("ended question %+v %v %v", record, found, err)
	}
}

// Only a file that cannot be read is an UnreadableSavedError: a refused write
// to a readable file stays the failure it was.
func TestUnreadableSavedKeepsWriteFailures(t *testing.T) {
	store := agentquestion.NewStore(t.TempDir())
	now := time.Now().UTC()
	if _, err := store.Create(agentquestion.Record{ID: "question-0000000000000001", AgentUID: "agent", Questions: json.RawMessage(`[{"question":"Color?","options":[{"label":"blue"}]}]`), CreatedAt: now, Deadline: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for _, failure := range []error{agentquestion.ErrCapacity, agentquestion.ErrBusy, os.ErrPermission} {
		if err := unreadableSaved(store, "question-0000000000000001", failure); err != failure {
			t.Errorf("write failure %v became %v", failure, err)
		}
	}
	damageQuestionFile(t, store)
	if err := unreadableSaved(store, "question-0000000000000001", os.ErrPermission); !savedQuestionsUnreadable(err) || !errors.Is(err, os.ErrPermission) {
		t.Errorf("unreadable file reported as %v", err)
	}
}
