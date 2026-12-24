package app

import (
	"context"
	"os"
	"sync/atomic"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// countRegistryDecodes counts the content decodes of the Registry at path that
// this process runs from now on.
func countRegistryDecodes(t *testing.T, path string) *atomic.Int64 {
	t.Helper()
	count := new(atomic.Int64)
	t.Cleanup(intmetadata.ObserveDecodes(func(decoded string) {
		if decoded == path {
			count.Add(1)
		}
	}))
	return count
}

func TestClaudeProcessOwnerStateRequestsReuseUnchangedRegistry(t *testing.T) {
	testProcessOwnerStateRequestsReuseUnchangedRegistry(t, aiModeClaude)
}

func TestCodexProcessOwnerStateRequestsReuseUnchangedRegistry(t *testing.T) {
	testProcessOwnerStateRequestsReuseUnchangedRegistry(t, aiModeCodex)
}

// Observe and events requests against an owner with a pending control decode an
// unchanged Registry at most once, and the next request after a change sees it.
func testProcessOwnerStateRequestsReuseUnchangedRegistry(t *testing.T, provider string) {
	var binding processhost.Binding
	var path string
	var store *intmetadata.Store
	var snap processhost.Snapshot
	recheck := func() {}
	if provider == aiModeClaude {
		f := newProcessClaudeFixture(t, nil)
		f.turn(t, "reuse-pending", "question")
		snap = f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) > 0 })
		binding, path, store = f.binding, f.path, f.store
		// The helper's check reloads the Registry after its stat identity
		// changes. Changing only the file time puts one such check inside the
		// counted span every time.
		recheck = func() {
			t.Helper()
			before := f.registryChecks.Load()
			if err := os.Chtimes(f.path, time.Time{}, time.Now().Add(-time.Hour)); err != nil {
				t.Fatal(err)
			}
			f.wait(t, func(processhost.Snapshot) bool { return f.registryChecks.Load() > before })
		}
	} else {
		f := newProcessCodexFixture(t, nil)
		f.turn(t, "reuse-pending", "controls")
		snap = f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 2 })
		binding, path, store = f.endpoint.binding, f.path, f.store
	}
	reg := installProcessObservationSchema(t, store, binding, snap)
	read := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), localipc.Deadline)
		defer cancel()
		observer := remoteProcessObserver{ctx: ctx, registry: reg, registryPath: path, binding: binding}
		if _, err := observer.Observe(binding); err != nil {
			return err
		}
		_, err := observer.service().ReadProcessHostEvents(0)
		return err
	}
	mustRead := func() {
		t.Helper()
		if err := read(); err != nil {
			t.Fatal(err)
		}
	}
	mustRead()
	decodes := countRegistryDecodes(t, path)
	recheck()
	for range 5 {
		mustRead()
	}
	if got := decodes.Load(); got != 0 {
		t.Fatalf("10 state requests decoded an unchanged Registry %d times", got)
	}

	// The owner answers from the changed Registry at once: a child it no longer
	// declares is refused by the next request.
	if _, err := store.Update(func(reg *coremetadata.Registry) error {
		pane, _ := reg.Pane(binding.Pane)
		pane.Status.Activation.Process.Child.Start = "replaced"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := read(); err == nil {
		t.Fatal("state request was accepted from the Registry as it was before the change")
	}
}

// The Transactions.Current check behind ValidateAuthority runs on every control
// synchronization, including the 100ms recheck of a pending control.
func TestProcessOwnerCurrentCheckReusesUnchangedRegistry(t *testing.T) {
	f := newProcessClaudeFixture(t, nil)
	// SessionStart registration writes the Registry; count only after it.
	f.proof(t)
	current := (&createCommand{}).processCreateTransactions(f.path).Current
	check := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		return current(ctx, f.binding)
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	decodes := countRegistryDecodes(t, f.path)
	for range 10 {
		if err := check(); err != nil {
			t.Fatal(err)
		}
	}
	if got := decodes.Load(); got != 0 {
		t.Fatalf("10 checks decoded an unchanged Registry %d times", got)
	}
}

// A pending Codex control synchronization resolves the owner's route each time.
func TestCodexProcessOwnerRouteReusesUnchangedRegistry(t *testing.T) {
	f := newProcessCodexFixture(t, nil)
	f.turn(t, "reuse-route", "controls")
	f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 2 })
	route := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := f.endpoint.route(ctx); err != nil {
			t.Fatal(err)
		}
	}
	route()
	// Each route also validates the handle's authority, where this fixture's own
	// Transactions read the Registry without reuse; only what a route adds counts.
	decodes := countRegistryDecodes(t, f.path)
	for range 10 {
		if err := f.endpoint.handle.ValidateAuthority(context.Background(), f.endpoint.authority()); err != nil {
			t.Fatal(err)
		}
	}
	authority := decodes.Load()
	for range 10 {
		route()
	}
	if got := decodes.Load() - authority; got != authority {
		t.Fatalf("10 routes decoded an unchanged Registry %d times beside their %d authority checks", got-authority, authority)
	}
}
