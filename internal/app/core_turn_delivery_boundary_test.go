package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestProcessDeliveryReloadFencesExactWrite(t *testing.T) {
	f := newProcessCodexFixture(t, nil)
	b := f.endpoint.binding
	state := filepath.Dir(filepath.Dir(f.store.Path()))
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, StateDir: state, ConfigDir: filepath.Join(f.root, "config"), SocketPath: filepath.Join(f.root, "unused.sock")})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	snapshot, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := snapshot.Agent(b.Agent)
	req := core.TurnRequest{Ref: "uid:" + b.Agent, Generation: b.Generation, Text: "hold"}
	read := func(path string) []byte {
		t.Helper()
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return contents
	}
	wirePath := filepath.Join(f.root, "wire.jsonl")
	wireBefore := read(wirePath)
	var committed []byte
	reloads := 0
	result, err := mutationruntime.CallProcessTurn(ctx, f.store.Path(), func() (coremetadata.Registry, error) {
		reloads++
		// Insert a durable birth replacement after the original snapshot was
		// admitted but before the socket write. The listener and provider
		// remain the originals, so a spurious attempt can still be observed.
		if _, err := f.store.Update(func(reg *coremetadata.Registry) error {
			p, _ := reg.Pane(b.Pane)
			p.Status.Activation.Process.HostProcess.Start += "-replacement"
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		committed = read(f.store.Path())
		return f.store.LoadReadOnly()
	}, snapshot, *agent, mutationruntime.TurnRequest{Action: "deliver", Text: "must not arrive"})
	if !errors.Is(err, processhost.ErrStale) || result.Accepted || result.OutcomeUnknown || reloads != 1 || result.Operation == "" {
		t.Fatalf("admission reload: calls=%d result=%+v err=%v", reloads, result, err)
	}
	if !bytes.Equal(committed, read(f.store.Path())) || !bytes.Equal(wireBefore, read(wirePath)) {
		t.Fatal("stale delivery wrote Registry or provider bytes")
	}
	original, _ := snapshot.Pane(b.Pane)
	if _, err = f.store.Update(func(reg *coremetadata.Registry) error {
		p, _ := reg.Pane(b.Pane)
		p.Status.Activation.Process.HostProcess = original.Status.Activation.Process.HostProcess
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := read(f.store.Path())
	stale := req
	stale.Generation = b.Generation + "-old"
	var refusal *projmux.Refusal
	refused, err := client.DeliverTurn(ctx, stale)
	if !errors.As(err, &refusal) || refusal.Code != projmux.CodeTurnStale || refused.Accepted || refused.OutcomeUnknown {
		t.Fatalf("wrong generation: %+v %v", refused, err)
	}
	if !bytes.Equal(before, read(f.store.Path())) || !bytes.Equal(wireBefore, read(wirePath)) {
		t.Fatal("wrong generation wrote Registry or provider bytes")
	}

	accepted, err := client.DeliverTurn(ctx, req)
	if err != nil || !accepted.Accepted || accepted.Mode != "start" || accepted.ThreadID != "process-thread" || accepted.TurnID == "" {
		t.Fatalf("same exact live owner could not deliver: %+v %v", accepted, err)
	}
	f.wait(t, func(s processhost.Snapshot) bool { return s.Turn == accepted.TurnID })
	starts := 0
	for _, line := range f.wire(t) {
		if string(line["method"]) != `"turn/start"` {
			continue
		}
		starts++
		var params struct {
			ThreadID string                  `json:"threadId"`
			Input    []struct{ Text string } `json:"input"`
		}
		if err = json.Unmarshal(line["params"], &params); err != nil || params.ThreadID != "process-thread" || len(params.Input) != 1 || params.Input[0].Text != req.Text {
			t.Fatalf("provider received the wrong input: %s, %v", line["params"], err)
		}
	}
	if starts != 1 {
		t.Fatalf("provider starts = %d, want exactly one admitted input", starts)
	}
}

// These spellings are the public CLI output, not re-rendered SDK receipts.
func TestTurnResultBoundaryBytes(t *testing.T) {
	long := strings.Repeat("x", 300)
	for _, tc := range []struct {
		name, action string
		result       mutationruntime.TurnResult
		want         string
	}{
		{"missing IDs", "start", mutationruntime.TurnResult{Mode: "start"}, "Send new turn thread=\"\" turn=\"\"\n"},
		{"escaped IDs", "steer", mutationruntime.TurnResult{Mode: "steer", ThreadID: "t\"h\n", TurnID: "r\t", Acceptance: "provider", Delivery: "unconfirmed "}, "Steer current turn thread=\"t\\\"h\\n\" turn=\"r\\t\" acceptance=provider delivery=unconfirmed \n"},
		{"long ID", "start", mutationruntime.TurnResult{Mode: "start", TurnID: long}, "Send new turn thread=\"\" turn=\"" + strings.Repeat("x", 256) + "\"…[truncated]\n"},
		{"joined", "start", mutationruntime.TurnResult{Process: true, AgentUID: "agent-test", TurnID: "op-1", Delivery: "joined", RunningTurn: "turn 1", Origin: "host"}, "Send new turn agent=uid:agent-test turn=op-1 runtime=process delivery=joined running-turn=turn 1 origin=host\n"},
		{"cancel sent", "interrupt", mutationruntime.TurnResult{AgentUID: "agent-test", PaneUID: "pane-test", Delivery: "sent"}, "Interrupt current turn agent=uid:agent-test pane=uid:pane-test delivery=sent (cancellation unconfirmed)\n"},
		{"process interrupt", "interrupt", mutationruntime.TurnResult{Process: true, AgentUID: "agent-test", TurnID: "op-2"}, "Interrupt current turn agent=uid:agent-test turn=op-2 runtime=process\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := (&agentCommand{}).writeTurnResult(&out, tc.result, tc.action); err != nil || out.String() != tc.want {
				t.Fatalf("receipt = %q, %v; want %q", out.String(), err, tc.want)
			}
		})
	}
}
