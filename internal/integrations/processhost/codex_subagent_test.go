package processhost

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strings"
	"sync/atomic"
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

// codexFixtureSubagentNoise plays a talkative spawned thread, paced by the
// client: every few frames it waits for the answer to a request of that thread,
// so that the client has read what came before, however slow it is.
func codexFixtureSubagentNoise(emit func(string, any), answered func(id int), count int) {
	for i := range count {
		emit("item/agentMessage/delta", map[string]any{"threadId": "child", "turnId": "child-turn", "delta": "output"})
		if i%16 == 15 {
			answered(9000 + i)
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
	for _, slow := range []bool{false, true} {
		t.Run(fmt.Sprintf("slow reader=%t", slow), func(t *testing.T) {
			c, _, _ := codexStart(t, testHost(t, func(_ *Transactions, l *Limits) { l.Events = 64 }), "codex-subagent")
			if slow {
				// Hold the lock the reader needs for most of the time, as a
				// loaded or race-instrumented run does.
				stop, stopped := make(chan struct{}), make(chan struct{})
				defer func() { close(stop); <-stopped }()
				go func() {
					defer close(stopped)
					for {
						select {
						case <-stop:
							return
						case <-time.After(100 * time.Microsecond):
						}
						c.handle.mu.Lock()
						time.Sleep(20 * time.Millisecond)
						c.handle.mu.Unlock()
					}
				}()
			}
			if err := c.Turn(context.Background(), codexAuthority(c), "op1", "sub-noise"); err != nil {
				t.Fatal(err)
			}
			observeUntil(t, c.handle, func(s Snapshot) bool { return s.State == "ready" && s.Turn == "" })
		})
	}
}

func TestCodexSubagentRequestsAreRefused(t *testing.T) {
	c, _, log := codexStart(t, testHost(t, nil), "codex-subagent")
	// Buffered past what is wanted, so that a repeated notice is counted.
	refused := make(chan SubagentRequest, 4*len(codexSubagentRequests))
	codexOnSubagentRefused(c, func(kind SubagentRequest) { refused <- kind })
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
	want := map[SubagentRequest]int{SubagentRequestCommand: 1, SubagentRequestFileChange: 1, SubagentRequestPermissions: 1, SubagentRequestElicitation: 1, SubagentRequestOther: 3}
	kinds := map[SubagentRequest]int{}
	deadline := time.After(5 * time.Second)
	for range codexSubagentRequests {
		select {
		case kind := <-refused:
			kinds[kind]++
		case <-deadline:
			t.Fatalf("refusals heard %v, want %v", kinds, want)
		}
	}
	if !maps.Equal(kinds, want) || len(refused) != 0 {
		t.Fatalf("refusals heard %v and %d more, want %v", kinds, len(refused), want)
	}
}

func codexOnSubagentRefused(c *CodexHandle, notice func(SubagentRequest)) {
	p := c.handle
	p.mu.Lock()
	defer p.mu.Unlock()
	config := p.launch.adapter.(CodexConfig)
	config.SubagentRefused = notice
	p.launch.adapter = config
}

// A notice that does not return, such as one waiting on a locked log, holds up
// neither the refusals nor the conversation.
func TestCodexSubagentSlowNoticeDoesNotStall(t *testing.T) {
	c, _, _ := codexStart(t, testHost(t, nil), "codex-subagent")
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	codexOnSubagentRefused(c, func(SubagentRequest) {
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
	})
	// The end of the conversation waits for a notice only so long.
	defer func() {
		stopping := time.Now()
		stopResume(t, c.handle)
		if took := time.Since(stopping); took > 2*time.Second {
			t.Errorf("stop waited %s for a notice", took)
		}
	}()
	started := time.Now()
	if err := c.Turn(context.Background(), codexAuthority(c), "op1", "sub-requests"); err != nil {
		t.Fatal(err)
	}
	s := observeUntil(t, c.handle, func(s Snapshot) bool { return s.Turn == "" })
	if took := time.Since(started); s.State != "ready" || took > time.Second {
		t.Fatalf("state %q after %s: %s", s.State, took, s.Failure)
	}
}

// The wait for notices is not part of draining the provider's output, so a slow
// notice does not mark a gap in it.
func TestCodexSubagentSlowNoticeLeavesNoStreamGap(t *testing.T) {
	c, _, _ := codexStart(t, testHost(t, func(_ *Transactions, l *Limits) { l.Grace = 200 * time.Millisecond }), "codex-subagent")
	codexOnSubagentRefused(c, func(SubagentRequest) { time.Sleep(400 * time.Millisecond) })
	if err := c.Turn(context.Background(), codexAuthority(c), "op1", "sub-requests"); err != nil {
		t.Fatal(err)
	}
	observeUntil(t, c.handle, func(s Snapshot) bool { return s.Turn == "" })
	stopResume(t, c.handle)
	events, _, err := c.Events(binding(), 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == "stream-gap" {
			t.Fatalf("stream gap: %s", event.Raw)
		}
	}
}

// A notice that ends in time has ended once the exit is published.
func TestCodexSubagentNoticeEndsBeforeTheExit(t *testing.T) {
	c, _, _ := codexStart(t, testHost(t, nil), "codex-subagent")
	var ended atomic.Int32
	codexOnSubagentRefused(c, func(SubagentRequest) {
		time.Sleep(100 * time.Millisecond)
		ended.Add(1)
	})
	if err := c.Turn(context.Background(), codexAuthority(c), "op1", "sub-requests"); err != nil {
		t.Fatal(err)
	}
	observeUntil(t, c.handle, func(s Snapshot) bool { return s.Turn == "" })
	stopResume(t, c.handle)
	if got := int(ended.Load()); got != len(codexSubagentRequests) {
		t.Fatalf("%d of %d notices ended before the exit", got, len(codexSubagentRequests))
	}
}

// A resume already names its thread, so a spawned thread's output ahead of the
// answer is not held with the thread's own.
func TestCodexSubagentOutputAheadOfTheResumeAnswer(t *testing.T) {
	old, launch, _ := codexStart(t, testHost(t, nil), "codex-resume-subagent")
	prior, err := old.Observe(launch.Binding)
	if err != nil {
		t.Fatal(err)
	}
	record := savedRecord(t, "codex", prior)
	stopResume(t, old.handle)
	h := testHost(t, func(_ *Transactions, l *Limits) { l.Events = 64 })
	launch.Binding = resumedBinding()
	launch.Binding.Host = h.instance
	c, err := h.ResumeCodex(context.Background(), launch, codexSettings(), record)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stopResume(t, c.handle) })
	waitResume(t, c.handle, func(s Snapshot) bool { return s.State == "ready" })
}

// Only thread/started names its thread in an object: another frame's extra field
// of that name does not make a spawned thread's frame the thread's own.
func TestCodexSubagentExtraThreadFieldStaysForeign(t *testing.T) {
	c, _, _ := codexStart(t, testHost(t, nil), "codex-normal")
	p := c.handle
	adapter := p.adapter.(*codexAdapter)
	p.mu.Lock()
	defer p.mu.Unlock()
	adapter.goalActive = true
	err := adapter.consumeLocked(codexappserver.Notification{Method: "thread/goal/cleared", Params: json.RawMessage(`{"threadId":"child","thread":"child"}`)})
	if err != nil || !adapter.goalActive {
		t.Fatalf("a spawned thread cleared the goal: active %t, %v", adapter.goalActive, err)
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
