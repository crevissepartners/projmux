package state

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"testing"
)

func TestFileErrorNamesPathsFromItsDir(t *testing.T) {
	denied := func(op, path string) error { return &fs.PathError{Op: op, Path: path, Err: fs.ErrPermission} }
	for _, tc := range []struct {
		name  string
		cause error
		want  string
	}{
		{"file", fmt.Errorf("lock /s/projmux/a/b.lock: %w", denied("open", "/s/projmux/a/b.lock")), "lock a/b.lock: open a/b.lock: permission denied"},
		{"link", &os.LinkError{Op: "rename", Old: "/s/projmux/a/.t", New: "/s/projmux/a/b", Err: fs.ErrExist}, "rename a/.t a/b: file already exists"},
		{"joined", errors.Join(denied("read", "/s/projmux/a/b"), denied("close", "/s/projmux/a/b")), "read a/b: permission denied\nclose a/b: permission denied"},
		{"the directory itself", denied("mkdir", "/s/projmux"), "mkdir projmux: permission denied"},
		{"a directory above", denied("mkdir", "/s"), "mkdir s: permission denied"},
		{"no path", errors.New("no space left on device"), "no space left on device"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := &FileError{Dir: "/s/projmux", Cause: tc.cause}
			if got := err.WithoutDir(); got != tc.want {
				t.Fatalf("WithoutDir = %q, want %q", got, tc.want)
			}
			if err.Error() != tc.cause.Error() || !errors.Is(err, tc.cause) {
				t.Fatalf("the mark changed the failure: %v", err)
			}
		})
	}
}
