package runtime

import (
	"errors"
	"fmt"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/mutations"
)

// ProcessResumeCandidateRequest selects one process Agent from a Registry the
// caller already holds. Nothing here reads the Registry file.
type ProcessResumeCandidateRequest struct {
	Agent, Project, Window selector.Ref
	AllowHostLost          bool
	// RegistryPath locates the deferred launch and claim sidecars.
	RegistryPath string
	// ReadIdentity is the kernel liveness seam; nil reads /proc.
	ReadIdentity ProcessIdentityReader
	// CheckClaim replaces the read-only claim check for a claim holder.
	CheckClaim func(uid string) error
	// Reload, when set, lets the judgment wait out a sleep in progress.
	Reload func() (coremetadata.Registry, error)
}

// CheckDeferredClaimUnowned refuses an Agent whose deferred claim is live.
func CheckDeferredClaimUnowned(registryPath, uid string) error {
	record, err := ReadDeferredClaim(DeferredClaimPath(registryPath, uid))
	if err != nil {
		return err
	}
	if DeferredClaimLive(record) {
		return fmt.Errorf("%s: %w: deferred process Agent has a live claimant; run `projmux agent stop uid:%s`, then run this again", ProcessResumeOwned, processhost.ErrResumeRefused, uid)
	}
	return nil
}

// ResolveProcessResumeCandidate resolves the selected Agent against reg and
// returns its durable resume candidate without writing anything. Selector
// failures are returned as the selector reports them.
func ResolveProcessResumeCandidate(reg coremetadata.Registry, req ProcessResumeCandidateRequest) (ProcessResumeCandidate, error) {
	query := selector.Query{Agents: []selector.Ref{req.Agent}}
	if req.Project != (selector.Ref{}) {
		query.Project = &req.Project
	}
	if req.Window != (selector.Ref{}) {
		query.Windows = []selector.Ref{req.Window}
	}
	resolution, err := selector.New(reg).ResolveAgents(query)
	if err != nil {
		return ProcessResumeCandidate{}, err
	}
	if err := selector.Enforce(selector.Target{Verb: selector.VerbResume, Kind: coremetadata.KindAgent}, selector.DescribeSelector(query), resolution); err != nil {
		return ProcessResumeCandidate{}, err
	}
	uid := resolution.Matches[0].UID
	if req.Reload != nil {
		if reg, err = awaitAnotherSleep(req, reg, uid); err != nil {
			return ProcessResumeCandidate{}, err
		}
	}
	// The claim a sleep made does not refuse the judgment; the reservation
	// that follows ends it first.
	if _, asleep := SleepClaim(req.RegistryPath, reg, uid); !asleep {
		if req.CheckClaim != nil {
			err = req.CheckClaim(uid)
		} else {
			err = CheckDeferredClaimUnowned(req.RegistryPath, uid)
		}
	}
	if err != nil {
		return ProcessResumeCandidate{}, err
	}
	read := KernelProcessIdentity(req.ReadIdentity)
	pane, _ := ProcessAgentPane(reg, uid)
	alive := false
	if pane != nil && pane.Status.Activation.Process != nil {
		identity, _, e := read(pane.Status.Activation.Process.HostProcess.PID)
		alive = e == nil && identity == pane.Status.Activation.Process.HostProcess
	}
	if req.AllowHostLost && !alive && pane != nil && pane.Status.Activation.Process != nil {
		if candidate, ok := HostLostResumeCandidate(reg, uid, read); ok {
			return candidate, nil
		}
	}
	if err = ProcessResumeRefusal(reg, uid, alive); err != nil {
		return ProcessResumeCandidate{}, err
	}
	for _, candidate := range ListResumableProcessAgents(reg, ProcessResumeFilter{}) {
		if candidate.Agent.Metadata.UID == uid {
			return candidate, nil
		}
	}
	return ProcessResumeCandidate{}, fmt.Errorf("%s: %w: selected durable candidate is unavailable", ProcessResumeRefused, processhost.ErrResumeRefused)
}

// PreparedResumeProjection is the proof a prepared launch record gives for its
// candidate.
func PreparedResumeProjection(candidate ProcessResumeCandidate, record *DeferredLaunchRecord) ProcessResumePreparation {
	return ProcessResumePreparation{AgentUID: record.Agent, PaneUID: record.Retired.Binding.PaneUID, Conversation: record.Retired.SessionID, LaunchDigest: DeferredLaunchDigest(record), Binding: candidate.Record.Binding, HostLost: candidate.HostLost != nil}
}

// ProcessResumeErrorCode classifies a resume failure for the detached reply.
// isLocalProfile recognizes the caller's own profile refusal type.
func ProcessResumeErrorCode(err error, isLocalProfile func(error) bool) string {
	var failure *mutations.Failure
	if errors.As(err, &failure) {
		return string(failure.Code)
	}
	var refusal *AgentCreateRefusal
	if errors.As(err, &refusal) {
		return refusal.Reason
	}
	var profile *ProfileResumeError
	if errors.As(err, &profile) || (isLocalProfile != nil && isLocalProfile(err)) {
		return "profile-resume-unavailable"
	}
	if coremetadata.IsUsageError(err) {
		return "resume-request-invalid"
	}
	if errors.Is(err, processhost.ErrStale) {
		return "process-resume-refused"
	}
	if errors.Is(err, processhost.ErrResumeRefused) {
		return "process-resume-refused"
	}
	return "resume-execution-failed"
}
