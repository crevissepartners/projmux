package projmux

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/usage"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func newSavedUsageContractFixture(t *testing.T) (*Client, config.Paths, *usage.Store) {
	t.Helper()
	root := t.TempDir()
	paths := config.Paths{ConfigDir: filepath.Join(root, "config"), StateDir: filepath.Join(root, "state")}
	client, err := NewClient(Options{HomeDir: root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir})
	if err != nil {
		t.Fatal(err)
	}
	if err := config.SaveAIEnabledAgentsFile(paths.AIEnabledAgentsFile(), []config.AIAgentProvider{config.AIAgentClaude, config.AIAgentCodex}); err != nil {
		t.Fatal(err)
	}
	return client, paths, usage.NewStore(filepath.Join(paths.StateDir, "usage"))
}

func readUsageContractFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSavedUsageQuotaProjection(t *testing.T) {
	client, _, store := newSavedUsageContractFixture(t)
	now := time.Date(2026, 10, 13, 10, 0, 0, 0, time.UTC)
	resetZero, cadenceZero := int64(0), int64(0)
	modelID, surface := "model-id", "terminal"
	limitID, label := "opaque-id", "Native quota"
	state := usage.State{Snapshots: []usage.Snapshot{
		{Model: "claude", Window: usage.Window5h, Pct: 20, UpdatedAt: now},
		{Model: "claude", Window: usage.WindowContext, Pct: 99},
		{
			Model: "codex", Window: usage.WindowQuota, Bucket: "native", Pct: 50, Source: usage.SourceAppServer,
			ResetInSeconds: &resetZero, ResetsAt: now.Add(time.Hour), UpdatedAt: now,
			NamedQuota: &usage.NamedQuota{Kind: "kind", Group: "group", Severity: "warning", IsActive: true,
				Scope: &usage.NamedQuotaScope{Model: &usage.NamedQuotaModel{ID: &modelID, DisplayName: "model"}, Surface: &surface}},
			RateLimit: &usage.RateLimitMetadata{BucketKey: "native", LimitID: &limitID, Label: &label, Slot: "primary", CadenceMinutes: &cadenceZero},
		},
		{
			Model: "codex", Window: usage.WindowQuota, Bucket: "other", Pct: 0, Source: usage.SourceAppServer,
			NamedQuota: &usage.NamedQuota{IsActive: true, Scope: &usage.NamedQuotaScope{Model: &usage.NamedQuotaModel{DisplayName: "other model"}}},
			RateLimit:  &usage.RateLimitMetadata{BucketKey: "other", Slot: "secondary"},
		},
		{Model: "codex", Window: usage.WindowQuota, Bucket: "inactive", Pct: 30, NamedQuota: &usage.NamedQuota{IsActive: false}},
		{Model: "codex", Window: usage.WindowQuota, Bucket: "unscoped-model", NamedQuota: &usage.NamedQuota{Scope: &usage.NamedQuotaScope{}}},
	}}
	aggregate := core.UsageSnapshot{Model: "claude", Window: "5h", Pct: 20, UpdatedAt: now}
	native := core.UsageSnapshot{
		Model: "codex", Window: "quota", Bucket: "native", Pct: 50, Source: "app-server",
		ResetInSeconds: &resetZero, ResetsAt: now.Add(time.Hour), UpdatedAt: now,
		NamedQuota: &core.NamedQuota{Kind: "kind", Group: "group", Severity: "warning", IsActive: true,
			Scope: &core.NamedQuotaScope{Model: &core.NamedQuotaModel{ID: &modelID, DisplayName: "model"}, Surface: &surface}},
		RateLimit: &core.RateLimitMetadata{BucketKey: "native", LimitID: &limitID, Label: &label, Slot: "primary", CadenceMinutes: &cadenceZero},
	}
	other := core.UsageSnapshot{
		Model: "codex", Window: "quota", Bucket: "other", Source: "app-server",
		NamedQuota: &core.NamedQuota{IsActive: true, Scope: &core.NamedQuotaScope{Model: &core.NamedQuotaModel{DisplayName: "other model"}}},
		RateLimit:  &core.RateLimitMetadata{BucketKey: "other", Slot: "secondary"},
	}
	inactive := core.UsageSnapshot{Model: "codex", Window: "quota", Bucket: "inactive", Pct: 30, NamedQuota: &core.NamedQuota{IsActive: false}}
	unscopedModel := core.UsageSnapshot{Model: "codex", Window: "quota", Bucket: "unscoped-model", NamedQuota: &core.NamedQuota{Scope: &core.NamedQuotaScope{}}}
	file, err := client.UsageCacheFile()
	if err != nil || file != store.FilePath() {
		t.Fatalf("UsageCacheFile = %q, %v; want %q", file, err, store.FilePath())
	}

	// Read twice from one client across two writes of the same cache file.
	// Distinct fixed mtimes avoid depending on the file system's time resolution.
	for _, tc := range []struct {
		name, source    string
		mtime, syncTime time.Time
		collects        map[string]time.Time
		nativePct       float64
	}{
		{name: "no collection yet", source: "cache mtime", mtime: now, syncTime: now, nativePct: 50},
		{name: "new collection", source: "last collect", mtime: now.Add(2 * time.Hour), syncTime: now.Add(time.Hour),
			collects: map[string]time.Time{"claude": now, "codex": now.Add(time.Hour)}, nativePct: 57},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state.LastCollect, state.Snapshots[2].Pct = tc.collects, tc.nativePct
			native.Pct = tc.nativePct
			if err := store.SaveState(state); err != nil {
				t.Fatal(err)
			}
			saved, err := store.LoadState()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(saved.Snapshots, usage.SortedSnapshots(state.Snapshots)) {
				t.Fatalf("stored snapshots = %+v; want all fixture rows, including context", saved.Snapshots)
			}
			if err := os.Chtimes(file, tc.mtime, tc.mtime); err != nil {
				t.Fatal(err)
			}
			before := readUsageContractFile(t, file)
			cache, err := client.GetUsage(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			// Inactive quotas are saved and public cache data, but context is
			// not account usage. Neither appears in the display.
			wantCache := []core.UsageSnapshot{aggregate, inactive, native, other, unscopedModel}
			if !reflect.DeepEqual(cache.Snapshots, wantCache) || !cache.CacheModTime.Equal(tc.mtime) {
				t.Fatalf("GetUsage snapshots = %+v, mtime = %v; want %+v, %v", cache.Snapshots, cache.CacheModTime, wantCache, tc.mtime)
			}
			display, err := client.ReadUsageDisplay(t.Context(), core.UsageDisplayRequest{
				Visible: func(string, string) bool { return true },
			})
			if err != nil {
				t.Fatal(err)
			}
			wantHUD := []core.UsageDisplayRow{{Snapshot: aggregate, WindowLabel: "5h"}}
			wantRows := append(slices.Clone(wantHUD),
				core.UsageDisplayRow{Snapshot: native, WindowLabel: "quota/native · Native quota · model"},
				core.UsageDisplayRow{Snapshot: other, WindowLabel: "quota/other · other model"})
			if !reflect.DeepEqual(display.HUD, wantHUD) || !reflect.DeepEqual(display.Rows, wantRows) {
				t.Fatalf("HUD = %+v, rows = %+v; want %+v, %+v", display.HUD, display.Rows, wantHUD, wantRows)
			}
			if !display.LastSync.Equal(tc.syncTime) || display.LastSyncSource != tc.source || !display.CacheModTime.Equal(tc.mtime) {
				t.Fatalf("display sync = %v (%q), mtime = %v; want %v (%q), %v", display.LastSync, display.LastSyncSource, display.CacheModTime, tc.syncTime, tc.source, tc.mtime)
			}
			if after := readUsageContractFile(t, file); !bytes.Equal(after, before) {
				t.Fatal("public usage reads changed the saved cache bytes")
			}
			info, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(tc.mtime) {
				t.Fatalf("public usage reads changed cache mtime to %v; want %v", info.ModTime(), tc.mtime)
			}
		})
	}
}

func TestSavedUsageDisplayReasonMapping(t *testing.T) {
	client, _, store := newSavedUsageContractFixture(t)
	for _, tc := range []struct {
		internal usage.SnapshotReason
		public   core.SnapshotReason
	}{
		{usage.ReasonAppServerUnavailable, "app-server-unavailable"},
		{usage.ReasonAppServerUnsupported, "app-server-unsupported"},
		{usage.ReasonAccountUnsupported, "account-unsupported"},
		{usage.ReasonAppServerTimeout, "app-server-timeout"},
		{usage.ReasonAppServerProtocol, "app-server-protocol-error"},
		{usage.ReasonAppServerDisconnected, "app-server-disconnected"},
	} {
		t.Run(string(tc.public), func(t *testing.T) {
			if err := store.SaveState(usage.State{Snapshots: []usage.Snapshot{
				{Model: "codex", Window: usage.Window5h, Pct: 25, Source: usage.SourceAppServer, StaleReason: tc.internal},
				{Model: "codex", Window: usage.WindowWeekly, Pct: 40, Source: usage.SourceRollout, FallbackReason: tc.internal},
			}}); err != nil {
				t.Fatal(err)
			}
			display, err := client.ReadUsageDisplay(t.Context(), core.UsageDisplayRequest{
				Visible: func(string, string) bool { return true },
			})
			if err != nil {
				t.Fatal(err)
			}
			want := []core.UsageDisplayRow{
				{Snapshot: core.UsageSnapshot{Model: "codex", Window: "5h", Pct: 25, Source: "app-server", StaleReason: tc.public}, WindowLabel: "5h"},
				{Snapshot: core.UsageSnapshot{Model: "codex", Window: "weekly", Pct: 40, Source: "rollout", FallbackReason: tc.public}, WindowLabel: "weekly", Fallback: true},
			}
			if !reflect.DeepEqual(display.HUD, want) || !reflect.DeepEqual(display.Rows, want) {
				t.Fatalf("HUD = %+v, rows = %+v; want %+v", display.HUD, display.Rows, want)
			}
		})
	}
}

func TestSavedUsageHUDOverrideDoesNotReadOrChangeSavedPreferences(t *testing.T) {
	client, paths, store := newSavedUsageContractFixture(t)
	if err := store.SaveState(usage.State{Snapshots: []usage.Snapshot{
		{Model: "claude", Window: usage.Window5h, Pct: 15},
		{Model: "claude", Window: usage.WindowWeekly, Pct: 25},
		{Model: "codex", Window: usage.WindowWeekly, Pct: 35},
	}}); err != nil {
		t.Fatal(err)
	}
	leaf := paths.StatusbarAgentUsageWindowVisibilityFile("claude", "5h")
	if err := config.SaveStatusbarVisibilityFile(leaf, config.StatusbarVisibilityOff); err != nil {
		t.Fatal(err)
	}
	leafBefore := readUsageContractFile(t, leaf)
	cacheBefore := readUsageContractFile(t, store.FilePath())

	read := func(request core.UsageDisplayRequest) (core.UsageDisplay, []config.FrontRead) {
		t.Helper()
		var observed []config.FrontRead
		restore := config.ObserveFrontReads(func(r config.FrontRead) { observed = append(observed, r) })
		defer restore()
		got, err := client.ReadUsageDisplay(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		return got, observed
	}
	keys := func(rows []core.UsageDisplayRow) []string {
		var out []string
		for _, row := range rows {
			out = append(out, row.Snapshot.Model+"/"+string(row.Snapshot.Window))
		}
		return out
	}
	before, observed := read(core.UsageDisplayRequest{})
	if got := keys(before.HUD); !slices.Equal(got, []string{"claude/weekly", "codex/weekly"}) {
		t.Fatalf("saved HUD = %v; want the saved Claude 5h opt-out", got)
	}
	// The saved path is the positive control for the same observer.
	if !slices.ContainsFunc(observed, func(r config.FrontRead) bool {
		return r.Path == leaf && r.Purpose == config.FrontReadSetting
	}) {
		t.Fatalf("saved HUD read did not reach the observer: %+v", observed)
	}
	override, observed := read(core.UsageDisplayRequest{Visible: func(provider, window string) bool {
		return provider == "claude" && (window == "" || window == "5h")
	}})
	if len(observed) != 0 {
		t.Fatalf("explicit HUD preferences consulted saved front settings: %+v", observed)
	}
	if got := keys(override.HUD); !slices.Equal(got, []string{"claude/5h"}) {
		t.Fatalf("explicit HUD = %v; want only claude/5h", got)
	}
	if got := keys(before.Rows); !slices.Equal(got, []string{"claude/5h", "claude/weekly", "codex/weekly"}) ||
		!reflect.DeepEqual(override.Rows, before.Rows) {
		t.Fatalf("popup rows changed with HUD preferences: before = %+v, override = %+v", before.Rows, override.Rows)
	}
	after, _ := read(core.UsageDisplayRequest{})
	if !reflect.DeepEqual(after.HUD, before.HUD) || !reflect.DeepEqual(after.Rows, before.Rows) ||
		!bytes.Equal(readUsageContractFile(t, leaf), leafBefore) ||
		!bytes.Equal(readUsageContractFile(t, store.FilePath()), cacheBefore) {
		t.Fatal("explicit HUD preferences changed the saved HUD, settings, or cache")
	}
}
