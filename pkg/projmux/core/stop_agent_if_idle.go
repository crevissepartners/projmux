package core

// AgentIdleBlockerKind is one kind of what a stop would cut or lose. The values
// are the SleepBlockers of `projmux describe agent`.
type AgentIdleBlockerKind string

const (
	// AgentIdleBlockerTurn: a turn is open or its first input is being written.
	AgentIdleBlockerTurn AgentIdleBlockerKind = "turn"
	// AgentIdleBlockerRequest: a permission or a question is unanswered.
	AgentIdleBlockerRequest AgentIdleBlockerKind = "request"
	// AgentIdleBlockerMessage: a message to the Agent, or from its current
	// generation, is not delivered yet.
	AgentIdleBlockerMessage AgentIdleBlockerKind = "message"
	// AgentIdleBlockerBackground: background commands or subagents run.
	AgentIdleBlockerBackground AgentIdleBlockerKind = "background"
	// AgentIdleBlockerWakeup: a wakeup the Agent set for itself, or an active
	// Codex goal, starts its next turn.
	AgentIdleBlockerWakeup AgentIdleBlockerKind = "wakeup"
	// AgentIdleBlockerCron: Claude has scheduled cron jobs. It never ends by
	// itself while a recurring job stands.
	AgentIdleBlockerCron AgentIdleBlockerKind = "cron"
	// AgentIdleBlockerSettings: settings changed while the Agent ran differ from
	// those it was launched with. It never ends by itself.
	AgentIdleBlockerSettings AgentIdleBlockerKind = "settings"
	// AgentIdleBlockerUnknown: something could not be read.
	AgentIdleBlockerUnknown AgentIdleBlockerKind = "unknown"
)

// AgentIdleBlocker is one kind of blocker and how many of it there are.
type AgentIdleBlocker struct {
	Kind  AgentIdleBlockerKind
	Count int
}

// StopAgentIfIdleRequest selects one process Agent as StopAgentRequest does.
//
// Accept names blockers that do not keep the Agent from being stopped. Only the
// two that never end by themselves are allowed, and each loses something when
// the Agent stops:
//   - AgentIdleBlockerCron: no scheduled job of Claude fires while the Agent is
//     stopped, and a one-shot job whose time passes then is lost. Claude brings
//     the jobs of a conversation back only when that conversation is resumed;
//     jobs in the working directory's .claude/scheduled_tasks.json stay there.
//   - AgentIdleBlockerSettings: the model or permission mode of Claude, or the
//     sandbox or approval policy of Codex, changed while the Agent ran is lost.
//     The next start uses the Agent's recorded settings.
//
// An empty Accept lets every blocker keep the Agent.
type StopAgentIfIdleRequest struct {
	Ref, Project, Window string
	Binding              ProcessBinding
	Accept               []AgentIdleBlockerKind
}

// StopAgentIfIdleResult is StopAgentResult and, when the Agent was not idle and
// was left as it was, what kept it. BlockerReason says in fixed words why an
// unknown blocker is there, when the owner gives one.
type StopAgentIfIdleResult struct {
	StopAgentResult
	Blockers      []AgentIdleBlocker
	BlockerReason string
}
