package app

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/cli"
	"github.com/crevissepartners/projmux/internal/diagnostics"
)

// diagnosticsBoundaryHome isolates one HOME and returns it with the journal
// file that HOME resolves to. An inherited PROJMUX_CWD is cleared so that no
// command looks for hooks in a directory outside it.
func diagnosticsBoundaryHome(t *testing.T) (string, *diagnostics.Store, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "TMUX", "TMUX_PANE", "PROJMUX_CWD"} {
		t.Setenv(name, "")
	}
	path, err := diagnostics.DefaultPath(os.Getenv, os.UserHomeDir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(path, home+string(filepath.Separator)) {
		t.Fatalf("journal %q is outside the isolated HOME", path)
	}
	store := diagnostics.NewStore(path)
	store.HelpRequested = cli.HelpRequested
	return home, store, path
}

// runAndRecord runs one command through New().Run and records its result with
// RecordOutcome. It does not run the entrypoint's lifecycle recorder.
func runAndRecord(t *testing.T, store *diagnostics.Store, args []string) error {
	t.Helper()
	var stdout, stderr bytes.Buffer
	started := time.Now()
	commandErr := New().Run(args, &stdout, &stderr)
	if err := diagnostics.RecordOutcome(store, args, "run-boundary", "test", "tmux", started, commandErr, IsUsageError(commandErr), false); err != nil {
		t.Fatal(err)
	}
	return commandErr
}

// TestCommandFailureJournalKeepsNoCallerText requires RecordOutcome, given real
// command failures whose error text repeats what the caller supplied, to
// journal their failure class and a fixed message, and that text to reach no
// file under the isolated HOME.
func TestCommandFailureJournalKeepsNoCallerText(t *testing.T) {
	home, store, _ := diagnosticsBoundaryHome(t)
	const marker = "synthetic-marker-7jd2pz9q"
	blocked := filepath.Join(t.TempDir(), marker)
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name                string
		args                []string
		configHome          string
		usage               bool
		command, subcommand string
		kind, message       string
	}{
		{"refused-value", []string{"config", "providers", "--enable", marker}, "", true, "config", "providers", "usage", "invalid command usage"},
		{"missing-name", []string{"profile", "show", marker}, "", false, "profile", "show", "runtime", "command failed"},
		{"unwritable-config", []string{"config", "providers", "--disable", "codex"}, blocked, false, "config", "providers", "runtime", "command failed"},
	}
	for _, test := range cases {
		t.Setenv("XDG_CONFIG_HOME", test.configHome)
		err := runAndRecord(t, store, test.args)
		if err == nil || !strings.Contains(err.Error(), marker) || IsUsageError(err) != test.usage {
			t.Fatalf("%s: error %v, usage %v", test.name, err, IsUsageError(err))
		}
	}
	events, err := store.Read()
	if err != nil || len(events) != len(cases) {
		t.Fatalf("events %+v %v", events, err)
	}
	for i, test := range cases {
		event := events[i]
		if event.Result != "error" || event.Command != test.command || event.Subcommand != test.subcommand || event.Kind != test.kind || event.Message != test.message {
			t.Fatalf("%s: event %+v", test.name, event)
		}
	}
	files := 0
	err = filepath.WalkDir(home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files++
		if strings.Contains(path, marker) || bytes.Contains(raw, []byte(marker)) {
			t.Errorf("caller text reached %s", path)
		}
		return nil
	})
	if err != nil || files == 0 {
		t.Fatalf("scanned %d files: %v", files, err)
	}
}

// TestReadOnlyCommandSuccessWritesNoJournal requires RecordOutcome to write no
// journal file for successful reads.
func TestReadOnlyCommandSuccessWritesNoJournal(t *testing.T) {
	_, store, path := diagnosticsBoundaryHome(t)
	for _, args := range [][]string{{"config", "providers"}, {"profile", "list"}} {
		if err := runAndRecord(t, store, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("a successful read wrote the journal: %v", err)
	}
}
