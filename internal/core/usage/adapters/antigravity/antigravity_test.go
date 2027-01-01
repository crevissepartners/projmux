package antigravity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/usage"
	"github.com/crevissepartners/projmux/internal/testutil/liveguard"
)

// TestMain runs the package behind liveguard: this adapter starts a provider CLI.
func TestMain(m *testing.M) { os.Exit(liveguard.RunTests(m)) }

// TestLiveMachineGuardHolds pins that TestMain runs this package behind the
// guard.
func TestLiveMachineGuardHolds(t *testing.T) { liveguard.RequireActive(t) }

// fakeAgy is an Adapter over an agy that runs body. Its tests are not parallel:
// a process another test forks while this script is being written would hold it
// open and the run would fail with "text file busy".
func fakeAgy(t *testing.T, body string) *Adapter {
	t.Helper()
	home, bin := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "agy"), []byte("#!/bin/sh\n"+body), 0o700); err != nil { // #nosec G306 -- the fake must be executable.
		t.Fatal(err)
	}
	return NewWithEnvironment(home, bin+":/usr/bin:/bin")
}

func answering(buckets string) string {
	return `cat <<'EOF'
{"status":"SUCCESS","num_turns":0,"command":{"name":"usage","data":{"description":"d","groups":[{"name":"Sample Models","buckets":[` + buckets + `]}]}}}
EOF
`
}

const sampleWeekly = `{"id":"sample-weekly","name":"Weekly","window":"weekly","remaining_fraction":0.5411448,"reset_time":"2030-01-06T17:45:35Z"}`

func TestCollectReadsTheWeeklyLimit(t *testing.T) {
	args := filepath.Join(t.TempDir(), "args")
	a := fakeAgy(t, `echo "$*|$HOME|$PWD" > '`+args+"'\n"+answering(sampleWeekly+`,{"id":"sample-daily","window":"daily","remaining_fraction":0.1}`))
	got, err := a.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := usage.Snapshot{Model: "antigravity", Window: usage.WindowWeekly, Bucket: "sample-weekly", Pct: 45.88552, ResetsAt: time.Date(2030, 1, 6, 17, 45, 35, 0, time.UTC)}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("rows = %+v, want %+v", got, want)
	}
	ran, err := os.ReadFile(args)
	if err != nil {
		t.Fatal(err)
	}
	if want := "usage --json|" + a.home + "|" + a.home + "\n"; string(ran) != want {
		t.Fatalf("agy ran as %q, want %q", ran, want)
	}
}

func TestCollectKeepsEveryGroupAndReportsBrokenRows(t *testing.T) {
	got, err := fakeAgy(t, answering(sampleWeekly+`,
		{"id":"other-weekly","window":"weekly","remaining_fraction":1,"reset_time":"2030-01-08T00:00:00Z"},
		{"id":"broken-weekly","window":"weekly","reset_time":"2030-01-08T00:00:00Z"}`)).Collect(context.Background())
	if len(got) != 2 || got[0].Bucket != "sample-weekly" || got[1].Bucket != "other-weekly" || got[1].Pct != 0 {
		t.Fatalf("rows = %+v", got)
	}
	if !errors.Is(err, usage.ErrRowsSkipped) || errors.Is(err, usage.ErrClearRows) || !strings.Contains(err.Error(), "row 2: missing remaining_fraction") {
		t.Fatalf("err = %v", err)
	}
}

// A part that does not decode costs only itself, and a bucket of another window
// costs nothing.
func TestCollectSurvivesUnreadableNeighbours(t *testing.T) {
	for name, tc := range map[string]struct{ extra, warning string }{
		"daily fraction is text":  {`{"id":"a","window":"daily","remaining_fraction":"half"}`, ""},
		"weekly fraction is text": {`{"id":"a","window":"weekly","remaining_fraction":"secret-text"}`, "row 1: unreadable fields"},
		"window is a number":      {`{"id":"a","window":7}`, "row 1: unreadable window"},
		"bucket is a string":      {`"secret-text"`, "row 1: unreadable window"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := fakeAgy(t, answering(sampleWeekly+","+tc.extra)).Collect(context.Background())
			if len(got) != 1 || got[0].Bucket != "sample-weekly" {
				t.Fatalf("rows = %+v, %v", got, err)
			}
			if tc.warning == "" && err != nil || tc.warning != "" && (!errors.Is(err, usage.ErrRowsSkipped) || !strings.Contains(err.Error(), tc.warning) || strings.Contains(err.Error(), "secret-text")) {
				t.Fatalf("err = %v, want %q", err, tc.warning)
			}
		})
	}
	got, err := fakeAgy(t, `echo '{"command":{"data":{"groups":[{"buckets":"secret-text"},{"buckets":[`+sampleWeekly+`]}]}}}'`).Collect(context.Background())
	if len(got) != 1 || !errors.Is(err, usage.ErrRowsSkipped) || strings.Contains(err.Error(), "secret-text") {
		t.Fatalf("beside an unreadable group: %+v, %v", got, err)
	}
}

func TestPercentKeepsUpstreamPrecision(t *testing.T) {
	for fraction, want := range map[float64]float64{0.5411448: 45.88552, 0.05411448: 94.588552, 0: 100, 1: 0, 0.9: 10} {
		row, problem := bucket{ID: "a", RemainingFraction: &fraction, ResetTime: "2030-01-08T00:00:00Z"}.snapshot()
		if problem != "" || row.Pct != want {
			t.Errorf("fraction %v = %v %q, want %v", fraction, row.Pct, problem, want)
		}
	}
}

// Every way of not learning the quota returns no row, clears the saved ones,
// and does not repeat what agy printed.
func TestCollectInventsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want string
	}{
		"signed out":        {"echo 'secret-text: sign in' >&2\nexit 1\n", "signed out"},
		"old agy":           {"echo 'secret-text unknown command'\nexit 2\n", "too old"},
		"not json":          {"echo 'secret-text'\n", "could not be read"},
		"no output":         {"exit 0\n", "could not be read"},
		"too much output":   {"head -c 2000000 /dev/zero\n", "could not be read"},
		"no groups":         {"echo '{\"status\":\"SUCCESS\"}'\n", "no weekly limit"},
		"other window only": {answering(`{"id":"a","window":"daily","remaining_fraction":0.5,"reset_time":"2030-01-08T00:00:00Z"}`), "no weekly limit"},
		"no fraction":       {answering(`{"id":"a","window":"weekly","reset_time":"2030-01-08T00:00:00Z"}`), "missing remaining_fraction"},
		"fraction range":    {answering(`{"id":"a","window":"weekly","remaining_fraction":1.5,"reset_time":"2030-01-08T00:00:00Z"}`), "invalid remaining_fraction"},
		"no reset":          {answering(`{"id":"a","window":"weekly","remaining_fraction":0.5}`), "missing reset_time"},
		"bad reset":         {answering(`{"id":"a","window":"weekly","remaining_fraction":0.5,"reset_time":"secret-text"}`), "invalid reset_time"},
		"no id":             {answering(`{"window":"weekly","remaining_fraction":0.5,"reset_time":"2030-01-08T00:00:00Z"}`), "missing id"},
	} {
		t.Run(name, func(t *testing.T) {
			assertUnread(t, fakeAgy(t, tc.body), tc.want)
		})
	}
	t.Run("not installed", func(t *testing.T) {
		assertUnread(t, NewWithEnvironment(t.TempDir(), t.TempDir()), "not installed")
	})
}

func assertUnread(t *testing.T, a *Adapter, want string) {
	t.Helper()
	got, err := a.Collect(context.Background())
	if len(got) != 0 || !errors.Is(err, usage.ErrClearRows) || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "secret-text") {
		t.Fatalf("rows = %+v err = %v, want no rows and %q", got, err, want)
	}
}

func TestCollectEndsAHungAgy(t *testing.T) {
	a := fakeAgy(t, "sleep 60 &\nsleep 60\n")
	a.timeout = 200 * time.Millisecond
	started := time.Now()
	assertUnread(t, a, "in time")
	if took := time.Since(started); took > 20*time.Second {
		t.Fatalf("took %v", took)
	}
}

// A caller that gives up learned nothing about the quota, so the saved rows
// must not be cleared.
func TestCollectCanceledKeepsSavedRows(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := fakeAgy(t, "sleep 60\n").Collect(ctx); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, usage.ErrClearRows) {
		t.Fatalf("err = %v", err)
	}
}

func TestNewLeavesOutTheCallersPaneAndAgent(t *testing.T) {
	t.Setenv("TMUX", "sample")
	t.Setenv("TMUX_PANE", "%1")
	t.Setenv("PROJMUX_AGENT_SAMPLE", "sample")
	t.Setenv("HTTPS_PROXY", "http://proxy.invalid")
	env := "\n" + strings.Join(New().env, "\n")
	for _, name := range []string{"\nTMUX=", "\nTMUX_PANE=", "\nPROJMUX_AGENT_SAMPLE="} {
		if strings.Contains(env, name) {
			t.Errorf("agy inherits %s", strings.TrimSpace(name))
		}
	}
	if !strings.Contains(env, "\nHTTPS_PROXY=http://proxy.invalid") {
		t.Error("agy does not inherit the proxy")
	}
}
