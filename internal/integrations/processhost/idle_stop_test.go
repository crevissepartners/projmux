package processhost

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// notIdle returns what a refused conditional stop names, and fails on any other
// outcome.
func notIdle(t *testing.T, err error) []SleepBlocker {
	t.Helper()
	var refused *NotIdleError
	if !errors.As(err, &refused) || !errors.Is(err, ErrBusy) {
		t.Fatalf("not refused as busy: %v", err)
	}
	return refused.Report.Blockers
}

func waiting(count int) WaitingMessages { return func(bool) int { return count } }

func TestClaudeStopNowIfIdleNeedsNoQuietTime(t *testing.T) {
	f := newIdleFixture(t)
	f.result()
	decided := 0
	if err := f.p.StopNowIfIdle(binding(), waiting(0), nil, func() {
		decided++
		if f.p.state != "stopping" || f.p.ownerStopped {
			t.Errorf("decided at state=%s ownerStopped=%v", f.p.state, f.p.ownerStopped)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if decided != 1 || f.p.state != "stopping" || !f.p.ownerStopped || f.p.sleeping {
		t.Fatalf("decided=%d state=%s ownerStopped=%v sleeping=%v", decided, f.p.state, f.p.ownerStopped, f.p.sleeping)
	}
	// Input is refused as by any stop, with no promise of a wake. The fixture
	// has no stdin: any write would panic.
	if _, err := f.p.UserInput(context.Background(), f.authority(), "op", "text"); !errors.Is(err, ErrClosed) {
		t.Fatalf("input after the stop = %v", err)
	}
	if err := f.p.StopNowIfIdle(Binding{}, waiting(0), nil, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("another binding = %v", err)
	}
}

func TestClaudeStopNowIfIdleNamesWhatItKeeps(t *testing.T) {
	refuse := func() { t.Error("a refused stop was decided") }
	for name, tc := range map[string]struct {
		prepare func(*idleFixture)
		held    int
		want    []SleepBlocker
	}{
		"turn":       {prepare: func(f *idleFixture) { f.p.turn = "turn" }, want: blockerList(BlockerTurn)},
		"message":    {held: 2, want: []SleepBlocker{{Kind: BlockerMessage, Count: 2}}},
		"unreadable": {held: -1, want: blockerList(BlockerUnknown)},
		"background": {prepare: func(f *idleFixture) { f.p.idle.background = 1 }, want: blockerList(BlockerBackground)},
		"wakeup":     {prepare: func(f *idleFixture) { f.p.idle.wakeup = f.now.Add(time.Hour) }, want: blockerList(BlockerWakeup)},
	} {
		f := newIdleFixture(t)
		f.result()
		if tc.prepare != nil {
			tc.prepare(f)
		}
		// Only what never ends by itself can be accepted.
		every := []string{BlockerTurn, BlockerRequest, BlockerMessage, BlockerBackground, BlockerWakeup, BlockerCron, BlockerSettings, BlockerUnknown}
		if got := notIdle(t, f.p.StopNowIfIdle(binding(), waiting(tc.held), every, refuse)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: blockers %+v", name, got)
		}
		if f.p.state != "ready" || f.p.ownerStopped {
			t.Errorf("%s: a refused stop changed the provider: %s", name, f.p.state)
		}
	}
}

func TestClaudeStopNowIfIdleAcceptsCronAndSettingsOnly(t *testing.T) {
	f := newIdleFixture(t)
	f.init("model", "default")
	f.result()
	f.p.idle.crons = map[string]claudeCron{"job": {recurring: true, next: f.now.Add(time.Hour)}}
	f.p.idle.model = "other"
	stop := func(accept ...string) error { return f.p.StopNowIfIdle(binding(), waiting(0), accept, func() {}) }
	for _, tc := range []struct {
		accept []string
		want   []SleepBlocker
	}{
		{nil, blockerList(BlockerCron, BlockerSettings)},
		{[]string{BlockerCron}, blockerList(BlockerSettings)},
		{[]string{BlockerSettings}, blockerList(BlockerCron)},
	} {
		if got := notIdle(t, stop(tc.accept...)); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("accept %v: %+v", tc.accept, got)
		}
	}
	if err := stop(BlockerCron, BlockerSettings); err != nil || f.p.state != "stopping" {
		t.Fatalf("accepted both: %v %s", err, f.p.state)
	}
}

// A provider going to sleep has no turn to cut, but a message that waits wakes
// it again: the stop must not take that away.
func TestClaudeStopNowIfIdleJoinsAStopForSleep(t *testing.T) {
	f := newIdleFixture(t)
	f.result()
	f.now = f.now.Add(time.Hour)
	if !f.stopIfIdle(0) {
		t.Fatal("not put to sleep")
	}
	refuse := func() { t.Error("a refused stop was decided") }
	if got := notIdle(t, f.p.StopNowIfIdle(binding(), waiting(1), nil, refuse)); !reflect.DeepEqual(got, blockerList(BlockerMessage)) {
		t.Fatalf("a message waits: %+v", got)
	}
	if got := notIdle(t, f.p.StopNowIfIdle(binding(), waiting(-1), AcceptableBlockers, refuse)); !reflect.DeepEqual(got, blockerList(BlockerUnknown)) {
		t.Fatalf("messages cannot be read: %+v", got)
	}
	if !f.p.sleeping || f.p.state != "stopping" {
		t.Fatalf("a refused stop changed the sleep: %v %s", f.p.sleeping, f.p.state)
	}
	// Whoever could not take the lock that the sleep holds is told of the sleep.
	decided := false
	if err := f.p.StopNowIfIdle(binding(), func(asleep bool) int {
		if asleep {
			return 0
		}
		return 1
	}, nil, func() { decided = true }); err != nil || !decided {
		t.Fatalf("decided=%v err=%v", decided, err)
	}
}

// A message accepted while the turn is open, which then ends, all after the stop
// began: the Agent never rested, so it is not stopped.
func TestClaudeStopNowIfIdleCountsAMessageAcceptedBeforeTheTurnEnds(t *testing.T) {
	f := newIdleFixture(t)
	f.p.turn = "turn"
	// The stop waits in its read of the schedule file until it is written.
	schedules := filepath.Join(f.p.launch.Command.Dir, filepath.FromSlash(scheduledTasksFile))
	if err := os.MkdirAll(filepath.Dir(schedules), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(schedules, 0o600); err != nil {
		t.Fatal(err)
	}
	var messages atomic.Int32
	stopped := make(chan error, 1)
	go func() {
		stopped <- f.p.StopNowIfIdle(binding(), func(bool) int {
			if f.p.mu.TryLock() {
				f.p.mu.Unlock()
				t.Error("counted outside the lock of the decision")
			}
			return int(messages.Load())
		}, nil, func() {})
	}()
	pipe, err := os.OpenFile(schedules, os.O_WRONLY, 0) // returns once the stop reads
	if err != nil {
		t.Fatal(err)
	}
	messages.Store(1)
	f.result()
	if _, err = pipe.WriteString(`{"tasks":[]}`); err != nil {
		t.Fatal(err)
	}
	if err = pipe.Close(); err != nil {
		t.Fatal(err)
	}
	if got := notIdle(t, <-stopped); !reflect.DeepEqual(got, blockerList(BlockerMessage)) || f.p.state != "ready" {
		t.Fatalf("blockers %+v, state %s", got, f.p.state)
	}
}

// Input and a conditional stop that meet: exactly one of them happens.
func TestClaudeStopNowIfIdleAndInputNeverBothHappen(t *testing.T) {
	both, turns, stops := 0, 0, 0
	for range 300 {
		f := newIdleFixture(t)
		f.p.host.tx.Current = func(context.Context, Binding) error { return nil }
		f.result()
		var wait sync.WaitGroup
		start := make(chan struct{})
		var turned bool
		var stopErr error
		wait.Go(func() {
			<-start
			// What admission does under the same lock, without the wire.
			f.p.mu.Lock()
			defer f.p.mu.Unlock()
			if f.p.admitLocked(context.Background(), f.authority()) == nil {
				f.p.turn, turned = "turn", true
			}
		})
		wait.Go(func() {
			<-start
			stopErr = f.p.StopNowIfIdle(binding(), waiting(0), nil, func() {})
		})
		close(start)
		wait.Wait()
		switch {
		case turned && stopErr == nil:
			both++
		case turned:
			turns++
			if got := notIdle(t, stopErr); got[0].Kind != BlockerTurn {
				t.Fatalf("blockers %+v", got)
			}
		case stopErr == nil:
			stops++
		default:
			t.Fatalf("neither happened: %v", stopErr)
		}
	}
	if both != 0 {
		t.Fatalf("cut %d turns", both)
	}
	t.Logf("turn first %d, stop first %d", turns, stops)
}

func codexStopNow(t *testing.T, c *CodexHandle, held int, accept ...string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.StopNowIfIdle(ctx, binding(), waiting(held), accept, func() {})
}

func TestCodexStopNowIfIdleStopsOnlyAnIdleProvider(t *testing.T) {
	for _, variant := range []string{"terminal", "goal", "no-loaded", "no-goal", "activity", "late-activity"} {
		t.Run(variant, func(t *testing.T) {
			t.Parallel()
			c, _, _ := codexStart(t, testHost(t, nil), "codex-idle-"+variant)
			if got := notIdle(t, codexStopNow(t, c, 0, AcceptableBlockers...)); len(got) == 0 {
				t.Fatal("nothing named")
			}
			if snapshot, err := c.Observe(binding()); err != nil || snapshot.State != "ready" {
				t.Fatal("the provider changed:", snapshot.State, err)
			}
		})
	}
	t.Run("quiet", func(t *testing.T) {
		t.Parallel()
		c, _, _ := codexStart(t, testHost(t, nil), "codex-idle-quiet")
		if got := notIdle(t, codexStopNow(t, c, 1)); !reflect.DeepEqual(got, blockerList(BlockerMessage)) {
			t.Fatalf("held: %+v", got)
		}
		if err := codexStopNow(t, c, 0); err != nil {
			t.Fatal(err)
		}
		if snapshot, err := c.Observe(binding()); err != nil || snapshot.GoingToSleep() {
			t.Fatalf("going to sleep after a stop for good: %+v %v", snapshot, err)
		}
	})
	t.Run("turn", func(t *testing.T) {
		t.Parallel()
		c, _, _ := codexStart(t, testHost(t, nil), "codex-idle-quiet")
		if err := c.Turn(context.Background(), codexAuthority(c), "op", "hold"); err != nil {
			t.Fatal(err)
		}
		if got := notIdle(t, codexStopNow(t, c, 0)); got[0].Kind != BlockerTurn {
			t.Fatalf("open turn: %+v", got)
		}
	})
}

// A turn sent while the last reads are out, the gap of a check made from
// outside, waits for them and is refused with nothing written.
func TestCodexStopNowIfIdleRefusesATurnSentDuringTheCheck(t *testing.T) {
	c, _, log := codexStart(t, testHost(t, nil), "codex-idle-slow")
	stopped := make(chan error, 1)
	go func() { stopped <- c.StopNowIfIdle(context.Background(), binding(), waiting(0), nil, func() {}) }()
	deadline := time.Now().Add(5 * time.Second)
	for countMethod(codexWire(t, log), "thread/goal/get") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the goal was never read")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := c.Turn(context.Background(), codexAuthority(c), "op-waiting", "waiting"); !errors.Is(err, ErrClosed) {
		t.Fatalf("waiting input: %v", err)
	}
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if n := countMethod(codexWire(t, log), "turn/start"); n != 0 {
		t.Fatalf("written %d times", n)
	}
}

// A message accepted while the last reads are out is counted.
func TestCodexStopNowIfIdleCountsAMessageAcceptedDuringTheCheck(t *testing.T) {
	c, _, log := codexStart(t, testHost(t, nil), "codex-idle-slow")
	var messages atomic.Int32
	stopped := make(chan error, 1)
	go func() {
		stopped <- c.StopNowIfIdle(context.Background(), binding(), func(bool) int { return int(messages.Load()) }, nil, func() {})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for countMethod(codexWire(t, log), "thread/goal/get") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the goal was never read")
		}
		time.Sleep(5 * time.Millisecond)
	}
	messages.Store(1)
	if got := notIdle(t, <-stopped); !reflect.DeepEqual(got, blockerList(BlockerMessage)) {
		t.Fatalf("blockers %+v", got)
	}
}

// The Codex form of a stop that meets a sleep. The app-server is not asked.
func TestCodexStopNowIfIdleJoinsAStopForSleepUnlessAMessageWaits(t *testing.T) {
	c, _, log := codexStart(t, testHost(t, nil), "codex-idle-quiet")
	c.handle.mu.Lock()
	c.handle.sleeping, c.handle.state = true, "stopping"
	c.handle.mu.Unlock()
	if got := notIdle(t, codexStopNow(t, c, 1)); !reflect.DeepEqual(got, blockerList(BlockerMessage)) {
		t.Fatalf("a message waits: %+v", got)
	}
	if snapshot, err := c.Observe(binding()); err != nil || !snapshot.GoingToSleep() {
		t.Fatalf("a refused stop changed the sleep: %+v %v", snapshot, err)
	}
	if err := codexStopNow(t, c, 0); err != nil {
		t.Fatal(err)
	}
	if n := countMethod(codexWire(t, log), "thread/goal/get"); n != 0 {
		t.Fatalf("asked %d times", n)
	}
}
