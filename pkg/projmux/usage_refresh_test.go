package projmux

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func usageRefreshHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("PATH", t.TempDir())
	return root
}

func writeUsageFixture(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

const usageRolloutFixture = `{"payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":12,"window_minutes":300,"resets_at":1900000000}}}}` + "\n"

// The Codex subprocesses a refresh runs get the PATH, CODEX_HOME and HomeDir
// captured by NewClient, nothing else from the process, and never start a
// daemon. Credentials and rollouts come from the same captured HomeDir.
func TestRefreshUsageUsesCapturedEnvironment(t *testing.T) {
	usageRefreshHome(t)
	home, bin, codexHome := t.TempDir(), t.TempDir(), t.TempDir()
	log := filepath.Join(t.TempDir(), "codex.log")
	writeUsageFixture(t, filepath.Join(bin, "codex"), "#!/bin/sh\necho \"$*|$HOME|$CODEX_HOME|$USAGE_SENTINEL\" >> '"+log+"'\nexit 1\n", 0o700)
	writeUsageFixture(t, filepath.Join(home, ".codex", "sessions", "2026", "01", "01", "rollout-fixture.jsonl"), usageRolloutFixture, 0o600)
	t.Setenv("PATH", bin)
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("USAGE_SENTINEL", "ambient-value")
	client, err := NewClient(Options{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	cache, err := client.RefreshUsage(context.Background(), core.UsageRefreshRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(cache.Snapshots) != 1 || cache.Snapshots[0].Model != "codex" || cache.Snapshots[0].Pct != 12 {
		t.Fatalf("rollout of the captured HomeDir not collected: %+v", cache.Snapshots)
	}
	recorded, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("the captured PATH's codex never ran: %v", err)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(recorded)), "\n") {
		argv, environment, _ := strings.Cut(line, "|")
		if want := home + "|" + codexHome + "|"; environment != want {
			t.Fatalf("codex %s ran with %q, want %q", argv, environment, want)
		}
		if strings.Contains(argv, "daemon start") {
			t.Fatalf("refresh started a daemon: %q", line)
		}
	}
}

// No credential or account value reaches the result or the error, with and
// without force. The access token stays empty so no request is made.
func TestRefreshUsageHidesCredentialValues(t *testing.T) {
	root := usageRefreshHome(t)
	const secret = "sentinel-secret-value"
	writeUsageFixture(t, filepath.Join(root, ".claude", ".credentials.json"),
		`{"claudeAiOauth":{"accessToken":"","refreshToken":"`+secret+`"},"account":"`+secret+`"}`, 0o600)
	writeUsageFixture(t, filepath.Join(root, ".codex", "sessions", "2026", "01", "01", "rollout-fixture.jsonl"), usageRolloutFixture, 0o600)
	client, err := NewClient(Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, force := range []bool{false, true} {
		cache, err := client.RefreshUsage(context.Background(), core.UsageRefreshRequest{Force: force})
		if err != nil {
			t.Fatalf("an adapter failure is not an SDK error: %v", err)
		}
		encoded, err := json.Marshal(cache)
		if err != nil {
			t.Fatal(err)
		}
		if len(cache.LastCollect) != 2 || strings.Contains(string(encoded), secret) {
			t.Fatalf("force=%v result %s", force, encoded)
		}
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.RefreshUsage(canceled, core.UsageRefreshRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled refresh: %v", err)
	}
}

// AppendUsageHistory adds no rule to the history store: an empty batch has no
// effect, an invalid point refuses its batch, and dedup and retention apply.
func TestAppendUsageHistoryRules(t *testing.T) {
	usageRefreshHome(t)
	dir := filepath.Join(t.TempDir(), "usage")
	client, err := NewClient(Options{UsageStateDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := client.AppendUsageHistory(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty batch touched the usage directory: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	valid := core.UsageMetricPoint{Name: "agent.live.count", Value: 2, ObservedAt: now.Add(-time.Second), Provider: "codex"}
	for _, invalid := range []core.UsageMetricPoint{{ObservedAt: now}, {Name: "m"}, {Name: "m", ObservedAt: now, Value: math.NaN()}} {
		if err := client.AppendUsageHistory(ctx, []core.UsageMetricPoint{valid, invalid}); err == nil || err.Error() != "usage: invalid history point" {
			t.Fatalf("invalid point %+v: %v", invalid, err)
		}
	}
	read := func() []core.UsageMetricPoint {
		t.Helper()
		points, err := client.GetUsageHistory(ctx, core.UsageHistoryFilter{})
		if err != nil {
			t.Fatal(err)
		}
		return points
	}
	if points := read(); len(points) != 0 {
		t.Fatalf("a refused batch was recorded: %+v", points)
	}
	expired := valid
	expired.Name, expired.ObservedAt = "expired", now.Add(-31*24*time.Hour)
	if err := client.AppendUsageHistory(ctx, []core.UsageMetricPoint{valid, expired}); err != nil {
		t.Fatal(err)
	}
	near := valid
	near.Value, near.ObservedAt = 3, now
	if err := client.AppendUsageHistory(ctx, []core.UsageMetricPoint{near}); err != nil {
		t.Fatal(err)
	}
	if points := read(); len(points) != 1 || points[0].Name != valid.Name || points[0].Value != valid.Value || !points[0].ObservedAt.Equal(valid.ObservedAt) {
		t.Fatalf("history = %+v, want only %+v", points, valid)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := client.AppendUsageHistory(canceled, []core.UsageMetricPoint{valid}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled append: %v", err)
	}
}
