package approvals

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
)

func TestListStoreReportsAgentProvider(t *testing.T) {
	for _, provider := range []string{"claude", "codex", " Codex "} {
		t.Run(provider, func(t *testing.T) {
			store := agentapproval.NewStore(t.TempDir())
			agent := coremetadata.Agent{Metadata: coremetadata.ObjectMeta{UID: "agent", Name: "fixture"}, Spec: coremetadata.AgentSpec{Provider: provider}}
			service := Service{
				OpenStore: func() (*agentapproval.Store, error) { return store, nil },
				Answering: func() config.AgentApprovalAnswering { return config.AgentApprovalAnsweringProjmux },
			}
			assertList := func(wantRequests int) {
				t.Helper()
				list, err := service.ListStore(context.Background(), agent)
				if err != nil {
					t.Fatal(err)
				}
				if want := coremetadata.NormalizeProvider(provider); list.Provider != want {
					t.Errorf("provider = %q, want %q", list.Provider, want)
				}
				if list.AgentUID != agent.Metadata.UID || list.AgentName != agent.Metadata.Name || list.Answering != "projmux" || list.Requests == nil || len(list.Requests) != wantRequests {
					t.Fatalf("list = %+v, want %d requests and unchanged identity/answering", list, wantRequests)
				}
				if wantRequests == 1 && (list.Requests[0].ID != "permission-0000000000000001" || list.Requests[0].ToolName != "Bash" || string(list.Requests[0].ToolInput) != `{"command":"display fixture"}`) {
					t.Fatalf("request projection changed: %+v", list.Requests[0])
				}
			}
			assertList(0)
			now := time.Now().UTC()
			if _, err := store.Create(agentapproval.Record{ID: "permission-0000000000000001", AgentUID: agent.Metadata.UID, ToolName: "Bash", ToolInput: json.RawMessage(`{"command":"display fixture"}`), State: agentapproval.StateWaiting, CreatedAt: now, Deadline: now.Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
			assertList(1)
		})
	}
}

func TestAntigravityStoredChoices(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		answers     []string
	}{
		{"allow", `{"toolCall":{"rejectOnce":true},"allowOnce":true,"rejectOnce":false}`, []string{"allow"}},
		{"reject", `{"toolCall":{"allowOnce":true},"allowOnce":false,"rejectOnce":true}`, []string{"deny"}},
		{"both", `{"toolCall":{},"allowOnce":true,"rejectOnce":true}`, []string{"allow", "deny"}},
		{"neither", `{"toolCall":{},"allowOnce":false,"rejectOnce":false}`, nil},
		{"missing", `{"toolCall":{},"allowOnce":true}`, nil},
		{"duplicate", `{"toolCall":{},"allowOnce":false,"allowOnce":true,"rejectOnce":true}`, nil},
		{"duplicate reject", `{"toolCall":{},"allowOnce":true,"rejectOnce":false,"rejectOnce":true}`, nil},
		{"unknown", `{"toolCall":{},"allowOnce":true,"rejectOnce":true,"extra":false}`, nil},
		{"missing tool", `{"allowOnce":true,"rejectOnce":true}`, nil},
		{"alias", `{"toolCall":{},"AllowOnce":true,"rejectOnce":false}`, nil},
		{"invalid", `{"toolCall":{},"allowOnce":"yes","rejectOnce":true}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := agentapproval.NewStore(t.TempDir())
			agent := coremetadata.Agent{Metadata: coremetadata.ObjectMeta{UID: "agent", Name: "fixture"}, Spec: coremetadata.AgentSpec{Provider: "antigravity"}}
			service := Service{OpenStore: func() (*agentapproval.Store, error) { return store, nil }, Answering: func() config.AgentApprovalAnswering { return config.AgentApprovalAnsweringProjmux }}
			rec, err := store.Create(agentapproval.Record{ID: "permission-0000000000000001", AgentUID: "agent", ToolName: "shell", ToolInput: json.RawMessage(tc.input), Deadline: time.Now().Add(time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			list, err := service.ListStore(t.Context(), agent)
			if err != nil || len(list.Requests) != 1 {
				t.Fatal(list, err)
			}
			item := list.Requests[0]
			if !slices.Equal(item.Answers, tc.answers) || item.Answerable == nil || *item.Answerable != (len(tc.answers) > 0) || (item.DenyDecision == "reject_once") != slices.Contains(tc.answers, "deny") {
				t.Fatal(item)
			}
			answer := func(allow bool) error {
				_, err := service.AnswerStore(t.Context(), Request{RequestID: rec.ID, Via: agentapproval.ViaCLI, Allow: allow}, agent)
				return err
			}
			for _, flag := range []string{"allow", "deny"} {
				if slices.Contains(tc.answers, flag) {
					continue
				}
				var failure *Failure
				if err := answer(flag == "allow"); !errors.As(err, &failure) || failure.Code != ReasonDecisionUnavailable {
					t.Fatal(err)
				}
				if got, ok, err := store.Get(rec.ID); err != nil || !ok || got.State != agentapproval.StateWaiting {
					t.Fatal(got, err)
				}
				audit, err := os.ReadFile(store.AuditPath())
				if err != nil || !strings.Contains(string(audit), "decision-unavailable") {
					t.Fatal(string(audit), err)
				}
			}
			if len(tc.answers) > 0 {
				allow := tc.answers[0] == "allow"
				if err := answer(allow); err != nil {
					t.Fatal(err)
				}
				var failure *Failure
				if err := answer(!allow); !errors.As(err, &failure) || failure.Code != ReasonNotPending {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestAntigravityTerminalRefusals(t *testing.T) {
	now := time.Now().UTC()
	store := agentapproval.NewStore(t.TempDir()).WithClock(func() time.Time { return now })
	agent := coremetadata.Agent{Metadata: coremetadata.ObjectMeta{UID: "agent", Name: "fixture"}, Spec: coremetadata.AgentSpec{Provider: "antigravity"}}
	service := Service{OpenStore: func() (*agentapproval.Store, error) { return store, nil }}
	for _, tc := range []struct{ id, word, code string }{
		{"permission-0000000000000001", "closed", ReasonNotPending},
		{"permission-0000000000000002", "expired", ReasonExpired},
	} {
		_, err := store.Create(agentapproval.Record{ID: tc.id, AgentUID: "agent", ToolName: "shell", ToolInput: json.RawMessage(`{"toolCall":{},"allowOnce":true,"rejectOnce":false}`), Deadline: now.Add(time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		if tc.word == "closed" {
			if _, err := store.Close(tc.id, agentapproval.CloseReasonCanceled); err != nil {
				t.Fatal(err)
			}
		} else {
			now = now.Add(time.Minute)
		}
		_, err = service.AnswerStore(t.Context(), Request{RequestID: tc.id, Via: agentapproval.ViaCLI, Allow: true}, agent)
		var f *Failure
		if !errors.As(err, &f) || f.Code != tc.code || !strings.Contains(f.Message, tc.word) || strings.Contains(f.Message, "Claude") {
			t.Fatal(err)
		}
	}
}
