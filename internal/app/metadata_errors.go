package app

import (
	"errors"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// MapMetadataError converts a resource metadata failure into the CLI error
// channel.
//
// Metadata operations classify their own failures: invalid operator input
// (explicit name collision, rebind root collision, invalid name, missing or
// non-absolute root) is a usage error and reaches exit code 2 through the
// existing UsageError path in cmd/projmux/main.go. Everything else (missing
// uid, inconsistent persisted registry, exhausted UID/name candidates) stays a
// runtime error and reaches exit code 1.
//
// The metadata layer cannot import internal/app, so this is the single seam
// where the core's typed errors meet the CLI exit-code contract. No public
// route is wired to it in this phase; the resource routes adopt it when they
// move.
func MapMetadataError(err error) error {
	if err == nil {
		return nil
	}
	if coremetadata.IsUsageError(err) {
		var read *intmetadata.ReadError
		if errors.As(err, &read) {
			// Only the mark of a failed Registry read and its text are kept: a
			// detached owner hides that text. The causes stay unclassified here.
			return usageErrorFor(err.Error(), &intmetadata.ReadError{Cause: errors.New(read.Error())})
		}
		return usageError(err.Error())
	}
	return err
}
