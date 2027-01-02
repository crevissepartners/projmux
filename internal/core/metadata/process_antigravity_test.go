package metadata

import (
	"encoding/json"
	"reflect"
	"testing"
)

const agyConversation = "01234567-89ab-cdef-0123-456789abcdef"

func TestACPProcessRegistry(t *testing.T) {
	for _, provider := range []string{"antigravity", "grok"} {
		t.Run(provider, func(t *testing.T) { testACPProcessRegistry(t, provider) })
	}
}

func testACPProcessRegistry(t *testing.T, acp string) {
	reg, act, wait := resumableWriterFixture(t)
	b := act.Binding
	pane, _ := reg.Pane(b.PaneUID)
	agent, _ := reg.Agent(b.AgentUID)
	agent.Spec.Provider = acp
	agent.Status.Phase = PhasePending
	agent.Status.LastTermination = nil
	pane.Spec.Runtime.Kind = RuntimeTmux
	pane.Status.ProcessSession = nil
	pane.Status.LastTermination = nil
	m := Mutator{}
	if err := m.ReserveProcessBinding(&reg, b); err != nil {
		t.Fatal(err)
	}
	if err := m.RecordProcessChild(&reg, act); err != nil {
		t.Fatal(err)
	}
	if cur, provider, ok := reg.CurrentProcessActivation(b); !ok || provider != acp || cur != act {
		t.Fatalf("wrong activation %v %s", cur, provider)
	}
	before := reg.Clone()
	if err := m.RecordProcessActivation(&reg, act, "not-uuid"); err == nil || !reflect.DeepEqual(before, reg) {
		t.Fatal("accepted malformed conversation")
	}
	if err := m.RecordProcessActivation(&reg, act, agyConversation); err != nil {
		t.Fatal(err)
	}
	pane, _ = reg.Pane(b.PaneUID)
	record := pane.Status.ProcessSession.Clone()
	if record.SessionID != agyConversation || record.ThreadID != "" || record.ConnectionID != b.OperationID {
		t.Fatal(record)
	}
	foreign := reg.Clone()
	foreignPane, _ := foreign.Pane(b.PaneUID)
	foreignPane.Status.ProcessSession.ConnectionID = "other"
	if err := foreign.Validate(); err == nil {
		t.Fatal("registry accepted an ACP connection outside the recorded operation")
	}
	record.TurnID = "turn"
	record.Pending = []ProcessRecordedControl{{ID: "approval", Kind: "permission", ConnectionID: b.OperationID, SessionID: agyConversation, TurnID: record.TurnID}}
	if err := m.RecordProcessSession(&reg, act, *record); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*ProcessSessionRecord){
		"provider": func(s *ProcessSessionRecord) { s.Provider = "claude" },
		"thread":   func(s *ProcessSessionRecord) { s.ThreadID = agyConversation },
		"session": func(s *ProcessSessionRecord) {
			s.SessionID = "01234567-89ab-cdef-0123-456789abcdee"
			s.Pending[0].SessionID = s.SessionID
		},
		"connection": func(s *ProcessSessionRecord) { s.ConnectionID = "other"; s.Pending[0].ConnectionID = "other" },
	} {
		wrong := record.Clone()
		mutate(wrong)
		before := reg.Clone()
		if err := m.RecordProcessSession(&reg, act, *wrong); err == nil || !reflect.DeepEqual(before, reg) {
			t.Fatalf("accepted %s change", name)
		}
	}
	for _, lost := range []bool{false, true} {
		r := reg.Clone()
		if lost {
			if err := m.MarkProcessHostLostOffline(&r, act); err != nil {
				t.Fatal(err)
			}
		} else if err := m.RecordProcessWait(&r, act, wait); err != nil {
			t.Fatal(err)
		}
		if _, _, ok := r.CurrentProcessActivation(b); ok {
			t.Fatal("retired authority remained current")
		}
		var restored Registry
		if err := json.Unmarshal([]byte(mustJSON(t, r)), &restored); err != nil {
			t.Fatal(err)
		}
		if err := restored.Validate(); err != nil {
			t.Fatal(err)
		}
		next := b
		next.Generation, next.HostInstanceID, next.OperationID = "g2", "h2", "op2"
		if err := m.ReserveProcessResume(&restored, b, next); err != nil {
			t.Fatal(err)
		}
		pane, _ := restored.Pane(next.PaneUID)
		s := pane.Status.ProcessSession
		if s.SessionID != agyConversation || s.ConnectionID != "op2" || s.History == nil || s.History.Binding != b || !reflect.DeepEqual(s.History.Expired, record.Pending) || len(s.Pending) != 0 {
			t.Fatal(s)
		}
		act2 := act
		act2.Binding = next
		act2.Child.PID++
		if err := m.RecordProcessChild(&restored, act2); err != nil {
			t.Fatal(err)
		}
		if err := m.RecordProcessActivation(&restored, act2, "01234567-89ab-cdef-0123-456789abcdee"); err == nil {
			t.Fatal("replaced resumed conversation")
		}
		if err := m.RecordProcessActivation(&restored, act2, agyConversation); err != nil {
			t.Fatal(err)
		}
		if err := m.RecordProcessWait(&restored, act, wait); err == nil {
			t.Fatal("accepted retired wait")
		}
	}
}

func TestACPRestoreProcessPane(t *testing.T) {
	for provider, ref := range map[string]func(string) *AgentSessionRef{
		"antigravity": func(id string) *AgentSessionRef {
			return &AgentSessionRef{Antigravity: &AntigravitySessionRef{ConversationID: id}}
		},
		"grok": func(id string) *AgentSessionRef { return &AgentSessionRef{Grok: &GrokSessionRef{ConversationID: id}} },
	} {
		t.Run(provider, func(t *testing.T) { testACPRestoreProcessPane(t, provider, ref) })
	}
}

func testACPRestoreProcessPane(t *testing.T, provider string, ref func(string) *AgentSessionRef) {
	for _, id := range []string{agyConversation, "invalid"} {
		reg, b := retiredProcessPane(t)
		m := testMutator(dirSet{"/srv/alpha": true})
		if err := m.DeletePane(&reg, b.PaneUID); err != nil {
			t.Fatal(err)
		}
		agent, _ := reg.Agent(b.AgentUID)
		agent.Spec.Provider = provider
		agent.Status.SessionRef = ref(id)
		agent.Status.SessionRef.Provider, agent.Status.SessionRef.ObservedAt = provider, agent.Status.LastTermination.ObservedAt
		if err := m.RestoreProcessPane(&reg, b, "restored"); err != nil {
			t.Fatal(err)
		}
		pane, _ := reg.Pane(b.PaneUID)
		record := pane.Status.ProcessSession
		if id == agyConversation {
			if record.ResumeState != ProcessResumable || record.SessionID != id {
				t.Fatal(record)
			}
		} else if record.ResumeState != ProcessResumeUnknown || record.SessionID != "" {
			t.Fatal(record)
		}
	}
}
