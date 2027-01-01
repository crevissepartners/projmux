package runtime

import (
	"os"
	"path/filepath"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	claude "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// An interrupt names the turn the owner reports. Without such a report, as from
// an owner that predates TurnID, it names the recorded turn as before. Either
// way one interrupt is sent, and no other action reads the owner first.
func TestInterruptNamesTheOwnersTurn(t *testing.T) {
	host, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	b := metadata.ProcessBinding{HostInstanceID: "host", OperationID: "operation", ProjectUID: "project", WindowUID: "window", AgentUID: "agent", PaneUID: "pane", Generation: "generation"}
	binding := processhost.Binding{Host: "host", Operation: "operation", Project: "project", Window: "window", Agent: "agent", Pane: "pane", Generation: "generation"}
	other := binding
	other.Generation = "other"
	observed := func(b processhost.Binding, fields map[string]any) map[string]any {
		fields["Binding"] = b
		return map[string]any{"Accepted": true, "Observation": fields}
	}
	for _, tc := range []struct {
		name, action, recorded string
		answer                 map[string]any
		want                   string
		reads                  int
	}{
		{"not recorded yet", "interrupt", "", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-2", 1},
		{"previous turn recorded", "interrupt", "turn-1", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-2", 1},
		{"older owner", "interrupt", "turn-1", observed(binding, map[string]any{"Turn": true}), "turn-1", 1},
		{"idle owner", "interrupt", "turn-1", observed(binding, map[string]any{}), "turn-1", 1},
		{"other binding", "interrupt", "turn-1", observed(other, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-1", 1},
		{"refused read", "interrupt", "turn-1", map[string]any{"Stale": true}, "turn-1", 1},
		{"no answer", "interrupt", "turn-1", nil, "turn-1", 1},
		{"start", "start", "turn-1", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-1", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := claude.ActivationLeaseDir(registryPath, b.PaneUID, b.Generation)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			listener, err := localipc.Listen(dir + "/host.sock")
			if err != nil {
				t.Fatal(err)
			}
			reads, turns := 0, []string{}
			served := make(chan struct{})
			go func() {
				defer close(served)
				for {
					conn, err := listener.Unix.AcceptUnix()
					if err != nil {
						return
					}
					var request struct {
						Observe    *processhost.Binding
						Foreground *processTurnRequest
					}
					if localipc.ReadJSON(conn, &request) == nil {
						if request.Foreground != nil {
							turns = append(turns, request.Foreground.Turn)
							_ = localipc.WriteJSON(conn, map[string]any{"Accepted": true})
						} else if request.Observe != nil && *request.Observe == binding {
							reads++
							if tc.answer != nil {
								_ = localipc.WriteJSON(conn, tc.answer)
							}
						}
					}
					_ = conn.Close()
				}
			}()
			activation := metadata.ProcessActivation{Binding: b, HostProcess: host, Child: metadata.ProcessIdentity{PID: 2, OwnerUID: host.OwnerUID, Start: "child"}}
			agent := metadata.Agent{Metadata: metadata.ObjectMeta{UID: "agent", OwnerRef: &metadata.OwnerRef{Kind: metadata.KindWindow, UID: "window"}}, Spec: metadata.AgentSpec{Provider: "claude"}, Status: metadata.AgentStatus{PaneRef: "pane", Phase: metadata.PhaseRunning}}
			reg := metadata.Registry{
				Projects: []metadata.Project{{Metadata: metadata.ObjectMeta{UID: "project"}}},
				Windows:  []metadata.Window{{Metadata: metadata.ObjectMeta{UID: "window", OwnerRef: &metadata.OwnerRef{Kind: metadata.KindProject, UID: "project"}}}},
				Agents:   []metadata.Agent{agent},
				Panes: []metadata.Pane{{
					Metadata: metadata.ObjectMeta{UID: "pane", OwnerRef: &metadata.OwnerRef{Kind: metadata.KindAgent, UID: "agent"}},
					Spec:     metadata.PaneSpec{Role: metadata.PaneRoleAgent, Runtime: metadata.PaneRuntimeSpec{Kind: metadata.RuntimeProcess}},
					Status: metadata.PaneStatus{
						Activation:     metadata.PaneActivation{Kind: metadata.RuntimeProcess, Generation: "generation", AgentUID: "agent", OperationID: "operation", Process: &activation},
						ProcessSession: &metadata.ProcessSessionRecord{Provider: "claude", Binding: b, SessionID: "session", TurnID: tc.recorded},
					},
				}},
			}
			out, err := CallProcessTurn(t.Context(), registryPath, func() (metadata.Registry, error) { return reg, nil }, reg, agent, TurnRequest{Action: tc.action, Text: "text"})
			_ = listener.Close()
			<-served
			if err != nil || !out.Accepted {
				t.Fatalf("%+v %v", out, err)
			}
			if reads != tc.reads || len(turns) != 1 || turns[0] != tc.want {
				t.Fatalf("reads=%d turns=%q, want %d reads and one frame for %q", reads, turns, tc.reads, tc.want)
			}
		})
	}
}
