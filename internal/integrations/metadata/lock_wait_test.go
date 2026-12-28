package metadata

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

// Both layers of the lock are seen while they are waited for, and not after.
func TestGiveUpLockWaitNamesWhatIsWaitedFor(t *testing.T) {
	for cause, hold := range map[string]func(t *testing.T, store *Store) (release func()){
		lockHeldByWriter: func(t *testing.T, store *Store) func() {
			holdRegistryFlock(t, store)
			return func() { releaseRegistryFlock(t, store) }
		},
		lockHeldByMarker: func(t *testing.T, store *Store) func() {
			if err := os.WriteFile(store.lockPath, fmt.Appendf(nil, "pid=%d\n", os.Getpid()), 0600); err != nil {
				t.Fatal(err)
			}
			return func() {
				if err := os.Remove(store.lockPath); err != nil {
					t.Error(err)
				}
			}
		},
	} {
		t.Run(cause, func(t *testing.T) {
			store := NewStore(PathFor(t.TempDir()))
			keep := func(*coremetadata.Registry) error { return nil }
			if _, err := store.Update(keep); err != nil {
				t.Fatal(err)
			}
			release := hold(t, store)
			done := make(chan error, 1)
			go func() { _, err := store.Update(keep); done <- err }()
			var wait LockWait
			givenUp := 0
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
				var waiting bool
				if wait, waiting = GiveUpLockWait(20*time.Millisecond, func() { givenUp++ }); waiting {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the wait was never seen")
				}
			}
			if _, waiting := GiveUpLockWait(time.Hour, func() { givenUp++ }); waiting {
				t.Error("a short wait counted as a long one")
			}
			err := wait.Err()
			var marked *localstate.FileError
			if !errors.As(err, &marked) || !strings.Contains(err.Error(), store.lockPath) || !strings.Contains(marked.WithoutDir(), "lock on metadata/registry.json.lock after ") || !strings.Contains(err.Error(), cause+"; holder: ") {
				t.Errorf("wait = %v", err)
			}
			release()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if _, waiting := GiveUpLockWait(0, func() { givenUp++ }); waiting {
				t.Error("an ended wait is still seen")
			}
			if givenUp != 1 {
				t.Errorf("gave up %d times, want once", givenUp)
			}
		})
	}
}

func TestLockHeldSeesOnlyAWriterThatHoldsTheLock(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "metadata", "registry.json"))
	if store.LockHeld() {
		t.Fatal("a lock file nobody made is held")
	}
	holdRegistryFlock(t, store)
	if !store.LockHeld() {
		t.Fatal("a held lock is free")
	}
	releaseRegistryFlock(t, store)
	for range 2 { // The probe leaves no lock of its own.
		if store.LockHeld() {
			t.Fatal("a released lock is held")
		}
	}
}
