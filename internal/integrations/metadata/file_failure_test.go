package metadata

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

// A write that fails because the initialized marker cannot be read is still a
// failed read; any other failed write carries the state directory.
func TestWriteFailureKeepsTheMarkOfAFailedRead(t *testing.T) {
	keep := func(*coremetadata.Registry) error { return nil }
	for name, wantRead := range map[string]bool{"marker": true, "write": false} {
		t.Run(name, func(t *testing.T) {
			state := t.TempDir()
			store := NewStore(PathFor(state))
			store.hooks.afterTempWrite = func() error {
				if !wantRead {
					return &os.PathError{Op: "write", Path: store.path, Err: os.ErrPermission}
				}
				// A link to itself cannot be followed, whoever runs the test.
				return os.Symlink(filepath.Base(store.markerPath), store.markerPath)
			}
			_, err := store.Update(keep)
			var read *ReadError
			var file *localstate.FileError
			if err == nil || errors.As(err, &read) != wantRead || errors.As(err, &file) == wantRead {
				t.Fatalf("failure = %v (read %t, file %t)", err, read != nil, file != nil)
			}
			if file != nil && file.Dir != state {
				t.Fatalf("dir = %q", file.Dir)
			}
		})
	}
}
