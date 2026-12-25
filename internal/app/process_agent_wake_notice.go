package app

import (
	"path/filepath"

	"github.com/crevissepartners/projmux/internal/core/notify"
)

// pushWakeFailureNotice tells a person that a held message could not wake the
// waiting Agent. The sender may be the Agent itself, which is asleep and reads
// no receipt. The notice is additive: a queue failure changes neither the
// message's end state nor the resume error. It carries no message text.
//
// The claim's generation is retired, so no live attention row backs the notice:
// it lists as inactive until a person acknowledges it.
func (claim *deferredProcessClaim) pushWakeFailureNotice() {
	binding := processSchemaBinding(claim.record.Binding)
	notice := processAttentionInput(processAttentionRecord{Binding: binding, Provider: claim.record.Provider}, 0, "error")
	notice.ID += ":wake"
	stateDir := filepath.Dir(filepath.Dir(claim.command.messagePaths.registryPath))
	_, _, _ = notify.NewStore(filepath.Join(stateDir, notify.NotifyFileName)).Push(notice)
}
