package app

import (
	"flag"
	"fmt"
	"io"

	"github.com/crevissepartners/projmux/internal/cli"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	sdkcore "github.com/crevissepartners/projmux/pkg/projmux/core"
)

// runResumeDryRun reports the judgement an explicit resume of one process Agent
// would get. It reads the registry it was given, the claim sidecar and kernel
// identities, and writes nothing. A resume refusal is a successful answer.
func (c *agentCommand) runResumeDryRun(flags resourceQueryFlags, registry coremetadata.Registry, agent coremetadata.Agent, stdout io.Writer, deletedPane bool) error {
	mode, err := resolveLifecycleProjection("agent resume", flags.output)
	if err != nil {
		return err
	}
	if mode != cli.OutputModeDefault && mode != cli.OutputModeJSON {
		return usageError("agent resume: --dry-run supports only -o json")
	}
	if pane, ambiguous := processResumePane(registry, agent.Metadata.UID); pane == nil && !ambiguous && !deletedPane {
		return usageError("agent resume: --dry-run supports only process Agents")
	}
	opts := processAgentResumeOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: agent.Metadata.UID}, allowHostLost: true}
	preview, err := mutationruntime.PreviewProcessResume(registry, c.resumeCandidateRequest(opts), false)
	if err != nil {
		return MapMetadataError(err)
	}
	result := sdkcore.AgentResumePreview{
		AgentUID: preview.Agent, Resumable: preview.Resumable, Code: preview.Code, Reason: preview.Reason,
		Binding: sdkcore.ProcessBinding{
			HostInstanceID: preview.Binding.HostInstanceID, ProjectUID: preview.Binding.ProjectUID, WindowUID: preview.Binding.WindowUID,
			AgentUID: preview.Binding.AgentUID, PaneUID: preview.Binding.PaneUID, Generation: preview.Binding.Generation, OperationID: preview.Binding.OperationID,
		},
		ConversationID: preview.ConversationID, HostLost: preview.HostLost, PromptRequired: preview.PromptRequired,
	}
	if mode == cli.OutputModeJSON {
		return writeJSON(stdout, result)
	}
	verdict := "resumable=true"
	if !result.Resumable {
		verdict = fmt.Sprintf("resumable=false code=%s reason=%q", result.Code, result.Reason)
	}
	_, err = fmt.Fprintf(stdout, "agent resume: agent/%s uid=%s %s host-lost=%t prompt-required=%t generation=%s conversation=%s\ndry-run: nothing was changed\n",
		agent.Metadata.Name, result.AgentUID, verdict, result.HostLost, result.PromptRequired, result.Binding.Generation, result.ConversationID)
	return err
}

// resumeDryRunRequested reports whether argv is an `agent resume --dry-run`, so
// that nothing around the command writes on its behalf either. An argv that
// resume cannot parse runs nothing and is treated the same way.
func resumeDryRunRequested(args []string) bool {
	if len(args) < 2 || args[0] != "agent" || args[1] != "resume" {
		return false
	}
	dryRun, err := parseResumeDryRun(args[2:])
	return err != nil || dryRun
}

// parseResumeDryRun reads the arguments as runResume does and prints nothing.
func parseResumeDryRun(args []string) (bool, error) {
	fs := flag.NewFlagSet("agent resume", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	flags := resourceQueryFlags{kind: coremetadata.KindAgent}
	flags.register(fs)
	flags.registerOutput(fs)
	registered := registerResumeFlags(fs)
	head, _ := splitResumePrompt(fs, args)
	if _, err := parseWithPositionals(fs, head); err != nil {
		return false, usageRefusal(io.Discard, "agent resume", err.Error())
	}
	return *registered.dryRun, nil
}
