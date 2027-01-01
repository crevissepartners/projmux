package runtime

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// An owner that answered that it stopped nothing ends the request at once.
func TestStopIfIdleReturnsTheOwnersRefusal(t *testing.T) {
	busy := &processhost.NotIdleError{Report: processhost.IdleReport{Blockers: []processhost.SleepBlocker{{Kind: processhost.BlockerTurn, Count: 1}}}}
	for _, refusal := range []error{busy, ErrProcessStopUnsupported} {
		storage, _, agent, pane := stopRequestedStore(t)
		reg, err := storage.LoadReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		s := ProcessAgentStopper{RegistryPath: storage.Path(), Load: storage.LoadReadOnly, IfIdle: &ProcessIdleStop{},
			CallStop: func(context.Context, m.Registry, m.Agent) error { calls++; return refusal }}
		if err := s.StopExplicit(context.Background(), reg, agent, pane); !errors.Is(err, refusal) || calls != 1 {
			t.Fatalf("%v: %v after %d calls", refusal, err, calls)
		}
		if later, err := storage.LoadReadOnly(); err != nil || !reflect.DeepEqual(later, reg) {
			t.Fatalf("%v: the Registry changed: %v", refusal, err)
		}
	}
}

// A waiting Agent is idle until something waits to wake it.
func TestStopIfIdleKeepsAClaimThatHasInput(t *testing.T) {
	claimant := func(t *testing.T) m.ProcessIdentity {
		t.Helper()
		process := exec.Command("sleep", "30")
		if err := process.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { defer close(done); _ = process.Wait() }()
		t.Cleanup(func() { _ = process.Process.Kill(); <-done })
		identity, _, err := localipc.Process(process.Process.Pid)
		if err != nil {
			t.Fatal(err)
		}
		return identity
	}
	stop := func(path string, load func() (m.Registry, error), reg m.Registry, agent m.Agent, pane m.Pane) (*ProcessAgentStopper, error) {
		s := &ProcessAgentStopper{RegistryPath: path, Load: load, IfIdle: &ProcessIdleStop{}}
		return s, s.StopExplicit(context.Background(), reg, agent, pane)
	}
	for name, selected := range map[string]bool{"selected message": true, "first input": false} {
		t.Run(name, func(t *testing.T) {
			storage, reg, agent, pane, path := sleepingClaimStore(t, claimant(t), func(r *DeferredClaimRecord) {
				if selected {
					r.Inflight = "message"
				}
			})
			before, err := ReadDeferredClaim(path)
			if err != nil {
				t.Fatal(err)
			}
			if !selected {
				if err := WriteDeferredInput(storage.Path(), &DeferredUserInput{Version: 1, Operation: "op", Nonce: before.Nonce, Session: "thread", Recipe: "recipe", Phase: "pending", Text: "text", Binding: before.Binding, Process: before.Process, Deadline: time.Now().Add(time.Minute)}); err != nil {
					t.Fatal(err)
				}
			}
			_, err = stop(storage.Path(), storage.LoadReadOnly, reg, agent, pane)
			var refused *processhost.NotIdleError
			if !errors.As(err, &refused) || !reflect.DeepEqual(refused.Report.Blockers, []processhost.SleepBlocker{{Kind: processhost.BlockerMessage, Count: 1}}) {
				t.Fatalf("stop: %v", err)
			}
			if after, err := ReadDeferredClaim(path); err != nil || after != before {
				t.Fatalf("claim changed: %+v %v", after, err)
			}
			if current, _, err := localipc.Process(before.Process.PID); err != nil || current != before.Process {
				t.Fatalf("claimant was ended: %v", err)
			}
		})
	}
	t.Run("nothing waits", func(t *testing.T) {
		if !localipc.SeesAllProcesses() {
			t.Skip("an ended process proves nothing in a nested PID namespace")
		}
		storage, reg, agent, pane, _ := sleepingClaimStore(t, claimant(t), nil)
		if s, err := stop(storage.Path(), storage.LoadReadOnly, reg, agent, pane); err != nil || !s.ClaimReleased {
			t.Fatalf("stop: %v released=%v", err, s.ClaimReleased)
		}
	})
}
