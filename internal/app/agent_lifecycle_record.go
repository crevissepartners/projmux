package app

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	inttmux "github.com/crevissepartners/projmux/internal/integrations/tmux"
)

// Lifecycle records: a CLI stop, resume, relaunch, or persona restart of an
// Agent appends two lines to <state>/agent-lifecycle-records.jsonl, `requested`
// before it changes anything and `settled` when it is over, saying which Agent
// asked. Only the process the command was typed into records; a detached owner
// that carries the work out does not.
//
// Like a deletion record, the record never feeds back into the operation: one
// that cannot be written costs one stderr line and nothing else.

// actorBasisNoAgentAncestor is the basis of a command whose whole process
// ancestry was read and holds no Agent. It does not say a human ran it: a
// detached daemon looks the same.
const actorBasisNoAgentAncestor = "no-agent-ancestor"

// lifecycleActorQueryTimeout bounds the tmux query of one judgment. A server
// that does not answer leaves the pane chain unproven, and the command goes on.
const lifecycleActorQueryTimeout = 2 * time.Second

// errProcessAncestryCut marks a walk that stopped at its bound with ancestors
// left unread. Every process it did read is still evidence.
var errProcessAncestryCut = errors.New("process ancestry cut at its bound")

// processActorAncestry is the walk an actor is judged on.
func processActorAncestry() ([]coremetadata.ProcessIdentity, error) {
	chain, ended, err := localipc.ProcessAncestryEnded(os.Getpid())
	if err == nil && !ended {
		err = errProcessAncestryCut
	}
	return chain, err
}

// observeCommandActor names the Agent a command was run by, from the evidence
// creation provenance uses and in its order: the pane chain, then the process
// chain. It never fails the operation that asks and never guesses: with no
// proven Agent, the basis says why.
//
// A nil identities leaves the process chain unjudged, so the basis is the pane
// chain's own token.
func observeCommandActor(ctx context.Context, lookupEnv func(string) string, processAncestors func() ([]int, error),
	identities func() ([]coremetadata.ProcessIdentity, error), working *coremetadata.Registry, confirm paneChainAnchorConfirm,
) DeletionActor {
	pane := observePaneChainActor(ctx, lookupEnv, processAncestors, working, confirm)
	if pane.recorded() {
		return DeletionActor{AgentUID: pane.agentUID, PaneUID: pane.paneUID, Basis: coremetadata.CreatorBasisPaneChain}
	}
	if identities == nil || working == nil {
		return DeletionActor{Basis: pane.skip}
	}
	chain, err := identities()
	cut := errors.Is(err, errProcessAncestryCut)
	if cut {
		err = nil
	}
	process := observeProcessChainActor(working, func() ([]coremetadata.ProcessIdentity, error) { return chain, err })
	switch {
	case process.recorded():
		return DeletionActor{AgentUID: process.agentUID, PaneUID: process.paneUID, Basis: process.basis}
	case !creatorSkipIsSilent(pane.skip):
		// The ambient Pane is an Agent's and a later check failed.
		return DeletionActor{Basis: pane.skip}
	case process.skip != "":
		return DeletionActor{Basis: process.skip}
	case err != nil || len(chain) == 0 || cut:
		// Not every ancestor was read.
		return DeletionActor{Basis: creatorSkipProcessUnobservable}
	}
	return DeletionActor{Basis: actorBasisNoAgentAncestor}
}

// agentLifecycle records one operation on one Agent. A nil value records
// nothing.
type agentLifecycle struct {
	command   *agentCommand
	registry  coremetadata.Registry
	record    intmetadata.AgentLifecycleRecord
	stderr    io.Writer
	requested bool
	settled   bool
	// unwritten keeps a second record that cannot be written from adding a
	// second stderr line.
	unwritten bool
}

// agentLifecycleOf prepares the records of operation on agent as registry has
// it, with the reason given for it, empty for none. A Registry with no state
// root has nowhere such a record belongs.
func (c *agentCommand) agentLifecycleOf(operation, reason string, registry coremetadata.Registry, agent coremetadata.Agent, stderr io.Writer) *agentLifecycle {
	if c.store == nil || c.store.stateDir == nil {
		return nil
	}
	return &agentLifecycle{command: c, registry: registry, stderr: stderr, record: intmetadata.AgentLifecycleRecord{
		SchemaVersion: intmetadata.AgentLifecycleRecordSchemaVersion,
		Operation:     operation,
		Via:           intmetadata.AgentLifecycleViaCLI,
		Agent:         intmetadata.AgentLifecycleTarget{UID: agent.Metadata.UID, Name: agent.Metadata.Name},
		Before:        agentLifecycleRun(registry, agent.Metadata.UID),
		Reason:        reason,
	}}
}

// request writes the `requested` line, once, before anything changes.
func (l *agentLifecycle) request() {
	if l == nil || l.requested {
		return
	}
	l.requested = true
	l.record.Actor = l.command.observeLifecycleActor(&l.registry)
	// A missing operation id is reported by the writer.
	l.record.OperationID, _ = newCreateOperationID()
	record := l.record
	record.Phase, record.At = intmetadata.AgentLifecycleRequested, time.Now().UTC()
	l.unwritten = !intmetadata.RecordAgentLifecycle(l.command.store.stateDir, record, l.stderr)
}

// started settles an operation whose start is complete while the command goes
// on to own the Agent: the end of that Agent is not the end of the operation.
func (l *agentLifecycle) started() { l.settle(intmetadata.AgentLifecycleSucceeded) }

// finish settles an operation by the command's own outcome, unless it already
// settled or was never requested.
func (l *agentLifecycle) finish(err error) {
	if err != nil {
		l.settle(intmetadata.AgentLifecycleFailed)
		return
	}
	l.settle(intmetadata.AgentLifecycleSucceeded)
}

func (l *agentLifecycle) settle(result string) {
	if l == nil || !l.requested || l.settled {
		return
	}
	l.settled = true
	record := l.record
	record.Phase, record.At, record.Result = intmetadata.AgentLifecycleSettled, time.Now().UTC(), result
	after := intmetadata.AgentLifecycleRun{}
	if registry, err := l.command.loadRegistry(); err == nil {
		after = agentLifecycleRun(registry, record.Agent.UID)
	}
	record.After = &after
	stderr := l.stderr
	if l.unwritten {
		stderr = nil
	}
	intmetadata.RecordAgentLifecycle(l.command.store.stateDir, record, stderr)
}

// agentLifecycleRun is the Agent's managed Pane and process generation.
func agentLifecycleRun(registry coremetadata.Registry, agentUID string) intmetadata.AgentLifecycleRun {
	var run intmetadata.AgentLifecycleRun
	if agent, ok := registry.Agent(agentUID); ok {
		run.PaneUID = agent.Status.PaneRef
	}
	if run.PaneUID == "" {
		if pane, ambiguous := processResumePane(registry, agentUID); pane != nil && !ambiguous {
			run.PaneUID = pane.Metadata.UID
		}
	}
	if pane, ok := registry.Pane(run.PaneUID); ok && pane.Status.ProcessSession != nil {
		run.Generation = pane.Status.ProcessSession.Binding.Generation
	}
	return run
}

// observeLifecycleActor judges who ran this command.
func (c *agentCommand) observeLifecycleActor(registry *coremetadata.Registry) DeletionActor {
	return lifecycleActorSources{lookupEnv: c.lookupEnv, ancestors: c.processAncestors,
		identities: c.processActorAncestors, runner: c.selfTargetRunner}.observe(registry)
}

// lifecycleActorSources is what a command reads to judge its caller. A nil
// field takes the production source.
type lifecycleActorSources struct {
	lookupEnv  func(string) string
	ancestors  func() ([]int, error)
	identities func() ([]coremetadata.ProcessIdentity, error)
	runner     tmuxCommandRunner
}

// observe judges the caller. The ambient Pane lives on the server $TMUX names,
// whatever server the target is on.
func (s lifecycleActorSources) observe(registry *coremetadata.Registry) DeletionActor {
	lookupEnv, ancestors, identities, runner := s.lookupEnv, s.ancestors, s.identities, s.runner
	if lookupEnv == nil {
		lookupEnv = os.Getenv
	}
	if ancestors == nil {
		ancestors = processAncestry
	}
	if identities == nil {
		identities = processActorAncestry
	}
	if runner == nil {
		runner = inttmux.ExecRunner{}
	}
	confirm := deletionAnchorConfirm(runner, lenientDeletionRoute(deleteSocketFlags{}, lookupEnv), lookupEnv)
	ctx, cancel := context.WithTimeout(context.Background(), lifecycleActorQueryTimeout)
	defer cancel()
	return observeCommandActor(ctx, lookupEnv, ancestors, identities, registry, confirm)
}
