package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestStoredHeldQuestionKeepsTextOnlySecretPrompt(t *testing.T) {
	ctx := context.Background()
	reg, _ := sdkResourceFixture(t)
	uid := reg.Agents[0].Metadata.UID
	ref := "uid:" + uid
	c, state := newQuestionContractClient(t, t.TempDir(), &questionDispatchStub{})
	writeQuestionContractRegistry(t, state, reg)
	st := agentquestion.NewStore(state)
	held, err := st.Create(agentquestion.Record{ID: "question-00000000000000d1", AgentUID: uid, Provider: "codex",
		Questions: json.RawMessage(`[{"id":"secret","question":"Secret?","isSecret":true,"isOther":true,"options":[]}]`),
		Deadline:  time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	before := readCoordinationContractFile(t, st.Path())

	list, err := c.ReadStoredQuestions(ctx, ref)
	if err != nil || len(list.Questions) != 1 {
		t.Fatalf("stored list = %+v, %v", list, err)
	}
	view := list.Questions[0]
	if view.ID != held.ID || view.Delivery != "held-question" || view.State != core.QuestionWaiting ||
		view.CanAnswer || len(view.Prompts) != 1 || len(view.Answers) != 0 {
		t.Fatalf("held view = %+v", view)
	}
	prompt := view.Prompts[0]
	if prompt.Number != 1 || prompt.ID != "secret" || prompt.Question != "Secret?" ||
		!prompt.IsSecret || !prompt.IsOther || len(prompt.Options) != 0 {
		t.Fatalf("text-only secret prompt = %+v", prompt)
	}
	one, err := c.ReadStoredQuestion(ctx, ref, held.ID)
	if err != nil || !reflect.DeepEqual(one, view) {
		t.Fatalf("single read = %+v, %v", one, err)
	}
	if string(before) != string(readCoordinationContractFile(t, st.Path())) {
		t.Fatal("stored reads changed the held store")
	}
}

// An item ID belongs only to the Agent's own async record that names one.
func TestStoredQuestionItemIDBelongsOnlyToOwnedAsyncRecords(t *testing.T) {
	ctx := context.Background()
	reg, _ := sdkResourceFixture(t)
	uid := reg.Agents[0].Metadata.UID
	ref := "uid:" + uid
	c, state := newQuestionContractClient(t, t.TempDir(), &questionDispatchStub{})
	writeQuestionContractRegistry(t, state, reg)
	st := agentquestion.NewStore(state)
	create := func(store *agentquestion.Store, id, owner, delivery, item string) {
		t.Helper()
		if _, err := store.Create(agentquestion.Record{ID: id, AgentUID: owner, Provider: "codex", Delivery: delivery,
			RequestID: item, Questions: json.RawMessage(storedQuestionContractPrompts), Deadline: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	const (
		async   = "question-00000000000000a1"
		held    = "question-00000000000000a2"
		foreign = "question-00000000000000a3"
		unnamed = "question-00000000000000a4"
	)
	create(st.AsyncStore(), async, uid, "async", "item-1")
	create(st, held, uid, "", "item-held")
	create(st.AsyncStore(), foreign, "agent-other", "async", "item-foreign")
	create(st.AsyncStore(), unnamed, uid, "async", "")

	list, err := c.ReadStoredQuestions(ctx, ref)
	if err != nil || len(list.Questions) != 3 {
		t.Fatalf("stored list = %+v, %v", list, err)
	}
	want := map[string]string{async: "item-1", held: "", unnamed: ""}
	for _, view := range list.Questions {
		item, ok := want[view.ID]
		if !ok || view.ItemID != item || view.State != core.QuestionWaiting ||
			len(view.Prompts) != 1 || view.Prompts[0].Question != "Pick a color" {
			t.Fatalf("view = %+v, want item %q", view, item)
		}
		delete(want, view.ID)
		raw, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"itemId"`) != (item != "") {
			t.Fatalf("itemId presence = %s, want item %q", raw, item)
		}
		one, err := c.ReadStoredQuestion(ctx, ref, view.ID)
		if err != nil || !reflect.DeepEqual(one, view) {
			t.Fatalf("single read = %+v, %v", one, err)
		}
	}
	_, err = c.ReadStoredQuestion(ctx, ref, foreign)
	var refusal *projmux.Refusal
	if !errors.As(err, &refusal) || refusal.Code != projmux.CodeQuestionNotFound {
		t.Fatalf("another Agent's record = %v", err)
	}
}

// A damaged file hides only its own questions: a single stored read finds a
// question in any other file, and the list keeps the rest and names the damaged
// one. A question of the damaged file is an error, never a not-found refusal.
func TestStoredQuestionLookupReportsOnlyDamageItMustRead(t *testing.T) {
	ctx := context.Background()
	for _, damaged := range []string{"held", "async", "message"} {
		t.Run(damaged, func(t *testing.T) {
			reg, _ := sdkResourceFixture(t)
			uid := reg.Agents[0].Metadata.UID
			ref := "uid:" + uid
			c, state := newQuestionContractClient(t, t.TempDir(), &questionDispatchStub{})
			writeQuestionContractRegistry(t, state, reg)
			st := agentquestion.NewStore(state)
			held, err := st.Create(agentquestion.Record{ID: "question-00000000000000e1", AgentUID: uid, Provider: "codex",
				Questions: json.RawMessage(storedQuestionContractPrompts), Deadline: time.Now().Add(time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			async, err := st.AsyncStore().Create(agentquestion.Record{ID: "question-00000000000000e2", AgentUID: uid, Provider: "codex", Delivery: "async",
				RequestID: "item-e2", Questions: json.RawMessage(storedQuestionContractPrompts), Deadline: time.Now().Add(time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			message, err := st.CLIAsyncStore().Create(uid, json.RawMessage(storedQuestionContractPrompts), time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			paths := map[string]string{"held": st.Path(), "async": st.AsyncStore().Path(), "message": st.CLIAsyncStore().Path()}
			if err := os.WriteFile(paths[damaged], []byte("malformed"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := map[string]string{}
			for name, path := range paths {
				before[name] = string(readCoordinationContractFile(t, path))
			}
			hidden := map[string]string{"held": held.ID, "async": async.ID, "message": message.ID}[damaged]
			for _, id := range []string{held.ID, async.ID, message.ID} {
				view, err := c.ReadStoredQuestion(ctx, ref, id)
				if id != hidden {
					if err != nil || view.ID != id || view.State != core.QuestionWaiting {
						t.Fatalf("%s beside damaged %s = %+v, %v", id, damaged, view, err)
					}
				} else if !errors.Is(err, agentquestion.ErrMalformedStore) || view.ID != "" {
					t.Fatalf("%s with damaged %s = %+v, %v", id, damaged, view, err)
				}
			}
			list, err := c.ReadStoredQuestions(ctx, ref)
			unreadable := map[string]string{"held": "held-question", "async": "async", "message": "async-message"}[damaged]
			if err != nil || len(list.Questions) != 2 || !reflect.DeepEqual(list.UnreadableDeliveries, []string{unreadable}) ||
				list.Questions[0].ID == hidden || list.Questions[1].ID == hidden {
				t.Fatalf("list with damaged %s = %+v, %v", damaged, list, err)
			}
			for name, path := range paths {
				if before[name] != string(readCoordinationContractFile(t, path)) {
					t.Fatalf("reads changed the %s store", name)
				}
			}
		})
	}
}

// The pending question's connection is replaced in the Registry while the real
// host still holds the old one. The SDK answer is stale. Once the saved
// connection is back, the same request is answered.
//
// What the provider read is counted up to an order marker: a later write to the
// same provider input, made after the call under test returned. When the
// provider has read the marker it has read everything written before it, so it
// read no question answer for the stale call and exactly one for the good one.
func TestSDKAnswerOnReplacedPendingConnectionHasNoEffect(t *testing.T) {
	type line = map[string]json.RawMessage
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			ctx := context.Background()
			var binding processhost.Binding
			var path, root string
			var result processAgentCreateResult
			var start func()
			// Both providers hold one more request beside the question. Responding
			// to it is the first marker; the next turn is the second.
			var respondOther func(processhost.Snapshot, processhost.Request) error
			var nextTurn func()
			var otherResponse, nextTurnInput func(line) bool
			var questionAnswer func(line) (string, bool)
			var wantAnswer string
			if provider == aiModeClaude {
				// A private copy of the provider script: it logs its input, raises a
				// permission request after the question, and keeps the turn open
				// when that permission is answered.
				f := newProcessClaudeFixture(t, func(root, _ string) processhost.Command {
					script := patchFixture(t, processClaudeProviderFixture, "for line in sys.stdin:\n frame=json.loads(line)\n",
						"for line in sys.stdin:\n with open(os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],'wire.jsonl'),'a') as log:log.write(line)\n frame=json.loads(line)\n")
					script = patchFixture(t, script, "   emit(request);emit(request)\n  elif prompt=='register-again':",
						"   emit(request);emit(request)\n   emit({'type':'control_request','request_id':'marker','request':{'subtype':'can_use_tool','tool_name':'Bash','input':{'command':'true'}}})\n  elif prompt=='register-again':")
					script = patchFixture(t, script, " elif frame['type']=='control_response':\n",
						" elif frame['type']=='control_response':\n  if frame['response']['request_id']=='marker':continue\n")
					return processhost.Command{Path: "python3", Args: []string{"-u", "-c", script}, Env: append(os.Environ(), "HOME="+root), Dir: root}
				})
				binding, path, root = f.binding, f.path, f.root
				result = processAgentCreateResult{Binding: binding, Handle: f.handle, Provider: provider, registryPath: path}
				start = func() {
					f.turn(t, "first", "question")
					f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 2 })
				}
				respondOther = func(s processhost.Snapshot, request processhost.Request) error {
					return f.handle.Respond(ctx, processhost.Authority{Binding: binding, Connection: s.Connection, Session: s.Session},
						request, processhost.Response{Deny: "order marker"})
				}
				nextTurn = func() {
					f.wait(t, func(s processhost.Snapshot) bool { return s.Turn == "" })
					f.turn(t, "second", "hold")
				}
				otherResponse = func(l line) bool {
					return string(l["type"]) == `"control_response"` && strings.Contains(string(l["response"]), `"request_id":"marker"`)
				}
				nextTurnInput = func(l line) bool {
					return string(l["type"]) == `"user"` && strings.Contains(string(l["message"]), `"content":"hold"`)
				}
				questionAnswer = func(l line) (string, bool) {
					if string(l["type"]) != `"control_response"` || otherResponse(l) {
						return "", false
					}
					var response struct {
						RequestID string `json:"request_id"`
						Response  struct {
							Behavior     string `json:"behavior"`
							UpdatedInput struct {
								Answers map[string]string `json:"answers"`
							} `json:"updatedInput"`
						} `json:"response"`
					}
					if err := json.Unmarshal(l["response"], &response); err != nil {
						t.Fatal(err)
					}
					return fmt.Sprint(response.RequestID, " ", response.Response.Behavior, " ", response.Response.UpdatedInput.Answers), true
				}
				wantAnswer = "question-1 allow map[Color?:blue]"
			} else {
				f := newProcessCodexFixture(t, nil)
				binding, path, root = f.endpoint.binding, f.path, f.root
				result = processAgentCreateResult{Binding: binding, Provider: provider, Handle: f.endpoint.handle, codexEndpoint: f.endpoint, registryPath: path}
				start = func() {
					f.turn(t, "first", "controls")
					f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 2 })
				}
				respondOther = func(_ processhost.Snapshot, request processhost.Request) error {
					return f.endpoint.handle.RespondApproval(ctx, f.endpoint.authority(), request, codexappserver.DecisionDecline)
				}
				nextTurn = func() {
					f.wait(t, func(s processhost.Snapshot) bool { return s.Turn == "" })
					f.turn(t, "second", "hold")
				}
				// The approval request ID is the number 1, the question's the string "1".
				otherResponse = func(l line) bool { return len(l["result"]) > 0 && string(l["id"]) == "1" }
				nextTurnInput = func(l line) bool {
					return string(l["method"]) == `"turn/start"` && strings.Contains(string(l["params"]), `"text":"hold"`)
				}
				questionAnswer = func(l line) (string, bool) {
					if len(l["result"]) == 0 || otherResponse(l) {
						return "", false
					}
					return string(l["id"]) + " " + string(l["result"]), true
				}
				wantAnswer = `"1" {"answers":{"q":{"answers":["blue"]}}}`
			}
			// answersBefore waits until the provider has read the marker and
			// returns the question answers it read before it.
			answersBefore := func(marker func(line) bool) []string {
				for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
					raw, err := os.ReadFile(filepath.Join(root, "wire.jsonl"))
					if err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
					lines, err := processCodexCompleteWire(raw)
					if err != nil {
						t.Fatal(err)
					}
					var answers []string
					for _, l := range lines {
						if marker(l) {
							return answers
						}
						if answer, ok := questionAnswer(l); ok {
							answers = append(answers, answer)
						}
					}
					if time.Now().After(deadline) {
						t.Fatalf("the provider never read the order marker: %s", raw)
					}
				}
			}
			state := filepath.Dir(filepath.Dir(path))
			paths := config.DefaultPaths(filepath.Join(root, "policy"), state)
			if err := config.SaveAgentQuestionAnsweringFile(paths.AgentQuestionAnsweringFile(), config.AgentQuestionAnsweringProjmux); err != nil {
				t.Fatal(err)
			}
			command := &createCommand{homeDir: func() (string, error) { return root, nil }, lookupEnv: func(key string) string {
				if key == "XDG_CONFIG_HOME" {
					return filepath.Dir(paths.ConfigDir)
				}
				return ""
			}}
			if _, err := command.newProcessCreateControl(result); err != nil {
				t.Fatal(err)
			}
			start()
			snapshot, err := result.Handle.Observe(binding)
			if err != nil {
				t.Fatal(err)
			}
			if err = result.recordProcessSnapshot(snapshot); err != nil {
				t.Fatal(err)
			}
			dispatcher := ProcessQuestionDispatcher{RegistryPath: path}
			views, err := dispatcher.ReadExactProcessQuestions(ctx, binding.Agent)
			if err != nil || len(views) != 1 || views[0].Delivery != "held-question" || !views[0].CanAnswer {
				t.Fatalf("pending = %+v, %v", views, err)
			}
			client, err := projmux.NewClient(projmux.Options{HomeDir: root, StateDir: state, ConfigDir: paths.ConfigDir})
			if err != nil {
				t.Fatal(err)
			}
			blue := "blue"
			request := projmux.AnswerQuestionRequest{Agent: "uid:" + binding.Agent, QuestionID: views[0].QuestionID,
				Selections: []core.QuestionSelection{{Question: 1, Option: &blue}}}

			original := readCoordinationContractFile(t, path)
			if _, _, err = intmetadata.NewStore(path).UpdateConvergent(func(reg *coremetadata.Registry) error {
				p, _ := reg.Pane(binding.Pane)
				p.Status.ProcessSession.ConnectionID += "-replaced"
				for i := range p.Status.ProcessSession.Pending {
					p.Status.ProcessSession.Pending[i].ConnectionID = p.Status.ProcessSession.ConnectionID
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			replaced := readCoordinationContractFile(t, path)
			if _, err = client.AnswerQuestion(ctx, request); !errors.Is(err, processhost.ErrStale) {
				t.Fatalf("answer on a replaced connection = %v", err)
			}
			if string(replaced) != string(readCoordinationContractFile(t, path)) {
				t.Fatal("refused answer changed the Registry")
			}

			if err = os.WriteFile(path, original, 0o600); err != nil {
				t.Fatal(err)
			}
			unchanged, err := dispatcher.ReadExactProcessQuestions(ctx, binding.Agent)
			if err != nil || !reflect.DeepEqual(views, unchanged) {
				t.Fatalf("refused answer changed the pending question: %+v, %v", unchanged, err)
			}
			snapshot, err = result.Handle.Observe(binding)
			if err != nil {
				t.Fatal(err)
			}
			other := -1
			for i, pending := range snapshot.Pending {
				if pending.Kind != "question" {
					other = i
				}
			}
			if len(snapshot.Pending) != 2 || other < 0 {
				t.Fatalf("pending requests = %+v", snapshot.Pending)
			}
			if err = respondOther(snapshot, snapshot.Pending[other]); err != nil {
				t.Fatal(err)
			}
			if got := answersBefore(otherResponse); len(got) != 0 {
				t.Fatalf("refused answer reached the provider: %q", got)
			}
			snapshot, err = result.Handle.Observe(binding)
			if err != nil {
				t.Fatal(err)
			}
			if err = result.recordProcessSnapshot(snapshot); err != nil {
				t.Fatal(err)
			}
			answered, err := client.AnswerQuestion(ctx, request)
			if err != nil || answered.QuestionID != views[0].QuestionID {
				t.Fatalf("answer after restore = %+v, %v", answered, err)
			}
			nextTurn()
			if got := answersBefore(nextTurnInput); !reflect.DeepEqual(got, []string{wantAnswer}) {
				t.Fatalf("provider answers = %q, want %q", got, wantAnswer)
			}
		})
	}
}
