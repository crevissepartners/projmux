package runtime

import (
	"errors"
	"sort"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// The binding a not yet created Agent is measured with is at least as wide as
// the one the generators of a create make, and the answer holds for a session
// id JSON encodes without escapes.
func TestWidestNewProcessBindingCoversGenerators(t *testing.T) {
	uid := func(kind metadata.Kind) string {
		value, err := metadata.NewUID(kind)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	generation, err := metadata.NewGeneration()
	if err != nil {
		t.Fatal(err)
	}
	operation, err := intmetadata.NewOperationID()
	if err != nil {
		t.Fatal(err)
	}
	made := metadata.ProcessBinding{HostInstanceID: operation, OperationID: operation, Generation: generation,
		ProjectUID: uid(metadata.KindProject), WindowUID: uid(metadata.KindWindow), AgentUID: uid(metadata.KindAgent), PaneUID: uid(metadata.KindPane)}
	widest := widestNewProcessBinding()
	for name, pair := range map[string][2]string{
		"host":       {widest.HostInstanceID, made.HostInstanceID},
		"operation":  {widest.OperationID, made.OperationID},
		"project":    {widest.ProjectUID, made.ProjectUID},
		"window":     {widest.WindowUID, made.WindowUID},
		"agent":      {widest.AgentUID, made.AgentUID},
		"pane":       {widest.PaneUID, made.PaneUID},
		"generation": {widest.Generation, made.Generation},
	} {
		if len(pair[0]) < len(pair[1]) || len(pair[1]) == 0 {
			t.Fatalf("%s: widest %d, generated %d", name, len(pair[0]), len(pair[1]))
		}
	}
	// A text the new-Agent judgement admits fits the first input of a made one.
	session := strings.Repeat("s", processhost.MaxClaudeSessionID)
	length := sort.Search(128<<10, func(n int) bool { return CheckNewProcessAgentTurnInput(strings.Repeat("a", n)) != nil }) - 1
	if length <= 0 {
		t.Fatalf("admitted length %d", length)
	}
	envelope := newProcessTurnEnvelope(made, session, "", processTurnAction("start"), processTurnOperationPlaceholder(), strings.Repeat("a", length))
	if err := processTurnFrameFits(envelope); err != nil {
		t.Fatal(err)
	}
	// Outside that guarantee: a host also accepts a session id with a
	// character JSON escapes, which encodes wider than the one measured.
	escaped := session[:len(session)-1] + "&"
	envelope = newProcessTurnEnvelope(made, escaped, "", processTurnAction("start"), processTurnOperationPlaceholder(), strings.Repeat("a", length))
	if err := processTurnFrameFits(envelope); err == nil {
		t.Fatal("an escaped session id fit the longest admitted input; the documented guarantee can be widened")
	}
	// The same holds for a binding id a create reuses: a Window uid of the
	// minted length with one escaped character is outside the guarantee.
	reused := made
	reused.WindowUID = made.WindowUID[:len(made.WindowUID)-1] + "&"
	envelope = newProcessTurnEnvelope(reused, session, "", processTurnAction("start"), processTurnOperationPlaceholder(), strings.Repeat("a", length))
	if err := processTurnFrameFits(envelope); err == nil {
		t.Fatal("an escaped Window uid fit the longest admitted input; the documented guarantee can be widened")
	}
}

// A degraded snapshot can record on one Agent the Pane of another. The other
// activation is current and of the same provider, and is not measured.
func TestCheckProcessTurnInputRefusesAnotherAgentsActivation(t *testing.T) {
	binding := metadata.ProcessBinding{HostInstanceID: "host", OperationID: "operation", ProjectUID: "project", WindowUID: "window", AgentUID: "agent-b", PaneUID: "pane-b", Generation: "generation"}
	activation := &metadata.ProcessActivation{Binding: binding, HostProcess: metadata.ProcessIdentity{PID: 1, OwnerUID: 1000, Start: "host-birth"}, Child: metadata.ProcessIdentity{PID: 2, OwnerUID: 1000, Start: "child-birth"}}
	agent := func(uid string) metadata.Agent {
		return metadata.Agent{Metadata: metadata.ObjectMeta{UID: uid, OwnerRef: &metadata.OwnerRef{Kind: metadata.KindWindow, UID: "window"}}, Spec: metadata.AgentSpec{Provider: "claude"}, Status: metadata.AgentStatus{PaneRef: "pane-b", Phase: metadata.PhaseRunning}}
	}
	reg := metadata.Registry{
		Projects: []metadata.Project{{Metadata: metadata.ObjectMeta{UID: "project"}}},
		Windows:  []metadata.Window{{Metadata: metadata.ObjectMeta{UID: "window", OwnerRef: &metadata.OwnerRef{Kind: metadata.KindProject, UID: "project"}}}},
		Agents:   []metadata.Agent{agent("agent-a"), agent("agent-b")},
		Panes: []metadata.Pane{{
			Metadata: metadata.ObjectMeta{UID: "pane-b", OwnerRef: &metadata.OwnerRef{Kind: metadata.KindAgent, UID: "agent-b"}},
			Spec:     metadata.PaneSpec{Role: metadata.PaneRoleAgent, Runtime: metadata.PaneRuntimeSpec{Kind: metadata.RuntimeProcess}},
			Status: metadata.PaneStatus{
				ProcessSession: &metadata.ProcessSessionRecord{Provider: "claude", Binding: binding},
				Activation:     metadata.PaneActivation{Kind: metadata.RuntimeProcess, Generation: "generation", AgentUID: "agent-b", OperationID: "operation", Process: activation},
			},
		}},
	}
	if err := CheckProcessTurnInput(reg, reg.Agents[1], "start", "text"); err != nil {
		t.Fatalf("owner of the activation: %v", err)
	}
	if err := CheckProcessTurnInput(reg, reg.Agents[0], "start", "text"); !errors.Is(err, processhost.ErrStale) {
		t.Fatalf("another Agent's activation: %v, want stale", err)
	}
}
