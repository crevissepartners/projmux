package projmux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// One damaged question file hides only its own records: the stored list and
// the source list keep the other files' questions and name the damaged one.
// With every file damaged there is nothing to return, so the read fails.
func TestSDKQuestionReadsSurviveOneDamagedFile(t *testing.T) {
	prompts := json.RawMessage(`[{"id":"q1","question":"Choose a color","options":[{"label":"cobalt"}]}]`)
	deliveries := []string{"held-question", "async", "async-message"}
	for _, damaged := range [][]string{nil, {"held-question"}, {"async"}, {"async-message"}, {"held-question", "async"}, deliveries} {
		t.Run(string(mustJSON(t, damaged)), func(t *testing.T) {
			c, _, uid, puid := sdkStopFixture(t)
			st := agentquestion.NewStore(c.paths.StateDir)
			record := agentquestion.Record{ID: "question-0000000000000001", AgentUID: uid, PaneUID: puid, Provider: "codex", Generation: "old", Questions: prompts, Deadline: time.Now().Add(time.Hour)}
			held, err := st.Create(record)
			if err != nil {
				t.Fatal(err)
			}
			record.ID, record.Delivery, record.RequestID, record.SessionID = "question-0000000000000002", "async", "item-1", "conversation"
			async, err := st.AsyncStore().Create(record)
			if err != nil {
				t.Fatal(err)
			}
			cli, err := st.CLIAsyncStore().Create(uid, json.RawMessage(`[{"question":"Pick?","options":[{"label":"yes"}]}]`), time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			paths := map[string]string{"held-question": st.Path(), "async": st.AsyncStore().Path(), "async-message": st.CLIAsyncStore().Path()}
			ids := map[string]string{"held-question": held.ID, "async": async.ID, "async-message": cli.ID}
			for _, delivery := range damaged {
				if err := os.WriteFile(paths[delivery], []byte("malformed"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var want []string
			for _, delivery := range deliveries {
				if !slices.Contains(damaged, delivery) {
					want = append(want, ids[delivery])
				}
			}
			before := readFiles(t, paths)
			ctx, ref := context.Background(), "uid:"+uid
			for name, read := range map[string]func() (core.QuestionList, error){
				"stored": func() (core.QuestionList, error) { return c.ReadStoredQuestions(ctx, ref) },
				"source": func() (core.QuestionList, error) {
					return c.ListQuestionsWithOptions(ctx, ref, core.QuestionListOptions{IncludeSource: true})
				},
			} {
				list, err := read()
				if len(want) == 0 {
					if !errors.Is(err, agentquestion.ErrMalformedStore) || len(list.Questions) != 0 {
						t.Fatalf("%s with every file damaged: %+v %v", name, list, err)
					}
					continue
				}
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				var got []string
				for _, question := range list.Questions {
					got = append(got, question.ID)
					if question.Delivery == "async" && question.ItemID != "item-1" {
						t.Fatalf("%s lost the async item ID: %+v", name, question)
					}
				}
				if !slices.Equal(got, want) || !slices.Equal(list.UnreadableDeliveries, damaged) {
					t.Fatalf("%s: questions %v unreadable %v, want %v and %v", name, got, list.UnreadableDeliveries, want, damaged)
				}
				if raw := mustJSON(t, list); bytes.Contains(raw, []byte(`"unreadableDeliveries"`)) != (len(damaged) != 0) {
					t.Fatalf("%s JSON: %s", name, raw)
				}
			}
			// One question is found in any readable file. A question that no
			// readable file holds is unknown while a file is damaged, not absent.
			for _, delivery := range deliveries {
				one, err := c.ReadStoredQuestion(ctx, ref, ids[delivery])
				if slices.Contains(damaged, delivery) {
					if !errors.Is(err, agentquestion.ErrMalformedStore) || one.ID != "" {
						t.Fatalf("%s in a damaged file: %+v %v", delivery, one, err)
					}
				} else if err != nil || one.ID != ids[delivery] || one.Delivery != delivery {
					t.Fatalf("%s beside damaged %v: %+v %v", delivery, damaged, one, err)
				}
			}
			var refusal *Refusal
			_, err = c.ReadStoredQuestion(ctx, ref, "question-ffffffffffffffff")
			if absent := errors.As(err, &refusal) && refusal.Code == CodeQuestionNotFound; err == nil || absent != (len(damaged) == 0) {
				t.Fatalf("unknown question with damaged %v: %v", damaged, err)
			}
			for path, raw := range readFiles(t, paths) {
				if !bytes.Equal(raw, before[path]) {
					t.Fatalf("a read changed %s", path)
				}
			}
		})
	}
}

func readFiles(t *testing.T, paths map[string]string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out[path] = raw
	}
	return out
}
