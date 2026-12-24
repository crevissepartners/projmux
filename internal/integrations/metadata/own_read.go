package metadata

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// OwnRecordUIDs names the four records one process judges itself by.
type OwnRecordUIDs struct {
	Project, Window, Pane, Agent string
}

// OwnRecordsRead reads the Registry for a caller that judges only its own four
// records, over and over. The file is read on every call. It is decoded again
// only when the raw bytes of apiVersion, schemaVersion, or an element that
// carries one of those UIDs differ from the last decode. An element carries a
// UID wherever it names it, so a change to another record that names one of
// them, such as a record that creator wrote, is decoded again too. Any other
// change costs no decode.
//
// Its answer holds those four records and nothing else: another record reads as
// absent, so a use it was not made for refuses instead of judging an old copy.
// When the bytes alone cannot settle the answer it holds the whole Registry
// instead. Damage confined to a record that names none of the four UIDs and
// leaves the file valid JSON is not seen until the own records change.
type OwnRecordsRead struct {
	store *Store
	own   OwnRecordUIDs

	mu       sync.Mutex
	kept     bool
	sum      [sha256.Size]byte
	registry coremetadata.Registry
}

// OwnRecords returns one such reader, which keeps its own last decode.
func (s *Store) OwnRecords(own OwnRecordUIDs) *OwnRecordsRead {
	return &OwnRecordsRead{store: s, own: own}
}

// Load answers with the own records as the file holds them now. Whenever the
// file's bytes alone cannot settle that, it keeps nothing and answers as
// LoadDegradedReadOnlyReused does, with the whole Registry.
func (r *OwnRecordsRead) Load() (coremetadata.Registry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	data, err := os.ReadFile(r.store.path)
	if err != nil {
		return r.undecided()
	}
	sum, hashed, ok := digestOwnRecords(data, r.own)
	if !ok {
		return r.undecided()
	}
	if r.kept && sum == r.sum {
		return r.registry.Clone(), nil
	}
	// The bytes the digest was taken from are the ones decoded.
	registry, version, _, report, err := r.store.decodeContent(data)
	if err != nil || requiresDurableMigration(version, report) {
		return r.undecided()
	}
	own, ok := ownRecordsOnly(registry, r.own, hashed)
	if !ok {
		return r.undecided()
	}
	r.kept, r.sum, r.registry = true, sum, own
	return own.Clone(), nil
}

func (r *OwnRecordsRead) undecided() (coremetadata.Registry, error) {
	r.kept, r.registry = false, coremetadata.Registry{}
	return r.store.LoadDegradedReadOnlyReused()
}

// OwnRecordsGuard tells a caller that judges the whole Registry whether its own
// four records are still those of bytes it has accepted, so that it may put the
// next whole judgment off. It never answers with records and never decodes.
type OwnRecordsGuard struct {
	store *Store
	own   OwnRecordUIDs

	mu   sync.Mutex
	kept bool
	sum  [sha256.Size]byte
}

// OwnRecordsGuard returns one such guard, which keeps its own accepted digest.
func (s *Store) OwnRecordsGuard(own OwnRecordUIDs) *OwnRecordsGuard {
	return &OwnRecordsGuard{store: s, own: own}
}

// Unchanged reports whether apiVersion, schemaVersion, and every element that
// carries an own UID are the bytes last kept. It is false whenever nothing is
// kept or the bytes alone cannot settle it.
func (g *OwnRecordsGuard) Unchanged() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.kept {
		return false
	}
	data, err := os.ReadFile(g.store.path)
	if err != nil {
		return false
	}
	sum, _, ok := digestOwnRecords(data, g.own)
	return ok && sum == g.sum
}

// Forget drops what is kept, as a refusal from elsewhere requires.
func (g *OwnRecordsGuard) Forget() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.kept = false
}

// CheckWhole runs check, the caller's judgment of the whole Registry, and
// reports its answer. check must read through LoadReadOnlyReused. The bytes
// read before check are decoded and validated first, and the own records of
// them are kept only when check passed and no reuse read in this process, its
// own or another caller's, met other bytes meanwhile: check then judged those
// very bytes. A refusal keeps nothing.
func (g *OwnRecordsGuard) CheckWhole(check func() bool) bool {
	g.Forget()
	data, err := os.ReadFile(g.store.path)
	if err != nil {
		return check()
	}
	// check finds this decode, so priming it costs no second one. A failure
	// leaves nothing to keep.
	_, _ = g.store.LoadReadOnlyReused()
	before, primed := g.decoded(data)
	if !check() {
		return false
	}
	if after, still := g.decoded(data); primed && still && before == after {
		g.keep(data)
	}
	return true
}

// decoded reports whether the reuse decode is of data and passed Validate, and
// the count of changes it has seen.
func (g *OwnRecordsGuard) decoded(data []byte) (uint64, bool) {
	entry, unlock, ok := g.validated(data)
	if !ok {
		return 0, false
	}
	defer unlock()
	return entry.changes, true
}

// validated returns the locked reuse entry when its decode is of data and
// passed Validate.
func (g *OwnRecordsGuard) validated(data []byte) (*reusedRead, func(), bool) {
	loaded, found := reusedReads.Load(g.store.path)
	if !found {
		return nil, nil, false
	}
	entry := loaded.(*reusedRead)
	entry.mu.Lock()
	if !entry.kept || !entry.validated || entry.sum != sha256.Sum256(data) {
		entry.mu.Unlock()
		return nil, nil, false
	}
	return entry, entry.mu.Unlock, true
}

// keep records the digest of data's own records when the decode of data holds
// all four among the hashed elements.
func (g *OwnRecordsGuard) keep(data []byte) {
	sum, hashed, ok := digestOwnRecords(data, g.own)
	if !ok {
		return
	}
	entry, unlock, found := g.validated(data)
	if !found {
		return
	}
	_, ok = ownRecordsOnly(entry.registry, g.own, hashed)
	unlock()
	if !ok {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.kept, g.sum = true, sum
}

// The record lists an own digest covers, in the order of ownRecordLists.
const (
	ownProjects = iota
	ownWindows
	ownPanes
	ownAgents
	ownRecordListCount
)

var ownRecordLists = [ownRecordListCount]string{"projects", "windows", "panes", "agents"}

// registryTopLevelKeys are the keys a decode reads from the document. It folds
// case, so another spelling of one of them would name the same field.
var registryTopLevelKeys = []string{"apiVersion", "schemaVersion", "updatedAt", "projects", "controlSessions",
	"windows", "panes", "agents", "nameReservations"}

// ownHashed lists, for each record list, the positions of the elements whose
// bytes went into the digest.
type ownHashed [ownRecordListCount][]int

// digestOwnRecords hashes apiVersion, schemaVersion, and every element of the
// four record lists that carries the list's own UID, without decoding the
// document. ok is false whenever the walk cannot be sure what a decode would
// read: invalid JSON, a repeated or differently spelled top-level key, a key it
// does not unescape or fold, or a list with no element carrying its UID.
func digestOwnRecords(data []byte, own OwnRecordUIDs) (sum [sha256.Size]byte, hashed ownHashed, ok bool) {
	// The walk below assumes valid JSON and does not check it.
	if !json.Valid(data) {
		return sum, hashed, false
	}
	var wanted [ownRecordListCount][]byte
	for list, uid := range [ownRecordListCount]string{own.Project, own.Window, own.Pane, own.Agent} {
		if uid == "" {
			return sum, hashed, false
		}
		wanted[list] = []byte(`"` + uid + `"`)
	}
	i := skipJSONSpace(data, 0)
	if data[i] != '{' {
		return sum, hashed, false
	}
	hash := sha256.New()
	// Each part carries its length, so bytes cannot move from one to the next.
	add := func(key string, value []byte) {
		var size [8]byte
		binary.LittleEndian.PutUint64(size[:], uint64(len(value)))
		hash.Write([]byte(key))
		hash.Write(size[:])
		hash.Write(value)
	}
	var seen []string
	for i = skipJSONSpace(data, i+1); data[i] != '}'; {
		end, good := skipJSONString(data, i)
		if !good {
			return sum, hashed, false
		}
		key, good := topLevelKey(data[i+1 : end-1])
		if !good || slices.ContainsFunc(seen, func(other string) bool { return strings.EqualFold(other, key) }) {
			return sum, hashed, false
		}
		seen = append(seen, key)
		// Skip the colon.
		i = skipJSONSpace(data, skipJSONSpace(data, end)+1)
		next, good := skipJSONValue(data, i)
		if !good {
			return sum, hashed, false
		}
		switch list := slices.Index(ownRecordLists[:], key); {
		case list >= 0:
			if data[i] != '[' {
				return sum, hashed, false
			}
			position := 0
			for j := skipJSONSpace(data, i+1); data[j] != ']'; position++ {
				after, good := skipJSONValue(data, j)
				if !good {
					return sum, hashed, false
				}
				if element := data[j:after]; bytes.Contains(element, wanted[list]) {
					add(key, element)
					hashed[list] = append(hashed[list], position)
				}
				if j = skipJSONSpace(data, after); data[j] == ',' {
					j = skipJSONSpace(data, j+1)
				}
			}
		case key == "apiVersion" || key == "schemaVersion":
			add(key, data[i:next])
		}
		if i = skipJSONSpace(data, next); data[i] == ',' {
			i = skipJSONSpace(data, i+1)
		}
	}
	for _, positions := range hashed {
		if len(positions) == 0 {
			return sum, hashed, false
		}
	}
	hash.Sum(sum[:0])
	return sum, hashed, true
}

// topLevelKey accepts a raw key that a decode reads exactly as written: no
// escape, ASCII only, and not another spelling of a known key.
func topLevelKey(raw []byte) (string, bool) {
	for _, c := range raw {
		if c == '\\' || c >= 0x80 {
			return "", false
		}
	}
	key := string(raw)
	for _, known := range registryTopLevelKeys {
		if key != known && strings.EqualFold(key, known) {
			return "", false
		}
	}
	return key, true
}

// ownRecordsOnly keeps the records carrying the own UIDs. ok is false when one
// of them was not among the hashed elements: its UID is then written in a way
// the byte search does not see, so a later change to it could go unnoticed. It
// is false too when a list holds no record of its own UID, which another
// record's mention of the UID would otherwise hide from the byte search.
func ownRecordsOnly(registry coremetadata.Registry, own OwnRecordUIDs, hashed ownHashed) (coremetadata.Registry, bool) {
	ok := true
	out := coremetadata.Registry{APIVersion: registry.APIVersion, SchemaVersion: registry.SchemaVersion, UpdatedAt: registry.UpdatedAt}
	keep := func(list, position int, uid, wanted string) bool {
		if uid != wanted {
			return false
		}
		ok = ok && slices.Contains(hashed[list], position)
		return true
	}
	for i, project := range registry.Projects {
		if keep(ownProjects, i, project.Metadata.UID, own.Project) {
			out.Projects = append(out.Projects, project)
		}
	}
	for i, window := range registry.Windows {
		if keep(ownWindows, i, window.Metadata.UID, own.Window) {
			out.Windows = append(out.Windows, window)
		}
	}
	for i, pane := range registry.Panes {
		if keep(ownPanes, i, pane.Metadata.UID, own.Pane) {
			out.Panes = append(out.Panes, pane)
		}
	}
	for i, agent := range registry.Agents {
		if keep(ownAgents, i, agent.Metadata.UID, own.Agent) {
			out.Agents = append(out.Agents, agent)
		}
	}
	ok = ok && len(out.Projects) > 0 && len(out.Windows) > 0 && len(out.Panes) > 0 && len(out.Agents) > 0
	return out, ok
}
