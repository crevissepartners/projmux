package app

import (
	"fmt"
	"slices"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// resolveNewAgentHost is called only by public CLI new-Agent adapters. Internal
// picker topology and SDK creation retain their explicitly tmux contracts.
func (c *createCommand) resolveNewAgentHost(spelling string, flags *resourceCreateFlags) error {
	if flags.hostSet {
		if flags.host != "tmux" && flags.host != "process" {
			return usageError(fmt.Sprintf("%s --host %q requires tmux or process", spelling, flags.host))
		}
	} else {
		flags.host = string(config.AgentHostTmux)
		paths, err := savedSettingsPaths(c.homeDir, c.lookupEnv)
		if err != nil && !isMissingHome(err) {
			return err
		}
		if err == nil {
			host, err := config.LoadAgentDefaultHostFile(paths.AgentDefaultHostFile())
			if err != nil {
				return err
			}
			flags.host = string(host)
		}
		if c.calledByProcessAgent() {
			flags.host = string(config.AgentHostProcess)
		}
		if flags.host == "process" && !flags.detachSet {
			flags.detach = true
		}
	}
	if flags.detach && flags.host != "process" {
		return usageError(spelling + ": --detach requires --host process; nothing was created")
	}
	return nil
}

// calledByProcessAgent reports an observed process Agent caller, whose Agents
// are headless too. Only the observed process chain counts: a `--creator`
// declaration and an operator client are not evidence of a host, and a tmux
// Agent or a person follows the saved default.
func (c *createCommand) calledByProcessAgent() bool {
	if c.operatorCreatorClient != "" || c.processAncestors == nil || c.store == nil || c.store.load == nil {
		return false
	}
	registry, err := c.store.load()
	// With no live process activation no caller can be a process Agent, and the
	// process ancestry is not read: a pane-chain create stays as it was.
	return err == nil && slices.ContainsFunc(registry.Panes, func(pane coremetadata.Pane) bool {
		return pane.Status.Activation.Process != nil
	}) && c.observeProcessCreator(&registry).recorded()
}
