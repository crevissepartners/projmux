package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/diagnostics"
)

// A delete writes its stop into the waiting claim of a sleeping Agent and
// signals nobody. The owner that meets it did what it was asked, so it ends
// normally; a claim that changed any other way is still its failure.
func TestProcessAsleepEndsNormallyOnlyForAStop(t *testing.T) {
	for _, tc := range []struct {
		name    string
		change  func(*deferredClaimRecord)
		wantErr bool
	}{
		{"stop asked", func(r *deferredClaimRecord) { r.StopRequested = true }, false},
		{"another claimant", func(r *deferredClaimRecord) { r.Nonce += "-other" }, true},
		{"another claimant with a stop", func(r *deferredClaimRecord) { r.Nonce, r.StopRequested = r.Nonce+"-other", true }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, options := deferredClaimFixture(t)
			registry, err := c.loadRegistry()
			if err != nil {
				t.Fatal(err)
			}
			pane, _ := processResumePane(registry, options.Agent.UID)
			binding := processSchemaBinding(pane.Status.ProcessSession.Binding)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_, recorder := newProcessOwnerStop(ctx, c.messagePaths.registryPath, binding)
			asleep := &processAsleep{sleeper: &processIdleSleeper{agents: c}, binding: binding, registryPath: c.messagePaths.registryPath,
				provider: pane.Status.ProcessSession.Provider, recorder: recorder}
			ended := make(chan error, 1)
			go func() {
				_, err := asleep.sleep(ctx)
				ended <- err
			}()
			path := c.deferredClaimPath(binding.Agent)
			for changed := false; !changed; {
				unlock, err := lockDeferredClaim(path)
				if err != nil {
					t.Fatal(err)
				}
				record, err := readDeferredClaim(path)
				if err == nil && deferredClaimLive(record) {
					tc.change(&record)
					err = writeDeferredClaim(path, record)
					changed = true
				}
				unlock()
				if err != nil || ctx.Err() != nil {
					t.Fatal("the owner's claim could not be changed:", err, ctx.Err())
				}
				if !changed {
					time.Sleep(5 * time.Millisecond)
				}
			}
			if err := <-ended; (err != nil) != tc.wantErr || ctx.Err() != nil {
				t.Fatalf("the sleeping owner ended with %v, want an error: %t", err, tc.wantErr)
			}
			if _, err := os.Stat(path); !tc.wantErr && !os.IsNotExist(err) {
				t.Fatalf("the stopped claim remains: %v", err)
			}
		})
	}
}

// requireNoOwnerErrorOutcome asserts that no detached owner below the state dir
// of registryPath journaled its own end as a command failure.
func requireNoOwnerErrorOutcome(t *testing.T, registryPath string) {
	t.Helper()
	path := filepath.Join(filepath.Dir(filepath.Dir(registryPath)), diagnostics.LogDirName, diagnostics.LogFileName)
	events, err := diagnostics.NewStore(path).Read()
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Event == "command.outcome" && event.Level == "error" && (event.Command == "" || event.Command == "process-agent-owner") {
			t.Fatalf("a detached owner ended as an error: %+v", event)
		}
	}
}
