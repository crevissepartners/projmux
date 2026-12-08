package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	registry "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const storedQuestionContractPrompts = `[{"id":"q","question":"Pick a color","options":[{"label":"blue"}]}]`

func readCoordinationContractFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeQuestionContractRegistry(t *testing.T, state string, reg metadata.Registry) {
	t.Helper()
	path := registry.PathFor(state)
	raw, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func newQuestionContractClient(t *testing.T, root string, d projmux.QuestionDispatcher) (*projmux.Client, string) {
	t.Helper()
	state := filepath.Join(root, "state")
	c, err := projmux.NewClient(projmux.Options{HomeDir: root, StateDir: state, ConfigDir: filepath.Join(root, "config"), QuestionDispatcher: d})
	if err != nil {
		t.Fatal(err)
	}
	return c, state
}

func TestStoredCLIAsyncResultsStayWithTheirQuestion(t *testing.T) {
	ctx := context.Background()
	reg, _ := sdkResourceFixture(t)
	uid := reg.Agents[0].Metadata.UID
	ref := "uid:" + uid
	d := &questionDispatchStub{listErr: errors.New("stored reads must not consult a host")}
	c, state := newQuestionContractClient(t, t.TempDir(), d)
	writeQuestionContractRegistry(t, state, reg)

	now := time.Now().UTC()
	current := now
	st := agentquestion.NewStore(state).WithClock(func() time.Time { return now }).CLIAsyncStore()
	type fixture struct {
		state   core.QuestionState
		reason  string
		unknown bool
	}
	cases := []fixture{
		{state: core.QuestionWaiting},
		{state: core.QuestionAnswered},
		{state: core.QuestionExpired, reason: "expired"},
		{state: core.QuestionClosed, reason: "declined"},
		{state: core.QuestionAnswered, unknown: true},
	}
	records := make([]agentquestion.CLIAsyncRecord, 0, len(cases))
	keys := map[string]bool{}
	for i, tc := range cases {
		// Give each terminal row a different result deadline so borrowing
		// just that field from another question also fails the readback.
		resolveAt := current.Add(time.Duration(i) * time.Second)
		now = resolveAt
		if tc.state == core.QuestionExpired {
			now = resolveAt.Add(-2 * time.Hour)
		}
		r, err := st.Create(uid, json.RawMessage(storedQuestionContractPrompts), time.Hour)
		now = resolveAt
		if err != nil {
			t.Fatal(err)
		}
		if tc.state != core.QuestionWaiting {
			var answers map[string]string
			if tc.state == core.QuestionAnswered {
				answers = map[string]string{"Pick a color": "blue"}
			}
			reason := tc.reason
			if reason == "expired" {
				reason = ""
			}
			r, err = st.Resolve(r.ID, uid, answers, reason)
			if err != nil || len(r.Parts) != 1 {
				t.Fatalf("resolve %s = %+v, %v", tc.state, r, err)
			}
			key := r.Parts[0].MessageRef
			if key == r.ID || key != r.PartRef(0, 0) || keys[key] {
				t.Fatalf("unexpected or reused message key %q for %s", key, r.ID)
			}
			keys[key] = true
			if tc.unknown {
				if err := st.MutateResult(r.ID, func(v *agentquestion.CLIAsyncRecord) error {
					v.Outcome, v.Parts[0].State = "unknown", "unknown"
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				var found bool
				r, found, err = st.Get(r.ID)
				if err != nil || !found || len(r.Parts) != 1 || r.Parts[0].MessageRef != key || r.Parts[0].State != "unknown" {
					t.Fatalf("unknown result lost its message key: %+v, found=%t err=%v", r, found, err)
				}
			}
		}
		records = append(records, r)
	}
	before := readCoordinationContractFile(t, st.Path())
	list, err := c.ReadStoredQuestions(ctx, ref)
	if err != nil || len(list.Questions) != len(records) || list.AgentUID != uid {
		t.Fatalf("stored list = %+v, %v", list, err)
	}
	rows := make(map[string]core.QuestionView)
	for _, row := range list.Questions {
		rows[row.ID] = row
	}
	for i, r := range records {
		tc := cases[i]
		view := rows[r.ID]
		waiting := tc.state == core.QuestionWaiting
		outcome := "pending"
		switch {
		case waiting:
			outcome = ""
		case tc.unknown:
			outcome = "unknown"
		}
		if view.ID != r.ID || view.State != tc.state || view.Delivery != "async-message" ||
			view.CanAnswer != waiting || view.CanDecline != waiting ||
			view.Outcome != outcome || view.OutcomeUnknown != tc.unknown ||
			view.ResultReason != tc.reason || !view.ResultDeadline.Equal(r.ResultDeadline) ||
			!reflect.DeepEqual(view.Answers, r.Answers) {
			t.Fatalf("question %s (%+v) = %+v", r.ID, tc, view)
		}
		one, err := c.ReadStoredQuestion(ctx, ref, r.ID)
		if err != nil || !reflect.DeepEqual(one, view) {
			t.Fatalf("question %s alone = %+v, %v; want %+v", r.ID, one, err, view)
		}
	}
	// The result's private message key is not a public question key.
	for key := range keys {
		_, err := c.ReadStoredQuestion(ctx, ref, key)
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != projmux.CodeQuestionNotFound {
			t.Fatalf("message key %s resolved as a question: %v", key, err)
		}
	}
	if d.calls != 0 || string(before) != string(readCoordinationContractFile(t, st.Path())) {
		t.Fatal("stored reads consulted the host or changed the question store")
	}
}

func TestStoredQuestionHistoryNeedsNoPaneOrLiveSource(t *testing.T) {
	ctx := context.Background()
	reg, _ := sdkResourceFixture(t)
	a := &reg.Agents[0]
	ref := "uid:" + a.Metadata.UID
	d := &questionDispatchStub{listErr: errors.New("no host for this fixture")}
	c, state := newQuestionContractClient(t, t.TempDir(), d)
	st := agentquestion.NewStore(state)
	deadline := time.Now().Add(time.Hour)
	held, err := st.Create(agentquestion.Record{ID: "question-00000000000000b2", AgentUID: a.Metadata.UID, Provider: "codex", Questions: json.RawMessage(storedQuestionContractPrompts), Deadline: deadline})
	if err != nil {
		t.Fatal(err)
	}
	async, err := st.AsyncStore().Create(agentquestion.Record{ID: "question-00000000000000a1", AgentUID: a.Metadata.UID, Provider: "codex", Delivery: "async", RequestID: "item-paneless", Questions: json.RawMessage(storedQuestionContractPrompts), Deadline: deadline})
	if err != nil {
		t.Fatal(err)
	}

	for _, pane := range []string{"", "pane-missing"} {
		a.Status.PaneRef = pane
		writeQuestionContractRegistry(t, state, reg)
		list, err := c.ReadStoredQuestions(ctx, ref)
		if err != nil || len(list.Questions) != 2 || list.Runtime != "" || len(list.ExactQuestions) != 0 {
			t.Fatalf("stored list with pane %q = %+v, %v", pane, list, err)
		}
		direct, saved := list.Questions[0], list.Questions[1]
		if direct.ID != held.ID || direct.Delivery != "held-question" || direct.State != core.QuestionWaiting || direct.ItemID != "" || !direct.CanAnswer || direct.CanDecline ||
			saved.ID != async.ID || saved.Delivery != "async" || saved.State != core.QuestionWaiting || saved.ItemID != async.RequestID ||
			saved.Disposition != "" || saved.CanAnswer || saved.CanDecline {
			t.Fatalf("saved history with pane %q = %+v", pane, list.Questions)
		}
		if pane != "" {
			live, err := c.ListQuestionsWithOptions(ctx, ref, core.QuestionListOptions{IncludeSource: true})
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || refusal.Code != projmux.CodeQuestionStale || len(live.Questions)+len(live.ExactQuestions) != 0 {
				t.Fatalf("broken Pane lent live authority: %+v, %v", live, err)
			}
		}
		for _, row := range list.Questions {
			one, err := c.ReadStoredQuestion(ctx, ref, row.ID)
			if err != nil || !reflect.DeepEqual(one, row) {
				t.Fatalf("single history read with pane %q = %+v, %v", pane, one, err)
			}
		}
	}
	if d.calls != 0 {
		t.Fatalf("missing Pane queried a host %d times", d.calls)
	}
}

func TestRunningAsyncDeclineRetainsStoredStateAndItemID(t *testing.T) {
	ctx := context.Background()
	d := &questionDispatchStub{}
	c, state := newQuestionContractClient(t, t.TempDir(), d)
	var uid, paneUID string
	const thread = "fixture-thread"
	const item = "fixture-item-9"
	binding := metadata.ProcessBinding{HostInstanceID: "fixture-host", Generation: "fixture-generation", OperationID: "fixture-operation"}
	_, err := registry.NewStore(registry.PathFor(state)).Update(func(reg *metadata.Registry) error {
		mut := registry.DefaultMutator()
		p, err := mut.RegisterProject(reg, metadata.RegisterProjectOptions{Root: t.TempDir(), Name: "question-project", DefaultShell: "/bin/sh", OperationID: "register"})
		if err != nil {
			return err
		}
		_, a, pane, err := mut.CreateProcessWindow(reg, p.Project.Metadata.UID, metadata.BootstrapWindow{Name: "question-window"}, metadata.CreateAgentOptions{Name: "question-agent", Provider: "codex", OperationID: "create"}, binding)
		if err != nil {
			return err
		}
		uid, paneUID = a.Metadata.UID, pane.Metadata.UID
		storedAgent, _ := reg.Agent(uid)
		storedPane, _ := reg.Pane(paneUID)
		storedAgent.Status.Phase = metadata.PhaseRunning
		storedAgent.Status.SessionRef = &metadata.AgentSessionRef{Provider: "codex", Codex: &metadata.CodexSessionRef{ThreadID: thread}, ObservedAt: time.Now().UTC()}
		activation := metadata.ProcessActivation{
			Binding:     storedPane.Status.ProcessSession.Binding,
			HostProcess: metadata.ProcessIdentity{PID: 2000000000, OwnerUID: uint32(os.Getuid()), Start: "fixture-owner"},
			Child:       metadata.ProcessIdentity{PID: 2000000001, OwnerUID: uint32(os.Getuid()), Start: "fixture-child"},
		}
		return mut.RecordProcessActivation(reg, activation, thread)
	})
	if err != nil {
		t.Fatal(err)
	}

	ref := "uid:" + uid
	st := agentquestion.NewStore(state).AsyncStore()
	r, err := st.Create(agentquestion.Record{ID: "question-00000000000000c3", AgentUID: uid, PaneUID: paneUID, Provider: "codex", Delivery: "async",
		RequestID: item, SessionID: thread, Generation: binding.Generation, Questions: json.RawMessage(storedQuestionContractPrompts), Deadline: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	// The host can still show an older pending view; it cannot replace the
	// saved row or supply its item ID.
	d.views = []core.ExactQuestion{{QuestionID: r.ID, ItemID: "not-the-saved-item", State: core.QuestionWaiting, Delivery: "async", CanAnswer: true, CanDecline: true}}
	claim, err := st.BeginAsync(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishAsync(claim, "declined"); err != nil {
		t.Fatal(err)
	}

	list, err := c.ListQuestionsWithOptions(ctx, ref, core.QuestionListOptions{IncludeSource: true})
	if err != nil || list.Phase != core.PhaseRunning || list.Session != thread || d.calls != 1 ||
		len(list.Questions) != 1 || len(list.ExactQuestions) != 1 ||
		list.ExactQuestions[0].QuestionID != r.ID || list.ExactQuestions[0].ItemID != item {
		t.Fatalf("running source list = %+v, calls=%d, err=%v", list, d.calls, err)
	}
	got := list.Questions[0]
	if got.ID != r.ID || got.Delivery != "async" || got.ItemID != item || got.State != core.QuestionClosed ||
		got.Disposition != "async-declined" || got.CanAnswer || got.CanDecline {
		t.Fatalf("declined row = %+v", got)
	}
	one, err := c.ReadStoredQuestion(ctx, ref, r.ID)
	if err != nil || !reflect.DeepEqual(one, got) || d.calls != 1 {
		t.Fatalf("stored declined row = %+v, calls=%d, err=%v; want %+v", one, d.calls, err, got)
	}
}
