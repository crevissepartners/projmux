package app

import (
	"bufio"
	"context"
	"crypto/sha1" // #nosec G505 -- RFC 6455 test handshake.
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/i18n"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexbroker"
)

type scriptedLifecycleWire struct {
	*fakeExactControlWire
	snapshots []codexappserver.LifecycleSnapshot
	errors    []error
}

func (w *scriptedLifecycleWire) ReadLifecycleSnapshot(_ context.Context, threadID string) (codexappserver.LifecycleSnapshot, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reads++
	w.operations = append(w.operations, "lifecycle-read:"+threadID)
	index := w.reads - 1
	if index < len(w.snapshots) {
		return w.snapshots[index], w.errors[index]
	}
	return codexappserver.LifecycleSnapshot{}, errors.New("unexpected lifecycle read")
}

type fakeExactControlWire struct {
	mu          sync.Mutex
	threadID    string
	turnID      string
	snapshot    codexappserver.LifecycleSnapshot
	snapshotErr error
	reads       int
	start       int
	steer       int
	interrupt   int
	responses   []json.RawMessage
	results     []any
	operations  []string
	err         error
}

func (w *fakeExactControlWire) ReadLifecycleSnapshot(_ context.Context, threadID string) (codexappserver.LifecycleSnapshot, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reads++
	w.operations = append(w.operations, "lifecycle-read:"+threadID)
	if w.snapshot != (codexappserver.LifecycleSnapshot{}) {
		return w.snapshot, w.snapshotErr
	}
	return codexappserver.LifecycleSnapshot{ThreadID: w.resultThreadID(), ThreadState: codexappserver.ThreadStateIdle}, w.snapshotErr
}
func (w *fakeExactControlWire) StartExactTurn(_ context.Context, threadID, _ string) (codexappserver.ControlResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.start++
	w.operations = append(w.operations, "turn-start:"+threadID)
	return codexappserver.ControlResult{ThreadID: w.resultThreadID(), TurnID: "turn-new"}, w.err
}
func (w *fakeExactControlWire) SteerExactTurn(_ context.Context, threadID, turnID, _ string) (codexappserver.ControlResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.steer++
	w.operations = append(w.operations, "turn-steer:"+threadID+":"+turnID)
	return codexappserver.ControlResult{ThreadID: w.resultThreadID(), TurnID: w.resultTurnID()}, w.err
}
func (w *fakeExactControlWire) InterruptExactTurn(_ context.Context, threadID, turnID string) (codexappserver.ControlResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.interrupt++
	w.operations = append(w.operations, "turn-interrupt:"+threadID+":"+turnID)
	return codexappserver.ControlResult{ThreadID: w.resultThreadID(), TurnID: w.resultTurnID()}, w.err
}
func (w *fakeExactControlWire) RespondServerRequest(_ context.Context, id json.RawMessage, result any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.responses = append(w.responses, append(json.RawMessage(nil), id...))
	w.results = append(w.results, result)
	w.operations = append(w.operations, "approval-response")
	return w.err
}
func (w *fakeExactControlWire) writes() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.start + w.steer + w.interrupt + len(w.responses)
}

func (w *fakeExactControlWire) resultThreadID() string {
	if w.threadID == "" {
		return "thread-1"
	}
	return w.threadID
}

func (w *fakeExactControlWire) resultTurnID() string {
	if w.turnID == "" {
		return "turn-1"
	}
	return w.turnID
}

func phase6Identity() codexLifecycleIdentity {
	return codexLifecycleIdentity{AgentUID: "agent-1", PaneUID: "pane-1", RuntimeID: "%7", Generation: "generation-1", ThreadID: "thread-1"}
}

func TestNativeCodexControlTimeoutRefusalText(t *testing.T) {
	err := (agentControlResponse{Code: "timeout"}).Error()
	const want = "native Codex control unavailable (timeout)"
	if err == nil || err.Error() != want {
		t.Fatalf("native Codex control refusal = %v, want %q", err, want)
	}
}

func TestExactAgentControlDeliverChoosesFromOneLifecycleRead(t *testing.T) {
	identity := phase6Identity()
	idle := codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle,
		TurnID: "turn-old", TurnState: codexappserver.TurnStateCompleted}
	active := activeWithThreadState(codexappserver.ThreadStateActive)
	for _, test := range []struct {
		name      string
		snapshot  codexappserver.LifecycleSnapshot
		wantStart int
		wantSteer int
	}{
		{name: "idle starts", snapshot: idle, wantStart: 1},
		{name: "active steers observed turn", snapshot: active, wantSteer: 1},
		{name: "system error after failed turn starts", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateSystemError, TurnID: "turn-old", TurnState: codexappserver.TurnStateFailed}, wantStart: 1},
		{name: "system error without turn starts", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateSystemError}, wantStart: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			wire := &fakeExactControlWire{snapshot: test.snapshot}
			epoch := newCodexControlEpoch(wire, identity, "epoch-1", test.snapshot, func(codexLifecycleIdentity) bool { return true })
			response := epoch.Handle(t.Context(), agentControlRequest{Operation: agentControlOpDeliver, Identity: identity, Epoch: "epoch-1", Text: "input"})
			if !response.OK || wire.reads != 1 || wire.start != test.wantStart || wire.steer != test.wantSteer || wire.writes() != 1 {
				t.Fatalf("response=%+v reads=%d start=%d steer=%d writes=%d", response, wire.reads, wire.start, wire.steer, wire.writes())
			}
		})
	}
}

func TestExactAgentControlDeliverRefusalNamesSystemErrorTurnInProgress(t *testing.T) {
	identity := phase6Identity()
	snapshot := activeWithThreadState(codexappserver.ThreadStateSystemError)
	wire := &fakeExactControlWire{snapshot: snapshot}
	epoch := newCodexControlEpoch(wire, identity, "epoch-1", snapshot, func(codexLifecycleIdentity) bool { return true })
	response := epoch.Handle(t.Context(), agentControlRequest{Operation: agentControlOpDeliver, Identity: identity, Epoch: "epoch-1", Text: "input"})
	want := "fresh exact turn state cannot take a write (thread=system-error turn=in-progress); turn write refused"
	if response.OK || response.Code != "turn-state-unavailable" || response.Message != want || wire.reads != 1 || wire.writes() != 0 {
		t.Fatalf("response=%+v reads=%d writes=%d", response, wire.reads, wire.writes())
	}
}

func TestExactAgentControlCachedSystemErrorAfterFailedTurnAdvertisesStart(t *testing.T) {
	identity := phase6Identity()
	for _, test := range []struct {
		name      string
		snapshot  codexappserver.LifecycleSnapshot
		wantStart bool
	}{
		{name: "failed turn", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateSystemError, TurnID: "turn-1", TurnState: codexappserver.TurnStateFailed}, wantStart: true},
		{name: "turn in progress", snapshot: activeWithThreadState(codexappserver.ThreadStateSystemError)},
	} {
		t.Run(test.name, func(t *testing.T) {
			epoch := newCodexControlEpoch(&fakeExactControlWire{}, identity, "epoch-1", test.snapshot, func(codexLifecycleIdentity) bool { return true })
			availability := epoch.availability()
			if availability.Start != test.wantStart || availability.Steer || availability.Interrupt {
				t.Fatalf("availability=%+v", availability)
			}
		})
	}
}

func TestExactAgentControlConsecutiveDeliveriesPassOneSecondReadFence(t *testing.T) {
	identity := phase6Identity()
	active := activeWithThreadState(codexappserver.ThreadStateActive)
	wire := &scriptedLifecycleWire{
		fakeExactControlWire: &fakeExactControlWire{},
		snapshots:            []codexappserver.LifecycleSnapshot{active, {}, active},
		errors:               []error{nil, &codexbroker.BrokerError{Refusal: codexbroker.RefusalLifecycleRetry}, nil},
	}
	epoch := newCodexControlEpoch(wire, identity, "epoch-1", active, func(codexLifecycleIdentity) bool { return true })
	waits := 0
	epoch.retryWait = func(context.Context) error { waits++; return nil }
	request := agentControlRequest{Operation: agentControlOpDeliver, Identity: identity, Epoch: "epoch-1", Text: "input"}
	first := epoch.Handle(t.Context(), request)
	second := epoch.Handle(t.Context(), request)
	if !first.OK || !second.OK || waits != 1 || wire.reads != 3 || wire.steer != 2 || wire.writes() != 2 {
		t.Fatalf("first=%+v second=%+v waits=%d reads=%d writes=%d operations=%q", first, second, waits, wire.reads, wire.writes(), wire.operations)
	}
}

func TestExactAgentControlDeliverDoesNotRetryAfterWrite(t *testing.T) {
	identity := phase6Identity()
	active := activeWithThreadState(codexappserver.ThreadStateActive)
	wire := &fakeExactControlWire{snapshot: active, err: errors.New("turn ended between read and write")}
	epoch := newCodexControlEpoch(wire, identity, "epoch-1", active, func(codexLifecycleIdentity) bool { return true })
	response := epoch.Handle(t.Context(), agentControlRequest{Operation: agentControlOpDeliver, Identity: identity, Epoch: "epoch-1", Text: "input"})
	if response.OK || response.Code != "stale-turn" || wire.reads != 1 || wire.steer != 1 || wire.writes() != 1 {
		t.Fatalf("response=%+v reads=%d writes=%d operations=%q", response, wire.reads, wire.writes(), wire.operations)
	}
}

func TestExactAgentControlLifecycleReadRefusalTokens(t *testing.T) {
	identity := phase6Identity()
	active := activeWithThreadState(codexappserver.ThreadStateActive)
	for _, refusal := range []codexbroker.Refusal{codexbroker.RefusalLifecycleRetry, codexbroker.RefusalLifecycleBusy} {
		wire := &fakeExactControlWire{snapshotErr: &codexbroker.BrokerError{Refusal: refusal}}
		epoch := newCodexControlEpoch(wire, identity, "epoch-1", active, func(codexLifecycleIdentity) bool { return true })
		response := epoch.Handle(t.Context(), agentControlRequest{Operation: agentControlOpSteer, Identity: identity, Epoch: "epoch-1", Text: "input"})
		if response.OK || response.Code != string(refusal) || wire.writes() != 0 {
			t.Fatalf("refusal=%s response=%+v writes=%d", refusal, response, wire.writes())
		}
	}
}

func TestExactAgentControlActionGenerationEpochAndTurnTable(t *testing.T) {
	identity := phase6Identity()
	for _, test := range []struct {
		name       string
		snapshot   codexappserver.LifecycleSnapshot
		request    agentControlRequest
		current    bool
		wantOK     bool
		wantReads  int
		wantWrites int
	}{
		{name: "idle exact new turn", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle, TurnID: "turn-old", TurnState: codexappserver.TurnStateCompleted}, request: agentControlRequest{Operation: agentControlOpStart, Text: "new"}, current: true, wantOK: true, wantReads: 1, wantWrites: 1},
		{name: "active exact steer", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateActive, TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress}, request: agentControlRequest{Operation: agentControlOpSteer, Text: "steer"}, current: true, wantOK: true, wantReads: 1, wantWrites: 1},
		{name: "idle steer refused", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle, TurnID: "turn-1", TurnState: codexappserver.TurnStateCompleted}, request: agentControlRequest{Operation: agentControlOpSteer, Text: "steer"}, current: true},
		{name: "old epoch", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}, request: agentControlRequest{Operation: agentControlOpStart, Epoch: "old", Text: "new"}, current: true},
		{name: "old generation", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}, request: agentControlRequest{Operation: agentControlOpStart, Text: "new", Identity: codexLifecycleIdentity{AgentUID: "agent-1", PaneUID: "pane-1", RuntimeID: "%7", Generation: "old", ThreadID: "thread-1"}}, current: true},
		{name: "other Agent", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}, request: agentControlRequest{Operation: agentControlOpStart, Text: "new", Identity: codexLifecycleIdentity{AgentUID: "agent-other", PaneUID: "pane-1", RuntimeID: "%7", Generation: "generation-1", ThreadID: "thread-1"}}, current: true},
		{name: "other Pane", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}, request: agentControlRequest{Operation: agentControlOpStart, Text: "new", Identity: codexLifecycleIdentity{AgentUID: "agent-1", PaneUID: "pane-other", RuntimeID: "%7", Generation: "generation-1", ThreadID: "thread-1"}}, current: true},
		{name: "other thread", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}, request: agentControlRequest{Operation: agentControlOpStart, Text: "new", Identity: codexLifecycleIdentity{AgentUID: "agent-1", PaneUID: "pane-1", RuntimeID: "%7", Generation: "generation-1", ThreadID: "thread-other"}}, current: true},
		{name: "binding replaced", snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}, request: agentControlRequest{Operation: agentControlOpStart, Text: "new"}, current: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			wire := &fakeExactControlWire{snapshot: test.snapshot}
			epoch := newCodexControlEpoch(wire, identity, "epoch-1", test.snapshot, func(codexLifecycleIdentity) bool { return test.current })
			request := test.request
			if request.Identity == (codexLifecycleIdentity{}) {
				request.Identity = identity
			}
			if request.Epoch == "" {
				request.Epoch = "epoch-1"
			}
			response := epoch.Handle(context.Background(), request)
			if response.OK != test.wantOK || wire.reads != test.wantReads || wire.writes() != test.wantWrites {
				t.Fatalf("response=%+v reads=%d writes=%d", response, wire.reads, wire.writes())
			}
		})
	}

	wire := &fakeExactControlWire{}
	epoch := newCodexControlEpoch(wire, identity, "epoch-1", codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateActive, TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress}, func(codexLifecycleIdentity) bool { return true })
	request := agentControlRequest{Operation: agentControlOpInterrupt, Identity: identity, Epoch: "epoch-1"}
	if first := epoch.Handle(context.Background(), request); !first.OK {
		t.Fatalf("first interrupt = %+v", first)
	}
	if second := epoch.Handle(context.Background(), request); second.OK || wire.interrupt != 1 {
		t.Fatalf("second interrupt = %+v writes=%d", second, wire.interrupt)
	}
}

func TestExactAgentControlSteerFreshLifecycleAcceptanceTable(t *testing.T) {
	identity := phase6Identity()
	active := codexappserver.LifecycleSnapshot{
		ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateActive,
		TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress,
	}
	for _, test := range []struct {
		name      string
		fresh     codexappserver.LifecycleSnapshot
		freshErr  error
		wantOK    bool
		wantCode  string
		wantSteer int
		wantOrder []string
		// wantMessage, when set, is the exact refusal line.
		wantMessage string
	}{
		{name: "same exact active", fresh: active, wantOK: true, wantSteer: 1, wantOrder: []string{"lifecycle-read:thread-1", "turn-steer:thread-1:turn-1"}},
		{name: "same exact waiting approval", fresh: activeWithThreadState(codexappserver.ThreadStateWaitingOnApproval), wantOK: true, wantSteer: 1, wantOrder: []string{"lifecycle-read:thread-1", "turn-steer:thread-1:turn-1"}},
		{name: "same exact waiting input", fresh: activeWithThreadState(codexappserver.ThreadStateWaitingOnUserInput), wantOK: true, wantSteer: 1, wantOrder: []string{"lifecycle-read:thread-1", "turn-steer:thread-1:turn-1"}},
		{name: "fresh same terminal", fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle, TurnID: "turn-1", TurnState: codexappserver.TurnStateCompleted}, wantCode: "no-active-turn", wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "fresh different active turn", fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateActive, TurnID: "turn-2", TurnState: codexappserver.TurnStateInProgress}, wantCode: "no-active-turn", wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "fresh different terminal turn", fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle, TurnID: "turn-2", TurnState: codexappserver.TurnStateInterrupted}, wantCode: "no-active-turn", wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "fresh idle before any turn", fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}, wantCode: "no-active-turn", wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "fresh read error", freshErr: errors.New("private upstream detail"), wantCode: "turn-state-unavailable", wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "fresh wrong thread", fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-other", ThreadState: codexappserver.ThreadStateActive, TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress}, wantCode: "turn-state-unavailable", wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "fresh malformed state", fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle, TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress}, wantCode: "turn-state-unavailable", wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "fresh system error failed turn", fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateSystemError, TurnID: "turn-1", TurnState: codexappserver.TurnStateFailed}, wantCode: "turn-state-unavailable", wantOrder: []string{"lifecycle-read:thread-1"}, wantMessage: "fresh exact turn state cannot take a write (thread=system-error turn=failed); steer write refused"},
		{name: "fresh system error without turn", fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateSystemError}, wantCode: "turn-state-unavailable", wantOrder: []string{"lifecycle-read:thread-1"}, wantMessage: "fresh exact turn state cannot take a write (thread=system-error turn=none); steer write refused"},
	} {
		t.Run(test.name, func(t *testing.T) {
			wire := &fakeExactControlWire{snapshot: test.fresh, snapshotErr: test.freshErr}
			epoch := newCodexControlEpoch(wire, identity, "epoch-1", active, func(codexLifecycleIdentity) bool { return true })
			response := epoch.Handle(context.Background(), agentControlRequest{
				Operation: agentControlOpSteer, Identity: identity, Epoch: "epoch-1", Text: "private steer payload",
			})
			if response.OK != test.wantOK || response.Code != test.wantCode || wire.reads != 1 || wire.steer != test.wantSteer || !slices.Equal(wire.operations, test.wantOrder) {
				t.Fatalf("response=%+v reads=%d steer=%d order=%q", response, wire.reads, wire.steer, wire.operations)
			}
			if wire.start != 0 || wire.interrupt != 0 || len(wire.responses) != 0 || strings.Contains(response.Message, "private") || strings.Contains(strings.Join(wire.operations, " "), "private") {
				t.Fatalf("unexpected mutation or private detail: response=%+v wire=%+v", response, wire)
			}
			if test.wantMessage != "" && response.Message != test.wantMessage {
				t.Fatalf("message=%q want %q", response.Message, test.wantMessage)
			}
			if response.OK && (response.Acceptance != agentControlAcceptanceProvider || response.Delivery != agentControlDeliveryUnconfirmed) {
				t.Fatalf("success receipt=%+v", response)
			}
			if !response.OK && (response.Acceptance != "" || response.Delivery != "") {
				t.Fatalf("refusal fabricated receipt=%+v", response)
			}
		})
	}
}

func TestExactAgentControlSteerDifferentTurnReconcilesWithoutRetargetingCurrentRequest(t *testing.T) {
	identity := phase6Identity()
	cached := activeWithThreadState(codexappserver.ThreadStateActive)
	fresh := codexappserver.LifecycleSnapshot{
		ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateActive,
		TurnID: "turn-2", TurnState: codexappserver.TurnStateInProgress,
	}
	wire := &fakeExactControlWire{snapshot: fresh, turnID: "turn-2"}
	epoch := newCodexControlEpoch(wire, identity, "epoch-1", cached, func(codexLifecycleIdentity) bool { return true })
	request := agentControlRequest{Operation: agentControlOpSteer, Identity: identity, Epoch: "epoch-1", Text: "steer"}
	first := epoch.Handle(context.Background(), request)
	if first.OK || first.Code != "no-active-turn" || wire.steer != 0 || !slices.Equal(wire.operations, []string{"lifecycle-read:thread-1"}) {
		t.Fatalf("different-turn request retargeted: response=%+v operations=%q", first, wire.operations)
	}
	second := epoch.Handle(context.Background(), request)
	if !second.OK || wire.steer != 1 || !slices.Equal(wire.operations, []string{"lifecycle-read:thread-1", "lifecycle-read:thread-1", "turn-steer:thread-1:turn-2"}) {
		t.Fatalf("explicit retry did not use reconciled exact turn: response=%+v operations=%q", second, wire.operations)
	}
}

func TestExactAgentControlSteerPostReadFenceMismatchIsTurnStateUnavailable(t *testing.T) {
	identity := phase6Identity()
	currentCalls := 0
	active := activeWithThreadState(codexappserver.ThreadStateActive)
	wire := &fakeExactControlWire{snapshot: active}
	epoch := newCodexControlEpoch(wire, identity, "epoch-1", active, func(codexLifecycleIdentity) bool {
		currentCalls++
		return currentCalls == 1
	})
	response := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpSteer, Identity: identity, Epoch: "epoch-1", Text: "steer"})
	if response.OK || response.Code != "turn-state-unavailable" || currentCalls != 2 || wire.reads != 1 || wire.writes() != 0 || !slices.Equal(wire.operations, []string{"lifecycle-read:thread-1"}) {
		t.Fatalf("response=%+v current-calls=%d reads=%d writes=%d order=%q", response, currentCalls, wire.reads, wire.writes(), wire.operations)
	}
}

func TestExactAgentControlSteerOldOrCrossEpochReadsAndWritesZero(t *testing.T) {
	identity := phase6Identity()
	active := activeWithThreadState(codexappserver.ThreadStateActive)
	for _, test := range []struct {
		name    string
		request agentControlRequest
	}{
		{name: "old control epoch", request: agentControlRequest{Operation: agentControlOpSteer, Identity: identity, Epoch: "epoch-old", Text: "steer"}},
		{name: "cross Agent", request: agentControlRequest{Operation: agentControlOpSteer, Identity: codexLifecycleIdentity{AgentUID: "agent-other", PaneUID: identity.PaneUID, RuntimeID: identity.RuntimeID, Generation: identity.Generation, ThreadID: identity.ThreadID}, Epoch: "epoch-1", Text: "steer"}},
		{name: "cross Pane", request: agentControlRequest{Operation: agentControlOpSteer, Identity: codexLifecycleIdentity{AgentUID: identity.AgentUID, PaneUID: "pane-other", RuntimeID: identity.RuntimeID, Generation: identity.Generation, ThreadID: identity.ThreadID}, Epoch: "epoch-1", Text: "steer"}},
		{name: "cross runtime", request: agentControlRequest{Operation: agentControlOpSteer, Identity: codexLifecycleIdentity{AgentUID: identity.AgentUID, PaneUID: identity.PaneUID, RuntimeID: "%8", Generation: identity.Generation, ThreadID: identity.ThreadID}, Epoch: "epoch-1", Text: "steer"}},
		{name: "cross generation", request: agentControlRequest{Operation: agentControlOpSteer, Identity: codexLifecycleIdentity{AgentUID: identity.AgentUID, PaneUID: identity.PaneUID, RuntimeID: identity.RuntimeID, Generation: "generation-other", ThreadID: identity.ThreadID}, Epoch: "epoch-1", Text: "steer"}},
		{name: "cross thread", request: agentControlRequest{Operation: agentControlOpSteer, Identity: codexLifecycleIdentity{AgentUID: identity.AgentUID, PaneUID: identity.PaneUID, RuntimeID: identity.RuntimeID, Generation: identity.Generation, ThreadID: "thread-other"}, Epoch: "epoch-1", Text: "steer"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			wire := &fakeExactControlWire{snapshot: active}
			epoch := newCodexControlEpoch(wire, identity, "epoch-1", active, func(codexLifecycleIdentity) bool { return true })
			response := epoch.Handle(context.Background(), test.request)
			if response.OK || response.Code != "stale-epoch" || wire.reads != 0 || wire.writes() != 0 || len(wire.operations) != 0 {
				t.Fatalf("response=%+v reads=%d writes=%d operations=%q", response, wire.reads, wire.writes(), wire.operations)
			}
		})
	}
}

func TestBodyFreeSteerSuccessIsProviderAcceptanceWithDeliveryUnconfirmed(t *testing.T) {
	identity := phase6Identity()
	active := activeWithThreadState(codexappserver.ThreadStateActive)
	// fakeExactControlWire returns only ControlResult identity after a nil
	// turn/steer error, matching the provider's body-free success response.
	wire := &fakeExactControlWire{snapshot: active}
	epoch := newCodexControlEpoch(wire, identity, "epoch-1", active, func(codexLifecycleIdentity) bool { return true })
	response := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpSteer, Identity: identity, Epoch: "epoch-1", Text: "steer"})
	if !response.OK || response.Acceptance != "provider" || response.Delivery != "unconfirmed" || wire.steer != 1 {
		t.Fatalf("body-free success receipt=%+v steer-writes=%d", response, wire.steer)
	}
	payload, err := json.Marshal(response)
	if err != nil || !strings.Contains(string(payload), `"acceptance":"provider"`) || !strings.Contains(string(payload), `"delivery":"unconfirmed"`) || strings.Contains(string(payload), `"delivery":"confirmed"`) {
		t.Fatalf("structured body-free receipt=%s err=%v", payload, err)
	}
}

func TestExactAgentControlStartFreshLifecycleAdmissionTable(t *testing.T) {
	identity := phase6Identity()
	active := codexappserver.LifecycleSnapshot{
		ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateActive,
		TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress,
	}
	idle := codexappserver.LifecycleSnapshot{
		ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle,
		TurnID: "turn-old", TurnState: codexappserver.TurnStateCompleted,
	}
	for _, test := range []struct {
		name       string
		cached     codexappserver.LifecycleSnapshot
		fresh      codexappserver.LifecycleSnapshot
		freshErr   error
		wantOK     bool
		wantCode   string
		wantReads  int
		wantStarts int
		wantOrder  []string
		// wantMessage lists substrings a refusal line must carry.
		wantMessage []string
	}{
		{name: "cached active fresh same active", cached: active, fresh: active, wantCode: "turn-in-progress", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "cached active fresh later active", cached: active, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateActive, TurnID: "turn-later", TurnState: codexappserver.TurnStateInProgress}, wantCode: "turn-in-progress", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "cached idle fresh later active", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateWaitingOnApproval, TurnID: "turn-later", TurnState: codexappserver.TurnStateInProgress}, wantCode: "turn-in-progress", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "cached idle fresh waiting on input", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateWaitingOnUserInput, TurnID: "turn-later", TurnState: codexappserver.TurnStateInProgress}, wantCode: "turn-in-progress", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "cached active fresh same terminal", cached: active, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle, TurnID: "turn-1", TurnState: codexappserver.TurnStateCompleted}, wantOK: true, wantReads: 1, wantStarts: 1, wantOrder: []string{"lifecycle-read:thread-1", "turn-start:thread-1"}},
		{name: "cached active fresh later terminal", cached: active, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle, TurnID: "turn-later", TurnState: codexappserver.TurnStateInterrupted}, wantOK: true, wantReads: 1, wantStarts: 1, wantOrder: []string{"lifecycle-read:thread-1", "turn-start:thread-1"}},
		{name: "cached idle fresh failed terminal", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle, TurnID: "turn-later", TurnState: codexappserver.TurnStateFailed}, wantOK: true, wantReads: 1, wantStarts: 1, wantOrder: []string{"lifecycle-read:thread-1", "turn-start:thread-1"}},
		{name: "cached active fresh never started", cached: active, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}, wantOK: true, wantReads: 1, wantStarts: 1, wantOrder: []string{"lifecycle-read:thread-1", "turn-start:thread-1"}},
		{name: "fresh read error", cached: idle, freshErr: errors.New("private provider detail"), wantCode: "turn-state-unavailable", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}, wantMessage: []string{"fresh exact turn state is unavailable; new turn write refused"}},
		{name: "fresh read timeout", cached: idle, freshErr: context.DeadlineExceeded, wantCode: "turn-state-unavailable", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}, wantMessage: []string{"fresh exact turn state is unavailable; new turn write refused"}},
		{name: "fresh wrong thread", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-other", ThreadState: codexappserver.ThreadStateIdle}, wantCode: "turn-state-unavailable", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}, wantMessage: []string{"returned a different thread; new turn write refused"}},
		{name: "fresh active without turn", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateActive, TurnState: codexappserver.TurnStateInProgress}, wantCode: "turn-state-unavailable", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "fresh idle with active turn", cached: idle, fresh: activeWithThreadState(codexappserver.ThreadStateIdle), wantCode: "turn-state-unavailable", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}, wantMessage: []string{"cannot take a write (thread=idle turn=in-progress); new turn write refused"}},
		{name: "fresh active with terminal turn", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateActive, TurnID: "turn-1", TurnState: codexappserver.TurnStateCompleted}, wantCode: "turn-state-unavailable", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}},
		{name: "fresh terminal without turn", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle, TurnState: codexappserver.TurnStateCompleted}, wantCode: "turn-state-unavailable", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}, wantMessage: []string{"thread=idle turn=completed"}},
		{name: "fresh system error", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateSystemError}, wantOK: true, wantReads: 1, wantStarts: 1, wantOrder: []string{"lifecycle-read:thread-1", "turn-start:thread-1"}},
		{name: "fresh system error failed turn", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateSystemError, TurnID: "turn-later", TurnState: codexappserver.TurnStateFailed}, wantOK: true, wantReads: 1, wantStarts: 1, wantOrder: []string{"lifecycle-read:thread-1", "turn-start:thread-1"}},
		{name: "fresh system error completed turn", cached: active, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateSystemError, TurnID: "turn-1", TurnState: codexappserver.TurnStateCompleted}, wantOK: true, wantReads: 1, wantStarts: 1, wantOrder: []string{"lifecycle-read:thread-1", "turn-start:thread-1"}},
		{name: "fresh system error interrupted turn", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateSystemError, TurnID: "turn-later", TurnState: codexappserver.TurnStateInterrupted}, wantOK: true, wantReads: 1, wantStarts: 1, wantOrder: []string{"lifecycle-read:thread-1", "turn-start:thread-1"}},
		{name: "fresh system error in progress turn", cached: idle, fresh: activeWithThreadState(codexappserver.ThreadStateSystemError), wantCode: "turn-state-unavailable", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}, wantMessage: []string{"system-error", "in-progress", "; new turn write refused"}},
		{name: "fresh unrecognized states", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: "private-thread-state", TurnID: "turn-later", TurnState: "private-turn-state"}, wantCode: "turn-state-unavailable", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}, wantMessage: []string{"(thread=unknown turn=unknown)"}},
		{name: "fresh not loaded without turn", cached: idle, fresh: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateNotLoaded}, wantCode: "turn-state-unavailable", wantReads: 1, wantOrder: []string{"lifecycle-read:thread-1"}, wantMessage: []string{"(thread=not-loaded turn=none)"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			wire := &fakeExactControlWire{snapshot: test.fresh, snapshotErr: test.freshErr}
			epoch := newCodexControlEpoch(wire, identity, "epoch-1", test.cached, func(codexLifecycleIdentity) bool { return true })
			response := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpStart, Identity: identity, Epoch: "epoch-1", Text: "private prompt"})
			if response.OK != test.wantOK || response.Code != test.wantCode || wire.reads != test.wantReads || wire.start != test.wantStarts || !slices.Equal(wire.operations, test.wantOrder) {
				t.Fatalf("response=%+v reads=%d starts=%d order=%q", response, wire.reads, wire.start, wire.operations)
			}
			if wire.steer != 0 || wire.interrupt != 0 || len(wire.responses) != 0 || strings.Contains(response.Message, "private") || strings.Contains(strings.Join(wire.operations, " "), "private") {
				t.Fatalf("unexpected mutation or private detail: response=%+v wire=%+v", response, wire)
			}
			for _, want := range test.wantMessage {
				if !strings.Contains(response.Message, want) {
					t.Fatalf("message %q lacks %q", response.Message, want)
				}
			}
		})
	}
}

func activeWithThreadState(state codexappserver.ThreadState) codexappserver.LifecycleSnapshot {
	return codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: state, TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress}
}

func TestExactAgentControlStartRechecksBindingAfterFreshLifecycleRead(t *testing.T) {
	identity := phase6Identity()
	currentCalls := 0
	wire := &fakeExactControlWire{snapshot: codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle, TurnID: "turn-old", TurnState: codexappserver.TurnStateCompleted}}
	epoch := newCodexControlEpoch(wire, identity, "epoch-1", codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateActive, TurnID: "turn-old", TurnState: codexappserver.TurnStateInProgress}, func(codexLifecycleIdentity) bool {
		currentCalls++
		return currentCalls == 1
	})
	response := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpStart, Identity: identity, Epoch: "epoch-1", Text: "new"})
	if response.OK || response.Code != "stale-binding" || wire.reads != 1 || wire.writes() != 0 || !slices.Equal(wire.operations, []string{"lifecycle-read:thread-1"}) {
		t.Fatalf("response=%+v current-calls=%d reads=%d writes=%d order=%q", response, currentCalls, wire.reads, wire.writes(), wire.operations)
	}
}

func TestExactAgentControlFreshTerminalReconcileClearsCachedApproval(t *testing.T) {
	identity := phase6Identity()
	wire := &fakeExactControlWire{snapshot: codexappserver.LifecycleSnapshot{
		ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle,
		TurnID: "turn-1", TurnState: codexappserver.TurnStateCompleted,
	}}
	epoch := newCodexControlEpoch(wire, identity, "epoch-1", codexappserver.LifecycleSnapshot{
		ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateWaitingOnApproval,
		TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress,
	}, func(codexLifecycleIdentity) bool { return true })
	approval := codexappserver.Notification{
		Method: "item/commandExecution/requestApproval", RequestID: "7", RawRequestID: json.RawMessage(`7`),
		Params: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"command":"old","cwd":"/work","availableDecisions":["accept"]}`),
	}
	if err := epoch.ApplyNotification(approval); err != nil || !epoch.HasActionableRequest("7") {
		t.Fatalf("seed cached approval: actionable=%v err=%v", epoch.HasActionableRequest("7"), err)
	}
	start := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpStart, Identity: identity, Epoch: "epoch-1", Text: "new"})
	if !start.OK || wire.reads != 1 || wire.writes() != 1 || epoch.HasActionableRequest("7") {
		t.Fatalf("start=%+v reads=%d writes=%d cached-approval=%v", start, wire.reads, wire.writes(), epoch.HasActionableRequest("7"))
	}
	review := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpReview, Identity: identity, Epoch: "epoch-1", RequestKey: "7", Decision: "accept"})
	if review.OK || wire.writes() != 1 {
		t.Fatalf("stale approval survived reconcile: response=%+v writes=%d", review, wire.writes())
	}
}

func TestApprovalResponseOnceRawIDCollisionResolutionAndReconnect(t *testing.T) {
	identity := phase6Identity()
	newEpoch := func(wire *fakeExactControlWire) *codexControlEpoch {
		return newCodexControlEpoch(wire, identity, "epoch-1", codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateWaitingOnApproval, TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress}, func(codexLifecycleIdentity) bool { return true })
	}
	request := func(raw string) codexappserver.Notification {
		return codexappserver.Notification{Method: "item/commandExecution/requestApproval", RequestID: "7", RawRequestID: json.RawMessage(raw), Params: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"command":"make test","cwd":"/work","availableDecisions":["accept","decline","cancel"]}`)}
	}

	wire := &fakeExactControlWire{}
	epoch := newEpoch(wire)
	if err := epoch.ApplyNotification(request(`7`)); err != nil {
		t.Fatal(err)
	}
	if err := epoch.ApplyNotification(request(`7`)); err != nil {
		t.Fatal(err)
	}
	review := agentControlRequest{Operation: agentControlOpReview, Identity: identity, Epoch: "epoch-1", RequestKey: "7", Decision: "accept"}
	var wg sync.WaitGroup
	responses := make(chan agentControlResponse, 2)
	for range 2 {
		wg.Go(func() { ; responses <- epoch.Handle(context.Background(), review) })
	}
	wg.Wait()
	close(responses)
	ok := 0
	for response := range responses {
		if response.OK {
			ok++
		}
	}
	if ok != 1 || len(wire.responses) != 1 || string(wire.responses[0]) != "7" {
		t.Fatalf("ok=%d raw=%q writes=%d", ok, wire.responses, len(wire.responses))
	}

	wire = &fakeExactControlWire{}
	epoch = newEpoch(wire)
	_ = epoch.ApplyNotification(request(`7`))
	_ = epoch.ApplyNotification(request(`"7"`))
	if response := epoch.Handle(context.Background(), review); response.OK || wire.writes() != 0 {
		t.Fatalf("raw-id collision response=%+v writes=%d", response, wire.writes())
	}

	wire = &fakeExactControlWire{}
	epoch = newEpoch(wire)
	first := request(`7`)
	conflicting := request(`7`)
	conflicting.Params = json.RawMessage(`{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"command":"make test","cwd":"/work","approvalId":"changed","availableDecisions":["accept","decline","cancel"]}`)
	if err := epoch.ApplyNotification(first); err != nil {
		t.Fatal(err)
	}
	if err := epoch.ApplyNotification(conflicting); err != nil {
		t.Fatal(err)
	}
	if err := epoch.ApplyNotification(first); err != nil {
		t.Fatal(err)
	}
	if response := epoch.Handle(context.Background(), review); response.OK || wire.writes() != 0 {
		t.Fatalf("conflicting reused raw id response=%+v writes=%d", response, wire.writes())
	}

	wire = &fakeExactControlWire{}
	epoch = newEpoch(wire)
	_ = epoch.ApplyNotification(request(`7`))
	resolved := codexappserver.Notification{Method: "serverRequest/resolved", Params: json.RawMessage(`{"threadId":"thread-1","requestId":7}`)}
	if err := epoch.ApplyNotification(resolved); err != nil {
		t.Fatal(err)
	}
	if response := epoch.Handle(context.Background(), review); response.OK || wire.writes() != 0 {
		t.Fatalf("resolved response=%+v writes=%d", response, wire.writes())
	}
	epoch.Revoke()
	if response := epoch.Handle(context.Background(), review); response.OK || wire.writes() != 0 {
		t.Fatalf("reconnected response=%+v writes=%d", response, wire.writes())
	}
}

func TestExactAgentControlTransportPathAndCollisionSafety(t *testing.T) {
	identity := phase6Identity()
	endpoint := phase6CLIEndpoint()
	shortRoot, err := os.MkdirTemp("/tmp", "p6-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortRoot) })
	path, err := agentControlSocketPath(shortRoot, endpoint, identity)
	if err != nil {
		t.Fatal(err)
	}
	newActivation := identity
	newActivation.Generation = "generation-2"
	activationPath, err := agentControlSocketPath(shortRoot, endpoint, newActivation)
	if err != nil {
		t.Fatal(err)
	}
	if activationPath != path {
		t.Fatalf("Pane activation generation retargeted durable endpoint: got %q want %q", activationPath, path)
	}
	newEndpoint := endpoint
	newEndpoint.EndpointGenerationID = "endpoint-generation-2"
	endpointPath, err := agentControlSocketPath(shortRoot, newEndpoint, identity)
	if err != nil {
		t.Fatal(err)
	}
	if endpointPath == path {
		t.Fatalf("different durable endpoint generations collided at %q", path)
	}
	if filepath.Ext(path) != ".sock" || strings.Contains(path, identity.AgentUID) {
		t.Fatalf("socket path is not content-free: %q", path)
	}
	long := filepath.Join("/", strings.Repeat("long", 40))
	if _, err := agentControlSocketPath(long, endpoint, identity); err == nil {
		t.Fatal("overlong state path selected TMPDIR-dependent fallback")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "target"), path); err != nil {
		t.Fatal(err)
	}
	if err := prepareAgentControlSocket(path); err == nil {
		t.Fatal("symlink collision was removed or accepted")
	}
}

func TestExactAgentControlTransportEpochAndFrameBoundaries(t *testing.T) {
	shortRoot, err := os.MkdirTemp("/tmp", "p6-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortRoot) })
	identity := phase6Identity()
	endpoint := phase6CLIEndpoint()
	wire := &fakeExactControlWire{}
	epoch := newCodexControlEpoch(wire, identity, "epoch-1", codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}, func(codexLifecycleIdentity) bool { return true })
	server, err := startCodexControlServer(shortRoot, endpoint, epoch)
	if errors.Is(err, syscall.EPERM) {
		t.Skip("Unix sockets are unavailable in this sandbox")
	}
	if err != nil {
		t.Fatal(err)
	}
	path := server.path
	if info, statErr := os.Stat(filepath.Dir(path)); statErr != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("control dir mode info=%v err=%v", info, statErr)
	}
	if info, statErr := os.Stat(path); statErr != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("control socket mode info=%v err=%v", info, statErr)
	}
	if err := prepareAgentControlSocket(path); err == nil {
		t.Fatal("active control endpoint collision accepted")
	}
	request := agentControlRequest{Operation: agentControlOpStart, Identity: identity, Epoch: "old", Text: "exact text"}
	if response, err := callCodexControl(context.Background(), shortRoot, endpoint, identity, request); err != nil || response.OK || wire.writes() != 0 {
		t.Fatalf("stale transport response=%+v err=%v writes=%d", response, err, wire.writes())
	}
	request.Epoch = "epoch-1"
	if response, err := callCodexControl(context.Background(), shortRoot, endpoint, identity, request); err != nil || !response.OK || wire.writes() != 1 {
		t.Fatalf("exact transport response=%+v err=%v writes=%d", response, err, wire.writes())
	}
	for _, frame := range [][]byte{
		append([]byte(`{"operation":"status"}`), []byte(` {}`)...),
		[]byte(strings.Repeat("x", agentControlMaxFrame+1)),
	} {
		conn, dialErr := net.Dial("unix", path)
		if dialErr != nil {
			t.Fatal(dialErr)
		}
		_, _ = conn.Write(frame)
		if unixConn, ok := conn.(*net.UnixConn); ok {
			_ = unixConn.CloseWrite()
		}
		var refused agentControlResponse
		decodeErr := json.NewDecoder(conn).Decode(&refused)
		_ = conn.Close()
		if decodeErr != nil || refused.OK || refused.Code != "invalid-frame" || wire.writes() != 1 {
			t.Fatalf("bad frame response=%+v err=%v writes=%d", refused, decodeErr, wire.writes())
		}
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("epoch exit left endpoint: %v", err)
	}
	if _, err := callCodexControl(context.Background(), shortRoot, endpoint, identity, request); err == nil || wire.writes() != 1 {
		t.Fatalf("closed epoch accepted request: err=%v writes=%d", err, wire.writes())
	}
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	_ = stale.Close()
	if err := prepareAgentControlSocket(path); err != nil {
		t.Fatalf("owned stale endpoint was not cleaned: %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale endpoint remains: %v", err)
	}
}

func TestApprovalDetailIsBoundedAndTerminalSafe(t *testing.T) {
	private := "secret\n\x1b[31m" + strings.Repeat("x", 400)
	label := approvalDetailLabel(agentPendingApproval{Kind: codexappserver.ApprovalCommand, RequestID: "r", ThreadID: "t", TurnID: "u", ItemID: "i", Command: private, CWD: private})
	if strings.ContainsAny(label, "\n\r\x1b") || len([]rune(label)) > 700 || !strings.Contains(label, "[truncated]") {
		t.Fatalf("unsafe detail label len=%d: %q", len([]rune(label)), label)
	}
	wire := &fakeExactControlWire{err: errors.New(private)}
	epoch := newCodexControlEpoch(wire, phase6Identity(), "epoch-1", codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}, func(codexLifecycleIdentity) bool { return true })
	response := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpStart, Identity: phase6Identity(), Epoch: "epoch-1", Text: private})
	if strings.Contains(response.Message, "secret") {
		t.Fatalf("contentful provider error escaped control response: %+v", response)
	}
	controls := strings.Repeat("\x00\x01\x02\x1b", 100)
	if got := safeApprovalDetail(controls); len([]rune(got)) > 340 || strings.ContainsAny(got, "\x00\x01\x02\x1b") {
		t.Fatalf("post-escape bound failed len=%d value=%q", len([]rune(got)), got)
	}
}

func TestApprovalDecisionRowsCarryBoundedSafeTargetAndEffect(t *testing.T) {
	private := "run\n\x1b[31m" + strings.Repeat("x", 400)
	rows := []struct {
		pending  agentPendingApproval
		decision codexappserver.ApprovalDecision
		want     []string
	}{
		{agentPendingApproval{Kind: codexappserver.ApprovalCommand, Command: private, CWD: "/work", NetworkProtocol: "https", NetworkHost: "example.test"}, codexappserver.DecisionAccept, []string{"Allow once", "command=", "cwd=", "network="}},
		{agentPendingApproval{Kind: codexappserver.ApprovalFileChange, ItemID: "item-1", Reason: private}, codexappserver.DecisionDecline, []string{"Decline", "item=", "reason="}},
		{agentPendingApproval{Kind: codexappserver.ApprovalPermissions, RequestCWD: "/work", Permissions: json.RawMessage(`{"network":{"enabled":true}}`)}, codexappserver.DecisionGrantTurn, []string{"scope=turn", "strictAutoReview=null", "cwd=", "permissions="}},
	}
	for _, row := range rows {
		label := approvalDecisionLabelLocale(i18n.FallbackLocale, row.pending, row.decision)
		if strings.ContainsAny(label, "\n\r\x1b") || len([]rune(label)) > 900 {
			t.Fatalf("unsafe actionable label len=%d: %q", len([]rune(label)), label)
		}
		for _, want := range row.want {
			if !strings.Contains(label, want) {
				t.Fatalf("label %q missing %q", label, want)
			}
		}
	}
}

func TestApprovalAvailabilityProjectionIsResponderOrFocusOnly(t *testing.T) {
	projection := codexLifecycleProjection{Notices: []codexLifecycleNotice{{Category: "approval_required"}, {Category: "response_complete"}}}
	markCodexApprovalAvailability(&projection, false)
	if projection.Notices[0].ResponderAvailable || projection.Notices[1].ResponderAvailable {
		t.Fatalf("unavailable projection = %#v", projection.Notices)
	}
	markCodexApprovalAvailability(&projection, true)
	if !projection.Notices[0].ResponderAvailable || projection.Notices[1].ResponderAvailable {
		t.Fatalf("available projection = %#v", projection.Notices)
	}
}

func TestExactAgentControlRejectsEmptyTextBeforeWire(t *testing.T) {
	for _, operation := range []string{agentControlOpStart, agentControlOpSteer} {
		wire := &fakeExactControlWire{}
		snapshot := codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}
		if operation == agentControlOpSteer {
			snapshot = codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateActive, TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress}
		}
		epoch := newCodexControlEpoch(wire, phase6Identity(), "epoch-1", snapshot, func(codexLifecycleIdentity) bool { return true })
		response := epoch.Handle(context.Background(), agentControlRequest{Operation: operation, Identity: phase6Identity(), Epoch: "epoch-1", Text: " \t\n"})
		if response.OK || wire.writes() != 0 {
			t.Fatalf("operation=%s response=%+v writes=%d", operation, response, wire.writes())
		}
	}
}

func TestLostSnapshotApprovalEnvelopeIsFocusOnlyAndWritesZero(t *testing.T) {
	wire := &fakeExactControlWire{}
	epoch := newCodexControlEpoch(wire, phase6Identity(), "epoch-1", codexappserver.LifecycleSnapshot{
		ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateWaitingOnApproval,
		TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress,
	}, func(codexLifecycleIdentity) bool { return true })
	identity := phase6Identity()
	list := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpApprovals, Identity: identity, Epoch: "epoch-1"})
	if !list.OK || list.Availability.Review || len(list.Approvals) != 0 {
		t.Fatalf("lost-envelope availability = %+v", list)
	}
	review := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpReview, Identity: identity, Epoch: "epoch-1", RequestKey: "7", Decision: "accept"})
	if review.OK || wire.writes() != 0 {
		t.Fatalf("lost-envelope review=%+v writes=%d", review, wire.writes())
	}
}

func TestIncompleteApprovalEnvelopeKeepsFocusFallbackAndWritesZero(t *testing.T) {
	wire := &fakeExactControlWire{}
	epoch := newCodexControlEpoch(wire, phase6Identity(), "epoch-1", codexappserver.LifecycleSnapshot{
		ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateWaitingOnApproval,
		TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress,
	}, func(codexLifecycleIdentity) bool { return true })
	notification := codexappserver.Notification{
		Method: "item/permissions/requestApproval", RequestID: "lost-envelope", RawRequestID: json.RawMessage(`"lost-envelope"`),
		Params: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1"}`),
	}
	if err := epoch.ApplyNotification(notification); err != nil {
		t.Fatalf("incomplete responder envelope invalidated lifecycle fallback: %v", err)
	}
	if epoch.HasActionableRequest("lost-envelope") || epoch.availability().Review {
		t.Fatal("incomplete responder envelope became actionable")
	}
	response := epoch.Handle(context.Background(), agentControlRequest{
		Operation: agentControlOpReview, Identity: phase6Identity(), Epoch: "epoch-1",
		RequestKey: "lost-envelope", Decision: "grant-turn",
	})
	if response.OK || wire.writes() != 0 {
		t.Fatalf("incomplete responder response=%+v writes=%d", response, wire.writes())
	}
}

func TestUnsafeApprovalDecisionTableWritesZero(t *testing.T) {
	for _, test := range []struct {
		name     string
		method   string
		params   string
		decision string
	}{
		{name: "session command", method: "item/commandExecution/requestApproval", params: `{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"command":"x","availableDecisions":["acceptForSession"]}`, decision: "acceptForSession"},
		{name: "execpolicy amendment", method: "item/commandExecution/requestApproval", params: `{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"command":"x","availableDecisions":["acceptWithExecpolicyAmendment"]}`, decision: "acceptWithExecpolicyAmendment"},
		{name: "network amendment", method: "item/commandExecution/requestApproval", params: `{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"command":"x","availableDecisions":[{"applyNetworkPolicyAmendment":{"network_policy_amendment":{"host":"example.test","action":"allow"}}}]}`, decision: "applyNetworkPolicyAmendment"},
		{name: "additional permissions accept", method: "item/commandExecution/requestApproval", params: `{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"command":"x","additionalPermissions":{"network":{"enabled":true}},"availableDecisions":["accept"]}`, decision: "accept"},
		{name: "invalid network accept", method: "item/commandExecution/requestApproval", params: `{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"command":"x","networkApprovalContext":{"host":"example.test","protocol":"future"},"availableDecisions":["accept"]}`, decision: "accept"},
		{name: "unstable grantRoot accept", method: "item/fileChange/requestApproval", params: `{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"grantRoot":"/root"}`, decision: "accept"},
		{name: "empty permission grant", method: "item/permissions/requestApproval", params: `{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"cwd":"/work","permissions":{}}`, decision: "grant-turn"},
		{name: "synthetic permission denial", method: "item/permissions/requestApproval", params: `{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"cwd":"/work","permissions":{"network":{"enabled":true}}}`, decision: "decline"},
	} {
		t.Run(test.name, func(t *testing.T) {
			wire := &fakeExactControlWire{}
			epoch := newCodexControlEpoch(wire, phase6Identity(), "epoch-1", codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateWaitingOnApproval, TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress}, func(codexLifecycleIdentity) bool { return true })
			n := codexappserver.Notification{Method: test.method, RequestID: "31", RawRequestID: json.RawMessage(`31`), Params: json.RawMessage(test.params)}
			if err := epoch.ApplyNotification(n); err != nil {
				t.Fatal(err)
			}
			response := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpReview, Identity: phase6Identity(), Epoch: "epoch-1", RequestKey: "31", Decision: test.decision})
			if response.OK || wire.writes() != 0 {
				t.Fatalf("response=%+v writes=%d", response, wire.writes())
			}
		})
	}
}

func TestApprovalCancelImmediatelyMakesExactTurnNonMutable(t *testing.T) {
	wire := &fakeExactControlWire{}
	epoch := newCodexControlEpoch(wire, phase6Identity(), "epoch-1", codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateWaitingOnApproval, TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress}, func(codexLifecycleIdentity) bool { return true })
	n := codexappserver.Notification{Method: "item/commandExecution/requestApproval", RequestID: "41", RawRequestID: json.RawMessage(`41`), Params: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,"command":"x","availableDecisions":["cancel"]}`)}
	if err := epoch.ApplyNotification(n); err != nil {
		t.Fatal(err)
	}
	identity := phase6Identity()
	if response := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpReview, Identity: identity, Epoch: "epoch-1", RequestKey: "41", Decision: "cancel"}); !response.OK {
		t.Fatalf("cancel response=%+v", response)
	}
	if response := epoch.Handle(context.Background(), agentControlRequest{Operation: agentControlOpSteer, Identity: identity, Epoch: "epoch-1", Text: "late"}); response.OK || wire.writes() != 1 {
		t.Fatalf("post-cancel steer=%+v writes=%d", response, wire.writes())
	}
}

func TestExactAgentControlCanonicalLabelsAreLocalized(t *testing.T) {
	labels := []struct {
		key i18n.Key
		en  string
	}{
		{i18n.KeyAgentControlSendTurn, agentActionSendTurn},
		{i18n.KeyAgentControlSteerTurn, agentActionSteerTurn},
		{i18n.KeyAgentControlInterruptTurn, agentActionInterruptTurn},
		{i18n.KeyAgentControlReviewApproval, agentActionReviewApproval},
		{i18n.KeyAgentControlOpenCodex, agentActionOpenCodex},
	}
	for _, label := range labels {
		if got := localizeText(i18n.FallbackLocale, label.key, "missing"); got != label.en {
			t.Fatalf("en-US %s = %q, want %q", label.key, got, label.en)
		}
		if got := localizeText(i18n.Locale("ko-KR"), label.key, label.en); got == label.en {
			t.Fatalf("ko-KR %s remained %q", label.key, got)
		}
	}
}

// TestExactAgentControlTellsAnInstallDrainFromTheTurnStateWindow is C-1 and
// C-2 in one table: the refusals an operator meets during an install stay
// distinguishable, and the one of them that is not a reason to stop stops
// nothing.
//
// Before C-1, a lifecycle read that met a draining broker fell through
// lifecycleReadRefusal's default and was reported as turn-state-unavailable --
// byte for byte what the one-second turn-state window reports. The two call
// for opposite things. The window clears on the next attempt; the drain lasts
// until the last binding is released, so retrying is the one thing that cannot
// work. The operator's only signal is the line, so the line has to differ.
//
// C-2 then split the drain itself in two. A drain refuses the read because the
// read opens its own connection; the binding underneath it is untouched and
// keeps carrying writes. So a write this epoch can still place on the tracked
// state is not refused at all, and only a write that state cannot carry brings
// the drain line back -- as the drain, never as a turn state nobody confirmed.
//
// The other three causes are held at all three lifecycle-read sites, because
// the seam is shared and a message built at the call site could drift back
// into the shared wording.
func TestExactAgentControlTellsAnInstallDrainFromTheTurnStateWindow(t *testing.T) {
	identity := phase6Identity()
	active := activeWithThreadState(codexappserver.ThreadStateActive)
	idle := codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}
	// A thread tracked as idle while its last turn is still in progress is a
	// state no write can be placed on: steer and deliver find no steerable turn
	// and start finds one still running.
	stranded := codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle,
		TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress}
	sites := []struct {
		name      string
		operation string
		write     string
		// opening is a tracked state the write can be placed on, and stalled
		// one it cannot.
		opening codexappserver.LifecycleSnapshot
		stalled codexappserver.LifecycleSnapshot
		// readsWhenStalled is false for the one site whose own tracked-state
		// gate runs before the lifecycle read. Steer refuses there, so a
		// stalled steer never reaches the drain to report it.
		readsWhenStalled bool
	}{
		{"start", agentControlOpStart, agentControlWriteStart, idle, active, true},
		{"steer", agentControlOpSteer, agentControlWriteSteer, active, stranded, false},
		{"deliver", agentControlOpDeliver, agentControlWriteDeliver, active, stranded, true},
	}

	handle := func(t *testing.T, opening codexappserver.LifecycleSnapshot, operation string,
		readErr error,
	) (agentControlResponse, *fakeExactControlWire) {
		t.Helper()
		wire := &fakeExactControlWire{snapshotErr: readErr}
		epoch := newCodexControlEpoch(wire, identity, "epoch-1", opening, func(codexLifecycleIdentity) bool { return true })
		epoch.retryWait = func(context.Context) error { return nil }
		response := epoch.Handle(t.Context(), agentControlRequest{
			Operation: operation, Identity: identity, Epoch: "epoch-1", Text: "input",
		})
		return response, wire
	}

	refuse := func(t *testing.T, opening codexappserver.LifecycleSnapshot, operation string,
		readErr error,
	) (agentControlResponse, *fakeExactControlWire) {
		t.Helper()
		response, wire := handle(t, opening, operation, readErr)
		if response.OK || wire.writes() != 0 {
			t.Fatalf("%s response = %+v, writes = %d, want a refusal that wrote nothing", operation, response, wire.writes())
		}
		return response, wire
	}

	for _, site := range sites {
		t.Run(site.name, func(t *testing.T) {
			drain := func() error { return &codexbroker.BrokerError{Refusal: codexbroker.RefusalDrainRequired} }

			// C-2: the drain took the read, not the binding. A write the
			// tracked state carries still reaches the provider.
			carried, wire := handle(t, site.opening, site.operation, drain())
			if !carried.OK || wire.writes() != 1 {
				t.Fatalf("%s during a drain = %+v, writes = %d, want the bound thread to take one write",
					site.operation, carried, wire.writes())
			}

			// C-1: the write the tracked state cannot carry is still refused,
			// and still as the drain.
			drained, wire := refuse(t, site.stalled, site.operation, drain())
			if site.readsWhenStalled {
				line := drained.Error().Error()
				if drained.Code != string(codexbroker.RefusalDrainRequired) {
					t.Fatalf("drain refusal code = %q, want drain-required", drained.Code)
				}
				if !strings.Contains(drained.Message, "install drain") || !strings.Contains(line, "drain-required") {
					t.Fatalf("drain refusal line = %q, want it to name the install drain and carry drain-required", line)
				}
				if want := drainedWriteRefusal(site.write); drained.Message != want.Message {
					t.Fatalf("drain refusal line = %q, want %q", drained.Message, want.Message)
				}
			} else if wire.reads != 0 {
				t.Fatalf("%s read the lifecycle past its own tracked-state gate: %d reads", site.operation, wire.reads)
			}

			// The one-second turn-state window and the generic unavailable
			// state keep their own wording and never borrow the drain's. They
			// are refused from the state the drain was carried on, so the only
			// difference between these arms and the carried one is the cause.
			canonical := drainedWriteRefusal(site.write)
			for _, other := range []struct {
				name string
				err  error
			}{
				{"lifecycle-retry", &codexbroker.BrokerError{Refusal: codexbroker.RefusalLifecycleRetry}},
				{"lifecycle-busy", &codexbroker.BrokerError{Refusal: codexbroker.RefusalLifecycleBusy}},
				{"turn-state-unavailable", errors.New("private upstream detail")},
			} {
				response, _ := refuse(t, site.opening, site.operation, other.err)
				if response.Code == string(codexbroker.RefusalDrainRequired) ||
					strings.Contains(response.Error().Error(), "drain-required") ||
					strings.Contains(response.Message, "install drain") {
					t.Fatalf("%s refusal = %q, want no drain wording", other.name, response.Error())
				}
				if response.Code == canonical.Code || response.Message == canonical.Message {
					t.Fatalf("%s refusal is indistinguishable from the drain: %q", other.name, response.Error())
				}
			}
		})
	}
}

// TestExactAgentControlKeepsTheFenceWhileAnInstallDrains is C-2 Scope. Letting
// a drained read through relaxes exactly one reason to refuse. Every fence the
// epoch had before it -- its own liveness, the epoch label, the exact identity,
// the binding generation re-checked after the read, and an empty input -- still
// refuses, and none of them reaches the provider.
//
// The first row is the positive control: the same drain on the same thread
// with a fence that is current takes the write. Without it every row below
// would pass just as well against an epoch that refuses everything.
func TestExactAgentControlKeepsTheFenceWhileAnInstallDrains(t *testing.T) {
	identity := phase6Identity()
	otherThread := identity
	otherThread.ThreadID = "thread-2"
	active := activeWithThreadState(codexappserver.ThreadStateActive)
	idle := codexappserver.LifecycleSnapshot{ThreadID: "thread-1", ThreadState: codexappserver.ThreadStateIdle}

	current := func(codexLifecycleIdentity) bool { return true }
	replaced := func(codexLifecycleIdentity) bool { return false }
	// replacedAfterRead answers the preamble's fence check and then reports the
	// binding gone, which is the window the post-read re-check exists for.
	replacedAfterRead := func() func(codexLifecycleIdentity) bool {
		calls := 0
		return func(codexLifecycleIdentity) bool {
			calls++
			return calls == 1
		}
	}

	for _, site := range []struct {
		name      string
		operation string
		opening   codexappserver.LifecycleSnapshot
	}{
		{"start", agentControlOpStart, idle},
		{"steer", agentControlOpSteer, active},
		{"deliver", agentControlOpDeliver, active},
	} {
		t.Run(site.name, func(t *testing.T) {
			for _, test := range []struct {
				name     string
				epoch    string
				identity codexLifecycleIdentity
				text     string
				current  func(codexLifecycleIdentity) bool
				revoke   bool
				wantOK   bool
			}{
				{name: "a current fence carries the write", epoch: "epoch-1", identity: identity, text: "input", current: current, wantOK: true},
				{name: "a revoked epoch", epoch: "epoch-1", identity: identity, text: "input", current: current, revoke: true},
				{name: "another epoch label", epoch: "epoch-2", identity: identity, text: "input", current: current},
				{name: "another thread", epoch: "epoch-1", identity: otherThread, text: "input", current: current},
				{name: "a binding that is already gone", epoch: "epoch-1", identity: identity, text: "input", current: replaced},
				{name: "a binding replaced after the read", epoch: "epoch-1", identity: identity, text: "input", current: replacedAfterRead()},
				{name: "an empty input", epoch: "epoch-1", identity: identity, current: current},
			} {
				t.Run(test.name, func(t *testing.T) {
					wire := &fakeExactControlWire{snapshotErr: &codexbroker.BrokerError{Refusal: codexbroker.RefusalDrainRequired}}
					epoch := newCodexControlEpoch(wire, identity, "epoch-1", site.opening, test.current)
					epoch.retryWait = func(context.Context) error { return nil }
					if test.revoke {
						epoch.Revoke()
					}
					response := epoch.Handle(t.Context(), agentControlRequest{
						Operation: site.operation, Identity: test.identity, Epoch: test.epoch, Text: test.text,
					})
					writes := 1
					if !test.wantOK {
						writes = 0
					}
					if response.OK != test.wantOK || wire.writes() != writes {
						t.Fatalf("%s = %+v, writes = %d, want ok=%v with %d writes",
							site.operation, response, wire.writes(), test.wantOK, writes)
					}
				})
			}
		})
	}
}

// boundedProductionWire uses the real request-owned parser and real provider
// mutation encoding; only the remote server is a fixture.
type boundedProductionWire struct {
	*codexappserver.Client
	socket string
}

func (w *boundedProductionWire) ReadLifecycleSnapshot(ctx context.Context, thread string) (codexappserver.LifecycleSnapshot, error) {
	owned, err := codexappserver.OpenPrivateUnixLifecycle(ctx, w.socket, "test", true, w.PeerIdentity())
	if err != nil {
		return codexappserver.LifecycleSnapshot{}, err
	}
	defer owned.Close()
	snapshot, readErr := owned.ReadLifecycleSnapshot(ctx, thread)
	return snapshot, readErr
}

type boundedProductionProvider struct {
	mu           sync.Mutex
	methods      map[string]int
	expectedTurn string
	history      string
}

func (p *boundedProductionProvider) count(method string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.methods[method]
}

func newBoundedProductionWire(t *testing.T, state, failure string) (*boundedProductionWire, *boundedProductionProvider) {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "cl-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	socket := filepath.Join(root, "p.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	provider := &boundedProductionProvider{methods: map[string]int{}, history: strings.Repeat("x", 17<<20)}
	server := &http.Server{ReadHeaderTimeout: time.Second}
	server.Handler = http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		conn, rw, err := writer.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		sum := sha1.Sum([]byte(request.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")) // #nosec G401 -- RFC 6455 fixture handshake checksum.
		_, _ = fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(sum[:]))
		_ = rw.Flush()
		for {
			raw, err := boundedClientFrame(rw.Reader)
			if err != nil {
				return
			}
			var msg struct {
				ID     json.RawMessage
				Method string
				Params json.RawMessage
			}
			if json.Unmarshal(raw, &msg) != nil {
				t.Logf("fixture invalid request bytes=%d", len(raw))
				return
			}
			provider.mu.Lock()
			provider.methods[msg.Method]++
			provider.mu.Unlock()
			var result string
			switch msg.Method {
			case "initialize":
				result = `{"userAgent":"projmux/0.160.1"}`
			case "initialized":
				continue
			case "thread/read":
				var params struct {
					ThreadID     string `json:"threadId"`
					IncludeTurns bool   `json:"includeTurns"`
				}
				_ = json.Unmarshal(msg.Params, &params)
				if params.IncludeTurns {
					provider.mu.Lock()
					provider.methods["full-history"]++
					provider.mu.Unlock()
					return
				}
				thread := "thread-1"
				if failure == "wrong-thread" {
					thread = "wrong"
				}
				kind := state
				if failure == "unknown" {
					kind = "future"
				}
				status := fmt.Sprintf(`{"type":%q}`, kind)
				if state == "approval" {
					status = `{"type":"active","activeFlags":["waitingOnApproval"]}`
				}
				if state == "input" {
					status = `{"type":"active","activeFlags":["waitingOnUserInput"]}`
				}
				result = fmt.Sprintf(`{"thread":{"id":%q,"status":%s,"turns":[]}}`, thread, status)
			case "thread/turns/list":
				var params struct {
					Limit         int
					SortDirection string
					ItemsView     string
				}
				_ = json.Unmarshal(msg.Params, &params)
				if params.Limit != 1 || params.SortDirection != "desc" || params.ItemsView != "notLoaded" {
					t.Logf("page request expected options match=false limit=%d sort=%q view=%q", params.Limit, params.SortDirection, params.ItemsView)
					return
				}
				status := "inProgress"
				if state == "idle" {
					status = "completed"
				}
				result = fmt.Sprintf(`{"data":[{"id":"turn-1","status":%q,"itemsView":"notLoaded","items":[]}],"nextCursor":"older"}`, status)
				if failure == "limit" {
					result = `{"data":[],"body":"` + provider.history + `"}`
				}
			case "turn/start":
				result = `{"turn":{"id":"turn-new"}}`
			case "thread/inject_items":
				result = `{}`
			case "turn/steer":
				var params struct {
					ExpectedTurnID string `json:"expectedTurnId"`
				}
				_ = json.Unmarshal(msg.Params, &params)
				provider.mu.Lock()
				provider.expectedTurn = params.ExpectedTurnID
				provider.mu.Unlock()
				result = `{}`
			default:
				t.Logf("unexpected fixture method=%q", msg.Method)
				return
			}
			response := fmt.Sprintf(`{"id":%s,"result":%s}`, msg.ID, result)
			if _, err := conn.Write(boundedServerFrame([]byte(response))); err != nil {
				return
			}
		}
	})
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	client, err := codexappserver.OpenPrivateUnix(t.Context(), socket, time.Second, "test", true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	return &boundedProductionWire{Client: client, socket: socket}, provider
}
func boundedClientFrame(reader *bufio.Reader) ([]byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(reader, h[:]); err != nil {
		return nil, err
	}
	if h[1]&128 == 0 {
		return nil, errors.New("unmasked fixture client")
	}
	n := uint64(h[1] & 127)
	if n == 126 {
		var b [2]byte
		if _, err := io.ReadFull(reader, b[:]); err != nil {
			return nil, err
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	}
	if h[1]&127 == 127 {
		var b [8]byte
		if _, err := io.ReadFull(reader, b[:]); err != nil {
			return nil, err
		}
		n = binary.BigEndian.Uint64(b[:])
	}
	if n > 64<<10 {
		return nil, errors.New("fixture request too large")
	}
	var mask [4]byte
	if _, err := io.ReadFull(reader, mask[:]); err != nil {
		return nil, err
	}
	raw := make([]byte, int(n))
	if _, err := io.ReadFull(reader, raw); err != nil {
		return nil, err
	}
	for i := range raw {
		raw[i] ^= mask[i%4]
	}
	return raw, nil
}
func boundedServerFrame(raw []byte) []byte {
	h := []byte{0x81}
	n := len(raw)
	if n <= 125 {
		h = append(h, byte(n))
	} else if n <= 65535 {
		h = append(h, 126, 0, 0)
		binary.BigEndian.PutUint16(h[2:], uint16(n))
	} else {
		h = append(h, 127, 0, 0, 0, 0, 0, 0, 0, 0)
		binary.BigEndian.PutUint64(h[2:], uint64(n))
	}
	return append(h, raw...)
}

func TestProductionDeliverUsesBoundedLifecycleAndRefusesBeforeWire(t *testing.T) {
	for _, test := range []struct {
		name, state, failure string
		changed              bool
		wantWrites           int
		wantCode             string
	}{
		{"idle starts", "idle", "", false, 1, ""}, {"active exact steers", "active", "", false, 1, ""},
		{"approval wait exact", "approval", "", false, 1, ""}, {"input wait exact", "input", "", false, 1, ""},
		{"limit", "idle", "limit", false, 0, "payload-too-large"}, {"unknown", "idle", "unknown", false, 0, "turn-state-unavailable"},
		{"wrong thread", "idle", "wrong-thread", false, 0, "turn-state-unavailable"}, {"changed binding", "idle", "", true, 0, "stale-binding"},
	} {
		t.Run(test.name, func(t *testing.T) {
			wire, provider := newBoundedProductionWire(t, test.state, test.failure)
			identity := phase6Identity()
			epoch := newCodexControlEpoch(wire, identity, "epoch-1", codexappserver.LifecycleSnapshot{}, func(codexLifecycleIdentity) bool { return !test.changed || provider.count("thread/read") == 0 })
			ctx, cancel := context.WithTimeout(t.Context(), 750*time.Millisecond)
			defer cancel()
			response := epoch.Handle(ctx, agentControlRequest{Operation: agentControlOpDeliver, Identity: identity, Epoch: "epoch-1", Text: "input"})
			writes := provider.count("turn/start") + provider.count("turn/steer")
			if writes != test.wantWrites || response.OK != (test.wantWrites == 1) || response.Code != test.wantCode {
				t.Fatalf("response=%+v writes=%d", response, writes)
			}
			if provider.count("full-history") != 0 {
				t.Fatal("production requested history body")
			}
			if test.state != "idle" && response.OK {
				provider.mu.Lock()
				exact := provider.expectedTurn == "turn-1"
				provider.mu.Unlock()
				if !exact {
					t.Fatal("wrong exact turn steered")
				}
			}
			if test.failure == "limit" && !strings.Contains(response.Message, "bounded payload budget") {
				t.Fatalf("limit reason=%s", response.Message)
			}
		})
	}
}
