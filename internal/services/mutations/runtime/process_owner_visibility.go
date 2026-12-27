package runtime

import (
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
)

// visibleProcessOwner says that activation's PIDs were read in the outermost
// PID namespace, so any process there can tell whether they are gone. It is
// private evidence beside the Registry, one file per Agent, and each
// generation replaces the one before.
type visibleProcessOwner struct {
	Version    int
	Activation coremetadata.ProcessActivation
}

func visibleProcessOwnerPath(registryPath, uid string) string {
	return DeferredStatePath(registryPath, "visible-owners", uid)
}

// RecordVisibleProcessOwner is called by an owner about to record activation.
// An owner inside a nested PID namespace writes nothing.
func RecordVisibleProcessOwner(registryPath string, activation coremetadata.ProcessActivation) error {
	if !localipc.SeesAllProcesses() {
		return nil
	}
	return WriteDeferredState(visibleProcessOwnerPath(registryPath, activation.Binding.AgentUID), visibleProcessOwner{Version: 1, Activation: activation})
}

// processAbsenceProvable reports whether not finding activation's PIDs means
// that its processes are gone. The PIDs of an owner in a nested PID namespace
// name other processes, or none, outside it, so they prove something only when
// the owner is recorded as visible. Nothing survives a reboot either way.
func processAbsenceProvable(registryPath string, activation coremetadata.ProcessActivation) bool {
	if localipc.FromEarlierBoot(activation.HostProcess) && localipc.FromEarlierBoot(activation.Child) {
		return true
	}
	var owner visibleProcessOwner
	found, err := ReadDeferredState(visibleProcessOwnerPath(registryPath, activation.Binding.AgentUID), &owner)
	return err == nil && found && owner.Version == 1 && owner.Activation == activation
}
