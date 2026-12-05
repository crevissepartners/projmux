package usagecmd

import (
	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/core/usage"
	usageService "github.com/crevissepartners/projmux/internal/services/usage"
)

// HUDSnapshotsWithVisibility is HUDSnapshots under a visibility the caller
// supplies instead of the one saved in the TUI Settings files. visible is
// asked once per provider with window "" and once per window with the
// window's key, both as HUDProviderCapabilities names them. A provider
// answered off hides all of its windows, exactly as HUDSnapshots does.
//
// It reads no saved settings and leaves snaps unchanged.
func HUDSnapshotsWithVisibility(snaps []usage.Snapshot, visible func(provider aiprovider.ID, window string) bool) []usage.Snapshot {
	return usageService.HUDSnapshots(snaps, usageService.HUDPreferencesFrom(visible))
}
