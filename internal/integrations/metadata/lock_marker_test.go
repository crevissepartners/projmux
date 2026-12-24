package metadata

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

// markerClock is a clock that moves only when the test moves it, so the grace an
// empty marker is watched for is spent in simulated time.
type markerClock struct{ now time.Time }

func (c *markerClock) read() time.Time { return c.now }

func (c *markerClock) advance(step time.Duration) { c.now = c.now.Add(step) }

func assertNoMarkerStage(t *testing.T, store *Store) {
	t.Helper()
	if _, err := os.Lstat(store.lockPath + ".new"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the staged lock marker survived: %v", err)
	}
}

// TestUpdateReclaimsAnEmptyLockMarker covers a writer killed between creating
// the marker and recording its pid: the next public write succeeds, whether or
// not a registry was ever committed.
func TestUpdateReclaimsAnEmptyLockMarker(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		seed func(*testing.T, *Store)
	}{
		{name: "no registry yet", seed: func(*testing.T, *Store) {}},
		{name: "an existing registry", seed: func(t *testing.T, store *Store) {
			t.Helper()
			registerProject(t, store, "/src/projmux")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			store := testStore(t)
			test.seed(t, store)
			writeLegacyMarker(t, store, "")
			store.SetClock(steppingClock(fixedNow, 250*time.Millisecond))

			ran := false
			if _, err := store.Update(func(*coremetadata.Registry) error {
				ran = true
				return nil
			}); err != nil {
				t.Fatalf("Update over an empty lock marker: %v", err)
			}
			if !ran {
				t.Fatal("the mutation did not run")
			}
			if _, err := os.Lstat(store.lockPath); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("the marker survived release: %v", err)
			}
			assertNoMarkerStage(t, store)
			assertNoStagedGarbage(t, store)
		})
	}
}

// TestAnEmptyLockMarkerIsNotReclaimedOnceItChanges covers the grace: a marker
// that gains an owner is kept, and another empty file in its place is watched
// from the start again.
func TestAnEmptyLockMarkerIsNotReclaimedOnceItChanges(t *testing.T) {
	t.Parallel()

	t.Run("an owner recorded inside the grace keeps the marker", func(t *testing.T) {
		t.Parallel()

		store := NewStore(PathFor(t.TempDir()))
		writeLegacyMarker(t, store, "")
		clock := &markerClock{now: fixedNow}
		store.SetClock(clock.read)
		record := fmt.Sprintf("pid=%d\n", os.Getpid())

		sleeps := 0
		lease, err := store.acquireLockWithDeadline(t.Context(), 30*time.Second, func(time.Duration) {
			if sleeps == 2 {
				writeLegacyMarker(t, store, record)
			}
			sleeps++
			clock.advance(250 * time.Millisecond)
		})
		if lease != nil {
			lease.release()
			t.Fatal("a marker that recorded a live owner was reclaimed")
		}
		if !errors.Is(err, ErrLockTimeout) {
			t.Fatalf("error = %v, want %v", err, ErrLockTimeout)
		}
		if got := readFile(t, store.lockPath); got != record {
			t.Fatalf("marker = %q, want %q", got, record)
		}
		assertNoMarkerStage(t, store)
	})

	t.Run("a different empty file is watched from the start", func(t *testing.T) {
		t.Parallel()

		store := NewStore(PathFor(t.TempDir()))
		writeLegacyMarker(t, store, "")
		clock := &markerClock{now: fixedNow}
		store.SetClock(clock.read)

		sleeps := 0
		var replacedAt time.Time
		lease, err := store.acquireLockWithDeadline(t.Context(), 30*time.Second, func(time.Duration) {
			clock.advance(250 * time.Millisecond)
			sleeps++
			if sleeps != 3 {
				return
			}
			// Created next to the old one and renamed over it, so the two cannot
			// share an inode.
			other := filepath.Join(filepath.Dir(store.lockPath), "replacement")
			if err := os.WriteFile(other, nil, 0o600); err != nil {
				t.Fatalf("write replacement marker: %v", err)
			}
			if err := os.Rename(other, store.lockPath); err != nil {
				t.Fatalf("replace marker: %v", err)
			}
			replacedAt = clock.now
		})
		if err != nil {
			t.Fatalf("acquire over an empty marker: %v", err)
		}
		defer lease.release()
		if replacedAt.IsZero() {
			t.Fatalf("the marker was taken after %d sleeps, before it could be replaced", sleeps)
		}
		if waited := clock.now.Sub(replacedAt); waited < time.Second {
			t.Fatalf("the replacement was reclaimed after %s, want at least 1s", waited)
		}
		assertNoMarkerStage(t, store)
	})
}

// TestAnEmptyLockMarkerIsKeptWhileAnotherWriterHoldsTheKernelLock is the state a
// current install is in between creating its marker and recording its pid.
func TestAnEmptyLockMarkerIsKeptWhileAnotherWriterHoldsTheKernelLock(t *testing.T) {
	t.Parallel()

	store := NewStore(PathFor(t.TempDir()))
	holdRegistryFlock(t, store)
	writeLegacyMarker(t, store, "")
	store.SetClock(steppingClock(fixedNow, time.Minute))

	lease, err := store.acquireLockWithDeadline(t.Context(), 30*time.Second, func(time.Duration) {})
	if lease != nil {
		lease.release()
		t.Fatal("a lease was granted while another writer held the kernel lock")
	}
	if !errors.Is(err, ErrLockTimeout) {
		t.Fatalf("error = %v, want %v", err, ErrLockTimeout)
	}
	if got := readFile(t, store.lockPath); got != "" {
		t.Fatalf("marker = %q, want it left empty", got)
	}
	assertNoMarkerStage(t, store)
}

// TestAnEmptyLockMarkerThatCannotBeOpenedIsNeverReclaimed keeps a marker whose
// contents cannot be read, whatever its size.
func TestAnEmptyLockMarkerThatCannotBeOpenedIsNeverReclaimed(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root can open a mode 000 file")
	}

	store := NewStore(PathFor(t.TempDir()))
	writeLegacyMarker(t, store, "")
	if err := os.Chmod(store.lockPath, 0); err != nil {
		t.Fatalf("make the marker unreadable: %v", err)
	}
	clock := &markerClock{now: fixedNow}
	store.SetClock(clock.read)

	lease, err := store.acquireLockWithDeadline(t.Context(), 5*time.Second, func(time.Duration) {
		clock.advance(250 * time.Millisecond)
	})
	if lease != nil {
		lease.release()
		t.Fatal("an unreadable marker was reclaimed")
	}
	if !errors.Is(err, ErrLockTimeout) {
		t.Fatalf("error = %v, want %v", err, ErrLockTimeout)
	}
	if _, err := os.Lstat(store.lockPath); err != nil {
		t.Fatalf("the unreadable marker is gone: %v", err)
	}
	assertNoMarkerStage(t, store)
}

// TestTheLockMarkerIsPublishedWithItsOwner stops just before publication: the
// marker name does not exist yet and the staged file already records the pid.
func TestTheLockMarkerIsPublishedWithItsOwner(t *testing.T) {
	t.Parallel()

	store := testStore(t)
	want := fmt.Sprintf("pid=%d\n", os.Getpid())
	staged := store.lockPath + lockStageSuffix
	fired := 0
	store.hooks.beforeMarkerLink = func() error {
		fired++
		if _, err := os.Lstat(store.lockPath); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the marker is visible before publication: %v", err)
		}
		if got := readFile(t, staged); got != want {
			t.Errorf("staged marker = %q, want %q", got, want)
		}
		return nil
	}

	if _, err := store.Update(func(*coremetadata.Registry) error {
		if got := readFile(t, store.lockPath); got != want {
			t.Errorf("published marker = %q, want %q", got, want)
		}
		assertMode(t, store.lockPath, 0o600)
		assertNoMarkerStage(t, store)
		return nil
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if fired != 1 {
		t.Fatalf("publication hook fired %d times, want 1", fired)
	}
	assertNoMarkerStage(t, store)
}

// TestAFailedLockMarkerPublicationLeavesNothing covers a publication that cannot
// complete: the write fails, no marker or staged file stays, and the next writer
// is not blocked.
func TestAFailedLockMarkerPublicationLeavesNothing(t *testing.T) {
	t.Parallel()

	store := testStore(t)
	injected := errors.New("no space left")
	store.hooks.beforeMarkerLink = func() error { return injected }

	if _, err := store.Update(func(*coremetadata.Registry) error {
		t.Error("the mutation ran without a published marker")
		return nil
	}); !errors.Is(err, injected) {
		t.Fatalf("Update = %v, want %v", err, injected)
	}
	if _, err := os.Lstat(store.lockPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a marker was published: %v", err)
	}
	assertNoMarkerStage(t, store)

	store.hooks.beforeMarkerLink = nil
	if _, err := store.Update(func(*coremetadata.Registry) error { return nil }); err != nil {
		t.Fatalf("Update after a failed publication: %v", err)
	}
}

// TestAWriterKilledBetweenLinkAndRemovalLeavesNoTrap starts from the marker and
// its staged file being one inode. Staging over that file would empty the marker.
func TestAWriterKilledBetweenLinkAndRemovalLeavesNoTrap(t *testing.T) {
	t.Parallel()

	leftover := func(t *testing.T, pid int) (*Store, string) {
		t.Helper()
		store := NewStore(PathFor(t.TempDir()))
		record := fmt.Sprintf("pid=%d\n", pid)
		writeLegacyMarker(t, store, record)
		if err := os.Link(store.lockPath, store.lockPath+lockStageSuffix); err != nil {
			t.Fatalf("link staged marker: %v", err)
		}
		return store, record
	}

	t.Run("a dead owner", func(t *testing.T) {
		t.Parallel()

		store, _ := leftover(t, exitedPID(t))
		store.SetClock(steppingClock(fixedNow, time.Minute))
		lease, err := store.acquireLockWithDeadline(t.Context(), 30*time.Second, func(time.Duration) {})
		if err != nil {
			t.Fatalf("acquire over a dead owner's marker: %v", err)
		}
		if got, want := readFile(t, store.lockPath), fmt.Sprintf("pid=%d\n", os.Getpid()); got != want {
			t.Fatalf("marker = %q, want %q", got, want)
		}
		assertNoMarkerStage(t, store)
		lease.release()
	})

	t.Run("a live owner", func(t *testing.T) {
		t.Parallel()

		store, record := leftover(t, os.Getpid())
		store.SetClock(steppingClock(fixedNow, time.Minute))
		lease, err := store.acquireLockWithDeadline(t.Context(), 30*time.Second, func(time.Duration) {})
		if lease != nil {
			lease.release()
			t.Fatal("a live owner's marker was taken")
		}
		if !errors.Is(err, ErrLockTimeout) {
			t.Fatalf("error = %v, want %v", err, ErrLockTimeout)
		}
		if got := readFile(t, store.lockPath); got != record {
			t.Fatalf("marker = %q, want %q", got, record)
		}
	})
}

// TestPublishingALockMarkerNeverReplacesOneAlreadyThere lets another writer take
// the marker name after the staged file is complete and before it is published.
func TestPublishingALockMarkerNeverReplacesOneAlreadyThere(t *testing.T) {
	t.Parallel()

	store := NewStore(PathFor(t.TempDir()))
	if err := localstate.EnsurePrivateDir(filepath.Dir(store.lockPath)); err != nil {
		t.Fatalf("create lock dir: %v", err)
	}
	clock := &markerClock{now: fixedNow}
	store.SetClock(clock.read)
	// A live pid that is not the one this process would stage.
	other := fmt.Sprintf("pid=%d\n", os.Getppid())
	fired := 0
	store.hooks.beforeMarkerLink = func() error {
		fired++
		writeLegacyMarker(t, store, other)
		return nil
	}

	lease, err := store.acquireLockWithDeadline(t.Context(), time.Second, func(time.Duration) {
		clock.advance(250 * time.Millisecond)
	})
	if lease != nil {
		lease.release()
		t.Fatal("a lease was granted over another writer's marker")
	}
	if !errors.Is(err, ErrLockTimeout) {
		t.Fatalf("error = %v, want %v", err, ErrLockTimeout)
	}
	if fired != 1 {
		t.Fatalf("publication hook fired %d times, want 1", fired)
	}
	if got := readFile(t, store.lockPath); got != other {
		t.Fatalf("marker = %q, want %q", got, other)
	}
	assertNoMarkerStage(t, store)
}
