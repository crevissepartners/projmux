package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"syscall"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// Stop's claim phase is distinct from provider Stop. The same guard used by
// reservation serializes birth and exact claim cancellation. A claim is never
// provider Wait evidence; no Registry termination record is written here.
func (s *ProcessAgentStopper) stopDetachedClaim(ctx, admission context.Context, agent coremetadata.Agent, pane *coremetadata.Pane) (bool, error) {
	path := DeferredClaimPath(s.RegistryPath, agent.Metadata.UID)
	unlock, err := LockDeferredClaimContext(admission, path)
	if err != nil {
		return false, err
	}
	if err := admission.Err(); err != nil {
		unlock()
		return false, err
	}
	record, err := ReadDeferredClaim(path)
	if err != nil {
		unlock()
		return false, err
	}
	// Delete freezes the claimant observed at preflight. Ordinary Stop keeps
	// its current-generation admission when no expected claimant is supplied.
	if s.ExpectedClaimNonce != "" && (record.Nonce != s.ExpectedClaimNonce || record.Process != s.ExpectedClaimOwner) {
		unlock()
		return true, fmt.Errorf("expected claim nonce %q owner %+v, observed nonce %q owner %+v: %w", s.ExpectedClaimNonce, s.ExpectedClaimOwner, record.Nonce, record.Process, processhost.ErrStale)
	}
	if !record.Detached {
		unlock()
		return false, nil
	}
	reg, err := s.Load()
	if err != nil {
		unlock()
		return true, err
	}
	current, found := reg.Pane(pane.Metadata.UID)
	if !found || current.Status.ProcessSession == nil {
		unlock()
		return true, processhost.ErrStale
	}
	target, found := reg.Agent(agent.Metadata.UID)
	if !found || current.Status.ProcessSession.Binding != pane.Status.ProcessSession.Binding || target.Status.PaneRef != pane.Metadata.UID {
		unlock()
		return true, processhost.ErrStale
	}
	// Birth publishes a fresh binding under this guard. Once its activation is
	// available, Stop uses that provider's authority and actual Wait. A dead
	// old claim must not block a later, independently admitted generation.
	if !current.Status.Activation.IsZero() || current.Status.ProcessSession.Binding != record.Binding {
		unlock()
		if current.Status.Activation.IsZero() && target.Status.Phase == coremetadata.PhaseOffline && DeferredClaimLive(record) {
			return true, processhost.ErrStale
		}
		return false, nil
	}
	// The caller saw this generation still running and it went to sleep since:
	// what it left is what this Stop judges, and records as stopped.
	if !pane.Status.Activation.IsZero() {
		*pane = current.Clone()
	}
	gone := deferredClaimantGone(s.RegistryPath, record, localipc.Process)
	if !gone && !DeferredClaimLive(record) {
		unlock()
		return true, stopFailure("agent-stop-claim-release-unconfirmed", errors.New("agent-stop-claim-release-unconfirmed: exact claimant unavailable; inspect the Agent before retrying"))
	}
	if target.Status.Phase != coremetadata.PhaseOffline || !reflect.DeepEqual(current.Status.ProcessSession, pane.Status.ProcessSession) || record.Provider != current.Status.ProcessSession.Provider || !DeferredClaimMatches(record, reg, agent.Metadata.UID) {
		unlock()
		return true, processhost.ErrStale
	}
	if err := admission.Err(); err != nil {
		unlock()
		return true, err
	}
	// The claimant is gone and nothing else can start a child behind its claim:
	// the Agent is stopped, and only the file is left.
	if gone {
		defer unlock()
		release := func() error { return removeDeadClaim(path, record) }
		if s.ClaimStopAdmission != nil {
			return true, s.ClaimStopAdmission(reg, release)
		}
		return true, release()
	}
	if s.IfIdle != nil {
		if err := s.claimIdle(agent.Metadata.UID, record); err != nil {
			unlock()
			return true, err
		}
	}
	apply := func() error {
		if err := admission.Err(); err != nil {
			return err
		}
		record.StopRequested = true
		if err := WriteDeferredClaim(path, record); err != nil {
			return err
		}
		if s.ClaimStopAdmission == nil {
			SignalProcessOwner(record.Process)
		}
		return nil
	}
	if s.ClaimStopAdmission != nil {
		err = s.ClaimStopAdmission(reg, apply)
	} else {
		err = apply()
	}
	if err != nil {
		unlock()
		return true, err
	}
	unlock()
	ticker := time.NewTicker(ProcessAgentStopPoll)
	defer ticker.Stop()
	for {
		latest, err := ReadDeferredClaim(path)
		if err != nil {
			return true, err
		}
		if err := s.claimedGeneration(agent, pane); err != nil {
			return true, err
		}
		if latest.Nonce != "" && latest.Nonce != record.Nonce {
			return true, processhost.ErrStale
		}
		if latest.Nonce == "" && ProcessIdentityAbsent(record.Process, localipc.Process) {
			return true, nil
		}
		if latest.Nonce != "" && deferredClaimantGone(s.RegistryPath, latest, localipc.Process) {
			// The claimant ended without closing its claim. Reservation takes
			// the same guard, so no new generation starts in between.
			unlock, err := LockDeferredClaimContext(ctx, path)
			if err != nil {
				return true, err
			}
			defer unlock()
			if err := s.claimedGeneration(agent, pane); err != nil {
				return true, err
			}
			return true, removeDeadClaim(path, latest)
		}
		select {
		case <-ctx.Done():
			return true, stopFailure("agent-stop-claim-release-unconfirmed", fmt.Errorf("agent-stop-claim-release-unconfirmed: agent uid:%s pane uid:%s: %w", agent.Metadata.UID, pane.Metadata.UID, errors.Join(ctx.Err(), err)))
		case <-ticker.C:
		}
	}
}

// claimedGeneration reports ErrStale unless the Agent still holds the child-free
// generation of pane.
func (s *ProcessAgentStopper) claimedGeneration(agent coremetadata.Agent, pane *coremetadata.Pane) error {
	reg, err := s.Load()
	if err != nil {
		return err
	}
	p, ok := reg.Pane(pane.Metadata.UID)
	a, exists := reg.Agent(agent.Metadata.UID)
	if !ok || !exists || !reflect.DeepEqual(p.Status.ProcessSession, pane.Status.ProcessSession) || !p.Status.Activation.IsZero() || a.Status.PaneRef != pane.Metadata.UID {
		return processhost.ErrStale
	}
	return nil
}

// removeDeadClaim drops the claim file its dead claimant left behind. A file
// that names a selected message stays: it is the only record that the message
// may have reached a provider, and the next claim or a delete settles it. The
// caller holds the claim guard and has proven the claimant absent.
func removeDeadClaim(path string, record DeferredClaimRecord) error {
	if record.Inflight != "" {
		return nil
	}
	current, err := ReadDeferredClaim(path)
	if err != nil {
		return err
	}
	if current.Nonce == "" {
		return nil
	}
	if current != record {
		return processhost.ErrStale
	}
	return os.Remove(path)
}

func DeferredClaimMatches(record DeferredClaimRecord, reg coremetadata.Registry, uid string) bool {
	pane, ambiguous := ProcessAgentPane(reg, uid)
	return !ambiguous && record.Agent == uid && pane != nil && pane.Status.ProcessSession != nil && pane.Status.ProcessSession.Binding == record.Binding && pane.Status.ProcessSession.SessionID == record.Session && pane.Status.ProcessSession.ThreadID == record.Thread
}
func SignalProcessOwner(identity coremetadata.ProcessIdentity) {
	current, _, err := localipc.Process(identity.PID)
	if err == nil && current == identity {
		if process, err := os.FindProcess(identity.PID); err == nil {
			_ = process.Signal(syscall.SIGTERM)
		}
	}
}
