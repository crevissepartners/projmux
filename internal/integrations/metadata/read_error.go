package metadata

// ReadError marks a failure to read a usable Registry from its file, as opposed
// to a failure to lock or write it. Its text is the cause's own and can name
// absolute paths of the state directory; a caller that must not show them finds
// the failure by this type.
type ReadError struct{ Cause error }

func (e *ReadError) Error() string { return e.Cause.Error() }
func (e *ReadError) Unwrap() error { return e.Cause }

func readFailure(err error) error {
	if err == nil {
		return nil
	}
	return &ReadError{Cause: err}
}
