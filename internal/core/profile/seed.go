package profile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/crevissepartners/projmux/internal/state"
)

// SeedName is the profile SeedDefault creates. The name has no meaning of its
// own: nothing selects it for a create that names no profile.
const SeedName = "Default"

// seedContent is the seeded file. It sets nothing, so it applies to every
// provider and adds no permission; the comments are the example to edit.
const seedContent = `# A starter Agent profile. projmux created this file once, because there was
# no profile yet. It is yours to edit or delete; projmux does not write it again.
#
#   projmux create claude --profile Default
#   projmux create codex --profile Default
#
# Every key is optional. With none set, the Agent starts with its provider's
# own settings. Remove the "#" of a line to use it:
#
# provider = "claude"
# model = "opus"
# effort = "high"
`

// SeedDefault creates the SeedName profile when no profile file exists, and
// returns its path, or "" when it created nothing.
//
// It decides once. record is a state file that marks the decision made, also
// when profiles already existed, so a user who later deletes every profile
// does not get this one back. Any *.toml entry counts as a profile, a broken
// or oddly named one included, and an existing file is never written. After a
// failure there is no record, so the next call decides again.
func (s Store) SeedDefault(record string, now time.Time) (string, error) {
	if s.dir == "" {
		return "", s.unavailable
	}
	if _, err := os.Lstat(record); err == nil {
		return "", nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("read seed record: %w", err)
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("list profiles: %w", err)
	}
	empty := true
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), FileExt) {
			empty = false
			break
		}
	}
	created := ""
	if empty {
		// Apart from the file itself: a directory that cannot be made, such as
		// a dangling symlink, also reports "exists" and is a failure.
		if err := state.EnsurePrivateDir(s.dir); err != nil {
			return "", fmt.Errorf("create profile directory: %w", err)
		}
		switch err := createExclusive(s.dir, SeedName+FileExt, []byte(seedContent)); {
		case err == nil:
			created = filepath.Join(s.dir, SeedName+FileExt)
		case !errors.Is(err, fs.ErrExist):
			return "", fmt.Errorf("create profile %q: %w", SeedName, err)
		}
	}
	// Atomic, so a write that fails halfway leaves no record to skip on.
	if err := writeAtomic(record, []byte(now.UTC().Format(time.RFC3339)+"\n")); err != nil {
		return created, fmt.Errorf("write seed record: %w", err)
	}
	return created, nil
}

// createExclusive writes content to dir/name only when nothing is there, so a
// profile stored since the directory was read stays as it is. The directory
// must exist, and the open cannot leave it.
func createExclusive(dir, name string, content []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, state.PrivateFileMode)
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(name)
	}
	return err
}
