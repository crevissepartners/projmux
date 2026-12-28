package app

import (
	"context"
	"io"
	"os"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/resourcegraph"
	inttmux "github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/internal/services/mutations"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// Deletion records: every explicit deletion that commits its Registry
// transaction appends exactly one JSON line to
// <state>/deletion-records.jsonl, saying what the operator named, what the
// cascade actually removed, which route ran it, and -- when it can be proven
// the same way creation provenance is -- which Agent ran it (observeCommandActor).
//
// The record is written after the commit and never feeds back into the
// deletion: a record that cannot be written costs one stderr line and nothing
// else. Automatic Agent removals use the same writer through the metadata
// integration, with one row per removed Agent and no ambient actor.
//
// The actor is provenance, never authentication. An empty actor does not mean
// a human ran the deletion: a UI route never judges one, and a command run by
// a detached daemon (a Codex app-server command, for one) is never the Agent's.
// With no ambient Pane and no Agent among its ancestors its actor is empty with
// the basis no-agent-ancestor; with an Agent Pane's inherited TMUX/TMUX_PANE but
// a process that does not descend from that Pane, the basis is
// not-pane-descendant.

type deletionVia = mutations.DeletionVia

const deletionRecordsFile = mutations.DeletionRecordsFile
const deletionViaCLI = mutations.DeletionViaCLI
const deletionViaUI = mutations.DeletionViaUI
const deletionViaPrune = mutations.DeletionViaPrune
const deletionOperationUnregisterProject = mutations.DeletionOperationUnregisterProject
const deletionOperationDeleteProject = mutations.DeletionOperationDeleteProject
const deletionOperationPruneAgent = mutations.DeletionOperationPruneAgent
const deletionOperationPruneProject = mutations.DeletionOperationPruneProject

type DeletionRecord = mutations.DeletionRecord
type DeletionActor = mutations.DeletionActor
type DeletionTarget = mutations.DeletionTarget
type DeletionAffected = mutations.DeletionAffected

func newDeletionRecord(operation, id string, via deletionVia, actor DeletionActor, targets []DeletionTarget, affected []DeletionAffected) DeletionRecord {
	return mutations.NewDeletionRecord(operation, id, via, actor, targets, affected)
}

// observeDeletionActor judges the actor against the pre-commit working
// Registry. A UI route is never judged: a human pressed the key, whatever Pane
// the tmux client happens to report.
func observeDeletionActor(ctx context.Context, via deletionVia, lookupEnv func(string) string,
	processAncestors func() ([]int, error), identities func() ([]coremetadata.ProcessIdentity, error),
	runner tmuxCommandRunner, route tmuxTransport, working *coremetadata.Registry,
) DeletionActor {
	if via == deletionViaUI {
		return DeletionActor{}
	}
	return observeCommandActor(ctx, lookupEnv, processAncestors, identities, working,
		deletionAnchorConfirm(runner, route, lookupEnv))
}

// deletionAnchorConfirm proves the ambient `%N` on the deletion's own route.
var deletionAnchorConfirm = mutationruntime.ActorAnchorConfirm

// lenientDeletionRoute resolves the server a route without a live half would
// address, for actor judgment only. A route that cannot be resolved is not an
// error here; it is simply unproven.
func lenientDeletionRoute(flags deleteSocketFlags, lookupEnv func(string) string) tmuxTransport {
	if lookupEnv == nil {
		return tmuxTransport{}
	}
	route, err := resourcegraph.ResolveTransport(resourcegraph.TransportRequest{
		SocketName:    flags.socket,
		SocketPath:    flags.socketPath,
		InheritedTMUX: lookupEnv("TMUX"),
	})
	if err != nil {
		return tmuxTransport{}
	}
	return route
}

// pruneDeletionActor is the deletion record seam the two prune routes share.
// Prune has no socket flags, so its actor is judged on the inherited $TMUX
// server, the same server `prune agent` observes; with no $TMUX the judgment
// honestly ends at anchor-server-unproven.
type pruneDeletionActor struct {
	lookupEnv        func(string) string
	processAncestors func() ([]int, error)
	// processActorAncestors is the process-chain half; nil leaves it unjudged.
	processActorAncestors func() ([]coremetadata.ProcessIdentity, error)
	runner                tmuxCommandRunner
	newOperationID        func() (string, error)
}

func newPruneDeletionActor() pruneDeletionActor {
	return pruneDeletionActor{
		lookupEnv:             os.Getenv,
		processAncestors:      processAncestry,
		processActorAncestors: processActorAncestry,
		runner:                inttmux.ExecRunner{},
		newOperationID:        newCreateOperationID,
	}
}

// observe judges the prune's actor against the pre-commit working Registry.
func (a pruneDeletionActor) observe(working *coremetadata.Registry) DeletionActor {
	route := lenientDeletionRoute(deleteSocketFlags{}, a.lookupEnv)
	return observeDeletionActor(context.Background(), deletionViaPrune, a.lookupEnv, a.processAncestors, a.processActorAncestors, a.runner, route, working)
}

// record appends the committed prune's one line, listing every pruned target.
func (a pruneDeletionActor) record(store *resourceStore, operation string, actor DeletionActor,
	targets []DeletionTarget, affected []DeletionAffected, stderr io.Writer,
) {
	mint := a.newOperationID
	if mint == nil {
		mint = newCreateOperationID
	}
	operationID, _ := mint()
	recordDeletion(store, newDeletionRecord(operation, operationID, deletionViaPrune, actor, targets, affected), stderr)
}

// deletionTargetsOf lists the plan's named targets in plan order.
func deletionTargetsOf(plan deletePlan) []DeletionTarget {
	return mutations.DeletionTargetsOf(mutations.DeletePlan(plan))
}
func deletionAffectedBetween(before, after coremetadata.Registry) []DeletionAffected {
	return mutations.DeletionAffectedBetween(before, after)
}
func recordDeletion(store *resourceStore, record DeletionRecord, stderr io.Writer) {
	if store != nil {
		mutations.RecordDeletion(store.stateDir, record, stderr)
	}
}
