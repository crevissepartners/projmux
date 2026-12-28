package agentmessage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

// releaseLockRetryInterval is how often a caller waiting behind another holder
// retries a per-target lock.
const releaseLockRetryInterval = 10 * time.Millisecond

// HeldFor lists every held record addressed to agentUID that a release may push,
// oldest acceptance first: one that awaits a resume belongs to its claim. It only reads: a store that does not exist yet has
// nothing held, and the read creates no directory or lock file for it.
func (s *Store) HeldFor(agentUID string) ([]Record, error) {
	if s == nil || s.path == "" {
		return nil, errors.New("agent message store path is empty")
	}
	if _, err := os.Stat(s.path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var held []Record
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		for _, record := range state.Records {
			if record.Delivery.State == coremessage.StateHeld && record.Delivery.Reason != "target-awaiting-resume" &&
				record.Envelope.Target.AgentUID == agentUID {
				held = append(held, record)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(held, func(i, j int) bool {
		if !held[i].Envelope.AcceptedAt.Equal(held[j].Envelope.AcceptedAt) {
			return held[i].Envelope.AcceptedAt.Before(held[j].Envelope.AcceptedAt)
		}
		return held[i].Envelope.MessageRef < held[j].Envelope.MessageRef
	})
	return held, nil
}

// LockTargetRelease takes the lock that serializes releasing held messages to
// one target Agent. It is a sibling of the store lock, not the store lock
// itself, so a release holds it across provider submits without blocking any
// store reader or writer. A caller queues behind another release for at most
// wait and then gets ErrBusy. The returned function releases the lock.
func (s *Store) LockTargetRelease(agentUID string, wait time.Duration) (func(), error) {
	return s.lockTarget("release", agentUID, wait)
}

// LockTargetDispatch takes the lock that serializes one send's dispatch to one
// target Agent: reading the target's held records, the provider submit, and
// recording its result. A later send that reads held records only after an
// earlier send recorded its hold cannot overtake it. It is separate from the
// release lock, which a release keeps across its waits, and like it never
// blocks a store reader or writer. A caller queues for at most wait and then
// gets ErrBusy. The returned function releases the lock.
func (s *Store) LockTargetDispatch(agentUID string, wait time.Duration) (func(), error) {
	return s.lockTarget("dispatch", agentUID, wait)
}

// HasTargetDispatch reports whether the target's dispatch lock may have been
// taken. Only a lock file known to be absent means nobody holds it; asking
// creates nothing.
func (s *Store) HasTargetDispatch(agentUID string) bool {
	_, err := os.Stat(s.targetLockPath("dispatch", agentUID))
	return !errors.Is(err, os.ErrNotExist)
}

// TargetDispatchHeld reports whether someone holds the target's dispatch lock,
// for a read that must change nothing: it creates no file and repairs no mode.
// An absent lock file is held by nobody; one that cannot be tried counts held.
func (s *Store) TargetDispatchHeld(agentUID string) bool {
	path := s.targetLockPath("dispatch", agentUID)
	lock, err := os.Open(path) // #nosec G304 -- private store sibling named by a digest.
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	defer lock.Close()
	value, _ := targetLocks.LoadOrStore(path, &sync.Mutex{})
	inProcess := value.(*sync.Mutex)
	if !inProcess.TryLock() {
		return true
	}
	defer inProcess.Unlock()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return true
	}
	_ = unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	return false
}

func (s *Store) targetLockPath(kind, agentUID string) string {
	digest := sha256.Sum256([]byte(agentUID))
	return filepath.Join(filepath.Dir(s.path), fmt.Sprintf("%s-%x.flock", kind, digest[:12]))
}

// targetLocks orders holders of one per-target lock inside this process. The
// flock orders processes but gives in-process holders no memory ordering, so a
// holder takes this mutex first, keyed by the lock file path.
var targetLocks sync.Map

func (s *Store) lockTarget(kind, agentUID string, wait time.Duration) (func(), error) {
	return s.lockTargetContext(context.Background(), kind, agentUID, wait)
}

// LockTargetDispatchContext retains send ordering while honoring a caller's
// earlier deadline. Cancellation never dispatches through the held lock.
func (s *Store) LockTargetDispatchContext(ctx context.Context, agentUID string, wait time.Duration) (func(), error) {
	return s.lockTargetContext(ctx, "dispatch", agentUID, wait)
}
func (s *Store) lockTargetContext(ctx context.Context, kind, agentUID string, wait time.Duration) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if s == nil || s.path == "" {
		return nil, errors.New("agent message store path is empty")
	}
	if !coremessage.ValidRef(agentUID) {
		return nil, coremessage.EnvelopeRefusal(coremessage.ReasonRouteInvalid, kind+" target Agent uid is not a valid ref")
	}
	dir := filepath.Dir(s.path)
	if err := localstate.EnsurePrivateDir(dir); err != nil {
		return nil, err
	}
	path := s.targetLockPath(kind, agentUID)
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, localstate.PrivateFileMode) // #nosec G304 -- private store sibling named by a digest.
	if err != nil {
		return nil, err
	}
	value, _ := targetLocks.LoadOrStore(path, &sync.Mutex{})
	inProcess := value.(*sync.Mutex)
	deadline := time.Now().Add(wait)
	for {
		if err := ctx.Err(); err != nil {
			_ = lock.Close()
			return nil, err
		}
		err = unix.EWOULDBLOCK
		if inProcess.TryLock() {
			err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB)
			if err == nil {
				break
			}
			inProcess.Unlock()
		}
		if !lockBusy(err) || !time.Now().Before(deadline) {
			_ = lock.Close()
			if lockBusy(err) {
				return nil, ErrBusy
			}
			return nil, err
		}
		timer := time.NewTimer(releaseLockRetryInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = lock.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return func() {
		_ = unix.Flock(int(lock.Fd()), unix.LOCK_UN)
		_ = lock.Close()
		inProcess.Unlock()
	}, nil
}
