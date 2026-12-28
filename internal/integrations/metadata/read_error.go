package metadata

import (
	"errors"
	"path/filepath"

	localstate "github.com/crevissepartners/projmux/internal/state"
)

// ReadError marks a failure to read a usable Registry from its file, as opposed
// to a failure to lock or write it. Its text is the cause's own and can name
// absolute paths of the state directory; a caller that must not show them finds
// the failure by this type.
type ReadError struct{ Cause error }

func (e *ReadError) Error() string { return e.Cause.Error() }
func (e *ReadError) Unwrap() error { return e.Cause }

// fileFailure marks a failure to lock or write the Registry with the state
// directory that its text can name. A failed read met on the way keeps its own
// mark.
func (s *Store) fileFailure(err error) error {
	var read *ReadError
	if err == nil || errors.As(err, &read) {
		return err
	}
	return &localstate.FileError{Dir: filepath.Dir(filepath.Dir(s.path)), Cause: err}
}

func readFailure(err error) error {
	if err == nil {
		return nil
	}
	return &ReadError{Cause: err}
}
