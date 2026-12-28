// Package processattention reads the durable process attention store and the
// current process declarations without any owner socket access. Writers stay
// with the foreground owner.
package processattention

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/crevissepartners/projmux/internal/core/aibadge"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// Record holds only routing and lifecycle metadata. Provider frames, question
// text, tool input, answers and diagnostics remain outside the store.
type Record struct {
	Binding        processhost.Binding
	Provider       string
	Sequence       uint64
	Badge          string
	AckSequence    uint64
	Terminal       bool
	PendingEnded   bool
	Pending        map[string]Pending
	NoticeSequence uint64
	NoticeKind     string
}

// Pending is one open question or approval of a Record.
type Pending struct {
	Kind     string
	Sequence uint64
}

// ErrDamaged reports a store file that is present but not a record map.
var ErrDamaged = errors.New("damaged process attention store")

// StorePath is the one durable store file under the state directory.
func StorePath(stateDir string) string {
	return filepath.Join(stateDir, "process-attention.json")
}

// Keys are the two places of a run's record, in reading order. The Pane's own
// key holds the run activated last: builds that know no other key still find it
// there, and they drop every key that is not a Registry Pane. A run displaced
// without proof that it ended keeps its record under the second key. Either
// key counts only when the record's whole Binding is the one asked for.
func Keys(binding processhost.Binding) [2]string {
	raw, _ := json.Marshal(binding)
	sum := sha256.Sum256(raw)
	return [2]string{binding.Pane, "run:" + hex.EncodeToString(sum[:16])}
}

// Find returns the record of exactly this run and its key.
func Find[R any](records map[string]R, binding processhost.Binding, of func(R) processhost.Binding) (string, R, bool) {
	for _, key := range Keys(binding) {
		if r, ok := records[key]; ok && of(r) == binding {
			return key, r, true
		}
	}
	var none R
	return "", none, false
}

// ReadStore reads the store file without creating, locking or repairing it. A
// missing file is an empty store; an undecodable one wraps ErrDamaged.
func ReadStore(stateDir string) (map[string]Record, error) {
	return ReadFile(StorePath(stateDir))
}

// ReadFile is ReadStore for an explicit store path.
func ReadFile(path string) (map[string]Record, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- explicit per-user state path, never provider input.
	if errors.Is(err, os.ErrNotExist) {
		return map[string]Record{}, nil
	}
	if err != nil {
		return nil, err
	}
	var records map[string]Record
	if err = json.Unmarshal(data, &records); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDamaged, err)
	}
	if records == nil {
		return nil, ErrDamaged
	}
	return records, nil
}

// Effective is the stored badge aggregated with every pending kind, in sorted
// request order.
func (r Record) Effective() string {
	badge := r.Badge
	ids := make([]string, 0, len(r.Pending))
	for id := range r.Pending {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		badge = aibadge.Aggregate(badge, r.Pending[id].Kind)
	}
	return badge
}
