package projmux

import runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"

// RelaunchCurrentHost returns the host a plain relaunch of the Agent agentUID
// launches on, exactly as the CLI relaunch decides it: "process" when exactly
// one Pane the Agent owns is a process Pane, else "tmux" (no process Pane, or
// more than one). One case is decided on more than the held rows: for an Agent
// with no Pane row whose retirement evidence on disk restores its deleted
// headless Pane, the rule is applied to an in-memory copy carrying that row, as
// the relaunch restores it. It returns "" for a handle that was not prepared and for an
// agentUID with no Agent row; the internal rule does not check for the Agent
// row. There is no error, and neither the handle's rows nor the Registry is
// written.
func (p *PreparedRegistrySnapshot) RelaunchCurrentHost(agentUID string) string {
	if !p.valid() {
		return ""
	}
	if _, ok := p.registry.Agent(agentUID); !ok {
		return ""
	}
	registry, _ := runtime.ProjectDeletedProcessPane(p.registry, p.root, agentUID)
	return runtime.RelaunchCurrentHost(registry, agentUID)
}
