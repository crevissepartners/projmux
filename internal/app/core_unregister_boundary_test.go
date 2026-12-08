package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
	"golang.org/x/sys/unix"
)

// The SDK constructs its own Store. Observe every exclusive Registry lock
// attempt, including locked reads. Callers must not run in parallel.
func observeBoundaryWriteLocks() (func() []store.LockObservation, func()) {
	var mu sync.Mutex
	var events []store.LockObservation
	restore := store.SetLockObserver(func(event store.LockObservation) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, event)
	})
	return func() []store.LockObservation {
		mu.Lock()
		defer mu.Unlock()
		return append([]store.LockObservation(nil), events...)
	}, restore
}

func TestUnregisterPreviewAndCommitLockBoundary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	reg, _ := sdkResourceFixture(t)
	for _, sdk := range []bool{false, true} {
		t.Run(map[bool]string{true: "SDK", false: "CLI"}[sdk], func(t *testing.T) {
			state, _, client := renameState(t, reg)
			before := projectRegistryBytes(t, state)
			path := store.PathFor(state)
			ref := "uid:prj-alpha"
			events, restore := observeBoundaryWriteLocks()
			defer restore()
			if sdk {
				got, err := client.UnregisterProject(context.Background(), core.UnregisterRequest{Ref: ref, DryRun: true})
				if err != nil || got.Committed || got.OperationID != "" || got.Plan.Kind != core.KindProject ||
					len(got.Plan.Targets) != 1 || got.Plan.Targets[0].UID != "prj-alpha" {
					t.Fatalf("SDK preview: %+v %v", got, err)
				}
				got, err = client.UnregisterProject(context.Background(), core.UnregisterRequest{Ref: ref})
				var refusal *projmux.Refusal
				if !errors.As(err, &refusal) || refusal.Code != projmux.CodeConfirmationRequired || got.Committed {
					t.Fatalf("SDK without confirmation: %+v %v", got, err)
				}
			} else {
				out, stderr, err := unregisterCLI(t, state, []string{ref}, true, false)
				if err != nil || stderr != "" || !strings.Contains(out, "project/alpha uid=prj-alpha") {
					t.Fatalf("CLI preview: %q %q %v", out, stderr, err)
				}
				if _, _, err := unregisterCLI(t, state, []string{"uid:absent"}, false, true); err == nil {
					t.Fatal("CLI accepted an absent Project")
				}
			}
			if got := events(); len(got) != 0 || projectRegistryBytes(t, state) != before {
				t.Fatalf("preview/refusal wrote or attempted an exclusive Registry lock: %+v", got)
			}
			if _, err := os.Stat(filepath.Join(state, deletionRecordsFile)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("preview/refusal produced a deletion record: %v", err)
			}

			if sdk {
				got, err := client.UnregisterProject(context.Background(), core.UnregisterRequest{Ref: ref, Confirm: true})
				if err != nil || !got.Committed {
					t.Fatalf("SDK commit: %+v %v", got, err)
				}
			} else if _, warnings, err := unregisterCLI(t, state, []string{ref}, false, true); err != nil || warnings != "" {
				t.Fatalf("CLI commit: %q %v", warnings, err)
			}
			got := events()
			if len(got) != 1 || got[0].Operation != store.LockOperationUpdate ||
				got[0].Outcome != store.LockOutcomeReleased || got[0].Failed {
				t.Fatalf("confirmed unregister must complete one Store update: %+v", got)
			}
			fd, err := os.OpenFile(path+".flock", os.O_RDWR, 0600)
			if err != nil {
				t.Fatal(err)
			}
			defer fd.Close()
			if err := unix.Flock(int(fd.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
				t.Fatalf("commit left the real Store lock held: %v", err)
			}
			if _, err := os.Stat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("commit left the compatibility lock marker: %v", err)
			}
			if err := unix.Flock(int(fd.Fd()), unix.LOCK_UN); err != nil {
				t.Fatal(err)
			}
			after := projectRegistry(t, state)
			if _, ok := after.Project("prj-alpha"); ok {
				t.Fatal("unregistered Project survived real Store readback")
			}
			if _, ok := after.Project("prj-beta"); !ok {
				t.Fatal("unrelated Project was removed")
			}
		})
	}
}
