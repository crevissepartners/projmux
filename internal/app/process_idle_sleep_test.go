package app

import (
	"context"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

type idleSleepCall struct {
	held  int
	after time.Duration
}

// idleSleepHandle answers each StopIfIdle from stop and reports the call.
type idleSleepHandle struct {
	stop  chan bool
	calls chan idleSleepCall
}

func (h idleSleepHandle) StopIfIdle(_ processhost.Binding, held int, after time.Duration) (processhost.IdleReport, bool, error) {
	h.calls <- idleSleepCall{held, after}
	return processhost.IdleReport{}, <-h.stop, nil
}

type idleSleepFixture struct {
	t       *testing.T
	sleeper *processIdleSleeper
	store   agentMessageStore
	paths   config.Paths
	handle  idleSleepHandle
	round   chan time.Time
	waiting chan time.Duration
	now     time.Time
	step    time.Duration
}

func newIdleSleepFixture(t *testing.T) *idleSleepFixture {
	t.Helper()
	f := &idleSleepFixture{t: t, paths: config.Paths{ConfigDir: t.TempDir(), StateDir: t.TempDir()},
		handle: idleSleepHandle{stop: make(chan bool, 1), calls: make(chan idleSleepCall, 1)},
		round:  make(chan time.Time), waiting: make(chan time.Duration), now: time.Now()}
	f.store = newAgentMessageStore(f.paths.StateDir)
	agents := &agentCommand{messageStore: f.store, controlPaths: func() (config.Paths, error) { return f.paths, nil }}
	f.sleeper = newProcessIdleSleeper(agents)
	f.sleeper.now = func() time.Time { return f.now }
	f.sleeper.wall = func() time.Time { return f.now.Round(0).Add(f.step) }
	f.sleeper.after = func(period time.Duration) <-chan time.Time {
		f.waiting <- period
		return f.round
	}
	return f
}

// tick runs one round and returns the period the next one waits for.
func (f *idleSleepFixture) tick() time.Duration {
	f.t.Helper()
	f.round <- f.now
	select {
	case period := <-f.waiting:
		return period
	case <-time.After(10 * time.Second):
		f.t.Fatal("the watch did not wait for another round")
		return 0
	}
}

func (f *idleSleepFixture) set(after time.Duration) {
	f.t.Helper()
	if err := config.SaveAgentIdleSleepFile(f.paths.AgentIdleSleepFile(), after); err != nil {
		f.t.Fatal(err)
	}
}

func (f *idleSleepFixture) locked(uid string) bool {
	f.t.Helper()
	unlock, err := f.store.(interface {
		LockTargetDispatch(string, time.Duration) (func(), error)
	}).LockTargetDispatch(uid, time.Millisecond)
	if err != nil {
		return true
	}
	unlock()
	return false
}

func TestProcessIdleWatchFollowsTheSettingAndTheDispatchLock(t *testing.T) {
	f := newIdleSleepFixture(t)
	binding := processhost.Binding{Agent: "agent-idle"}
	f.set(0)
	w := f.sleeper.watch(context.Background(), f.handle, binding)
	<-f.waiting
	f.tick()
	select {
	case call := <-f.handle.calls:
		t.Fatalf("asked to stop while off: %+v", call)
	default:
	}

	// The setting is read again each round, and a sender holding the dispatch
	// lock puts the look off.
	f.set(5 * time.Minute)
	unlock, err := f.store.(interface {
		LockTargetDispatch(string, time.Duration) (func(), error)
	}).LockTargetDispatch(binding.Agent, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if period := f.tick(); period != 30*time.Second {
		t.Fatalf("period = %v", period)
	}
	select {
	case call := <-f.handle.calls:
		t.Fatalf("asked to stop under a sender's lock: %+v", call)
	default:
	}
	unlock()

	// A busy provider keeps running and gives the lock back.
	f.handle.stop <- false
	f.tick()
	if call := <-f.handle.calls; call != (idleSleepCall{0, 5 * time.Minute}) {
		t.Fatalf("call = %+v", call)
	}
	if f.locked(binding.Agent) {
		t.Fatal("kept the dispatch lock of a running provider")
	}

	// A wall clock jump adds no quiet time.
	f.step = time.Hour
	f.tick()
	select {
	case call := <-f.handle.calls:
		t.Fatalf("asked to stop after a clock jump: %+v", call)
	default:
	}

	// A stop keeps the lock until it is released, and ends the watch.
	f.handle.stop <- true
	f.round <- f.now
	<-f.handle.calls
	<-w.done
	if !w.join() || !f.locked(binding.Agent) {
		t.Fatal("a stopped provider must keep the dispatch lock")
	}
	w.release()
	w.release()
	if f.locked(binding.Agent) {
		t.Fatal("release kept the dispatch lock")
	}
}
