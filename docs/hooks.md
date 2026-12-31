# Hooks

projmux runs optional user scripts at selected lifecycle points. Hooks are
the project-agnostic extension point for behavior projmux itself stays out of:
injecting per-session env via `tmux set-environment`, selecting repository
tokens, kicking off a background sync, or sending an initial pane command.

projmux-owned internal tmux hooks such as `pane-focus-in`, `pane-focus-out`,
`after-select-pane`, and `after-kill-pane` are not exposed as user hook events.

## Events

| Event | When it runs | Failure behavior | Stdout behavior |
| --- | --- | --- | --- |
| `pre-create` | Before projmux creates a missing persistent or ephemeral session | Non-zero exit, exec error, or timeout aborts creation | Logged with `[pre-create] ` |
| `post-create` | After projmux creates a brand-new persistent or ephemeral session | Logged and ignored; creation continues[^process-post-create] | Logged with `[post-create] ` |
| `post-attach` | After projmux switches the current tmux client to an existing session/target from inside tmux | Logged and ignored | Logged with `[post-attach] ` |
| `send-noti` | After `projmux create notification` (or the in-process AI notify producer) successfully writes a queue entry | Runs after the queue entry is written; the command waits until the hook exits or is killed at its timeout, and a failure or timeout is only a warning that changes neither the queue entry nor the exit code | Receives JSON on stdin; stdout/stderr are logged with `[send-noti] ` |

[^process-post-create]: Process host post-create failures are returned to the creator as creation failures. See [Process Host Post-Create](#process-host-post-create).

Deferred Phase A candidates remain future work until their behavior can be
specified without exposing projmux's internal tmux hook machinery: pane exit,
window create/rename, and focus-change hook events.

## Where Hooks Live

Global hooks live in the XDG config file:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/config.toml
```

Project-local hooks are discovered from the lifecycle context's `PROJMUX_CWD`:

```text
<repo>/.projmux/config.toml
```

projmux reads `.projmux/config.toml` directly in that directory. It does not
look in parent directories.

For `send-noti`, that directory is resolved as described in
[Send Noti](#send-noti-working-directory): when `PROJMUX_CWD` is not inherited, it is the nearest
`.projmux` or `.git` root above the notifying process's working directory.

File-form hooks from the historical global
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/hooks/<event>` layout and the project
`.projmux/<event>` and `.projmux/hooks/<event>` layouts are no longer executed.
Use declarative `[hooks.<event>] run` entries instead. projmux converts or warns
about these files; see [Troubleshooting](#troubleshooting).

If both a global hook and a project-local hook exist for an event, projmux runs
the global hook first, then the project-local hook.

## Project Config

Repositories may declare hook behavior in `.projmux/config.toml`. projmux
supports only this narrow TOML subset in Phase B:

```toml
[startup]
run = "git status --short"

[hooks.pre-create]
run = "echo checking"

[hooks.post-create]
run = "echo created $PROJMUX_SESSION"

[hooks.post-attach]
run = "echo attached"

[hooks.send-noti]
run = "jq -r '.message' | xargs -I{} send-slack \"{}\""

[env]
FOO = "bar"
```

Only quoted string values are supported. Unknown sections or keys make the
config file invalid for this run. Supported hook events are the public lifecycle
events listed above: `pre-create`, `post-create`, `post-attach`, and
`send-noti`. Internal tmux hook names such as
`after-select-pane` are rejected. Phase C secret interpolation is not
implemented; values are used literally.

`[hooks.<event>] run` executes through `sh -c` with the same timeout, logging,
environment, and failure model for all hook events.

`[hooks.send-noti] run` is the declarative forward path for queue-backed
notifications. It does not replace desktop notifications or the in-app queue;
it runs in parallel after the queue write succeeds so users can fan out to
Slack, webhooks, or custom scripts without changing the built-in notification
path.

`[startup] run` is a direct shorthand for a startup pane command. It is not
executed as shell by the hook runner; the string itself is sent to the new pane.

`[env]` values are added to hook process environments and to newly-created tmux
session environments. For new sessions, projmux passes them to
`tmux new-session` as sorted `-e KEY=VALUE` arguments before the first pane is
created, so the initial shell and `[startup]` command can see them. projmux also
refreshes the tmux session environment with `tmux set-environment -t <session>
KEY VALUE` after creation for later panes. projmux's reserved `PROJMUX_*` hook
variables are appended after `[env]` in hook process environments, so the hook
contract cannot be overridden by project config.

### Removed `[kube]` input

The former `[kube]` section is no longer a product or runtime feature. projmux
does not project Kube-specific hook/session variables and does not rewrite a
legacy file. If a config still contains `[kube]`, every config write stops
before changing the file and reports this exact diagnostic:

```text
legacy [kube] support was removed; manually move context to [env] KUBE_CONTEXT and namespace to [env] KUBE_NAMESPACE, then remove [kube]; original config was not changed
```

Migration is deliberately manual: copy the former `context` value to an
explicit `KUBE_CONTEXT` key under generic `[env]`, and the former `namespace`
value to `KUBE_NAMESPACE`, then remove `[kube]`. Those names are examples, not
special fields—`[env]` preserves any valid user-supplied key verbatim and no
`PROJMUX_KUBE_*` variable is synthesized.

## Trust Model

Global hooks under `$XDG_CONFIG_HOME` are prompt-free.

Project-local executable automation is gated by trust-on-first-use. This
covers `.projmux/config.toml` before projmux runs hooks or applies
startup/session environment settings.
Approving "always"
records the file content hash in:

```text
${XDG_STATE_HOME:-$HOME/.local/state}/projmux/trusted-projects.json
```

The trust key is the absolute repository path and each artifact path is stored
relative to that repository. Each project entry has a
`trusted_at` timestamp and a `files` map of relative paths to SHA-256 hashes.
When file content changes, projmux asks again and shows the old and new
SHA-256 hashes. In non-interactive contexts such as tmux run-shell or CI,
untrusted or changed project-local executable files fail closed with a warning.

Set `PROJMUX_PROJECT_HOOKS=off` to disable project-local hook discovery
entirely. Project-local hooks can also be disabled from `projmux settings`
under Labs. The global hook still runs either way.

## Startup Commands

`[startup] run` applies only to the initial pane created with a new
projmux-managed session. It runs after `post-create` so `post-create` can seed
session-level tmux environment before the startup command is sent. It does not
run when projmux attaches to an existing session or target.

Before sending the startup command, projmux polls tmux `pane_current_command`
for the new pane and waits up to 2 seconds for it to report a shell command. If
no shell appears in that time, the startup command is not sent. This avoids
fixed sleeps as the primary readiness mechanism.

The configured string is sent into the new pane:

```text
tmux send-keys -t <pane-id> <command> Enter
```

An empty `[startup] run` is a no-op.

## Send Noti

`send-noti` fires only after the notify queue write succeeds. The queue entry is
already durable before the hook starts, so a failing or slow hook cannot drop
the notification or block the normal desktop notification flow.

The hook runs with the same default timeout (`5s`) as other hooks. projmux
waits until the hook exits or is killed at that timeout before returning from
`projmux create notification`; a failure or timeout is logged as a warning and
does not change the exit code.

stdin receives one JSON object:

```json
{
  "event": "send-noti",
  "id": "ai:main:%9",
  "type": "ai-reply-ready",
  "agent": "claude",
  "topic": "worker loop",
  "pane": "%9",
  "session": "main",
  "message": "worker loop",
  "metadata": {
    "agent": "claude",
    "category": "response_complete",
    "state": "need"
  },
  "created_at": "2026-05-12T02:03:04Z"
}
```

The hook environment also includes:

| Variable | Description |
| --- | --- |
| `PROJMUX_NOTIFY_ID` | Queue entry id |
| `PROJMUX_NOTIFY_TYPE` | Notification kind (`ai-reply-ready`, `external`, etc.) |
| `PROJMUX_NOTIFY_AGENT` | AI agent label when known |
| `PROJMUX_NOTIFY_TOPIC` | AI topic when known |
| `PROJMUX_NOTIFY_PANE` | Target pane id when known |
| `PROJMUX_NOTIFY_SESSION` | Target tmux session |
| `PROJMUX_NOTIFY_MESSAGE` | Human-readable message text |
| `PROJMUX_NOTIFY_HOOK_DEPTH` | Recursion guard; values `>= 1` suppress nested `send-noti` dispatch |

If a `send-noti` hook itself calls `projmux create notification`, projmux sees
`PROJMUX_NOTIFY_HOOK_DEPTH=1` in the child environment and skips another
`send-noti` hook fire. The queue write itself still succeeds.

### Send Noti Working Directory

The `PROJMUX_CWD` a `send-noti` hook receives is resolved by the projmux
process that queues the notification, whether that is
`projmux create notification` or projmux queuing an AI agent notification, in
this order:

1. If that process's environment has a `PROJMUX_CWD` that is non-empty after
   trimming whitespace, projmux uses the trimmed value as is. It does not walk
   up for markers or check that the directory exists.
2. Otherwise projmux reads its working directory and uses the nearest
   directory, starting at the working directory itself and walking up to the
   filesystem root, that contains a `.projmux` or `.git` entry (file or
   directory).
3. If no such directory exists, projmux uses the working directory itself.
4. If the working directory cannot be read or is empty, the value is empty.

The same value is the hook command's working directory and the only directory
whose `.projmux/config.toml` is read for a project `send-noti` hook; projmux
does not look in its parents. From a subdirectory of a repository, the project
hook therefore comes from the repository root's `.projmux/config.toml`. When
the value is empty, no project config is read and the hook runs in the
dispatching process's working directory.

A `projmux create notification` run from inside another hook inherits that
hook's `PROJMUX_CWD`, so it takes rule 1.

`Settings > Notifications > Delivery sources` surfaces the active Codex,
Claude, Antigravity, and tmux AI notify diagnostics: status, conflicts, config
paths, and copyable CLI install/remove/dry-run commands. It also shows whether
`PROJMUX_NOTIFY_HOOK` overrides the built-in desktop sender. It does not install
or remove external Codex, Claude, Antigravity, or tmux settings.

`PROJMUX_NOTIFY_HOOK` is separate from `[hooks.send-noti]`: it replaces the
desktop sender and receives positional arguments
`summary body urgency app-name tag group icon-path`. That `urgency` value is
the OS notification urgency, not the notify-queue severity. AI approval,
input, selection, and confirmation rows can stay critical in the queue and UI
while the desktop notification hook receives `normal`. Live AI status badges
are a third surface: permission/input-required panes use the action-required
amber-orange status role, response-complete panes use success green, and
in-progress panes use progress yellow. They do not inherit the critical queue
severity, and permission/input status badges do not use red.

## Hook Pane Identity

Every provider hook projmux installs is handed the Pane it belongs to:

```
--pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-}
```

projmux plants that activation envelope on the process it launches in the Pane,
so the value reaches the hook without depending on the tmux environment. That
matters because the process that actually runs a provider hook is often not the
one projmux started in the pane: an app-server can be launched with no `TMUX` and
no `TMUX_PANE` at all, and a hook spawned from it inherits nothing tmux knows.

The argument is resolved against the Registry, never trusted on its own. The
Pane must exist, hold a live runtime handle, and round-trip through the Agent
that owns it. When it does, that Pane is the answer and no other evidence is
consulted — falling through to a working-directory match is exactly how an event
lands on somebody else's Pane. When it does not, the event is not attributed and
`ai-ingest.log` records which step failed.

An app-server shared by several Panes carries no envelope, so the argument
expands to a bare `--pane=`. That is a valid answer meaning "nothing was handed
over". With a valid inherited `TMUX` server receipt, attribution keeps the
established ladder: `TMUX_PANE`, then a working-directory match against that
server's live pane list, then a thread or session id match. Without that receipt,
only a unique conversation already registered to a live Agent/Pane binding can
supply the target. A new session is not attributed merely because it shares a
working directory; missing, ambiguous, stale, or foreign identities are refused.
Nothing about this is provider-specific.

Once attributed, provider-hook state, notification target reads, visibility,
authority reads, and desktop notification markers use the same server route.
An inherited exact socket is preserved. Without it, the existing app route must
prove app ownership and containment of the attributed Pane; there is no default
socket or server-search fallback. This does not make an unmanaged shell provider
managed or change native/process notification authority.

Attribution failures are a closed vocabulary in `projmux diagnostics agent-hook`:
`pane inventory unavailable` (no live pane list could be read), `no matching
pane` (the list was read and nothing matched), `pane registry unavailable`,
`explicit pane is not registered`, `explicit pane has no live runtime`, and
`explicit pane binding is stale`.

## Codex Hooks Engine

`projmux doctor` reports Codex hooks-engine wiring separately from legacy
notify, including unmanaged hooks/conflict details and the relevant
`projmux agent integrate codex` commands.

`projmux internal agent-hook ingest codex-hook` is the conservative core ingest path for Codex
hooks-engine events. It reads a single JSON payload from stdin. The embedded
default install catalog is based on Codex CLI 0.130.0:

For an exact native app-server Agent, this raw hook path is fallback-only. The
pane is marked `pending` before its lifecycle observer starts; `pending`,
`provider-control-plane`, and `invalidating` authority suppress every Codex hook
event before any badge, queue, desktop, or Registry interaction write. Only
after the native epoch is invalidated may `provider-hook` become current and the
table below apply. Existing hook installation and runtime overrides are kept
byte-for-byte. `PermissionRequest` and `Stop` use the same semantic policy as
native lifecycle events unless an explicit raw runtime override exists; that
override regains its existing meaning only in fallback. Catalog defaults are
not semantic overrides.

| Event | Behavior |
| --- | --- |
| `PreToolUse` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `UserPromptSubmit` | marks the matched pane hook-active and sets AI state to thinking/busy; no notify queue entry is pushed |
| `PermissionRequest` | pushes a critical approval row with the tool name and a concise tool/action summary |
| `PostToolUse` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed; while `agent-approval-answering` is `projmux` it also closes the one waiting permission request the terminal answered (see [below](#answering-claude-permission-requests-in-projmux)) |
| `PreCompact` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `PostCompact` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `SessionStart` | marks the matched pane hook-active and writes a quiet ingest diagnostic; for an exact managed initial-task binding it records `pending` startup readiness and opens the separately bounded acknowledgement window, but never acknowledges the task; no notify queue entry is pushed |
| `Stop` | pushes an info Codex completion row |

Codex hook payload parsing accepts the common fields
`hook_event_name`/`event_name`, `thread_id`, `session_id`, `turn_id`, `cwd`,
`transcript_path`, `model`, `tool_name`, nested `tool.name`, `tool_input`, and
`input`. For pane matching, Codex hook ingest uses `thread_id` when available
and falls back to treating `session_id` as the thread identity so existing
`matchAIPane` matching can reuse cached pane metadata.

`projmux agent integrate codex` manages a separate
`~/.codex/config.toml` marker block for the hooks engine. If a `[features]`
table already exists, projmux merges `hooks = true` into that table instead of
creating a duplicate table. Older projmux-managed `codex_hooks = true` entries
are migrated to `hooks = true` to avoid Codex's deprecation warning:

```toml
[features]
hooks = true

[[hooks.PreToolUse]]
matcher = "*"
[[hooks.PreToolUse.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true"

[[hooks.PermissionRequest]]
matcher = "*"
[[hooks.PermissionRequest.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true"

[[hooks.PostToolUse]]
matcher = "*"
[[hooks.PostToolUse.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true"

[[hooks.PreCompact]]
matcher = "*"
[[hooks.PreCompact.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true"

[[hooks.PostCompact]]
matcher = "*"
[[hooks.PostCompact.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true"

[[hooks.SessionStart]]
matcher = "*"
[[hooks.SessionStart.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true"

[[hooks.UserPromptSubmit]]
matcher = "*"
[[hooks.UserPromptSubmit.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true"

[[hooks.Stop]]
matcher = "*"
[[hooks.Stop.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true"
```

Repeated installs are idempotent and preserve unrelated Codex config, including
unmanaged hook entries for the same events. If projmux sees a
`projmux internal agent-hook ingest codex-hook` command it did not author —
a different matcher, a wrapped command, or an extra key — it refuses to install
over it rather than guessing ownership. `--dry-run` previews the TOML update.
`--remove` removes projmux-managed Codex hooks wiring.

The marker block is not a projmux-owned byte range. Projmux owns only the hook
definitions it wrote and, inside the block, the `[features] hooks = true`
toggle; everything else in the file belongs to Codex or to you and is handed
back verbatim. That split is what keeps hook trust alive across convergence:
Codex records the hooks you approved as `[hooks.state]` subtables holding a
`trusted_hash`, and it can write them anywhere in the same file, including
between the projmux markers. Convergence lifts that state back out of the block
unchanged instead of rewriting the block wholesale, so `projmux agent integrate
codex`, `projmux config apply`, and the `make install` convergence leave every
approval you already made in place.

A Codex TOML re-serialization can also drop the marker comments while leaving
the hook wiring projmux wrote behind. Projmux recognizes that wiring as its own
and restores the markers around the byte-identical definitions rather than
refusing, so a marker-less config still converges and keeps its trust. Recovery
stops where ownership does: hook entries you hand-wrote keep the refusal above,
and so does any layout where re-adopting the projmux entries would renumber a
hook entry projmux does not own, because Codex keys trust state by array
position.

The Codex hooks install list is catalog-driven. Projmux ships an embedded
default catalog at `internal/services/hookcatalog/catalogs/codex.json`, and merges an
optional local override from:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-hooks.d/codex.json
```

Override events replace matching embedded events by name and append new names,
so a local file can disable a stale event with `"install": false` or add a new
Codex event before projmux itself is released. Supported `action` values are
`notify`, `state`, and `quiet`; install uses only events whose effective
`install` value is true. Removal remains marker-block based rather than catalog
based, so older projmux-managed Codex hook blocks are still removed after the
catalog changes.

```json
{
  "provider": "codex",
  "events": [
    { "name": "Stop", "install": false, "action": "notify" },
    { "name": "FutureEvent", "install": true, "action": "quiet" }
  ]
}
```

Codex ingest has built-in notify/state handlers for the known reply-ready,
approval, and prompt-submit events. Events without a specialized handler,
including override-added events, are quiet/log-only after pane matching; a
catalog `"action": "quiet"` makes that quiet fallback explicit. Catalog
`"notify"` and `"state"` entries still need a built-in handler before they can
push queue rows or change pane state.

Runtime action overrides are stored separately from the install catalog at:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-hook-actions.json
```

`Settings > Notifications > Agent event behavior` reads and writes that file. The
runtime file only changes ingest behavior (`notify`, `state`, or `quiet`);
`projmux agent integrate codex` still uses the catalog `install` field to decide
which hooks to write. Runtime overrides also apply to known specialized
events, so `Stop` or `PermissionRequest` can be made state-only or quiet
without changing which hook commands are installed while hook fallback is
current. Without such an explicit override, app-server and hook-fallback
approval/completion use the same semantic policy described in
[Configuration](configuration.md#notifications). When a known Codex event
without a specialized handler, such as `PreToolUse` or `PostToolUse`, is set to
runtime `notify`, projmux pushes a generic in-app notify row such as
`PreToolUse · Bash` with agent/category metadata. That generic path is
queue/sidebar/statusbar only: it does not dispatch `[hooks.send-noti]`,
`PROJMUX_NOTIFY_HOOK`, `notify-send`, or Windows toast.
Generic metadata is limited to safe summary fields such as provider, event,
tool, cwd, thread, session, turn, and model; raw payloads and tool input are
not stored.

Codex may require reviewing or trusting hooks through its `/hooks` flow before
commands run. Projmux only writes the managed config block; it does not attempt
to auto-trust hooks. It never computes, copies, moves, or deletes a
`trusted_hash`, and it never carries an approval from one hook identity to
another: if a hook's matcher, type, command, or event changes, Codex asks you to
review that hook again while the other hooks keep the trust you already gave
them.

## Tmux Bell Fallback

`projmux doctor` reports whether the current tmux server has a
projmux-managed bell hook installed. The diagnostic is read-only; it only
inspects current `alert-bell` hooks and prints the matching integrate commands.

`projmux agent integrate tmux-bell` is the opt-in fallback for AI CLIs that do
not expose structured hooks but do emit BEL or OSC 9. It mutates the current
tmux server only; it does not edit tmux config files. Install applies these
server settings and appends a marked `alert-bell` hook:

```text
tmux set-option -g allow-passthrough on
tmux set-option -g monitor-bell on
tmux set-option -g bell-action other
tmux set-hook -ag alert-bell run-shell -b 'projmux internal agent-hook ingest bell --pane "#{pane_id}" >/dev/null 2>&1 || true # projmux-managed:tmux-bell:v1'
```

The hook calls `projmux internal agent-hook ingest bell --pane <pane_id>`. Bell ingest resolves
the target pane through tmux and pushes an info notify queue row such as
`bell · Claude CLI`, with metadata including `agent=bell`, `event=bell`,
session/window/pane, pane title, command, and socket path when available. The
pane does not need `@projmux_ai_agent` or any other AI-managed option because
this path is for unknown tools. tmux `alert-bell` is a window alert; tmux 3.4
does not expose `#{hook_pane}` there, so projmux uses `#{pane_id}` as the best
available pane context.

Repeated bells from the same pane are suppressed for 5 seconds using a
pane-local tmux timestamp option. The notify row also uses a stable
`ai:bell:<session>:<pane>` id, so later non-suppressed bells refresh the same
queue entry rather than creating unbounded duplicates.

`--dry-run` prints the tmux commands without applying them. `--remove` reads
the current `alert-bell` hooks and unsets only entries carrying
`projmux-managed:tmux-bell:v1`, preserving unmanaged user hooks.

## Claude Code Hook Ingest

`projmux doctor` reports Claude Code hook wiring in `~/.claude/settings.json`,
including unmanaged projmux ingest command conflicts and the relevant
`projmux agent integrate claude` commands.

`projmux internal agent-hook ingest claude-hook` is the conservative core ingest path for
Claude Code hooks. It reads a single JSON payload from stdin. The embedded
default install catalog is based on Claude Code 2.1.140 and represents the
29 hook events visible in that version:

| Event | Behavior |
| --- | --- |
| `PreToolUse` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `PostToolUse` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed; under a subagent whose permission request the pane awaits, it marks that request answered (see the subagent approval rule below) |
| `PostToolUseFailure` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed; under a subagent whose permission request the pane awaits, it marks that request answered (see the subagent approval rule below); while `agent-approval-answering` is `projmux` it also closes the one waiting permission request the terminal answered (see [below](#answering-claude-permission-requests-in-projmux)) |
| `PostToolBatch` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `PermissionDenied` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `Notification` | pushes a Claude notify row for response-ready, approval-required, or input-ready based on `notification_type` |
| `UserPromptSubmit` | marks the matched pane hook-active and sets AI state to thinking/busy; no notify queue entry is pushed |
| `UserPromptExpansion` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `SessionStart` | marks the matched pane hook-active and writes a quiet ingest diagnostic; for an exact managed initial-task binding it records `pending` startup readiness and opens the separately bounded acknowledgement window, but never acknowledges the task; no notify queue entry is pushed |
| `Stop` | keeps busy without a completion row while `background_tasks` contains running/pending subagents or workflows; otherwise pushes a Claude completion row, using the payload's `last_assistant_message` when it is non-blank, else the last assistant transcript text when `transcript_path` is readable |
| `StopFailure` | pushes a critical Claude error row with error type/message metadata when present |
| `SubagentStart` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `SubagentStop` | marks the pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `PreCompact` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `PostCompact` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `SessionEnd` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `PermissionRequest` | pushes a critical approval row with the tool name and a concise tool input summary; a subagent request also records its `agent_id` as pending (see the subagent approval rule below) |
| `Setup` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `TeammateIdle` | pushes an info Claude teammate waiting row with teammate context metadata when present |
| `TaskCreated` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `TaskCompleted` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `Elicitation` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `ElicitationResult` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `ConfigChange` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `InstructionsLoaded` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `WorktreeCreate` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `WorktreeRemove` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `CwdChanged` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |
| `FileChanged` | marks the matched pane hook-active and writes a quiet ingest diagnostic; no notify queue entry is pushed |

For `Stop`, only `background_tasks` entries with `type` equal to `subagent` or
`workflow` and `status` equal to `running` or `pending` count as in flight.
They keep the existing `in_progress` projection, state only, with no completion
notification. Approval or input waits remain unchanged. The settled wake turn's
`Stop` produces the usual completion row; repeated settled Stops retain the
existing session-based notification deduplication. Missing, empty, unknown, or
malformed task data retains the earlier completion behavior. Shells, monitors,
teammates, and other task types do not count. Explicit `quiet` still suppresses
Stop handling; `state` still suppresses notifications.

The tool and subagent events listed above also repair a completed projection
when they carry a nonempty `agent_id` for the exact owned managed Claude Agent's
current session. This fallback applies to `PreToolUse`, `PostToolUse`,
`PostToolUseFailure`, `PostToolBatch`, and `SubagentStart` only,
and changes `response_complete` to `in_progress` without a notification.
Main-thread events, other interaction states, foreign/stale/unmanaged bindings,
and explicit runtime `quiet` overrides do not trigger it. Existing operator
answer handlers take precedence. `SubagentStop` uses only its configured
notify/state handlers and never reopens a completed projection through this
fallback. It never uses its task snapshot to choose a state: that
snapshot can still list the finishing subagent as running. The background
transition rechecks the Agent/Pane/runtime binding, current conversation, and
allowed interaction inside the Registry transaction. If another hook records
approval/input wait or changes that binding first, the observation stays quiet
without changing state, projecting a badge, acknowledging notifications, or
releasing held messages.

A subagent's answered permission request clears the approval badge it raised.
A `PermissionRequest` that carries an `agent_id` keeps that id in the internal
Pane option `@projmux_ai_approval_agent_ids`, a set of at most 8 pending
subagents. When the Pane was not already awaiting approval, the id starts a
new set. When it was and the set tracks that wait, the id joins the set.
Otherwise the Pane becomes untracked: the wait came from the main thread, the
set would exceed 8, the id cannot be held (empty, over 128 bytes, or
containing whitespace, control characters, `,` or `*`), or the Pane's markers
could not be read. A main-thread `PermissionRequest` empties the set, and tries
to even when its marker read failed. Only a `PostToolUse` or
`PostToolUseFailure` under an `agent_id` in a tracked set, on a Pane still
projecting `approval_required`, means that request was answered;
`PermissionDenied` and `ElicitationResult` keep their earlier handling. The id
leaves the set, recorded as `result=quiet` with reason
`subagent approval still pending` while other subagents still wait. When the
set becomes empty, the projection returns to `in_progress` without a
notification, recorded as `result=state` with reason
`subagent approval answered`. For an exact owned managed Agent, the
interaction becomes `in_progress` too. While a tracked set still waits, a tool
under a subagent the set does not hold keeps the badge, recorded as
`result=quiet` with reason `subagent approval still pending`, and does not
reach the operator-answer handling that would otherwise return an owned
Agent to `in_progress`.

When the answer is given in projmux, the badge does not wait for the approved
tool to finish. With `agent-approval-answering` set to `projmux`, the
`PermissionRequest` hook (`projmux internal claude-permission-hook`) prints its
allow or deny decision for a subagent's request, and then runs the same
judgment for that request's `agent_id`: the id leaves the set, and when the set
is empty the projection returns to `in_progress` without a notification, state
only. It takes the same per-Pane lock below and follows the same fence rules.
The record is `result=state` with reason `subagent approval answered in projmux`,
or `result=quiet` with reason `subagent approval still pending` while other
subagents still wait. The tool's later `PostToolUse` then finds the Pane
already busy and records nothing more. A main-thread request, and a hook that
cannot reach the Pane, are not released this way. Known limit: an answer given
in projmux to a request whose approval badge the ingest has not projected yet
(an answer within milliseconds of the request) changes nothing, and that badge
keeps its earlier behavior and clears when the tool finishes.

An answer given in the terminal (Claude Code's own prompt, in either answering
setting) tells projmux nothing: Claude Code has no hook event or notification
for it. The badge then clears only when the approved tool finishes, through the
`PostToolUse` or `PostToolUseFailure` described above, so a long-running tool
keeps showing the approval badge for its whole run.

Requests and answers change the set under a per-Pane lock in the state
directory (`claude-approval-locks/`, one of 64 files chosen by the Pane's tmux
route and id). Inside the lock the hook reads the badge and the set again, and
a request also applies its approval projection there, so concurrent hooks see
each other's finished state. A hook that cannot take the lock within 2 seconds
never clears the badge. An answer is then recorded as `result=quiet`, and a
request as an extra `result=error` record, both with reason
`subagent approval lock unavailable`. The request still projects its
approval, after it sets the internal Pane option `@projmux_ai_approval_fence`.
No lock holder writes that fence, so a holder judging an older read cannot
erase it. While the fence is set the Pane is untracked: a subagent's tool on
an approval badge keeps it, whether or not its id is in the set, recorded as
`result=quiet` with reason `subagent approval fenced`. A failed marker read
under the lock is handled the same way. An
answer that already returned the projection to `in_progress` reads the fence
once more afterwards and, when it is set or cannot be read, restores
`approval_required` with the same record. Only a main-thread
`PermissionRequest` clears the fence. Only approval-related hooks take the
lock and read the markers a second time: a `PermissionRequest`, or a
subagent's `PostToolUse`/`PostToolUseFailure` whose first read shows
`approval_required`; an answer that empties the set reads them a third time
for the fence. Every other hook adds no marker read, lock, or write. Unanswered requests,
main-thread requests and their existing operator-answer handling, untracked
Panes, and explicit runtime `quiet` overrides keep their earlier behavior. If
the main-thread request's write to empty the set fails, its record reports the
pane marker write failure and the earlier set can remain. If a request's fence
write fails after a lock timeout, its record reports the pane marker write
failure, and an answer holder that judged an older read can still clear that
request's badge. A fence stays until the next main-thread request, so until
then subagent answers on that Pane keep the badge. Likewise, when a wait ends
with ids still in the set, for example through a subagent's
`PermissionDenied`, later subagent tools on that Pane keep the badge until a
main-thread request or another projection rewrites it. This rule also covers
a hook that finds no managed binding for its Pane, which projects onto the Pane
alone, and an owned request answered after its interaction aged out of the
freshness window. The background fallback above still repairs only
`response_complete`.

Agent-hook JSON diagnostics add `agent_id` and `agent_type` (each capped at 128
characters; identifiers containing control characters are omitted), plus `background_tasks_in_flight` when the task field is present,
including zero. These are diagnostic fields, not new badge values. Task
contents, commands, descriptions, prompts, and tool input are not retained in
these fields. In-flight Stop and fallback records use `result=state` with an
empty reason. See the upstream [Stop input contract](https://code.claude.com/docs/en/hooks#stop-input).

`Stop` takes the completion row text from the payload's `last_assistant_message`
(also read as `last-assistant-message`) when it is not blank. That field names the
turn that just ended; the transcript tail can still end at the previous reply
when the hook runs. Only without it (older Claude Code) is `Stop` the first
transcript tail reader. It opens the `transcript_path` its
own payload reports, reads at most the last 256 KiB, and keeps one string: the
text of the last assistant line in that tail. That text becomes the completion
row's text, so it goes wherever the row goes: the notify queue, the desktop
notification (whose duplicate check keeps a normalized copy in a tmux pane
option), and the `send-noti` payload. It is not written to the Registry or to
the Agent session history, and nothing else the read saw is kept. With no
usable field, readable path, or assistant text, the row text is `Ready`.

Current Claude Code (2.1.277) sends no hook when the operator denies a
permission dialog, so neither `PermissionDenied` nor `Stop` closes it and the
Agent keeps its `approval_required` observation. The held coordination message
release is therefore a second transcript tail reader besides `Stop`: while a
held message waits on that Agent, it reads the tail (at most 256 KiB) of the
`transcript_path` recorded in the Agent's own Registry binding, and looks only
at each line's type, subtype, and timestamp and whether an assistant line has a
`tool_use` item. Nothing it reads is stored, logged, or forwarded. See
[held messages](claude-coordination-endpoints.md#held-while-the-target-awaits-its-operator).

A permission dialog or an elicitation raises its Agent once, so the Agent's
pane supervisor is a third transcript tail reader. While the Agent's
interaction is a provider-hook `approval_required` or `input_required`, about
every ten minutes it reads the same bounded tail of the Agent's own recorded
`transcript_path`. While the turn has not ended and an assistant `tool_use`
still has no `tool_result`, it recommits the same interaction, so an open
dialog does not decay to `unknown` after thirty minutes. It looks only at each
line's type, subtype, and timestamp, the `tool_use` ids, and the `tool_result`
`tool_use_id`s. Nothing it reads is stored, logged, or forwarded. A denied or
dismissed dialog ends the turn, and it stops.

Hook-generated queue rows use the same compact body catalog: agent label,
event category, then the best available summary (Codex assistant text, Claude
tool/action summary, transcript summary, error, or teammate labels). Structured
payload details remain in `metadata`, which is passed through the `send-noti`
JSON payload and `get notifications --json`; the sidebar stays compact and does not
expand a separate metadata detail view. `SubagentStop` remains parsed for
diagnostics but is intentionally excluded from hook notifications because it can
fire at high volume.

Pane matching follows the shared AI ingest order: inherited `$TMUX_PANE`, then
payload `cwd`, then cached session id pane options. A matched pane is marked
with `@projmux_ai_hook_active=1`, so `projmux internal agent-hook watch-title` skips the pane
after a minimal hook-active gate instead of polling pane title/capture output;
hook payloads become the primary signal. The hook reads the pane's current
markers once and writes only the ones that differ, so a hook on an already
marked pane sends tmux no `set-option`: every option write redraws all clients,
and the first redraw of a second re-runs the status line's `#()` jobs. The tmux
bell fallback does not mark panes hook-active, so title/capture fallback
remains available for panes that only emit bells.

The Claude hook payload is intentionally accepted directly at the ingest
boundary. Core identity fields accept `hook_event_name`/`event_name`,
`session_id`/`session-id`, `cwd`/`workspace`/`project_dir`, and nested
`workspace.cwd|path`. Extra-event fields are intentionally tolerant while the
upstream schemas settle:

| Event | Accepted fields |
| --- | --- |
| `StopFailure` | `error_type`, `errorType`, `failure_type`, `failureType`; `error_message`, `errorMessage`, `message`, `reason`; nested `error.type`, `error.name`, `error.code`, `error.message`, `error.text`, `error.reason` |
| `SubagentStop` | `subagent_type`, `subagentType`, `agent_type`, `agentType`; `subagent_id`, `subagentId`, `agent_id`, `agentId`; nested `subagent.type`, `subagent.name`, `subagent.kind`, `subagent.id`, `subagent.subagent_id`, `subagent.agent_id` |
| `TeammateIdle` | `teammate_name`, `teammateName`, `teammate`; `teammate_id`, `teammateId`; `teammate_context`, `teammateContext`, `context`, `reason`, `message`; nested `teammate.name`, `teammate.type`, `teammate.kind`, `teammate.id`, `teammate.teammate_id`, `teammate.context`, `teammate.status`, `teammate.reason`, `teammate.message` |

`projmux agent integrate claude` manages user-level Claude Code hook settings in
`~/.claude/settings.json`. Claude Code hooks are configured under the top-level
`hooks` object, with each event containing matcher entries and each matcher
entry containing a `hooks` array. Projmux omits `matcher`, which Claude Code
treats as "match all" for the event; this keeps `Notification` notification
types and `PermissionRequest` tool names broad while this integration remains
an observability hook:

```json
{
  "hooks": {
    "Notification": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "projmux internal agent-hook ingest claude-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true # projmux-managed:claude-hook:v1"
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "projmux internal agent-hook ingest claude-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true # projmux-managed:claude-hook:v1"
          }
        ]
      }
    ],
    "UserPromptSubmit": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "projmux internal agent-hook ingest claude-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true # projmux-managed:claude-hook:v1"
          }
        ]
      }
    ],
    "PermissionRequest": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "projmux internal agent-hook ingest claude-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true # projmux-managed:claude-hook:v1"
          }
        ]
      }
    ],
    "StopFailure": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "projmux internal agent-hook ingest claude-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true # projmux-managed:claude-hook:v1"
          }
        ]
      }
    ],
    "SubagentStop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "projmux internal agent-hook ingest claude-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true # projmux-managed:claude-hook:v1"
          }
        ]
      }
    ],
    "TeammateIdle": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "projmux internal agent-hook ingest claude-hook --pane=${PMX_INTERNAL_ACTIVATION_PANE_UID:-} >/dev/null 2>&1 || true # projmux-managed:claude-hook:v1"
          }
        ]
      }
    ]
  }
}
```

The marker lives inside the command string because JSON settings cannot carry
comments. Repeated installs are idempotent: projmux removes its marked commands
and re-adds the current managed command while preserving unrelated settings and
hooks. `--remove` deletes only marked commands, and `--dry-run` previews the
JSON without writing. Removal and unmanaged conflict detection scan every event
under the settings `hooks` object, not just the current catalog. If any event
already has an unmanaged command that invokes `projmux internal agent-hook ingest claude-hook`,
projmux refuses to install over it because it cannot tell whether the command
is user-owned or stale projmux wiring.

An install or removal replaces `~/.claude/settings.json` instead of editing it
in place. The new settings are written beside the file, synced, and renamed over
it, so Claude Code reads either the old file or the new one. The file keeps its
mode; a new file is created `0644` less the umask, in a `0755` directory. When
the settings path is a symbolic link, the link stays and its target is replaced.
Because the file is replaced, a hard link to it keeps the old settings. Right
before the replace, projmux reads the file again; if it no longer holds what
the command planned from, the command refuses with `claude-settings-changed`,
writes nothing, and can be run again. That check is a re-read, not a lock: a
write that lands in the instant between it and the replace is not detected.

The Claude hooks install list is catalog-driven. Projmux ships an embedded
default catalog at `internal/services/hookcatalog/catalogs/claude.json`, and merges an
optional local override from:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-hooks.d/claude.json
```

Override events replace matching embedded events by name and append new names,
so a local file can disable a stale event with `"install": false` or add a new
Claude Code event before projmux itself is released. Supported `action` values
are `notify`, `state`, and `quiet`; install uses only events whose effective
`install` value is true. Removal and unmanaged conflict detection scan every
event under `~/.claude/settings.json` for the projmux command marker rather
than trusting the current catalog, so stale managed events from older catalogs
are still removed safely. `SubagentStop` is wired for hook-active pane marking
and ingest debugging only.

```json
{
  "provider": "claude",
  "events": [
    { "name": "Stop", "install": false, "action": "notify" },
    { "name": "FutureEvent", "install": true, "action": "quiet" }
  ]
}
```

Claude ingest has built-in notify/state handlers for the known completion,
notification, approval, prompt-submit, error, subagent-stop, and teammate-idle
events. Events without a specialized handler, including unknown future events,
are quiet/log-only after pane matching. Catalog `"action": "quiet"` is used for
that fallback; catalog `"notify"` and `"state"` entries still need built-in
handler code for event-specific queue rows or state transitions. Runtime action
overrides live in the same
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-hook-actions.json` file used by
Codex and are managed from `Settings > Notifications > Agent event behavior`.
They only affect ingest delivery; `projmux agent integrate claude` still uses the
catalog `install` field for installed hook events.

### Answering AskUserQuestion In projmux

`projmux agent integrate claude` also installs one `PreToolUse` entry with
`"matcher": "AskUserQuestion"` that runs
`projmux internal claude-question-hook` (marker
`projmux-managed:claude-question:v1`, `"timeout"` the fixed ceiling `604800`
seconds (7 days), which outlasts every answer window including `unlimited`;
it is the safety net for a stuck hook, which has no recover, and is 7 times
the longest bounded window, so it never cuts a normal one). Unlike the
ingest command its stdout is not discarded, because that is where an answer is
handed to Claude Code. Re-running the integration keeps exactly one such entry,
`--remove` deletes it, and `config apply` never adds or changes it. An entry
installed by an older projmux carries an old timeout, the window plus 15
seconds (`915` by default) or the earlier, longer ceiling of about 25 days;
run `projmux agent integrate claude` once after upgrading
to rewrite it to the ceiling.

A question is answered one of two ways:

| Way | When | What happens |
| --- | --- | --- |
| 1: Claude Code's prompt (default) | `agent-question-answering` is not `projmux` | the hook prints nothing and exits at once; Claude Code shows its usual question prompt |
| 2: projmux | `agent-question-answering` is `projmux` | the hook records the question, opens a projmux picker popup, and takes the first answer from the popup or the command line |

All new questions follow the global setting. Per-Agent annotations have no
policy effect. The legacy `agent question enable` and `disable` commands validate
the target and return a deprecated no-effect receipt; they change no settings,
annotations, or waiting questions.

The setting is the central
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/agent-question-answering` file (see
[configuration.md](configuration.md#agent-question-answering)). The hook reads
it only after the Registry shows that the question comes from a projmux
Claude Agent's own conversation; a session projmux did not start, and a
subagent's question, are always way 1 and never read it.

In way 2 the hook holds the tool call open for the answer window: 900 seconds
unless `${XDG_CONFIG_HOME:-$HOME/.config}/projmux/agent-question-window-seconds`
holds another value in 60–86400 (see
[configuration.md](configuration.md#agent-question-window)). The window binds
only in way 2; way 1 never waits. While it waits, Claude Code shows the hook's
status message instead of the question prompt.
A question projmux holds also shows the Agent as `input_required` until the tool runs, however long it waits.

The hook opens a tmux popup right away on the terminal you are looking at: the
client of the Agent's tmux server that you used most recently, whatever
Session, Window, or Pane it shows. Clients of other tmux servers are not
considered. The popup's title names the asking Agent and its Project/Window,
for example `Agent question from reviewer (alpha/main)`, and it runs the projmux
picker, one question at a time. Enter picks an option of a single-select
question; on a multi-select question Enter toggles an option and `Done`
finishes, with at least one option chosen; `Other / type an answer` takes free
text. When no client is attached the hook keeps waiting and looks again about
once a second, and opens the popup when one attaches. Nothing is drawn on
Claude Code's own terminal.

Questions show one at a time per client. tmux does not draw a popup over
another one, so a question that arrives while that client already shows a
popup (another Agent's question, or any other popup) keeps waiting and shows
once that popup closes. A popup that tmux did not draw is tried again, never
counted as ended.

A long question wraps inside the popup instead of being cut, and a line break
in the question starts a new line. The popup is 80% × 70% of the client, but at
least 72 columns × 22 rows (or the whole client if that is smaller). Only on a
client smaller than that is the question shortened with `…` so the options stay
reachable; the full text is available from `projmux agent question list`.

Pressing Esc in the popup gives the question back: the record is closed and
Claude Code shows its own prompt. So does a picker that fails. A popup that
ends any other way while the question still waits, most often because its
client detached, does not give the question back: the question stays in
projmux, and the next look, within about a second, opens the popup again on the
client you used most recently, or on the first client to attach when none is
left. Only a popup that keeps failing gives the question back: three popups in
a row that each ended within 2 seconds of opening, a popup that failed to open
among them. A popup that stayed up longer starts that count again, so leaving
clients never runs it out. Pressing Esc in Claude Code itself cancels the wait
and declines the question. A native Codex question's popup follows the same
rules; a Codex question that is given back stays in Codex's own input surface.

A question is given back only once its record is written `closed`. While the
question store cannot be written (the disk is full, or its lock is held), Esc
in the popup cannot close the record, which still waits, so the popup opens
again. When the hook gives the question back after popups that kept failing,
the record stays `waiting` and the hook keeps holding the question, so it is in
neither a popup nor Claude Code's prompt; the hook tries again every 250
milliseconds (each try waits up to 2 seconds for the store lock) and hands the
question back as soon as the write succeeds, so the record's `updatedAt` is
that moment, not the moment the last popup ended.

A `closed` record says why it closed in its `disposition`, and that reason
tells whether the provider still asks the question in its own prompt:

| Disposition | Written when | Provider still asks |
| --- | --- | --- |
| `popup-dismissed` | Esc in the popup | yes |
| `popup-failed` | the picker failed, or three popups in a row failed to open or ended within 2 seconds of opening | yes |
| `hook-canceled` | Claude Code canceled the hook (Esc in Claude Code, or its hook timeout), which declines the question | no |
| `hook-failed` | the hook crashed after it recorded the question | yes |
| `channel-off` | legacy records from an older release | yes |
| `answered-direct` | accepted exact process typed answer (redacted) | no |
| `turn-ended` | the Codex turn that asked it ended | no |
| `watch-stopped` | projmux's Codex observer stopped watching the request (its connection to Codex ended, or the observer stopped) | yes |
| `answered-elsewhere` | Codex's own input surface answered it first | no |

`agent question list` shows the reason and says whether the provider still
asks, for example `closed (popup-failed; Claude Code still asks it in its own
prompt)` or `closed (hook-canceled; Claude Code no longer asks it)`; `-o json`
has the reason in `disposition`. A record closed by an older projmux has no
reason, and a reason this projmux does not know is shown as written. The
`question-closed` refusal of `answer` carries the same words after the reason.

The same question can be answered from any shell:

```sh
projmux agent question list <agent-ref> [-o json]
projmux agent question answer <agent-ref> <question-id> --option 1=<label> --index 2=<n> --text 3=<free text>
```

Whichever answer lands first wins. An answer from the command line closes the
popup, and a popup answer that arrives after it is refused as
`question-not-pending`.

Questions are numbered from 1 in the order Claude asked them, and so are the
options of each question. `--option <n>=<label>` picks an option by its exact
label, `--index <n>=<k>` by its number, and `--text <n>=<text>` answers with
free text; a label that is not one of the options is refused rather than taken
as free text. A multi-select question takes several `--option`/`--index`
occurrences, which are joined with `", "` in option order; a single-select
question takes exactly one. Every question needs an answer. A refused answer
changes nothing and names one reason token: `question-not-found`,
`question-not-pending` (already answered), `question-expired`,
`question-closed`, `question-invalid-answer`, `question-channel-off` (way 1),
or `question-provider-unsupported`.

For a process Antigravity Agent the same `list` and `answer` commands reach the
form its `agy acp` session asks. Such a form is always held for the question
window, whatever way Claude questions are answered, because no other surface
shows it. `--text` is taken when the prompt has no options or `isOther` is
true, and stays free text even when it spells an option. `agent question
decline` answers the whole form with the protocol's own decline. An unanswered
form is canceled at its deadline, and one whose turn ends is closed as
`turn-ended`. A form projmux cannot show in full is canceled, never shortened.
Only the prompts are saved, in `agent-questions/.antigravity/`, not the
answer. Antigravity in tmux does not support these commands. `agent question
ask` accepts a process Antigravity Agent as it does Claude and Codex. After an
upgrade it can refuse one while the question owner of the earlier projmux still
runs; that owner ends when the open CLI questions are settled.

If nobody answers within the window, the question expires, the popup closes,
and Claude Code shows its own prompt as usual. The hook reads the window for
every question and the installed timeout is the fixed ceiling, so a window
changed with `projmux config agent-questions` or in the file applies to the
next question without re-running `projmux agent integrate claude`. Changing global policy preserves existing waiting records and their original
deadlines and answer paths. Legacy `agent question disable` has no effect. Records live in `<state dir>/agent-questions/` and settled
ones are kept for a day.

The hook never blocks the tool: every failure, and even a crash inside the
hook, ends with no output and exit status 0, which Claude Code reads as no
decision.

### Answering Claude Permission Requests In projmux

`projmux agent integrate claude` also installs one more `PermissionRequest`
entry, separate from the ingest entry on the same event, that runs
`projmux internal claude-permission-hook` (marker
`projmux-managed:claude-permission:v1`, no matcher, `"timeout"` the fixed
ceiling `3615` seconds, the longest window plus 15 seconds). Unlike the ingest
command its stdout is not discarded, because that is where a decision is handed
to Claude Code. The ingest entry, and the `approval_required` row and badge it
raises, are unchanged. Re-running the integration keeps exactly one such entry,
`--remove` deletes it, and `config apply` never adds or changes it.

The hook decides nothing unless the central `agent-approval-answering` setting
is `projmux` (see
[configuration.md](configuration.md#agent-approval-answering)). The hook
captures Claude permission requests only; Codex approvals are held by the
Codex app-server and never captured (see [Codex answers](#codex-answers)
below). In the default `claude` way the
hook reads the payload and the Registry, and only once the Registry confirms a
projmux Claude Agent the one setting file; it prints nothing, records nothing,
and touches no tmux. A session projmux did not start never reads the setting.
A request in `bypassPermissions` or `dontAsk` mode is never captured. A
subagent's request is captured, and its `agent_type` is shown by `agent
approval list` and written to the audit log.

In way `projmux` the hook records the request and waits up to the answer
window (900 seconds unless `agent-approval-window-seconds` holds another value
in 60–3600). Claude Code shows its own prompt at the same time, and that prompt
stays fully usable: whichever answer comes first wins.

```sh
projmux agent approval list <agent-ref> [-o json]
projmux agent approval answer <agent-ref> <request-id> --allow|--deny [--via popup|cli|<client>]
```

`list` shows each waiting request with its id, tool name, subagent type, full
tool input, and created and deadline times. A listed request may already have
been answered in the terminal. `answer` takes exactly one of `--allow` or
`--deny`:

- `--allow` prints `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`.
  It allows that one tool call once, exactly as requested: it never carries
  `updatedInput` or `updatedPermissions`, so no permission rule changes, and the
  request's `permission_suggestions` are never applied.
- `--deny` prints a deny decision with the message `denied by the operator in
  projmux` and `"interrupt": false`.

The hook is deny-by-default: it prints the allow decision only for a request
the store settled as allowed under its lock. Everything else prints nothing
and exits 0, which Claude Code reads as no decision: no answer before the
window ends (the request expires), a store that cannot be opened, written, or
read, a cancellation (SIGTERM, SIGINT, SIGHUP), a crash inside the hook, and a
malformed or oversized payload. It never exits 2.

A second or late answer is refused and changes nothing, with one reason token:
`permission-not-pending` (already allowed or denied, or already answered in
Claude Code's own prompt), `permission-expired`, `permission-not-found`,
`permission-answering-off` (the setting is `claude`), or
`permission-provider-unsupported` (not Claude, Codex or process Antigravity;
nothing is written).

Answering in the terminal: "No" or Esc sends the waiting hook SIGTERM, which
closes its record. "Yes" does not tell the hook at all, so the Claude ingest of
the `PostToolUse` or `PostToolUseFailure` that follows closes the one waiting
record of the same session, tool, and tool input (compared as canonical JSON)
with the reason `answered-in-terminal`; the hook then exits with no output.
When no record or more than one matches, nothing is closed and the window
expiry ends the wait. In the default way that ingest reads only the setting,
and with no store file it opens nothing. Known limit: an answer from projmux
that the store records after the terminal "Yes" but before its `PostToolUse`
is still accepted and printed. Claude Code has already run the tool by then
and ignores the late output, but the audit log shows that projmux answer.

A terminal "Yes" also leaves a subagent's approval badge until the approved
tool finishes (see the subagent approval section above); only an answer given
in projmux releases it at once.

`--via` is reported by the caller and recorded as given; projmux does not
verify it. Every event (`requested`, `allowed`, `denied`, `expired`, `closed`,
`refused` for a late or invalid answer, and `uncommitted` for an answer that
did not take effect) is appended as one JSON line to
`<state dir>/agent-approvals/audit.jsonl` (mode 0600, rotated to one `.1`
generation at 1 MiB) with the request id, Agent, Pane, session, subagent type,
tool name, a bounded one-line input summary (Bash `command`, a file tool's
path, otherwise only the input's key names), request and decision times in
UTC, and `via`. The full tool input lives only in the request record under
`<state dir>/agent-approvals/`, and settled records are kept for a day.

An answer's `allowed` or `denied` line is written and synced before the answer
takes effect. If that line cannot be written, `answer` fails with an error
naming the audit log and the request stays waiting: fix the log and answer
again, or answer in Claude Code. The other events stay best effort and never
fail the transition they describe. If the line was written but the request
record write then fails before the new record replaces the old one, the answer
did not take effect: `answer` fails, the request stays waiting, and an
`uncommitted` line with `reason` `record-write-failed` follows the answer line
for the same request id. If that `uncommitted` line cannot be written either,
`answer` says so and the log keeps the `allowed` or `denied` line alone. If
the new record is already in place and only the sync of its directory fails,
the write took effect: `answer` succeeds with a warning on stderr, the hook
keeps waiting on a request it recorded, and the `requested`, `expired`, and
`closed` lines are written as usual, but that write may not survive a power
loss. No `uncommitted` line is written when the answer took effect, or when its
outcome is unknown, such as a crash between the line and the record write. No
line marks that crash afterwards: the request stays waiting, and a later
`expired`, `closed`, `allowed`, or `denied` line for the same request id shows
how it actually ended. For example, `requested`, `allowed`, `denied` for one
request id means the first answer never took effect and the request was denied;
`requested`, `allowed`, `expired` means it expired without a decision. If the
hook died too, as when the machine went down, no later line may follow and the
answer's outcome stays unknown. A write killed before its rename can leave a
`.requests.tmp-*` file in `<state dir>/agent-approvals/`; the next write of the
store removes it. Read the log this way: an `allowed` or `denied` line followed
by an `uncommitted` line for the same request id did not take effect, and
otherwise the last `expired`, `closed`, `allowed`, or `denied` line for a
request id shows how it ended. The log may over-report an answer, never
under-report one.

#### Codex Answers

The same `list` and `answer` also work for a Codex Agent with an exact native
control binding (see [cli-guide.md](cli-guide.md)). projmux stores no Codex
request: the provider holds it, so the audit log gets only the `allowed` or
`denied` line of an answer sent from projmux and, when that answer is
confirmed not to have reached Codex, its `uncommitted` line; never
`requested`, `expired`, `closed`, or `refused`. That line carries the normalized request id, Agent,
Pane, the approval kind as the tool name, a bounded input summary (a command
approval's command, otherwise only the detail key names), `via`, the decision
time, and the provider decision actually sent in `reason` as
`decision=accept`, `decision=decline`, or `decision=cancel`. `--deny` sends
`decline` when the request offers it and otherwise `cancel`, which also
interrupts the turn; nothing runs either way. The line is written and synced
before that one decision is sent; if it cannot be written nothing is sent and the request stays
pending. If the send then fails and the decision is confirmed not to have
reached Codex, an `uncommitted` line with `reason` `send-failed` follows the
answer line and `answer` says the answer did not take effect. That is the case
when the request never left projmux (the binding fence refused it, or the
control socket could not be reached) or when the control server refused it
before claiming the approval (`stale-epoch`, `stale-binding`, `unavailable`,
`invalid-frame`, `ambiguous-request`, or `unsafe-decision`). Any other send
failure may have reached Codex: the line stays alone and `answer` says the
decision may or may not have reached Codex, so the log may over-report a Codex
answer too. If the `uncommitted` line cannot be written, `answer` says so and
the log keeps the answer line alone. A crash of `answer` between the line and
the send also leaves the answer line alone, and no later line follows it: read
it like a send that may or may not have reached Codex. An answer given in the
Codex TUI or with `agent approval review` is not logged.

## Antigravity Hook Ingest

`projmux internal agent-hook ingest antigravity-hook --event <event> < payload.json` accepts
Antigravity CLI `agy` hook payloads. Antigravity v1.1.12 stdin does
not include the event name, so the command's `--event` value is authoritative.
Payload event aliases remain a compatibility fallback when `--event` is
omitted. `projmux agent integrate antigravity [--dry-run|--remove]` owns exactly
the named `projmux` entry in `~/.gemini/config/hooks.json`. Other named hooks,
their fields, and unknown JSON values remain untouched. projmux does not
install, read, or judge the Antigravity `statusLine` in
`~/.gemini/antigravity-cli/settings.json`, and never creates that file. The generated commands
use the stable absolute projmux executable because Antigravity runs handlers
with the config directory as cwd. The command refuses unmanaged name/command
conflicts, malformed JSON, symlink paths, and permission failures with an
actionable diagnostic. Doctor/Settings distinguish installed, missing,
conflicting, and stale managed entries; stale covers executable, event/schema,
or stdout-fallback drift and is refreshed by the install command.

Older releases also installed a `statusLine` bridge. `projmux config apply`
(and so `make install`) removes only a `statusLine` whose `command` carries the
`projmux-managed:antigravity-statusline:v1` marker, byte-preserving the rest of
the file; `agent integrate antigravity --remove` removes it too. Any other
`statusLine` value is left untouched and never produces a conflict. Until that
removal runs, the leftover bridge's `--event Statusline` call exits 0 with
empty stdout and changes nothing.

The default Antigravity catalog records the five official v1.1.12 events and
installs four non-permission events:

| Event/signal | Behavior |
| --- | --- |
| `PreToolUse` | known permission-changing event; never installed and no permission decision is synthesized |
| `PreInvocation` | marks the matched pane hook-active and moves it to thinking/busy; no notify queue entry is pushed |
| `PostInvocation` | marks the matched pane hook-active and writes a quiet bookkeeping diagnostic; no notify queue entry is pushed |
| `PostToolUse` | marks the matched pane hook-active, retains tool error metadata in quiet diagnostics, and pushes no notify queue entry |
| `Stop` | pushes an info completion unless an explicit error signal requires a critical error row |
| unknown events | mark the matched pane hook-active and write quiet ingest diagnostics only |

Antigravity has no official approval-required or mid-turn busy event, so
projmux shows neither for Antigravity. Antigravity notify rows use
`agent=antigravity` metadata. The v1.1.12 parser
retains common camelCase `conversationId`, `workspacePaths`, `transcriptPath`,
`artifactDirectoryPath`, and `modelName`; invocation `invocationNum` and
`initialNumSteps`; post-tool `toolCall`, `stepIdx`, and `error`; and Stop
`executionNum`, `terminationReason`, `error`, and `fullyIdle`. Existing aliases
such as `conversation_id`, `cwd`, and `workspace.path` remain accepted. The first non-empty
`workspacePaths` value is only a cwd fallback candidate; empty/absent arrays do
not become the process cwd, and inherited `$TMUX_PANE` still wins attribution.
`NO_TOOL_CALL`, `MODEL_STOP`, and known normal reasons are info completions.
Non-empty `error`, explicit `ERROR`, and `MAX_STEPS_EXCEEDED` families are
critical; unknown reasons retain diagnostic metadata but default to info.
Explicit non-permission hook ingest writes valid hook stdout: `{}` for
invocation/post-tool events and `{"decision":"stop"}` for Stop. The latter
allows the requested stop to complete; projmux does not emit `continue` or a
`PreToolUse` permission decision.
Each managed command includes its explicit event selector and a valid stdout
fallback: `{}` for invocation/post-tool events and `{"decision":"stop"}` for
Stop. The fallback is non-blocking and never returns `continue`,
`allow`, `deny`, or `ask`.

The named entry in `hooks.json` remains the install source of truth. Use
`agy -p '/hooks' --output-format json` only as a read-only runtime diagnosis of
loaded sources/events; its result is never used to generate or rewrite config.
Antigravity ingest uses `conversationId` as pane thread metadata for matching
and as Agent resume metadata. Resume uses
`agy --conversation <uuid>` only when that id is present and UUID-shaped;
otherwise the resume is refused rather than starting a fresh Agent. Official snake_case
`cwd`, `conversation_id`, `transcript_path`, `agent_state`,
`tool_confirmation_pending`, and structured `context_window.used_percentage`
plus token fields are parsed directly. The structured percentage is persisted
with conversation identity to the usage state dir; the legacy string percentage
remains a fallback so the usage HUD can surface it as the conversation-local
`context` row. The official top-level `quota` map is persisted independently:
valid `remaining_fraction` values become used percent, exact upstream bucket
IDs render as separate `quota/<bucket>` account rows, and `reset_time` plus
optional `reset_in_seconds` retain their independent meanings. Invalid,
disabled, missing, or empty quota shapes degrade without inventing a cadence or
reinterpreting context. Raw payloads or transcript contents are not stored.

## Ingest Debug Log

Every `projmux internal agent-hook ingest ...` path appends compact JSONL diagnostics to
`$XDG_STATE_HOME/projmux/ai-ingest.log`, or
`~/.local/state/projmux/ai-ingest.log` when `XDG_STATE_HOME` is unset. The log
records source, event, result, pane, match identifiers, and a short reason for
parse errors, unsupported events, missing pane matches, deduped bells,
state-only transitions, quiet high-volume events, and notify pushes. Raw hook
payloads are not stored.

A `notify` result means the hook asked for a notification, not that one was
queued. When the hook reached the queue decision, its `notify` record also
carries `queue` and, when nothing was queued, `queue_reason`:

| `queue` | `queue_reason` | Meaning |
| --- | --- | --- |
| `queued` | omitted | the queue accepted the hook's entry (a new entry, or a replacement of the entry with the same ID) |
| `not_queued` | `not_app_owned` | the Pane has no provider marker and its server is not proven app-owned (foreign or standalone server) |
| `not_queued` | `no_pane_uid` | the Pane is app-owned but the app never gave it a Pane UID |
| `not_queued` | `no_provider` | the Pane has no provider marker and the caller supplied no hook provider |
| `not_queued` | `no_session` | tmux answered no session for the Pane |
| `not_queued` | `no_store` | the notify queue could not be opened |
| `not_queued` | `push_failed` | the queue refused the entry |
| `not_queued` | `visible_pane` | the Pane was already in front of the user and delivery was not forced |
| `not_queued` | `observation_ignored` | the Registry ignored the observation before the queue decision |

The fields are attached to hook `notify` records only. A record without them
did not get a queue result attached; that does not mean no queue decision was
made. `state` and `error` records, for example, never carry the fields even
when the same invocation reached the queue. State-only events are logged
as `state` and so show no queue reason at all, and a hook that names no Pane is
logged as `ignored`, so neither appears here. The fields are added to the record;
`result` and every other field keep their meaning. The `queue_reason` tokens
are diagnostic aids for `projmux diagnostics agent-hook`, not a public
contract: do not script against them.

Use `projmux diagnostics agent-hook` to inspect recent entries; the text form
prints `queue=` and `queue_reason=` next to `reason=`:

```text
projmux diagnostics agent-hook --tail 20
projmux diagnostics agent-hook --json --tail 20
projmux diagnostics agent-hook --path
```

The human legacy ingest-log reader has been removed. Use
`projmux diagnostics agent-hook`; it reads the same bytes.

The file is capped at 1 MiB. When an append grows it past the cap, projmux
keeps the most recent roughly 512 KiB and trims from the next JSONL boundary so
the remaining file still starts at a whole entry.

## Pre Create Abort

`pre-create` runs before `tmux new-session` on creation paths. A non-zero exit,
exec error, or timeout aborts the session creation. If a global `pre-create`
hook aborts, the project-local `pre-create` hook does not run.

This is the only Phase A hook event that can block creation.

## Post Attach

`post-attach` is supported only when projmux is already running inside tmux and
uses `switch-client` to move the current client to an existing session or
target. Outside tmux, `tmux attach-session` blocks until the user detaches, so
projmux does not run `post-attach` for outside-tmux attach paths in this phase.

## Environment

Hooks inherit projmux's environment. The lifecycle variables below are added by
event; “omitted” means the variable is not added when its context value is
empty.

| Variable | `pre-create` | `post-create` | `post-attach` | `send-noti` |
| --- | --- | --- | --- | --- |
| `PROJMUX_SESSION` | new session name | new session name | target session name | target session when known; otherwise empty |
| `PROJMUX_CWD` | requested session directory | created session directory | resolved target directory; may be empty if lookup fails | `PROJMUX_CWD` inherited by the dispatching process; otherwise the nearest `.projmux` or `.git` root above its working directory, else that directory; empty if it cannot be read — see [Send Noti](#send-noti-working-directory) |
| `PROJMUX_SESSION_KIND` | `persistent` or `ephemeral` | `persistent` or `ephemeral` | empty | empty |
| `PROJMUX_VERSION` | projmux version | projmux version | projmux version | projmux version |
| `PROJMUX_SOCKET` | app socket metadata (`projmux`) | app socket metadata (`projmux`) | app socket metadata (`projmux`) | queue-entry socket when known; otherwise omitted |
| `PROJMUX_PANE` | omitted: no pane exists yet | exact id returned by standard persistent/ephemeral `tmux new-session`, such as `%7` | omitted | target pane when known; otherwise omitted |

`pre-create` intentionally has no `PROJMUX_PANE`: it runs before
`tmux new-session` creates the first pane. Standard persistent and ephemeral
`post-create` paths run after creation and therefore receive that exact pane
id.
`PROJMUX_SOCKET` is routing metadata for hook commands; it does not imply that
the tmux client itself adds `-L` to its commands. The `post-attach` and
`send-noti` cells describe their existing contexts; this contract adds no pane
context to either event.

### Process Host Post-Create

Process-hosted Agents run a configured `post-create` hook only when that hook
explicitly opts in:

```toml
[hooks.post-create]
run = "./after-create.sh"
runtime = "process"
```

`runtime = "process"` means **run also for process-hosted Agents**. Tmux creation
continues to run the hook regardless of this key; it does not make the hook
process-only. Omit the key to keep an existing hook out of process creation.
Other values and declarations under other hook events are configuration errors.
The opt-in applies independently to global and project hooks. Skipped project
hooks do not prompt for trust. Declared hooks keep the existing trust policy and
5-second timeout.

The `runtime` key is understood only by this release or later. Older projmux
versions reject the entire configuration file with one warning and do not run
that file's hooks or apply its environment values. If multiple versions read the
same configuration, upgrade all of them before adding this key. Configuration
parse errors are warned about and the affected file is skipped in both tmux and
process contexts.

`create agent --host process --provider claude` (or `--provider codex`) creates one foreground-owned
Agent for scripts and CI without tmux. Omitting `--host` keeps tmux creation. The
runner applies the opt-in above before trust prompting or execution. The table
below defines the environment and failure handling for eligible hooks.
Driving, inspecting, and stopping a running process Agent is covered in
[Operating Process-Hosted Agents](process-host-operations.md).

| Contract | tmux `post-create` | process host `post-create` |
| --- | --- | --- |
| `PROJMUX_RUNTIME` | Not added by projmux; absence means tmux | `process` |
| `PROJMUX_PANE` | Exact first tmux pane id | Absent, including inherited and project `[env]` values |
| Inherited `TMUX` and `TMUX_PANE` | Preserved | Removed |
| `PROJMUX_SESSION` | New session name | Present with an empty value |
| `PROJMUX_SESSION_KIND` | `persistent` or `ephemeral` | Present with an empty value |
| `PROJMUX_CWD` | Created session directory | Effective Agent workspace |
| `PROJMUX_SOCKET` | App socket metadata (`projmux`) | Same app socket metadata (`projmux`) |
| Failure, including timeout | Logged and ignored | Returned to the creator as a creation failure |

Process contexts cannot override `PROJMUX_RUNTIME` or supply `PROJMUX_PANE`
through `[env]`. The default timeout remains `5s`, global hooks run before
project hooks, and project automation retains the same trust policy. Other
events and tmux hook environments keep their existing behavior.

As defense in depth, a hook that opts into process creation and calls tmux
must still guard its tmux commands. An empty or unset session/pane target can
make tmux select its most recently used session, even if the argument is quoted.
Add this guard:

```sh
[ "${PROJMUX_RUNTIME:-}" = process ] && exit 0
```

On a process post-create failure, creation exits nonzero with
`process-post-create-hook-failed`. The owner stops its own provider, waits for
actual exit, records the supervisor receipt, and deletes its reserved Agent and
Pane. Successful rollback reports `remaining: none`. If durable Wait recording
fails, the remaining runtime stays unknown; if only metadata deletion fails
after a recorded Wait, it is offline. Both failures name the exact Agent/Pane
refs and a `projmux delete agent uid:...` cleanup command on stderr. Configuration
parse warnings are also printed on the creator's stderr; an invalid file is
skipped without failing creation.

By default, the command stays in the foreground until provider exit or owner EOF/INT/TERM.
`create agent --host process --detach` returns exit 0 after startup, hook and
initial input admission, and the exact owner identity/binding handshake.
Hook and handshake failures remain nonzero and stop only the new owned
provider, with actual Wait and rollback evidence or exact remaining refs.
`agent relaunch --detach` explicitly restarts a process Agent, or an existing
`--host process` destination, under a new independent owner even with unchanged
settings. Success requires exact startup or a child-free frozen-recipe claim
handshake for same-host promptless Claude. The first peer starts that claim's
same conversation; `agent stop` releases it without fake Wait before provider
birth and waits for actual Wait afterward. Existing writer, settings, busy/yes,
self-target, and retirement fences remain in effect. Unsupported tmux
destinations and dry-run are handled before Stop. With `config agent-host` set
to `process`, a process Agent relaunched without `--detach` or `--host` detaches
the same way, unless nothing changes. Foreground relaunch keeps its existing
unchanged, output, and provider exit behavior.

Detached ownership prints `foreground=detached`; other `-o` projections retain
their existing format, and `-o none` suppresses displays. The owner continues
with closed caller stdin, stdout, and stderr; later provider exit is recorded
in termination evidence. Stop it explicitly with `agent stop <agent-ref>`.
See [Operating Process-Hosted Agents](process-host-operations.md) for its limits.

A promptless Claude can finish its owned-child `SessionStart` hook before its
first user input. That exact hook session is accepted as first-input authority;
it does not make the stream ready or commit its session. The subsequent
`system/init` must independently match the hook session and current generation.
The first frame can wait on a full stdin pipe while hook observations and Stop
continue. Existing frame and write budgets still apply. Cancellation, timeout
or a partial write can leave input delivery uncertain; never replay that input
automatically.

The foreground owner stops its provider at stdin EOF. `</dev/null` or closed stdin (CI
steps, cron, `nohup`, or a noninteractive shell's `&`) can end it immediately.
Keep stdin open, for example:

```sh
d=$(mktemp -d); mkfifo "$d/in"; exec 3<>"$d/in"; projmux create agent --host process --provider claude --project alpha <"$d/in"; exec 3>&-; rm -r "$d"
```

Measured isolated foreground CLI exits follow the provider's actual Wait, not the owner's signal:

| Owner/provider ending | Graceful EOF-aware stub | Provider requiring TERM |
| --- | --- | --- |
| Owner stdin EOF, including `/dev/null` | 0 | 143 |
| Owner INT or TERM | 0 | 128 + the provider's actual signal |
| Provider exits itself | Its exit code (tested: 9) | 143 for SIGTERM |

A killed owner still releases its dedicated provider lifetime; without a durable
Wait receipt, subsequent reads conservatively show unknown. Other terminals can
use `agent turn start`, `agent turn interrupt` (Claude requires `--via cli`), `agent question`, and
`agent approval` to operate on its exact Agent UID. Process Claude and Codex always capture
questions and approvals because they have no provider TUI. Process Antigravity
captures one-time ACP approvals and form questions without a hook. If an owner is killed before
it closes a waiting record, the record can remain until its deadline. An answer
can then be saved but cannot reach the terminated provider. Default Agent guidance
explains this execution location; custom or disabled guidance adds no such text.

Default stdout starts with `agent uid:<agent> pane uid:<pane> runtime=process
foreground=owned`, followed by the usual resource result. Existing `-o`
projections keep their stdout format and put ownership on stderr; `-o none`
suppresses both displays and `-o pane-id` is refused before mutation. Provider
content never reaches stdout. Foreground exit codes come from actual Wait (a signal is
`128 + signal number`); startup, hook, and receipt failures exit nonzero.

## Examples

Save hook scripts outside the legacy paths (`projmux/hooks/<event>`,
`.projmux/<event>`, `.projmux/hooks/<event>`). projmux rewrites or ignores
files at those paths. Make each script executable and name it in a `run` line.
`run` goes through `sh -c`, so `$HOME` expands.

### Global Post Create Stub

Save this as `~/.local/bin/projmux-post-create`:

```bash
#!/usr/bin/env bash
[ "${PROJMUX_RUNTIME:-}" = process ] && exit 0
echo "session=$PROJMUX_SESSION cwd=$PROJMUX_CWD kind=$PROJMUX_SESSION_KIND"
tmux -L "$PROJMUX_SOCKET" set-option -p -t "$PROJMUX_PANE" @projmux_initialized 1
```

Make it executable with `chmod +x ~/.local/bin/projmux-post-create`, then add
this to `${XDG_CONFIG_HOME:-$HOME/.config}/projmux/config.toml`:

```toml
[hooks.post-create]
run = "$HOME/.local/bin/projmux-post-create"
```

### Project Startup Command

```toml
[startup]
run = "git status --short"
```

### Per Session GH_TOKEN By Repo

Save this as `~/.local/bin/projmux-gh-token`:

```bash
#!/usr/bin/env bash
set -euo pipefail
[ "${PROJMUX_RUNTIME:-}" = process ] && exit 0

case "$PROJMUX_CWD" in
  "$HOME"/source/repos/personal/*)  token=$GH_TOKEN_PERSONAL ;;
  "$HOME"/source/repos/work/*)      token=$GH_TOKEN_WORK ;;
  *) exit 0 ;;
esac

tmux -L "$PROJMUX_SOCKET" set-environment -t "$PROJMUX_SESSION" GH_TOKEN "$token"
```

Make it executable with `chmod +x ~/.local/bin/projmux-gh-token`, then add this
to `${XDG_CONFIG_HOME:-$HOME/.config}/projmux/config.toml`:

```toml
[hooks.post-create]
run = "$HOME/.local/bin/projmux-gh-token"
```

`set-environment` only seeds the session env that newly-spawned panes inherit;
it does not retroactively change the current shell. Open new panes via tmux
(`Ctrl-b c`, `Ctrl-b "`, etc.) to pick up the value.

Both examples use `post-create`, and an event has one `run` line. To use both,
call them from one line:

```toml
[hooks.post-create]
run = "$HOME/.local/bin/projmux-post-create; $HOME/.local/bin/projmux-gh-token"
```

## Troubleshooting

- **Nothing happens.** Work through these checks in order:
  1. Check that a `run` line exists for the event. `projmux hook list` shows
     the global and project entries. A project hook must be in
     `.projmux/config.toml` directly in the hook's `PROJMUX_CWD` directory,
     which is the session directory for `pre-create`, `post-create`, and
     `post-attach`. For `send-noti` it is the inherited `PROJMUX_CWD`,
     otherwise the nearest `.projmux` or `.git` root above the notifying
     process's working directory; see [Send Noti](#send-noti-working-directory).
     The runner does not look in parent directories. Without
     `PROJMUX_CWD`, `projmux hook list` uses `.projmux/config.toml` in the
     current directory, or walks up to the nearest `.projmux` or `.git`. When
     it shows a parent file, it says that sessions created in the current
     directory do not run it:
     `note: sessions created in <dir> do not run this file's pre-create, post-create, or post-attach hooks, [startup], or [env]; only sessions created in <root> do`.
     `projmux hook validate` prints the same note. `projmux hook trust` and
     `projmux hook untrust` without `<project>`, and `projmux hook edit
     <event>` without `--global` (inline or `--editor`), still act on the
     `<root>` file from such a directory and print the same note after their
     result line. The note is not printed from `<root>` itself, under
     `PROJMUX_CWD`, or when you name `<project>` or `--global`. It follows the
     UI locale; the text above is the `en-US` form. Move the file into the
     session directory, or create the session in `<root>`.
  2. Check for parse errors. If a file cannot be parsed, the whole file is
     ignored for that run and stderr shows
     `projmux: <event> hook: global config "<path>" could not be parsed: <reason>`
     or
     `projmux: <event> hook: project config ".projmux/config.toml" could not be parsed: <reason>`.
     `projmux hook validate` prints each file's status, for example
     `global   <path>   PARSE ERROR: line 2: value must be a quoted string`,
     and exits 1.
  3. Check that project hooks are on. `PROJMUX_PROJECT_HOOKS=off` or
     Settings > Labs > Project Hooks turns them off with no warning. Global
     hooks still run.
  4. Check trust. An untrusted or changed project config is skipped; see the
     trust item below.
  5. `post-attach` runs only when projmux switches a client from inside tmux.
     An attach from outside tmux does not run it.
  6. Check for legacy script files. Legacy files are never executed, whatever
     their execute bit: global
     `${XDG_CONFIG_HOME:-$HOME/.config}/projmux/hooks/<event>`, and project
     `.projmux/<event>` and `.projmux/hooks/<event>`. Most projmux commands,
     such as `projmux hook list`, scan them when they start. Help and
     read-only commands such as `doctor`, `get`, and `describe` do not:
     - A one-command script is moved into `[hooks.<event>] run` in the
       matching `config.toml` and renamed to `<path>.bak`. stderr shows
       `projmux: migrated legacy <global|project> hook <path> -> [hooks.<event>] run; original kept at <path>.bak`.
       An existing `run` for that event wins; the script is still renamed.
     - A multi-line script is left in place and not run. Every scanning
       command prints
       `projmux: legacy <global|project> hook <path> has <N> non-trivial lines; declarative migration skipped (multi-line scripts are no longer executed; rewrite manually as run = "bash -c '...'" or run = "./scripts/foo.sh")`.
     - A symlink is left in place and not run:
       `projmux: legacy <global|project> hook <path> is a symlink; declarative migration skipped (clean up via the source dotfiles repo)`.

     The project scan runs only when the projmux process has `PROJMUX_CWD` set
     to the repository, for example
     `PROJMUX_CWD="$PWD" projmux hook list --project`. Without it, project
     legacy files are ignored silently. A migrated `.projmux/config.toml` has
     new content, so it needs trust again.
  7. Check the execute bit of the program named in `run`. It needs its own
     execute bit, or use `run = "bash /path/script"`. Without it, stderr shows
     `[<event>] sh: 1: <path>: Permission denied` and then
     `projmux: <event> hook: global config hook: exited with status 126`.
     `.projmux/config.toml` itself does not need an execute bit.
- **`projmux: <event> hook: project config ".projmux/config.toml" requires trust; skipping in non-interactive context`**
  or
  **`projmux: <event> hook: project config ".projmux/config.toml" hash changed; trusted sha256=<old> current sha256=<new>; skipping in non-interactive context`.**
  Run the same projmux command from an interactive terminal to approve the file,
  or run `projmux hook trust [<project>]`, which prints `trusted <repo>` and
  the sha256. Without `<project>` from a subdirectory, it trusts the nearest
  project root and prints the scope note from check 1 of "Nothing happens".
  Set `PROJMUX_PROJECT_HOOKS=off` if project-local execution should be
  disabled.
- **`projmux: <event> hook: ... timed out after 5s`.** Long-running work
  belongs in a backgrounded child (`(slow-thing &) >/dev/null 2>&1`). The hook
  itself must return within 5s or projmux kills it. projmux runs the hook in
  its own process group and on timeout sends SIGKILL to that whole group, so
  children and grandchildren started by the hook stop too; if projmux itself
  receives SIGINT, SIGTERM, or SIGHUP while a hook runs, it kills the hook's
  group the same way before exiting. A process that left the group or session
  (for example via `setsid` or by daemonizing) is not killed, and SIGKILL gives
  no chance to clean up, so residue such as a stale `.git/index.lock` can
  remain; remove it by hand. Because the hook runs outside the terminal's
  foreground process group, a hook that reads `/dev/tty` directly is stopped
  (SIGTTIN) until the timeout. For `pre-create`, creation stops and the command
  fails with `pre-create hook for tmux session "<name>": timed out after 5s`.
- **`projmux: <event> hook: ... exited with status N`.** The hook returned
  non-zero. projmux logs once and moves on. A global hook shows
  `global config hook: exited with status N`; a project hook shows
  `project config ".projmux/config.toml": exited with status N`. For
  `pre-create`, this warning is not logged. Creation stops and the command
  fails with `pre-create hook for tmux session "<name>": exited with status N`.
- **Lines appear with `[post-create] `, `[pre-create] `, `[post-attach] `, or
  `[send-noti] ` prefixes.** Expected; hook stdout/stderr are multiplexed into
  projmux's stderr stream.

### Nonblocking CLI questions

An Agent can ask without holding its provider tool call open:

```sh
projmux agent question ask uid:<own-agent-uid> \
  --questions '[{"question":"Which build?","header":"Build","options":[{"label":"make (Recommended)","description":"Use the existing build"},{"label":"task"}],"multiSelect":false}]' \
  --expires-in 24h
```

Use the exact Agent UID supplied at creation. The required Agent reference is an
anchor, not caller authentication. The command records the question, confirms
that the expiry/outbox owner started, prints its question ID, and exits 0 without
waiting for an answer or provider turn. `-o json` prints `id`, `agentUID`,
`delivery`, `state`, `createdAt`, and `deadline`. Invalid question JSON or a
nonpositive or greater-than-seven-day duration fails before recording anything.
The default lifetime is 24 hours. Question arrays use AskUserQuestion's
`question`, `header`, `options`, and `multiSelect` fields; recommended labels are
preserved verbatim. The existing question-size and count bounds apply.
CLI questions have no masked native input surface: `isSecret: true` is refused
with `question-secret-native-only` before recording or starting an owner.
Existing CLI records with secret metadata cannot be answered, declined, or
dispatched as peer results; their answers are hidden from list JSON. Native
provider secret-question behavior is unchanged.

`agent question list`, `answer`, and `decline`, and the corresponding SDK
operations, include these questions with `delivery: "async-message"`. They remain
answerable while the same Agent is offline. A CLI question does not change Agent
interaction state, block peer messages, or consult the synchronous answering and
window settings. Existing synchronous AskUserQuestion behavior is unchanged.

Answers and non-answers are durable peer messages whose source and target are
both the asking Agent UID. They carry peer coordination authority; an answer is
not operator approval. The JSON payload has `kind: "projmux-question-result"`,
`questionId`, `status` (`answered` or `no-answer`), and either `answers` or,
for a non-answer, `reason` (`expired` or `declined`). New results are always one
message of at most 2048 bytes. `answers` keys are one-based question positions
(`"1"`, `"2"`, ...), in the original question order. Questions and options are
not repeated. No recommended option is automatically selected.

If the encoded result including all answers would exceed 2048 bytes, the entire
`answers` map is omitted and `answersFrom: "agent question list"` is included.
No partial or truncated answer is sent. The receiving Agent should run
`projmux agent question list uid:<asking-agent-uid> -o json`, find `questionId`,
and read the original questions and full answers there. List output retains the
original question-text answer keys; only the peer result uses positional keys.
For example, a small answer arrives as:

```json
{"kind":"projmux-question-result","questionId":"question-0123456789abcdef","status":"answered","answers":{"1":"yes"}}
```

This intentionally replaces the previous result format without a parallel
emission period: new results omit `questions` and never emit `part`, `total`, or
`data`. Existing persisted results/outboxes retain their original bodies,
message refs, attempts, receipts and uncertain-write handling, including
single-body results with question-text keys and multipart frames. For those
legacy frames only, concatenate decoded `data` strings in one-based `part`
order to recover the old result JSON. The compact message-ref namespace keeps
these formats distinct without changing the stored schema. Existing 4KiB
message and 8KiB provider-frame limits are unchanged.

The independent expiry/outbox process survives the creating command and provider
stop. It elects one dispatcher for the private `agent-questions/.cli-async/`
namespace. Startup readiness means a compact-capable owner is active or one
compatible candidate retains responsibility for taking over an older owner.
Concurrent starts share that admission; they do not accumulate waiting owners.
The candidate keeps running after readiness and begins dispatch only after the
previous owner releases the primary lock. No previous process is killed. Both
locks are released together under the question writer lock on idle exit, so a
concurrent question mutation cannot mistake a departing owner for its successor.
An answer waits there for the same UID's current route after resume/relaunch,
for up to 24 hours after result creation. A process Agent that is
[waiting to resume on a peer message](process-host-operations.md#waiting-to-resume-on-a-peer-message)
is woken by the answer instead. A deleted target ends with
`target-deleted`; a replacement Agent with the same name receives nothing.
`outcome`, `outcomeUnknown`, `resultDeadline`, and `resultReason` in list output expose delivery
settlement. `unknown` means a provider write cannot be disproved: never resubmit
it automatically. Delivery summaries retain bounded status evidence and reference the canonical
broker receipt. An existing ref must match the asking UID, peer authority and
complete result body; a conflict is unknown and is never accepted as success.
Delivery receipts and stable message refs prevent duplicate
submissions. A proved non-write refusal can retry with a new durable attempt ref,
with backoff bounded by the result deadline; uncertain writes cannot. An owner lost to host/process termination is recovered after the next successful
`agent resume`, `create agent`, question answer or
decline, or `config apply`. Read-only commands do not start background work.

The namespace has its own total budget of 64 records and 2MiB, with 24-hour
terminal retention. The budget includes reserved space for pending result and
bounded receipt/retry metadata; an answer that cannot reserve its outbox is
refused before replacing the waiting record. Waiting questions and undelivered outboxes are never evicted
to admit a new question; capacity is refused before recording. Legacy
`questions.json` and Codex `.async/questions.json` remain unchanged and readable
by older binaries. Older binaries do not see the new CLI namespace. Codex native
`delivery: "async"` questions retain their provider lifetime, original user-turn
answer delivery, and existing secret-answer rules; CLI `async-message` results
use peer delivery and survive provider generations.
