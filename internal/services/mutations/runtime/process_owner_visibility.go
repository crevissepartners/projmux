package runtime

import (
	"errors"
	"strings"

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
// the owner is recorded as visible.
func processAbsenceProvable(registryPath string, activation coremetadata.ProcessActivation) bool {
	var owner visibleProcessOwner
	found, err := ReadDeferredState(visibleProcessOwnerPath(registryPath, activation.Binding.AgentUID), &owner)
	return err == nil && found && owner.Version == 1 && owner.Activation == activation
}

// visibleProcessOwnerIs reports whether process was the visible owner of the
// Agent's last provider, as an owner that went to sleep after it was.
func visibleProcessOwnerIs(registryPath, uid string, process coremetadata.ProcessIdentity) bool {
	var owner visibleProcessOwner
	found, err := ReadDeferredState(visibleProcessOwnerPath(registryPath, uid), &owner)
	return err == nil && found && owner.Version == 1 && owner.Activation.Binding.AgentUID == uid && owner.Activation.HostProcess == process
}

// processActivationGone is stricter than ProcessActivationAbsent, which takes
// any other identity under a recorded PID as proof. Here a live PID counts as
// reused only when its start time differs.
func processActivationGone(activation coremetadata.ProcessActivation, read ProcessIdentityReader) bool {
	return ProcessActivationAbsent(activation, read) && processGone(activation.HostProcess, read) && processGone(activation.Child, read)
}

func processGone(recorded coremetadata.ProcessIdentity, read ProcessIdentityReader) bool {
	current, _, err := read(recorded.PID)
	if err != nil {
		return errors.Is(err, localipc.ErrProcessAbsent)
	}
	return current.Valid() && startWithoutBoot(current) != startWithoutBoot(recorded)
}

// startWithoutBoot leaves the boot ID out of a Linux identity's start. A sandbox
// can show its processes a boot ID of its own, so one live process may be
// recorded under one boot and read under another.
func startWithoutBoot(identity coremetadata.ProcessIdentity) string {
	if rest, ok := strings.CutPrefix(identity.Start, "linux:"); ok {
		if _, ticks, found := strings.Cut(rest, ":"); found {
			return ticks
		}
	}
	return identity.Start
}
