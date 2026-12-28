package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/resourcegraph"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/internal/integrations/tmuxopts"
	"github.com/crevissepartners/projmux/internal/services/mutations"
)

// Who ran a command: the one judgment behind creation provenance, deletion and
// lifecycle records, and the SDK's ReadCommandActor.

// Reason tokens of a pane-chain judgment that named no Agent. They are a
// closed, stable vocabulary.
const (
	ActorSkipAnchorInvalid       = "anchor-invalid"
	ActorSkipPaneUnregistered    = "anchor-pane-unregistered"
	ActorSkipPaneAmbiguous       = "anchor-pane-ambiguous"
	ActorSkipCallerNotAgent      = "caller-pane-not-agent"
	ActorSkipPaneRefMismatch     = "pane-ref-mismatch"
	ActorSkipServerUnproven      = "anchor-server-unproven"
	ActorSkipAnchorQueryFailed   = "anchor-query-failed"
	ActorSkipServerMismatch      = "anchor-server-mismatch"
	ActorSkipAnchorPaneMismatch  = "anchor-pane-mismatch"
	ActorSkipProcessUnobservable = string(metadata.ProcessChainSkipUnobservable)
	ActorSkipNotPaneDescendant   = "not-pane-descendant"
)

// ActorBasisNoAgentAncestor is the basis of a command whose whole process
// ancestry was read and holds no Agent. It does not say a human ran it: a
// detached daemon looks the same.
const ActorBasisNoAgentAncestor = "no-agent-ancestor"

// CommandActorQueryTimeout bounds the tmux query of one judgment. A server
// that does not answer leaves the pane chain unproven, and the command goes on.
const CommandActorQueryTimeout = 2 * time.Second

// ErrActorAncestryCut marks a walk that stopped at its bound with ancestors
// left unread. Every process it did read is still evidence.
var ErrActorAncestryCut = errors.New("process ancestry cut at its bound")

// ActorSkipIsSilent names the skips whose ambient Pane never looked like an
// Agent Pane: a command run from an ordinary shell or from outside projmux's
// Registry. Every other skip means a live Agent Pane was the ambient anchor
// and a later check failed.
func ActorSkipIsSilent(skip string) bool {
	switch skip {
	case "", ActorSkipAnchorInvalid, ActorSkipPaneUnregistered, ActorSkipCallerNotAgent:
		return true
	}
	return false
}

// ActorProcessPIDs reads pid and its ancestors, nearest first, bounded,
// stopping at pid 1. A read that fails mid-walk returns what was observed so
// far with the error.
func ActorProcessPIDs(pid int) ([]int, error) {
	identities, err := localipc.ProcessAncestry(pid)
	chain := make([]int, len(identities))
	for i := range identities {
		chain[i] = identities[i].PID
	}
	return chain, err
}

// ActorProcessIdentities is the walk a process chain is judged on. A walk that
// ends at its bound returns ErrActorAncestryCut with every process it read.
func ActorProcessIdentities(pid int) ([]metadata.ProcessIdentity, error) {
	chain, ended, err := localipc.ProcessAncestryEnded(pid)
	if err == nil && !ended {
		err = ErrActorAncestryCut
	}
	return chain, err
}

// PaneChainActor is the pane-chain judgment: the Agent and its managed Pane, or
// the token of the check that stopped it. All empty means no ambient Pane.
type PaneChainActor struct {
	AgentUID, PaneUID, Skip string
}

// PaneChainAnchorConfirm is the one server-side step of the pane-chain
// judgment: prove the ambient `%N` is the Registry Pane paneUID on the exact
// server the calling operation addresses, and return that Pane's process id.
// A non-empty second result is a ActorSkip* token.
type PaneChainAnchorConfirm func(ctx context.Context, paneID, paneUID string) (int, string)

// ObservePaneChainActor is the pane-chain judgment creation provenance and
// deletion records share. Its four steps run cheapest first: the ambient `%N`
// read from the unmasked environment, the in-memory Registry round trip, the
// injected server confirmation, and the bounded /proc descent. Only the server
// confirmation differs between callers, because each one proves the Pane on
// its own route. It never fails the operation that asks.
func ObservePaneChainActor(ctx context.Context, lookupEnv func(string) string, processAncestors func() ([]int, error),
	working *metadata.Registry, confirm PaneChainAnchorConfirm,
) PaneChainActor {
	if processAncestors == nil || lookupEnv == nil || working == nil || confirm == nil {
		return PaneChainActor{}
	}
	// The same ambient order the route resolver reads, but on the unmasked
	// environment and with no explicit route anchor: an explicit target masks
	// the ambient Pane for route authority, not for provenance.
	paneID, err := ResolveRuntimeMutationAnchorPane(lookupEnv, "")
	if err != nil {
		return PaneChainActor{Skip: ActorSkipAnchorInvalid}
	}
	if paneID == "" {
		return PaneChainActor{}
	}
	agentUID, paneUID, skip := RegistryPaneActor(working, paneID)
	if skip != "" {
		return PaneChainActor{Skip: skip}
	}
	panePID, skip := confirm(ctx, paneID, paneUID)
	if skip != "" {
		return PaneChainActor{Skip: skip}
	}
	chain, err := processAncestors()
	if !slices.Contains(chain, panePID) {
		if err != nil || len(chain) == 0 {
			return PaneChainActor{Skip: ActorSkipProcessUnobservable}
		}
		return PaneChainActor{Skip: ActorSkipNotPaneDescendant}
	}
	return PaneChainActor{AgentUID: agentUID, PaneUID: paneUID}
}

// RegistryPaneActor is the in-memory half: exactly one live Pane
// Registry-wide carries the ambient runtime id, that Pane is Agent-owned, and
// the owning Agent's status.paneRef names it back.
func RegistryPaneActor(working *metadata.Registry, paneID string) (string, string, string) {
	var match *metadata.Pane
	count := 0
	for i := range working.Panes {
		pane := &working.Panes[i]
		if pane.Status.Activation.RuntimeID != paneID {
			continue
		}
		// Reconcile has run inside this transaction, so a Pane whose uid no
		// live tmux object mirrors carries MissingRuntime here.
		if _, missing := pane.HasCondition(metadata.ConditionMissingRuntime); missing {
			continue
		}
		count++
		match = pane
	}
	switch {
	case count == 0:
		return "", "", ActorSkipPaneUnregistered
	case count > 1:
		return "", "", ActorSkipPaneAmbiguous
	}
	owner := match.Metadata.OwnerRef
	if owner == nil || owner.Kind != metadata.KindAgent || strings.TrimSpace(owner.UID) == "" {
		return "", "", ActorSkipCallerNotAgent
	}
	agent, ok := working.Agent(owner.UID)
	if !ok || agent.Status.PaneRef != match.Metadata.UID {
		return "", "", ActorSkipPaneRefMismatch
	}
	return agent.Metadata.UID, match.Metadata.UID, ""
}

// ActorAnchorConfirm proves the ambient `%N` on route.
//
// The judged operation addresses route; the ambient Pane lives on the server $TMUX
// names. One `display-message -t %N` through route answers with the answering
// server's socket path and pid, the Pane's id, its process id, and its
// mirrored Pane uid. The Pane is confirmed only when that server is exactly
// the $TMUX server (socket path and pid), an explicit `-S` route names that
// same socket, the id round-trips, and the mirrored uid is the Registry Pane
// the in-memory step matched. There is no app-ownership authority on
// such a route to lean on, which is why the uid mirror is part of the proof.
func ActorAnchorConfirm(runner TmuxCommandRunner, route TmuxTransport, lookupEnv func(string) string) PaneChainAnchorConfirm {
	return func(ctx context.Context, paneID, paneUID string) (int, string) {
		if runner == nil || !route.Present() || lookupEnv == nil {
			return 0, ActorSkipServerUnproven
		}
		socketPath, serverPID := inheritedTmuxServer(lookupEnv("TMUX"))
		if socketPath == "" || serverPID == "" {
			return 0, ActorSkipServerUnproven
		}
		if route.Kind == resourcegraph.TransportSocketPath && route.Value != socketPath {
			return 0, ActorSkipServerMismatch
		}
		out, err := (ExplicitTmuxRunner{Runner: runner, Target: route}).Run(ctx, "tmux", "display-message", "-p", "-t", paneID, "-F",
			TmuxRowFormat("#{socket_path}", "#{pid}", "#{pane_id}", "#{pane_pid}", "#{"+tmuxopts.PaneUID+"}"))
		if err != nil {
			return 0, ActorSkipAnchorQueryFailed
		}
		rows := SplitTmuxRows(string(out), 5)
		if len(rows) != 1 {
			return 0, ActorSkipAnchorQueryFailed
		}
		row := rows[0]
		if row[0] != socketPath || row[1] != serverPID {
			return 0, ActorSkipServerMismatch
		}
		if row[2] != paneID || strings.TrimSpace(row[4]) != paneUID {
			return 0, ActorSkipAnchorPaneMismatch
		}
		pid, err := strconv.Atoi(strings.TrimSpace(row[3]))
		if err != nil || pid <= 1 {
			return 0, ActorSkipAnchorQueryFailed
		}
		return pid, ""
	}
}

// inheritedTmuxServer splits $TMUX ("<socket>,<server pid>,<session>") into
// the absolute socket path and server pid, or empty strings.
func inheritedTmuxServer(raw string) (string, string) {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	if len(parts) < 2 {
		return "", ""
	}
	socketPath, serverPID := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if !filepath.IsAbs(socketPath) || filepath.Clean(socketPath) != socketPath || serverPID == "" {
		return "", ""
	}
	return socketPath, serverPID
}

// ObserveCommandActor names the Agent a command was run by, from the evidence
// creation provenance uses and in its order: the pane chain, then the process
// chain. It never fails the operation that asks and never guesses: with no
// proven Agent, the basis says why.
//
// A nil identities leaves the process chain unjudged, so the basis is the pane
// chain's own token.
func ObserveCommandActor(ctx context.Context, lookupEnv func(string) string, processAncestors func() ([]int, error),
	identities func() ([]metadata.ProcessIdentity, error), working *metadata.Registry, confirm PaneChainAnchorConfirm,
) mutations.DeletionActor {
	pane := ObservePaneChainActor(ctx, lookupEnv, processAncestors, working, confirm)
	if pane.AgentUID != "" && pane.PaneUID != "" {
		return mutations.DeletionActor{AgentUID: pane.AgentUID, PaneUID: pane.PaneUID, Basis: metadata.CreatorBasisPaneChain}
	}
	if identities == nil || working == nil {
		return mutations.DeletionActor{Basis: pane.Skip}
	}
	chain, err := identities()
	cut := errors.Is(err, ErrActorAncestryCut)
	if cut {
		err = nil
	}
	agentUID, paneUID, skip := working.ResolveProcessChainActor(chain, err, os.Getuid())
	switch {
	case skip == "" && agentUID != "" && paneUID != "":
		return mutations.DeletionActor{AgentUID: agentUID, PaneUID: paneUID, Basis: metadata.CreatorBasisProcessChain}
	case !ActorSkipIsSilent(pane.Skip):
		// The ambient Pane is an Agent's and a later check failed.
		return mutations.DeletionActor{Basis: pane.Skip}
	case skip != "":
		return mutations.DeletionActor{Basis: string(skip)}
	case err != nil || len(chain) == 0 || cut:
		// Not every ancestor was read.
		return mutations.DeletionActor{Basis: ActorSkipProcessUnobservable}
	}
	return mutations.DeletionActor{Basis: ActorBasisNoAgentAncestor}
}

// CommandActorSources is what a caller is judged on. PID is the process the
// judgment is about. LookupEnv is that process's environment; nil is an empty
// one. The other fields take the production source when nil.
type CommandActorSources struct {
	PID        int
	LookupEnv  func(string) string
	Ancestors  func() ([]int, error)
	Identities func() ([]metadata.ProcessIdentity, error)
	Runner     TmuxCommandRunner
}

// Observe judges the caller. The ambient Pane lives on the server $TMUX names,
// whatever server the command's target is on.
func (s CommandActorSources) Observe(ctx context.Context, registry *metadata.Registry) mutations.DeletionActor {
	if s.LookupEnv == nil {
		s.LookupEnv = func(string) string { return "" }
	}
	if s.Ancestors == nil {
		s.Ancestors = func() ([]int, error) { return ActorProcessPIDs(s.PID) }
	}
	if s.Identities == nil {
		s.Identities = func() ([]metadata.ProcessIdentity, error) { return ActorProcessIdentities(s.PID) }
	}
	if s.Runner == nil {
		s.Runner = tmux.ExecRunner{}
	}
	// A $TMUX that names no server leaves the route absent, hence unproven.
	route, err := resourcegraph.ResolveTransport(resourcegraph.TransportRequest{InheritedTMUX: s.LookupEnv("TMUX")})
	if err != nil {
		route = TmuxTransport{}
	}
	ctx, cancel := context.WithTimeout(ctx, CommandActorQueryTimeout)
	defer cancel()
	return ObserveCommandActor(ctx, s.LookupEnv, s.Ancestors, s.Identities, registry, ActorAnchorConfirm(s.Runner, route, s.LookupEnv))
}
