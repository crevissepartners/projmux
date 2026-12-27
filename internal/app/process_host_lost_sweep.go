package app

import (
	"context"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// startLostHostSweep looks, beside an owner's Wait, for process Agents that a
// host which could not record its end left Running, and makes them Offline. No
// resident process does it otherwise. A failed look is made again on schedule.
// The returned function ends the sweep.
func startLostHostSweep(ctx context.Context, registryPath string, schedule processGenerationSchedule) func() {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		var interval time.Duration
		for {
			interval = schedule.next(interval)
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				_, _ = retireLostProcessHosts(ctx, registryPath)
			}
		}
	}()
	return cancel
}

// recordProcessChild records the birth of an owned provider child. The evidence
// that lets others prove its loss goes first; without it the Agent only keeps
// needing an explicit mark-offline, so a failure does not stop the launch.
func recordProcessChild(ctx context.Context, registryPath string, activation coremetadata.ProcessActivation) error {
	_ = mutationruntime.RecordVisibleProcessOwner(registryPath, activation)
	_, _, err := intmetadata.NewStore(registryPath).UpdateConvergent(func(reg *coremetadata.Registry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return intmetadata.DefaultMutator().RecordProcessChild(reg, activation)
	})
	return err
}

func retireLostProcessHosts(ctx context.Context, registryPath string) ([]string, error) {
	journal, err := terminationJournalForRegistryPath(registryPath)
	if err != nil {
		return nil, err
	}
	store := intmetadata.NewStore(registryPath)
	return mutationruntime.LostProcessHostRetirer{
		Load: store.LoadReadOnlyReused, Update: store.UpdateConvergentContext, Mutator: intmetadata.DefaultMutator(),
		Receipts: journal.read, RegistryPath: registryPath,
	}.Retire(ctx)
}
