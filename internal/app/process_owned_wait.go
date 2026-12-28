package app

import (
	"context"
	"errors"
	"fmt"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// processOwnerTrigger ends an owned lifetime by calling end once its condition
// holds. It must return promptly; a blocking watch runs in its own goroutine.
// A nil trigger adds nothing: the caller already watches, or the lifetime is a
// typed consumer's context.
type processOwnerTrigger func(end context.CancelFunc)

// processOwnerLifetime describes the launcher-owned lifetime before the provider
// starts. stdinEOF is the EOF shutdown trigger; nil means only the caller's
// explicit stop or signal context ends ownership. The caller starts this trigger
// once (possibly before a deferred claim), and uses the same context for launch
// and owned Wait. It never changes an already published endpoint's mode.
type processOwnerLifetime struct {
	stdinEOF processOwnerTrigger
}

type processOwnerLifetimeKey struct{}

func (l processOwnerLifetime) withContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, processOwnerLifetimeKey{}, l)
}

func processOwnerMode(ctx context.Context) string {
	lifetime, explicit := ctx.Value(processOwnerLifetimeKey{}).(processOwnerLifetime)
	if explicit && lifetime.stdinEOF == nil {
		return processHostOwnerDetached
	}
	// Existing typed callers without a lifetime declaration retain foreground.
	return processHostOwnerForeground
}

// processForegroundLifetime is the public CLI owner lifetime: stdin EOF plus
// SIGINT or SIGTERM ends it. Each CLI path starts its EOF watch exactly once.
func processForegroundLifetime() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(context.Background())
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		select {
		case sig := <-signals:
			reason := diagnostics.OwnerStopSIGINT
			if sig == syscall.SIGTERM {
				reason = diagnostics.OwnerStopSIGTERM
			}
			cancel(processStopCause(reason))
		case <-ctx.Done():
		}
	}()
	end := func() { cancel(processStopCause(diagnostics.OwnerStopOther)); signal.Stop(signals) }
	eof := func(context.CancelFunc) {
		processStdinEndTrigger(os.Stdin, func(reason diagnostics.OwnerStopReason) { cancel(processStopCause(reason)) })
	}
	// Preserve the signal/EOF origin through typed handoff contexts that detach
	// cancellation but later bridge owner shutdown back into the owned lifetime.
	return (processOwnerLifetime{stdinEOF: eof}).withContext(context.WithValue(ctx, processForegroundCauseKey{}, ctx)), end
}

// processStdinEOFTrigger is the public CLI trigger: EOF is owner shutdown.
// Provider content never uses the owner's stdout.
func processStdinEOFTrigger(end context.CancelFunc) {
	processStdinEndTrigger(os.Stdin, func(diagnostics.OwnerStopReason) { end() })
}

// A failed stdin read retains shutdown behavior but is not evidence of EOF.
func processStdinEndTrigger(input io.Reader, end func(diagnostics.OwnerStopReason)) {
	go func() {
		_, err := io.Copy(io.Discard, input)
		reason := diagnostics.OwnerStopStdinEOF
		if err != nil {
			reason = diagnostics.OwnerStopOther
		}
		end(reason)
	}()
}

// processGenerationHandle is an owned Handle that asks its host's
// Transactions.Current whether the Registry still holds its generation.
type processGenerationHandle interface {
	CheckGeneration(context.Context, processhost.Binding) error
}

// An owned Wait first checks its generation this long after the ownership line,
// then doubles the interval up to processGenerationCheckMax.
const (
	processGenerationCheckFirst = 30 * time.Second
	processGenerationCheckMax   = 2 * time.Minute
)

// errProcessGenerationAbandoned ends an owned Wait whose generation the
// Registry no longer holds: its provider was stopped and no Wait was recorded.
var errProcessGenerationAbandoned = errors.New("the Registry no longer holds this process generation; its provider was stopped and no Wait was recorded")

// processGenerationSchedule spaces an owned Wait's generation checks.
type processGenerationSchedule struct{ first, max time.Duration }

func (s processGenerationSchedule) next(previous time.Duration) time.Duration {
	first, most := s.first, s.max
	if first <= 0 {
		first, most = processGenerationCheckFirst, processGenerationCheckMax
	}
	if previous <= 0 {
		return first
	}
	return min(2*previous, max(most, first))
}

// checkGeneration reports processhost.ErrStale only when the Registry no longer
// holds this generation; a read failure decides nothing. A generation that is
// not abandoned keeps its lease directory younger than /tmp aging.
func (r *processAgentCreateResult) checkGeneration(ctx context.Context, handle processGenerationHandle) error {
	err := handle.CheckGeneration(ctx, r.Binding)
	if errors.Is(err, processhost.ErrStale) {
		return err
	}
	touchProcessLeaseDir(claudeadapter.ActivationLeaseDir(r.registryPath, r.Binding.Pane, r.Binding.Generation), time.Now())
	return err
}

// touchProcessLeaseDir renews a live generation's lease directory, so tmpfiles
// aging (`Q /tmp ... 10d`) never removes it under a long-lived owner. Only a
// private directory of this uid is touched; a missing one is not created. The
// sockets in it are left alone: their owners recognize them by change time,
// and aging skips sockets that are still bound.
func touchProcessLeaseDir(dir string, now time.Time) {
	if privateClaudeLeaseDir(dir) {
		_ = os.Chtimes(dir, now, now)
	}
}

// processOwnedWait is the one owned Wait tail of a process generation after
// its ownership line: create, resume, deferred claim, relaunch, and deferred
// relaunch. Snapshots are synchronized until the lifetime ends, the actual
// Wait is recorded, and controls and attention are closed before the Wait
// exit is returned.
type processOwnedWait struct {
	owner     *processAgentCreateResult
	binding   processhost.Binding
	changed   func(processhost.Snapshot) error
	controls  func(context.Context) error
	attention func() error
	// endedElsewhere lets the Registry explain a failed end another process
	// took over before fail applies the path's own guidance.
	endedElsewhere bool
	// fail maps a failed end; nil returns the joined error unchanged.
	fail func(error) error
	// sweeps spaces the looks for Agents of a lost host; zero is the default.
	sweeps processGenerationSchedule
}

// run starts trigger with end, then owns the Wait until ctx ends or the child
// exits. An owner that put its idle provider to sleep goes on to own the Wait
// of the generation that wakes it.
func (w processOwnedWait) run(ctx context.Context, end context.CancelFunc, trigger processOwnerTrigger, stderr io.Writer) error {
	for {
		// Nothing of a retired generation stays referenced while asleep.
		asleep, err := w.runGeneration(ctx, end, trigger, stderr)
		if asleep == nil {
			return err
		}
		next, err := asleep.sleep(ctx)
		if next == nil {
			return err
		}
		w, trigger = *next, nil
	}
}

// runGeneration owns one generation's Wait. A non-nil processAsleep is a
// generation the owner stopped to put to sleep, with the dispatch lock held.
func (w processOwnedWait) runGeneration(ctx context.Context, end context.CancelFunc, trigger processOwnerTrigger, stderr io.Writer) (*processAsleep, error) {
	if w.owner.stopRecorder == nil {
		_, w.owner.stopRecorder = newProcessOwnerStop(ctx, w.owner.registryPath, w.binding)
	}
	w.owner.stopRecorder.setStderr(stderr)
	if trigger != nil {
		if _, ok := ctx.Value(processOwnerLifetimeKey{}).(processOwnerLifetime); ok {
			processStartStdinEOF(ctx, end)
		} else {
			trigger(end)
		}
	}
	defer startLostHostSweep(ctx, w.owner.registryPath, w.sweeps)()
	sleeper, watch := w.startWatch(ctx)
	synchronize := processSnapshotSynchronizer(w.changed, func(snapshot processhost.Snapshot) error {
		if len(snapshot.Pending) > 0 {
			return w.controls(context.WithoutCancel(ctx))
		}
		return nil
	})
	snapshot, waitErr := w.owner.waitProcessAgentWithAttention(ctx, func(snapshot processhost.Snapshot) error {
		// A synchronization that meets the stop for sleep has nothing to do:
		// controls close after the Wait.
		if err := synchronize(snapshot); !errors.Is(err, processhost.ErrClaudeGoingToSleep) {
			return err
		}
		return nil
	}, w.attention)
	// A claim file this owner could not close would outlive it and refuse a
	// later relaunch or delete.
	if sleeper != nil {
		_ = sleeper.agents.closeLeftoverClaim(w.binding)
	}
	var asleep *processAsleep
	// failed marks an end that leaves a generation stopped for sleep without a
	// claim; a Stop or the end of this owner is no failure to report.
	failed := func(cause error) error { return cause }
	handedOver := false
	if watch != nil && watch.join() {
		asleep = &processAsleep{sleeper: sleeper, stoppedAt: watch.stoppedAt, unlock: watch.unlock, binding: w.binding, registryPath: w.owner.registryPath, provider: w.owner.Provider, recorder: w.owner.stopRecorder, stderr: stderr, waitRecorded: w.owner.waitRecorded}
		defer func() {
			if !handedOver {
				asleep.release()
			}
		}()
		failed = func(cause error) error {
			if ctx.Err() != nil || asleep.recorder.stopAsked() {
				return cause
			}
			return asleep.failed(cause)
		}
	}
	// A closed authority still closes answer records and projects termination.
	controlErr := w.controls(context.Background())
	if errors.Is(controlErr, processhost.ErrClosed) || errors.Is(controlErr, processhost.ErrStale) || savedQuestionsRetryable(controlErr) || savedApprovalsUnreadable(controlErr) {
		controlErr = nil
	}
	if err := errors.Join(waitErr, controlErr, w.attention()); err != nil {
		if errors.Is(waitErr, errProcessGenerationAbandoned) {
			// Another process owns what follows; this owner's cleanup guidance
			// would act on a generation it no longer holds.
			if ended, ok := processOwnerEnded(w.owner.registryPath, w.binding, false, snapshot, err, stderr); ok {
				return nil, ended
			}
			return nil, fmt.Errorf("agent uid:%s generation %s: %w", w.binding.Agent, w.binding.Generation, err)
		}
		if w.endedElsewhere {
			if ended, ok := processOwnerEnded(w.owner.registryPath, w.binding, w.owner.waitRecorded, snapshot, err, stderr); ok {
				return nil, ended
			}
		}
		if w.fail != nil {
			return nil, failed(w.fail(err))
		}
		return nil, failed(err)
	}
	if exit := processWaitExit(snapshot); exit != nil {
		// A stop for sleep that only a kill finished still ends in a claim,
		// which itself requires a resumable record of this generation.
		if asleep == nil || !snapshot.ForcedStop() || !sleeper.canWake(w.binding, watch.handle) {
			return nil, failed(exit)
		}
		asleep.forced = true
	}
	handedOver = asleep != nil
	return asleep, nil
}
