package projmux

import (
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// ProcessWaitRetired reports whether the records of the handle show the exact
// Wait of the process Agent that target names: the Agent is offline, its Pane
// carries no activation and the recorded process binding of target, and the
// Pane and the Agent hold the same recorded termination for that binding. It is
// the Registry half of the check `projmux delete agent` makes after a stop (the
// delete also reads the kernel identity of the owner), answered from the handle
// alone: it reads no file and no kernel identity, signals nothing and grants no
// authority.
//
// target is the answer of PreflightStopAgentFromPrepared, read before the stop;
// only its AgentUID, PaneUID and Binding take part. Judge it against a handle
// prepared after the stop, because a handle older than the stop still shows the
// owner running. false means the Wait is not proven, not that the Agent is
// running: a nil or zero handle, an Agent or Pane the handle does not hold, a
// Pane that was replaced by another binding and a missing receipt all read
// false.
//
// The state root of the handle is not checked, as ResumeCandidateCode does not:
// the answer comes from the rows the handle holds, so rows copied from another
// root are judged as they are.
func (p *PreparedRegistrySnapshot) ProcessWaitRetired(target core.ProcessStopPreflight) bool {
	if !p.valid() {
		return false
	}
	return mutationruntime.ProcessWaitRetired(p.registry, mutationruntime.ProcessDeleteTarget{
		Agent: target.AgentUID, Pane: target.PaneUID, Binding: metadata.ProcessBinding(target.Binding),
	})
}

// ProcessIdentityValid reports whether identity can name one process by its
// kernel birth: the PID is positive and Start is a non-empty text of at most
// 160 bytes without a carriage return, a line feed or a NUL byte. OwnerUID does
// not take part. It is the rule the Registry applies to every process identity
// it stores, and it reads nothing.
func ProcessIdentityValid(identity core.ProcessIdentity) bool {
	return metadata.ProcessIdentity(identity).Valid()
}
