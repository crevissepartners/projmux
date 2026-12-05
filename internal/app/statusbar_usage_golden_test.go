package app

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/app/usagecmd"
	coreusage "github.com/crevissepartners/projmux/internal/core/usage"
	"github.com/crevissepartners/projmux/internal/ui/projmuxpicker"
)

var updateUsagePopupGolden = flag.Bool("update-usage-popup-golden", false, "rewrite testdata/statusbar_usage_popup.golden")

// TestStatusbarUsagePopupGolden pins the toast and body of the usage popup,
// color roles included, over a cache that reaches every row and sync rule.
// Fixture times are in time.Local, so the printed wall clock does not depend
// on the host zone.
func TestStatusbarUsagePopupGolden(t *testing.T) {
	now := time.Date(2026, time.May, 10, 12, 0, 0, 0, time.Local)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	resets := time.Date(2026, time.May, 12, 9, 30, 0, 0, time.Local)
	seconds := int64(90)
	label := "Weekly #all"
	snaps := []coreusage.Snapshot{
		{Model: "codex", Window: coreusage.Window5h, Bucket: "codex", Pct: 96, ResetInSeconds: &seconds, UpdatedAt: ago(30 * time.Second), Source: coreusage.SourceRollout},
		{Model: "codex", Window: coreusage.WindowWeekly, Bucket: "a-very-long-opaque-bucket-id\nwith-newline", Pct: 81, ResetsAt: resets, UpdatedAt: ago(2 * time.Hour), RateLimit: &coreusage.RateLimitMetadata{Label: &label}},
		{Model: "claude", Window: coreusage.WindowWeekly, Pct: 12, Tokens: 1234567, Limit: 9000000, ResetsAt: resets, UpdatedAt: now},
		{Model: "claude", Window: coreusage.Window5h, Pct: 0, ResetsAt: resets},
		{Model: "claude", Window: coreusage.WindowQuota, Bucket: "group", UpdatedAt: ago(time.Minute), NamedQuota: &coreusage.NamedQuota{IsActive: true, Scope: &coreusage.NamedQuotaScope{Model: &coreusage.NamedQuotaModel{DisplayName: "Model Redacted"}}}},
		{Model: "claude", Window: coreusage.WindowQuota, Bucket: "inactive", Pct: 50, NamedQuota: &coreusage.NamedQuota{}},
		{Model: "claude", Window: coreusage.WindowContext, Pct: 40},
		{Model: "claude", Window: coreusage.Window5h, Bucket: "placeholder"},
	}
	unsupported := []usagecmd.UnsupportedProvider{{Model: "antigravity", Label: "Antigravity"}, {Model: "unlabelled", Label: "  "}}
	cases := []struct {
		name  string
		state statusbarUsageState
	}{
		{"last-collect-stale", statusbarUsageStateFromCache(coreusage.State{Snapshots: snaps, LastCollect: map[string]time.Time{"claude": ago(3 * time.Hour), "codex": ago(90 * time.Second)}}, ago(time.Second))},
		{"last-collect-fresh", statusbarUsageStateFromCache(coreusage.State{LastCollect: map[string]time.Time{"codex": ago(60 * time.Second)}}, time.Time{})},
		{"cache-mtime", statusbarUsageStateFromCache(coreusage.State{Snapshots: snaps[:1]}, ago(10*time.Second))},
		{"never", statusbarUsageStateFromCache(coreusage.State{}, time.Time{})},
		{"unsupported-only", statusbarUsageState{Unsupported: unsupported}},
		{"load-error", statusbarUsageState{LoadError: errors.New("cache unreadable")}},
	}
	cases[0].state.Unsupported = unsupported

	roles := strings.NewReplacer(
		statusbarMutedANSI, "<muted>", statusbarSevWarnANSI, "<warn>",
		statusbarSevCritANSI, "<crit>", statusbarSevOKANSI, "<ok>",
		projmuxpicker.Reset, "<reset>",
	)
	var out strings.Builder
	for _, test := range cases {
		out.WriteString("== " + test.name + "\n")
		out.WriteString("toast: " + statusbarUsageToast(test.state) + "\n")
		out.WriteString(roles.Replace(strings.Join(statusbarUsagePopupLines(test.state, now, 92), "\n")) + "\n")
	}

	path := filepath.Join("testdata", "statusbar_usage_popup.golden")
	if *updateUsagePopupGolden {
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != string(want) {
		t.Fatalf("usage popup changed:\n%s", out.String())
	}
}
