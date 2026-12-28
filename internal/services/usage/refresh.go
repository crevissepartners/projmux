package usage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/crevissepartners/projmux/internal/core/usage"
	codexadapter "github.com/crevissepartners/projmux/internal/core/usage/adapters/codex"
	"github.com/crevissepartners/projmux/internal/diagnostics"
)

// The status line's refresh, shared by the CLI and the public SDK. It starts
// neither a Codex daemon nor the native watcher; callers build the manager with
// the read-only Codex adapter.

// StatusRefreshThrottle is the minimum interval between adapter walks of a
// status-line refresh or of the status bar's refresh gesture. tmux redraws the
// status line every 5s by default; 30s gives the cache breathing room while the
// numbers stay fresh on a human timescale. Adapters raise it through their
// ThrottleHint.
const StatusRefreshThrottle = 30 * time.Second

const (
	// NativeWatcherHeartbeatName is the marker, in the usage state dir, a
	// running native watcher keeps fresh.
	NativeWatcherHeartbeatName = ".codex-native-rate-limit-watcher.heartbeat"
	// NativeWatcherHeartbeatFresh is how old that marker may be while the
	// watcher still counts as running.
	NativeWatcherHeartbeatFresh = 4 * time.Second
	// NativeEventBatchMaxAge is how old a published batch may be and still
	// stand in for Codex's own collection.
	NativeEventBatchMaxAge = 30 * time.Second
)

// StatusRefresher runs one status-line refresh. Now, HeartbeatFresh and
// BatchMaxAge must be set. Journal is called only when there is a row to write.
type StatusRefresher struct {
	Now            func() time.Time
	HeartbeatFresh time.Duration
	BatchMaxAge    time.Duration
	Journal        func() *diagnostics.UsageRecorder
}

// Refresh applies a fresh native event batch from stateDir, then walks every
// adapter past its floor. An empty stateDir applies no batch.
func (r StatusRefresher) Refresh(ctx context.Context, mgr *usage.Manager, stateDir string) (bool, error) {
	var refreshErr error
	accepted := false
	if stateDir != "" {
		accepted, refreshErr = r.applyFreshNativeEventBatch(mgr, stateDir)
	}
	// Accepting a batch refreshes Codex and only Codex, so it stands in
	// for the Codex source decision on this tick — not for the adapter
	// walk. Any other adapter past its own floor is still due and is
	// collected here; otherwise a watcher that publishes on every tick
	// starves the 5-minute Claude adapter indefinitely.
	var exclude []string
	if accepted {
		exclude = append(exclude, codexadapter.Name)
	}
	collected, collectErr := mgr.MaybeCollectExcept(ctx, StatusRefreshThrottle, exclude...)
	return accepted || collected, errors.Join(refreshErr, collectErr)
}

// Record journals a status refresh that refreshed something or failed. The
// status segment stays silent by contract, so the journal is the only place a
// repeated collection failure on this path becomes visible.
func (r StatusRefresher) Record(refreshed bool, refreshErr error, snaps []usage.Snapshot, started time.Time) {
	if refreshed || refreshErr != nil {
		RecordCollectDiagnostics(r.Journal, refreshErr, snaps, started)
	}
}

// Background is a refresh without rendering: Refresh, then Record over the
// saved rows of models. snaps is nil when the saved state cannot be read; a
// refresh that failed is then still journaled.
func (r StatusRefresher) Background(ctx context.Context, mgr *usage.Manager, stateDir string, models []string) (refreshed bool, snaps []usage.Snapshot, err error) {
	started := time.Now()
	refreshed, err = r.Refresh(ctx, mgr, stateDir)
	return refreshed, r.recordSaved(mgr, refreshed, err, models, started), err
}

// Gesture is the throttled refresh a user asks for, without a native event
// batch: every adapter past its floor, then Record as Background does.
func (r StatusRefresher) Gesture(ctx context.Context, mgr *usage.Manager, models []string) (bool, error) {
	started := time.Now()
	refreshed, err := mgr.MaybeCollect(ctx, StatusRefreshThrottle)
	r.recordSaved(mgr, refreshed, err, models, started)
	return refreshed, err
}

// recordSaved records a refresh over the saved rows of models and returns them.
func (r StatusRefresher) recordSaved(mgr *usage.Manager, refreshed bool, refreshErr error, models []string, started time.Time) []usage.Snapshot {
	saved, loadErr := mgr.LoadAll()
	if loadErr != nil {
		if refreshErr != nil {
			r.Record(refreshed, refreshErr, nil, started)
		}
		return nil
	}
	snaps := filterSnapshotsByModels(saved, models)
	r.Record(refreshed, refreshErr, snaps, started)
	return snaps
}

// applyFreshNativeEventBatch returns accepted=true only after a live watcher
// produced a valid, newer native-only batch. Once accepted, the caller must
// not invoke Codex's native-read/rollout source decision in that refresh even
// if the public store write fails.
func (r StatusRefresher) applyFreshNativeEventBatch(manager *usage.Manager, stateDir string) (accepted bool, err error) {
	if manager == nil {
		return false, nil
	}
	now := r.Now().UTC()
	if !NativeWatcherMarkerFresh(filepath.Join(stateDir, NativeWatcherHeartbeatName), now, r.HeartbeatFresh) {
		return false, nil
	}
	batch, err := codexadapter.NewNativeEventCache(stateDir, r.Now).Load()
	if err != nil {
		return false, nil
	}
	age := now.Sub(batch.ObservedAt)
	if age < -time.Second || age > r.BatchMaxAge {
		return false, nil
	}
	state, err := manager.LoadState()
	if err != nil {
		return false, nil
	}
	latest := time.Time{}
	for _, snapshot := range state.Snapshots {
		if strings.EqualFold(strings.TrimSpace(snapshot.Model), codexadapter.Name) && snapshot.UpdatedAt.After(latest) {
			latest = snapshot.UpdatedAt
		}
	}
	if !batch.ObservedAt.After(latest) {
		return false, nil
	}
	_, err = manager.ApplySnapshots(codexadapter.Name, batch.Snapshots)
	return true, err
}

// NativeWatcherMarkerFresh reports whether the regular marker file at path was
// touched within maxAge of now.
func NativeWatcherMarkerFresh(path string, now time.Time, maxAge time.Duration) bool {
	if maxAge <= 0 {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	age := now.UTC().Sub(info.ModTime().UTC())
	return age >= -time.Second && age <= maxAge
}
