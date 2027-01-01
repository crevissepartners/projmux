package app

import (
	"context"
	"io"
	"os"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// Lifecycle records: a CLI stop, resume, relaunch, or persona restart of an
// Agent appends two lines to <state>/agent-lifecycle-records.jsonl, `requested`
// before it changes anything and `settled` when it is over, saying which Agent
// asked. Only the process the command was typed into records; a detached owner
// that carries the work out does not.
//
// Like a deletion record, the record never feeds back into the operation: one
// that cannot be written costs one stderr line and nothing else.

// lifecycleActorQueryTimeout bounds the tmux query of one judgment.
const lifecycleActorQueryTimeout = mutationruntime.CommandActorQueryTimeout

var (
	errProcessAncestryCut = mutationruntime.ErrActorAncestryCut
	// observeCommandActor names the Agent a command was run by. The judgment is
	// shared with the SDK's ReadCommandActor.
	observeCommandActor = mutationruntime.ObserveCommandActor
)

// processActorAncestry is the walk an actor is judged on.
func processActorAncestry() ([]coremetadata.ProcessIdentity, error) {
	return mutationruntime.ActorProcessIdentities(os.Getpid())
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

// observe judges the caller by the rule the SDK's ReadCommandActor shares.
func (s lifecycleActorSources) observe(registry *coremetadata.Registry) DeletionActor {
	if s.lookupEnv == nil {
		s.lookupEnv = os.Getenv
	}
	return mutationruntime.CommandActorSources{PID: os.Getpid(), LookupEnv: s.lookupEnv, Ancestors: s.ancestors,
		Identities: s.identities, Runner: s.runner}.Observe(context.Background(), registry)
}

// recordMessageWake writes the one `settled` line of a wake that a message
// caused, dated at the start of its provider. The actor is the message's source,
// and nothing of the message's text is kept.
func (claim *deferredProcessClaim) recordMessageWake(message coremessage.Envelope, started time.Time, result processAgentResumeResult) {
	c := claim.command
	if c.store == nil || c.store.stateDir == nil {
		return
	}
	actor := DeletionActor{AgentUID: message.Source.AgentUID, PaneUID: message.Source.PaneUID, Basis: intmetadata.AgentLifecycleBasisMessageSource}
	if message.Operator() {
		actor = DeletionActor{Basis: intmetadata.AgentLifecycleBasisMessageOperator}
	}
	record := intmetadata.AgentLifecycleRecord{
		SchemaVersion: intmetadata.AgentLifecycleRecordSchemaVersion,
		At:            started,
		Phase:         intmetadata.AgentLifecycleSettled,
		Operation:     intmetadata.AgentLifecycleResume,
		Via:           intmetadata.AgentLifecycleViaMessage,
		Actor:         actor,
		Agent:         intmetadata.AgentLifecycleTarget{UID: claim.record.Agent},
		Before:        intmetadata.AgentLifecycleRun{PaneUID: claim.record.Binding.PaneUID, Generation: claim.record.Binding.Generation},
		After:         &intmetadata.AgentLifecycleRun{PaneUID: result.Binding.Pane, Generation: result.Binding.Generation},
		Result:        intmetadata.AgentLifecycleSucceeded,
	}
	// A missing operation id is reported by the writer.
	record.OperationID, _ = newCreateOperationID()
	if c.loadRegistry != nil {
		if registry, err := c.loadRegistry(); err == nil {
			if agent, ok := registry.Agent(claim.record.Agent); ok {
				record.Agent.Name = agent.Metadata.Name
			}
		}
	}
	intmetadata.RecordAgentLifecycle(c.store.stateDir, record, claim.stderr)
}
