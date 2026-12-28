package diagnostics

import (
	"strconv"
	"strings"
)

// CommandClass is the privacy-safe outcome classification. Only values in the
// static allowlist below can be emitted; paths and unknown argv are discarded.
type CommandClass struct {
	Command       string
	Subcommand    string
	StateChanging bool
}

var commandRules = map[string]commandRule{
	// The second block below names the remaining routes of the CLI route graph
	// (`internal <namespace>` included) for error attribution only. None of
	// them is state-changing, so their successes still write nothing; the same
	// holds for the child subcommands added to rules in this first block.
	// TestEveryCatalogRouteClassifiesItsCommand keeps the table complete.
	"ai":             {subcommands: stringSet("split", "picker", "settings", "status", "notify", "watch-title", "ingest", "integrate", "topic"), changing: stringSet("split", "picker", "settings", "notify", "watch-title", "integrate")},
	"attention":      {subcommands: stringSet("toggle", "clear", "arm", "list", "window"), changing: stringSet("toggle")},
	"attach":         {alwaysChanging: true, subcommands: stringSet("auto", "project")},
	"current":        {alwaysChanging: true},
	"diagnostics":    {subcommands: stringSet("log", "report", "agent-hook")},
	"doctor":         {},
	"focus":          {alwaysChanging: true, subcommands: stringSet("project", "window", "pane")},
	"hook":           {subcommands: stringSet("list", "edit", "validate", "trust", "untrust"), changing: stringSet("edit", "trust", "untrust")},
	"key-broker":     {alwaysChanging: true},
	"kill":           {alwaysChanging: true, subcommands: stringSet("tagged")},
	"notify":         {subcommands: stringSet("push", "list", "ack", "reconcile"), changing: stringSet("push", "ack", "reconcile")},
	"pin":            {subcommands: stringSet("list", "add", "remove", "toggle", "clear"), changing: stringSet("add", "remove", "toggle", "clear")},
	"popup-wait-key": {},
	"preview":        {subcommands: stringSet("cycle-pane", "cycle-window", "select"), changing: stringSet("cycle-pane", "cycle-window", "select")},
	"prune":          {subcommands: stringSet("ephemeral", "agent", "project"), changing: stringSet("ephemeral"), recordedSubcommands: stringSet("session-state")},
	"quit":           {alwaysChanging: true},
	"resources":      {},
	"sessions":       {alwaysChanging: true},
	"session-popup":  {subcommands: stringSet("preview", "open", "cycle-pane", "cycle-window"), changing: stringSet("open", "cycle-pane", "cycle-window")},
	"settings":       {alwaysChanging: true},
	"setup":          {subcommands: stringSet("terminal")},
	"shell":          {alwaysChanging: true},
	"status":         {subcommands: stringSet("git", "project", "usage", "notify", "resources")},
	"statusbar":      {subcommands: stringSet("click", "usage-refresh"), changing: stringSet("click", "usage-refresh")},
	"switch":         {alwaysChanging: true, subcommands: stringSet("toggle-tag", "toggle-pin", "kill", "open", "sidebar-open", "settings", "preview", "cycle-pane", "cycle-window", "sidebar-focus")},
	"tag":            {subcommands: stringSet("list", "toggle", "clear"), changing: stringSet("toggle", "clear")},
	"tmux":           {subcommands: stringSet("hook-trust-prompt", "popup-preview", "popup-switch", "popup-sessions", "popup-toggle", "rebalance-panes", "converge", "rename-pane", "print-config", "print-app-config", "install", "install-app", "apply", "autosave-session-state"), changing: stringSet("hook-trust-prompt", "popup-preview", "popup-switch", "popup-sessions", "popup-toggle", "rebalance-panes", "converge", "rename-pane", "install", "install-app", "apply")},
	"update":         {subcommands: stringSet("status", "check", "apply"), changing: stringSet("apply")},
	"upgrade":        {alwaysChanging: true},
	"usage":          {},
	"version":        {},
	"welcome":        {},
	"window":         {subcommands: stringSet("record", "recent"), changing: stringSet("recent")},

	"agent":           {subcommands: stringSet("guidance", "status", "topic", "stop", "mark-offline", "resume", "relaunch", "instructions", "persona", "turn", "approval", "review", "integrate", "usage", "capabilities", "models", "message", "wait", "question", "sessions")},
	"config":          {subcommands: stringSet("edit", "providers", "accounts", "locale", "agent-questions", "agent-approvals", "agent-host", "agent-idle-sleep", "resources", "ai-default-mode", "statusbar-visibility", "render", "apply")},
	"create":          {subcommands: stringSet("project", "window", "pane", "agent", "notification", "codex", "claude", "antigravity")},
	"delete":          {subcommands: stringSet("project", "window", "pane", "agent", "notification"), aliases: pluralAliases("project", "window", "pane", "agent", "notification")},
	"describe":        {subcommands: stringSet("project", "window", "pane", "agent"), aliases: pluralAliases("project", "window", "pane", "agent")},
	"get":             {subcommands: stringSet("project-candidates", "projects", "windows", "panes", "agents", "runtime", "notifications", "pane"), aliases: map[string]string{"project-candidate": "project-candidates", "project": "projects", "window": "windows", "agent": "agents", "notification": "notifications"}},
	"help":            {},
	"instructions":    {subcommands: stringSet("list", "show", "edit", "set", "delete")},
	"label":           {subcommands: stringSet("project", "window", "pane", "agent"), aliases: pluralAliases("project", "window", "pane", "agent")},
	"notification":    {subcommands: stringSet("ack", "reconcile")},
	"open":            {subcommands: stringSet("project")},
	"persona":         {subcommands: stringSet("list", "show", "edit", "set", "delete")},
	"profile":         {subcommands: stringSet("list", "show", "parse", "preview", "set", "delete")},
	"link-rules":      {subcommands: stringSet("show", "set", "delete"), changing: stringSet("set", "delete")},
	"skill":           {subcommands: stringSet("list", "show", "preview", "set", "delete"), changing: stringSet("set", "delete")},
	"rebind":          {subcommands: stringSet("project")},
	"reconcile":       {subcommands: stringSet("resources", "registry")},
	"rename":          {subcommands: stringSet("project", "window", "pane", "agent"), aliases: pluralAliases("project", "window", "pane", "agent")},
	"runtime":         {subcommands: stringSet("sessions", "diagnostics", "attach", "stop", "tag", "prune")},
	"start":           {subcommands: stringSet("project")},
	"stop":            {subcommands: stringSet("project")},
	"unregister":      {subcommands: stringSet("project"), aliases: pluralAliases("project")},
	"agent-pane":      {internalOnly: true, subcommands: stringSet("launch-default", "picker", "launch-selection")},
	"supervise":       {internalOnly: true},
	"activation-exec": {internalOnly: true},
	// The Claude SessionStart registration hook, its detached helper, and what
	// serves and ends one that handed its sockets over. They are named only so
	// a slow registry.lock.acquisition record carries a command, and none is
	// state-changing.
	"claude-endpoint-register": {internalOnly: true},
	"claude-endpoint-helper":   {internalOnly: true},
	"claude-endpoint-worker":   {internalOnly: true},
	"claude-endpoint-finalize": {internalOnly: true},
	// The remaining machine-invoked routes, named so that a failure of one of
	// them says which command failed.
	"agent-message-release":   {internalOnly: true},
	"agent-question-outbox":   {internalOnly: true},
	"claude-message-boundary": {internalOnly: true},
	"claude-message-reply":    {internalOnly: true},
	"claude-permission-hook":  {internalOnly: true},
	"claude-question-hook":    {internalOnly: true},
	"claude-question-picker":  {internalOnly: true},
	"codex-broker":            {internalOnly: true},
	"install-preflight":       {internalOnly: true},
	"install-replace":         {internalOnly: true},
	"install-residue":         {internalOnly: true},
	"process-agent-launch":    {internalOnly: true},
	"process-agent-owner":     {internalOnly: true},
	"process-host-supervisor": {internalOnly: true},
}

// recordedOnlyCommandRules keeps the classes that retired routes wrote into
// existing logs. They are accepted when an old record is read back, and never
// produced for live argv: the Project snapshot routes that owned them were
// removed, so the same argv is now an unknown command.
var recordedOnlyCommandRules = map[string]commandRule{
	"session-state": {subcommands: stringSet("status", "save", "delete", "restore", "preview", "popup")},
}

type commandRule struct {
	alwaysChanging bool
	// internalOnly marks a rule that only an `internal <namespace>` route owns.
	// The same word as a top-level argv is an unknown root and stays unnamed;
	// a recorded class, which carries no `internal` prefix, still reads back.
	internalOnly bool
	subcommands  map[string]struct{}
	changing     map[string]struct{}
	// recordedSubcommands are retired subcommands accepted only when an old
	// record is read back.
	recordedSubcommands map[string]struct{}
	// aliases maps a route alias token onto its canonical child name. Dispatch
	// normalizes the alias before the handler runs, so recording the canonical
	// name keeps one operation under one subcommand in the journal.
	aliases map[string]string
}

// pluralAliases maps the plural spelling of each canonical singular child onto
// that child, mirroring the resource verbs' route aliases.
func pluralAliases(names ...string) map[string]string {
	out := make(map[string]string, len(names))
	for _, name := range names {
		out[name+"s"] = name
	}
	return out
}

// internalNamespaceToken is the hidden CLI namespace that owns machine-invoked
// plumbing (`internal statusbar click`, `internal tmux rebalance-panes`, ...).
const internalNamespaceToken = "internal"

// internalNamespaceAliases maps an `internal` sub-namespace onto the top-level
// classification rule that already owns it. Only the sub-namespace whose name
// differs from its current top-level spelling needs an entry.
var internalNamespaceAliases = map[string]string{"agent-hook": "ai"}

// stripInternalNamespace rewrites `internal <namespace> ...` onto the current
// top-level spelling the namespace aliases.
//
// The internal namespace is a pure relocation: `internal statusbar click` and
// `statusbar click` reach the same handler with the same side effects, so they
// must also produce the same privacy-safe classification. Classifying the
// relocated spelling separately would split one operation across two command
// names in the journal and would silently drop the state-changing verdict for
// every plumbing route the moment generated config moved onto the new
// spelling.
//
// An `internal` invocation with no namespace, or with an unknown one, yields
// nil, which classifies as the empty (unrecorded) class exactly like any other
// unknown argv.
func stripInternalNamespace(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	namespace := strings.TrimSpace(args[0])
	if alias, ok := internalNamespaceAliases[namespace]; ok {
		return append([]string{alias}, args[1:]...)
	}
	return append([]string{namespace}, args[1:]...)
}

// Classify discards every non-allowlisted argv value. It may inspect known
// flags to decide whether a command mutates state, but it never returns them.
//
// It does not know the CLI help boundary: Store.Classify applies that verdict.
// directHelpIntent only adds the help spellings the boundary leaves to
// handlers or declines.
func Classify(args []string) CommandClass {
	return classify(args, false)
}

// Classify is the package Classify with the CLI help boundary's verdict, which
// this Store carries in HelpRequested. When the boundary answers the raw argv as
// help, no handler runs, so the class keeps its command and subcommand but is
// never state-changing, whatever flags precede the help flag
// (`update apply --yes --help`). The check runs on the argv exactly as the
// boundary sees it, before compatibility or internal-namespace rewriting.
// A nil Store or nil HelpRequested applies no help correction.
func (s *Store) Classify(args []string) CommandClass {
	class := Classify(args)
	if s != nil && s.HelpRequested != nil && s.HelpRequested(args) {
		class.StateChanging = false
	}
	return class
}

// classifyRecorded is Classify for a command class read back from an existing
// log. It also accepts the classes of retired routes, so historical records
// stay readable after the route is gone.
func classifyRecorded(args []string) CommandClass {
	return classify(args, true)
}

func classify(args []string, recorded bool) CommandClass {
	if len(args) == 0 {
		return CommandClass{}
	}
	args = normalizeCanonicalCompatibility(args)
	internal := strings.TrimSpace(args[0]) == internalNamespaceToken
	if internal {
		args = stripInternalNamespace(args[1:])
		if len(args) == 0 {
			return CommandClass{}
		}
	}
	command := strings.TrimSpace(args[0])
	if command == "--version" || command == "-version" {
		command = "version"
	}
	rule, ok := commandRules[command]
	if !ok && recorded {
		rule, ok = recordedOnlyCommandRules[command]
	}
	if !ok || (rule.internalOnly && !internal && !recorded) {
		return CommandClass{}
	}
	out := CommandClass{Command: command, StateChanging: rule.alwaysChanging}
	if len(args) > 1 {
		candidate := strings.TrimSpace(args[1])
		if canonical, ok := rule.aliases[candidate]; ok {
			candidate = canonical
		}
		if _, ok := rule.subcommands[candidate]; ok {
			out.Subcommand = candidate
			_, out.StateChanging = rule.changing[candidate]
			out.StateChanging = out.StateChanging || rule.alwaysChanging
		} else if _, ok := rule.recordedSubcommands[candidate]; ok && recorded {
			out.Subcommand = candidate
		}
	}
	// A direct help intent is never a mutation. Classify applies the boundary's
	// own verdict on top; this covers what the boundary does not answer.
	if directHelpIntent(args[1:]) {
		out.StateChanging = false
		return out
	}
	if command == "setup" && out.Subcommand == "terminal" {
		out.StateChanging = boolFlagEnabled(args[2:], "apply")
	}
	// Generated lifecycle hooks invoke this hidden convergence route
	// automatically. Successful automatic work is zero-volume in the top-level
	// journal; failures still pass through RecordOutcome's error branch. Keep
	// the non-internal spelling state-changing so this exception cannot suppress
	// an operator-invoked mutation.
	if internal && command == "tmux" && out.Subcommand == "converge" {
		out.StateChanging = false
	}
	if command == "ai" && out.Subcommand == "topic" && len(args) > 2 {
		out.StateChanging = args[2] == "set" || args[2] == "clear"
	}
	if command == "ai" && out.Subcommand == "status" && len(args) > 2 {
		out.StateChanging = args[2] == "set"
	}
	if command == "ai" && out.Subcommand == "integrate" && len(args) > 2 && isAIIntegrationProvider(args[2]) {
		out.StateChanging = !boolFlagEnabled(args[3:], "dry-run")
	}
	if command == "update" && out.Subcommand == "check" {
		out.StateChanging = true // refreshes the local update cache
	}
	if command == "update" && out.Subcommand == "apply" && boolFlagEnabled(args[2:], "dry-run") {
		out.StateChanging = false
	}
	if command == "upgrade" && boolFlagEnabled(args[1:], "dry-run") {
		out.StateChanging = false
	}
	if command == "welcome" {
		out.StateChanging = boolFlagEnabled(args[1:], "popup") || boolFlagEnabled(args[1:], "force")
	}
	return out
}

// normalizeCanonicalCompatibility maps canonical namespace wrappers onto the
// established privacy-safe class that owns their leaf handler. It never copies
// caller-supplied values into the result.
func normalizeCanonicalCompatibility(args []string) []string {
	if len(args) < 2 {
		return args
	}
	switch args[0] {
	case "pin":
		if args[1] == "project" {
			return append([]string{"pin"}, args[2:]...)
		}
	case "runtime":
		switch args[1] {
		case "sessions":
			return append([]string{"sessions"}, args[2:]...)
		case "attach":
			return append([]string{"attach", "auto"}, args[2:]...)
		case "stop":
			return append([]string{"kill", "tagged"}, args[2:]...)
		case "tag":
			return append([]string{"tag"}, args[2:]...)
		case "prune":
			return append([]string{"prune", "ephemeral"}, args[2:]...)
		}
	case "notification":
		if args[1] == "ack" || args[1] == "reconcile" {
			return append([]string{"notify", args[1]}, args[2:]...)
		}
	case "create":
		if args[1] == "notification" {
			return append([]string{"notify", "push"}, args[2:]...)
		}
	}
	return args
}

// directHelpIntent reports whether the arguments after the top-level command
// express a direct help intent the CLI help boundary does not answer itself.
//
// The boundary (cli.HelpRequested, applied by Store.Classify) owns every help flag
// under a route graph root, wherever it sits before `--`. This scan is the
// conservative fallback for the rest: the bare `help` word that handlers
// answer (`settings help`, `update help extra`) and help
// flags under roots outside the route graph (retired roots, `--version`),
// which the boundary declines.
//
// The scan walks positional subcommand words so nested help is recognized
// (`ai settings --help`, `ai topic set --help`), and stops at the first
// flag-looking token: outside the boundary a token after a flag can be that
// flag's value, and misreading a value as help would suppress a real mutation
// record (for example `upgrade --ref --help`, whose retired root the boundary
// does not resolve). It also stops at a bare `--`, which begins payload.
//
// The bare `help` word counts only in the first position. Later on it can be a
// real positional value — `pin add help` pins a directory named "help" — so
// treating it as help there would hide an actual mutation.
func directHelpIntent(args []string) bool {
	for i, arg := range args {
		arg = strings.TrimSpace(arg)
		switch {
		case arg == "--":
			return false
		case i == 0 && arg == "help":
			return true
		case strings.HasPrefix(arg, "-"):
			return isHelpFlagArg(arg)
		}
	}
	return false
}

// isHelpFlagArg reports whether arg is a flag-form help request.
//
// Matching is name-level and mirrors the flag package: strip one or two leading
// dashes, take the part before the first `=`, and compare against `h`/`help`.
// The flag package returns flag.ErrHelp for every such spelling regardless of
// any value, and the CLI help boundary answers all of them with exit 0, so none
// of them may be scored as a state change. Missing a spelling here records a
// phantom state-changing success row for a mutation that never ran. The same
// holds for a help flag after other flags (`update apply --yes --help`), which
// is why Classify takes the boundary's verdict instead of relying on this scan.
func isHelpFlagArg(arg string) bool {
	if !strings.HasPrefix(arg, "-") {
		return false
	}
	name := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
	name, _, _ = strings.Cut(name, "=")
	return name == "h" || name == "help"
}

func isAIIntegrationProvider(arg string) bool {
	switch strings.TrimSpace(arg) {
	case "codex", "claude", "antigravity", "tmux-bell":
		return true
	default:
		return false
	}
}

// boolFlagEnabled mirrors the standard flag package's accepted one- and
// two-dash boolean forms and last-value-wins behavior. Invalid values lead to
// a command error, which is recorded regardless of this success classifier.
func boolFlagEnabled(args []string, name string) bool {
	enabled := false
	for _, arg := range args {
		trimmed := strings.TrimPrefix(arg, "-")
		if trimmed == arg {
			continue
		}
		trimmed = strings.TrimPrefix(trimmed, "-")
		if trimmed == name {
			enabled = true
			continue
		}
		value, ok := strings.CutPrefix(trimmed, name+"=")
		if !ok {
			continue
		}
		parsed, err := strconv.ParseBool(value)
		if err == nil {
			enabled = parsed
		}
	}
	return enabled
}
