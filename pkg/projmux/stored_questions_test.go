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

type publicUnreachableHost struct{}

func (publicUnreachableHost) ListQuestions(context.Context, string) ([]core.ExactQuestion, error) {
	return nil, errQuestionHostUnreachable
}
func (publicUnreachableHost) AnswerQuestion(context.Context, string, string, []core.QuestionSelection) error {
	return errQuestionHostUnreachable
}
