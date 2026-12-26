package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

const ProcessAgentStopTimeout = 10 * time.Second
const ProcessAgentStopPoll = 20 * time.Millisecond

type ProcessStopFailure struct {
	Code  string
	Cause error
}

func (e *ProcessStopFailure) Error() string    { return e.Cause.Error() }
func (e *ProcessStopFailure) Unwrap() error    { return e.Cause }
func stopFailure(code string, err error) error { return &ProcessStopFailure{Code: code, Cause: err} }

type ProcessIdentityReader func(int) (coremetadata.ProcessIdentity, int, error)

// ProcessAgentStopper is the shared CLI/SDK exact-generation executor. Paths
// and readers are explicit. It never deletes resources or writes Offline.
type ProcessAgentStopper struct {
	// Update must acquire its Registry transaction under the supplied context,
	// preserving validation and convergent no-op writes.
	Update             func(context.Context, func(*coremetadata.Registry) error) (coremetadata.Registry, bool, error)
	RegistryPath       string
	ExpectedClaimNonce string
	ExpectedClaimOwner coremetadata.ProcessIdentity
	ClaimStopAdmission func(coremetadata.Registry, func() error) error
	ClaimReleased      bool
	Termination        *coremetadata.TerminationEvidence
	Load               func() (coremetadata.Registry, error)
	ReadIdentity       ProcessIdentityReader
	CallStop           func(context.Context, coremetadata.Registry, coremetadata.Agent) error
}

func (s *ProcessAgentStopper) identityReader() ProcessIdentityReader {
	if s.ReadIdentity != nil {
		return s.ReadIdentity
	}
	return localipc.Process
}
func (s *ProcessAgentStopper) stop(ctx context.Context, reg coremetadata.Registry, agent coremetadata.Agent, explicit bool) error {
	if s.CallStop != nil {
		return s.CallStop(ctx, reg, agent)
	}
	if explicit {
		return CallProcessAgentStop(ctx, s.RegistryPath, reg, agent)
	}
	return callProcessAgentStopAction(ctx, s.RegistryPath, reg, agent, "stop", "", false)
}
func ProcessIdentityAbsent(recorded coremetadata.ProcessIdentity, read ProcessIdentityReader) bool {
	if !recorded.Valid() || int64(recorded.OwnerUID) != int64(os.Getuid()) {
		return false
	}
	current, _, err := read(recorded.PID)
	return errors.Is(err, localipc.ErrProcessAbsent) || (err == nil && current.Valid() && current != recorded)
}
func ProcessActivationAbsent(a coremetadata.ProcessActivation, read ProcessIdentityReader) bool {
	return ProcessIdentityAbsent(a.HostProcess, read) && ProcessIdentityAbsent(a.Child, read)
}
func ProcessAgentPane(reg coremetadata.Registry, uid string) (*coremetadata.Pane, bool) {
	var found *coremetadata.Pane
	for i := range reg.Panes {
		pane := &reg.Panes[i]
		if pane.Metadata.OwnerUID() == uid && pane.Spec.Runtime.EffectiveKind() == coremetadata.RuntimeProcess {
			if found != nil {
				return nil, true
			}
			found = pane
		}
	}
	return found, false
}

func (s *ProcessAgentStopper) StopExact(ctx context.Context, reg coremetadata.Registry, agent coremetadata.Agent, pane coremetadata.Pane) error {
	return s.stopExact(ctx, reg, agent, pane, false)
}

// StopExplicit records only a successful explicit request, after exact retirement.
// Internal cleanup must keep using StopExact and must not acquire this intent.
func (s *ProcessAgentStopper) StopExplicit(ctx context.Context, reg coremetadata.Registry, agent coremetadata.Agent, pane coremetadata.Pane) error {
	return s.stopExact(ctx, reg, agent, pane, true)
}

func (s *ProcessAgentStopper) stopExact(ctx context.Context, reg coremetadata.Registry, agent coremetadata.Agent, pane coremetadata.Pane, explicit bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if pane.Status.ProcessSession == nil || !processBindingOwnedBy(pane.Status.ProcessSession.Binding, agent, pane) {
		return processhost.ErrStale
	}
	s.ClaimReleased = false
	s.Termination = pane.Status.LastTermination.Clone()
	admission := ctx
	timeout := ProcessAgentStopTimeout
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < timeout {
		timeout = time.Until(deadline)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	latest, err := s.Load()
	if err != nil {
		return err
	}
	if SleepInProgress(s.RegistryPath, latest, agent.Metadata.UID, s.identityReader()) {
		// The claim that is about to stand is what this Stop ends.
		if latest, err = s.awaitSleep(ctx, latest, agent.Metadata.UID); err != nil {
			return err
		}
		if p, ok := latest.Pane(pane.Metadata.UID); ok {
			// The wait refreshes the status, never the generation to stop.
			if p.Status.ProcessSession == nil || p.Status.ProcessSession.Binding != pane.Status.ProcessSession.Binding {
				return processhost.ErrStale
			}
			pane = p.Clone()
		}
		if a, ok := latest.Agent(agent.Metadata.UID); ok {
			agent = a.Clone()
		}
		reg = latest
	}
	current, ok := latest.Pane(pane.Metadata.UID)
	target, found := latest.Agent(agent.Metadata.UID)
	exact, ambiguous := ProcessAgentPane(latest, agent.Metadata.UID)
	if !ok || !found || ambiguous || exact == nil || exact.Metadata.UID != pane.Metadata.UID || current.Metadata.OwnerUID() != agent.Metadata.UID || target.Status.PaneRef != pane.Metadata.UID || current.Status.ProcessSession == nil || current.Status.ProcessSession.Binding != pane.Status.ProcessSession.Binding {
		return processhost.ErrStale
	}
	if err := admission.Err(); err != nil {
		return err
	}
	if handled, err := s.stopDetachedClaim(ctx, admission, agent, &pane); handled || err != nil {
		s.ClaimReleased = handled && err == nil
		if s.ClaimReleased {
			// The judged pane, not the one given, holds the end of a
			// generation that was seen running.
			s.Termination = pane.Status.LastTermination.Clone()
		}
		if err == nil && explicit {
			return s.recordStopRequested(ctx, pane)
		}
		return err
	}
	if err := admission.Err(); err != nil {
		return err
	}
	var activation coremetadata.ProcessActivation
	if pane.Status.Activation.Process != nil {
		activation = *pane.Status.Activation.Process
	} else if pane.Status.Activation.IsZero() && agent.Status.Phase == coremetadata.PhaseOffline && coremetadata.MatchesProcessWait(pane.Status.ProcessSession.Binding, pane.Status.LastTermination) && coremetadata.SameProcessWait(pane.Status.LastTermination, agent.Status.LastTermination) {
		var err error
		activation, err = ReadProcessRetirement(s.RegistryPath, pane.Status.ProcessSession.Binding, pane.Status.LastTermination)
		if err != nil {
			return retirementUnconfirmed(agent.Metadata.UID, pane.Metadata.UID, err)
		}
	} else {
		return retirementUnconfirmed(agent.Metadata.UID, pane.Metadata.UID, errors.New("exact process owner unavailable"))
	}
	// An already retired natural exit is not a new explicit stop, even when
	// the caller's initial snapshot still showed Running.
	requested := target.Status.Phase != coremetadata.PhaseOffline || !coremetadata.MatchesProcessWait(current.Status.ProcessSession.Binding, current.Status.LastTermination)
	if agent.Status.Phase != coremetadata.PhaseOffline || !coremetadata.MatchesProcessWait(pane.Status.ProcessSession.Binding, pane.Status.LastTermination) {
		if err := admission.Err(); err != nil {
			return err
		}
		if err := s.stop(ctx, reg, agent, explicit); err != nil {
			// An owner going to sleep refuses a Stop once its provider ended and
			// closes its control socket with its Wait. Once that Wait is
			// recorded, stop what it left instead.
			if later, a, p, ok := s.leftBySleep(ctx, agent.Metadata.UID, pane); ok {
				return s.stopExact(admission, later, a, p, explicit)
			}
			return err
		}
	}
	witnessed := false

	ticker := time.NewTicker(ProcessAgentStopPoll)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return retirementUnconfirmed(agent.Metadata.UID, pane.Metadata.UID, err)
		}
		latest, err := s.Load()
		if err != nil {
			return err
		}
		current, ok := latest.Pane(pane.Metadata.UID)
		target, found := latest.Agent(agent.Metadata.UID)
		if !ok || !found || current.Metadata.OwnerUID() != agent.Metadata.UID || target.Status.PaneRef != pane.Metadata.UID || current.Status.ProcessSession == nil || current.Status.ProcessSession.Binding != pane.Status.ProcessSession.Binding {
			return processhost.ErrStale
		}
		s.Termination = current.Status.LastTermination.Clone()
		// A claim published after this Stop was accepted still stands. The
		// Stop of a claim above ends it, so this runs once.
		if target.Status.Phase == coremetadata.PhaseOffline {
			record, err := ReadDeferredClaim(DeferredClaimPath(s.RegistryPath, agent.Metadata.UID))
			if err == nil && record.Detached && DeferredClaimLive(record) && DeferredClaimMatches(record, latest, agent.Metadata.UID) {
				return s.stopExact(admission, latest, target.Clone(), current.Clone(), explicit)
			}
		}
		if target.Status.Phase == coremetadata.PhaseOffline && coremetadata.MatchesProcessWait(current.Status.ProcessSession.Binding, current.Status.LastTermination) && coremetadata.SameProcessWait(current.Status.LastTermination, target.Status.LastTermination) {
			if !witnessed {
				if err := WriteProcessRetirement(s.RegistryPath, activation, current.Status.LastTermination); err != nil {
					return retirementUnconfirmed(agent.Metadata.UID, pane.Metadata.UID, err)
				}
				witnessed = true
			}
			if ProcessActivationAbsent(activation, s.identityReader()) {
				if err := ctx.Err(); err != nil {
					return retirementUnconfirmed(agent.Metadata.UID, pane.Metadata.UID, err)
				}
				if explicit && requested {
					return s.recordStopRequested(ctx, current.Clone())
				}
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return stopFailure("agent-stop-wait-unconfirmed", fmt.Errorf("agent-stop-wait-unconfirmed: agent uid:%s pane uid:%s; inspect with projmux describe agent uid:%s: %w", agent.Metadata.UID, pane.Metadata.UID, agent.Metadata.UID, ctx.Err()))
		case <-ticker.C:
		}
	}
}
