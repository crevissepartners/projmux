package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/crevissepartners/projmux/internal/core/aibadge"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/processattention"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

// The record layout lives with the read-only service; the defined type keeps
// the writer-side methods in this package.
type processAttentionRecord processattention.Record

type processAttentionPending = processattention.Pending

// The process stream has no picker action deadline. Give a burst of durable
// writers its own finite budget; a held lock still returns ErrLockTimeout.
const processAttentionLockWaitLimit = 2 * time.Second

type processAttentionStore struct {
	path string
	// Internal test seams for observing contention and exercising expiry.
	lockWaitLimit      time.Duration
	afterContendedLock func()
}

func newProcessAttentionStore(stateDir string) *processAttentionStore {
	return &processAttentionStore{path: processattention.StorePath(stateDir)}
}

var errProcessAttentionDamaged = processattention.ErrDamaged

// errProcessAttentionUnchanged is a change's answer that the file already says
// what it would write.
var errProcessAttentionUnchanged = errors.New("process attention store unchanged")

func (s *processAttentionStore) read() (map[string]processAttentionRecord, error) {
	stored, err := processattention.ReadFile(s.path)
	if err != nil {
		return nil, localstate.MarkFileError(filepath.Dir(s.path), err)
	}
	records := make(map[string]processAttentionRecord, len(stored))
	for pane, r := range stored {
		records[pane] = processAttentionRecord(r)
	}
	return records, nil
}

// Writers lock a persistent inode; process death releases the kernel lock.
// Never unlink the lock: another writer may already be waiting on that inode.
// committed runs under the lock once the file says what change asked for.
func (s *processAttentionStore) update(change func(map[string]processAttentionRecord) error, committed ...func()) (err error) {
	defer func() { err = localstate.MarkFileError(filepath.Dir(s.path), err) }()
	if err := localstate.EnsurePrivateDir(filepath.Dir(s.path)); err != nil {
		return err
	}
	limit := s.lockWaitLimit
	if limit <= 0 {
		limit = processAttentionLockWaitLimit
	}
	lock, err := localstate.AcquireFileLock(s.path+".lock", limit, s.afterContendedLock)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	defer func() { _ = unix.Flock(int(lock.Fd()), unix.LOCK_UN) }()
	records, err := s.read()
	if errors.Is(err, errProcessAttentionDamaged) {
		if err = s.recoverDamaged(); err != nil {
			return err
		}
		records = map[string]processAttentionRecord{}
	}
	if err != nil {
		return err
	}
	switch err = change(records); {
	case errors.Is(err, errProcessAttentionUnchanged):
	case err != nil:
		return err
	default:
		if err = s.write(records); err != nil {
			return err
		}
	}
	for _, done := range committed {
		done()
	}
	return nil
}

// Called only while holding the persistent writer lock. Preserve the exact
// damaged bytes durably before replacing the store; backup failure keeps the
// original intact. Backups have no automatic retention or deletion policy.
func (s *processAttentionStore) recoverDamaged() error {
	data, err := os.ReadFile(s.path) // #nosec G304 -- exact per-user store path under its writer lock.
	if err != nil {
		return err
	}
	backup, err := os.CreateTemp(filepath.Dir(s.path), filepath.Base(s.path)+".damaged-*")
	if err != nil {
		return fmt.Errorf("back up damaged process attention store: %w", err)
	}
	defer func() { _ = backup.Close() }()
	if _, err = backup.Write(data); err != nil {
		return err
	}
	if err = backup.Sync(); err != nil {
		return err
	}
	if err = backup.Close(); err != nil {
		return err
	}
	if err = s.syncDirectory(); err != nil {
		return err
	}
	return s.write(map[string]processAttentionRecord{})
}

func (s *processAttentionStore) write(records map[string]processAttentionRecord) error {
	data, err := json.Marshal(records)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	temp, err := os.CreateTemp(dir, ".process-attention-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	defer func() { _ = temp.Close() }()
	if _, err = temp.Write(data); err != nil {
		return err
	}
	if err = temp.Sync(); err != nil {
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	if err = os.Rename(temp.Name(), s.path); err != nil {
		return err
	}
	return s.syncDirectory()
}

func (s *processAttentionStore) syncDirectory() error {
	directory, err := os.Open(filepath.Dir(s.path)) // #nosec G304 -- EnsurePrivateDir validated this exact store parent.
	if err != nil {
		return err
	}
	defer func() { _ = directory.Close() }()
	return directory.Sync()
}

// activate is an explicit generation CAS, never an event-side upsert. An old
// writer cannot reactivate its generation by replaying an observation.
func (s *processAttentionStore) activate(binding processhost.Binding, provider, previous string) error {
	if binding.Pane == "" || binding.Generation == "" || binding.Host == "" || (provider != "claude" && provider != "codex") {
		return processhost.ErrStale
	}
	return s.update(func(records map[string]processAttentionRecord) error {
		old, exists := records[binding.Pane]
		if exists && old.Binding == binding {
			if !s.removeAbsentPanes(records, binding.Pane) {
				return errProcessAttentionUnchanged
			}
			return nil
		}
		if (exists && old.Binding.Generation != previous) || (!exists && previous != "") {
			return processhost.ErrStale
		}
		s.removeAbsentPanes(records, binding.Pane)
		records[binding.Pane] = processAttentionRecord{Binding: binding, Provider: provider, Pending: map[string]processAttentionPending{}}
		return nil
	})
}

// removeAbsentPanes deletes the records of Panes the Registry no longer has,
// keeping keep, and reports whether any went. The caller holds the writer lock,
// and a record is written only after its Pane is committed, so the Registry read
// here has every Pane that owns one. A removal cannot be undone: a Registry that
// is absent, not at the current schema or invalid removes nothing.
func (s *processAttentionStore) removeAbsentPanes(records map[string]processAttentionRecord, keep string) bool {
	registry, decided, err := intmetadata.NewStore(intmetadata.PathFor(filepath.Dir(s.path))).LoadDegradedReadOnlyDecided()
	if err != nil || !decided || registry.Validate() != nil {
		return false
	}
	removed := false
	for pane := range records {
		if _, ok := registry.Pane(pane); !ok && pane != keep {
			delete(records, pane)
			removed = true
		}
	}
	return removed
}

// clear mirrors attention clear: completion decoration is consumed, whereas
// active questions/approvals and the separate notification queue survive.
// The observation sequence also fences a newer question in the same generation.
func (s *processAttentionStore) clear(binding processhost.Binding, sequence uint64) error {
	return s.update(func(records map[string]processAttentionRecord) error {
		r, ok := records[binding.Pane]
		if !ok || r.Binding != binding || r.Sequence != sequence {
			return processhost.ErrStale
		}
		if r.Badge != aibadge.ResponseComplete {
			return errProcessAttentionUnchanged
		}
		r.Badge = ""
		r.AckSequence = sequence
		records[binding.Pane] = r
		return nil
	})
}
