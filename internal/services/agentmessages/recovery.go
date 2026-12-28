package agentmessages

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	message "github.com/crevissepartners/projmux/internal/core/agentmessage"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	claude "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
)

type claudeHelperState uint8

const (
	// claudeHelperUnsaid: no hint. The Agent is not a running process-host
	// Claude Agent, or its provider or host is proved gone.
	claudeHelperUnsaid claudeHelperState = iota
	// claudeHelperUnjudged: the provider may be alive and nothing proves the
	// helper gone, so only a retry is safe to name.
	claudeHelperUnjudged
	// claudeHelperEnded: the helper registered and is proved gone while its
	// provider still runs.
	claudeHelperEnded
)

// staleClaudeRoute marks a route refusal that a send may add a next action to.
// It reads as the refusal it wraps.
type staleClaudeRoute struct{ error }

func (e staleClaudeRoute) Unwrap() error { return e.error }

// StaleClaudeRoute is how a route resolver says that refusal found a stale or
// missing authority, not a slow or unqualified peer. It reads nothing: only the
// final refusal of a send asks why.
func StaleClaudeRoute(refusal error) error { return staleClaudeRoute{refusal} }

// explainRefusal appends the next action to the final refusal of a send to or
// from the process-host Claude Agent a. The refusal keeps its exact leading
// bytes and stays in the error chain; any other refusal or Agent is returned
// untouched. The destructive recovery is named only on proof that the
// registration helper ended. The CLI and the SDK both send through it.
func (s Service) explainRefusal(ctx context.Context, reg metadata.Registry, a metadata.Agent, refusal error) error {
	var stale staleClaudeRoute
	if !errors.As(refusal, &stale) {
		return refusal
	}
	switch judgeClaudeHelper(ctx, s.RegistryPath, reg, a) {
	case claudeHelperUnjudged:
		return fmt.Errorf("%w; retry the send shortly", refusal)
	case claudeHelperEnded:
		uid := a.Metadata.UID
		return fmt.Errorf("%w; the Claude registration helper of this Agent has ended: retry the send shortly, and if it is refused the same way, run `projmux agent stop uid:%s` and then `projmux agent resume uid:%s --detach -- <prompt>` from outside that Agent's own session; the stop ends its session and loses the turn it is running", refusal, uid, uid)
	default:
		return refusal
	}
}

// RouteUndecided reports that refusal, the failure to resolve the route of a,
// does not prove that a message to target can no longer be delivered: the
// helper was late, or nothing shows that it or its provider ended. A message
// that already has a receipt is ended only on proof. An Agent that now runs
// another activation is such a proof, whatever the refusal.
func RouteUndecided(ctx context.Context, registryPath string, reg metadata.Registry, a metadata.Agent, target message.Route, refusal error) bool {
	pane, found := reg.Pane(a.Status.PaneRef)
	if !found || pane.Metadata.UID != target.PaneUID || pane.Status.Activation.Generation != target.ActivationGeneration {
		return false
	}
	if unansweredProbe(refusal) {
		return true
	}
	var stale staleClaudeRoute
	return errors.As(refusal, &stale) && judgeClaudeHelper(ctx, registryPath, reg, a) == claudeHelperUnjudged
}

// judgeClaudeHelper reads, without writing or waiting for another try, why a
// route was refused.
func judgeClaudeHelper(ctx context.Context, registryPath string, reg metadata.Registry, a metadata.Agent) claudeHelperState {
	pane, found := reg.Pane(a.Status.PaneRef)
	if a.Spec.Provider != "claude" || a.Status.Phase != metadata.PhaseRunning || !found || pane.Metadata.OwnerUID() != a.Metadata.UID ||
		pane.Spec.Runtime.EffectiveKind() != metadata.RuntimeProcess || pane.Status.Activation.Process == nil || pane.Status.ProcessSession == nil {
		return claudeHelperUnsaid
	}
	binding := pane.Status.Activation.Process.Binding
	current, provider, valid := reg.CurrentProcessActivation(binding)
	if !valid || provider != "claude" {
		return claudeHelperUnsaid
	}
	process, supervisor, err := localipc.Process(current.Child.PID)
	if gone(current.Child, process, err) {
		return claudeHelperUnsaid
	}
	if err != nil {
		return claudeHelperUnjudged
	}
	// A held dispatch lock is a send under way or an owner putting this Agent
	// to sleep, which stops the helper on purpose.
	held := func() bool {
		return store.NewStore(filepath.Dir(filepath.Dir(registryPath))).TargetDispatchHeld(a.Metadata.UID)
	}
	if held() {
		return claudeHelperUnjudged
	}
	_, hostPID, err := localipc.Process(supervisor)
	if err != nil {
		return claudeHelperUnjudged
	}
	host, _, err := localipc.Process(hostPID)
	if gone(current.HostProcess, host, err) {
		return claudeHelperUnsaid
	}
	if err != nil {
		return claudeHelperUnjudged
	}
	socket := claude.ActivationLeaseDir(registryPath, pane.Metadata.UID, binding.Generation) + "/host.sock"
	identity, err := localipc.InspectOwnedSocket(socket)
	if err != nil {
		return claudeHelperUnjudged
	}
	bounded, cancel := context.WithTimeout(ctx, localipc.Deadline)
	defer cancel()
	var result claudeLookupResult
	if err := localipc.ReadOwnedJSON(bounded, socket, identity, host, claudeLookupRequest{Binding: schemaBinding(binding), Session: pane.Status.ProcessSession.SessionID, Lookup: true}, &result); err != nil {
		return claudeHelperUnjudged
	}
	if !result.Valid || result.Process != process || result.Binding != schemaBinding(binding) {
		return claudeHelperUnjudged
	}
	// The lock is read again behind a proof: an owner may have taken it to stop
	// the helper while this one was asking.
	ended := func() claudeHelperState {
		if held() {
			return claudeHelperUnjudged
		}
		return claudeHelperEnded
	}
	if result.Registration == nil {
		// The host keeps the generation when a helper clears its registration,
		// and has none before the first helper registered.
		if result.RegistrationGeneration != "" {
			return ended()
		}
		return claudeHelperUnjudged
	}
	// A helper that was killed cleared nothing: the host still names it.
	authority := result.Registration.Authority
	if !authority.Valid() || authority.Process != process {
		return claudeHelperUnjudged
	}
	lease, _, err := localipc.Process(authority.LeaseProcess.PID)
	if gone(authority.LeaseProcess, lease, err) {
		return ended()
	}
	return claudeHelperUnjudged
}

// gone reports the two proofs that want no longer runs: nothing at its pid, or
// another birth there. A read that failed any other way proves nothing.
func gone(want, actual metadata.ProcessIdentity, err error) bool {
	return errors.Is(err, localipc.ErrProcessAbsent) || err == nil && actual != want
}
