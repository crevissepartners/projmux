package projmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// dueOptions is a Client whose every path is private. Claude has no credential
// file and PATH holds no codex, so nothing leaves the machine.
func dueOptions(t *testing.T) Options {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	return Options{HomeDir: t.TempDir(), ConfigDir: t.TempDir(), StateDir: t.TempDir()}
}

func TestRefreshUsageIfDueCanceledContextTouchesNothing(t *testing.T) {
	options := dueOptions(t)
	client, err := NewClient(options)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := client.RefreshUsageIfDue(ctx)
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(got, core.UsageDueRefresh{}) {
		t.Fatalf("RefreshUsageIfDue = (%+v, %v), want a zero result and context.Canceled", got, err)
	}
	for _, dir := range []string{options.HomeDir, options.ConfigDir, options.StateDir} {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("%s = %v (%v), want empty", dir, entries, err)
		}
	}
}

// UsageStateDir moves the usage state and not the operations journal, which
// stays under the captured StateDir.
func TestRefreshUsageIfDueUsesTheCapturedDirectories(t *testing.T) {
	options := dueOptions(t)
	options.UsageStateDir = t.TempDir()
	client, err := NewClient(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	got, err := client.RefreshUsageIfDue(context.Background())
	if err != nil || !got.Refreshed {
		t.Fatalf("RefreshUsageIfDue = (%+v, %v), want a refresh", got, err)
	}
	for _, path := range []string{
		filepath.Join(options.UsageStateDir, "snapshots.json"),
		filepath.Join(options.StateDir, "logs", "operations.jsonl"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("stat %s: %v", path, err)
		}
	}
	for _, path := range []string{filepath.Join(options.StateDir, "usage"), filepath.Join(options.UsageStateDir, "logs")} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stat %s = %v, want not exist", path, err)
		}
	}
}
