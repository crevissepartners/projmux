package usagecmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/usage"
	codexadapter "github.com/crevissepartners/projmux/internal/core/usage/adapters/codex"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// dueSide is one side of a CLI and SDK comparison: its private HOME and usage
// state dir, and the instant the case's seeded times are relative to.
type dueSide struct {
	root, usageDir string
	now            time.Time
}

func (s dueSide) saveState(t *testing.T, lastCollect map[string]time.Time) {
	t.Helper()
	if err := usage.NewStore(s.usageDir).SaveState(usage.State{LastCollect: lastCollect}); err != nil {
		t.Fatal(err)
	}
}

// bothCollectedAMinuteAgo leaves Codex past its floor and Claude inside its
// five minute hint.
func (s dueSide) bothCollectedAMinuteAgo(t *testing.T) {
	t.Helper()
	at := s.now.Add(-time.Minute)
	s.saveState(t, map[string]time.Time{"claude": at, codexadapter.Name: at})
}

// publishBatch leaves a native Codex batch observed at batchAt and a watcher
// heartbeat touched at heartbeatAt.
func (s dueSide) publishBatch(t *testing.T, batchAt, heartbeatAt time.Time) {
	t.Helper()
	limitID, label, cadence := "codex", "General", int64(300)
	if err := codexadapter.NewNativeEventCache(s.usageDir, func() time.Time { return batchAt }).Publish([]usage.Snapshot{{
		Model: codexadapter.Name, Window: usage.Window5h, Bucket: "codex",
		Pct: 50, UpdatedAt: batchAt, Source: usage.SourceAppServer,
		ResetsAt: s.now.Add(time.Hour),
		RateLimit: &usage.RateLimitMetadata{
			BucketKey: "codex", LimitID: &limitID, Label: &label,
			Slot: "primary", CadenceMinutes: &cadence,
		},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := touchNativeWatcherMarker(nativeWatcherPath(s.usageDir, nativeWatcherHeartbeatName), heartbeatAt); err != nil {
		t.Fatal(err)
	}
}

func newDueSide(t *testing.T, now time.Time) dueSide {
	t.Helper()
	root, usageDir := refreshFixture(t, now.Add(time.Hour))
	return dueSide{root: root, usageDir: usageDir, now: now}
}

// journalRows reads the operations journal under a private HOME without the
// values that differ between two runs.
func journalRows(t *testing.T, root string) []diagnostics.Event {
	t.Helper()
	events, err := diagnostics.NewStore(filepath.Join(root, ".local", "state", "projmux", diagnostics.LogDirName, diagnostics.LogFileName)).Read()
	if err != nil {
		t.Fatal(err)
	}
	for i := range events {
		events[i].At, events[i].RunID, events[i].DurationMS = "", "", 0
	}
	return events
}

func codexPercents(state usage.State) []float64 {
	var out []float64
	for _, snapshot := range state.Snapshots {
		if snapshot.Model == codexadapter.Name {
			out = append(out, snapshot.Pct)
		}
	}
	slices.Sort(out)
	return out
}

func newDueClient(t *testing.T) *projmux.Client {
	t.Helper()
	client, err := projmux.NewClient(projmux.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// The CLI authority RefreshUsageIfDue shares is Command.BackgroundRefresh. Each
// case seeds two identical private homes, runs one side in each and compares
// the result, the stored state and history, and the journal rows.
func TestRefreshUsageIfDueEqualsBackgroundRefresh(t *testing.T) {
	fail := func(provider, reason string) []core.UsageRefreshFailure {
		return []core.UsageRefreshFailure{{Provider: provider, Reason: reason}}
	}
	rollout := []float64{12, 34}
	cases := []struct {
		name      string
		setup     func(*testing.T, dueSide)
		refreshed bool
		failures  []core.UsageRefreshFailure
		codex     []float64
		rows      int
	}{
		{name: "first run", setup: func(t *testing.T, s dueSide) { s.saveState(t, nil) },
			refreshed: true, failures: fail("claude", "credentials-token-empty"), codex: rollout, rows: 2},
		{name: "inside the throttle", setup: func(t *testing.T, s dueSide) {
			s.saveState(t, map[string]time.Time{"claude": s.now, codexadapter.Name: s.now})
		}},
		{name: "only codex due", setup: func(t *testing.T, s dueSide) { s.bothCollectedAMinuteAgo(t) },
			refreshed: true, codex: rollout, rows: 1},
		{name: "claude in backoff", setup: func(*testing.T, dueSide) {},
			refreshed: true, codex: rollout, rows: 1},
		{name: "fresh native batch", setup: func(t *testing.T, s dueSide) {
			s.bothCollectedAMinuteAgo(t)
			s.publishBatch(t, s.now, time.Now())
		}, refreshed: true, codex: []float64{50}},
		{name: "stale heartbeat", setup: func(t *testing.T, s dueSide) {
			s.bothCollectedAMinuteAgo(t)
			s.publishBatch(t, s.now, s.now.Add(-time.Minute))
		}, refreshed: true, codex: rollout, rows: 1},
		{name: "stale batch", setup: func(t *testing.T, s dueSide) {
			s.bothCollectedAMinuteAgo(t)
			s.publishBatch(t, s.now.Add(-time.Minute), time.Now())
		}, refreshed: true, codex: rollout, rows: 1},
		{name: "no credentials", setup: func(t *testing.T, s dueSide) {
			s.saveState(t, nil)
			if err := os.Remove(filepath.Join(s.root, ".claude", ".credentials.json")); err != nil {
				t.Fatal(err)
			}
		}, refreshed: true, failures: fail("claude", "credentials-unavailable"), codex: rollout, rows: 2},
		{name: "state lock held", setup: func(t *testing.T, s dueSide) {
			s.saveState(t, nil)
			lock, err := os.OpenFile(usage.NewStore(s.usageDir).LockPath(), os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = lock.Close() })
			if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
				t.Fatal(err)
			}
		}, failures: fail("projmux", "state-lock-timeout"), rows: 1},
		{name: "no usage provider enabled", setup: func(t *testing.T, s dueSide) {
			path := filepath.Join(s.root, ".config", "projmux", config.AIEnabledAgentsFileName)
			if err := config.SaveAIEnabledAgentsFile(path, []config.AIAgentProvider{config.AIAgentAntigravity}); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir())
			now := time.Now().UTC().Truncate(time.Second)

			cli := newDueSide(t, now)
			useRefreshHome(t, cli.root)
			test.setup(t, cli)
			cliRefreshed, cliErr := New(nil).BackgroundRefresh(context.Background())

			sdk := newDueSide(t, now)
			useRefreshHome(t, sdk.root)
			test.setup(t, sdk)
			got, err := newDueClient(t).RefreshUsageIfDue(context.Background())
			if err != nil {
				t.Fatal(err)
			}

			// The CLI side proves the case reaches the branch it names.
			cliState, cliCollected, cliPoints := storedRefresh(t, cli.usageDir)
			cliRows := journalRows(t, cli.root)
			if cliRefreshed != test.refreshed || (cliErr != nil) != (len(test.failures) > 0) ||
				!slices.Equal(codexPercents(cliState), test.codex) || len(cliRows) != test.rows {
				t.Fatalf("CLI refreshed=%v err=%v codex=%v rows=%+v", cliRefreshed, cliErr, codexPercents(cliState), cliRows)
			}

			if got.Refreshed != cliRefreshed || !slices.Equal(got.Failures, test.failures) {
				t.Errorf("result %+v, want refreshed=%v failures=%+v", got, test.refreshed, test.failures)
			}
			sdkState, sdkCollected, sdkPoints := storedRefresh(t, sdk.usageDir)
			if !reflect.DeepEqual(sdkState, cliState) || !slices.Equal(sdkCollected, cliCollected) || !reflect.DeepEqual(sdkPoints, cliPoints) {
				t.Errorf("stored parity\nsdk %+v %v %+v\ncli %+v %v %+v", sdkState, sdkCollected, sdkPoints, cliState, cliCollected, cliPoints)
			}
			if sdkRows := journalRows(t, sdk.root); !reflect.DeepEqual(sdkRows, cliRows) {
				t.Errorf("journal parity\nsdk %+v\ncli %+v", sdkRows, cliRows)
			}
		})
	}
}

// One Client keeps one recorder, as one long-lived Command does: a repeated
// failure is journaled once per Client and still returned every time.
func TestRefreshUsageIfDueDedupsJournalPerClient(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	side := newDueSide(t, time.Now().UTC().Truncate(time.Second))
	useRefreshHome(t, side.root)

	refresh := func(client *projmux.Client) {
		t.Helper()
		side.saveState(t, nil)
		got, err := client.RefreshUsageIfDue(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !got.Refreshed || len(got.Failures) != 1 {
			t.Fatalf("result %+v, want a refresh with one failure", got)
		}
	}
	client := newDueClient(t)
	refresh(client)
	first := len(journalRows(t, side.root))
	if first != 2 {
		t.Fatalf("journal rows = %d, want 2", first)
	}
	refresh(client)
	if rows := len(journalRows(t, side.root)); rows != first {
		t.Fatalf("journal rows after a repeat = %d, want %d", rows, first)
	}
	refresh(newDueClient(t))
	if rows := len(journalRows(t, side.root)); rows != 2*first {
		t.Fatalf("journal rows after a second Client = %d, want %d", rows, 2*first)
	}
}

// The adapter's error names the credential file and can quote it. Neither
// reaches the result or the journal. The file does not parse, so no request is
// made.
func TestRefreshUsageIfDueHidesCredentialValues(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	side := newDueSide(t, time.Now().UTC().Truncate(time.Second))
	useRefreshHome(t, side.root)
	side.saveState(t, nil)
	const secret = "fixture-secret-value"
	if err := os.WriteFile(filepath.Join(side.root, ".claude", ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"`+secret+`"`), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := newDueClient(t).RefreshUsageIfDue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []core.UsageRefreshFailure{{Provider: "claude", Reason: "credentials-unavailable"}}
	if !slices.Equal(got.Failures, want) {
		t.Fatalf("failures %+v, want %+v", got.Failures, want)
	}
	for name, value := range map[string]any{"result": got, "journal": journalRows(t, side.root)} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), secret) || strings.Contains(string(encoded), side.root) {
			t.Errorf("%s carries a credential value or path: %s", name, encoded)
		}
	}
}
