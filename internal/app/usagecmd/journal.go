package usagecmd

import (
	"os"
	"time"

	"github.com/crevissepartners/projmux/internal/core/usage"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	usageService "github.com/crevissepartners/projmux/internal/services/usage"
	"github.com/crevissepartners/projmux/internal/version"
)

// recordCollectDiagnostics journals a Manager collect result through the
// writer shared with the public SDK (internal/services/usage).
func (c *Command) recordCollectDiagnostics(collectErr error, snapshots []usage.Snapshot, started time.Time) {
	if c == nil {
		return
	}
	usageService.RecordCollectDiagnostics(c.usageJournal, collectErr, snapshots, started)
}

// usageJournal resolves the recorder once per Command. Resolution is lazy so
// a healthy run never touches the journal path at all.
func (c *Command) usageJournal() *diagnostics.UsageRecorder {
	if c.journal != nil {
		return c.journal
	}
	if c.journalFn != nil {
		c.journal = c.journalFn()
	} else {
		c.journal = c.defaultUsageJournal()
	}
	return c.journal
}

// defaultUsageJournal binds the shared private operations log. It returns nil
// when the journal path cannot be resolved, which degrades to "no journal
// rows" rather than failing the usage command.
func (c *Command) defaultUsageJournal() *diagnostics.UsageRecorder {
	path, err := diagnostics.DefaultPath(c.lookupEnv, os.UserHomeDir)
	if err != nil {
		return nil
	}
	return diagnostics.NewUsageRecorder(
		diagnostics.NewStore(path), diagnostics.NewRunID(), version.String(), diagnostics.MuxBackend())
}
