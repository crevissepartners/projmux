package runtime

import m "github.com/crevissepartners/projmux/internal/core/metadata"

// ProcessResumePreparation carries evidence only, never a claim credential. A
// relaunch that asked to prepare returns it for the frozen plan it left.
type ProcessResumePreparation struct {
	AgentUID, PaneUID, Conversation, LaunchDigest string
	Binding                                       m.ProcessBinding
	HostLost                                      bool
}
