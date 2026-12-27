package app

import (
	"path/filepath"

	"github.com/crevissepartners/projmux/internal/core/notify"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// pushWakeFailureNotice tells a person that a held message could not wake the
// waiting Agent. The sender may be the Agent itself, which is asleep and reads
// no receipt. The notice is additive: a queue failure changes neither the
// message's end state nor the resume error. It carries no message text.
//
// The claim's generation is retired, so no live attention row backs the notice:
// it lists as inactive until a person acknowledges it.
func (claim *deferredProcessClaim) pushWakeFailureNotice() {
	pushProcessSleepNotice(claim.command.messagePaths.registryPath, processSchemaBinding(claim.record.Binding), claim.record.Provider, ":wake")
}

// pushProcessSleepNotice tells a person that an Agent which was asleep, or
// going to sleep, could not be woken or is now offline without a claimant.
func pushProcessSleepNotice(registryPath string, binding processhost.Binding, provider, suffix string) {
	notice := processAttentionInput(processAttentionRecord{Binding: binding, Provider: provider}, 0, "error")
	notice.ID += suffix
	stateDir := filepath.Dir(filepath.Dir(registryPath))
	_, _, _ = notify.NewStore(filepath.Join(stateDir, notify.NotifyFileName)).Push(notice)
}
