package runtime

import (
	"fmt"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// DeferredFirstInputLane names the lane one turn delivery takes before it
// reaches the shared turn service.
type DeferredFirstInputLane string

const (
	// DeferredFirstInputOrdinary is every turn delivery the claim does not
	// divert: the caller goes on to TurnService.Execute.
	DeferredFirstInputOrdinary DeferredFirstInputLane = "ordinary"
	// DeferredFirstInputDeferred is a Claude or Codex start for a resumable
	// Agent whose deferred claim is live: the command's deferred first-input
	// lane, which starts a provider lifetime.
	DeferredFirstInputDeferred DeferredFirstInputLane = "deferred"
)

// DeferredFirstInputJudgment is what the judgment of one turn delivery reads.
type DeferredFirstInputJudgment struct {
	// Action is the turn action; only "start" can take the deferred lane.
	Action   string
	Registry coremetadata.Registry
	Agent    coremetadata.Agent
	// ReadClaim reads the Agent's deferred claim. It is called only once the
	// action, the provider and the resume candidate have kept the delivery in
	// question, so the caller can take its claim guard inside it. A claim that
	// is absent reads as the zero record.
	ReadClaim func() (DeferredClaimRecord, error)
	// Sleeping reports that the Agent's owner is between its stop and its
	// waiting claim. It is asked only when no claim takes the input.
	Sleeping func() bool
}

// ErrGoingToSleep refuses a first input with zero writes while the Agent is
// going to sleep; the same input wakes it a moment later.
var ErrGoingToSleep = fmt.Errorf("%w: going-to-sleep: the agent is going to sleep; retry shortly and it wakes for the input", processhost.ErrBusy)

// DeferredFirstInputVerdict is the lane the judgment chose. Claim is the
// record ReadClaim returned. It is zero when the judgment never read the claim,
// and it is zero when the read failed: only a successful read returns it.
type DeferredFirstInputVerdict struct {
	Lane  DeferredFirstInputLane
	Claim DeferredClaimRecord
}

// DeferredClaimStartsFirstInput reports whether a read claim diverts a Claude or
// Codex start into the deferred first-input lane: no stop request and a live claimant.
func DeferredClaimStartsFirstInput(claim DeferredClaimRecord) bool {
	return !claim.StopRequested && DeferredClaimLive(claim)
}

// TakesDeferredInput reports whether a waiting Agent of this provider starts on
// a person's own input.
func TakesDeferredInput(provider string) bool {
	return provider == processProviderClaude || provider == processProviderCodex
}

// JudgeDeferredFirstInput is the one order of the deferred first-input lane
// decision: the action is start, the provider takes deferred input, the Agent is a
// process resume candidate (its resume token is empty), and only then is the
// claim read; it must be neither stopping nor dead. A read error is returned as ReadClaim gave it. The CLI and the SDK
// both call it. The claim guard, the refusal, and everything the lane does
// stay with the caller.
func JudgeDeferredFirstInput(in DeferredFirstInputJudgment) (DeferredFirstInputVerdict, error) {
	ordinary := DeferredFirstInputVerdict{Lane: DeferredFirstInputOrdinary}
	if in.Action != "start" || !TakesDeferredInput(in.Agent.Spec.Provider) || ProcessResumeCandidateToken(in.Registry, in.Agent.Metadata.UID) != "" {
		return ordinary, nil
	}
	claim, err := in.ReadClaim()
	if err != nil {
		return ordinary, err
	}
	ordinary.Claim = claim
	if !DeferredClaimStartsFirstInput(claim) {
		if in.Sleeping != nil && in.Sleeping() {
			return ordinary, ErrGoingToSleep
		}
		return ordinary, nil
	}
	ordinary.Lane = DeferredFirstInputDeferred
	return ordinary, nil
}
