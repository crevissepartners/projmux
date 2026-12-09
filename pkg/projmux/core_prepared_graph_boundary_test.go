package projmux

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestPreparedHostLostReadsPaneConversationWithoutReplacingAgentSession(t *testing.T) {
	raw := hostLostRegistry(t, func(reg *metadata.Registry) {
		agent := &reg.Agents[0]
		agent.Spec.Provider = "claude"
		agent.Status.SessionRef = &metadata.AgentSessionRef{
			Provider: "claude", ObservedAt: time.Unix(1730000000, 0).UTC(),
			Claude: &metadata.ClaudeSessionRef{SessionID: "session-from-agent"},
		}
		pane := &reg.Panes[1]
		record := pane.Status.ProcessSession
		record.Provider, record.SessionID, record.ThreadID = "claude", "session-from-pane", ""
		record.Pending, record.History = nil, nil
		record.TurnID = ""
	})
	c, root := snapshotClient(t, nil)
	if _, err := store.NewDefaultStore(c.paths).Update(func(reg *metadata.Registry) error {
		return json.Unmarshal(raw, reg)
	}); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, root)
	stub := identityStub{reads: map[int]int{}}
	c.processIdentity = stub.read
	prepared, _ := mustPrepare(t, c, nil)
	stored := prepared.registry.Clone()
	rows := prepared.Snapshot()
	if len(rows.Agents) != 1 || rows.Agents[0].Metadata.UID != "agent-01" {
		t.Fatalf("prepared Agents = %+v", rows.Agents)
	}
	ref := rows.Agents[0].Status.SessionRef
	if ref == nil || ref.Claude == nil || ref.Claude.SessionID != "session-from-agent" {
		t.Fatalf("prepared Agent session = %+v", ref)
	}
	pane, ambiguous, ok := prepared.ProcessAgentPane("agent-01")
	if !ok || ambiguous || pane.Metadata.UID != "pane-02" || pane.Status.ProcessSession == nil || pane.Status.ProcessSession.SessionID != "session-from-pane" {
		t.Fatalf("prepared process Pane = %+v, ambiguous=%v, ok=%v", pane, ambiguous, ok)
	}
	got, err := c.ReadAgentHostLostFromPrepared(t.Context(), prepared, core.ReadAgentHostLostRequest{Ref: "uid:agent-01", Project: "uid:project-01", Window: "uid:window-01"})
	if err != nil || !got.Candidate || !got.ActivationAbsent || got.PaneUID != "pane-02" ||
		got.Binding.Generation != "gen-one" || got.Conversation != "session-from-pane" {
		t.Fatalf("host-lost verdict = %+v / %v", got, err)
	}
	if !reflect.DeepEqual(prepared.registry, stored) {
		t.Fatal("host-lost read mutated the prepared internal Registry")
	}
	if after := prepared.Snapshot(); !reflect.DeepEqual(after, rows) {
		t.Fatal("host-lost read mutated the prepared public snapshot")
	}
	if after := snapshotTree(t, root); !reflect.DeepEqual(after, before) {
		t.Fatal("host-lost read changed the stored tree")
	}
}

func TestRecordedEstimatedSessionUsesPublicSource(t *testing.T) {
	client, _ := preparedSessionsClient(t)
	history, err := client.ListRecordedSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	matches := 0
	for _, row := range history.Sessions {
		if row.AgentUID == "agent-01" && row.SessionID == "thread-old" && row.Source == core.SessionSourceEstimated {
			matches++
		}
	}
	if matches != 1 {
		t.Fatalf("recorded estimated session count = %d, want one", matches)
	}
}
