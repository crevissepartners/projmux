package runtime

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
)

// lostHostDialLimit bounds one connection attempt to a recorded owner socket.
const lostHostDialLimit = 250 * time.Millisecond

// LostProcessHostRetirer makes every process Agent Offline whose recorded host
// and provider child are both gone, for example after a reboot. Nobody asked
// for it, so it refuses more than ProcessAgentMarkOffline does: a process that
// cannot see every process, an owner socket that still answers, a live deferred
// claim, and a relaunch prepared for the lost generation all leave the Agent
// as it is.
type LostProcessHostRetirer struct {
	Load func() (coremetadata.Registry, error)
	// Update must be a convergent Registry transaction under the given context.
	Update  func(context.Context, func(*coremetadata.Registry) error) (coremetadata.Registry, bool, error)
	Mutator coremetadata.Mutator
	// Receipts reads the termination journal. An owner writes its provider's
	// Wait there before the Registry, so a lost owner may have left one.
	Receipts     func() ([]coremetadata.TerminationEvidence, error)
	RegistryPath string
	// ReadIdentity nil reads the kernel, and only where it sees every process.
	ReadIdentity ProcessIdentityReader
}

// Retire returns the Agents it made Offline. One Agent's failure does not keep
// the others from being retired.
func (r LostProcessHostRetirer) Retire(ctx context.Context) ([]string, error) {
	read := r.ReadIdentity
	if read == nil {
		if !localipc.SeesAllProcesses() {
			return nil, nil
		}
		read = localipc.Process
	}
	registry, err := r.Load()
	if err != nil {
		return nil, err
	}
	var lost []coremetadata.ProcessActivation
	for _, pane := range registry.Panes {
		if pane.Status.Activation.Process == nil {
			continue
		}
		activation, _, current := registry.CurrentProcessActivation(pane.Status.Activation.Process.Binding)
		if current && ProcessActivationAbsent(activation, read) {
			lost = append(lost, activation)
		}
	}
	if len(lost) == 0 {
		return nil, nil
	}
	var receipts []coremetadata.TerminationEvidence
	if r.Receipts != nil {
		if receipts, err = r.Receipts(); err != nil {
			return nil, err
		}
	}
	var retired []string
	var failures error
	for _, activation := range lost {
		if err := ctx.Err(); err != nil {
			return retired, errors.Join(failures, err)
		}
		changed, err := r.retire(ctx, activation, receipts, read)
		if err != nil {
			failures = errors.Join(failures, fmt.Errorf("agent uid:%s: %w", activation.Binding.AgentUID, err))
		} else if changed {
			retired = append(retired, activation.Binding.AgentUID)
		}
	}
	return retired, failures
}

func (r LostProcessHostRetirer) retire(ctx context.Context, activation coremetadata.ProcessActivation, receipts []coremetadata.TerminationEvidence, read ProcessIdentityReader) (bool, error) {
	uid := activation.Binding.AgentUID
	// Resume and relaunch reserve a generation under this lock.
	unlock, err := LockDeferredClaimContext(ctx, DeferredClaimPath(r.RegistryPath, uid))
	if err != nil {
		return false, err
	}
	defer unlock()
	claim, err := ReadDeferredClaim(DeferredClaimPath(r.RegistryPath, uid))
	if err != nil {
		return false, err
	}
	launch, err := ReadDeferredLaunch(r.RegistryPath, uid)
	if err != nil {
		return false, err
	}
	if DeferredClaimLive(claim) || (launch != nil && launch.HostLost != nil) || r.ownerAnswers(ctx, activation) {
		return false, nil
	}
	_, changed, err := r.Update(ctx, func(working *coremetadata.Registry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Another process may have retired or replaced this generation.
		current, _, ok := working.CurrentProcessActivation(activation.Binding)
		if !ok || current != activation || !ProcessActivationAbsent(current, read) {
			return nil
		}
		pane, _ := working.Pane(activation.Binding.PaneUID)
		wait := recordedProcessWait(activation.Binding, pane.Status.LastTermination, receipts)
		if wait == nil {
			return r.Mutator.RetireLostProcessHost(working, current)
		}
		if err := WriteProcessRetirement(r.RegistryPath, current, wait); err != nil {
			return err
		}
		return r.Mutator.RecordProcessWait(working, current, *wait)
	})
	return changed, err
}

// ownerAnswers reports that something still listens on the generation's owner
// socket. An owner started inside a PID namespace of its own reads as absent
// from outside, and only its socket shows that it lives.
func (r LostProcessHostRetirer) ownerAnswers(ctx context.Context, activation coremetadata.ProcessActivation) bool {
	dialer := net.Dialer{Timeout: lostHostDialLimit}
	for _, socket := range []string{
		runtimeservice.ClaudeHostSocket(r.RegistryPath, activation.Binding.PaneUID, activation.Binding.Generation),
		runtimeservice.CodexHostSocket(r.RegistryPath, activation.Binding.PaneUID, activation.Binding.Generation),
	} {
		if connection, err := dialer.DialContext(ctx, "unix", socket); err == nil {
			_ = connection.Close()
			return true
		}
	}
	return false
}

// recordedProcessWait finds the exact Wait of binding's child that its owner
// wrote before it could retire the generation itself.
func recordedProcessWait(binding coremetadata.ProcessBinding, stored *coremetadata.TerminationEvidence, receipts []coremetadata.TerminationEvidence) *coremetadata.TerminationEvidence {
	if coremetadata.MatchesProcessWait(binding, stored) {
		return stored.Clone()
	}
	for i := range receipts {
		if coremetadata.MatchesProcessWait(binding, &receipts[i]) {
			return receipts[i].Clone()
		}
	}
	return nil
}
