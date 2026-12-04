package cli

import (
	"os/exec"

	"github.com/crevissepartners/projmux/internal/core/lifecycle"
)

// The failure verdict lives in internal/core/lifecycle, which the diagnostics
// journal also reads without linking this package; these keep its CLI names.
type (
	// FailureKind names the class a command error falls into.
	FailureKind = lifecycle.FailureKind
	// Failure is the one verdict on what a command error means to the process.
	Failure = lifecycle.Failure
)

const (
	FailureNone    = lifecycle.FailureNone
	FailureUsage   = lifecycle.FailureUsage
	FailureRuntime = lifecycle.FailureRuntime
	FailureExit    = lifecycle.FailureExit
)

// ClassifyFailure decides the verdict for err; see lifecycle.ClassifyFailure.
func ClassifyFailure(err error, usage bool) Failure {
	return lifecycle.ClassifyFailure(err, usage, isSubprocessExit)
}

func isSubprocessExit(err error) bool {
	_, ok := err.(*exec.ExitError)
	return ok
}

// FlagParseError is the usage error of a failed FlagSet.Parse when the FlagSet
// writes to the user's stderr. The flag package has already printed the reason
// there, followed by the route's catalog Usage (SetRouteUsage), so the error
// reports its reason as printed and the entrypoint does not print it again. A
// public route that refuses a flag without such a FlagSet prints the same
// reason and catalog Usage itself and returns this error too.
func FlagParseError(err error) error {
	return &flagParseError{cause: err}
}

type flagParseError struct{ cause error }

func (e *flagParseError) Error() string { return e.cause.Error() }

func (e *flagParseError) Unwrap() error { return e.cause }

// MetadataUsageError marks a flag parse failure as a usage error (exit 2)
// through the shared marker protocol of internal/core/metadata.
func (e *flagParseError) MetadataUsageError() bool { return true }

// FailureReported says stderr already has the reason.
func (e *flagParseError) FailureReported() bool { return true }

// FlagParseReported is the error of a failed FlagSet.Parse on a hidden
// `internal ...` route when the FlagSet writes to the user's stderr. Like
// FlagParseError it reports its reason as printed, so the entrypoint does not
// print it again, but it is not a usage error: a hidden route keeps its
// historical exit code 1, which generated tmux config, provider hooks and
// supervisors consume. A FlagSet with a discarded output returns the parse
// error unwrapped instead, so the entrypoint prints the reason.
func FlagParseReported(err error) error {
	return &flagParseReported{cause: err}
}

type flagParseReported struct{ cause error }

func (e *flagParseReported) Error() string { return e.cause.Error() }

func (e *flagParseReported) Unwrap() error { return e.cause }

// FailureReported says stderr already has the reason.
func (e *flagParseReported) FailureReported() bool { return true }
