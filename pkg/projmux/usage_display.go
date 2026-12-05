package projmux

import (
	"context"
	"time"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/core/usage"
	savedusage "github.com/crevissepartners/projmux/internal/services/usage"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// ReadUsageDisplay reads what the status bar's usage segment and usage popup
// show from the saved state GetUsage reads: their rows, labels, fallback
// classification and sync time, chosen by the rules the CLI uses. The HUD rows
// are those before the bar leaves any out for width. It never collects usage or
// calls a provider, and writes what GetUsage writes (private-permission
// repair). The result is a copy the caller owns. It refuses as GetUsage does.
func (c *Client) ReadUsageDisplay(ctx context.Context, request core.UsageDisplayRequest) (core.UsageDisplay, error) {
	cache, paths, err := c.readUsageCache(ctx)
	if err != nil {
		return core.UsageDisplay{}, err
	}
	var preferences savedusage.HUDPreferences
	if visible := request.Visible; visible != nil {
		preferences = savedusage.HUDPreferencesFrom(func(provider aiprovider.ID, window string) bool {
			return visible(string(provider), window)
		})
	} else {
		preferences = savedusage.SavedHUDPreferences(paths)
	}
	out := core.UsageDisplay{CacheModTime: cache.ModTime, Unsupported: make([]core.UnsupportedUsageProvider, len(cache.Unsupported))}
	if out.HUD, err = usageDisplayRows(savedusage.HUDSnapshots(cache.State.Snapshots, preferences)); err != nil {
		return core.UsageDisplay{}, err
	}
	if out.Rows, err = usageDisplayRows(savedusage.PopupSnapshots(cache.State.Snapshots)); err != nil {
		return core.UsageDisplay{}, err
	}
	for i, provider := range cache.Unsupported {
		out.Unsupported[i] = core.UnsupportedUsageProvider(provider)
		out.Unsupported[i].Label = savedusage.UnsupportedLabel(provider)
	}
	out.LastSync, out.LastSyncSource = savedusage.CacheSync(cache.State.LastCollect, cache.ModTime)
	out.SyncStale = savedusage.SyncStale(out.LastSync, time.Now())
	return out, nil
}

// UsageCacheFile is the saved usage state file GetUsage and ReadUsageDisplay
// read, for a caller that watches it for changes. The file need not exist.
func (c *Client) UsageCacheFile() (string, error) {
	if c.pathsErr != nil {
		return "", c.pathsErr
	}
	return usage.NewStore(c.usageDir).FilePath(), nil
}

// usageDisplayRows labels snapshots and copies them out of the saved state.
func usageDisplayRows(snapshots []usage.Snapshot) ([]core.UsageDisplayRow, error) {
	out := make([]core.UsageDisplayRow, len(snapshots))
	for i, snapshot := range snapshots {
		if err := copyUsage(snapshot, &out[i].Snapshot); err != nil {
			return nil, err
		}
		out[i].WindowLabel = savedusage.SnapshotWindowLabel(snapshot)
		out[i].Fallback = savedusage.FallbackProvenance(snapshot)
	}
	return out, nil
}
