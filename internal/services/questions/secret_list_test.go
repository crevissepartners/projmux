package questions

import (
	"context"
	"encoding/json"
	"maps"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/processquestions"
)

const (
	secretListToken = "hunter2-token-value"
	secretListName  = "visible-name-answer"
)

// secretListHeld stores an answered held record holding a secret prompt (q1,
// text "Token") and a plain one (q2, text "Name"). plainText overrides q2's
// text so a test can make it spell the secret prompt's key.
func secretListHeld(t *testing.T, st *agentquestion.Store, provider, plainText string, answered bool) agentquestion.Record {
	t.Helper()
	if plainText == "" {
		plainText = "Name"
	}
	questions := []agentquestion.Question{
		{ID: "q1", Header: "Secret", Question: "Token", IsOther: true, IsSecret: true, Options: []agentquestion.Option{{Label: "other"}}},
		{ID: "q2", Header: "Plain", Question: plainText, IsOther: true, Options: []agentquestion.Option{{Label: "other"}}},
	}
	raw, err := json.Marshal(questions)
	if err != nil {
		t.Fatal(err)
	}
	// Claude records carry no provider; only Codex is named.
	storeProvider := provider
	if provider == "claude" {
		storeProvider = ""
	}
	record, err := st.Create(agentquestion.Record{ID: "question-00000000000000a1", Provider: storeProvider, AgentUID: "agent", RequestID: "request", Generation: "generation", SessionID: "thread", Questions: raw, Deadline: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if !answered {
		return record
	}
	answers := map[string]string{"Token": secretListToken, plainText: secretListName}
	if provider == "codex" {
		token, _ := json.Marshal([]string{secretListToken})
		name, _ := json.Marshal([]string{secretListName})
		answers = map[string]string{"q1": string(token), "q2": string(name)}
	}
	if record, err = st.Answer(record.ID, "agent", answers); err != nil {
		t.Fatal(err)
	}
	return record
}

// secretListCodexName is the plain answer as a Codex record stores it: a JSON
// array of the answer text.
func secretListCodexName() string {
	encoded, _ := json.Marshal([]string{secretListName})
	return string(encoded)
}

func secretListSurfaces(t *testing.T, s Service, agent m.Agent) map[string]View {
	t.Helper()
	return secretListSurfacesFor(t, s, agent, true)
}

// secretListSurfacesFor skips ListWithSource when withSource is false: its
// source read refuses an Agent whose provider differs from its session
// (question-stale), and on a process fixture makes saved held questions not
// answerable (source.go), so the tests that pin either leave it out.
func secretListSurfacesFor(t *testing.T, s Service, agent m.Agent, withSource bool) map[string]View {
	t.Helper()
	list, err := s.List(context.Background(), agent)
	if err != nil || len(list.Questions) != 1 {
		t.Fatalf("List: %+v %v", list, err)
	}
	views := map[string]View{"List": list.Questions[0]}
	if withSource {
		source, err := s.ListWithSource(context.Background(), agent)
		if err != nil || len(source.Questions) != 1 {
			t.Fatalf("ListWithSource: %+v %v", source, err)
		}
		views["ListWithSource"] = source.Questions[0]
	}
	stored, err := s.Stored(context.Background(), agent)
	if err != nil || len(stored.Questions) != 1 {
		t.Fatalf("Stored: %+v %v", stored, err)
	}
	views["Stored"] = stored.Questions[0]
	return views
}

func assertNoSecretAnswer(t *testing.T, surface string, view View) {
	t.Helper()
	for key, answer := range view.Answers {
		if answer == secretListToken {
			t.Fatalf("%s kept the secret answer under %q: %+v", surface, key, view.Answers)
		}
	}
}

// TestSecretListHeldClaudeBodyKeyAnswerIsAbsent covers a Claude held record, which
// stores answers under the question text, in List and ListWithSource.
func TestSecretListHeldClaudeBodyKeyAnswerIsAbsent(t *testing.T) {
	for _, agentProvider := range []string{"codex"} {
		t.Run("agent-"+agentProvider, func(t *testing.T) {
			s, reg, st, _ := sourceFixture(t)
			reg.Agents[0].Spec.Provider = agentProvider
			secretListHeld(t, st, "claude", "", true)
			for surface, view := range secretListSurfaces(t, s, reg.Agents[0]) {
				assertNoSecretAnswer(t, surface, view)
				if _, ok := view.Answers["Token"]; ok {
					t.Fatalf("%s kept the secret body key: %+v", surface, view.Answers)
				}
				if want := map[string]string{"Name": secretListName}; !maps.Equal(view.Answers, want) {
					t.Fatalf("%s answers = %+v, want exactly %+v", surface, view.Answers, want)
				}
			}
		})
	}
}

// TestSecretListHeldCodexIsNotAnswerableAndKeepsNoSecret covers a Codex held
// record, which stores answers under the question ID and refuses a secret answer.
func TestSecretListHeldCodexIsNotAnswerableAndKeepsNoSecret(t *testing.T) {
	for _, answered := range []bool{false, true} {
		name := "waiting"
		if answered {
			name = "answered"
		}
		t.Run(name, func(t *testing.T) {
			s, reg, st, _ := sourceFixture(t)
			secretListHeld(t, st, "codex", "", answered)
			// A waiting record holds no answer; an answered one keeps only the
			// plain prompt's, under its question ID, in the stored encoding.
			want := map[string]string{}
			if answered {
				want["q2"] = secretListCodexName()
			}
			for surface, view := range secretListSurfaces(t, s, reg.Agents[0]) {
				if view.CanAnswer {
					t.Fatalf("%s offers to answer a Codex held secret question: %+v", surface, view)
				}
				if _, ok := view.Answers["q1"]; ok {
					t.Fatalf("%s kept the secret ID key: %+v", surface, view.Answers)
				}
				assertNoSecretAnswer(t, surface, view)
				if !maps.Equal(view.Answers, want) {
					t.Fatalf("%s answers = %+v, want exactly %+v", surface, view.Answers, want)
				}
			}
		})
	}
}

// TestSecretListClaudeHeldWaitingStaysAnswerable pins the exclusion: a Claude
// held secret question is answered through the store, so it stays answerable.
func TestSecretListClaudeHeldWaitingStaysAnswerable(t *testing.T) {
	s, reg, st, d := sourceFixture(t)
	held := secretListHeld(t, st, "claude", "", false)
	// The running host still waits for it; a question it does not list has ended.
	listed := true
	d.read = func(context.Context) ([]processquestions.ExactQuestion, error) {
		if !listed {
			return nil, nil
		}
		return []processquestions.ExactQuestion{{QuestionID: held.ID, Delivery: "held-question", CanAnswer: true, State: agentquestion.StateWaiting}}, nil
	}
	// ListWithSource is left out: on this process fixture it makes every saved
	// held question not answerable (source.go), which is not what is pinned here.
	for surface, view := range secretListSurfacesFor(t, s, reg.Agents[0], false) {
		if !view.CanAnswer || view.State != agentquestion.StateWaiting {
			t.Fatalf("%s hides a waiting Claude held secret question: %+v", surface, view)
		}
	}
	listed = false
	list, err := s.List(context.Background(), reg.Agents[0])
	if err != nil || len(list.Questions) != 1 || list.Questions[0].CanAnswer {
		t.Fatalf("List offers a question its running host does not wait for: %+v %v", list, err)
	}
}

// TestSecretListKeepsPlainAnswersAndDropsOverlappingKeys covers the trade-off: a
// plain answer that shares its key with a secret prompt cannot be told apart.
func TestSecretListKeepsPlainAnswersAndDropsOverlappingKeys(t *testing.T) {
	t.Run("plain answer stays", func(t *testing.T) {
		s, reg, st, _ := sourceFixture(t)
		secretListHeld(t, st, "claude", "", true)
		view := secretListSurfaces(t, s, reg.Agents[0])["List"]
		if got := view.Answers; !maps.Equal(got, map[string]string{"Name": secretListName}) {
			t.Fatalf("plain answers = %+v", got)
		}
	})
	t.Run("overlapping key is dropped", func(t *testing.T) {
		// A CLI async record of any provider keys answers by text, and Codex
		// questions may share one: the saved key cannot tell the prompts apart.
		raw := json.RawMessage(`[{"id":"q1","question":"Token","isSecret":true,"options":[]},{"id":"q2","question":"Token","options":[]},{"id":"q3","question":"Name","options":[]}]`)
		record := agentquestion.Record{ID: "question-00000000000000a3", Provider: "codex", Delivery: "async-message", AgentUID: "agent", State: agentquestion.StateAnswered, Questions: raw, Answers: map[string]string{"Token": secretListToken, "Name": secretListName}}
		s, reg, _, _ := sourceFixture(t)
		list := List{Questions: []View{}}
		s.projectRecords(&list, reg.Agents[0], false, []agentquestion.Record{record}, nil, true)
		if len(list.Questions) != 1 {
			t.Fatalf("projection = %+v", list)
		}
		view := list.Questions[0]
		assertNoSecretAnswer(t, "projectRecords", view)
		if !maps.Equal(view.Answers, map[string]string{"Name": secretListName}) {
			t.Fatalf("answers = %+v, want only Name", view.Answers)
		}
		if record.Answers["Token"] != secretListToken {
			t.Fatal("projection changed the stored record's answers")
		}
	})
}

// TestSecretListChoosesKeysByRecordNotAgentProvider has a Codex Agent with a
// Claude record and a Claude Agent with a Codex record: the key follows the
// record, so the secret leaves and the plain answer stays in both.
func TestSecretListChoosesKeysByRecordNotAgentProvider(t *testing.T) {
	cases := []struct {
		agentProvider, recordProvider string
		want                          map[string]string
	}{
		{"codex", "claude", map[string]string{"Name": secretListName}},
		{"claude", "codex", map[string]string{"q2": secretListCodexName()}},
	}
	for _, tc := range cases {
		t.Run(tc.agentProvider+"-agent-"+tc.recordProvider+"-record", func(t *testing.T) {
			s, reg, st, _ := sourceFixture(t)
			reg.Agents[0].Spec.Provider = tc.agentProvider
			secretListHeld(t, st, tc.recordProvider, "", true)
			for surface, view := range secretListSurfacesFor(t, s, reg.Agents[0], tc.agentProvider == "codex") {
				assertNoSecretAnswer(t, surface, view)
				if !maps.Equal(view.Answers, tc.want) {
					t.Fatalf("%s answers = %+v, want exactly %+v", surface, view.Answers, tc.want)
				}
				if tc.recordProvider == "codex" && view.CanAnswer {
					t.Fatalf("%s offers a Codex held secret answer: %+v", surface, view)
				}
			}
		})
	}
}
