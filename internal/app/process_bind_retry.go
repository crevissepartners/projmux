package app

import (
	"context"
	"errors"
	"sync"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// processBindFailure is why a session binding of a detached startup still
// fails, for the owner to tell its caller.
type processBindFailure struct {
	mu  sync.Mutex
	err error
}

type processBindFailureKey struct{}

func processBindFailureOf(ctx context.Context) *processBindFailure {
	f, _ := ctx.Value(processBindFailureKey{}).(*processBindFailure)
	return f
}

func (f *processBindFailure) set(err error) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *processBindFailure) get() error {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

type processBindUpdate = func(func(*coremetadata.Registry) error) error

// processBindWriter writes the session binding of one run. It is used by one
// goroutine at a time.
type processBindWriter struct {
	store *intmetadata.Store
	// lockTimeout is the last write's error when it gave up on the Registry
	// lock. No other one queues while that holder still has it.
	lockTimeout error
	failing     bool
}

// write runs one transaction, with the checks around it, and says what a failure
// means. A refusal by the transaction read a whole Registry, so it judged this
// run and is returned as it is, like the proof of a check. Any other failure is
// ErrNotJudged: the Registry could not be locked, read or written, or a check
// could not be made. The owner journals the first one and the recovery.
func (w *processBindWriter) write(ctx context.Context, transaction func(processBindUpdate) error) error {
	if w.lockTimeout != nil && w.store.LockHeld() {
		return w.lockTimeout
	}
	w.lockTimeout = nil
	refused := false
	err := transaction(func(fn func(*coremetadata.Registry) error) error {
		_, _, err := w.store.UpdateConvergentContext(ctx, func(reg *coremetadata.Registry) error {
			err := fn(reg)
			refused = err != nil
			return err
		})
		return err
	})
	switch {
	case err == nil:
		if w.failing {
			processStopRecorder(ctx).recordUnverified(nil, true)
		}
		w.failing = false
		processBindFailureOf(ctx).set(nil)
	case !refused && processhost.Unjudged(err) && ctx.Err() == nil:
		processBindFailureOf(ctx).set(err)
		err = notJudged(err)
		if errors.Is(err, intmetadata.ErrLockTimeout) {
			w.lockTimeout = err
		}
		if !w.failing {
			processStopRecorder(ctx).recordUnverified(err, false)
		}
		w.failing = true
	}
	return err
}

// retryProcessBinding repeats bind while it proves nothing about the run, as
// long as the caller waits and the provider is there.
func retryProcessBinding(ctx context.Context, handle *processhost.CodexHandle, b processhost.Binding, bind func() error) error {
	for wait := processhost.CommitRetryMin; ; wait = min(2*wait, processhost.CommitRetryMax) {
		err := bind()
		if !errors.Is(err, processhost.ErrNotJudged) {
			return err
		}
		if snapshot, observeErr := handle.Observe(b); observeErr != nil || snapshot.State != "ready" {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
	}
}
