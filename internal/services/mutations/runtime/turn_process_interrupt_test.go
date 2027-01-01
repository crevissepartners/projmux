package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	claude "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// An interrupt, and an input that joins an Antigravity turn, name the turn the
// owner reports. A deliver names no turn when an Antigravity owner reports that
// it runs none. Without such a report, as from an owner that predates the
// fields, they name the recorded turn as before. Either way one frame is sent,
// and no other action reads the owner first.
func TestTurnFrameNamesTheOwnersTurn(t *testing.T) {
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
		name, provider, action, recorded string
		answer                           map[string]any
		want                             string
		reads                            int
	}{
		{"not recorded yet", "claude", "interrupt", "", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-2", 1},
		{"previous turn recorded", "claude", "interrupt", "turn-1", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-2", 1},
		{"older owner", "claude", "interrupt", "turn-1", observed(binding, map[string]any{"Turn": true}), "turn-1", 1},
		{"idle owner", "claude", "interrupt", "turn-1", observed(binding, map[string]any{}), "turn-1", 1},
		{"other binding", "claude", "interrupt", "turn-1", observed(other, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-1", 1},
		{"refused read", "claude", "interrupt", "turn-1", map[string]any{"Stale": true}, "turn-1", 1},
		{"no answer", "claude", "interrupt", "turn-1", nil, "turn-1", 1},
		{"start", "claude", "start", "turn-1", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-1", 0},
		{"steer not recorded yet", "antigravity", "steer", "", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-2", 1},
		{"deliver not recorded yet", "antigravity", "deliver", "", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-2", 1},
		{"steer with previous turn recorded", "antigravity", "steer", "turn-1", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-2", 1},
		{"deliver with previous turn recorded", "antigravity", "deliver", "turn-1", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-2", 1},
		{"steer to older owner", "antigravity", "steer", "turn-1", observed(binding, map[string]any{"Turn": true}), "turn-1", 1},
		{"deliver with no answer", "antigravity", "deliver", "turn-1", nil, "turn-1", 1},
		{"deliver to idle owner", "antigravity", "deliver", "turn-1", observed(binding, map[string]any{"Protocol": 1}), "", 1},
		{"deliver to older owner", "antigravity", "deliver", "turn-1", observed(binding, map[string]any{"Protocol": 1, "Turn": true}), "turn-1", 1},
		{"deliver to protocol-0 owner", "antigravity", "deliver", "turn-1", observed(binding, map[string]any{}), "turn-1", 1},
		{"deliver with other idle binding", "antigravity", "deliver", "turn-1", observed(other, map[string]any{"Protocol": 1}), "turn-1", 1},
		{"steer to idle owner", "antigravity", "steer", "turn-1", observed(binding, map[string]any{"Protocol": 1}), "turn-1", 1},
		{"interrupt to idle owner", "antigravity", "interrupt", "turn-1", observed(binding, map[string]any{"Protocol": 1}), "turn-1", 1},
		{"antigravity start", "antigravity", "start", "turn-1", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-1", 0},
		{"codex steer", "codex", "steer", "turn-1", observed(binding, map[string]any{"Turn": true, "TurnID": "turn-2"}), "turn-1", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := claude.ActivationLeaseDir(registryPath, b.PaneUID, b.Generation)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			listener, err := localipc.Listen(dir + map[string]string{"claude": "/host.sock", "codex": "/codex-host.sock", "antigravity": "/agy-host.sock"}[tc.provider])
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
							answer := map[string]any{"Accepted": true}
							if tc.action == "steer" || tc.action == "deliver" {
								delivery := processhost.UserTurnDelivery{WriteAttempted: true, Mode: processhost.UserTurnSteer, Operation: request.Foreground.Operation, TurnID: request.Foreground.Turn}
								if delivery.TurnID == "" {
									delivery.Mode, delivery.TurnID = processhost.UserTurnStart, delivery.Operation
								}
								answer["UserDelivery"] = delivery
							}
							_ = localipc.WriteJSON(conn, answer)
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
			agent := metadata.Agent{Metadata: metadata.ObjectMeta{UID: "agent", OwnerRef: &metadata.OwnerRef{Kind: metadata.KindWindow, UID: "window"}}, Spec: metadata.AgentSpec{Provider: tc.provider}, Status: metadata.AgentStatus{PaneRef: "pane", Phase: metadata.PhaseRunning}}
			session := &metadata.ProcessSessionRecord{Provider: tc.provider, Binding: b, SessionID: "session", TurnID: tc.recorded}
			if tc.provider == "codex" {
				session.SessionID, session.ThreadID = "", "thread"
			}
			reg := metadata.Registry{
				Projects: []metadata.Project{{Metadata: metadata.ObjectMeta{UID: "project"}}},
				Windows:  []metadata.Window{{Metadata: metadata.ObjectMeta{UID: "window", OwnerRef: &metadata.OwnerRef{Kind: metadata.KindProject, UID: "project"}}}},
				Agents:   []metadata.Agent{agent},
				Panes: []metadata.Pane{{
					Metadata: metadata.ObjectMeta{UID: "pane", OwnerRef: &metadata.OwnerRef{Kind: metadata.KindAgent, UID: "agent"}},
					Spec:     metadata.PaneSpec{Role: metadata.PaneRoleAgent, Runtime: metadata.PaneRuntimeSpec{Kind: metadata.RuntimeProcess}},
					Status: metadata.PaneStatus{
						Activation:     metadata.PaneActivation{Kind: metadata.RuntimeProcess, Generation: "generation", AgentUID: "agent", OperationID: "operation", Process: &activation},
						ProcessSession: session,
					},
				}},
			}
			call := func(text string) (TurnResult, error) {
				return CallProcessTurn(t.Context(), registryPath, func() (metadata.Registry, error) { return reg, nil }, reg, agent, TurnRequest{Action: tc.action, Text: text})
			}
			out, err := call("text")
			var long TurnResult
			var longErr error
			if tc.recorded == "" && tc.provider == "antigravity" {
				// This text fits the frame that names the recorded turn, but not
				// the one that names the owner's.
				n := sort.Search(localipc.MaxFrameBytes, func(n int) bool {
					return CheckProcessTurnInput(reg, agent, tc.action, strings.Repeat("a", n)) != nil
				})
				long, longErr = call(strings.Repeat("a", n-1))
			}
			_ = listener.Close()
			<-served
			if tc.recorded == "" && tc.provider == "antigravity" {
				var failure *TurnFailure
				if !errors.As(longErr, &failure) || failure.Code != ProcessTurnInputTooLarge || long.Accepted || long.OutcomeUnknown {
					t.Fatalf("input over the frame: %+v %v", long, longErr)
				}
				reads--
			}
			if err != nil || !out.Accepted {
				t.Fatalf("%+v %v", out, err)
			}
			if reads != tc.reads || len(turns) != 1 || turns[0] != tc.want {
				t.Fatalf("reads=%d turns=%q, want %d reads and one frame for %q", reads, turns, tc.reads, tc.want)
			}
		})
	}
}
