package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/app/usagecmd"
	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/usage"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// TestUsageDisplaySDKCLIParity reads one saved cache and one set of Settings
// through ReadUsageDisplay and through what the status bar segment and usage
// popup use, and holds rows, labels, fallback marks and sync state equal.
func TestUsageDisplaySDKCLIParity(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("PROJMUX_USAGE_STATE_DIR", "")
	c, _, paths := settingsClient(t, root)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	cmd := usagecmd.New(func() time.Time { return now })
	file, err := cmd.SnapshotCacheFile()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.UsageCacheFile(); err != nil || got != file {
		t.Fatalf("cache file = %q %v, want %q", got, err, file)
	}
	empty, err := c.ReadUsageDisplay(ctx, core.UsageDisplayRequest{})
	if err != nil || len(empty.HUD) != 0 || len(empty.Rows) != 0 || !empty.LastSync.IsZero() || empty.LastSyncSource != "" || empty.SyncStale || !empty.CacheModTime.IsZero() {
		t.Fatalf("missing cache = %+v %v", empty, err)
	}

	resets := now.Add(time.Hour)
	label := "Named #label"
	store := usage.NewStore(paths.StateDir + "/usage")
	state := usage.State{Snapshots: []usage.Snapshot{
		{Model: "codex", Window: usage.Window5h, Bucket: "codex", Pct: 61, ResetsAt: resets, UpdatedAt: now, Source: usage.SourceRollout},
		{Model: "codex", Window: usage.WindowWeekly, Bucket: "codex", Pct: 23, ResetsAt: resets, UpdatedAt: now, Source: usage.SourceAppServer, RateLimit: &usage.RateLimitMetadata{Label: &label}},
		{Model: "codex", Window: usage.WindowWeekly, Bucket: "other\nbucket", Pct: 90, UpdatedAt: now},
		{Model: "claude", Window: usage.Window5h, Pct: 40, ResetsAt: resets, UpdatedAt: now},
		{Model: "claude", Window: usage.WindowWeekly, UpdatedAt: now},
		{Model: "claude", Window: usage.WindowQuota, Bucket: "group", UpdatedAt: now, NamedQuota: &usage.NamedQuota{IsActive: true}},
		{Model: "claude", Window: usage.WindowQuota, Bucket: "inactive", Pct: 5, UpdatedAt: now, NamedQuota: &usage.NamedQuota{}},
		{Model: "claude", Window: usage.WindowContext, Pct: 70, UpdatedAt: now},
		{Model: "antigravity", Window: usage.WindowWeekly, Bucket: "sample-weekly", Pct: 46, ResetsAt: resets, UpdatedAt: now},
	}, LastCollect: map[string]time.Time{"claude": now.Add(-time.Hour), "codex": now.Add(-2 * time.Minute)}}
	if err := store.SaveState(state); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveAIEnabledAgentsFile(paths.AIEnabledAgentsFile(), []config.AIAgentProvider{
		config.AIAgentProvider(aiprovider.Claude), config.AIAgentProvider(aiprovider.Codex), config.AIAgentProvider(aiprovider.Antigravity),
	}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveStatusbarVisibilityFile(paths.StatusbarAgentUsageWindowVisibilityFile(string(aiprovider.Codex), "5h"), config.StatusbarVisibilityOn); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	raw, unsupported, mtime, err := cmd.CachedState()
	if err != nil {
		t.Fatal(err)
	}
	bar := statusbarUsageStateFromCache(raw, mtime)
	bar.Unsupported = unsupported
	got, err := c.ReadUsageDisplay(ctx, core.UsageDisplayRequest{})
	if err != nil {
		t.Fatal(err)
	}

	same := func(name string, rows []core.UsageDisplayRow, want []usage.Snapshot) {
		t.Helper()
		if len(want) == 0 || len(rows) != len(want) {
			t.Fatalf("%s: %d rows, CLI %d", name, len(rows), len(want))
		}
		for i, snapshot := range want {
			row := rows[i]
			if encodedJSON(t, row.Snapshot) != encodedJSON(t, snapshot) || row.WindowLabel != usagecmd.SnapshotWindowLabel(snapshot) || row.Fallback != usagecmd.FallbackProvenance(snapshot) {
				t.Fatalf("%s row %d = %+v, CLI %+v", name, i, row, snapshot)
			}
		}
	}
	same("popup", got.Rows, statusbarUsagePopupSnapshots(bar.Snapshots))
	same("hud", got.HUD, cmd.HUDSnapshots(raw.Snapshots))
	if len(got.HUD) != 3 || !got.HUD[1].Fallback {
		t.Fatalf("saved visibility is not applied: %+v", got.HUD)
	}
	popup := strings.Join(statusbarUsagePopupLines(bar, now, 120), "\n")
	cliRows := statusbarUsageRowsAt(bar.Snapshots, now)
	if len(cliRows) != len(got.Rows) {
		t.Fatalf("popup text rows %d, SDK %d", len(cliRows), len(got.Rows))
	}
	for i, row := range got.Rows {
		if cliRows[i].window != row.WindowLabel {
			t.Fatalf("popup window %d = %q, SDK %q", i, cliRows[i].window, row.WindowLabel)
		}
	}
	if len(got.Unsupported) != 0 || len(unsupported) != 0 {
		t.Fatalf("unsupported = %+v, CLI %+v", got.Unsupported, unsupported)
	}
	if !strings.Contains(popup, "sample-weekly") {
		t.Fatalf("popup lacks the Antigravity weekly row:\n%s", popup)
	}
	if !got.LastSync.Equal(bar.LastSync) || got.LastSyncSource != bar.LastSyncSource || got.LastSyncSource != core.UsageSyncSourceLastCollect || !got.SyncStale || !got.CacheModTime.Equal(mtime) {
		t.Fatalf("sync = %v %q %v, CLI %v %q", got.LastSync, got.LastSyncSource, got.SyncStale, bar.LastSync, bar.LastSyncSource)
	}

	var asked []string
	visible := func(provider, window string) bool {
		asked = append(asked, provider+"/"+window)
		return provider != string(aiprovider.Claude)
	}
	filtered, err := c.ReadUsageDisplay(ctx, core.UsageDisplayRequest{Visible: visible})
	if err != nil {
		t.Fatal(err)
	}
	wantAsked := []string{"claude/", "claude/5h", "claude/weekly", "codex/", "codex/5h", "codex/weekly"}
	if !reflect.DeepEqual(asked, wantAsked) {
		t.Fatalf("asked %v, want %v", asked, wantAsked)
	}
	same("caller HUD", filtered.HUD, usagecmd.HUDSnapshotsWithVisibility(raw.Snapshots, func(provider aiprovider.ID, _ string) bool {
		return provider != aiprovider.Claude
	}))
	same("caller popup", filtered.Rows, statusbarUsagePopupSnapshots(bar.Snapshots))

	labelled := -1
	for i, row := range got.Rows {
		if row.Snapshot.RateLimit != nil {
			labelled = i
		}
	}
	if labelled < 0 {
		t.Fatal("no row carries rate limit metadata")
	}
	*got.Rows[labelled].Snapshot.RateLimit.Label = "changed"
	again, err := c.ReadUsageDisplay(ctx, core.UsageDisplayRequest{})
	if err != nil || *again.Rows[labelled].Snapshot.RateLimit.Label != label {
		t.Fatalf("display aliases saved values: %v", err)
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("read changed the cache: %v", err)
	}

	// Without a collection time the sync time is the cache file's.
	if err := store.SaveState(usage.State{Snapshots: state.Snapshots}); err != nil {
		t.Fatal(err)
	}
	byMTime, err := c.ReadUsageDisplay(ctx, core.UsageDisplayRequest{})
	if err != nil || byMTime.LastSyncSource != core.UsageSyncSourceCacheMTime || !byMTime.LastSync.Equal(byMTime.CacheModTime) || byMTime.SyncStale {
		t.Fatalf("mtime sync = %+v %v", byMTime, err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.ReadUsageDisplay(canceled, core.UsageDisplayRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled = %v", err)
	}
}
