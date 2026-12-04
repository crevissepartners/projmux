package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/crevissepartners/projmux/internal/app"
	"github.com/crevissepartners/projmux/internal/cli"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/version"
)

func main() {
	started := time.Now()
	runID := diagnostics.NewRunID()
	var store *diagnostics.Store
	if stateDir, explicit, err := app.NativeObservationStateDir(os.Args[1:]); explicit {
		if err == nil {
			store = journalStore(filepath.Join(stateDir, diagnostics.LogDirName, diagnostics.LogFileName))
		}
	} else if path, err := diagnostics.DefaultPath(os.Getenv, os.UserHomeDir); err == nil {
		store = journalStore(path)
	}
	var lifecycle *diagnostics.LifecycleRecorder
	if store != nil {
		lifecycle = diagnostics.NewLifecycleRecorder(store, runID, version.String(), diagnostics.MuxBackend())
		// Every Registry lock acquisition of this invocation that waited or
		// held for a second or more, or timed out, is journaled under its
		// catalog command. The observer lives as long as the process does.
		app.ObserveRegistryLock(lifecycle, os.Args[1:])
	}
	code := executeCLI(
		func() error { return app.RunWithLifecycleDiagnostics(os.Args[1:], os.Stdout, os.Stderr, lifecycle) },
		func(err error) {
			if store != nil {
				_ = diagnostics.RecordOutcome(store, os.Args[1:], runID, version.String(), diagnostics.MuxBackend(), started, err, app.IsUsageError(err), lifecycle.RecordedOutcome())
			}
		},
		os.Stderr,
	)
	if code != 0 {
		os.Exit(code)
	}
}

// journalStore is the operations journal of this invocation. It carries the CLI
// help boundary, so a help request is never journaled as a state change.
func journalStore(path string) *diagnostics.Store {
	store := diagnostics.NewStore(path)
	store.HelpRequested = cli.HelpRequested
	return store
}

func executeCLI(invoke func() error, record func(error), stderr io.Writer) int {
	err := invoke()
	record(err)
	if err == nil {
		return 0
	}

	failure := cli.ClassifyFailure(err, app.IsUsageError(err))
	if failure.Print {
		fmt.Fprintln(stderr, err)
	}
	return failure.ExitCode
}
