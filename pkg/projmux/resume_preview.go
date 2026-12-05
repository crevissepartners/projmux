package projmux

import (
	"context"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// previewProcessResume answers ResumeAgentRequest.DryRun with the judgement
// `agent resume --dry-run` uses. It writes nothing and starts no process, so it
// needs no ProjmuxExecutable.
func (c *Client) previewProcessResume(ctx context.Context, req core.ResumeAgentRequest, uid string, reg m.Registry) (core.ResumeAgentResult, error) {
	var result core.ResumeAgentResult
	if err := validResumeHostLost(req.HostLost); err != nil {
		return result, err
	}
	if req.Model != "" || req.Effort != "" || req.DialogueReplyOnly || req.SocketPath != "" || req.WaitForPeer || req.Prompt != "" {
		return result, &Refusal{Code: CodeResumeRequestInvalid, message: "ResumeAgentRequest.DryRun accepts only Ref, Project, Window, Detach, Binding and HostLost"}
	}
	preview, err := mutationruntime.PreviewProcessResume(reg, mutationruntime.ProcessResumeCandidateRequest{
		Agent:         selector.Ref{Kind: m.KindAgent, UID: uid},
		AllowHostLost: req.HostLost != core.ResumeHostLostRefuse,
		RegistryPath:  c.preparedRoot(),
	}, req.HostLost == core.ResumeHostLostRequire)
	if err != nil {
		return result, resumeRefusal(err)
	}
	var public core.AgentResumePreview
	if err := publicResumePreview(preview, &public); err != nil {
		return result, err
	}
	if req.Binding != (core.ProcessBinding{}) && req.Binding != public.Binding {
		return result, &Refusal{Code: CodeResumePlanInvalid, AgentUID: uid, message: "process resume binding changed", cause: processhost.ErrStale}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	result.Preview = &public
	return result, nil
}

func validResumeHostLost(policy core.ResumeHostLostPolicy) error {
	switch policy {
	case "", core.ResumeHostLostRefuse, core.ResumeHostLostRequire:
		return nil
	}
	return &Refusal{Code: CodeResumeRequestInvalid, message: "ResumeAgentRequest.HostLost must be empty, require or refuse"}
}

// resumeTarget resolves the one Agent a resume names on reg and reports whether
// it holds a process Pane.
func resumeTarget(reg m.Registry, query selector.Query) (*m.Agent, bool, error) {
	resolution, err := resources.Resolve(reg, m.RuntimeObservation{}, nil, m.KindAgent, query)
	if err != nil {
		return nil, false, resourceRefusal(err)
	}
	if err := resources.Enforce(selector.Target{Verb: selector.VerbResume, Kind: m.KindAgent}, query, resolution); err != nil {
		return nil, false, resourceRefusal(err)
	}
	agent, _ := reg.Agent(resolution.Matches[0].UID)
	for _, pane := range reg.PanesOf(agent.Metadata.UID) {
		if pane.Spec.Runtime.EffectiveKind() == m.RuntimeProcess {
			return agent, true, nil
		}
	}
	return agent, false, nil
}

func resumeDryRunNeedsProcess(agentUID string) error {
	return &Refusal{Code: CodeResumeRequestInvalid, AgentUID: agentUID, message: "ResumeAgentRequest.DryRun requires a process Agent"}
}

func publicResumePreview(preview mutationruntime.ProcessResumePreview, public *core.AgentResumePreview) error {
	*public = core.AgentResumePreview{AgentUID: preview.Agent, Resumable: preview.Resumable, Code: preview.Code, Reason: preview.Reason, ConversationID: preview.ConversationID, HostLost: preview.HostLost, PromptRequired: preview.PromptRequired}
	return unregisterCopy(preview.Binding, &public.Binding)
}
