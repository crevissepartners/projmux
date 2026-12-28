package app

import (
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// claudeServedRegistration is one recorded registration with everything that
// was observed when it was claimed. It answers whether that is all still so,
// and holds no listener itself.
type claudeServedRegistration struct {
	bootstrap            claudeEndpointBootstrap
	store                *intmetadata.Store
	route                coremetadata.AgentRouteRef
	leasePath            string
	leaseIdentity        claudeSocketIdentity
	coordinationPath     string
	coordinationIdentity localipc.SocketIdentity
	providerIdentity     claudeSocketIdentity
	resolveRoute         func(coremetadata.Registry, string) (coremetadata.AgentRouteRef, string)
}

// identityState runs every check even after one failed, so a proof is never
// hidden behind a check that could not answer. The local ones go first: they
// are proofs without asking the host.
func (r *claudeServedRegistration) identityState() error {
	unknown := r.localState()
	if claudeRegistrationEvidence(unknown) != "" || r.bootstrap.ProcessProof == nil {
		return unknown
	}
	if err := checkClaudeProcessHost(*r.bootstrap.ProcessProof, false); claudeRegistrationEvidence(err) != "" || unknown == nil {
		return err
	}
	return unknown
}

// localState is what identityState can tell without the host.
func (r *claudeServedRegistration) localState() error {
	bootstrap := r.bootstrap
	var unknown error
	for _, check := range []func() error{
		func() error {
			return checkClaudeRegisteredProcess(bootstrap.Registration.Authority.Process, diagnostics.ClaudeRegistrationEvidenceProviderProcess)
		},
		func() error {
			observed, err := claudeadapter.InspectSocket(r.leasePath)
			return checkClaudeRegisteredSocket(r.leasePath, observed == r.leaseIdentity, err, diagnostics.ClaudeRegistrationEvidenceLeaseSocket)
		},
		func() error {
			observed, err := localipc.InspectOwnedSocket(r.coordinationPath)
			return checkClaudeRegisteredSocket(r.coordinationPath, observed == r.coordinationIdentity, err, diagnostics.ClaudeRegistrationEvidenceCoordinationSocket)
		},
		func() error {
			observed, err := claudeadapter.InspectSocket(bootstrap.Socket)
			return checkClaudeRegisteredSocket(bootstrap.Socket, observed == r.providerIdentity, err, diagnostics.ClaudeRegistrationEvidenceMessagingSocket)
		},
	} {
		err := check()
		if claudeRegistrationEvidence(err) != "" {
			return err
		}
		if unknown == nil {
			unknown = err
		}
	}
	return unknown
}

// judgeRoute resolves the Agent's route. A process route asks the host, so its
// judgment can fail without judging.
func (r *claudeServedRegistration) judgeRoute(reg coremetadata.Registry) (coremetadata.AgentRouteRef, string, error) {
	if proof := r.bootstrap.ProcessProof; proof != nil {
		return processClaudeRouteJudge(r.bootstrap.RegistryPath, *proof)(reg, r.bootstrap.AgentUID)
	}
	route, reason := r.resolveRoute(reg, r.bootstrap.AgentUID)
	return route, reason, nil
}

// registryState judges the Registry that read returns.
func (r *claudeServedRegistration) registryState(read func() (coremetadata.Registry, error)) error {
	reg, err := read()
	if err != nil {
		return err
	}
	route, reason, err := r.judgeRoute(reg)
	if err != nil {
		return err
	}
	bootstrap := r.bootstrap
	authority, ok := route.Authority().(coremetadata.ClaudeAuthorityRef)
	if reason == "" && ok && route.Same(r.route) && route.PaneUID == bootstrap.PaneUID && route.Generation == bootstrap.Generation && authority == bootstrap.Registration.Authority {
		return nil
	}
	return claudeRegistrationGone(diagnostics.ClaudeRegistrationEvidenceRegistryRoute)
}

// current is the strict check of readiness and delivery. It judges the
// Registry it has just read, and decodes it only when those bytes changed.
func (r *claudeServedRegistration) current() bool { return r.state() == nil }

// state is current with its reason: a failure without evidence judged nothing.
func (r *claudeServedRegistration) state() error {
	if err := r.identityState(); err != nil {
		return err
	}
	return r.registryState(r.store.LoadDegradedReadOnlyReused)
}

// claudeStateRecheckWithin bounds the first check that a delivery repeats: the
// sender waits, and a check that already took longer is a host out of time.
const claudeStateRecheckWithin = 500 * time.Millisecond

// settledState is state for a delivery: a check that judged nothing is made
// once more, a proof is final.
func (r *claudeServedRegistration) settledState() error {
	return settleClaudeCheck(r.state, claudeUnjudged)
}

func settleClaudeCheck(check func() error, unjudged func(error) bool) error {
	begun := time.Now()
	err := check()
	if !unjudged(err) || time.Since(begun) > claudeStateRecheckWithin {
		return err
	}
	time.Sleep(claudeadapter.RecheckPause)
	return check()
}

// idleRegistryRead returns the read of the helper's own idle check.
//
// A process host helper's idle check judges only its own four records, and its
// identity part has already asked the owner, which judges the whole Registry
// within claudeProcessOwnerDeferBound of a change. So it decodes only when
// those records, or a record naming one of them, change, and reads the whole
// Registry when the bytes cannot settle that. A tmux route is judged from other
// records too.
func (r *claudeServedRegistration) idleRegistryRead() func() (coremetadata.Registry, error) {
	proof := r.bootstrap.ProcessProof
	if proof == nil {
		return r.store.LoadDegradedReadOnlyReused
	}
	return r.store.OwnRecords(intmetadata.OwnRecordUIDs{Project: proof.Binding.Project,
		Window: proof.Binding.Window, Pane: proof.Binding.Pane, Agent: proof.Binding.Agent}).Load
}

// nativePoster writes to the registered provider's own socket.
func (r *claudeServedRegistration) nativePoster() *liveClaudeProviderPoster {
	return &liveClaudeProviderPoster{socket: r.bootstrap.Socket, token: r.bootstrap.Token, socketIdentity: r.providerIdentity,
		process: r.bootstrap.Registration.Authority.Process, current: func() bool { return r.settledState() == nil }}
}

// processPoster is the native poster behind the host's admission.
func (r *claudeServedRegistration) processPoster() *processClaudeProviderPoster {
	return &processClaudeProviderPoster{proof: *r.bootstrap.ProcessProof,
		registrationGeneration: r.bootstrap.Registration.Authority.RegistrationGeneration, native: r.nativePoster(), state: r.settledState}
}
