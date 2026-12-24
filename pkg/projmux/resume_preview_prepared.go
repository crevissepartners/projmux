package projmux

import (
	"context"
	"strings"

	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// ResumePreviewItem is the answer of PreviewResumeFromPrepared for one of the
// requested Refs: Preview, or Err when that Ref could not be judged.
type ResumePreviewItem struct {
	Ref     string
	Preview core.AgentResumePreview
	Err     error
}

// ResumeCandidateCode judges, from the records of the handle alone, whether the
// process Agent agentUID is a resume candidate. code "" says it is one;
// otherwise it is the resume refusal token the records give,
// process-resume-not-resumable or process-resume-refused. ok is false, with an
// empty code, only when there is nothing to judge: a handle that was not
// prepared, or a uid with no Agent row.
//
// It reads no file and no kernel identity and does not validate the Registry,
// so "" is not an admission: a live claim, a live owner or a damaged Registry
// can still refuse, and an Agent that lost its host reads as refused or not
// resumable here although a resume may recover it. PreviewResumeFromPrepared
// gives the answer of a resume.
func (p *PreparedRegistrySnapshot) ResumeCandidateCode(agentUID string) (code string, ok bool) {
	if !p.valid() {
		return "", false
	}
	if _, found := p.registry.Agent(agentUID); !found {
		return "", false
	}
	return mutationruntime.ProcessResumeCandidateToken(p.registry, agentUID), true
}

// PreviewResumeFromPrepared answers, for each Ref in order, what ResumeAgent
// with DryRun and the same HostLost answers, taking the Registry from the handle
// instead of reading it once per call. The deferred claim of each Agent and the
// kernel identity of a recorded owner are still read. It writes nothing and
// starts no process, and it needs no ProjmuxExecutable.
//
// Whatever one Ref cannot be judged for, such as a selector that matches no
// Agent or a tmux Agent, is that item's Err with the code DryRun gives it; the
// other items are unaffected. An error is returned, with no items, for an
// unknown HostLost value, a nil, zero or foreign-root handle, and a canceled
// context.
func (c *Client) PreviewResumeFromPrepared(ctx context.Context, prepared *PreparedRegistrySnapshot, req core.PreviewResumeRequest) ([]ResumePreviewItem, error) {
	if err := c.admitPreparedSessions(ctx, prepared); err != nil {
		return nil, err
	}
	if err := validResumeHostLost(req.HostLost); err != nil {
		return nil, err
	}
	items := make([]ResumePreviewItem, 0, len(req.Refs))
	for _, ref := range req.Refs {
		item := ResumePreviewItem{Ref: ref}
		item.Preview, item.Err = c.previewPreparedResume(ctx, prepared, ref, req.HostLost)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (c *Client) previewPreparedResume(ctx context.Context, prepared *PreparedRegistrySnapshot, ref string, hostLost core.ResumeHostLostPolicy) (core.AgentResumePreview, error) {
	if strings.TrimSpace(ref) == "" {
		return core.AgentResumePreview{}, &Refusal{Code: CodeSelectorInvalid, message: "PreviewResumeRequest.Refs entries must each name one Agent"}
	}
	query, err := mutationQuery(core.KindAgent, ref, "", "", "PreviewResumeRequest")
	if err != nil {
		return core.AgentResumePreview{}, resourceRefusal(err)
	}
	agent, process, err := resumeTarget(prepared.registry, query)
	if err != nil {
		return core.AgentResumePreview{}, err
	}
	reg := prepared.registry
	if !process {
		projected, state, err := c.deletedProcessPane(ctx, reg, agent.Metadata.UID, false)
		if err != nil {
			return core.AgentResumePreview{}, err
		}
		if state == mutationruntime.DeletedProcessPaneNone {
			return core.AgentResumePreview{}, resumeDryRunNeedsProcess(agent.Metadata.UID)
		}
		reg = projected
	}
	result, err := c.previewProcessResume(ctx, core.ResumeAgentRequest{Ref: ref, HostLost: hostLost, DryRun: true}, agent.Metadata.UID, reg)
	if err != nil {
		return core.AgentResumePreview{}, err
	}
	return *result.Preview, nil
}
