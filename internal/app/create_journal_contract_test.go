package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/diagnostics"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestCreateWindowJournalOptInAcrossSDKAndCLI(t *testing.T) {
	binary := sdkCreateBinary(t)
	for _, route := range []string{"sdk", "cli"} {
		t.Run(route, func(t *testing.T) {
			ctx := context.Background()
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("SHELL", "/bin/sh")
			state := filepath.Join(t.TempDir(), "projmux")
			config := filepath.Join(t.TempDir(), "projmux")
			t.Setenv("XDG_STATE_HOME", filepath.Dir(state))
			t.Setenv("XDG_CONFIG_HOME", filepath.Dir(config))
			socket, _ := sdkCreateSocket(t)
			options := projmux.Options{StateDir: state, ConfigDir: config, HomeDir: home, DefaultShell: "/bin/sh", SocketPath: socket, ProjmuxExecutable: binary}
			setup, err := projmux.NewClient(options)
			if err != nil {
				t.Fatal(err)
			}
			const project = "sample"
			if _, err := setup.CreateProject(ctx, core.CreateProjectRequest{Root: t.TempDir(), Name: project}); err != nil {
				t.Fatal(err)
			}
			// Observe the default destination even when the supplied recorder is
			// nil, so an accidental default recorder cannot write out of view.
			journal := diagnostics.NewStore(filepath.Join(state, diagnostics.LogDirName, diagnostics.LogFileName))
			recorder := diagnostics.NewLifecycleRecorder(journal, "outcome-contract", "test", "tmux").Create()
			readWindows := func() []diagnostics.Event {
				t.Helper()
				read, err := journal.ReadOnly()
				if err != nil || read.Malformed != 0 || read.Truncated {
					t.Fatalf("invalid journal read: %+v, %v", read, err)
				}
				return slices.DeleteFunc(read.Events, func(event diagnostics.Event) bool {
					return event.Event != "create.outcome" || event.Operation != "window"
				})
			}
			// Use a fresh Window name for each mode while sharing the state and
			// journal. Both routes issue the same two requests in each mode.
			for _, mode := range []struct {
				name  string
				optIn bool
			}{{"extra-nil", false}, {"extra-recorded", true}} {
				req := core.CreateWindowRequest{Project: project, Name: mode.name}
				optIn := mode.optIn
				baseline := len(readWindows())
				var create func() error
				if route == "sdk" {
					if optIn {
						options.CreateRecorder = func(outcome projmux.CreateOutcome) error {
							recorder.Record(publicOutcomeDiagnostics(outcome))
							return nil
						}
					}
					client, err := projmux.NewClient(options)
					if err != nil {
						t.Fatal(err)
					}
					create = func() error {
						_, err := client.CreateWindow(ctx, req)
						return err
					}
				} else {
					store := intmetadata.NewStore(intmetadata.PathFor(state))
					cli, err := virtualWindowCreator(tmux.ExecRunner{}, func(string) string { return "" }, &resourceStore{
						load: store.LoadReadOnly, snapshot: store.LoadReadOnly, update: store.Update, mutator: intmetadata.DefaultMutator,
					}, socket)
					if err != nil {
						t.Fatal(err)
					}
					cli.shell = "/bin/sh"
					cli.runtime.Executable = func() (string, error) { return binary, nil }
					cli.runtime.ConfigPath = filepath.Join(config, "tmux.conf")
					if optIn {
						cli.outcomes = recorder
					}
					create = func() error {
						_, _, err := runRoute(t, cli, "window", "--project", req.Project, "--name", req.Name)
						return err
					}
				}
				for i, wantResult := range []string{"success", "error"} {
					// Repeating the exact successful input causes an admitted
					// name collision, not an argv or SDK preflight failure.
					err := create()
					collision := false
					if route == "sdk" {
						var refusal *projmux.Refusal
						collision = errors.As(err, &refusal) && refusal.Code == projmux.CodeResourceNameConflict
					} else {
						collision = IsUsageError(err) && strings.Contains(err.Error(), `window name "`+req.Name+`" is already used`)
					}
					if (i == 0 && err != nil) || (i == 1 && !collision) {
						t.Fatalf("opt-in=%t %s: unexpected create result %v", optIn, wantResult, err)
					}
					events := readWindows()
					wantCount := 0
					if optIn {
						wantCount = i + 1
					}
					if delta := len(events) - baseline; delta != wantCount {
						t.Fatalf("opt-in=%t %s: got %d new journal events, want %d: %+v", optIn, wantResult, delta, wantCount, events)
					}
					if optIn {
						event := events[baseline+i]
						if event.Component != "create" || event.Result != wantResult {
							t.Fatalf("wrong outcome on %s: %+v", wantResult, event)
						}
					}
				}
			}
		})
	}
}
