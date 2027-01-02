package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// A preview writes nothing, so a record that changes while it runs leaves
// nothing to settle: the stale answer must not wait for the record to return
// to what the caller read. A real relaunch keeps that wait, also when its
// prompt reads like the preview flag.
func TestSDKRelaunchPreviewAnswersWhileRecordChanges(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	f := deferredResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--profile", "none", "--model", "stub-model", "--effort", "low", "--", "initial"))
	defer first.shutdown(t)
	awaitDetachedRelaunchInitialConversation(t, ctx, f, first.ref)
	uid := strings.TrimPrefix(first.ref, "uid:")

	gated, during := heldRelaunchOwner(t, ctx, f)
	c, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: f.root + "/config/projmux", StateDir: f.root + "/state/projmux", ProjmuxExecutable: gated})
	if err != nil {
		t.Fatal(err)
	}
	attempt := 0
	overlap := func(request core.RelaunchAgentRequest) (time.Duration, error) {
		t.Helper()
		attempt++
		elapsed, err := during(func(reg *m.Registry) error {
			agent, ok := reg.Agent(uid)
			if !ok {
				return errors.New("agent missing")
			}
			if agent.Metadata.Annotations == nil {
				agent.Metadata.Annotations = map[string]string{}
			}
			agent.Metadata.Annotations["test/preview-race"] = fmt.Sprint(attempt)
			return nil
		}, func() error {
			_, err := c.RelaunchAgent(ctx, request)
			return err
		})
		t.Logf("attempt %d dryRun=%t answered in %s: %v", attempt, request.DryRun, elapsed, err)
		requireSDKCode(t, err, projmux.CodeRelaunchSourceStale, uid)
		return elapsed, err
	}
	fastest := mutationruntime.ProcessAgentStopTimeout
	for range 5 {
		elapsed, err := overlap(core.RelaunchAgentRequest{Ref: first.ref, Detach: true, DryRun: true, Confirm: true, Prompt: "continue"})
		// The cleanup limit is 10 seconds; the margin absorbs a loaded runner.
		if elapsed > mutationruntime.ProcessAgentStopTimeout/2 || strings.Contains(err.Error(), "cleanup-unconfirmed") {
			t.Errorf("preview waited %s for a record that had already changed: %v", elapsed, err)
		}
		fastest = min(fastest, elapsed)
	}
	// One loaded moment may slow an attempt, not all of them.
	if fastest > time.Second {
		t.Errorf("every preview took over a second; fastest %s", fastest)
	}
	elapsed, err := overlap(core.RelaunchAgentRequest{Ref: first.ref, Detach: true, Confirm: true, Prompt: "--dry-run"})
	if elapsed < mutationruntime.ProcessAgentStopTimeout || !strings.Contains(err.Error(), "cleanup-unconfirmed") {
		t.Errorf("relaunch no longer waits for its source to settle: %s %v", elapsed, err)
	}
}

// heldRelaunchOwner returns an executable for a relaunch caller and a function
// that changes the record between that caller's read and its owner's. The caller
// has read the record once it starts its executable. That one holds the real
// owner back until the record has changed, then takes its place.
func heldRelaunchOwner(t *testing.T, ctx context.Context, f processCreateCLI) (string, func(change func(*m.Registry) error, relaunch func() error) (time.Duration, error)) {
	t.Helper()
	product, err := os.ReadFile(f.binary)
	if err != nil {
		t.Fatal(err)
	}
	gated := filepath.Join(f.root, "gated-projmux")
	reached, release, real := gated+".reached", gated+".release", gated+".real"
	if err := os.WriteFile(gated, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return gated, func(change func(*m.Registry) error, relaunch func() error) (time.Duration, error) {
		t.Helper()
		for _, path := range []string{reached, release, gated} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		}
		script := fmt.Sprintf("#!/bin/sh\n: > '%s'\nwhile [ ! -e '%s' ]; do sleep 0.01; done\nmv '%s' '%s'\nexec '%s' \"$@\"\n", reached, release, real, gated, gated)
		for path, body := range map[string][]byte{real: product, gated: []byte(script)} {
			if err := os.WriteFile(path, body, 0700); err != nil {
				t.Fatal(err)
			}
		}
		answered := make(chan error, 1)
		go func() { answered <- relaunch() }()
		processCLIUntil(t, ctx, func() bool { _, err := os.Stat(reached); return err == nil })
		if _, err := f.store.Update(change); err != nil {
			t.Fatal(err)
		}
		changed := time.Now()
		if err := os.WriteFile(release, nil, 0600); err != nil {
			t.Fatal(err)
		}
		err := <-answered
		return time.Since(changed), err
	}
}
