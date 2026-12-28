package usagecmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/usage"
	"github.com/crevissepartners/projmux/internal/diagnostics"
)

// TestRefreshFailureLandsInJournal covers the refresh a user asks for with the
// status bar gesture and the periodic one: an adapter failure, a history write
// failure and a snapshot save failure each leave one row, and a healthy refresh
// leaves none.
func TestRefreshFailureLandsInJournal(t *testing.T) {
	t.Parallel()

	refreshes := map[string]func(*Command) (bool, error){
		"gesture":    func(c *Command) (bool, error) { return c.MaybeCollect(context.Background()) },
		"background": func(c *Command) (bool, error) { return c.BackgroundRefresh(context.Background()) },
	}
	for _, test := range []struct {
		name       string
		adapterErr error
		arrange    func(*testing.T, *usage.Store)
		provider   diagnostics.Provider
		failure    diagnostics.UsageFailure
	}{
		{name: "healthy"},
		{name: "adapter", adapterErr: errors.New("claude: usage endpoint returned status 500"),
			provider: diagnostics.ProviderClaude, failure: diagnostics.UsageFailureCollect},
		{name: "history", arrange: func(t *testing.T, s *usage.Store) {
			if err := os.WriteFile(s.HistoryPath(), []byte("not a directory"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, provider: diagnostics.ProviderProjmux, failure: diagnostics.UsageFailureHistoryWrite},
		// A directory in the way fails the save, and the read back, for every
		// user, root included.
		{name: "snapshots", arrange: func(t *testing.T, s *usage.Store) {
			if err := os.MkdirAll(filepath.Join(filepath.Dir(s.LockPath()), "snapshots.json", "in-the-way"), 0o700); err != nil {
				t.Fatal(err)
			}
			// A read makes the file private, which closes a directory.
			t.Cleanup(func() { _ = os.Chmod(filepath.Join(filepath.Dir(s.LockPath()), "snapshots.json"), 0o700) })
		}, provider: diagnostics.ProviderProjmux, failure: diagnostics.UsageFailureRefresh},
	} {
		for kind, refresh := range refreshes {
			t.Run(test.name+"/"+kind, func(t *testing.T) {
				t.Parallel()
				adapter := &stubAdapter{name: "claude", err: test.adapterErr}
				if test.adapterErr == nil {
					adapter.snaps = []usage.Snapshot{{Model: "claude", Window: usage.Window5h, Pct: 7, UpdatedAt: time.Date(2026, 9, 29, 0, 0, 0, 0, time.UTC)}}
				}
				h := newStateLockJournalHarness(t, adapter)
				if test.arrange != nil {
					test.arrange(t, h.store)
				}
				_, err := refresh(h.cmd)
				if (err != nil) != (test.failure != "") {
					t.Fatalf("refresh error = %v", err)
				}
				rows := h.usageRows(t)
				if test.failure == "" {
					if len(rows) != 0 {
						t.Fatalf("a healthy refresh recorded %#v", rows)
					}
					return
				}
				if len(rows) != 1 || rows[0].Level != "error" || rows[0].Provider != string(test.provider) ||
					rows[0].Failure != string(test.failure) || rows[0].Message != "" {
					t.Fatalf("rows = %#v (refresh: %v), want one %s/%s error", rows, err, test.provider, test.failure)
				}
			})
		}
	}
}
