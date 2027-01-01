package app

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/crevissepartners/projmux/internal/diagnostics"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// processStopIfIdle is the owner action that stops its provider only while
// nothing is at work. An owner that lacks it refuses it as unsupported.
const processStopIfIdle = "stop-if-idle"

// processStopAction reports an action that ends the provider, which is admitted
// by ownership alone.
func processStopAction(action string) bool {
	return action == "stop" || action == "delete-stop" || action == processStopIfIdle
}

// stopIfIdle and its Codex form judge and stop under the locks of the host. The
// stop is recorded only once it is decided, so a refused one leaves no trace
// that would keep this owner from putting its provider to sleep later.
func (s *claudeProcessService) stopIfIdle(r processForegroundRequest) error {
	binding := r.Authority.Binding
	return stopIdleProcess(s.registryPath, binding, s.handle.Observe, func(held func() int) error {
		return s.handle.StopNowIfIdle(binding, held, r.Accept, func() { s.stopRecorder.record(diagnostics.OwnerStopControl) })
	})
}

func (e *codexProcessEndpoint) stopIfIdle(ctx context.Context, r processForegroundRequest) error {
	binding := r.Authority.Binding
	return stopIdleProcess(e.registryPath, binding, e.handle.Observe, func(held func() int) error {
		bounded, cancel := context.WithTimeout(ctx, codexIdleReadLimit)
		defer cancel()
		return e.handle.StopNowIfIdle(bounded, binding, held, r.Accept, func() { e.stopRecorder.record(diagnostics.OwnerStopControl) })
	})
}

// stopIdleProcess lets stop count the messages on their way, which the host does
// not see, and keeps the Agent's dispatch lock until stop has decided, so that
// none is being handed over in between. A send that holds the lock is work. The
// lock does not keep a message from being accepted, so stop counts at the moment
// it decides.
func stopIdleProcess(registryPath string, binding processhost.Binding, observe func(processhost.Binding) (processhost.Snapshot, error), stop func(held func() int) error) error {
	asleep := func() bool {
		snap, err := observe(binding)
		return err == nil && snap.GoingToSleep()
	}
	fixed := func(count int) func() int { return func() int { return count } }
	// The owner keeps the lock while it puts its provider to sleep.
	if asleep() {
		return stop(fixed(0))
	}
	store := messagestore.NewBoundedWaitStore(filepath.Dir(filepath.Dir(registryPath))).WithLockWait(codexIdleStoreWait)
	unlock, err := store.LockTargetDispatch(binding.Agent, codexIdleStoreWait)
	if errors.Is(err, messagestore.ErrBusy) {
		// Should it begin to sleep only now, stop sees that itself.
		return stop(fixed(1))
	}
	if err != nil {
		return stop(fixed(-1))
	}
	defer unlock()
	return stop(func() int {
		held, err := store.KeepsAwake(binding.Agent, binding.Pane, binding.Generation, time.Now())
		if err != nil {
			return -1
		}
		return held
	})
}
