package app

import (
	"io"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/crevissepartners/projmux/internal/app/hookcmd"
	"github.com/crevissepartners/projmux/internal/app/personacmd"
	"github.com/crevissepartners/projmux/internal/app/pincmd"
	"github.com/crevissepartners/projmux/internal/app/setupcmd"
	"github.com/crevissepartners/projmux/internal/app/updatecmd"
	"github.com/crevissepartners/projmux/internal/app/usagecmd"
	"github.com/crevissepartners/projmux/internal/cli"
	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/hooks"
	inttmux "github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/internal/version"
)

// legacyHookMigrationOnce ensures the best-effort declarative migration only
// runs once per process invocation. Settings UI entry points still trigger
// migration directly so users who never set PROJMUX_CWD still see the
// converted entries.
var legacyHookMigrationOnce sync.Once

// lifecycleMutationSurfaceInventory is the maintained Phase 2 production
// inventory. Each entry names an explicit CLI route that reaches a shared
// recorder-backed session/apply mutation; automatic hooks and read-only probes
// are intentionally absent.
var lifecycleMutationSurfaceInventory = []string{
	"runtime attach",
	"runtime stop",
	"runtime sessions open/kill",
	"switch create/restore/open/kill",
	"internal tmux apply",
	"internal session-popup open",
	"window recent",
	"runtime prune",
	"internal focus switch-client",
	"shell open-app",
	"popup-toggle cancel restore",
}

func runLegacyHookMigrations() {
	legacyHookMigrationOnce.Do(func() {
		// Project migration only fires when PROJMUX_CWD is set; otherwise
		// the caller invoked projmux outside any project context and we
		// have nothing to migrate.
		if cwd := os.Getenv("PROJMUX_CWD"); cwd != "" {
			_, _ = hooks.MigrateProjectLegacyScripts(cwd, "", os.Stderr)
		}
		_, _ = hooks.MigrateGlobalLegacyScripts(os.Getenv, os.UserHomeDir, "", os.Stderr)
	})
}

// Run is the current CLI bootstrap. Feature commands will grow from here.
func Run(args []string, stdout, stderr io.Writer) error {
	return New().Run(args, stdout, stderr)
}

// RunWithLifecycleDiagnostics executes one CLI invocation with the shared
// process recorder used by runtime lifecycle operations.
func RunWithLifecycleDiagnostics(args []string, stdout, stderr io.Writer, recorder *diagnostics.LifecycleRecorder) error {
	if _, handled, err := processCreateSupervisorDomain(args, os.LookupEnv, processCreateSupervisorPipe); handled {
		finish := recorder.BeginCommand()
		if err != nil {
			finish(err)
			return err
		}
		err = (&processHostSupervisorCommand{}).Run(args[2:], stdout, stderr)
		finish(err)
		return err
	}
	if recorder == nil {
		return New().Run(args, stdout, stderr)
	}
	// Every typed Codex broker refusal this process receives is journaled as
	// codex.broker.refusal for as long as the invocation runs.
	defer observeCodexBrokerRefusals(recorder, args)()
	// A native Codex observer an SDK create started and did not find serving
	// is journaled as codex.observer.fallback.
	defer observeCodexObserverFallbacks(recorder, args)()
	return NewWithLifecycleDiagnostics(recorder).Run(args, stdout, stderr)
}

// UsageError marks an error caused by invalid CLI input (parse failure,
// invalid enum, missing required flag). The main entrypoint treats these as
// exit code 2.
type UsageError struct {
	Message string
	// Err preserves the typed refusal without changing the displayed message.
	Err error
}

// Error implements the error interface for UsageError.
func (e *UsageError) Error() string {
	return e.Message
}

// Unwrap returns the refusal cause, if present.
func (e *UsageError) Unwrap() error { return e.Err }

// MetadataUsageError marks this error for the shared usage-error predicate in
// internal/core/metadata. Projecting the app's own error type into that marker
// protocol is what lets one owner decide the question for both layers.
func (e *UsageError) MetadataUsageError() bool { return true }

// usageError builds a UsageError with the supplied message.
func usageError(message string) error {
	return NewUsageError(message)
}

// NewUsageError marks invalid CLI input while preserving its message.
func NewUsageError(message string) error {
	return &UsageError{Message: message}
}

// usageErrorFor preserves cause alongside the CLI message.
func usageErrorFor(message string, cause error) error {
	return &UsageError{Message: message, Err: cause}
}

// flagParseError builds the usage error for a failed Parse of a FlagSet whose
// output is stderr: the flag package has already printed the reason, so the
// entrypoint must not (cli.FlagParseError). A FlagSet with a discarded output
// returns usageError instead, so the entrypoint prints the reason once.
func flagParseError(err error) error {
	return cli.FlagParseError(err)
}

// flagParseReported builds the error for a failed Parse of a hidden
// `internal ...` route's FlagSet whose output is stderr: the flag package has
// already printed the reason, so the entrypoint must not, and the route keeps
// its historical exit 1 (cli.FlagParseReported). A hidden FlagSet with a
// discarded output returns the parse error itself, so the entrypoint prints it.
func flagParseReported(err error) error {
	return cli.FlagParseReported(err)
}

// IsUsageError reports whether err was caused by invalid user input. It is a
// projection of coremetadata.IsUsageError, which owns the judgement; *UsageError
// reaches it through the MetadataUsageError marker above. The app keeps the name
// so CLI callers do not import the metadata package for an exit-code question.
func IsUsageError(err error) bool {
	return coremetadata.IsUsageError(err)
}

// App wires the CLI entrypoints to concrete command handlers.
type App struct {
	lifecycle    *diagnostics.LifecycleRecorder
	agent        *agentCommand
	ai           *aiCommand
	attention    *attentionCommand
	create       *createCommand
	attach       *attachCommand
	config       *configCommand
	delete       *deleteCommand
	describe     *describeCommand
	doctor       *doctorCommand
	diagnostics  *diagnosticsCommand
	focus        *focusCommand
	get          *getCommand
	hook         *hookcmd.Command
	label        *labelCommand
	persona      *personacmd.Command
	instructions *personacmd.Command
	profile      *profileCommand
	linkRules    *linkRulesCommand
	skill        *skillCommand
	internal     *internalCommand
	rebind       *rebindCommand
	reconcile    *resourceReconcileCommand
	rename       *renameCommand
	runtime      *runtimeCommand
	// runtimeDiagnostics is the Runtime diagnostics escape hatch handler, held
	// beside the namespace so the narrow fixtures that rebuild `runtime` can
	// still reach it.
	runtimeDiagnostics *runtimeDiagnosticsCommand
	keyBroker          *keyBrokerCommand
	kill               *killCommand
	notify             *notifyCommand
	notification       *notificationCommand
	// The three Project runtime lifecycle verbs. Each holds the verb it answers
	// to; the shared decision -- resolve one Project, read its session -- lives
	// in the one command type behind them.
	startProject *projectLifecycleCommand
	openProject  *projectLifecycleCommand
	stopProject  *projectLifecycleCommand
	// unregister is the canonical spelling of the Registry-only Project removal
	// that `delete project` keeps reaching under its deprecated name.
	unregister   *unregisterCommand
	pin          *pincmd.Command
	popupWaitKey *popupWaitKeyCommand
	supervise    *superviseCommand
	preview      *previewCommand
	prune        *pruneCommand
	quit         *quitCommand
	resources    *resourceCommand
	sessions     *sessionsCommand
	sessionPopup *sessionPopupCommand
	settings     *settingsCommand
	setup        *setupcmd.Command
	shell        *shellCommand
	status       *statusCommand
	statusbar    *statusbarCommand
	switcher     *switchCommand
	tag          *tagCommand
	tmux         *tmuxCommand
	update       *updatecmd.Command
	usage        *usagecmd.Command
	welcome      *welcomeCommand
	window       *windowCommand
	// lookupEnv and interactiveRunner are the two seams the generated
	// interactive `run-shell` guard needs: the binding's exact-client env and
	// the tmux command that carries a converged failure back to that client.
	// Production leaves them nil and the accessors below install the real ones.
	lookupEnv         func(string) string
	interactiveRunner tmuxRunner

	// questionOutboxRecovery is the startup recovery seam; nil uses the CLI owner.
	questionOutboxRecovery func([]string)
}

func (a *App) envLookup() func(string) string {
	if a.lookupEnv != nil {
		return a.lookupEnv
	}
	return os.Getenv
}

func (a *App) interactiveFeedbackRunner() tmuxRunner {
	if a.interactiveRunner != nil {
		return a.interactiveRunner
	}
	return inttmux.ExecRunner{}
}

// New builds the default application graph.
func New() *App {
	return NewWithLifecycleDiagnostics(nil)
}

// NewWithLifecycleDiagnostics builds the application graph with one recorder
// shared by every Phase 2 lifecycle surface.
func NewWithLifecycleDiagnostics(recorder *diagnostics.LifecycleRecorder) *App {
	notifyFocusDiagnostics := recorder.NotifyFocus()
	aiOperationalDiagnostics := recorder.AI()
	resourceOperationalDiagnostics := recorder.Resource()
	ai := newAICommand()
	ai.notifyDiagnostics = notifyFocusDiagnostics
	ai.operationalDiagnostics = aiOperationalDiagnostics
	ai.producer = newAttentionNotifyProducer(notifyFocusDiagnostics)
	switcher := newSwitchCommand(recorder)
	// Closed-Project startup replays stored Agents through the same
	// provider-launch seam every other Agent route uses. Injecting it here keeps
	// the materializer's constructor free of the AI command graph.
	if topology, ok := switcher.projectTopology.(*registryProjectTopologyMaterializer); ok {
		topology.agents = ai
	}
	// A Project opened fresh through the UI follows the same saved launch
	// default a UI Window create follows: asked before the open prunes
	// anything, filled in before the client handoff. The AI command owns that
	// file, so both halves are injected here rather than constructed inside
	// newSwitchCommand.
	switcher.launchChoose = ai.chooseLaunchDefault
	switcher.launchApply = ai.applyLaunchChoice
	windowCmd := newWindowCommand(recorder)
	recentWindowCmd := windowCmd.recent
	attach := newAttachCommand(recorder)
	kill := newKillCommand(recorder)
	sessions := newSessionsCommand(recorder)
	update := updatecmd.New(resolveExecutablePath, defaultAppSocket)
	quit := newQuitCommand()
	notifyCmd := newNotifyCommand(newDefaultLivePaneLister())
	notifyCmd.diagnostics = notifyFocusDiagnostics
	notificationCmd := newNotificationCommand()
	notificationCmd.notify = notifyCmd
	pruneCmd := newPruneCommand(recorder)
	previewCleaner := newKilledSessionPreviewCleaner()
	cleanupKilledSession := previewCleaner.cleanup
	attach.cleanupKilledSession = cleanupKilledSession
	kill.cleanupKilledSession = cleanupKilledSession
	sessions.cleanupKilledSession = cleanupKilledSession
	switcher.cleanupKilledSession = cleanupKilledSession
	pruneCmd.cleanupKilledSession = cleanupKilledSession
	pruneCmd.reconcileNotify = func() {
		_ = notifyCmd.runReconcileWithOwnership(nil, io.Discard, io.Discard, false)
	}
	initCmd := newInitCommand()
	settingsCmd := newSettingsCommand(ai, switcher, update, quit)
	tmuxCmd := newTmuxCommand(recorder)
	tmuxCmd.ai = ai
	// The public config domain. Each route is a parity alias over the AI or
	// tmux handler that already owns the behavior, so the public spelling is a
	// second door onto one implementation rather than a second implementation.
	configCmd := newConfigCommand()
	configCmd.tmux = tmuxCmd
	configCmd.ai = ai
	attentionCmd := newAttentionCommand()
	attentionCmd.producer = newAttentionNotifyProducer(notifyFocusDiagnostics)
	focusCmd := newFocusCommand(recorder)
	focusCmd.notifyDiagnostics = notifyFocusDiagnostics
	resourcesCmd := newResourceCommand()
	resourcesCmd.diagnostics = resourceOperationalDiagnostics
	// Public resource repair is wired beside the resource command graph rather
	// than lifecycle/AI tmux wiring so those independent seams can rebase cleanly.
	reconcileCmd := newResourceReconcileCommand(tmuxCmd)
	reconcileCmd.historyAppend = appendLiveAgentHistory
	// Explicit topology materialization replays stored Agents, so it consumes
	// the same narrow provider-launch seam `create agent` and `agent resume`
	// hold. There is no second launch builder anywhere in the topology engine.
	reconcileCmd.agents = ai
	reconcileCmd.diagnostics = recorder
	// Canonical verb-to-kind routes. The registry-backed kinds own their own
	// handler; the kinds whose behavior already exists forward raw argv to the
	// current handler, so the canonical spelling is a parity alias rather than a
	// second implementation.
	tagCmd := newTagCommand()
	getCmd := newGetCommand()
	getCmd.notify = notifyCmd
	deleteCmd := newDeleteCommand()
	deleteCmd.notify = notifyCmd
	// The Agent namespace. `create` and `agent` normalize the Agent spellings
	// the `ai` route mixes together; every subcommand except `agent resume`
	// forwards raw argv to the handler that already owns the behavior, so the
	// canonical spelling is a parity alias rather than a second implementation.
	usageCmd := usagecmd.New(nil)
	createCmd := newCreateCommand()
	createCmd.notify = notifyCmd
	// Every create transaction on this graph -- the typed routes, the split UI
	// through ai.panes, the UI new Window, and `agent resume` -- records its
	// create.outcome here. A nil recorder records nothing.
	createCmd.outcomes = recorder.Create()
	// `create agent` consumes the AI command through the narrow provider-launch
	// seam only. There is no raw-argv half left: every create kind is
	// resource-backed, so nothing forwards a split.
	createCmd.agents = ai
	createCmd.resumes = ai
	createCmd.codexNative = defaultCodexNativeThreadController{}
	if paths, pathsErr := config.DefaultPathsFromEnv(); pathsErr == nil {
		// Native routes always use the default daemon endpoint.
		createCmd.codexNative = newCodexNativeThreadController(paths.StateDir)
	}
	ai.codexNative = createCmd.codexNative
	// The Projmux split UI produces canonical create intents and nothing else.
	// This is the edge that retired the legacy split: the saved-default binding,
	// the Alt-7 picker, and the resume picker all reach the same route the typed
	// `create` spellings and the provider direct actions reach, so a pane opened
	// from the UI is a Registry resource on the same terms as one an operator
	// asked for by name.
	ai.panes = createCmd
	// The UI new Window commits the operator's answer -- an Agent included --
	// in its own one transaction, so it needs the same wired launcher, resume
	// launcher and Codex native controller the split reaches through ai.panes.
	// newTmuxCommand's default producer has none and refuses every Agent answer.
	tmuxCmd.windowCreate = createCmd.createWindowFromIntent
	agentCmd := newAgentCommand()
	agentCmd.processRuntime = createCmd.processRuntime
	focusCmd.processRuntime = createCmd.processRuntime
	agentCmd.ai = ai
	agentCmd.usage = usageCmd
	// An accepted send from a caller outside its Claude source Agent's
	// registered process records one agent.message.foreign-source here.
	agentCmd.messageDiagnostics = recorder.AgentMessage()
	// `agent resume` materializes its new managed Pane on the create command's
	// runtime -- the same transaction order, ledger, rollback, and detached
	// materializer -- while keeping its own launch seam, which can only build a
	// provider *resume* argv. Sharing the plumbing and not the launch is what
	// keeps the two verbs one implementation of "make a managed pane" and two
	// implementations of "which conversation does it join".
	agentCmd.rebind = newAgentRebinder(createCmd, ai)
	// `agent persona` stops a Running Agent through the shipped `delete pane`
	// route and brings it back through the rebinder above.
	agentCmd.paneDelete = deleteCmd
	agentCmd.focus = focusCmd
	runtimeDiagnosticsCmd := newRuntimeDiagnosticsCommand(tmuxCmd.runner)
	runtimeDiagnosticsCmd.focus = focusCmd
	runtimeDiagnosticsCmd.attach = attach
	runtimeDiagnosticsCmd.inspect = resourcesCmd
	getCmd.runtimeDiag = runtimeDiagnosticsCmd.reader
	getCmd.reads = runtimeResourceReadLookup(runtimeDiagnosticsCmd.reader)
	describeCmd := newDescribeCommand()
	describeCmd.reads = runtimeResourceReadLookup(runtimeDiagnosticsCmd.reader)
	runtimeCmd := newRuntimeCommand()
	runtimeCmd.sessions = sessions
	runtimeCmd.diagnostics = runtimeDiagnosticsCmd
	runtimeCmd.attach = attach
	runtimeCmd.kill = kill
	runtimeCmd.tag = tagCmd
	runtimeCmd.prune = pruneCmd
	attach.switcher = switcher
	// The Registry-first primary navigation forwards every action to the route
	// that already owns it: focus moves a client, `attach project` is the one
	// route that materializes an offline Project, `agent resume` is the one that
	// revives an Agent, and the Runtime surface is the escape hatch. Nothing
	// here is a second implementation of a shipped behavior.
	if switcher.navigation != nil {
		switcher.navigation.focus = focusCmd
		switcher.navigation.attach = attach
		switcher.navigation.agent = agentCmd
		switcher.navigation.runtime = runtimeCmd
	}
	sessions.navigation = newRegistryNavigationReader(tmuxCmd.runner)
	sessions.runtime = runtimeCmd
	recentWindowCmd.navigation = newRegistryNavigationReader(tmuxCmd.runner)
	recentWindowCmd.runtime = runtimeCmd
	// The hidden internal plumbing namespace. Every entry is an alias over the
	// handler that already owns the behavior, so the generated tmux config can
	// move onto the canonical spellings without a second implementation.
	keyBrokerCmd := newKeyBrokerCommand()
	popupWaitKeyCmd := newPopupWaitKeyCommand()
	superviseCmd := newSuperviseCommand(aiOperationalDiagnostics)
	activationExecCmd := newActivationExecCommand()
	previewCmd := newPreviewCommand()
	sessionPopupCmd := newSessionPopupCommand(recorder)
	statusCmd := newStatusCommand()
	statusbarCmd := newStatusbarCommand()
	internalCmd := newInternalCommand()
	internalCmd.tmux = tmuxCmd
	internalCmd.status = statusCmd
	internalCmd.statusbar = statusbarCmd
	internalCmd.preview = previewCmd
	internalCmd.sessionPopup = sessionPopupCmd
	internalCmd.ai = ai
	internalCmd.focus = focusCmd
	internalCmd.keyBroker = keyBrokerCmd
	internalCmd.popupWaitKey = popupWaitKeyCmd
	internalCmd.supervise = superviseCmd
	internalCmd.processHostSupervisor = &processHostSupervisorCommand{}
	internalCmd.detachedCreate = createCmd
	internalCmd.detachedResume = agentCmd
	internalCmd.activationExec = activationExecCmd
	internalCmd.codexBroker = newCodexBrokerCommand()
	// The Claude registration hook and its helper each record their refusal,
	// the helper's Ready, and its end as agent.claude.registration.
	internalCmd.claudeRegistration = recorder.ClaudeRegistration()
	diagnosticsCmd := newDiagnosticsCommand()
	diagnosticsCmd.ai = ai
	return &App{
		lifecycle:          recorder,
		agent:              agentCmd,
		ai:                 ai,
		attention:          attentionCmd,
		create:             createCmd,
		attach:             attach,
		config:             configCmd,
		delete:             deleteCmd,
		describe:           describeCmd,
		doctor:             newDoctorCommand(),
		diagnostics:        diagnosticsCmd,
		focus:              focusCmd,
		get:                getCmd,
		hook:               newHookCommand(os.UserHomeDir, os.Getenv, os.Getwd, os.Stdin, hookcmd.DefaultEditorRunner),
		label:              newLabelCommand(),
		persona:            newPersonaCommand("persona", os.UserHomeDir, os.Getenv, os.Stdin, hookcmd.DefaultEditorRunner),
		instructions:       newPersonaCommand("instructions", os.UserHomeDir, os.Getenv, os.Stdin, hookcmd.DefaultEditorRunner),
		profile:            newProfileCommand(),
		linkRules:          newLinkRulesCommand(),
		skill:              newSkillCommand(),
		internal:           internalCmd,
		rebind:             newRebindCommand(),
		reconcile:          reconcileCmd,
		rename:             newRenameCommand(),
		runtime:            runtimeCmd,
		runtimeDiagnostics: runtimeDiagnosticsCmd,
		keyBroker:          keyBrokerCmd,
		kill:               kill,
		notify:             notifyCmd,
		notification:       notificationCmd,
		startProject:       newProjectLifecycleCommand(projectLifecycleStart, switcher),
		openProject:        newProjectLifecycleCommand(projectLifecycleOpen, switcher),
		stopProject:        newProjectLifecycleCommand(projectLifecycleStop, switcher),
		unregister:         &unregisterCommand{delete: deleteCmd},
		pin:                pincmd.New(loadResourceRegistry),
		popupWaitKey:       popupWaitKeyCmd,
		supervise:          superviseCmd,
		preview:            previewCmd,
		prune:              pruneCmd,
		quit:               quit,
		resources:          resourcesCmd,
		sessions:           sessions,
		sessionPopup:       sessionPopupCmd,
		settings:           settingsCmd,
		setup:              newSetupCommand(initCmd),
		shell:              newShellCommand(update, recorder),
		status:             statusCmd,
		statusbar:          statusbarCmd,
		switcher:           switcher,
		tag:                tagCmd,
		tmux:               tmuxCmd,
		update:             update,
		usage:              usageCmd,
		welcome:            newWelcomeCommand(update),
		window:             windowCmd,
	}
}

func recorderFrom(recorders []*diagnostics.LifecycleRecorder) *diagnostics.LifecycleRecorder {
	if len(recorders) == 0 {
		return nil
	}
	return recorders[0]
}

func lifecycleOpenOperation(lookupEnv func(string) string) func() diagnostics.Operation {
	return func() diagnostics.Operation {
		if lookupEnv != nil && strings.TrimSpace(lookupEnv("TMUX")) != "" {
			return diagnostics.OperationSessionSwitch
		}
		return diagnostics.OperationSessionAttach
	}
}

// rawArgvCommand is the shared shape of every existing command handler. Phase 0
// bridges forward raw argv to these handlers without reinterpreting it.
type rawArgvCommand interface {
	Run(args []string, stdout, stderr io.Writer) error
}

// routeHandlers binds every manifest route token to its existing handler. The
// map is the single wiring point between the Cobra route catalog and the
// current command graph; `help` and `version` are owned by the root policy.
func (a *App) routeHandlers() map[string]cli.Handler {
	internal := a.internal
	if internal == nil {
		// Small focused tests construct partial App values. Keep the canonical
		// internal namespace usable in those fixtures without restoring any
		// retired top-level handler.
		internal = &internalCommand{
			tmux: a.tmux, status: a.status, statusbar: a.statusbar,
			preview: a.preview, sessionPopup: a.sessionPopup, ai: a.ai,
			focus: a.focus, keyBroker: a.keyBroker, popupWaitKey: a.popupWaitKey,
			supervise: a.supervise, activationExec: newActivationExecCommand(),
			codexBroker: newCodexBrokerCommand(),
		}
	}
	runtime := a.runtime
	if runtime == nil {
		// Focused handler tests predate the runtime namespace and wire only the
		// leaf under test. Preserve those narrow fixtures through the canonical
		// namespace without reviving a retired top-level spelling.
		runtime = &runtimeCommand{
			sessions: a.sessions, attach: a.attach, kill: a.kill,
			tag: a.tag, prune: a.prune,
			diagnostics: a.runtimeDiagnostics,
		}
	}
	// Focused handler tests construct partial App values. The Project lifecycle
	// verbs and the canonical unregister spelling are reconstructed from the
	// wiring they need rather than left nil, so a narrow fixture reaches a real
	// refusal instead of a nil dereference.
	startProject, openProject, stopProject := a.startProject, a.openProject, a.stopProject
	if startProject == nil {
		startProject = newProjectLifecycleCommand(projectLifecycleStart, a.switcher)
	}
	if openProject == nil {
		openProject = newProjectLifecycleCommand(projectLifecycleOpen, a.switcher)
	}
	if stopProject == nil {
		stopProject = newProjectLifecycleCommand(projectLifecycleStop, a.switcher)
	}
	unregister := a.unregister
	if unregister == nil {
		unregister = &unregisterCommand{delete: a.delete}
	}
	commands := map[string]rawArgvCommand{
		"agent":     a.agent,
		"create":    a.create,
		"attention": a.attention,
		"attach": legacyRouteGate{
			name: "attach", target: a.attach, allowedFirst: []string{"project"},
			replacement: func([]string) string { return "`projmux runtime attach ...`" },
		},
		"config":      a.config,
		"delete":      a.delete,
		"describe":    a.describe,
		"doctor":      a.doctor,
		"diagnostics": a.diagnostics,
		"focus": legacyRouteGate{
			name: "focus", target: a.focus, allowedFirst: focusKinds,
			replacement: func([]string) string { return "`projmux focus project|window|pane ...`" },
		},
		"get":   a.get,
		"hook":  a.hook,
		"label": a.label,
		// The hidden internal plumbing namespace. It aliases the machine-invoked
		// routes below so generated tmux config, tmux hooks, and popup payloads
		// can emit one namespace instead of eight top-level tokens.
		"internal":     internal,
		"notification": a.notification,
		"persona":      a.persona,
		"instructions": a.instructions,
		"profile":      a.profile,
		"link-rules":   a.linkRules,
		"skill":        a.skill,
		"pin": legacyRouteGate{
			name: "pin", target: a.pin, allowedFirst: []string{"project"},
			replacement: func([]string) string { return "`projmux pin project ...`" },
		},
		"prune": legacyRouteGate{
			name: "prune", target: a.prune, allowedFirst: []string{"agent", "project"},
			replacement: pruneReplacement,
		},
		"open":       openProject,
		"quit":       a.quit,
		"rebind":     a.rebind,
		"reconcile":  a.reconcile,
		"rename":     a.rename,
		"resources":  a.resources,
		"runtime":    runtime,
		"settings":   a.settings,
		"setup":      a.setup,
		"shell":      a.shell,
		"start":      startProject,
		"stop":       stopProject,
		"switch":     a.switcher,
		"unregister": unregister,
		"update":     a.update,
		"welcome":    a.welcome,
		"window":     a.window,
	}
	handlers := make(map[string]cli.Handler, len(commands))
	for token, command := range commands {
		handlers[token] = command.Run
	}
	return handlers
}

// Run dispatches one CLI invocation.
//
// A generated interactive `run-shell` producer is dispatched through the
// output-channel guard instead: tmux paints a foreground job's stdout, stderr,
// and non-zero exit as a view-mode screen over the pane the operator is working
// in, so those three channels are consumed here and the result converges on the
// exact client. Every other invocation -- the public CLI included -- keeps its
// writers, its exit code, and its output byte for byte.
//
// The guard wraps dispatch rather than replacing its error: execute still
// records the real outcome on the lifecycle recorder, and only what reaches
// tmux changes.
func (a *App) Run(args []string, stdout, stderr io.Writer) error {
	route, client, guarded := matchInteractiveRunShellRoute(args, a.envLookup())
	if !guarded {
		return a.execute(args, stdout, stderr)
	}
	return runGuardedInteractiveRoute(a.interactiveFeedbackRunner(), route, client, func(stdout, stderr io.Writer) error {
		return a.execute(args, stdout, stderr)
	})
}

// execute dispatches the configured application commands through the Cobra root.
func (a *App) execute(args []string, stdout, stderr io.Writer) (err error) {
	if routed, ok := claudeDialoguePrefixArgs(os.Args[0], os.Getenv(internalClaudeDialogueProfileEnv), args); ok {
		args = routed
	}

	if a.lifecycle != nil {
		finish := a.lifecycle.BeginCommand()
		defer func() { finish(err) }()
	}
	args = normalizeLegacyUpdaterHandoff(args)
	defer func() {
		if err == nil && !cli.HelpRequested(args) && questionOutboxRecoveryRequested(args) {
			if a.questionOutboxRecovery != nil {
				a.questionOutboxRecovery(args)
			} else {
				recoverQuestionOutbox(args)
			}
		}
	}()
	// Doctor, explicit support-report collection, and every help invocation are
	// strict source-read-only boundaries. In particular, they must not trigger
	// the otherwise automatic legacy-hook filesystem migration before dispatch.
	if shouldRunLegacyHookMigrations(args) {
		runLegacyHookMigrations()
	}
	root, buildErr := cli.NewRoot(cli.RootOptions{
		Stdout:        stdout,
		Stderr:        stderr,
		Version:       version.String(),
		SchemaVersion: coremetadata.SchemaVersion,
		Handlers:      a.routeHandlers(),
	})
	if buildErr != nil {
		return buildErr
	}
	return root.Execute(args)
}

// normalizeLegacyUpdaterHandoff preserves the post-replacement command emitted
// by the immutable v0.10.1 GitHub Release updater. That updater installs the new
// binary and then invokes it with the exact argv `tmux apply`; routing those two
// tokens through the current public convergence path lets the replacement
// migrate managed producers before it reloads the live server.
//
// This is intentionally a pre-Cobra argv seam rather than a route or handler:
// `tmux` stays absent from the catalog, help, generated reference, and top-level
// handler map. Any other old tmux argv (including extra flags or positional
// arguments) therefore retains the retired root unknown-command contract.
func normalizeLegacyUpdaterHandoff(args []string) []string {
	if slices.Equal(args, []string{"tmux", "apply"}) {
		return []string{"config", "apply"}
	}
	return args
}

func shouldRunLegacyHookMigrations(args []string) bool {
	// An explicit native child owns only its supplied paths, including on
	// malformed admission. It cannot migrate the ambient CLI configuration.
	if _, explicit, _ := NativeObservationStateDir(args); explicit {
		return false
	}
	// Help is a strict read-only boundary: exit 0, no operational error, and
	// no tmux/runtime or filesystem migration access.
	if cli.HelpRequested(args) {
		return false
	}
	if len(args) == 0 || resumeDryRunRequested(args) {
		return false
	}
	// Retired public routes and removed roots are side-effect-free. The old AI
	// root is gone entirely; stale unmanaged producer argv must fail before any
	// automatic migration or other mutation.
	switch args[0] {
	case "profile":
		// Inspection must leave legacy hooks untouched, even on malformed input.
		if len(args) >= 2 && (args[1] == "parse" || args[1] == "preview") {
			return false
		}
	case "ai", "skill":
		// skill touches only provider skill files and its own trash.
		return false
	case "agent":
		if len(args) >= 2 && (args[1] == "capabilities" || args[1] == "models" || args[1] == "message" || args[1] == "question" || args[1] == "sessions" ||
			(args[1] == "approval" && len(args) >= 3 && (args[2] == "list" || args[2] == "answer")) || (args[1] == "resume" && hasClaudeDialogueModeFlag(args[2:]))) {
			return false
		}
	case "create":
		if len(args) >= 2 && hasClaudeDialogueModeFlag(args[2:]) {
			return false
		}
	case "internal":
		// These authentication/lifecycle callbacks are not configuration writers.
		// The per-activation reply-only profile invokes them with the ordinary HOME.
		if len(args) >= 2 && (args[1] == "claude-endpoint-register" || args[1] == "claude-endpoint-helper" || args[1] == claudeEndpointWorkerRoute || args[1] == claudeEndpointFinalizeRoute || (len(args) >= 4 && args[1] == "agent-hook" && args[2] == "ingest" && args[3] == "claude-hook")) {
			return false
		}
		if len(args) >= 2 && (args[1] == "install-preflight" || args[1] == "install-residue" || args[1] == "claude-message-wait" || args[1] == "claude-message-reply" || args[1] == "claude-message-boundary" || args[1] == agentMessageReleaseRoute || args[1] == "agent-question-outbox" || args[1] == "claude-reply-tool" || args[1] == claudeQuestionHookRoute || args[1] == claudePermissionHookRoute || args[1] == claudeQuestionPickerRoute || args[1] == "claude-dialogue-exec" || args[1] == "claude-dialogue-observe") {
			return false
		}
	case "current", "kill", "notify", "sessions", "session-state", "tag", "upgrade", "usage",
		"key-broker", "popup-wait-key", "preview", "session-popup", "status", "statusbar", "tmux":
		return false
	case "attach":
		if len(args) < 2 || args[1] != "project" {
			return false
		}
	case "focus":
		if len(args) < 2 || !slices.Contains(focusKinds, args[1]) {
			return false
		}
	case "pin":
		if len(args) < 2 || args[1] != "project" {
			return false
		}
	case "prune":
		if len(args) < 2 || args[1] != "project" {
			return false
		}
	}
	switch args[0] {
	// Doctor is a read-only diagnostic, and `get`/`describe` are read-only
	// resource resolutions. None of them may trigger the otherwise automatic
	// legacy-hook filesystem migration: a read that resolves nothing must leave
	// zero mutations behind, including this one. The delegating read kind
	// (`get notifications`) therefore skips a pre-dispatch write its current
	// spelling still performs; its stdout, stderr, and exit code are unchanged.
	case "doctor", "get", "describe", "reconcile", "version", "--version", "-version":
		return false
	case "update":
		if len(args) >= 2 && args[1] == "apply" {
			return false
		}
	}
	if len(args) >= 2 && args[0] == "diagnostics" && (args[1] == "report" || args[1] == "agent-hook") {
		return false
	}
	return true
}
