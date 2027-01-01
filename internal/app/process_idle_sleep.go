package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// processIdleDispatchWait is how long a due owner tries the target's dispatch
// lock. A busy lock means a send is under way: the next round looks again.
const processIdleDispatchWait = 20 * time.Millisecond

// processIdleSleeper lets a detached owner stop its idle headless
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
	return idleSleepAfterForRegression(after)
}

func processIdlePeriod(after time.Duration) time.Duration {
	if after <= 0 {
		return time.Minute
	}
	return min(max(after/10, time.Second), time.Minute)
}

type processIdleHandle interface {
	IdleReport(processhost.Binding, int) (processhost.IdleReport, error)
	StopIfIdle(processhost.Binding, int, time.Duration) (processhost.IdleReport, bool, error)
}

// processIdleWatch is the idle watch of one owned generation.
type processIdleWatch struct {
	handle     processIdleHandle
	quit, done chan struct{}
	// stopped, stoppedAt, and unlock are written by the watch goroutine and read
	// after done.
	stopped   bool
	stoppedAt time.Time
	unlock    func()
}

// watch looks at the generation until it stops it or join ends the watch.
func (s *processIdleSleeper) watch(ctx context.Context, handle processIdleHandle, binding processhost.Binding) *processIdleWatch {
	w := &processIdleWatch{handle: handle, quit: make(chan struct{}), done: make(chan struct{})}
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
	// A provider that is busy or not yet due costs no file read and no lock.
	report, err := handle.IdleReport(binding, 0)
	if err != nil || len(report.Blockers) > 0 || report.IdleSince.IsZero() || s.now().Sub(report.IdleSince) < after {
		return false
	}
	locker, ok := s.agents.messageStore.(interface {
		LockTargetDispatch(string, time.Duration) (func(), error)
	})
	store, counts := s.agents.messageStore.(interface {
		KeepsAwake(uid, pane, generation string, now time.Time) (int, error)
	})
	if !ok || !counts || !s.canWake(binding, handle) || !s.agents.closeLeftoverClaim(binding) {
		return false
	}
	unlock, err := locker.LockTargetDispatch(binding.Agent, processIdleDispatchWait)
	if err != nil {
		return false
	}
	held, err := store.KeepsAwake(binding.Agent, binding.Pane, binding.Generation, s.agents.messageClock())
	if err != nil {
		held = -1
	}
	if _, stopped, err := handle.StopIfIdle(binding, held, after); err != nil || !stopped {
		unlock()
		return false
	}
	w.stopped, w.stoppedAt, w.unlock = true, s.wall().UTC(), unlock
	return true
}

// canWake looks, while the provider still runs, at what would keep a claim from
// starting it again: a conversation that is not confirmed, a transcript or
// rollout that is gone, or a launch that no longer resolves (provider turned
// off, workspace, profile scope, instructions). An Agent that could not wake is
// left running. A Codex conversation without a turn has no rollout yet.
func (s *processIdleSleeper) canWake(binding processhost.Binding, handle processIdleHandle) bool {
	if s.agents.loadRegistry == nil {
		return false
	}
	registry, err := s.agents.loadRegistry()
	if err != nil {
		return false
	}
	agent, found := registry.Agent(binding.Agent)
	pane, ambiguous := processResumePane(registry, binding.Agent)
	if !found || ambiguous || pane == nil {
		return false
	}
	record := pane.Status.ProcessSession
	if record == nil || record.Binding != metadataProcessBinding(binding) || record.ConnectionID != binding.Operation {
		return false
	}
	conversation, file := record.SessionID, ""
	if codex, ok := handle.(interface{ rollout() string }); ok {
		conversation, file = record.ThreadID, codex.rollout()
	} else {
		file = claudeAgentTranscriptPath(*agent)
	}
	if conversation == "" || agent.Status.SessionRef.ConversationID() != conversation {
		return false
	}
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if _, ok := s.agents.ai.(*aiCommand); !ok {
		return true
	}
	_, _, _, err = s.agents.planProcessResume(processResumeCandidate{Agent: agent.Clone(), Pane: pane.Clone(), Record: *record.Clone()}, processAgentResumeOptions{})
	return err == nil
}

// join ends the watch and reports whether it stopped the provider.
func (w *processIdleWatch) join() bool {
	close(w.quit)
	<-w.done
	return w.stopped
}

// processAsleep is what an owner keeps of a generation it put to sleep. It
// holds no Handle and no watch, which has one, so the retired generation's
// buffers are not kept while the owner waits.
type processAsleep struct {
	sleeper *processIdleSleeper
	// stoppedAt is when the stop was made, and unlock frees the dispatch lock it
	// kept.
	stoppedAt    time.Time
	unlock       func()
	binding      processhost.Binding
	registryPath string
	provider     string
	recorder     *processOwnerStopRecorder
	// forced is set when only a kill ended the stopped provider.
	forced bool
	// stderr takes the line of a stop record that cannot be written.
	stderr io.Writer
	// waitRecorded is set when the end of the stopped provider is in the
	// Registry. Without it the stop is not known to have succeeded.
	waitRecorded bool
	recorded     bool
}

// release frees the dispatch lock the stop kept and only then records the stop,
// so no sender waits for the record. It may be called again; the stop is
// recorded once.
func (a *processAsleep) release() {
	if a.unlock != nil {
		a.unlock()
		a.unlock = nil
	}
	if a.recorded || !a.waitRecorded {
		return
	}
	a.recorded = true
	a.recordStop()
}

// recordStop writes the one `settled` line of a stop projmux made by itself:
// no one asked, so there is no `requested` line and no actor.
func (a *processAsleep) recordStop() {
	agents := a.sleeper.agents
	if agents == nil || agents.store == nil || agents.store.stateDir == nil {
		return
	}
	run := intmetadata.AgentLifecycleRun{PaneUID: a.binding.Pane, Generation: a.binding.Generation}
	record := intmetadata.AgentLifecycleRecord{
		SchemaVersion: intmetadata.AgentLifecycleRecordSchemaVersion,
		At:            a.stoppedAt,
		Phase:         intmetadata.AgentLifecycleSettled,
		Operation:     intmetadata.AgentLifecycleStop,
		Via:           intmetadata.AgentLifecycleViaAutomatic,
		Agent:         intmetadata.AgentLifecycleTarget{UID: a.binding.Agent},
		Before:        run,
		After:         &run,
		Result:        intmetadata.AgentLifecycleSucceeded,
		Reason:        lifecycleReasonIdleSleep,
	}
	// A missing operation id is reported by the writer.
	record.OperationID, _ = newCreateOperationID()
	if agents.loadRegistry != nil {
		if registry, err := agents.loadRegistry(); err == nil {
			if agent, ok := registry.Agent(a.binding.Agent); ok {
				record.Agent.Name = agent.Metadata.Name
			}
		}
	}
	intmetadata.RecordAgentLifecycle(agents.store.stateDir, record, a.stderr)
}

// failed reports a sleep that left the Agent offline without a claim: it stays
// resumable, a person is told once and nothing is retried. An Agent deleted
// meanwhile has nobody to tell about.
func (a *processAsleep) failed(cause error) error {
	uid := a.binding.Agent
	a.recorder.journal.RecordAgentSleep("failed", uid, a.binding.Pane)
	exists := true
	if a.sleeper.agents.loadRegistry != nil {
		if registry, err := a.sleeper.agents.loadRegistry(); err == nil {
			_, exists = registry.Agent(uid)
		}
	}
	if exists {
		pushProcessSleepNotice(a.registryPath, a.binding, a.provider, ":sleep")
	}
	return fmt.Errorf("agent uid:%s could not go to sleep and is offline; run `projmux agent resume uid:%s`: %w", uid, uid, cause)
}

// sleep turns the stopped generation into a waiting claim and waits for the
// next input. A wake that fails puts the Agent back to sleep. It returns the
// owned Wait of the woken generation; a nil Wait with a nil error ends the owner
// normally.
func (a *processAsleep) sleep(ctx context.Context) (*processOwnedWait, error) {
	defer a.release()
	// A Stop or the end of this owner that arrived during the stop wins.
	if ctx.Err() != nil || a.recorder.stopAsked() {
		return nil, nil
	}
	s, uid, pane := a.sleeper, a.binding.Agent, a.binding.Pane
	claim, err := a.claim(ctx, nil)
	if err != nil {
		return nil, a.failed(err)
	}
	outcome := "asleep"
	if a.forced {
		outcome = "forced"
	}
	a.recorder.journal.RecordAgentSleep(outcome, uid, pane)
	a.release()
	var result processAgentResumeResult
	for {
		if result, err = claim.WaitPeer(ctx); err == nil {
			break
		}
		if ctx.Err() != nil {
			closeErr := claim.Close()
			if result.Handle == nil {
				return nil, closeErr
			}
			return nil, errors.Join(err, closeErr)
		}
		next, againErr := a.sleepAgain(ctx, claim, result)
		if next == nil {
			// The owner did what a stop or a delete asked of its claim.
			if result.Handle == nil && deferredStopEnded(err) {
				return nil, againErr
			}
			return nil, errors.Join(err, againErr)
		}
		if a.stderr != nil {
			fmt.Fprintf(a.stderr, "agent uid:%s could not be woken and sleeps again: %v\n", uid, err)
		}
		claim = next
		a.recorder.journal.RecordAgentSleep("asleep", uid, pane)
	}
	a.recorder.journal.RecordAgentSleep("woken", uid, pane)
	changed, controls, attention, err := result.resumeSynchronization(s.agents.rebind.create)
	if err != nil {
		return nil, errors.Join(result.fail(err), claim.Close())
	}
	next := result.ownedWait(changed, controls, attention)
	return &next, claim.Close()
}

// claim makes the waiting claim of this owner. The caller holds the target's
// dispatch lock. parked names what an earlier wake already failed on.
func (a *processAsleep) claim(ctx context.Context, parked map[string]bool) (*deferredProcessClaim, error) {
	claim, err := a.sleeper.agents.claimDeferredProcess(ctx, processAgentResumeOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: a.binding.Agent}}, parked != nil, nil)
	if err != nil {
		return nil, err
	}
	claim.slept, claim.parked, claim.stderr = true, parked, a.stderr
	// Messages accepted while the provider stopped are held, in their order,
	// before a waiting sender can take the lock.
	if err := claim.holdUnsubmitted(); err != nil {
		return nil, errors.Join(err, claim.Close())
	}
	return claim, nil
}

// sleepAgain replaces the claim whose wake failed by one that waits on the
// generation the wake left. What was held when that wake began is delivered
// with the next one but starts none, so nothing repeats a wake by itself. A nil
// claim leaves the Agent offline: a stop was asked, the claim failed before it
// woke anything, or no claim can be made.
func (a *processAsleep) sleepAgain(ctx context.Context, claim *deferredProcessClaim, result processAgentResumeResult) (*deferredProcessClaim, error) {
	agents, uid := a.sleeper.agents, a.binding.Agent
	stopped := result.owner.stopRecorder.stopAsked() || claim.stopAsked(metadataProcessBinding(result.Binding))
	locker, ok := agents.messageStore.(interface {
		LockTargetDispatchContext(context.Context, string, time.Duration) (func(), error)
	})
	if stopped || !ok {
		return nil, claim.Close()
	}
	// Without a wake that began, sleeping again would park messages that never
	// had one, or fail the same way at once.
	if !claim.woke {
		return nil, a.failed(errors.Join(errors.New("the waiting claim ended before a wake began"), claim.Close()))
	}
	// A sender that meets no claim waits for this lock and then finds the next.
	unlock, err := locker.LockTargetDispatchContext(ctx, uid, agentMessageReleaseLockWait)
	if err != nil {
		return nil, a.failed(errors.Join(err, claim.Close()))
	}
	defer unlock()
	if err = claim.Close(); err != nil {
		return nil, a.failed(err)
	}
	// Without a claim nothing new is held, so a list that could not be read when
	// the wake began is replaced by what is held now.
	parked := claim.tried
	if parked == nil {
		if parked = claim.heldRefs(); parked == nil {
			return nil, a.failed(errors.New("process-host-unavailable: deferred message store unavailable"))
		}
	}
	next, err := a.claim(ctx, parked)
	if err == nil {
		return next, nil
	}
	if ctx.Err() != nil {
		return nil, err
	}
	// No later claim can deliver to an ended conversation that is not
	// resumable, so the senders learn it now.
	registry, readErr := agents.loadRegistry()
	if readErr != nil {
		return nil, a.failed(err)
	}
	if agent, found := registry.Agent(uid); found && agent.Status.Phase == coremetadata.PhaseOffline && processResumeCandidateToken(registry, uid) == processResumeNotResumable {
		if held, heldErr := claim.held(); heldErr == nil {
			for _, record := range held {
				_, _ = agents.terminalCoordination(record, coremessage.EventFail, processResumeRefused, false, nil)
			}
		}
	}
	return nil, a.failed(err)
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

// startWatch watches the generations that may sleep: headless ones only.
func (w processOwnedWait) startWatch(ctx context.Context) (*processIdleSleeper, *processIdleWatch) {
	sleeper := processIdleSleeperFrom(ctx)
	if sleeper == nil || processOwnerMode(ctx) != processHostOwnerDetached {
		return nil, nil
	}
	var handle processIdleHandle
	switch owned := w.owner.Handle.(type) {
	case processIdleHandle:
		handle = owned
	case codexIdleHandle:
		handle = codexSleeper{ctx: ctx, handle: owned}
	default:
		return nil, nil
	}
	return sleeper, sleeper.watch(ctx, handle, w.binding)
}

// codexIdleHandle is what the watch needs of a Codex handle.
type codexIdleHandle interface {
	IdleNotified(processhost.Binding, int) (processhost.IdleReport, error)
	StopIfIdle(context.Context, processhost.Binding, int, time.Duration) (processhost.IdleReport, bool, error)
	Rollout() string
}

// codexSleeper fits a Codex handle to the watch. Its first look reads no more
// than what the provider reported; StopIfIdle asks the app-server.
type codexSleeper struct {
	ctx    context.Context
	handle codexIdleHandle
}

func (c codexSleeper) IdleReport(binding processhost.Binding, held int) (processhost.IdleReport, error) {
	return c.handle.IdleNotified(binding, held)
}

func (c codexSleeper) StopIfIdle(binding processhost.Binding, held int, after time.Duration) (processhost.IdleReport, bool, error) {
	ctx, cancel := context.WithTimeout(c.ctx, codexIdleReadLimit)
	defer cancel()
	return c.handle.StopIfIdle(ctx, binding, held, after)
}

func (c codexSleeper) rollout() string { return c.handle.Rollout() }
