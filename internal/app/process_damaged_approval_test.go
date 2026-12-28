package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// An owner that cannot read the saved approval file keeps its provider: the
// approval stays pending and undecided, other controls are still consumed, and
// the stored answer reaches the provider once the file reads again.
func TestProcessOwnedWaitKeepsProviderWithDamagedApprovalFile(t *testing.T) {
	t.Run(aiModeClaude, func(t *testing.T) {
		f := newProcessClaudeFixture(t, nil)
		result := &processAgentCreateResult{Binding: f.binding, Handle: f.handle, Provider: aiModeClaude, registryPath: f.path}
		syncs := newOwnedWaitSyncs()
		runOwnedWaitForTest(t, result, func(processhost.Snapshot) error { return f.control.syncControls(context.Background()) }, f.control.syncControls, syncs)
		f.turn(t, "first", "permission")
		syncs.until(t, 0, "the pending approval", func(s processhost.Snapshot) bool { return len(s.Pending) == 1 })
		a, err := f.control.approvals.List(f.binding.Agent)
		if err != nil || len(a) != 1 {
			t.Fatalf("approvals %v %v", a, err)
		}
		restore := damageSavedFile(t, f.control.approvals.Path())
		syncs.more(t, 3, "a damaged approval file")
		if s, err := f.handle.Observe(f.binding); err != nil || s.State != "ready" || s.Exit != nil || len(s.Pending) != 1 {
			t.Fatalf("the damaged file changed the provider: %+v %v", s, err)
		}
		restore()
		mark := syncs.count()
		if _, err = f.control.approvals.Answer(a[0].ID, f.binding.Agent, true, "fixture"); err != nil {
			t.Fatal(err)
		}
		syncs.until(t, mark, "the answered turn end", func(s processhost.Snapshot) bool { return s.Turn == "" && len(s.Pending) == 0 })
	})
	t.Run(aiModeCodex, func(t *testing.T) {
		f := newProcessCodexFixture(t, nil)
		b := f.endpoint.binding
		result := &processAgentCreateResult{Binding: b, Handle: f.endpoint.handle, Provider: aiModeCodex, codexEndpoint: f.endpoint, registryPath: f.path}
		syncs := newOwnedWaitSyncs()
		// The file is already damaged when the approval arrives.
		restore := damageSavedFile(t, f.control.approvals.Path())
		runOwnedWaitForTest(t, result, func(processhost.Snapshot) error { return f.control.syncControls(context.Background()) }, f.control.syncControls, syncs)
		f.turn(t, "first", "controls")
		syncs.until(t, 0, "both pending controls", func(s processhost.Snapshot) bool { return len(s.Pending) == 2 })
		syncs.more(t, 1, "a damaged approval file")
		q, err := f.control.questions.List(b.Agent)
		if err != nil || len(q) != 1 {
			t.Fatalf("questions %v %v", q, err)
		}
		mark := syncs.count()
		if _, err = f.control.questions.Answer(q[0].ID, b.Agent, map[string]string{"q": `["blue"]`}); err != nil {
			t.Fatal(err)
		}
		syncs.until(t, mark, "the answered question", func(s processhost.Snapshot) bool { return len(s.Pending) == 1 && s.Pending[0].Kind != "question" })
		syncs.more(t, 3, "a damaged approval file")
		if s, err := f.endpoint.handle.Observe(b); err != nil || s.State != "ready" || s.Exit != nil || len(s.Pending) != 1 {
			t.Fatalf("the damaged file changed the provider: %+v %v", s, err)
		}
		restore()
		syncs.more(t, 2, "the restored approval file")
		a, err := f.control.approvals.List(b.Agent)
		if err != nil || len(a) != 1 || a[0].State != agentapproval.StateWaiting {
			t.Fatalf("approvals %v %v", a, err)
		}
		mark = syncs.count()
		if _, err = f.control.approvals.Answer(a[0].ID, b.Agent, false, "fixture"); err != nil {
			t.Fatal(err)
		}
		syncs.until(t, mark, "the answered turn end", func(s processhost.Snapshot) bool { return s.Turn == "" && len(s.Pending) == 0 })
	})
}

// pendingApprovalFixture leaves a control tracking the one approval its
// provider waits for.
func pendingApprovalFixture(t *testing.T) (f *processClaudeFixture, snap processhost.Snapshot, id string) {
	t.Helper()
	f = newProcessClaudeFixture(t, nil)
	f.turn(t, "first", "permission")
	snap = f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 1 })
	if err := f.control.syncControls(context.Background()); err != nil {
		t.Fatal(err)
	}
	a, err := f.control.approvals.List(f.binding.Agent)
	if err != nil || len(a) != 1 {
		t.Fatalf("approvals %v %v", a, err)
	}
	return f, snap, a[0].ID
}

// endApproval ends the pending approval without its record.
func endApproval(t *testing.T, f *processClaudeFixture, snap processhost.Snapshot) {
	t.Helper()
	authority := processhost.Authority{Binding: f.binding, Connection: snap.Connection, Session: snap.Session}
	if err := f.handle.Respond(context.Background(), authority, snap.Pending[0], processhost.Response{Allow: true}); err != nil {
		t.Fatal(err)
	}
	f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 0 && s.Turn == "" })
}

// An approval that ends while its file cannot be read is closed once it can be,
// so its record does not stay waiting.
func TestProcessControlClosesEndedApprovalAfterDamagedFile(t *testing.T) {
	ctx := context.Background()
	t.Run(aiModeClaude, func(t *testing.T) {
		f, snap, id := pendingApprovalFixture(t)
		endApproval(t, f, snap)
		restore := damageSavedFile(t, f.control.approvals.Path())
		if err := f.control.syncControls(ctx); !savedApprovalsUnreadable(err) || savedQuestionsRetryable(err) || len(f.control.records) != 1 {
			t.Fatalf("damaged close: %v tracked=%d", err, len(f.control.records))
		}
		restore()
		if err := f.control.syncControls(ctx); err != nil || len(f.control.records) != 0 {
			t.Fatalf("restored close: %v tracked=%d", err, len(f.control.records))
		}
		if record, found, err := f.control.approvals.Get(id); err != nil || !found || record.State != agentapproval.StateClosed {
			t.Fatalf("ended approval %+v %v %v", record, found, err)
		}
	})
	t.Run(aiModeCodex, func(t *testing.T) {
		f := newProcessCodexFixture(t, nil)
		f.turn(t, "first", "controls")
		snap := f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 2 })
		if err := f.control.syncControls(ctx); err != nil {
			t.Fatal(err)
		}
		a, err := f.control.approvals.List(f.endpoint.binding.Agent)
		if err != nil || len(a) != 1 {
			t.Fatalf("approvals %v %v", a, err)
		}
		for _, r := range snap.Pending {
			if r.Kind != "question" {
				if err = f.endpoint.handle.Expire(f.endpoint.authority(), r); err != nil {
					t.Fatal(err)
				}
			}
		}
		f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 1 })
		restore := damageSavedFile(t, f.control.approvals.Path())
		if err = f.control.syncControls(ctx); !savedApprovalsUnreadable(err) || savedQuestionsRetryable(err) || len(f.control.records) != 2 {
			t.Fatalf("damaged close: %v tracked=%d", err, len(f.control.records))
		}
		restore()
		if err = f.control.syncControls(ctx); err != nil || len(f.control.records) != 1 {
			t.Fatalf("restored close: %v tracked=%d", err, len(f.control.records))
		}
		if record, found, err := f.control.approvals.Get(a[0].ID); err != nil || !found || record.State != agentapproval.StateClosed {
			t.Fatalf("ended approval %+v %v %v", record, found, err)
		}
	})
}

// A new approval a readable file refuses stays pending and proves nothing about
// the run, also beside a damaged file; it is saved once it can be. An ended one
// that cannot be closed for another reason is dropped.
func TestProcessControlRetriesRefusedApprovals(t *testing.T) {
	ctx := context.Background()
	refused := func(t *testing.T, sync func(context.Context) error, approvals *agentapproval.Store, agent string) {
		t.Helper()
		if _, err := approvals.Close("permission-0000000000000000", "fixture"); !errors.Is(err, agentapproval.ErrNotFound) {
			t.Fatal(err) // This makes the lock file.
		}
		allow := refuseSavedLock(t, approvals.Path())
		if err := sync(ctx); !errors.Is(err, os.ErrPermission) || !errors.Is(err, processhost.ErrNotJudged) || processRunEnded(err) {
			t.Fatalf("refused create: %v", err)
		}
		restore := damageSavedFile(t, approvals.Path())
		if err := sync(ctx); !errors.Is(err, os.ErrPermission) || !errors.Is(err, processhost.ErrNotJudged) || processRunEnded(err) {
			t.Fatalf("refused create beside a damaged file: %v", err)
		}
		restore()
		allow()
		if err := sync(ctx); err != nil {
			t.Fatalf("allowed create: %v", err)
		}
		if a, err := approvals.List(agent); err != nil || len(a) != 1 || a[0].State != agentapproval.StateWaiting {
			t.Fatalf("approvals %+v %v", a, err)
		}
	}
	t.Run("create-"+aiModeClaude, func(t *testing.T) {
		f := newProcessClaudeFixture(t, nil)
		f.turn(t, "first", "permission")
		f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 1 })
		refused(t, f.control.syncControls, f.control.approvals, f.binding.Agent)
	})
	t.Run("create-"+aiModeCodex, func(t *testing.T) {
		f := newProcessCodexFixture(t, nil)
		f.turn(t, "first", "controls")
		f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 2 })
		refused(t, f.control.syncControls, f.control.approvals, f.endpoint.binding.Agent)
	})
	t.Run("close", func(t *testing.T) {
		f, snap, _ := pendingApprovalFixture(t)
		endApproval(t, f, snap)
		refuseSavedLock(t, f.control.approvals.Path())
		if err := f.control.syncControls(ctx); err != nil || len(f.control.records) != 0 {
			t.Fatalf("refused close: %v tracked=%d", err, len(f.control.records))
		}
	})
}

// The owner journals an unreadable approval file and an unreadable question file
// apart: each once when it starts to retry and once when it caught up.
func TestProcessOwnedWaitJournalsUnreadableApprovals(t *testing.T) {
	f := newProcessCodexFixture(t, nil)
	b := f.endpoint.binding
	result := &processAgentCreateResult{Binding: b, Handle: f.endpoint.handle, Provider: aiModeCodex, codexEndpoint: f.endpoint, registryPath: f.path}
	restoreApprovals := damageSavedFile(t, f.control.approvals.Path())
	restoreQuestions := damageQuestionFile(t, f.control.questions)
	syncs := newOwnedWaitSyncs()
	runOwnedWaitForTest(t, result, func(processhost.Snapshot) error { return f.control.syncControls(context.Background()) }, f.control.syncControls, syncs)
	journal := diagnostics.NewStore(filepath.Join(filepath.Dir(filepath.Dir(f.path)), diagnostics.LogDirName, diagnostics.LogFileName))
	until := func(event string, codes ...string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			events, err := journal.Read()
			var got []string
			for _, e := range events {
				if e.Event == event {
					got = append(got, e.Code)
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
	f.turn(t, "first", "controls")
	until("agent.approvals.sync", "approvals.sync.unreadable")
	until("agent.questions.sync", "questions.sync.unreadable")
	restoreQuestions()
	until("agent.questions.sync", "questions.sync.unreadable", "questions.sync.recovered")
	syncs.more(t, 2, "a damaged approval file")
	until("agent.approvals.sync", "approvals.sync.unreadable")
	restoreApprovals()
	until("agent.approvals.sync", "approvals.sync.unreadable", "approvals.sync.recovered")
	until("agent.questions.sync", "questions.sync.unreadable", "questions.sync.recovered")
}
