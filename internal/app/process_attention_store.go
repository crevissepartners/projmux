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

// findProcessAttention returns the record of exactly this run and its key.
func findProcessAttention(records map[string]processAttentionRecord, binding processhost.Binding) (string, processAttentionRecord, bool) {
	for _, key := range processattention.Keys(binding) {
		if r, ok := records[key]; ok && r.Binding == binding {
			return key, r, true
		}
	}
	return "", processAttentionRecord{}, false
}

// placeProcessAttention adds the record of a run that has none and returns its
// key, the Pane's own. Another run's record there moves to that run's key.
func placeProcessAttention(records map[string]processAttentionRecord, r processAttentionRecord) string {
	pane := r.Binding.Pane
	if other, ok := records[pane]; ok && other.Binding != r.Binding {
		records[processattention.Keys(other.Binding)[1]] = other
	}
	records[pane] = r
	return pane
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

// activate gives a started run its record and drops those of ended, runs of the
// same Pane proven to be over. It neither needs nor changes any other run's
// record: a late write or clear of an older run reaches only its own.
func (s *processAttentionStore) activate(binding processhost.Binding, provider string, ended ...processhost.Binding) error {
	if binding.Pane == "" || binding.Generation == "" || binding.Host == "" || (provider != "claude" && provider != "codex") {
		return processhost.ErrStale
	}
	return s.update(func(records map[string]processAttentionRecord) error {
		changed := false
		for _, run := range ended {
			if key, _, ok := findProcessAttention(records, run); ok && run != binding {
				delete(records, key)
				changed = true
			}
		}
		if _, _, ok := findProcessAttention(records, binding); !ok {
			placeProcessAttention(records, processAttentionRecord{Binding: binding, Provider: provider, Pending: map[string]processAttentionPending{}})
			changed = true
		}
		if !s.removeAbsentPanes(records, binding.Pane) && !changed {
			return errProcessAttentionUnchanged
		}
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
	for key, r := range records {
		pane := key
		if key == processattention.Keys(r.Binding)[1] {
			pane = r.Binding.Pane
		}
		if _, ok := registry.Pane(pane); !ok && pane != keep {
			delete(records, key)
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
		key, r, ok := findProcessAttention(records, binding)
		if !ok || r.Sequence != sequence {
			return processhost.ErrStale
		}
		if r.Badge != aibadge.ResponseComplete {
			return errProcessAttentionUnchanged
		}
		r.Badge = ""
		r.AckSequence = sequence
		records[key] = r
		return nil
	})
}
