package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// processIdleDispatchWait is how long a due owner tries the target's dispatch
// lock. A busy lock means a send is under way: the next round looks again.
const processIdleDispatchWait = 20 * time.Millisecond

// processIdleSleeper lets a detached owner stop its idle headless Claude
// provider and wait, as a sleeping Agent, for the next input. The dispatch lock
// of the Agent is held from the stop until the waiting claim stands, so a sender
// never meets the moment in between.
type processIdleSleeper struct {
	agents *agentCommand
	// after returns a channel that fires once period passed, now reads the
	// clock with its monotonic reading and wall without it; tests replace all
	// three.
	after     func(period time.Duration) <-chan time.Time
	now, wall func() time.Time
}

type processIdleSleeperKey struct{}

func newProcessIdleSleeper(agents *agentCommand) *processIdleSleeper {
	return &processIdleSleeper{agents: agents, after: time.After, now: time.Now, wall: func() time.Time { return time.Now().Round(0) }}
}

func (s *processIdleSleeper) withContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, processIdleSleeperKey{}, s)
}

func processIdleSleeperFrom(ctx context.Context) *processIdleSleeper {
	s, _ := ctx.Value(processIdleSleeperKey{}).(*processIdleSleeper)
	return s
}

// setting is the configured idle time, zero when sleeping is off or unreadable.
func (s *processIdleSleeper) setting() time.Duration {
	if s.agents == nil || s.agents.controlPaths == nil {
		return 0
	}
	paths, err := s.agents.controlPaths()
	if err != nil {
		return 0
	}
	after, err := config.LoadAgentIdleSleepFile(paths.AgentIdleSleepFile())
	if err != nil {
		return 0
	}
	return after
}

func processIdlePeriod(after time.Duration) time.Duration {
	if after <= 0 {
		return time.Minute
	}
	return min(max(after/10, time.Second), time.Minute)
}

type processIdleHandle interface {
	StopIfIdle(processhost.Binding, int, time.Duration) (processhost.IdleReport, bool, error)
}

// processIdleWatch is the idle watch of one owned generation.
type processIdleWatch struct {
	quit, done chan struct{}
	// stopped and unlock are written by the watch goroutine and read after done.
	stopped bool
	unlock  func()
}

// watch looks at the generation until it stops it or join ends the watch.
func (s *processIdleSleeper) watch(ctx context.Context, handle processIdleHandle, binding processhost.Binding) *processIdleWatch {
	w := &processIdleWatch{quit: make(chan struct{}), done: make(chan struct{})}
	previous, previousWall := s.now(), s.wall()
	go func() {
		defer close(w.done)
		for {
			period := processIdlePeriod(s.setting())
			select {
			case <-w.quit:
				return
			case <-ctx.Done():
				return
			case <-s.after(period):
			}
			now, wall := s.now(), s.wall()
			// A suspended machine adds wall time and no quiet time: that
			// round is skipped.
			jumped := wall.Sub(previousWall)-now.Sub(previous) > period
			previous, previousWall = now, wall
			if after := s.setting(); !jumped && after > 0 && s.stop(w, handle, binding, after) {
				return
			}
		}
	}()
	return w
}

// stop asks the host to stop the provider if it is idle, under the dispatch
// lock. It keeps the lock only when the provider is stopping.
func (s *processIdleSleeper) stop(w *processIdleWatch, handle processIdleHandle, binding processhost.Binding, after time.Duration) bool {
	locker, ok := s.agents.messageStore.(interface {
		LockTargetDispatch(string, time.Duration) (func(), error)
	})
	store, counts := s.agents.messageStore.(interface {
		Unsettled(string, time.Time) (int, error)
	})
	if !ok || !counts || !s.canWake(binding.Agent) {
		return false
	}
	unlock, err := locker.LockTargetDispatch(binding.Agent, processIdleDispatchWait)
	if err != nil {
		return false
	}
	held, err := store.Unsettled(binding.Agent, s.agents.messageClock())
	if err != nil {
		held = -1
	}
	if _, stopped, err := handle.StopIfIdle(binding, held, after); err != nil || !stopped {
		unlock()
		return false
	}
	w.stopped, w.unlock = true, unlock
	return true
}

// canWake looks, before the stop, at what would keep a claim from starting the
// provider again: a provider turned off or one that cannot be resolved. An
// Agent that could not wake is left running.
func (s *processIdleSleeper) canWake(uid string) bool {
	ai, ok := s.agents.ai.(*aiCommand)
	if !ok {
		return true
	}
	if ai.RequireAgentEnabled(aiModeClaude) != nil {
		return false
	}
	registry, err := s.agents.loadRegistry()
	if err != nil {
		return false
	}
	agent, found := registry.Agent(uid)
	if !found {
		return false
	}
	_, err = ai.PlanProcessClaudeCommand(agent.Spec.Workspace, processClaudeLaunchOptions{})
	return err == nil
}

// join ends the watch and reports whether it stopped the provider.
func (w *processIdleWatch) join() bool {
	close(w.quit)
	<-w.done
	return w.stopped
}

// release frees the dispatch lock a stop kept; it may be called twice.
func (w *processIdleWatch) release() {
	if w.unlock != nil {
		w.unlock()
		w.unlock = nil
	}
}

// sleep turns the generation the watch stopped into a waiting claim and waits
// for the next input. It returns the owned Wait of the woken generation; a nil
// Wait with a nil error ends the owner normally.
func (s *processIdleSleeper) sleep(ctx context.Context, stopped processOwnedWait, watch *processIdleWatch) (*processOwnedWait, error) {
	defer watch.release()
	// A Stop or the end of this owner that arrived during the stop wins.
	if ctx.Err() != nil || stopped.owner.stopRecorder.stopAsked() {
		return nil, nil
	}
	uid, pane := stopped.binding.Agent, stopped.binding.Pane
	journal := stopped.owner.stopRecorder.journal
	// The provider is gone: a failure leaves the Agent offline and resumable,
	// tells a person once and is never retried.
	failed := func(cause error) error {
		journal.RecordAgentSleep("failed", uid, pane)
		pushProcessSleepNotice(stopped.owner.registryPath, stopped.binding, stopped.owner.Provider, ":sleep")
		return fmt.Errorf("agent uid:%s could not go to sleep and is offline; run `projmux agent resume uid:%s`: %w", uid, uid, cause)
	}
	claim, err := s.agents.claimDeferredProcessAgent(ctx, processAgentResumeOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: uid}})
	if err != nil {
		return nil, failed(err)
	}
	claim.slept = true
	// Messages accepted while the provider stopped are held, in their order,
	// before a waiting sender can take the lock.
	if err := claim.holdUnsubmitted(); err != nil {
		return nil, failed(errors.Join(err, claim.Close()))
	}
	journal.RecordAgentSleep("asleep", uid, pane)
	watch.release()
	result, err := claim.WaitPeer(ctx)
	if err != nil {
		closeErr := claim.Close()
		if result.Handle == nil && ctx.Err() != nil {
			return nil, closeErr
		}
		return nil, errors.Join(err, closeErr)
	}
	journal.RecordAgentSleep("woken", uid, pane)
	changed, controls, attention, err := result.resumeSynchronization(s.agents.rebind.create)
	if err != nil {
		return nil, errors.Join(result.fail(err), claim.Close())
	}
	next := result.ownedWait(changed, controls, attention)
	return &next, claim.Close()
}

// holdUnsubmitted holds what was accepted for the retired route of this claim.
// The caller holds the target's dispatch lock.
func (claim *deferredProcessClaim) holdUnsubmitted() error {
	store, ok := claim.command.messageStore.(interface {
		HoldUnsubmitted(coremessage.Route, string, time.Time) error
	})
	if !ok {
		return errors.New("process-host-unavailable: deferred message store unavailable")
	}
	return store.HoldUnsubmitted(deferredMessageRoute(claim.record), deferredHoldReason, claim.command.messageClock())
}

// holdLate does what holdUnsubmitted does for a record accepted after the
// sleep began, for a claim that a sleep made. A sender holding the dispatch
// lock longer than wait is left to judge its own record.
func (claim *deferredProcessClaim) holdLate(wait time.Duration) error {
	if !claim.slept {
		return nil
	}
	locker, ok := claim.command.messageStore.(interface {
		LockTargetDispatch(string, time.Duration) (func(), error)
	})
	if !ok {
		return errors.New("process-host-unavailable: deferred message store unavailable")
	}
	unlock, err := locker.LockTargetDispatch(claim.record.Agent, wait)
	if errors.Is(err, messagestore.ErrBusy) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	return claim.holdUnsubmitted()
}

// startWatch watches the generations that may sleep: headless Claude only.
func (w processOwnedWait) startWatch(ctx context.Context) (*processIdleSleeper, *processIdleWatch) {
	sleeper := processIdleSleeperFrom(ctx)
	if sleeper == nil || w.owner.Provider != aiModeClaude || processOwnerMode(ctx) != processHostOwnerDetached {
		return nil, nil
	}
	handle, ok := w.owner.Handle.(processIdleHandle)
	if !ok {
		return nil, nil
	}
	return sleeper, sleeper.watch(ctx, handle, w.binding)
}
