package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func damageQuestionFile(t *testing.T, store *agentquestion.Store) (restore func()) {
	t.Helper()
	return damageSavedFile(t, store.Path())
}

// damageSavedFile replaces a saved question or approval file with bytes no
// reader accepts and returns the function that puts the saved bytes back.
func damageSavedFile(t *testing.T, path string) (restore func()) {
	t.Helper()
	saved, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	missing := err != nil
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("malformed"), 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if raw, err := os.ReadFile(path); err != nil || string(raw) != "malformed" {
			t.Fatalf("the owner wrote over a file it could not read: %q %v", raw, err)
		}
		if missing {
			err = os.Remove(path)
		} else {
			// Rename, so the running owner never reads half of the saved bytes.
			whole := path + ".restored"
			if err = os.WriteFile(whole, saved, 0o600); err == nil {
				err = os.Rename(whole, path)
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

// endedQuestionFixture leaves a control tracking a question the provider no
// longer waits for, with its record still waiting.
func endedQuestionFixture(t *testing.T) (f *processClaudeFixture, id string) {
	t.Helper()
	f = newProcessClaudeFixture(t, nil)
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
	authority := processhost.Authority{Binding: f.binding, Connection: snap.Connection, Session: snap.Session}
	if err = f.handle.Respond(ctx, authority, snap.Pending[0], processhost.Response{Answers: map[string]string{"Color?": "blue"}}); err != nil {
		t.Fatal(err)
	}
	f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 0 && s.Turn == "" })
	return f, q[0].ID
}

func requireQuestionClosed(t *testing.T, f *processClaudeFixture, id string) {
	t.Helper()
	if err := f.control.syncControls(context.Background()); err != nil {
		t.Fatal(err)
	}
	if record, found, err := f.control.questions.Get(id); err != nil || !found || record.State != agentquestion.StateClosed || len(f.control.records) != 0 {
		t.Fatalf("ended question %+v %v %v", record, found, err)
	}
}

// A question that ends while its record cannot be closed stays tracked and is
// closed once it can be, so its record does not stay waiting.
func TestProcessControlClosesEndedQuestionAfterFailure(t *testing.T) {
	ctx := context.Background()
	t.Run("damaged-file", func(t *testing.T) {
		f, id := endedQuestionFixture(t)
		restore := damageQuestionFile(t, f.control.questions)
		if err := f.control.syncControls(ctx); !savedQuestionsUnreadable(err) {
			t.Fatalf("damaged close: %v", err)
		}
		// A list in between does not forget it either.
		if _, err := f.control.exactQuestions(ctx, processQuestionRequest{Binding: f.binding}); !savedQuestionsUnreadable(err) {
			t.Fatalf("damaged list: %v", err)
		}
		restore()
		requireQuestionClosed(t, f, id)
	})
	t.Run("busy-lock", func(t *testing.T) {
		f, id := endedQuestionFixture(t)
		lock, err := os.OpenFile(f.control.questions.Path()+".flock", os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
			t.Fatal(err)
		}
		err = f.control.syncControls(ctx)
		if !savedQuestionsRetryable(err) || !errors.Is(err, agentquestion.ErrBusy) || len(f.control.records) != 1 {
			t.Fatalf("busy close: %v tracked=%d", err, len(f.control.records))
		}
		if err = lock.Close(); err != nil {
			t.Fatal(err)
		}
		requireQuestionClosed(t, f, id)
	})
	t.Run("refused-write", func(t *testing.T) {
		f, id := endedQuestionFixture(t)
		allow := refuseQuestionLock(t, f.control.questions)
		// It stays tracked, but no reader sees it and no answer reaches it.
		views, err := f.control.exactQuestions(ctx, processQuestionRequest{Binding: f.binding})
		if err != nil || len(views) != 0 || len(f.control.records) != 1 {
			t.Fatalf("list with a refused write: %+v %v tracked=%d", views, err, len(f.control.records))
		}
		_, err = f.control.exactQuestions(ctx, processQuestionRequest{Binding: f.binding, QuestionID: id, Selections: map[int]agentquestion.Selection{0: {Labels: []string{"red"}}}})
		if !errors.Is(err, processhost.ErrStale) {
			t.Fatalf("answer to an ended question: %v", err)
		}
		if err := f.control.syncControls(ctx); !errors.Is(err, os.ErrPermission) || !savedQuestionsRetryable(err) || savedQuestionsUnreadable(err) || len(f.control.records) != 1 {
			t.Fatalf("refused close: %v tracked=%d", err, len(f.control.records))
		}
		allow()
		requireQuestionClosed(t, f, id)
	})
}

// The Codex control hides an ended question it could not close as well.
func TestCodexControlHidesEndedQuestionItCouldNotClose(t *testing.T) {
	f := newProcessCodexFixture(t, nil)
	ctx := context.Background()
	b := f.endpoint.binding
	state := filepath.Dir(filepath.Dir(f.path))
	f.control.questions = agentquestion.NewStore(state)
	processQuestionCallbacks.Store(b, processQuestionCallback(f.control.exactQuestions))
	t.Cleanup(func() { processQuestionCallbacks.Delete(b) })
	client, err := projmux.NewClient(projmux.Options{StateDir: state, ConfigDir: filepath.Join(f.root, "config"), HomeDir: f.root})
	if err != nil {
		t.Fatal(err)
	}
	result := processAgentCreateResult{Binding: b, Provider: aiModeCodex, Handle: f.endpoint.handle, codexEndpoint: f.endpoint, registryPath: f.path}
	// listed is the public list's saved view of the one question.
	listed := func(snap processhost.Snapshot) core.QuestionView {
		t.Helper()
		if err := result.recordProcessSnapshot(snap); err != nil {
			t.Fatal(err)
		}
		list, err := client.ListQuestions(ctx, "uid:"+b.Agent)
		if err != nil || len(list.Questions) != 1 {
			t.Fatalf("public list %+v %v", list, err)
		}
		return list.Questions[0]
	}
	f.turn(t, "first", "controls")
	snap := f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 2 })
	if err := f.control.syncControls(ctx); err != nil {
		t.Fatal(err)
	}
	if v := listed(snap); !v.CanAnswer {
		t.Fatalf("a pending question cannot be answered: %+v", v)
	}
	views, err := f.control.exactQuestions(ctx, processQuestionRequest{Binding: b})
	if err != nil || len(views) != 1 {
		t.Fatalf("pending question %+v %v", views, err)
	}
	selections := map[int]agentquestion.Selection{0: {Labels: []string{"blue"}}}
	for _, request := range snap.Pending {
		if request.Kind == "question" {
			if err = f.endpoint.handle.RespondQuestion(ctx, f.endpoint.authority(), request, selections); err != nil {
				t.Fatal(err)
			}
		}
	}
	snap = f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 1 })
	allow := refuseQuestionLock(t, f.control.questions)
	id := views[0].QuestionID
	views, err = f.control.exactQuestions(ctx, processQuestionRequest{Binding: b})
	if _, tracked := f.control.records[id]; err != nil || len(views) != 0 || !tracked {
		t.Fatalf("list with a refused write: %+v %v tracked=%t", views, err, tracked)
	}
	if v := listed(snap); v.CanAnswer {
		t.Fatalf("the public list offers an ended question: %+v", v)
	}
	if _, err = f.control.exactQuestions(ctx, processQuestionRequest{Binding: b, QuestionID: id, Selections: selections}); !errors.Is(err, processhost.ErrStale) {
		t.Fatalf("answer to an ended question: %v", err)
	}
	allow()
	if err = f.control.syncControls(ctx); err != nil {
		t.Fatal(err)
	}
	if record, found, err := f.control.questions.Get(id); err != nil || !found || record.State != agentquestion.StateClosed {
		t.Fatalf("ended question %+v %v %v", record, found, err)
	}
}

// An owner that cannot write the end of a question keeps its provider, says why
// once, and closes the record once it can.
func TestProcessOwnedWaitKeepsProviderWhenQuestionCannotClose(t *testing.T) {
	// closes checks the owner around a refused close of the one record of store.
	closes := func(t *testing.T, result *processAgentCreateResult, store *agentquestion.Store, sync func(context.Context) error, end func()) {
		t.Helper()
		b := result.Binding
		q, err := store.List(b.Agent)
		if err != nil || len(q) != 1 || q[0].State != agentquestion.StateWaiting {
			t.Fatalf("questions %+v %v", q, err)
		}
		allow := refuseQuestionLock(t, store)
		syncs := newOwnedWaitSyncs()
		runOwnedWaitForTest(t, result, func(processhost.Snapshot) error { return sync(context.Background()) }, sync, syncs)
		end()
		journal := diagnostics.NewStore(filepath.Join(filepath.Dir(filepath.Dir(result.registryPath)), diagnostics.LogDirName, diagnostics.LogFileName))
		until := func(codes ...string) {
			t.Helper()
			deadline := time.Now().Add(10 * time.Second)
			for {
				events, err := journal.Read()
				var got []string
				for _, event := range events {
					if event.Event == "agent.questions.sync" {
						got = append(got, event.Code)
					}
				}
				if slices.Equal(got, codes) {
					return
				}
				if time.Now().After(deadline) {
					t.Fatalf("journal %v %v, want %v", got, err, codes)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		until("questions.sync.close")
		syncs.more(t, 2, "a question that cannot be closed")
		if s, err := result.Handle.Observe(b); err != nil || s.State != "ready" || s.Exit != nil {
			t.Fatalf("the refused close changed the provider: %+v %v", s, err)
		}
		until("questions.sync.close")
		allow()
		until("questions.sync.close", "questions.sync.recovered")
		syncs.idle(t, result.Handle, b)
		// The stored state, not Get's: Get reads an elapsed deadline as expired.
		if raw, err := os.ReadFile(store.Path()); err != nil || strings.Contains(string(raw), `"state":"waiting"`) {
			t.Fatalf("ended question %s %v", raw, err)
		}
	}
	t.Run(aiModeClaude, func(t *testing.T) {
		f, _ := endedQuestionFixture(t)
		result := &processAgentCreateResult{Binding: f.binding, Handle: f.handle, Provider: aiModeClaude, registryPath: f.path}
		closes(t, result, f.control.questions, f.control.syncControls, func() {})
	})
	t.Run("codex-async", func(t *testing.T) {
		f := newAsyncProcessFixture(t, nativeAppAsyncFrames[:2], true)
		b := f.endpoint.binding
		f.control.questionWindow = 2 * time.Second
		f.turn(t, "first", "fixture")
		f.wait(t, func(s processhost.Snapshot) bool { return len(s.AsyncQuestions) == 1 && s.Turn == "" })
		if err := f.control.syncControls(context.Background()); err != nil {
			t.Fatal(err)
		}
		result := &processAgentCreateResult{Binding: b, Handle: f.endpoint.handle, Provider: aiModeCodex, codexEndpoint: f.endpoint, registryPath: f.path}
		closes(t, result, f.control.questions.AsyncStore(), f.control.syncControls, func() {
			f.wait(t, func(s processhost.Snapshot) bool { return len(s.AsyncQuestions) == 1 && s.AsyncQuestions[0].Closed })
		})
	})
}

// refuseQuestionLock makes every write of store fail before it reads the file.
func refuseQuestionLock(t *testing.T, store *agentquestion.Store) (allow func()) {
	t.Helper()
	return refuseSavedLock(t, store.Path())
}

// refuseSavedLock makes every write of the saved file fail before it is read.
func refuseSavedLock(t *testing.T, saved string) (allow func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores file modes")
	}
	path := saved + ".flock"
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// The first failure alone decides whether the file was unreadable: neither a
// file repaired since nor a file damaged beside a refused lock changes it.
func TestUnreadableSavedFollowsTheFailedRead(t *testing.T) {
	store := agentquestion.NewStore(t.TempDir())
	now := time.Now().UTC()
	create := func(id string) error {
		_, err := store.Create(agentquestion.Record{ID: id, AgentUID: "agent", Questions: json.RawMessage(`[{"question":"Color?","options":[{"label":"blue"}]}]`), CreatedAt: now, Deadline: now.Add(time.Hour)})
		return err
	}
	if err := create("question-0000000000000001"); err != nil {
		t.Fatal(err)
	}
	restore := damageQuestionFile(t, store)
	err := create("question-0000000000000002")
	restore()
	if err = unreadableSaved(err); !savedQuestionsUnreadable(err) || !errors.Is(err, agentquestion.ErrMalformedStore) {
		t.Errorf("a read that failed before the repair: %v", err)
	}
	refuseQuestionLock(t, store)
	damageQuestionFile(t, store)
	if err = unreadableSaved(create("question-0000000000000002")); savedQuestionsUnreadable(err) || !errors.Is(err, os.ErrPermission) {
		t.Errorf("a refused lock beside a damaged file: %v", err)
	}
}
