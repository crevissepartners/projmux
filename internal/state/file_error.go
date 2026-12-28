package state

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// FileError marks a failure to lock, read or write a private file below Dir, a
// state directory. Its text is the cause's own and can name absolute paths; a
// caller that must not show them sends WithoutDir instead.
type FileError struct {
	Dir   string
	Cause error
}

func (e *FileError) Error() string { return e.Cause.Error() }
func (e *FileError) Unwrap() error { return e.Cause }

// MarkFileError marks err with dir when a system call behind it named a path,
// or when it is a lock wait that ran out, whose text names the lock.
// Any other failure, and nil, is returned as it is.
func MarkFileError(dir string, err error) error {
	if len(failedPaths(err)) == 0 && !errors.Is(err, ErrLockTimeout) {
		return err
	}
	return &FileError{Dir: dir, Cause: err}
}

// WithoutDir is the text with every path below Dir named from Dir, so the
// reason stays. A missing directory above Dir can fail too; its path is reduced
// to its last name.
func (e *FileError) WithoutDir() string {
	text := e.Cause.Error()
	if dir := filepath.Clean(e.Dir); filepath.IsAbs(dir) && dir != "/" {
		text = strings.ReplaceAll(text, dir+"/", "")
	}
	for _, path := range failedPaths(e.Cause) {
		if base := filepath.Base(path); filepath.IsAbs(path) && base != "/" {
			text = strings.ReplaceAll(text, path, base)
		}
	}
	return text
}

// failedPaths lists the paths that the system calls behind err named.
func failedPaths(err error) []string {
	var paths []string
	switch cause := err.(type) {
	case *fs.PathError:
		paths = append(paths, cause.Path)
	case *os.LinkError:
		paths = append(paths, cause.Old, cause.New)
	}
	switch wrapped := err.(type) {
	case interface{ Unwrap() error }:
		if cause := wrapped.Unwrap(); cause != nil {
			paths = append(paths, failedPaths(cause)...)
		}
	case interface{ Unwrap() []error }:
		for _, cause := range wrapped.Unwrap() {
			paths = append(paths, failedPaths(cause)...)
		}
	}
	return paths
}
