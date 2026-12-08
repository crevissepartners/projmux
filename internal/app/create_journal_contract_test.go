package app

import (
	"context"
	"errors"
	"path/filepath"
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
			journalPath := filepath.Join(t.TempDir(), "operations.jsonl")
			journal := diagnostics.NewStore(journalPath)
			recorder := diagnostics.NewLifecycleRecorder(journal, "outcome-contract", "test", "tmux").Create()
			req := core.CreateWindowRequest{Project: "sample", Name: "extra"}
			for _, optIn := range []bool{false, true} {
				// Fresh Registry and explicit isolated socket, but the same journal
				// path and request for both recorder modes.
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
				if _, err := setup.CreateProject(ctx, core.CreateProjectRequest{Root: t.TempDir(), Name: req.Project}); err != nil {
					t.Fatal(err)
				}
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
						collision = IsUsageError(err) && strings.Contains(err.Error(), `window name "extra" is already used`)
					}
					if (i == 0 && err != nil) || (i == 1 && !collision) {
						t.Fatalf("opt-in=%t %s: unexpected create result %v", optIn, wantResult, err)
					}
					read, err := diagnostics.NewStore(journalPath).ReadOnly()
					if err != nil || read.Malformed != 0 || read.Truncated {
						t.Fatalf("invalid journal read: %+v, %v", read, err)
					}
					wantCount := 0
					if optIn {
						wantCount = i + 1
					}
					if len(read.Events) != wantCount {
						t.Fatalf("opt-in=%t %s: got %d journal events, want %d: %+v", optIn, wantResult, len(read.Events), wantCount, read.Events)
					}
					if optIn {
						event := read.Events[i]
						if event.Event != "create.outcome" || event.Component != "create" || event.Operation != "window" || event.Result != wantResult {
							t.Fatalf("wrong outcome on %s: %+v", wantResult, event)
						}
					}
				}
			}
		})
	}
}
