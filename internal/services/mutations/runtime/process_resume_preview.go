package runtime

import (
	"errors"
	"fmt"
	"strings"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// KernelProcessIdentity is the kernel liveness read of every resume judgement:
// override when set, /proc otherwise.
func KernelProcessIdentity(override ProcessIdentityReader) ProcessIdentityReader {
	if override != nil {
		return override
	}
	return localipc.Process
}

// CheckDeferredClaim is the claim gate of a resume. Without a held record the
// Agent must have no live claimant. A claim holder passes the record it wrote,
// which must still be the stored, live claim that nobody asked to stop.
func CheckDeferredClaim(registryPath, uid string, held *DeferredClaimRecord) error {
	if held == nil {
		return CheckDeferredClaimUnowned(registryPath, uid)
	}
	record, err := ReadDeferredClaim(DeferredClaimPath(registryPath, uid))
	if err != nil {
		return err
	}
	if held.Agent != uid || !DeferredClaimIdentityEqual(record, *held) || record.StopRequested || !DeferredClaimLive(record) {
		return fmt.Errorf("%s: %w: deferred claim changed", ProcessResumeRefused, processhost.ErrResumeRefused)
	}
	return nil
}

// DeferredClaimIdentityEqual compares claim identity. Inflight and StopRequested
// are mutable witnesses: cleanup may clear an inflight witness after Stop, while
// birth stays refused.
func DeferredClaimIdentityEqual(a, b DeferredClaimRecord) bool {
	a.Inflight, b.Inflight = "", ""
	a.StopRequested, b.StopRequested = false, false
	return a == b
}

// RequireHostLostCandidate refuses a candidate that is not a lost owner, for a
// resume that asked only for host-lost recovery.
func RequireHostLostCandidate(candidate ProcessResumeCandidate) error {
	if candidate.HostLost == nil {
		return fmt.Errorf("%s: %w: no lost owner", ProcessResumeNotResumable, processhost.ErrResumeRefused)
	}
	return nil
}

// ProcessResumePreview is the answer to "would this resume be admitted now".
type ProcessResumePreview struct {
	Agent          string
	Resumable      bool
	Code, Reason   string
	Binding        coremetadata.ProcessBinding
	ConversationID string
	HostLost       bool
	PromptRequired bool
}

// PreviewProcessResume runs the candidate judgement of a resume on reg and
// writes nothing. The CLI preview and the SDK preview both call it, and it uses
// the same ResolveProcessResumeCandidate the resume itself uses. A resume
// refusal is an answer; any other failure, such as an unresolved reference, is
// an error.
func PreviewProcessResume(reg coremetadata.Registry, req ProcessResumeCandidateRequest, requireHostLost bool) (ProcessResumePreview, error) {
	preview := ProcessResumePreview{Agent: req.Agent.UID}
	candidate, err := ResolveProcessResumeCandidate(reg, req)
	if err == nil && requireHostLost {
		err = RequireHostLostCandidate(candidate)
	}
	if err != nil {
		code, refused := processResumeRefusalToken(err)
		if !refused {
			return ProcessResumePreview{}, err
		}
		preview.Code, preview.Reason = code, err.Error()
		if pane, ambiguous := ProcessAgentPane(reg, preview.Agent); !ambiguous && pane != nil && pane.Status.ProcessSession != nil {
			preview.recorded(*pane.Status.ProcessSession)
		}
		return preview, nil
	}
	preview.Agent, preview.Resumable = candidate.Agent.Metadata.UID, true
	preview.HostLost = candidate.HostLost != nil
	preview.PromptRequired = candidate.Record.Provider == processProviderClaude
	preview.recorded(candidate.Record)
	return preview, nil
}

func (p *ProcessResumePreview) recorded(record coremetadata.ProcessSessionRecord) {
	p.Binding = record.Binding
	p.ConversationID = record.SessionID
	if record.Provider == processProviderCodex {
		p.ConversationID = record.ThreadID
	}
}

// processResumeRefusalToken reads the refusal token every candidate refusal
// starts with. An error that is not a resume refusal has none.
func processResumeRefusalToken(err error) (string, bool) {
	if !errors.Is(err, processhost.ErrResumeRefused) {
		return "", false
	}
	for _, token := range []string{ProcessResumeNotResumable, ProcessResumeOwned, ProcessResumeRefused} {
		if strings.HasPrefix(err.Error(), token+":") {
			return token, true
		}
	}
	return ProcessResumeRefused, true
}
