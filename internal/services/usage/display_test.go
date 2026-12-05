package usage

import (
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/usage"
)

func TestBucketDisplayIDEscapesWithoutLabelCollision(t *testing.T) {
	t.Parallel()
	ids := []string{"#", `\x23`, "\n", `\n`, "\x1b", `\x1b`, "\t", `\t`}
	seen := map[string]string{}
	for _, id := range ids {
		label := bucketDisplayID(id)
		if prior, ok := seen[label]; ok {
			t.Fatalf("IDs %q and %q collide at label %q", prior, id, label)
		}
		seen[label] = id
		if strings.ContainsAny(label, "\n\r\t\x1b") || strings.Contains(label, "#") {
			t.Fatalf("unsafe label for %q: %q", id, label)
		}
	}
}

func TestCacheSyncSourceAndStale(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.May, 10, 12, 0, 0, 0, time.UTC)
	older, newer, mtime := now.Add(-time.Hour), now.Add(-time.Minute), now.Add(-time.Second)
	for _, test := range []struct {
		name    string
		collect map[string]time.Time
		mtime   time.Time
		want    time.Time
		source  string
	}{
		{"latest collect wins", map[string]time.Time{"claude": older, "codex": newer}, mtime, newer, SyncSourceLastCollect},
		{"cache mtime without collect", map[string]time.Time{"claude": {}}, mtime, mtime, SyncSourceCacheMTime},
		{"neither", nil, time.Time{}, time.Time{}, ""},
	} {
		got, source := CacheSync(test.collect, test.mtime)
		if !got.Equal(test.want) || source != test.source {
			t.Errorf("%s: CacheSync = %v %q, want %v %q", test.name, got, source, test.want, test.source)
		}
	}
	if SyncStale(newer, now) || !SyncStale(newer.Add(-time.Second), now) || SyncStale(time.Time{}, now) || SyncStale(now.Add(time.Hour), now) {
		t.Fatal("sync is stale only when more than one minute old")
	}
}

func TestHUDModelOrderAndUnsupportedLabel(t *testing.T) {
	t.Parallel()
	got := HUDModelOrder([]usage.Snapshot{
		{Model: "zeta", Window: usage.Window5h, Pct: 1},
		{Model: "codex", Window: usage.WindowWeekly, Pct: 1},
		{Model: "alpha", Window: usage.Window5h, Pct: 1},
		{Model: "claude", Window: usage.Window5h, Pct: 1},
		{Model: "empty", Window: usage.Window5h},
	})
	if strings.Join(got, ",") != "claude,codex,alpha,zeta" {
		t.Fatalf("order = %v", got)
	}
	if got := UnsupportedLabel(UnsupportedProvider{Model: "m", Label: " Name "}); got != "Name" {
		t.Fatalf("label = %q", got)
	}
	if got := UnsupportedLabel(UnsupportedProvider{Model: "m", Label: "  "}); got != "m" {
		t.Fatalf("fallback label = %q", got)
	}
}
