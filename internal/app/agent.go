package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/config"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/persona"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/operatorrequest"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	inttmux "github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/internal/services/questions"
	intpicker "github.com/crevissepartners/projmux/internal/ui/picker"
)

// agentSubcommands is projected from the authoritative provider action catalog.
// capabilities and models are metadata queries, not provider action cells.
var agentSubcommands = append(aiprovider.AgentGroups(), "capabilities", "models", "guidance")

// resumableAgentPhases is the closed set of phases `agent resume` accepts.
var resumableAgentPhases = mutationruntime.ResumableAgentPhases

// agentCommand owns the Agent domain namespace.
//
// The split from the shared verbs is the contract's: creating, reading, and
// deleting an Agent are resource operations and stay with `create`, `get`,
// `describe`, and `delete`, while the state, topic, resume, integration, and
// account-usage workflows are Agent-domain verbs that no CRUD shape describes.
//
// `status` and `topic` are Registry-owned exact-Agent workflows. `integrate`
// and `usage` forward to their existing handlers untouched; provider account
// quota is deliberately not an addressable `usage` resource: there is no
// `get usage`, only this read-only Agent-domain workflow.
//
// `resume` is the one route with logic of its own, because it is the only way
// an existing Agent is ever reused: `create agent` always mints a new uid.
type agentCommand struct {
	guidanceInput io.Reader // nil uses invocation stdin for guidance --file -
	// Set only on a per-call copy by the private typed host-transfer adapter.
	hostTransferContext context.Context
	hostTransferResult  *agentHostTransferResult
	// Set only on a per-call copy by the SDK relaunch adapter: receives the
	// Pane a Codex host-transfer recovery leaves the Agent on.
	codexRecovered func(paneUID string)
	// Set only on a per-call copy that recovers an Agent whose host was lost.
	processResumeHostLost bool
	processIdentity       processIdentityReader

	processRuntime *processPaneRuntime

	ai               rawArgvCommand
	usage            rawArgvCommand
	listCodexModels  func(context.Context) ([]string, error)
	loadRegistry     func() (coremetadata.Registry, error)
	store            *resourceStore
	activeTarget     activeTargetLookup
	mirror           agentMutationMirror
	now              func() time.Time
	resolveWorkspace func(string, coremetadata.Registry, coremetadata.Project, string, string, []string) (coremetadata.AgentWorkspace, error)
	// rebind materializes the new managed Pane of a resumed Agent. It is the
	// only part of this namespace that mutates the registry, and it is held as
	// its own seam so the read-only resolution and phase gate above it stay
	// testable without a runtime.
	rebind                 *agentRebinder
	reviews                agentReviewStarter
	reviewBinding          agentReviewBindingLookup
	reviewTimeout          time.Duration
	controlBinding         agentControlBindingLookup
	controlRoute           func(context.Context) (runtimeMutationRoute, error)
	controlRunner          tmuxCommandRunner
	controlCall            agentControlCaller
	controlPaths           agentControlPathResolver
	controlPicker          agentControlPicker
	controlTimeout         time.Duration
	messageExplicitRelease bool // only the SDK's new eight-argument internal release
	messageStore           agentMessageStore
	messagePaths           agentMessagePaths
	messageNow             func() time.Time
	messageSleep           func(context.Context, time.Duration) error
	messageNewRef          func(string) string
	messageClaude          agentMessageClaudeAdapter
	messageRoute           agentMessageRouteResolver
	// messageCodexContent is the unexported render seam for the Codex
	// coordination turn body. It exists so the content-build failure branch of
	// the native push is reachable in tests; it is not a public surface.
	messageCodexContent func(coremessage.Envelope) (string, error)
	// messageExecutable is the sender's own executable for the Claude push
	// frame pre-check render. Nil means os.Executable.
	messageExecutable func() (string, error)
	// messageRelease launches the detached release of the messages held for
	// one target Agent. Nil launches nothing.
	messageRelease func(string) error
	// messageTranscriptTail reads the bounded tail of a blocked Claude target's
	// recorded transcript for the held-message release, and reports whether
	// the read started after offset 0. Nil reads the file.
	messageTranscriptTail func(string) ([]byte, bool, error)
	// messageDiagnostics records an accepted send whose caller does not
	// descend from its Claude source Agent's registered process. Nil records
	// nothing.
	messageDiagnostics *diagnostics.AgentMessageRecorder
	// messageProcess reads one process identity and its parent for that
	// lineage check, and messageCallerPID names the caller. Nil means
	// localipc.Process and os.Getpid.
	messageProcess   func(int) (coremetadata.ProcessIdentity, int, error)
	messageCallerPID func() int
	focus            rawArgvCommand
	// paneDelete is the `delete` route. `agent persona` closes a Running
	// Agent's managed Pane through it rather than through a tmux call of its
	// own, so the stop is the same one `delete pane` performs.
	paneDelete rawArgvCommand
	// managedPaneLive reports whether the exact live tmux mirror of a Registry
	// Pane uid still exists on the server `delete pane` addressed. `agent
	// persona` asks it only after that stop reports an error, to tell a Pane
	// still running the old provider from one the stop already closed. Nil
	// reads the same exact inventory `delete pane` plans from.
	managedPaneLive func(tmuxTransport, string) (bool, error)
	// personaStore opens the persona store; nil resolves the default paths.
	personaStore func() (persona.Store, error)
	// questionStore opens the AskUserQuestion answer store `agent question`
	// reads and settles; nil refuses.
	questionDispatcher questions.Dispatcher
	questionAsyncStart func() error
	questionStore      func() (*agentquestion.Store, error)
	// questionAnswering reads the central agent-question-answering setting
	// controls admission and list policy; existing waiting delivery survives
	// setting changes. Legacy per-Agent annotations have no effect.
	questionAnswering func() config.AgentQuestionAnswering
	// approvalStore opens the Claude permission request store `agent approval
	// list|answer` reads and settles; nil refuses.
	approvalStore func() (*agentapproval.Store, error)
	// approvalAnswering reads the central agent-approval-answering setting
	// `agent approval answer` requires to be projmux; nil is way 1.
	approvalAnswering func() config.AgentApprovalAnswering
	// lookupEnv reads the ambient tmux Pane that `agent persona` refuses to
	// restart from, and the inherited $TMUX its stop routes through.
	lookupEnv func(string) string
	// processAncestors walks this process's parent chain, and selfTargetRunner
	// issues the one tmux read, for the self target judgment of a restart
	// (invokedFromAgentPane). Nil means processAncestry and the tmux binary.
	processAncestors func() ([]int, error)
	// processActorAncestors is the process-chain half of a lifecycle record's
	// actor. Nil means processActorAncestry.
	processActorAncestors func() ([]coremetadata.ProcessIdentity, error)
	selfTargetRunner      tmuxCommandRunner
	// claudeProjectsDir is the Claude transcript root `agent sessions
	// backfill` scans; nil resolves ${CLAUDE_CONFIG_DIR:-$HOME/.claude}/projects.
	claudeProjectsDir func() (string, error)

	// operatorRequests is the queue of operator messages awaiting approval.
	operatorRequests *operatorrequest.Store
	// operatorGuard judges the caller's lineage. Nil reads the real ancestry.
	operatorGuard func() error
}

func newAgentCommand() *agentCommand {
	command := &agentCommand{
		loadRegistry:     loadResourceRegistry,
		store:            newResourceStore(),
		activeTarget:     defaultActiveTargetLookup(),
		mirror:           defaultAgentMutationMirror(),
		now:              time.Now,
		resolveWorkspace: resolveAgentWorkspaceFor,
		reviews:          defaultCodexReviewStarter{},
		reviewBinding:    defaultAgentReviewBindingLookup(),
		reviewTimeout:    25 * time.Second,
		controlRoute: func(ctx context.Context) (runtimeMutationRoute, error) {
			return resolveExactObjectRuntimeMutationRoute(ctx, inttmux.ExecRunner{}, os.Getenv)
		},
		controlRunner:  inttmux.ExecRunner{},
		controlCall:    callCodexControl,
		controlPaths:   config.DefaultPathsFromEnv,
		controlPicker:  intpicker.NativeRunner{In: os.Stdin, Out: os.Stdout},
		controlTimeout: mutationruntime.AgentControlTimeout,
		messageNow:     time.Now,
		messageSleep:   waitAgentMessagePoll,
		messageNewRef:  newCoordinationRef,
		messageClaude:  liveAgentMessageClaudeAdapter{},
		lookupEnv:      os.Getenv,
		messageRelease: launchAgentMessageRelease,
		questionStore:  defaultAgentQuestionStore,
		// Resolved only by `agent question answer` for an Agent that is not
		// opted in.
		questionAnswering: questionAnswering,
		approvalStore:     defaultAgentApprovalStore,
		approvalAnswering: claudePermissionAnswering,
	}
	if paths, err := config.DefaultPathsFromEnv(); err == nil {
		command.messagePaths = defaultAgentMessagePaths(paths)
		command.messageStore = newAgentMessageStore(paths.StateDir)
		command.operatorRequests = operatorrequest.NewStore(paths.StateDir)
		command.messageRoute = liveAgentMessageRouteResolver{registryPath: command.messagePaths.registryPath}
	}
	return command
}

func (c *agentCommand) clock() time.Time {
	if c == nil || c.now == nil {
		return time.Now()
	}
	return c.now()
}

// Run dispatches one `agent <subcommand>` invocation.
func (c *agentCommand) Run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usageError(fmt.Sprintf("agent requires a subcommand: %s", strings.Join(agentSubcommands, ", ")))
	}
	rest := args[1:]
	switch args[0] {
	case "guidance":
		return c.runGuidance(rest, stdout, stderr)
	case "status":
		return c.runStatus(rest, stdout, stderr)
	case "topic":
		return c.runTopic(rest, stdout, stderr)
	case "integrate":
		return forwardRawArgv(c.ai, "agent integrate", "ai", []string{"integrate"}, rest, stdout, stderr)
	case "usage":
		// No prefix: the canonical spelling accepts exactly the argv the
		// current `usage` route accepts, which is what keeps the two spellings
		// byte-identical.
		return forwardRawArgv(c.usage, "agent usage", "usage", nil, rest, stdout, stderr)
	case "stop":
		return c.runStop(rest, stdout, stderr)
	case "mark-offline":
		return c.runMarkOffline(rest, stdout, stderr)
	case "resume":
		return c.runResume(rest, stdout, stderr)
	case "relaunch":
		return c.runRelaunch(rest, stdout, stderr)
	case "persona":
		return c.runPersona(rest, "persona", stdout, stderr)
	case "instructions":
		return c.runPersona(rest, "instructions", stdout, stderr)
	case "turn":
		return c.runTurn(rest, stdout, stderr)
	case "approval":
		// `list` and `answer` read and settle permission requests without a
		// picker: the Claude requests projmux captured, and a Codex Agent's
		// pending app-server approvals. `review` is the interactive Codex
		// approval picker, unchanged.
		if len(rest) > 0 && (rest[0] == "list" || rest[0] == "answer") {
			return c.runPermissionApproval(rest, stdout, stderr)
		}
		if len(rest) == 0 || rest[0] != "review" {
			return usageError("agent approval requires " + strings.Join(agentApprovalActions, ", "))
		}
		return c.runApproval(rest, stdout, stderr)
	case "review":
		return c.runReview(rest, stdout, stderr)
	case "capabilities":
		return c.runCapabilities(rest, stdout, stderr)
	case "models":
		return c.runModels(rest, stdout, stderr)
	case "message":
		return c.runMessage(rest, stdout, stderr)
	case "wait":
		return c.runWait(rest, stdout, stderr)
	case "question":
		return c.runQuestion(rest, stdout, stderr)
	case "sessions":
		return c.runSessions(rest, stdout, stderr)
	default:
		return usageError(fmt.Sprintf("agent %s is not available; this release implements: %s",
			args[0], strings.Join(agentSubcommands, ", ")))
	}
}

// resumeFlags are the values of the `agent resume` flags.
type resumeFlags struct {
	dialogueReplyOnly *bool
	waitForPeer       *bool
	detach            *bool
	dryRun            *bool
	model             *string
	effort            *string
	reason            *string
}

// registerResumeFlags and splitResumePrompt are how `agent resume` argv is read,
// by the command and by the check that runs before it (parseResumeDryRun). Each
// caller registers the Agent selector and output flags first, where the synopsis
// guard can read their kind.
func registerResumeFlags(fs *flag.FlagSet) resumeFlags {
	var r resumeFlags
	r.dialogueReplyOnly = fs.Bool(claudeDialogueReplyOnlyFlag, false, "claude only: resume this UID into the isolated reply-only activation and record it, so every later resume stays reply-only; qualification required")
	r.model = fs.String("model", "", "claude or codex: model name this resume runs; recorded on the Agent")
	r.effort = fs.String("effort", "", "claude or codex: effort level, recorded on the Agent: "+strings.Join(claudeEffortLevels, "|"))
	r.waitForPeer = fs.Bool("wait-for-peer", false, "process only: claim and wait for a peer first frame")
	r.detach = fs.Bool("detach", false, "process only: resume under an independent owner")
	r.dryRun = fs.Bool("dry-run", false, "process only: report whether this resume would be admitted, without changing anything")
	r.reason = registerReasonFlag(fs)
	return r
}

// splitResumePrompt separates the prompt after an argument terminator that
// follows the Agent reference.
func splitResumePrompt(fs *flag.FlagSet, args []string) (head, prompt []string) {
	if boundary := slices.Index(args, argumentTerminator); boundary > 0 && processResumeHasReference(fs, args[:boundary]) {
		return args[:boundary], args[boundary+1:]
	}
	return args, nil
}

// runResume resolves and gates one Agent resume.
//
// Two properties are the point of this route:
//
//   - It targets exactly one *existing* Agent through the shared selector
//     engine and the declared <resume, Agent> cardinality cell. An ambiguous or
//     unresolvable reference is refused rather than guessed, because rebinding
//     the wrong conversation is worse than doing nothing.
//   - A Running Agent is refused. Resume is not a navigation verb: it never
//     degrades into focusing the Agent's live pane, so an operator who wanted
//     to look at a running Agent gets an error naming `focus pane` instead of a
//     silent client move.
//
// The rebind itself reuses the existing Agent. `create agent` always mints a new
// uid; this route never calls CreateAgent at all, so a resumed Agent keeps its
// uid and its metadata.name by construction rather than by care. The two verbs
// are deliberately not merged: a single verb that mints an identity or reuses
// one depending on runtime state has an unpredictable cardinality, and its worst
// failure mode -- a resume that cannot find its conversation quietly becoming a
// fresh conversation -- is exactly the context loss the separation prevents.
//
// --model and --effort launch this one resume with another model or effort.
// Both are recorded on the Agent by the rebind transaction. Later plain
// resumes re-pass the effort but not the model: the provider's conversation
// keeps its model, and re-passing it would override a `/model` switch made
// inside the session. Both are validated here with create's rules, and only
// for a Claude or Codex Agent.
//
// --dialogue-reply-only resumes a Claude Agent into the reply-only activation
// and records that on the Agent in the rebind transaction. An Agent that
// records it is resumed into it without the flag too (prepareResume), and a
// --model or --effort, which that fixed launch cannot carry, is refused.
//
// --dry-run previews a process resume and writes nothing; see runResumeDryRun.
//
// Every refusal below happens against a read-only registry snapshot, so a failed
// resume opens no transaction, creates no tmux object, and starts no
// conversation of any kind. The one exception is an Agent whose headless Pane row
// was deleted: the row is written back before the process resume runs, so a
// refusal made after the arguments are judged can leave that Offline row.
func (c *agentCommand) runResume(args []string, stdout, stderr io.Writer) (returnErr error) {
	const spelling = "agent resume"

	fs := flag.NewFlagSet(spelling, flag.ContinueOnError)
	fs.SetOutput(stderr)
	setRouteUsage(fs)
	flags := resourceQueryFlags{kind: coremetadata.KindAgent}
	flags.register(fs)
	flags.registerOutput(fs)
	registered := registerResumeFlags(fs)
	dialogueReplyOnly, model, effort := registered.dialogueReplyOnly, registered.model, registered.effort
	waitForPeer, detach, dryRun := registered.waitForPeer, registered.detach, registered.dryRun
	reason := registered.reason
	head, prompt := splitResumePrompt(fs, args)
	refs, err := parseWithPositionals(fs, head)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return flagParseError(err)
	}
	if len(refs) == 0 {
		return usageError(spelling + " requires one Agent reference: <name> or uid:<uid>")
	}
	if len(refs) > 1 {
		return usageError(fmt.Sprintf("%s accepts at most one Agent reference; got %q", spelling, refs[1]))
	}
	flags.addPositionalRef(refs[0])

	registry, err := c.loadRegistry()
	if err != nil {
		return MapMetadataError(err)
	}
	resolution, err := flags.resolve(selector.VerbResume, false, registry)
	if err != nil {
		return MapMetadataError(err)
	}
	match := resolution.Matches[0]
	agent, ok := registry.Agent(match.UID)
	if !ok {
		return fmt.Errorf("%s: resolved uid %q is no longer in the registry", spelling, match.UID)
	}
	if *dryRun {
		if *model != "" || *effort != "" || *dialogueReplyOnly || *waitForPeer || len(prompt) > 0 {
			return usageError("agent resume: --dry-run takes no --model, --effort, --dialogue-reply-only, --wait-for-peer or prompt")
		}
		projected, state := c.deletedProcessPane(registry, agent.Metadata.UID)
		return c.runResumeDryRun(flags, projected, *agent, stdout, state == mutationruntime.DeletedProcessPaneUnproven)
	}
	projected, state := c.deletedProcessPane(registry, agent.Metadata.UID)
	if state == mutationruntime.DeletedProcessPaneUnproven {
		return MapMetadataError(mutationruntime.DeletedProcessPaneRefusal(registry, agent.Metadata.UID))
	}
	// The records carry the Registry as it is, not the row a restore would
	// write back.
	life := c.agentLifecycleOf(intmetadata.AgentLifecycleResume, *reason, registry, *agent, stderr)
	defer func() { life.finish(returnErr) }()
	if state == mutationruntime.DeletedProcessPaneRestorable {
		life.request()
		// Refuse what the arguments alone decide before the row is written back.
		if err := refuseResumeBeforeRestore(flags, projected, agent.Metadata.UID, *model, *effort, *dialogueReplyOnly, *waitForPeer, prompt); err != nil {
			return err
		}
		if registry, err = c.commitDeletedProcessPane(agent.Metadata.UID); err != nil {
			return err
		}
	}
	if agent, ok = registry.Agent(match.UID); !ok {
		return fmt.Errorf("%s: resolved uid %q is no longer in the registry", spelling, match.UID)
	}
	life.request()
	notices := c.lifecycleNotices(fs, prompt)
	notices.started = life.started
	if *detach {
		err := c.runDetachedProcessResume(*agent, flags, *model, *effort, *dialogueReplyOnly, *waitForPeer, prompt, stdout, stderr)
		if err == nil && flags.output != "none" {
			writeAgentLifecyclePromptNotice(stderr, notices.trailingPromptFlag)
		}
		return err
	}
	if *waitForPeer {
		if len(prompt) > 0 || *dialogueReplyOnly {
			return usageError("agent resume: --wait-for-peer cannot be combined with a prompt or --dialogue-reply-only")
		}
		if pane, ambiguous := processResumePane(registry, agent.Metadata.UID); pane == nil || ambiguous {
			return usageError("agent resume: --wait-for-peer requires one retired process Agent")
		}
		return c.runDeferredResumeCLI(*agent, flags, *model, *effort, stdout, stderr, notices)
	}
	return c.resumeResolvedAgent(fs, flags, registry, agent, *model, *effort, *dialogueReplyOnly, prompt, stdout, stderr, notices)
}

func (c *agentCommand) resumeResolvedAgent(fs *flag.FlagSet, flags resourceQueryFlags, registry coremetadata.Registry, agent *coremetadata.Agent, model, effort string, dialogueReplyOnly bool, prompt []string, stdout, stderr io.Writer, notices ...agentLifecycleNotices) error {
	const spelling = "agent resume"
	if processPane, ambiguous := processResumePane(registry, agent.Metadata.UID); processPane != nil || ambiguous {
		if dialogueReplyOnly {
			return usageError("agent resume: process agents do not support --dialogue-reply-only")
		}
		return c.runProcessResumeCLI(*agent, flags, model, effort, prompt, stdout, stderr, notices...)
	}
	outputFlag := ""
	fs.Visit(func(value *flag.Flag) {
		if value.Name == "o" || value.Name == "output" {
			outputFlag = value.Name
		}
	})
	if outputFlag != "" {
		return flagParseError(fmt.Errorf("flag provided but not defined: -%s", outputFlag))
	}
	if len(prompt) > 0 {
		return usageError(fmt.Sprintf("%s accepts at most one Agent reference; got %q", spelling, prompt[0]))
	}
	shared, _, err := mutationruntime.JudgeResumeAgent(mutationruntime.ResumeAgentJudgment{
		ResumeAgentPreparation: mutationruntime.ResumeAgentPreparation{Spelling: spelling, Registry: registry, Agent: agent, ResolveWorkspace: c.resolveWorkspace},
		Model:                  model,
		Effort:                 effort,
		DialogueReplyOnly:      dialogueReplyOnly,
	})
	if err != nil {
		return err
	}
	plan := localAgentResumePlan(shared)
	return c.rebind.rebind(spelling, plan, stdout, stderr)
}

// prepareResume fixes one rebind of agent from the read-only registry: the
// resume plan and the Agent's effective workspace. It reads the registry
// snapshot and checks the real workspace paths, and it writes and launches
// nothing, so `agent persona` can run it against a predicted registry before it
// changes anything.
func (c *agentCommand) prepareResume(spelling string, registry coremetadata.Registry, agent *coremetadata.Agent, retiringProcess ...bool) (agentResumePlan, error) {
	plan, _, err := mutationruntime.PrepareAgentResume(mutationruntime.ResumeAgentPreparation{Spelling: spelling, Registry: registry, Agent: agent, Retiring: retiringProcess, ResolveWorkspace: c.resolveWorkspace})
	if err != nil {
		return agentResumePlan{}, err
	}
	return localAgentResumePlan(plan), nil
}

// A process Agent has no provider TUI; its existing answer stores remain the
// only response surface, independently of tmux's question/approval opt-in.
func processAgentAnswers(registry coremetadata.Registry, agent coremetadata.Agent) bool {
	pane, found := registry.Pane(agent.Status.PaneRef)
	return (agent.Spec.Provider == aiModeClaude || agent.Spec.Provider == aiModeCodex) && found && pane.Metadata.OwnerUID() == agent.Metadata.UID && pane.Spec.Runtime.EffectiveKind() == coremetadata.RuntimeProcess
}
