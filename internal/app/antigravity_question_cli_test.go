package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// Every form uses the field shapes agy 1.6.6 sends.
func TestAntigravityQuestionsCLIAndSDK(t *testing.T) {
	f := newProcessCreateCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	script := patchFixture(t, agyOwnerFixture, " if method=='initialize': ", ` if method=='initialize':
  assert n['params']['clientCapabilities']=={'elicitation':{'form':{}}}
  `)
	script = patchFixture(t, script, "  if text=='hold':continue", fmt.Sprintf(`  options=[dict(const='b',title='Blue'),dict(const='r',title='Red')]
  one=dict(q1=dict(type='string',title='Color?',oneOf=options),q1_other=dict(type='string',title='Other'))
  two=dict(one,q2=dict(type='array',title='Sizes?',items=dict(anyOf=options)))
  for i,(fields,want) in enumerate([
   (one,dict(action='accept',content=dict(q1='r'))),
   (two,dict(action='accept',content=dict(q1_other='Red',q2=['b','r']))),
   (one,dict(action='decline')),
   (one,dict(action='accept',content=dict(q1='b')))]):
   emit(method='elicitation/create',id=i,params=dict(sessionId=sid,toolCallId='ask',mode='form',message='Pick '+str(i),requestedSchema=dict(type='object',properties=fields)))
   answer=json.loads(next(sys.stdin))
   assert answer['id']==i and answer['result']==want,answer
  open(%q,'w').close()`, f.trace))
	if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeAntigravity, "--profile", "none", "--", "do task"))
	run := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, f.binary, append([]string{"agent", "question"}, args...)...).CombinedOutput()
		return string(out), err
	}
	refused := func(err error, code projmux.Code) {
		t.Helper()
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != code {
			t.Fatal("want", code, "got", err)
		}
	}
	if out, err := run("ask", first.ref, "--questions", `[{"question":"Go?","options":[{"label":"yes"}]}]`); err == nil || !strings.Contains(out, "question-provider-unsupported") {
		t.Fatal(out, err)
	}
	previous, index, label := "", 1, "Blue"
	for i := range 4 {
		var item core.QuestionView
		var exact core.ExactQuestion
		processCLIUntil(t, ctx, func() bool {
			list, err := client.ListQuestions(ctx, first.ref)
			if err != nil || list.Policy != "projmux" || list.Channel != "on" {
				t.Fatal(list, err)
			}
			if len(list.ExactQuestions) != 1 || list.ExactQuestions[0].QuestionID == previous {
				return false
			}
			exact = list.ExactQuestions[0]
			for _, view := range list.Questions {
				if view.ID == exact.QuestionID {
					item = view
				}
			}
			return true
		})
		if !exact.CanAnswer || !exact.CanDecline || !item.CanAnswer || !item.CanDecline || item.State != "waiting" || item.Deadline.IsZero() || !item.Prompts[0].IsOther || !strings.Contains(item.Prompts[0].Question, fmt.Sprintf("Pick %d", i)) || item.Prompts[0].Options[1].Label != "Red" {
			t.Fatalf("%+v %+v", exact, item)
		}
		if previous != "" {
			_, err := client.AnswerQuestion(ctx, projmux.AnswerQuestionRequest{Agent: first.ref, QuestionID: previous, Selections: []core.QuestionSelection{{Question: 1, Index: &index}}})
			refused(err, projmux.CodeQuestionNotFound)
		}
		out, err := run("list", first.ref, "-o", "json")
		var list core.QuestionList
		if err != nil || json.Unmarshal([]byte(out), &list) != nil || len(list.ExactQuestions) != 1 || list.ExactQuestions[0].QuestionID != item.ID {
			t.Fatal(out, err)
		}
		out, err = run("list", first.ref)
		if err != nil || !strings.Contains(out, "2) Red") || !strings.Contains(out, "--text") || strings.Contains(out, "Claude") {
			t.Fatal(out, err)
		}
		if out, err := run("answer", first.ref, item.ID, "--option", "1=r"); err == nil || !strings.Contains(out, "invalid") {
			t.Fatal("provider value accepted as a label", out, err)
		}
		switch i {
		case 0:
			if out, err := run("answer", first.ref, item.ID, "--index", "1=2"); err != nil || !strings.Contains(out, "answered") {
				t.Fatal(out, err)
			}
		case 1:
			// Free text equal to a label stays free text.
			if out, err := run("answer", first.ref, item.ID, "--text", "1=Red", "--option", "2=Blue", "--index", "2=2"); err != nil {
				t.Fatal(out, err)
			}
		case 2:
			got, err := client.DeclineQuestion(ctx, first.ref, item.ID)
			if err != nil || got.Outcome != "submitted" || got.Delivery != "held-question" {
				t.Fatal(got, err)
			}
			_, err = client.DeclineQuestion(ctx, first.ref, item.ID)
			refused(err, projmux.CodeQuestionClosed)
		case 3:
			if _, err := client.AnswerQuestion(ctx, projmux.AnswerQuestionRequest{Agent: first.ref, QuestionID: item.ID, Selections: []core.QuestionSelection{{Question: 1, Option: &label}}}); err != nil {
				t.Fatal(err)
			}
		}
		previous = item.ID
	}
	processCLIUntil(t, ctx, func() bool { _, err := os.Stat(f.trace); return err == nil })
	raw, err := os.ReadFile(agentquestion.NewAntigravityStore(paths.StateDir).Path())
	if err != nil || strings.Contains(string(raw), `"answers"`) {
		t.Fatal("answer content saved", err)
	}
	first.shutdown(t)
}
