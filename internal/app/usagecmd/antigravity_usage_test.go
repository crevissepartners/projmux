package usagecmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/usage"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const antigravityUsageAnswer = `{"command":{"data":{"groups":[{"buckets":[{"id":"sample-weekly","window":"weekly","remaining_fraction":0.5411448,"reset_time":"2030-01-06T17:45:35Z"}]}]}}}`

// installFakeAgy puts an agy on PATH, alone, that prints answer and exits code.
func installFakeAgy(t *testing.T, bin, answer, code string) {
	t.Helper()
	body := "#!/bin/sh\necho '" + answer + "'\nexit " + code + "\n"
	if err := os.WriteFile(filepath.Join(bin, "agy"), []byte(body), 0o700); err != nil { // #nosec G306 -- the fake must be executable.
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
}

func runUsageRows(t *testing.T, args ...string) []usage.Snapshot {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := New(nil).Run(append(args, "--json"), &stdout, &stderr); err != nil {
		t.Fatalf("agent usage %v: %v", args, err)
	}
	var wrapped struct{ Snapshots []usage.Snapshot }
	if json.Unmarshal(stdout.Bytes(), &wrapped) == nil {
		return wrapped.Snapshots
	}
	var rows []usage.Snapshot
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		t.Fatalf("agent usage %v printed %s: %v", args, stdout.String(), err)
	}
	return rows
}

func usageRowsOf(rows []usage.Snapshot, model string, others bool) []usage.Snapshot {
	out := slices.Clone(rows)
	out = slices.DeleteFunc(out, func(s usage.Snapshot) bool { return (s.Model == model) == others })
	for i := range out {
		out[i].UpdatedAt = time.Time{}
	}
	return out
}

// `agent usage` shows and records the Antigravity weekly limit. Once agy can no
// longer answer, the row is gone, the history keeps only what was read, and the
// Claude and Codex rows are what they were.
func TestUsageRunCollectsAntigravityWeekly(t *testing.T) {
	root, _ := refreshFixture(t, time.Now().UTC().Add(time.Hour).Truncate(time.Second))
	useRefreshHome(t, root)
	enableRefreshProviders(t, root, config.AIAgentClaude, config.AIAgentCodex, config.AIAgentAntigravity)
	bin := t.TempDir()
	installFakeAgy(t, bin, antigravityUsageAnswer, "0")

	rows := runUsageRows(t)
	want := []usage.Snapshot{{Model: "antigravity", Window: usage.WindowWeekly, Bucket: "sample-weekly", Pct: 45.88552, ResetsAt: time.Date(2030, 1, 6, 17, 45, 35, 0, time.UTC)}}
	if got := usageRowsOf(rows, "antigravity", false); !reflect.DeepEqual(got, want) {
		t.Fatalf("antigravity rows = %+v, want %+v", got, want)
	}
	others := usageRowsOf(rows, "antigravity", true)
	if len(others) != 3 {
		t.Fatalf("other rows = %+v, want one Claude and two Codex rows", others)
	}

	history := func() string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if err := New(nil).Run([]string{"--history", "--json", "--model", "antigravity"}, &stdout, &stderr); err != nil {
			t.Fatal(err)
		}
		return stdout.String()
	}
	recorded := history()
	var points []usage.MetricPoint
	if err := json.Unmarshal([]byte(recorded), &points); err != nil {
		t.Fatal(err)
	}
	if len(points) != 1 || points[0].Name != "usage.percent" || points[0].Value != 45.88552 || points[0].Window != "weekly" || points[0].Bucket != "sample-weekly" || points[0].ResetsAt == nil || !points[0].ResetsAt.Equal(want[0].ResetsAt) {
		t.Fatalf("history = %s", recorded)
	}

	installFakeAgy(t, bin, "sign in", "1")
	rows = runUsageRows(t)
	if got := usageRowsOf(rows, "antigravity", false); len(got) != 0 {
		t.Fatalf("unreadable agy still shows %+v", got)
	}
	if got := usageRowsOf(rows, "antigravity", true); !reflect.DeepEqual(got, others) {
		t.Fatalf("other rows = %+v, want %+v", got, others)
	}
	if got := history(); got != recorded {
		t.Fatalf("history after a failure = %s, want %s", got, recorded)
	}
	if got := runUsageRows(t, "--model", "antigravity"); len(got) != 0 {
		t.Fatalf("explicit model = %+v, want no rows", got)
	}
}

// The SDK's periodic refresh reads the same agy, from the captured PATH, and
// names a failure as the journal does.
func TestRefreshUsageIfDueCollectsAntigravityWeekly(t *testing.T) {
	side := newDueSide(t, time.Now().UTC().Truncate(time.Second))
	useRefreshHome(t, side.root)
	enableRefreshProviders(t, side.root, config.AIAgentAntigravity)
	bin := t.TempDir()
	installFakeAgy(t, bin, antigravityUsageAnswer, "0")
	client := newDueClient(t)
	t.Setenv("PATH", t.TempDir())

	side.saveState(t, nil)
	got, err := client.RefreshUsageIfDue(context.Background())
	if err != nil || !got.Refreshed || len(got.Failures) != 0 {
		t.Fatalf("result %+v, %v", got, err)
	}
	cache, err := client.GetUsage(context.Background())
	if err != nil || len(cache.Snapshots) != 1 || cache.Snapshots[0].Model != "antigravity" || cache.Snapshots[0].Pct != 45.88552 || len(cache.Unsupported) != 0 {
		t.Fatalf("cache %+v, %v", cache, err)
	}
	if got, err = client.RefreshUsageIfDue(context.Background()); err != nil || got.Refreshed {
		t.Fatalf("inside the throttle: %+v, %v", got, err)
	}

	installFakeAgy(t, bin, "sign in", "1")
	side.saveState(t, nil)
	got, err = client.RefreshUsageIfDue(context.Background())
	if want := []core.UsageRefreshFailure{{Provider: "antigravity", Reason: "collect-failed"}}; err != nil || !slices.Equal(got.Failures, want) {
		t.Fatalf("failures %+v, %v", got.Failures, err)
	}
	if encoded, _ := json.Marshal(journalRows(t, side.root)); strings.Contains(string(encoded), "sign in") {
		t.Fatalf("journal carries agy's output: %s", encoded)
	}
}
