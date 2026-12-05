package projmux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

var errQuestionHostUnreachable = errors.New("host unreachable")

// Saved questions read as stored without a host: held, async, CLI async, with
// the async item ID, and a CLI async one can still be answered.
func TestSDKStoredQuestions(t *testing.T) {
	c, reg, uid, puid := sdkStopFixture(t)
	if _, err := store.NewStore(store.PathFor(c.paths.StateDir)).Update(func(reg *m.Registry) error {
		agent, _ := reg.Agent(uid)
		agent.Status.Phase = m.PhaseRunning
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	pane, _ := reg.Pane(puid)
	st := agentquestion.NewStore(c.paths.StateDir)
	prompts := json.RawMessage(`[{"id":"q1","question":"Choose a color","options":[{"label":"cobalt"}]}]`)
	// The host answers nothing: a stored read that asked it would fail.
	c.questionDispatcher = publicQuestionDispatcher{publicUnreachableHost{}}
	// The CLI async record is the oldest and still reads last.
	cli, err := st.CLIAsyncStore().Create(uid, json.RawMessage(`[{"question":"Pick?","options":[{"label":"yes (Recommended)"}]}]`), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	async, err := st.AsyncStore().Create(agentquestion.Record{ID: "question-0000000000000002", AgentUID: uid, PaneUID: puid, Provider: "codex", Delivery: "async", RequestID: "item-1", SessionID: pane.Status.ProcessSession.ThreadID, Generation: pane.Status.ProcessSession.Binding.Generation, Questions: prompts, Deadline: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	held, err := st.Create(agentquestion.Record{ID: "question-0000000000000001", AgentUID: uid, PaneUID: puid, Provider: "codex", Generation: "old", Questions: prompts, Deadline: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}

	files := []string{st.Path(), st.AsyncStore().Path(), st.CLIAsyncStore().Path()}
	read := func() (out [][]byte) {
		for _, path := range files {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, b)
		}
		return out
	}
	before := read()
	ctx, ref := context.Background(), "uid:"+uid
	list, err := c.ReadStoredQuestions(ctx, ref)
	if err != nil || len(list.Questions) != 3 || list.AgentUID != uid || list.Runtime != "" || list.ExactQuestions != nil {
		t.Fatalf("%+v %v", list, err)
	}
	want := []struct {
		id, delivery, item string
		canAnswer          bool
	}{{held.ID, "held-question", "", true}, {async.ID, "async", "item-1", false}, {cli.ID, "async-message", "", true}}
	for i, w := range want {
		got := list.Questions[i]
		if got.ID != w.id || got.Delivery != w.delivery || got.ItemID != w.item || got.CanAnswer != w.canAnswer || got.State != core.QuestionWaiting {
			t.Fatalf("question %d: %+v, want %+v", i, got, w)
		}
		one, err := c.ReadStoredQuestion(ctx, ref, w.id)
		if err != nil || !reflect.DeepEqual(one, got) {
			t.Fatalf("question %d alone: %+v %v, want %+v", i, one, err, got)
		}
	}
	if after := read(); !reflect.DeepEqual(before, after) {
		t.Fatal("stored reads changed the store")
	}
	other, err := st.Create(agentquestion.Record{ID: "question-0000000000000003", AgentUID: "agent-other", PaneUID: puid, Provider: "codex", Generation: "old", Questions: prompts, Deadline: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	before = read()
	for _, id := range []string{other.ID, "question-ffffffffffffffff", "../nope", ""} {
		_, err := c.ReadStoredQuestion(ctx, ref, id)
		var refusal *Refusal
		if !errors.As(err, &refusal) || refusal.Code != CodeQuestionNotFound {
			t.Fatalf("%q: %v", id, err)
		}
	}
	if after := read(); !reflect.DeepEqual(before, after) {
		t.Fatal("refused stored reads changed the store")
	}

	// Without a host an async question is refused as before and stays stored; a
	// CLI async one is answered.
	index := 1
	selections := []core.QuestionSelection{{Question: 1, Index: &index}}
	asyncBefore, _ := os.ReadFile(st.AsyncStore().Path())
	if _, err := c.AnswerQuestion(ctx, AnswerQuestionRequest{Agent: ref, QuestionID: async.ID, Selections: selections}); !errors.Is(err, errQuestionHostUnreachable) {
		t.Fatalf("async answer: %v", err)
	}
	if asyncAfter, _ := os.ReadFile(st.AsyncStore().Path()); !bytes.Equal(asyncBefore, asyncAfter) {
		t.Fatal("refused async answer changed the store")
	}
	out, err := c.AnswerQuestion(ctx, AnswerQuestionRequest{Agent: ref, QuestionID: cli.ID, Selections: selections})
	if err != nil || out.Delivery != "async-message" || out.Outcome != "pending" {
		t.Fatalf("CLI async answer: %+v %v", out, err)
	}
}

// A secret answer is left out of both stored reads whether it is keyed by the
// question ID or text, the other answers stay even when a secret prompt's ID or
// text spells their key, and a Codex held set with a secret prompt is not
// answerable. The stored files keep every answer.
func TestSDKStoredQuestionsWithholdSecrets(t *testing.T) {
	c, _, uid, puid := sdkStopFixture(t)
	st := agentquestion.NewStore(c.paths.StateDir)
	prompts := json.RawMessage(`[{"id":"q1","question":"Token?","isSecret":true,"options":[{"label":"hidden"}]},{"id":"q2","question":"Color?","options":[{"label":"cobalt"}]}]`)
	// The secret ID is the other question's text and its text the other's ID.
	crossed := json.RawMessage(`[{"id":"Color?","question":"q2","isSecret":true,"options":[{"label":"hidden"}]},{"id":"q2","question":"Color?","options":[{"label":"cobalt"}]}]`)
	create := func(id, provider, generation string, prompts json.RawMessage) agentquestion.Record {
		r, err := st.Create(agentquestion.Record{ID: id, AgentUID: uid, PaneUID: puid, Provider: provider, Generation: generation, Questions: prompts, Deadline: time.Now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// A secret and an ordinary prompt cannot share an answer key: the store
	// takes no such set, so no read can return that key's answer.
	for provider, shared := range map[string]string{
		"":      `[{"id":"a","question":"Same?","isSecret":true,"options":[{"label":"hidden"}]},{"id":"b","question":"Same?","options":[{"label":"cobalt"}]}]`,
		"codex": `[{"id":"same","question":"A?","isSecret":true},{"id":"same","question":"B?"}]`,
	} {
		if _, err := st.Create(agentquestion.Record{ID: "question-000000000000000f", AgentUID: uid, PaneUID: puid, Provider: provider, Generation: "old", Questions: json.RawMessage(shared), Deadline: time.Now().Add(time.Hour)}); !errors.Is(err, agentquestion.ErrInvalidRecord) {
			t.Fatalf("%q shared answer key: %v", provider, err)
		}
	}
	answered := create("question-0000000000000001", "", "", prompts)
	if _, err := st.Answer(answered.ID, uid, map[string]string{"Token?": "hidden", "Color?": "cobalt"}); err != nil {
		t.Fatal(err)
	}
	codexAnswered := create("question-0000000000000002", "codex", "old", prompts)
	if _, err := st.Answer(codexAnswered.ID, uid, map[string]string{"q1": `["hidden"]`, "q2": `["cobalt"]`}); err != nil {
		t.Fatal(err)
	}
	codexWaiting := create("question-0000000000000003", "codex", "old", prompts)
	claudeWaiting := create("question-0000000000000004", "", "", prompts)
	claudeCrossed := create("question-0000000000000005", "", "", crossed)
	if _, err := st.Answer(claudeCrossed.ID, uid, map[string]string{"q2": "hidden", "Color?": "cobalt"}); err != nil {
		t.Fatal(err)
	}
	codexCrossed := create("question-0000000000000006", "codex", "old", crossed)
	if _, err := st.Answer(codexCrossed.ID, uid, map[string]string{"Color?": `["hidden"]`, "q2": `["cobalt"]`}); err != nil {
		t.Fatal(err)
	}

	// The CLI async store keys by question text whatever the provider. No
	// current writer sets a provider or a secret there, so the file is edited.
	plain := json.RawMessage(`[{"id":"Color?","question":"q2","options":[{"label":"hidden"}]},{"id":"q2","question":"Color?","options":[{"label":"cobalt"}]}]`)
	cli, err := st.CLIAsyncStore().Create(uid, plain, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CLIAsyncStore().Resolve(cli.ID, uid, map[string]string{"q2": "hidden", "Color?": "cobalt"}, ""); err != nil {
		t.Fatal(err)
	}
	var disk map[string]any
	b, err := os.ReadFile(st.CLIAsyncStore().Path())
	if err == nil {
		err = json.Unmarshal(b, &disk)
	}
	if err != nil {
		t.Fatal(err)
	}
	record := disk["records"].([]any)[0].(map[string]any)
	record["provider"], record["questions"] = "codex", crossed
	if b, err = json.Marshal(disk); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.CLIAsyncStore().Path(), b, 0o600); err != nil {
		t.Fatal(err)
	}

	before, err := os.ReadFile(st.Path())
	if err != nil {
		t.Fatal(err)
	}
	cliBefore, err := os.ReadFile(st.CLIAsyncStore().Path())
	if err != nil {
		t.Fatal(err)
	}
	ctx, ref := context.Background(), "uid:"+uid
	list, err := c.ReadStoredQuestions(ctx, ref)
	if err != nil || len(list.Questions) != 7 {
		t.Fatalf("%+v %v", list, err)
	}
	want := map[string]struct {
		answers   map[string]string
		canAnswer bool
	}{
		answered.ID:      {map[string]string{"Color?": "cobalt"}, false},
		codexAnswered.ID: {map[string]string{"q2": `["cobalt"]`}, false},
		codexWaiting.ID:  {nil, false},
		claudeWaiting.ID: {nil, true},
		claudeCrossed.ID: {map[string]string{"Color?": "cobalt"}, false},
		codexCrossed.ID:  {map[string]string{"q2": `["cobalt"]`}, false},
		cli.ID:           {map[string]string{"Color?": "cobalt"}, false},
	}
	for _, got := range list.Questions {
		w, ok := want[got.ID]
		if !ok || !reflect.DeepEqual(got.Answers, w.answers) || got.CanAnswer != w.canAnswer {
			t.Fatalf("%+v, want %+v", got, w)
		}
		one, err := c.ReadStoredQuestion(ctx, ref, got.ID)
		if err != nil || !reflect.DeepEqual(one, got) {
			t.Fatalf("alone: %+v %v, want %+v", one, err, got)
		}
	}
	after, err := os.ReadFile(st.Path())
	if err != nil || !bytes.Equal(before, after) || !bytes.Contains(after, []byte("hidden")) {
		t.Fatalf("stored reads changed the store: %v", err)
	}
	if cliAfter, err := os.ReadFile(st.CLIAsyncStore().Path()); err != nil || !bytes.Equal(cliBefore, cliAfter) {
		t.Fatalf("stored reads changed the CLI async store: %v", err)
	}
}

type publicUnreachableHost struct{}

func (publicUnreachableHost) ListQuestions(context.Context, string) ([]core.ExactQuestion, error) {
	return nil, errQuestionHostUnreachable
}
func (publicUnreachableHost) AnswerQuestion(context.Context, string, string, []core.QuestionSelection) error {
	return errQuestionHostUnreachable
}
