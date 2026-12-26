package processhost

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
)

// codexSubagentRequests is what a spawned thread asks of the client, by request
// id, and the only answer each may get. An empty answer means a JSON-RPC error.
var codexSubagentRequests = map[int]struct{ method, result string }{
	11: {"item/commandExecution/requestApproval", `{"decision":"decline"}`},
	12: {"item/fileChange/requestApproval", `{"decision":"decline"}`},
	13: {"item/permissions/requestApproval", `{"permissions":{},"scope":"turn"}`},
	14: {"mcpServer/elicitation/request", `{"action":"decline"}`},
	15: {"item/tool/requestUserInput", ""},
	16: {"item/tool/call", ""},
	17: {"item/future/requestApproval", ""},
}

// codexFixtureSubagentNoise plays a talkative spawned thread, paced so that the
// client's own backlog keeps up.
func codexFixtureSubagentNoise(emit func(string, any), count int) {
	for i := range count {
		emit("item/agentMessage/delta", map[string]any{"threadId": "child", "turnId": "child-turn", "delta": "output"})
		if i%16 == 15 {
			time.Sleep(time.Millisecond)
		}
	}
}

// codexFixtureSubagentEvents sends every kind of thread notification for a
// spawned thread, then one of the root thread as a read barrier.
func codexFixtureSubagentEvents(emit func(string, any)) {
	child := func(method string, params map[string]any) {
		params["threadId"] = "child"
		emit(method, params)
	}
	// Codex sends a spawned thread's first status ahead of the item naming it.
	child("thread/status/changed", map[string]any{"status": map[string]any{"type": "active"}})
	emit("thread/started", map[string]any{"thread": map[string]string{"id": "child", "parentThreadId": "thread"}})
	child("turn/started", map[string]any{"turn": map[string]string{"id": "child-turn"}})
	child("item/started", map[string]any{"turnId": "child-turn", "item": map[string]string{"id": "child-command", "type": "commandExecution"}})
	child("item/completed", map[string]any{"turnId": "child-turn", "completedAtMs": 2, "item": map[string]any{"id": "call_child", "type": "agentMessage", "delivery": "async", "questions": []any{map[string]any{"title": "Pick", "options": []string{"A", "B"}}}}})
	child("item/started", map[string]any{"item": map[string]string{"id": "child-compaction", "type": "contextCompaction"}, "startedAtMs": 1})
	child("thread/tokenUsage/updated", map[string]any{"turnId": "child-turn"})
	child("thread/goal/updated", map[string]any{"turnId": "child-turn", "goal": map[string]string{"objective": "child goal", "status": "active"}})
	child("thread/goal/cleared", map[string]any{})
	child("thread/settings/updated", map[string]any{"threadSettings": map[string]string{"model": "child-model"}})
	child("error", map[string]any{"turnId": "child-turn", "error": map[string]string{"message": "child failed"}})
	child("turn/completed", map[string]any{"turn": map[string]string{"id": "child-turn", "status": "completed"}})
	child("serverRequest/resolved", map[string]any{"requestId": 9})
	emit("thread/tokenUsage/updated", map[string]any{"threadId": "thread", "childBarrier": true})
}

func codexFixtureSubagentAsks(write func(any)) {
	for id, request := range codexSubagentRequests {
		write(map[string]any{"id": id, "method": request.method, "params": map[string]any{
			"threadId": "child", "turnId": "child-turn", "itemId": fmt.Sprintf("item-%d", id), "startedAtMs": 1,
			"command": "echo child", "cwd": "/fixture", "availableDecisions": []string{"accept", "decline", "cancel"},
		}})
	}
}

func codexSubagentBarrier(t *testing.T, c *CodexHandle) []Event {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		events, s, err := c.Events(binding(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if s.State != "ready" {
			t.Fatalf("state %q: %s", s.State, s.Failure)
		}
		for _, event := range events {
			if strings.Contains(string(event.Raw), "childBarrier") {
				return events
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the root notification behind the spawned thread's was not read")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestCodexSubagentThreadLeavesRootState(t *testing.T) {
	c, _, log := codexStart(t, testHost(t, nil), "codex-subagent")
	a := codexAuthority(c)
	if err := c.Turn(context.Background(), a, "op1", "sub-events"); err != nil {
		t.Fatal(err)
	}
	events := codexSubagentBarrier(t, c)
	for _, event := range events {
		if raw, _ := json.Marshal(event); strings.Contains(string(raw), "child") && !strings.Contains(string(raw), "childBarrier") {
			t.Fatalf("spawned thread reached an event: %s", raw)
		}
		if event.Kind == "turn-result" || event.Kind == "async-question" || event.Kind == "control-pending" {
			t.Fatalf("spawned thread made a %s event", event.Kind)
		}
	}
	p := c.handle
	p.mu.Lock()
	turn, goal, compaction, questions, pending := p.turn, p.adapter.(*codexAdapter).goalActive, p.compaction, len(p.asyncQuestions), len(p.requests)
	p.mu.Unlock()
	if turn != "turn-1" || goal || compaction != nil || questions != 0 || pending != 0 {
		t.Fatalf("root state changed: turn %q goal %t compaction %v questions %d pending %d", turn, goal, compaction, questions, pending)
	}
	if err := c.Interrupt(context.Background(), a, "turn-1"); err != nil {
		t.Fatal(err)
	}
	observeUntil(t, c.handle, func(s Snapshot) bool { return s.Turn == "" })
	// An interrupt reads the goal; it pauses only one it finds active.
	if wire, err := os.ReadFile(log); err != nil || strings.Contains(string(wire), "thread/goal/set") {
		t.Fatalf("a spawned thread's goal was taken for the thread's: %v", err)
	}
}

// A spawned thread's output never counts against the notifications held while
// an answer is awaited.
func TestCodexSubagentOutputDuringAnAwaitedReply(t *testing.T) {
	c, _, _ := codexStart(t, testHost(t, func(_ *Transactions, l *Limits) { l.Events = 64 }), "codex-subagent")
	if err := c.Turn(context.Background(), codexAuthority(c), "op1", "sub-noise"); err != nil {
		t.Fatal(err)
	}
	observeUntil(t, c.handle, func(s Snapshot) bool { return s.State == "ready" && s.Turn == "" })
}

func TestCodexSubagentRequestsAreRefused(t *testing.T) {
	c, _, log := codexStart(t, testHost(t, nil), "codex-subagent")
	refused := make(chan SubagentRequest, len(codexSubagentRequests))
	p := c.handle
	p.mu.Lock()
	config := p.launch.adapter.(CodexConfig)
	config.SubagentRefused = func(kind SubagentRequest) { refused <- kind }
	p.launch.adapter = config
	p.mu.Unlock()
	if err := c.Turn(context.Background(), codexAuthority(c), "op1", "sub-requests"); err != nil {
		t.Fatal(err)
	}
	// The fixture completes the root turn once every request has an answer.
	s := observeUntil(t, c.handle, func(s Snapshot) bool { return s.Turn == "" })
	if s.State != "ready" || len(s.Pending) != 0 {
		t.Fatalf("state %q pending %d: %s", s.State, len(s.Pending), s.Failure)
	}
	wire, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	answers := map[int]int{}
	for line := range strings.Lines(string(wire)) {
		var frame struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		var id int
		if json.Unmarshal([]byte(line), &frame) != nil || frame.Method != "" || json.Unmarshal(frame.ID, &id) != nil {
			continue
		}
		request, asked := codexSubagentRequests[id]
		if !asked {
			continue
		}
		answers[id]++
		if request.result == "" && (frame.Error == nil || frame.Result != nil) || request.result != "" && (frame.Error != nil || string(frame.Result) != request.result) {
			t.Errorf("%s answered %s", request.method, line)
		}
	}
	for id, request := range codexSubagentRequests {
		if answers[id] != 1 {
			t.Errorf("%s answered %d times", request.method, answers[id])
		}
	}
	kinds := map[SubagentRequest]int{}
	for len(kinds) == 0 || len(refused) > 0 {
		kinds[<-refused]++
	}
	want := map[SubagentRequest]int{SubagentRequestCommand: 1, SubagentRequestFileChange: 1, SubagentRequestPermissions: 1, SubagentRequestElicitation: 1, SubagentRequestOther: 3}
	if !maps.Equal(kinds, want) {
		t.Fatalf("refusals heard %v, want %v", kinds, want)
	}
}

// A goal reply can ride the first frame behind it, which may be a spawned
// thread's. Dropping that frame keeps the reply.
func TestCodexSubagentFrameKeepsTheGoalReply(t *testing.T) {
	for _, awaiting := range []bool{false, true} {
		c, _, _ := codexStart(t, testHost(t, nil), "codex-normal")
		p := c.handle
		adapter := p.adapter.(*codexAdapter)
		p.mu.Lock()
		adapter.goalAwaited = codexGoalReply{mark: 7, reports: adapter.goalReports}
		adapter.awaitingReply = awaiting
		p.mu.Unlock()
		err := adapter.consume(codexappserver.Notification{
			Method: "item/started", Params: json.RawMessage(`{"threadId":"child","turnId":"child-turn"}`),
			Reply: &codexappserver.MarkedReply{Mark: 7, Result: json.RawMessage(`{"goal":{"objective":"keep","status":"active"}}`)},
		})
		p.mu.Lock()
		if err == nil && awaiting {
			adapter.awaitingReply = false
			err = adapter.drainReplyLocked()
		}
		active := adapter.goalActive
		p.mu.Unlock()
		if err != nil || !active {
			t.Fatalf("awaiting %t: goal reply lost: active %t, %v", awaiting, active, err)
		}
	}
}
