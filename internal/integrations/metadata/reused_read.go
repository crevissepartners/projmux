package metadata

import (
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// reusedReads holds one *reusedRead per Registry path: the last decode this
// process kept of that file.
var reusedReads sync.Map

// reusedRead is one kept decode. Only the hash of its bytes is retained, so a
// long-lived process holds the decoded Registry and not the file beside it.
// Its registry is never handed out, only copies of it.
type reusedRead struct {
	mu        sync.Mutex
	kept      bool
	sum       [sha256.Size]byte
	registry  coremetadata.Registry
	validated bool
	// changes counts every read that did not answer from the decode already
	// kept, so an equal count means every read in between saw the same bytes.
	changes uint64
}

// LoadReadOnlyReused answers as LoadReadOnly does, for a caller that reads an
// unchanged Registry over and over. The file is read on every call; it is
// decoded and validated again only when its bytes differ.
func (s *Store) LoadReadOnlyReused() (coremetadata.Registry, error) {
	return s.loadReused(true)
}

// LoadDegradedReadOnlyReused answers as LoadDegradedReadOnly does and reuses
// the decode as LoadReadOnlyReused does.
func (s *Store) LoadDegradedReadOnlyReused() (coremetadata.Registry, error) {
	return s.loadReused(false)
}

// loadReused keeps a result only when the file's content alone decided it: it
// has content, at the current schema, with nothing to repair. Every other
// answer, and every failure, comes from the plain read on each call.
func (s *Store) loadReused(validate bool) (coremetadata.Registry, error) {
	plain := s.LoadDegradedReadOnly
	if validate {
		plain = s.LoadReadOnly
	}
	if s == nil {
		return plain()
	}
	loaded, _ := reusedReads.LoadOrStore(s.path, &reusedRead{})
	entry := loaded.(*reusedRead)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	sum, err := FileDigest(s.path)
	if err != nil {
		entry.changes++
		return plain()
	}
	if !entry.kept || sum != entry.sum {
		entry.changes++
		entry.kept, entry.validated, entry.registry = false, false, coremetadata.Registry{}
		data, err := os.ReadFile(s.path)
		if err != nil || len(strings.TrimSpace(string(data))) == 0 {
			return plain()
		}
		registry, version, _, report, err := s.decodeContent(data)
		if err != nil || requiresDurableMigration(version, report) {
			return plain()
		}
		// The sum is of the decoded bytes: a write between the two reads
		// cannot file one content under another's hash.
		entry.kept, entry.sum, entry.registry = true, sha256.Sum256(data), registry
	}
	if validate && !entry.validated {
		if err := entry.registry.Validate(); err != nil {
			return coremetadata.Registry{}, readFailure(err)
		}
		entry.validated = true
	}
	return entry.registry.Clone(), nil
}

// FileDigest hashes a Registry file's bytes without decoding or holding them.
// The file is opened inside its own directory, so the read cannot leave it.
func FileDigest(path string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return sum, err
	}
	defer root.Close()
	file, err := root.Open(filepath.Base(path))
	if err != nil {
		return sum, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return sum, err
	}
	hash.Sum(sum[:0])
	return sum, nil
}
