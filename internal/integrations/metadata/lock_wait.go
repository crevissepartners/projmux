package metadata

import (
	"fmt"
	"sync"
	"time"
)

// LockWait is one wait for a Registry mutation lock that has not ended yet.
type LockWait struct {
	store   *Store
	cause   string
	started time.Time
}

// lockWaits holds the waits of this process, whichever Store they belong to.
var lockWaits = struct {
	sync.Mutex
	current map[*LockWait]struct{}
}{current: map[*LockWait]struct{}{}}

// beginLockWait records a wait until the returned function is called. Only a
// contended acquisition comes here.
func (s *Store) beginLockWait(cause string) (end func()) {
	wait := &LockWait{store: s, cause: cause, started: time.Now()}
	lockWaits.Lock()
	lockWaits.current[wait] = struct{}{}
	lockWaits.Unlock()
	return func() {
		lockWaits.Lock()
		delete(lockWaits.current, wait)
		lockWaits.Unlock()
	}
}

// CurrentLockWait returns the longest wait of this process that has lasted at
// least held. A process that must end before the wait does can say with it what
// it was waiting for.
func CurrentLockWait(held time.Duration) (LockWait, bool) {
	lockWaits.Lock()
	defer lockWaits.Unlock()
	var longest *LockWait
	for wait := range lockWaits.current {
		if time.Since(wait.started) >= held && (longest == nil || wait.started.Before(longest.started)) {
			longest = wait
		}
	}
	if longest == nil {
		return LockWait{}, false
	}
	return *longest, true
}

// Err describes the wait like a lock timeout does, with the holder as it can be
// observed now. It carries the same mark for the paths in its text.
func (w LockWait) Err() error {
	return w.store.fileFailure(fmt.Errorf("metadata: still waiting for the lock on %s after %s: %s; holder: %s",
		w.store.lockPath, time.Since(w.started).Round(time.Millisecond), w.cause, describeLockHolder(w.store.lockPath)))
}
