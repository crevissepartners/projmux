package projmux

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// ResumeProcessError exposes recovery identity without parsing diagnostics.
type ResumeProcessError struct {
	Code    Code
	Owner   core.ProcessIdentity
	Binding core.ProcessBinding
	cause   error
}

func (e *ResumeProcessError) Error() string { return e.cause.Error() }
func (e *ResumeProcessError) Unwrap() error { return e.cause }

func (c *Client) resumeProcessAgent(ctx context.Context, req core.ResumeAgentRequest, agent m.Agent, reg m.Registry) (core.ResumeAgentResult, error) {
	var result core.ResumeAgentResult
	// Refuse a policy the owner process cannot honor before any effect: an unknown
	// value, or a host-lost requirement on a claim that waits for a peer, which
	// never admits a host-lost Agent.
	switch req.HostLost {
	case "", core.ResumeHostLostRefuse:
	case core.ResumeHostLostRequire:
		if req.WaitForPeer {
			return result, &Refusal{Code: CodeResumeRequestInvalid, message: "ResumeAgentRequest.HostLost require cannot be combined with WaitForPeer"}
		}
	default:
		return result, &Refusal{Code: CodeResumeRequestInvalid, message: "ResumeAgentRequest.HostLost must be empty, require or refuse"}
	}
	if !req.Detach || req.SocketPath != "" || (req.WaitForPeer && req.Prompt != "") {
		return result, &Refusal{Code: CodeResumeRequestInvalid, message: "ResumeAgentRequest process requires Detach and does not support SocketPath or a prompt with WaitForPeer"}
	}
	if !filepath.IsAbs(c.projmuxExecutable) {
		return result, &Refusal{Code: CodeExecutableInvalid, message: "Options.ProjmuxExecutable must name an absolute projmux executable"}
	}
	info, executableErr := os.Stat(c.projmuxExecutable)
	if executableErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return result, &Refusal{Code: CodeExecutableInvalid, message: "Options.ProjmuxExecutable must name an existing executable file", cause: executableErr}
	}
	pane, ambiguous := mutationruntime.ProcessAgentPane(reg, agent.Metadata.UID)
	if ambiguous || pane == nil || pane.Status.ProcessSession == nil || pane.Metadata.OwnerUID() != agent.Metadata.UID || (agent.Status.PaneRef != "" && agent.Status.PaneRef != pane.Metadata.UID) {
		return result, &Refusal{Code: CodeResumePlanInvalid, AgentUID: agent.Metadata.UID, message: "process resume requires an exact reciprocal Agent/Pane binding"}
	}
	if aiprovider.IsACP(agent.Spec.Provider) && req.WaitForPeer {
		return result, &Refusal{Code: CodeResumeRequestInvalid, message: "agent resume: " + acpName(agent.Spec.Provider) + " does not support --wait-for-peer"}
	}
	if mutationruntime.RequireProcessProvider(agent.Spec.Provider) != nil {
		return result, &Refusal{Code: CodeResumeRequestInvalid, message: "process resume requires Claude, Codex, Antigravity or Grok"}
	}
	if agent.Spec.Provider == "claude" && !req.WaitForPeer && strings.TrimSpace(req.Prompt) == "" {
		return result, &Refusal{Code: CodeResumeRequestInvalid, message: "agent resume: process Claude requires -- <prompt>; stream-json emits init only after the first user frame"}
	}
	previous := pane.Status.ProcessSession.Binding
	var observed core.ProcessBinding
	if err := unregisterCopy(previous, &observed); err != nil {
		return result, err
	}
	if req.Binding != (core.ProcessBinding{}) && req.Binding != observed {
		return result, &Refusal{Code: CodeResumePlanInvalid, AgentUID: agent.Metadata.UID, message: "process resume binding changed", cause: processhost.ErrStale}
	}
	wire := mutationruntime.ProcessDetachedResumeRequest{Agent: agent.Metadata.UID, Model: req.Model, Effort: req.Effort, WaitForPeer: req.WaitForPeer, Previous: previous}
	wire.HostLostPolicy = string(req.HostLost)
	if req.Prompt != "" {
		wire.Prompt = mutationruntime.ProcessResumeFirstFrame{Kind: "user", Text: req.Prompt}
	}
	if req.Model != "" || req.Effort != "" {
		// The owner refuses these only once it reads the Pane row, so refuse them
		// here, with its code and wording, before a deleted row is written back.
		disk, err := resources.Load(c.paths)
		if err != nil {
			return result, resourceRefusal(err)
		}
		if len(disk.PanesOf(agent.Metadata.UID)) == 0 {
			if err := (mutationruntime.AgentInputFields{}).RequireLaunchValues("agent resume", req.Model, req.Effort, "nothing was changed"); err != nil {
				return result, &Refusal{Code: CodeResumeRequestInvalid, AgentUID: agent.Metadata.UID, message: err.Error(), cause: err}
			}
		}
	}
	if err := c.commitDeletedProcessPane(ctx, agent.Metadata.UID); err != nil {
		return result, err
	}
	reply, err := mutationruntime.ExecuteDetachedProcessResume(ctx, c.processCreateContext, wire)
	if reply.Binding.Agent != "" {
		_ = unregisterCopy(m.ProcessBinding{HostInstanceID: reply.Binding.Host, ProjectUID: reply.Binding.Project, WindowUID: reply.Binding.Window, AgentUID: reply.Binding.Agent, PaneUID: reply.Binding.Pane, Generation: reply.Binding.Generation, OperationID: reply.Binding.Operation}, &result.Binding)
	}
	result.ClaimWaiting = len(reply.Claim) != 0
	if reply.Result != nil {
		if copyErr := unregisterCopy(reply.Result.Agent, &result.Agent); copyErr != nil {
			return result, copyErr
		}
		result.Projection = core.ResourceList{APIVersion: m.APIVersion, Kind: "AgentList", Items: []core.Resource{result.Agent}}
		result.Notices = reply.Result.Notices
		if copyErr := unregisterCopy(reply.Result.Receipt, &result.Receipt); copyErr != nil {
			return result, copyErr
		}
	}
	if err != nil {
		err = restoreRecipeDetail(err, reply.ErrorDetail)
		var failure *mutationruntime.ProcessResumeFailure
		if errors.As(err, &failure) {
			detail := &ResumeProcessError{Code: Code(failure.Code), Binding: result.Binding, cause: err}
			_ = unregisterCopy(failure.Owner, &detail.Owner)
			return result, &Refusal{Code: detail.Code, AgentUID: agent.Metadata.UID, message: err.Error(), cause: detail}
		}
		return result, resumeRefusal(err)
	}
	if reply.Result != nil && !result.ClaimWaiting {
		result.MayBeTruncated = reply.Result.MayBeTruncated
		result.SettingsApplication = publicSettingsApplication(reply.Result.SettingsApplication)
	}
	return result, nil
}

// restoreRecipeDetail joins the recorded-recipe detail an owner process sent in
// a failed reply onto err, so errors.As finds *core.ResumeRecipeChangedError.
// Any other code, an empty detail or damaged JSON leaves err as it is.
func restoreRecipeDetail(err error, detail json.RawMessage) error {
	if len(detail) == 0 {
		return err
	}
	var recipe core.ResumeRecipeChangedError
	if json.Unmarshal(detail, &recipe) != nil || recipe.Code != string(CodeProcessResumeRefused) {
		return err
	}
	return errors.Join(err, &recipe)
}

func acpName(provider string) string {
	if p, ok := aiprovider.Lookup(provider); ok {
		return p.DisplayName
	}
	return provider
}
