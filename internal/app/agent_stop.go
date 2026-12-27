package app

import (
	"context"
	"flag"
	"fmt"
	"io"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// Stop targets one existing process generation. Only its owner writes Wait;
// this command observes that evidence and never marks a failed stop Offline.
func (c *agentCommand) runStop(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("agent stop", flag.ContinueOnError)
	fs.SetOutput(stderr)
	setRouteUsage(fs)
	flags := resourceQueryFlags{kind: coremetadata.KindAgent}
	flags.register(fs)
	reason := registerReasonFlag(fs)
	refs, err := parseWithPositionals(fs, args)
	if err != nil {
		return flagParseError(err)
	}
	if len(refs) != 1 {
		return usageError("agent stop requires exactly one Agent reference")
	}
	flags.addPositionalRef(refs[0])
	reg, err := c.loadRegistry()
	if err != nil {
		return MapMetadataError(err)
	}
	// VerbReview supplies only the shared exact-one cardinality cell here.
	// The required positional reference above prevents selectorless inference;
	// scope resolution and process Stop authority remain independent of its name.
	resolution, err := flags.resolve(selector.VerbReview, false, reg)
	if err != nil {
		return MapMetadataError(err)
	}
	agent, found := reg.Agent(resolution.Matches[0].UID)
	if !found {
		return processhost.ErrStale
	}
	pane, ambiguous := processResumePane(reg, agent.Metadata.UID)
	if pane == nil || ambiguous || pane.Status.ProcessSession == nil {
		return usageError("agent stop requires one exact process Agent; tmux Agents are unsupported")
	}
	// Recorded before the Stop deadline starts: judging the caller must not
	// spend the time the Stop has.
	life := c.agentLifecycleOf(intmetadata.AgentLifecycleStop, *reason, reg, agent.Clone(), stderr)
	life.request()
	unrecorded, err := c.stopExactProcessAgent(context.Background(), reg, agent.Clone(), pane.Clone())
	life.finish(err)
	if err != nil {
		return err
	}
	if unrecorded != nil {
		fmt.Fprintf(stderr, "agent uid:%s is stopped, but the explicit stop mark was not recorded: %v\n", agent.Metadata.UID, unrecorded)
	}
	_, err = fmt.Fprintf(stdout, "stopped agent uid:%s pane uid:%s\n", agent.Metadata.UID, pane.Metadata.UID)
	return err
}

// stopExactProcessAgent stops one exact generation. unrecorded is why a Stop
// that succeeded could not record that it was asked for.
func (c *agentCommand) stopExactProcessAgent(ctx context.Context, reg coremetadata.Registry, agent coremetadata.Agent, pane coremetadata.Pane) (unrecorded, err error) {
	stopper := mutationruntime.ProcessAgentStopper{RegistryPath: c.messagePaths.registryPath, Load: c.loadRegistry, ReadIdentity: mutationruntime.ProcessIdentityReader(c.readProcessIdentity())}
	err = stopper.StopExplicit(ctx, reg, agent, pane)
	return stopper.StopRequestUnrecorded, err
}
