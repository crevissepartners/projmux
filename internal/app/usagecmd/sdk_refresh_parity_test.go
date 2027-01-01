package usagecmd

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/usage"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// refreshFixture is one private HOME whose providers answer without a network:
// Claude's credentials carry no access token, so its adapter stops before any
// request, and Codex is absent from PATH, so it reads the fixture rollout.
// Antigravity is not enabled.
func refreshFixture(t *testing.T, until time.Time) (root, usageDir string) {
	t.Helper()
	root = t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, ".claude", ".credentials.json"), `{"claudeAiOauth":{"accessToken":""}}`)
	write(filepath.Join(root, ".codex", "sessions", "2026", "01", "01", "rollout-fixture.jsonl"),
		`{"payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":12,"window_minutes":300,"resets_at":1900000000},"secondary":{"used_percent":34,"window_minutes":10080,"resets_at":1900500000}}}}`+"\n")
	enableRefreshProviders(t, root, config.AIAgentClaude, config.AIAgentCodex)
	usageDir = filepath.Join(root, ".local", "state", "projmux", "usage")
	seed := usage.State{
		Snapshots: []usage.Snapshot{{Model: "claude", Window: usage.WindowWeekly, Pct: 40, UpdatedAt: until.Add(-2 * time.Hour)}},
		Backoff:   map[string]usage.BackoffState{"claude": {Until: until, Consecutive: 2}},
	}
	if err := usage.NewStore(usageDir).SaveState(seed); err != nil {
		t.Fatal(err)
	}
	return root, usageDir
}

func enableRefreshProviders(t *testing.T, root string, providers ...config.AIAgentProvider) {
	t.Helper()
	if err := config.SaveAIEnabledAgentsFile(filepath.Join(root, ".config", "projmux", config.AIEnabledAgentsFileName), providers); err != nil {
		t.Fatal(err)
	}
}

func useRefreshHome(t *testing.T, root string) {
	t.Helper()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv(StateDirEnvVar, "")
}

// storedRefresh is what a refresh left behind, without its wall clock values.
func storedRefresh(t *testing.T, usageDir string) (usage.State, []string, []usage.MetricPoint) {
	t.Helper()
	store := usage.NewStore(usageDir)
	state, err := store.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	for i := range state.Snapshots {
		state.Snapshots[i].UpdatedAt = time.Time{}
	}
	var collected []string
	for name := range state.LastCollect {
		collected = append(collected, name)
	}
	slices.Sort(collected)
	state.LastCollect = nil
	state.RowsFrom = nil
	points, err := store.ReadHistory(usage.HistoryFilter{Now: time.Now().Add(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	for i := range points {
		points[i].ObservedAt = time.Time{}
	}
	slices.SortFunc(points, func(a, b usage.MetricPoint) int { return int(a.Value - b.Value) })
	return state, collected, points
}

// The CLI authority RefreshUsage shares is the status line's read-only manager:
// `internal status usage --force` for Force, and its throttled refresh, which
// on a never-collected state walks every adapter, without it.
func TestRefreshUsageSDKCLIParity(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run(map[bool]string{false: "collect", true: "force"}[force], func(t *testing.T) {
			t.Setenv("PATH", t.TempDir())
			until := time.Now().UTC().Add(time.Hour).Truncate(time.Second)

			cliRoot, cliDir := refreshFixture(t, until)
			useRefreshHome(t, cliRoot)
			command := New(nil)
			command.journalFn = func() *diagnostics.UsageRecorder { return nil }
			command.startNativeWatcherFn = func(string) error { return nil }
			if force {
				if err := command.RunStatus([]string{"--force"}, io.Discard, io.Discard); err != nil {
					t.Fatal(err)
				}
			} else if _, err := command.BackgroundRefresh(context.Background()); err != nil {
				// Claude stays in backoff and reports nothing.
				t.Fatal(err)
			}

			sdkRoot, sdkDir := refreshFixture(t, until)
			useRefreshHome(t, sdkRoot)
			client, err := projmux.NewClient(projmux.Options{})
			if err != nil {
				t.Fatal(err)
			}
			got, err := client.RefreshUsage(context.Background(), core.UsageRefreshRequest{Force: force})
			if err != nil {
				t.Fatal(err)
			}

			cliState, cliCollected, cliPoints := storedRefresh(t, cliDir)
			sdkState, sdkCollected, sdkPoints := storedRefresh(t, sdkDir)
			if len(cliState.Snapshots) != 3 || len(cliPoints) != 2 {
				t.Fatalf("CLI fixture collected nothing: %+v %+v", cliState, cliPoints)
			}
			if held := cliState.Backoff["claude"].Until.Equal(until); held == force {
				t.Fatalf("CLI backoff force=%v: %+v", force, cliState.Backoff)
			}
			if !reflect.DeepEqual(sdkState, cliState) || !slices.Equal(sdkCollected, cliCollected) || !reflect.DeepEqual(sdkPoints, cliPoints) {
				t.Fatalf("stored parity\nsdk %+v %v %+v\ncli %+v %v %+v", sdkState, sdkCollected, sdkPoints, cliState, cliCollected, cliPoints)
			}

			saved, err := client.GetUsage(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			encode := func(v any) string {
				b, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			if encode(got) != encode(saved) {
				t.Fatalf("returned cache %s, saved %s", encode(got), encode(saved))
			}
		})
	}
}
