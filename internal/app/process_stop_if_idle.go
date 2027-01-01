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
	return stopIdleProcess(s.registryPath, binding, s.handle.Observe, func(waiting processhost.WaitingMessages) error {
		return s.handle.StopNowIfIdle(binding, waiting, r.Accept, func() { s.stopRecorder.record(diagnostics.OwnerStopControl) })
	})
}

func (e *codexProcessEndpoint) stopIfIdle(ctx context.Context, r processForegroundRequest) error {
	binding := r.Authority.Binding
	return stopIdleProcess(e.registryPath, binding, e.handle.Observe, func(waiting processhost.WaitingMessages) error {
		bounded, cancel := context.WithTimeout(ctx, codexIdleReadLimit)
		defer cancel()
		return e.handle.StopNowIfIdle(bounded, binding, waiting, r.Accept, func() { e.stopRecorder.record(diagnostics.OwnerStopControl) })
	})
}

// stopIdleProcess lets stop count the messages on their way, which the host does
// not see, and keeps the Agent's dispatch lock until stop has decided, so that
// none is being handed over in between. The lock does not keep a message from
// being accepted, so stop counts at the moment it decides.
func stopIdleProcess(registryPath string, binding processhost.Binding, observe func(processhost.Binding) (processhost.Snapshot, error), stop func(processhost.WaitingMessages) error) error {
	store := messagestore.NewBoundedWaitStore(filepath.Dir(filepath.Dir(registryPath))).WithLockWait(codexIdleStoreWait)
	count := func(bool) int {
		held, err := store.KeepsAwake(binding.Agent, binding.Pane, binding.Generation, time.Now())
		if err != nil {
			return -1
		}
		return held
	}
	// The owner itself keeps the lock while it puts its provider to sleep.
	if snap, err := observe(binding); err == nil && snap.GoingToSleep() {
		return stop(count)
	}
	unlock, err := store.LockTargetDispatch(binding.Agent, codexIdleStoreWait)
	if err != nil {
		return stop(func(asleep bool) int {
			switch {
			case asleep:
				return count(asleep)
			case errors.Is(err, messagestore.ErrBusy):
				return 1 // a send that holds the lock is work
			default:
				return -1
			}
		})
	}
	defer unlock()
	return stop(count)
}
