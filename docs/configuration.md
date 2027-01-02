# Configuration

Most users can configure projmux from `projmux settings`. Environment variables
are available for repeatable shell setup, managed machines, or advanced
overrides.

## XDG Base Directories

Paths in this guide written as `${XDG_CONFIG_HOME:-$HOME/.config}` and the like
follow one rule for `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `XDG_DATA_HOME`, and
`XDG_CACHE_HOME`. Surrounding whitespace is trimmed, and the value is used only
when it is an absolute path. An unset, empty, blank, or relative value
(`rel`, `./rel`, or an unexpanded `~/x`) is ignored as unset, as the
[XDG Base Directory specification](https://specifications.freedesktop.org/basedir-spec/latest/)
requires, and the default under `$HOME` applies instead:

| Variable | Default |
| --- | --- |
| `XDG_CONFIG_HOME` | `$HOME/.config` |
| `XDG_STATE_HOME` | `$HOME/.local/state` |
| `XDG_DATA_HOME` | `$HOME/.local/share` |
| `XDG_CACHE_HOME` | `$HOME/.cache` |

When `HOME` is unset or empty and the variable a path needs is not an
absolute path, that path has no location, and projmux never falls back to a
path relative to the working directory. A read of saved settings or state
keeps the built-in default and touches no file. A write writes nothing and
exits non-zero with a one-line reason naming the variables, such as
`HOME or an absolute XDG_CONFIG_HOME is required`. A path display such as
`projmux hook list` shows that reason in place of the path.

## Operational diagnostics state

Projmux keeps a private bounded operational journal at:

```text
${XDG_STATE_HOME:-$HOME/.local/state}/projmux/logs/operations.jsonl
```

There is no configuration switch for arbitrary fields or remote delivery. The
`projmux` state and `logs` directories are created/repaired to mode `0700`, and
the JSONL file is created/repaired to `0600` on POSIX systems. At more than
5 MiB, the writer atomically retains about the newest 2 MiB of complete valid
records. Lock ownership is maintained by the OS and acquisition waits no more
than 200 ms before the best-effort write is abandoned. See
[operational-diagnostics.md](operational-diagnostics.md) for safe field and
best-effort behavior. Existing `ai-ingest.log` and
`PROJMUX_*_DEBUG` settings remain separate and unchanged.

## Project Discovery

`projmux switch` combines pinned directories, live tmux sessions, and
discovered project roots.

When no explicit roots are configured, discovery uses weak probes only when
those folders exist:

- `~/source`
- `~/work`
- `~/projects`
- `~/src`
- `~/code`

It does not assume a canonical repo root.

Use `Settings > Global > Projects` for the normal interactive flow:

- `Primary discovery root` sets, changes, or clears the saved primary root.
- `Additional discovery roots > Add path` appends one directory to the saved
  workdirs list.
- `Additional discovery roots` reviews saved workdirs; each root's
  `Remove discovery root` removes it.

`Add path > Type path manually...` skips the filesystem scan and is useful
for large mounts, WSL paths, NFS paths, or temporary project roots.

The saved workdir file is:

```text
$HOME/.config/projmux/workdirs
```

This file does not follow `XDG_CONFIG_HOME`; see
[Setting Layers](#setting-layers).

It stores one absolute path per line. Lines beginning with `#` are comments.
The file is read only when no env root list is set.

Saved workdirs are a **scan source and nothing else**. Adding a root, and scanning one,
never registers a Registry Project: a discovered child is an unregistered
candidate until `projmux create project --root <path>` or opening it once from the
Projects sidebar registers that exact path. See
[upgrading.md](upgrading.md#discovery-no-longer-registers-projects).

## Project pins

Pins are presentation preferences, stored typed:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/pins
```

```text
projmux-pins v2
project proj-kwo4qozry2sr2ycij2g45zyvam
candidate /home/dev/src/scratch
```

A `project` pin references a Registry Project uid, so its displayed root and name
come from the Registry and the pin survives a rebind, a rename, and a missing
root. A `candidate` pin references a path no Project claims. Neither kind is a
discovery source and neither is managed identity.

`projmux pin project list [--kind project|candidate]` prints both collections with
their kind. `pin project add|remove|toggle <dir>` accepts the same directory
argument it always has and resolves it to a typed pin — exactly one Project with
that root makes the pin managed, none makes it a candidate, more than one is
refused — with `uid:<uid>` available to name a Project directly.

A pre-v2 file of bare paths is read without being rewritten and migrated only on
request with `projmux pin project migrate`; see
[upgrading.md](upgrading.md#pins-are-typed-and-migrate-on-request) for the
per-line outcomes and the ambiguity refusal.

## Legacy Project Layout Files

Older checkouts may still have named layout files under
`<project>/.projmux/layouts/*.toml`. projmux no longer reads, writes, trusts,
or deletes them; they have no effect and can be removed by hand.

## Keymap File

Settings > Keybindings is the normal in-app editor for action keys. It lists
actions with the current active keys and one state: Default, Custom, Available,
or Unbound. Open an action to see the action label, state, the action's
target/result/placement/anchor and shipped handler, a flat Keys list, and
Options. Create flows start from `+ Add key` or `Enter key name manually`,
deletion and `Test delivery` live under each key's detail, and action-level
state changes such as Unbind or Reset live under Options. Successful saves report the
keybinding as saved; failures identify the stage that failed.

Raw sequences that cannot be safely represented as a direct keybinding are not
persisted. Use Settings to save a custom key. When key delivery needs
terminal-layer remediation, first try the key in `projmux shell`, then run
`projmux setup` from the raw terminal, then use `projmux setup terminal` for
supported terminal adapters.

`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/keymap.toml` can also be edited by
hand. When the file is absent, generated tmux config stays on the built-in
defaults.

Supported schema:

```toml
schema_version = 2

[bindings."project-sidebar.toggle"]
keys = ["M-1", "M-a"]
sequences = ["C-k C-p"]

[bindings."window.create"]
keys = ["C-t"]

[bindings."project-sidebar.project.pin-toggle"]
keys = ["M-p", "p"]

[bindings."resource-inspector.open"]
keys = ["M-u"]
```

Each table is `[bindings.<action-id>]`. Supported keys are:

| Key | Meaning |
| --- | --- |
| `keys` | A list of no-prefix tmux plain chords such as `M-a`, `C-t`, or `M-S-Left`. |
| `plain` | Legacy single-primary replacement. Still read, but not written by Settings. |
| `sequences` | Additive two-to-four-stroke triggers such as `C-k C-p`; manual-file/runtime support only in Phase 0. |

The root `schema_version` marker is the file's own version. A file without one
is v0 and uses the runtime action ids (`ProjectSidebarToggle`, `new-window`,
`Sidebar:PinProject`); v1 uses canonical dotted ids, and
`schema_version = 2` adds `sequences`. All versions read — the v0 spelling of
every action is a permanent read alias — and migration to v2 runs at
`projmux config apply` or at the first Settings key save. A v1 migration is a
marker-only edit with a digest-named pre-v2 backup. [docs/keybindings.md](keybindings.md#schema-versions) has the full
table, the upgrade ordering and the downgrade procedure.

This marker is a separate version domain from the CLI resource registry's
`apiVersion: projmux.io/v1alpha1` / camelCase `schemaVersion: 5` envelope. The
two have separate markers, separate backups and separate rollbacks; neither one
failing affects the other. A successful Registry v1–v4 → v5 migration keeps its
private repair/loss evidence at `<exact-versioned-backup>.migration-report.json`,
including that backup's absolute path and SHA-256; failed or repeated passes
publish no report.

See [Registry schema and backup/restore](registry.md) before upgrading the
Registry storage version or reverting the binary.

Legacy `prefix = ...` entries still parse during migration so existing files
do not break. Settings preserves existing prefix entries when rewriting the
file, but does not create new prefix keys, and generated tmux config no longer
binds the old action prefix chords.

Settings > Keybindings names `AISplitPickerToggle` as the AI split popup
picker toggle. That action opens or closes the picker UI and is separate from
the direct AI pane actions, `ai-split-right` and `ai-split-down`. The direct
actions create a new managed AI pane each time they run, leaving existing AI
panes in place. `right` and `down` choose where the new pane is created.

Use an empty `keys` list to disable direct plain keys for the action when
editing the file by hand:

```toml
[bindings."project-sidebar.toggle"]
keys = []
```

In Settings, reset removes the saved override and returns to the built-in
default. Popup *mode* names such as `sessionizer-sidebar` are not action ids and
resolve to nothing; a migration preserves such a table and reports it rather
than remapping it. Internal picker commands keep surface-local conflict domains
under their canonical ids (`session-picker.*`, `notification-sidebar.*`,
`project-sidebar.*`, `settings.*`) and remain visible in Settings when
catalogued.

`resource-inspector.open` (v0 `Resources:Open`) is a user-configurable direct
popup action with no built-in shortcut. Every configured alias renders the
canonical client-scoped body
`projmux internal tmux popup-toggle --client #{client_tty} resource-inspector`; pressing
the same alias again closes only that client's popup. It remains available on
Linux/tmux even when the `Status Bar > Resources` live-resource segment is off.

The Settings writer is deterministic and rewrites the supported saved subset
only. If the existing file has parse errors or unknown action IDs, Settings
shows the keymap error row and refuses to overwrite it until the file is fixed.

The file currently affects generated tmux config from `projmux config render
standalone`, `projmux config render app`, `projmux config apply`, the hidden
`projmux internal tmux install` / `install-app` installer plumbing, and `projmux shell`.
The render routes never write the keymap; `projmux config apply` migrates it
first and only applies once that succeeds. Terminal remediation adapters such as
Ghostty and Windows Terminal install built-in plain-byte mappings where needed;
they do not read `keymap.toml` or copy saved keys into terminal configs.
Changing terminal-layer mappings still requires rerunning `projmux setup
terminal` and restarting the terminal where that terminal requires it.

When a chord is overridden, projmux emits unbinds for both the stale default
chord and the replacement before binding the merged action. Popup and floating
UI actions still route through `tmux popup-toggle`, so pressing the same
configured key opens and closes the popup.

## Theme Resolver Foundation

Theme is a global user preference. The effective theme resolves from the global
user theme plus a built-in fallback only:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/config.toml
built-in fallback preset
```

Settings edits the global `[theme]` in
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/config.toml`. The Effective theme
view shows the final global > built-in fallback value for each field with
source labels: `global` or `fallback`. Saving or resetting a theme
value live-applies it: projmux regenerates the generated tmux config and, when
Settings runs inside tmux, `tmux source-file`-reloads it so a running server
repaints immediately. Outside tmux the save still succeeds and the report
prints `Next: run \`projmux config apply\`` to sync a running server.

The `background`, `surface`, `status_background`, `surface_active`, and
`pane_active_bg` tokens additionally accept the value `default` ("Terminal
default" in Settings) to keep that role at the terminal background. Priority is
**explicit `default` > preset fill > unset (fallback)**, so picking a preset and
then setting (for example) `background = "default"` keeps every other token
preset-filled while the pane body stays at the terminal default (`window-style
"bg=default"`). Set `surface = "default"` separately when popup/native frame
backgrounds should inherit the terminal background, set
`status_background = "default"` when the bottom status line should do the same,
and set `pane_active_bg = "default"` when the active pane should not be tinted.
`default` is only valid on these background-like tokens. See
`docs/theme-palette.md` for the full sentinel contract.

Project `.projmux/config.toml` `[theme]` is **deprecated and ignored**: it is no
longer an effective theme source and does not influence the native picker,
statusbar, popup, or any tmux chrome. Settings has no Project theme tab, project
override editor, project theme reset action, or `project` source label — both
the global theme editor and the effective theme view live under the Global tab.
See `docs/upgrading.md` for the migration note for existing project `[theme]`
users.

Renderer adapters can apply an already resolved `EffectiveTheme` to native
picker frame `surface` / `chrome_foreground` SGR, tmux window background tokens,
and the bottom status bar `status_background` token. Settings and native project
picker surfaces load global `[theme]` values through the shared effective-theme
source. Native picker frames also apply the built-in fallback `surface` /
`chrome_foreground` tokens so picker-owned padding, empty rows, footer rows, and
preview gaps do not inherit the terminal default background.

Active pane focus is part of the theme app chrome. The active pane is marked by
an active border (`pane-active-border-style`, fallback cyan `colour51`, the
public `focus` token) and a subtle dark background tint (`window-active-style`,
fallback `colour234`, the public `pane_active_bg` token); inactive panes follow
the public `background` token (tmux `window-style`, unset keeps `bg=default`).
tmux draws a single shared border between adjacent panes, so a full active-pane
rectangle is not guaranteed; focus is reinforced by the tint plus the
`pane-border-status top` topic line. This chrome preserves `pane-border-status
top`, pane topics, AI badges, and visible pane labels.

Native picker popups launched through `projmux internal tmux popup-toggle` also pass a
per-popup tmux 3.4 `display-popup -s` body style using the effective theme
`surface` / `chrome_foreground` tmux tokens (popup/native backgrounds follow
`surface`, while the bottom status bar follows `status_background`). This styles
only the tmux popup body
before the native renderer draws. It does not set global `popup-style` or
`popup-border-style`, and it does not change shell pane backgrounds,
`default-style`, `window-style`, OSC terminal backgrounds, or the general
status/window palette.

Resolver schema shape:

```toml
[theme]
preset = "projmux"
background = "default"
surface = "default"
status_background = "#182226"
surface_active = "#2c383d"
chrome_foreground = "#d8e0e4"
text_primary = "#d8e0e4"
muted = "#75848c"
accent = "#7ac7ad"
critical = "#ff6b6b"
warning = "#ffcc66"
progress = "#ffcc66"
success = "#5faf87"
action_required = "#ffaf00"
pane_active_bg = "default"
focus = "#00ffff"
provenance = "#ff8700"
```

`text_primary` controls primary content text in native terminal-rendered UI.
`chrome_foreground` controls frame, title, search, status, border-adjacent, and
other app chrome foreground roles. The older `foreground` key is still accepted
as a legacy alias/fill value: when present, it fills `text_primary` and
`chrome_foreground` unless either new key is explicitly set. New configs should
prefer the split keys, and Settings presents the split names rather than
encouraging writes to `foreground`.

`progress`, `success`, and `action_required` are the AI/status colors (progress
yellow, success green, action-required amber-orange). `action_required` is the
AI "needs input/approval" badge color and is intentionally independent of
`critical` — repainting `critical` never changes it. `pane_active_bg` is the
active-pane background tint, and `focus` is the active-pane border color. Each
of these is a public token: leave it unset to keep the historical built-in
color, or set it to repaint the matching chrome.

`provenance` is the compact usage label color for a provider row whose numbers
came from a fallback data source rather than its authoritative one (today: a
Codex row outside a healthy app-server). It is independent of `warning` and
`critical`, which stay reserved for usage thresholds, and of the ordinary AI
label color; the fallback value is orange. See `docs/usage-tracking.md` for what
the label looks like and `docs/theme-palette.md` for the preset contract.

Supported presets are `projmux`, `high-contrast`, `blue-hour`, `carbon-violet`,
`daylight`, `ember`, `forest`, and `rose`. `daylight` is the fully-light
preset; the others are dark. Preset colors paint projmux chrome only (status
bar, popups, pane borders/tint) — pane contents follow the terminal theme, so
`daylight` pairs best with a light terminal theme. A preset fills
missing color tokens, and explicit color tokens override preset values. Tokens
the global theme leaves unset fall through to the built-in fallback preset.
Terminal-default backgrounds are configured per token with the `default`
sentinel rather than through separate terminal preset variants.

Unknown presets and invalid color values invalidate only the global theme
source and produce resolver warnings; the built-in fallback still resolves
normally.
Colors are `#RRGGBB`. Settings edits colors through a preset selector, swatch
rows, and a hex input page. Native truecolor renderers and tmux style roles use
the exact hex value; 256-color mappings are retained only for renderer paths
that explicitly require xterm `colourN`/ANSI-256 colors. Generated tmux config
adds `xterm*:RGB` to `terminal-features` so capable terminals render exact
theme hex values instead of tmux downsampling them to the nearest 256-color
entry. It also adds `xterm*:hyperlinks` (tmux 3.4 or newer) so OSC 8 links
emitted by programs in a pane reach the outer terminal and are clickable there
when that terminal supports OSC 8; clicking is not guaranteed in a terminal that
does not. A client that is already attached must reattach to pick this up. The
theme has no font keys: `font_family` and `font_size` were removed in
Phase 1b because tmux/ANSI rendering cannot force a terminal font. Leftover font
keys in an existing config are accepted but ignored. See `docs/upgrading.md`.

## UI Locale

The UI locale can be pinned globally or left on automatic detection.

Preferred interactive path:

- `Settings > Appearance > Language / Locale`

Global config path:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/config.toml
```

Schema:

```toml
[ui]
locale = "auto" # auto | en-US | ko-KR
```

Resolution priority is:

1. `PROJMUX_LOCALE`
2. global/user `[ui] locale`
3. auto-detected environment: `LC_ALL`, then `LC_MESSAGES`, then `LANG`
4. built-in fallback `en-US`

`auto` means detect from the environment. In Settings, the `auto` detail shows
the currently detected locale and source. Supported UI locales are `en-US` and
`ko-KR`; unsupported tags fall back to `en-US` and the Settings detail shows a
warning with the unsupported value and source.

Project-local locale override is not part of the runtime policy. Locale is a
user/global preference in this release.

## Codex app-server health

Settings > AI includes a read-only `Codex control plane` row. It reports one of
`App Server`, `Hook fallback`, or `Unavailable`, together with the existing
effective reason. Endpoint readiness, running executable/version, official
daemon-manager ownership, and remote-control capability are separate closed
axes. Separate `probe_reason` and `install_capability` fields preserve the
app-server root cause and bounded PATH/managed-payload topology. Lifecycle
outcome/reason and sanitized CLI, managed, and running versions remain
independent. Read-only surfaces report `not-attempted/read-only`.
`projmux doctor --section integrations` and explicit support reports expose the
same bounded fields without executable/socket paths, prompts, tokens, process
output, or response payloads.

There is no app-server source setting or environment override. Authority is a
capability result, not a preference: Projmux probes the existing local control
socket through `codex app-server proxy`, reads official manager evidence through
`codex app-server daemon version`, and reads remote-control state through
`remoteControl/status/read`, all with short timeouts. An older endpoint that
does not expose the last method reports `unsupported` on that axis without
hiding endpoint readiness. Doctor, Settings, and support reports never start or
otherwise mutate the daemon, configuration, login state, or control socket.

An `external-cli-only` install capability acknowledges that the ordinary CLI
exists while the canonical managed daemon payload was not observed. It does
not identify a package manager. Install topology is not manager ownership:
only the official daemon response's backend field proves a managed process.

The Codex integration has a lifecycle seam for later native features. Only an
actual native user action may use it. A ready unmanaged, version-skewed, or
ownership/version-unknown endpoint is refused without mutation and reports the
shared-client interruption risk plus bounded operator recovery. Only an exact
missing or connection-refused default control socket is start-eligible. That path invokes the
official idempotent `codex app-server daemon start` command at most once per
in-flight process decision, then retries proxy initialization with a bounded
backoff. Projmux never automatically stops, kills, restarts, adopts, or enables
remote control on the shared app server.

The start command does not pass on the caller's tmux identity: `TMUX`,
`TMUX_PANE`, and Projmux's private Pane anchor are removed from its
environment. The daemon is shared by every Codex Agent and outlives the command
that started it, and a Codex Agent's shell commands run as its children, not
inside the Agent's Pane. Those commands therefore run outside tmux:
selectorless Pane or Agent commands resolve no current Pane, `agent message
send` needs `--source uid:<agent>`, and a runtime change such as `delete pane`
needs `--socket` like any other caller outside tmux. A daemon that is already
running keeps the environment it was started with until it is restarted with
`codex app-server daemon restart`; until then its shell commands may still see
the Pane of whoever started it, so name the target explicitly.

The `Codex` row in the provider picker launches immediately through the
canonical create route. It does not start or probe the app-server, call
`model/list`, or add `--model` or `model_reasoning_effort`; the Codex process
therefore keeps its own configured defaults. The picker has no per-launch model
or effort row.

`projmux agent review` starts `review/start` only for a Running Codex Agent whose
Registry Agent, owned Pane, activation generation, stored thread, and live Pane
thread all match exactly. Review availability is based on the negotiated
app-server version for that connection and is confirmed by the method call;
Codex 0.149 does not advertise a separate review capability bit. Older versions
or a method-not-found response are reported explicitly as unavailable. The
initial `review/start` response is projected into Agent interaction lifecycle;
the lifecycle observer described below owns later app-server terminal events.

A natively created or resumed Codex Agent keeps a lifecycle
observer on its exact Agent UID, Pane UID/runtime handle, activation generation,
and thread ID. While its initialized proxy connection and snapshot are current,
the app server is the only attention authority: active, idle, waiting for input,
and exact unresolved approval requests project the Agent interaction and badge.
The native observer refreshes a continuing turn or wait before the 30-minute
interaction freshness window expires. A `requestUserInput` request projects
`input_required` even before a separate thread-status update arrives; its
resolution or the turn's completion releases that state. When the question
channel is on, blocking Codex questions can be listed and answered through
`agent question list` and `agent question answer`.
An exact successful `turn/completed` projects response-complete and queues a
completion notification with the last agent message (or `Ready` if none is
available). A failed turn or `systemError` queues a critical `error` notification
and sends an OS notification when desktop delivery is enabled. HTTP 401 is
identified without copying the provider error text or credentials. Interrupted
turns become idle. Disconnect
and thread unload first invalidate the epoch and clear stale attention, then
enable hook fallback. A reconnect starts a new epoch from `thread/read`; events
from older epochs or other identities are ignored.

`describe agent` and the Codex Agent event Settings page report the effective
lifecycle source, a closed reason, and active/pending/inactive epoch status.
The observer holds the latest agent message only until completion delivery;
the notify queue applies its 80-rune text limit. These diagnostics never retain
prompts, reasoning, output, approval reasons, or diff content. Settings
aggregates multiple live Codex Panes as counts and says
`mixed` when native and fallback authority coexist.

Projmux does not install, bootstrap, restart, stop, or reconfigure the Codex
daemon, does not stop the shared daemon when Projmux exits, and does not manage
Codex authentication. There is no custom socket or remote-control setting.
The semantic approval/completion policy below drives the same badge, queue, and
desktop intent for both app-server and hook-fallback authority. Existing
`ai-hook-actions.json` values remain byte-for-byte unchanged and, when an exact
runtime override exists, take precedence only while hook fallback is current;
they are never inferred or copied into the semantic policy store.

## Split Start Directory

New splits start in the owner Project root. `[ai] split_cwd_from = "pane"`
starts UI splits in the active Pane's live directory instead, while that
directory is inside the owner Project root. Settings exposes the same value as
`AI > New splits start in` (`Project root` / `Current Pane directory`); choosing
one writes only the global `[ai] split_cwd_from`.

Config paths (global and project both honored):

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/config.toml  # global
<project>/.projmux/config.toml                        # project
```

Schema:

```toml
[ai]
split_cwd_from = "project" # project|pane; where a new shell or Agent split starts
```

Resolution depends on who starts the split.

**CLI** (`create pane`, `create agent`, and the provider shortcuts) — the flag
only:

1. `--cwd-from project|pane`
2. otherwise `project`

The CLI opens no config file for this decision. A CLI result is determined by
its arguments, so scripts and automation keep starting in the Project root when
someone changes this setting.

**UI** (keybinding splits, the launcher, the resume picker's new row, and the
Pane menu) — the config tiers:

1. an explicit per-call value (flag)
2. project `[ai] split_cwd_from`, read from the owner Project root
3. global/user `[ai] split_cwd_from`
4. built-in default (`project`)

There is no environment override, and an unknown value skips its own tier. The
project tier is always read from the owner Project root, so where a Pane sits
never changes which config decides. The Settings row shows the UI result and the
tier that decided it (`project`, `global`, or `default`).

With `pane` selected, the active Pane is the origin of the split: the Pane a
keybinding ran in, the Pane a right-click menu was opened on, or the anchor Pane
a CLI create resolved. Its live directory is used only when it is inside the
owner Project root. `$HOME`, another registered Project tree, a directory that no
longer exists, and an unreadable directory all start in the Project root and
report one line naming the reason and that root — on stderr for a CLI create
with `--cwd-from pane`, and as one client message for a split started from the
UI. A split is never refused for this reason. `--cwd` on `create agent` still
names the Agent working directory outright and ignores this setting.

## Enabled AI Providers

Disabled providers are a central policy, stored in
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-enabled-agents`, that the CLI
honors as well as the UI: `create agent`, `create window --provider`, and
`agent resume` refuse a disabled provider, and the refusal names the command
that re-enables it.
`projmux config providers` lists every provider as `<id> enabled` or
`<id> disabled`; `projmux config providers --enable <id>` and
`--disable <id>` change one through the same writer as
`Settings > Global > AI > Enabled providers`. A missing file means every
provider is enabled; disabling every provider persists as none enabled.

## New AI Window Default

The mode a new AI window opens with has a central default, one word stored
at:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-new-window-mode
```

The word is one of `claude`, `codex`, `antigravity`, `selective`, `resume`,
or `shell`. In the terminal the mode resolves in this order: the TUI split
default `tmux-ai-split-mode` when it holds one of those words, then this
central file, then `selective`. A missing, empty, or invalid TUI value falls
through to the central file; a missing, empty, or invalid central file means
not set.

`projmux settings` and `projmux config edit --set` keep writing
`tmux-ai-split-mode`. `projmux config edit --set` rejects any other word with
exit 2 and leaves the file unchanged. No command writes the central file yet;
edit it by hand or from another front end.

## AI Resume Picker

The Agent resume picker lists the most recent
deduplicated Claude/Codex/Antigravity resume sessions. The number of rows it
shows and how far below the current directory it scans are both configurable;
the defaults are 30 rows and depth 0 (the current directory only).

Preferred interactive path:

- `Settings > Global > AI > Agent Resume Picker` (`Picker limit`, `Scan depth`)

Config paths (global and project both honored):

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/config.toml  # global
<project>/.projmux/config.toml                        # project
```

Schema:

```toml
[ai]
resume_picker_limit = 30 # 1-100; how many recent sessions the picker lists
resume_scan_depth = 0    # 0-8; include sessions started in cwd child dirs
```

Resolution priority (each key resolves independently) is:

1. `PROJMUX_AI_RESUME_PICKER_LIMIT` / `PROJMUX_AI_RESUME_SCAN_DEPTH`
2. project `[ai]` key
3. global/user `[ai]` key
4. built-in default (`30` rows, depth `0`)

`resume_picker_limit` is clamped to `1`-`100`; a missing or non-positive value
falls back to the default. `resume_scan_depth` is clamped to `0`-`8`: depth `0`
lists only sessions whose recorded working directory matches the current one
(the historical behavior), while depth `N` also lists sessions started up to `N`
levels below it — useful from a monorepo or parent directory. The match is a
path-tree filter on each session's recorded cwd, so parent and sibling
directories are never included. At depth `>0` the picker adds a relative-cwd
column (`./`, `./web`, `./api`) so child-directory sessions are easy to tell
apart. A missing or zero depth is identical to the historical behavior. Settings
edits write the global config.

Codex uses the local app-server conversation catalog as its primary source.
Each picker invocation follows opaque `thread/list` cursors to completion with
explicit `cli`, `vscode`, and `appServer` source kinds, non-archived filtering,
provider recency ordering, and exact-cwd filtering at depth 0. Wider depth is a
bounded client-side path-tree filter. Native rows use the exact thread id, the
provider-owned name (or only a short id when unnamed), git branch, and runtime
status; prompt preview and transcript turns are never read for titles. If the
native catalog is unavailable, unsupported, malformed, or returns invalid
pagination, that invocation discards all native rows and performs one rollout
fallback. The picker annotates Codex rows with source, confidence, runtime
status, and a closed fallback reason, so native and rollout rows are never
silently merged.

Antigravity uses the upstream v1.1.12 current-storage boundary before its
legacy history fallback. `cache/last_conversations.json` contributes the latest
UUID mapped to a matching workspace; `cache/conversation_metadata.json`
contributes only rows that carry a valid UUID, workspace URI/path, and summary.
Both require an exact regular `conversations/<uuid>.db` and use only its
existence/mtime. They do not open SQLite content and do not treat `.db-wal`,
`.db-shm`, symlinks, or arbitrary paths as conversations. The cache provides a
latest-session floor rather than complete history. Missing/malformed cache,
workspace-less metadata, and stale mappings degrade to legacy `history.jsonl`
without changing the shared exact/depth/sort/cap behavior.
Live hook resume metadata is a separate high-confidence lane and is not a
disk-picker candidate.

## Release channel

Which release line this install is offered updates from. The axis is orthogonal
to the install path: every installer can be judged on either channel.

Files:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/config.toml  # global/user
```

Schema:

```toml
[update]
release_channel = "rc"   # "stable" (default) or "rc"
```

Set it from Settings > About > Updates > Release channel. The default is
`stable`, and it is the default in the strong sense: an install that has never
touched the toggle, an empty value, and a channel this binary does not
recognise all resolve to `stable`, so no configuration mistake can put an
install on prereleases it never asked for.

Resolution priority is:

1. `[update] release_channel`, once the key exists
2. `PROJMUX_RELEASE_CHANNEL`
3. built-in default (`stable`)

The stored setting takes the axis away from the environment only once it
exists, which is why merely opening the Settings row does not write it. An
install driven by `PROJMUX_RELEASE_CHANNEL` therefore keeps its opt-in until
somebody actually uses the toggle — and after that, turning the toggle off puts
the install back on the stable line even while the environment variable is
still set. Turning it off does not downgrade a prerelease that is already
installed; that install stays put until its stable line ships.

## Environment Variables

| Variable | Purpose |
| --- | --- |
| `PROJMUX_PROJDIR` | Explicit primary project root. Accepts an OS-native PATH-style multi-value: the first non-empty entry is the primary root and later entries are prepended to managed-root discovery. The primary value is memoized to `$HOME/.config/projmux/projdir` (see [Setting Layers](#setting-layers)). The legacy `PROJDIR` and `RP` env vars are no longer honored. |
| `PROJMUX_MANAGED_ROOTS` | Search-root override. Uses the OS-native path-list separator and takes priority over the saved workdirs file and default weak probes. |
| `TMUX_SESSIONIZER_ROOTS` | Legacy alias still honored at runtime for managed roots. |
| `PROJMUX_LOCALE` | UI locale override. `auto` resumes detection; `en-US` and `ko-KR` pin supported locales. Unsupported tags fall back to `en-US` and surface a Settings warning. |
| `PROJMUX_NOTIFY_HOOK` | External executable that receives AI desktop notifications instead of the built-in Linux/WSL sender. Separate from declarative `[hooks.send-noti]`. |
| `PROJMUX_AI_RESUME_PICKER_LIMIT` | Overrides the AI resume picker row count (`[ai] resume_picker_limit`). Clamped to 1-100; takes priority over project and global config. |
| `PROJMUX_AI_RESUME_SCAN_DEPTH` | Overrides the AI resume picker cwd-tree scan depth (`[ai] resume_scan_depth`). Clamped to 0-8; takes priority over project and global config. Depth 0 keeps the exact-cwd behavior. |
| `PROJMUX_NOTIFY_HOOK_DEPTH` | Internal recursion guard for `send-noti` hooks. Depth `>= 1` suppresses nested hook dispatch while still allowing the queue write itself. |
| `PROJMUX_NOTIFY_EXPIRE_MS` | AI desktop notification expiration in milliseconds. Defaults to `5000`; unset, zero, negative, and non-numeric values fall back to the default. |
| `PROJMUX_DESKTOP_NOTIFY_MODE` | OS desktop notification mode override. `off` / `none` / `notify` (case insensitive). When set, this takes priority over every other resolution rung. The in-app notify queue is not affected. The retired `raise` / `auto-raise` / `autoraise` literals are still accepted and read as `notify`. |
| `PROJMUX_DESKTOP_NOTIFY` | Legacy on/off override kept for backward compatibility. `on` maps to `notify`, `off` maps to `none`. Honored only when `PROJMUX_DESKTOP_NOTIFY_MODE` is unset. |
| `PROJMUX_WSL_TOAST_ICON_DIR` | Directory used when copying the WSL toast icon into a Windows-readable path. |
| `PROJMUX_USAGE_STATE_DIR` | Override directory for AI usage snapshots. Defaults to `<state>/projmux/usage`. Point this at a synced directory to share authoritative usage across machines. The value is used as given, with no `~` expansion. |
| `PROJMUX_USAGE_DEBUG` | When non-empty, prints adapter errors from the `projmux internal status usage` renderer to stderr. |
| `PROJMUX_USAGE_LIMITS_PATH` | Deprecated. Read but ignored; limits now come from upstream APIs and local Codex rollout state. |
| `PROJMUX_SESSIONSTATE_AUTOSAVE` | Ignored. Project snapshots and their auto-save were removed. |
| `PROJMUX_SESSIONSTATE_DEBUG` | Ignored. It only gated stderr for the removed quiet autosave. |
| `PROJMUX_FOCUS_DEBUG` | When non-empty, `projmux focus` prints one telemetry line to stderr with the target, session, window, pane, socket, client, source, and kind. |
| `PROJMUX_INSTALLER` | Installer source hint used by update flows. npm installs set this automatically; advanced release installs can set `github-release`. |
| `PROJMUX_RELEASE_CHANNEL` | Release channel the update judgment is made against, orthogonal to `PROJMUX_INSTALLER`. Only an exact `rc` opts in; unset, empty, and unrecognised values all mean the default `stable` channel, which never sees a prerelease. An rc install is answered with whichever of the stable and rc lines is newer, so it returns to stable as soon as that line ships. Read only until `[update] release_channel` exists; see [Release channel](#release-channel). |
| `PROJMUX_SHELL_UPDATE_CHECK_TIMEOUT_MS` | Timeout in milliseconds for the best-effort release check attempted by `projmux shell` when the update cache is missing or stale. Invalid, zero, or negative values use the default. |

## Welcome State

`projmux shell` still reads and rewrites legacy per-version welcome state under
the projmux state directory for attach-popup compatibility, normally:

```text
${XDG_STATE_HOME:-$HOME/.local/state}/projmux/welcomed-v<version>.json
```

The current schema is:

```json
{
  "version": 1,
  "last_welcomed_version": "0.6.3",
  "welcomed_at": "2026-05-21T00:00:00Z",
  "skip_version": "0.6.3",
  "skipped_at": "2026-05-21T00:00:00Z"
}
```

This file no longer suppresses the shell-entry welcome. `skip_version` and
`last_welcomed_version` remain readable for legacy state and pending attach
popup compatibility, but the automatic shell prompt now uses release skip state
instead.

Update prompt skips are stored by latest release tag under the update cache
directory:

```text
${XDG_CACHE_HOME:-$HOME/.cache}/projmux/update-skip.json
```

When `tag_name` matches the fresh cached latest release tag, `projmux shell`
continues without offering the update actions. A newer latest tag makes the
prompt eligible again.

Example:

```sh
export PROJMUX_PROJDIR="/main/repos:/srv/work/repos"
```

On Linux and macOS the separator is `:`. On Windows-style paths the separator
is `;`.

## tmux Primary Discovery Root Option

The switch command also reads this tmux option:

```tmux
set-option -g @projmux_projdir /path/to/repos
```

An env `PROJMUX_PROJDIR` value takes priority over the tmux option. The tmux
option takes priority over the saved projdir file.

The saved projdir file is `$HOME/.config/projmux/projdir`. It does not follow
`XDG_CONFIG_HOME`; see [Setting Layers](#setting-layers).

## Default Agent Host

`projmux config agent-host` prints `default tmux` or `default process`.
`projmux config agent-host --default tmux|process` saves the preference in
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/agent-default-host`. Settings > AI >
Default agent host and the SDK's `ConfigAgentHost` read and write this same
central file. Missing, empty, or invalid stored content reads as `tmux`;
invalid command or SDK input is refused before writing.

Public CLI `create agent` (including `--create-window`), provider shortcuts,
and `create window --provider <Agent provider>` follow this setting when
`--host` is omitted. Unset or `tmux` preserves tmux behavior. Inferred `process`
returns after verified detached startup and survives caller exit or stdin EOF.
Explicit `--host tmux|process` overrides the setting; explicit process retains
foreground ownership. On Agent routes and shortcuts, explicit `--detach=true`
or `--detach=false` overrides the process lifetime. Direct Window creation does
not accept `--detach`. Shell-only Windows/Panes, internal TUI topology, SDK
creation, and existing Agent resume keep their existing contracts.

With `process`, `agent relaunch` of a process Agent also detaches when neither
`--detach` nor `--host` is given: the command returns and the Agent keeps
running. `--detach=false` keeps it in the foreground. With `tmux`, and for a tmux
Agent, relaunch is unchanged.

A create run by a process-hosted Agent without `--host` creates a
process-hosted Agent with detached startup, even when the saved default is
`tmux`. The caller is the one observed from the process chain; `--creator`
does not change the host. An explicit `--host tmux` wins, and a tmux Agent or a
person in a terminal follows the saved default.

Process creation requires Claude, Codex, Antigravity or Grok and an exact Project or Window.
Promptless Claude keeps the existing explicit process/detached behavior.
Unsupported providers, fan-out, Pane anchors, placement, interactive modes, and `-o pane-id` fail before creation, with no tmux
fallback. Use `--host tmux` for tmux topology. Saving the preference does not
move existing Agents or change question and permission settings.

## Idle Agent Sleep

`projmux config agent-idle-sleep` prints `after <duration|off>`.
`projmux config agent-idle-sleep --after <duration|off>` saves how long an idle
Agent is kept running, in
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/agent-idle-sleep`. Settings > AI >
Idle agent sleep and the SDK's `ConfigAgentIdleSleep` read and write this same
central file. The duration is a Go duration of at least `1m`, such as `45m` or
`1h30m`; `off` turns sleep off. A missing file reads as `30m`, and stored content
that is not a valid value reads as `off`. It also reads as `off` when the
configuration directory cannot be resolved, for example without `HOME`. Invalid
command or SDK input is refused before writing.

Only a detached headless Claude or Codex Agent is put to sleep; a running owner reads the
setting again as it goes, so a change applies without a restart. See
[Idle sleep](process-host-operations.md#idle-sleep).

## Experimental: Small Idle Helper For Claude

Each process-hosted Claude Agent has one helper process that waits for messages.
With this setting, the helper hands its sockets to a small program,
`projmux-idle-helper`, once the Agent is registered. The program waits in its
place and starts projmux only while a message is handled, which takes far less
memory while the Agent is idle. Delivery, replies and permissions do not change.

It is off unless this file says `on`:

```sh
echo on > "${XDG_CONFIG_HOME:-$HOME/.config}/projmux/experimental-claude-idle-helper"
```

There is no command or Settings row for it. A helper reads the file once, when
its Agent starts, resumes or compacts; running helpers keep what they have, so
remove the file and resume an Agent to go back. It works on Linux only, and only
for process-hosted Agents. When `projmux-idle-helper` is not beside the running
`projmux`, speaks another version, or cannot be started, the ordinary helper
keeps serving and records why; see
[operational diagnostics](operational-diagnostics.md).

The program comes with the Linux release archives and npm packages, and with a
source install on a machine that has Rust. `go install` does not build it.

## Agent Question Answering

How a Claude Agent's `AskUserQuestion` or a Codex Agent's blocking
`requestUserInput` is answered is one word stored at:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/agent-question-answering
```

| Value | Way | Meaning |
| --- | --- | --- |
| `claude` (default) | 1 | The provider shows its own question prompt; projmux stays out of it |
| `projmux` | 2 | projmux records the question for `projmux agent question list` and `answer`; Claude and native Codex also open the question picker in a tmux popup |

Set it with `projmux config agent-questions --answering <claude|projmux>`,
or write the file. The setting applies to every Claude and native Codex Agent on this machine. The value
is read case-insensitively with surrounding whitespace ignored. A
missing, empty, or unreadable file, and any other value, is way 1. Legacy per-Agent annotations have no effect. `agent question enable` and
`disable` remain deprecated compatibility commands: they validate the target
and succeed with a no-effect receipt, without changing Registry, settings, or
waiting questions. Codex handles only blocking app-server requests; a Codex Agent on the
plain CLI lane has no app-server question channel. Tmux secret questions stay
in Codex's own input surface; unmasked popups and CLI secret argv are refused.
Process Agents have no terminal: native questions use question-only typed IPC
against the exact owning host. Parsed prompts and opaque question IDs can be
read through `ReadExactProcessQuestions`; `AnswerExactProcessQuestion` accepts
typed selections, including secret text from a masked body. Provider tokens,
raw input, and secret answers are never returned to the frontend. Native
process questions have no added answer-window deadline. Projmux process
questions retain the configured window; direct accepted answers leave only
redacted `answered-direct` terminal metadata in the question store. Held direct
answers reserve admission before the original deadline, then write without a
store lock. A reserved or uncertain outcome cannot be answered again; only a
confirmed write settles as `answered-direct`. Offline lists retain stored history.

The global value is read for every new question. A setting change affects new
questions only: existing native pending requests and held records keep their
exact ID, delivery, and original deadline until settled or ended. Lists expose
the current policy separately from each request's captured policy and delivery.
Duplicate, stale, retired, unknown, and non-question requests are refused
without a provider write. An uncertain write is never retried.

For Claude, the setting
applies only to a projmux Agent's own conversation; other Claude sessions and
subagents always get way 1. See
[hooks.md](hooks.md#answering-askuserquestion-in-projmux).

## Agent Question Window

In way 2 the Claude question hook or Codex native observer holds the question
for a command-line answer for a seconds window stored at:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/agent-question-window-seconds
```

Set it with `projmux config agent-questions --window <seconds|unlimited>`, or
write the file. The value is integer seconds, default `900`, in `60`–`86400`, or the
word `unlimited` (case-insensitive), which holds the question until it is
answered. Claude Code has no "no timeout" hook value, so `unlimited` is
effectively capped at `604785` seconds (about 7 days): the installed hook
timeout ceiling less the 15 second margin that lets the hook, not Claude Code,
end the wait. A value outside the range, or a file that holds neither one
integer nor `unlimited`, reads as `900`; a projmux older than the word also
reads `unlimited` as `900`, and a projmux from before the maximum was raised
from `3600` reads a value above `3600` as `900`, so downgrading only shortens
the wait. It applies only in way 2 (see
[Agent Question Answering](#agent-question-answering)); way 1 never waits.
For Codex, an expired or disabled held request is closed in the question list.
The same question remains visible and answerable in Codex's own input surface;
projmux does not send a substitute answer. The Codex turn continues when the
operator answers there.
If Codex's input surface answers first, the question list records
`answered-elsewhere`, and a later `agent question answer` is refused with that
reason. A resolution after the command-line deadline remains `expired`.

The installed Claude Code hook `timeout` is the fixed ceiling `604800` seconds
(7 days) and does not depend on this file. The ceiling is the safety net for a
stuck hook, and this hook has no recover: 7 days is 7 times the longest
bounded window (86400 seconds), so it never cuts a normal window, while a
broken hook is reclaimed within a week. The hook rereads the window for every
question, so a changed window applies to the next question without re-running
`projmux agent integrate claude`.

Hooks installed by an older projmux carry an old timeout: the window read at
integration plus 15 seconds (`915` by default), or the earlier, longer
ceiling of about 25 days. After installing this version, run
`projmux agent integrate claude` once to rewrite either entry to the
ceiling; until then Claude Code still ends the hook at the old timeout and a
longer window gives the question back to the ordinary prompt then.
See [hooks.md](hooks.md#answering-askuserquestion-in-projmux).

## Agent Approval Answering

How an Agent's permission request ("Do you want to proceed?") is answered is
one word stored at:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/agent-approval-answering
```

It is a separate setting from [Agent Question Answering](#agent-question-answering).
Its effect is to capture Claude permission requests and to allow remote
(non-interactive) answers with `projmux agent approval answer` for both Claude
and Codex Agents. Codex approvals are never captured, since the Codex
app-server holds them: `projmux agent approval list` shows them and
`projmux agent approval review` answers them in either way.

| Value | Meaning |
| --- | --- |
| `claude` (default) | Claude Code shows its own permission prompt; the permission hook prints nothing and records nothing; `projmux agent approval answer` is refused for Claude and Codex Agents |
| `projmux` | projmux also records a Claude request, and `projmux agent approval answer` can allow or deny it once; it can also allow once (`accept`) or deny a pending Codex approval (`decline` when offered, otherwise `cancel`, which also interrupts the turn). The provider's own prompt stays usable, and the first answer wins |

Set it with `projmux config agent-approvals --answering <claude|projmux>`, or
write the file. The value is read case-insensitively with surrounding
whitespace ignored; a missing, empty, or unreadable file, and any other value,
is `claude`. It applies to every Claude Agent on this machine, but only to
requests from a projmux Claude Agent's own conversation, including its
subagents; other Claude sessions, and a session in `bypassPermissions` or
`dontAsk` mode, never have a request captured. See
[hooks.md](hooks.md#answering-claude-permission-requests-in-projmux).

## Agent Approval Window

While the setting is `projmux`, the permission hook holds each request open
for an answer for a seconds window stored at:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/agent-approval-window-seconds
```

Set it with `projmux config agent-approvals --window <seconds>`, or write the
file. The value is integer seconds in `60`–`3600`, default `900`. There is no
`unlimited` value: a value outside the range, `unlimited`, and a file that does
not hold one integer read as `900`. A request nobody answers in the window
expires with no decision, and Claude Code's own prompt decides it.

The installed hook `timeout` is the fixed ceiling `3615` seconds (the longest
window plus a 15 second margin) and does not depend on this file. The hook
rereads the window for every request, so a changed window applies to the next
request without re-running `projmux agent integrate claude`.

## Notifications

When `PROJMUX_NOTIFY_HOOK` is unset, projmux uses:

- `notify-send` on Linux.
- PowerShell toasts on WSL.

When the hook is set, projmux invokes it with positional arguments:

```text
summary body urgency app-name tag group icon-path
```

This environment variable remains the imperative "replace desktop notification
sender" escape hatch. It does not run through the declarative hook trust/config
system and it does not receive the notify-queue JSON payload. For additive
forwarding after a successful queue write, prefer `[hooks.send-noti]` in
`config.toml`. The `urgency` argument is the OS notification urgency, not the
internal notify-queue severity; AI desktop notifications default to OS urgency
`normal` even when the statusbar, Alt-2, and persistent queue row remain
critical.

AI desktop notifications are transient by default. Linux `notify-send` receives
`--urgency=normal` and `--expire-time=${PROJMUX_NOTIFY_EXPIRE_MS:-5000}`. WSL
PowerShell Toasts use `duration="short"` and set `ExpirationTime` explicitly.
If WSL falls back to `wsl-notify-send.exe`, urgency and expiration are
best-effort because that adapter does not expose a stable equivalent for every
host setup.

`[hooks.send-noti]` and `PROJMUX_NOTIFY_HOOK` can coexist:

- `PROJMUX_NOTIFY_HOOK` replaces the built-in Linux/WSL desktop sender.
- `[hooks.send-noti]` fires after the queue write and does not replace desktop
  notifications.
- `PROJMUX_NOTIFY_HOOK_DEPTH` prevents a `send-noti` hook that calls
  `projmux create notification` from recursively re-triggering itself.

The app-name argument is `com.crevisse.projmux` (reverse-domain id used as
the Linux `--app-name`, the macOS sender label, and the Windows
`AppUserModelID`). Earlier releases used `projmux.TmuxCodex`; the new id
ships with a one-shot Windows cleanup that removes the legacy Start Menu
shortcut and registry entry the first time projmux runs.

AI desktop notifications collapse repeated pane-local notifications using a
seconds window. Resolution priority is:

1. `PROJMUX_TMUX_NOTIFY_DEDUPE_SECONDS`
2. Settings saved value at
   `${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-notify-dedupe-seconds`
3. default `120`

Settings exposes this at
`Settings > Global > Notifications > Desktop delivery > Dedupe window`.
The value is stored as integer seconds and applies only to AI desktop
notification dispatch. The tmux bell fallback keeps its fixed 5 second
dedupe window.

AI hook runtime actions are stored at:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-hook-actions.json
```

Settings exposes this at `Settings > Notifications > Agent event behavior`.
The file maps provider/event names to `notify`, `state`, or `quiet` and
overrides catalog `action` values during ingest, including known Codex and
Claude events. It does not change hook installation; `projmux agent integrate`
continues to use the embedded/local catalog `install` fields.

Codex native lifecycle semantics are stored separately at:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-semantic-policies.json
```

The two closed events are `approval_required` and `response_complete`. Each can
be `notify` (badge + queue + desktop), `state` (badge only), or `quiet` (no
badge, queue, or desktop). Settings labels these choices `Notify`, `State only`,
and `Quiet`. The selected intent applies to both the app-server epoch and hook
fallback. An explicit raw `PermissionRequest` or `Stop` runtime override takes
precedence only during hook fallback; catalog defaults do not override this
semantic store. Saving this file does not infer from, rewrite, or normalize the
raw hook override file.

Codex native failures are always delivered as critical `error` notifications,
independent of those two completion/approval policy choices. A hook fallback
`Stop` uses Codex's `last-assistant-message` payload when present; without it,
the completion text is `Ready`.

Delivery depends on the event handler. Specialized notify handlers, such as
Codex `PermissionRequest` and `Stop`, can write the in-app notify queue and use
the configured OS desktop notification path. Known Codex events without a
specialized handler can be runtime-overridden to `notify`, but that creates
only a generic in-app queue/sidebar/statusbar row; it does not fire OS toast,
`notify-send`, `PROJMUX_NOTIFY_HOOK`, or `[hooks.send-noti]`.

### Desktop notification mode

The OS-level dispatch carries two modes. The in-app notify queue, the
statusbar segment, and the attention badge stay live regardless of which
mode is active — only the toast / notify-send fan-out is gated here.

| Mode | On push | On click |
| --- | --- | --- |
| `off` / `none` | no toast | n/a |
| `notify` | toast / notify-send fires | no click action |

Desktop notification delivery never takes your host terminal window focus.
The Toast carries no `launch` payload, projmux registers no `projmux://`
protocol handler, and there is no auto-raise on push. `projmux focus` also
stops at the tmux layer in every mode: it switches the client, window, and
pane but never asks the host terminal window to come forward.

Resolution order (highest priority first):

1. `PROJMUX_DESKTOP_NOTIFY_MODE` env (`off` / `none` / `notify`).
2. `PROJMUX_DESKTOP_NOTIFY` env (legacy `on` / `off`; `on` → `notify`,
   `off` → `none`).
3. Saved Settings config
   `${XDG_CONFIG_HOME:-$HOME/.config}/projmux/desktop-notify-mode`
   (`off` / `notify`).
4. Tmux global option `@projmux_desktop_notify_mode`.
5. Tmux global option `@projmux_desktop_notify` (legacy `1` / `0`, same
   mapping as the env above).
6. Default = `notify` on every platform, WSL + Windows Terminal included.

The retired `raise` mode was removed in 0.11.0. Wherever a mode literal is
read — env, saved file, or tmux option — `raise`, `auto-raise`, and
`autoraise` are still accepted and resolve to `notify` **in that same
source**, so an old value keeps pinning the resolution instead of falling
through to a lower-precedence rung. The alias never re-enables host-window
focus, a clickable Toast, or URI handler registration; it is not offered in
Settings and is never written back — the first Settings press or
`projmux config apply` replaces it with `notify`.

Migration is intentionally read-time. Users with the previous legacy
toggle set keep their behavior — `@projmux_desktop_notify=0` resolves to
`none`, `@projmux_desktop_notify=1` resolves to `notify`. The first
Settings press through the new row writes `desktop-notify-mode`, mirrors the
new value into `@projmux_desktop_notify_mode` when tmux is live, and leaves the
legacy key unused. No eager rewrite of tmux state.

Choose it from `Settings > Global > Notifications > Desktop delivery > Delivery mode`. The
Settings info row labels the effective source as `env`, `env (legacy)`,
`setting`, `setting (legacy)`, or `default` so users see which rung of
the cascade pinned the value. `projmux config apply` regenerates the live tmux
option from the saved Settings file; when that file is missing, apply writes
only the default for the current host.

Hook details for new-session lifecycle hooks and project-local
`.projmux/config.toml` live in [Hooks](hooks.md).
Settings exposes project-local executable automation under **Project >
Automation**. `[startup]` and generic `[env]` remain config-file compatibility
inputs and are not Settings authoring destinations.

### Toast click handler (WSL + Windows Terminal) — retired in 0.11.0

projmux used to register a `projmux://` URL scheme on the Windows side and
emit clickable Toasts whose click routed through the hidden `projmux internal focus` ingress.
That path is **removed**: desktop notifications are passive, carry no
`launch` payload, and projmux registers no protocol handler. Clicking a
projmux Toast does nothing.

Consequences for existing installs:

- A `HKCU\Software\Classes\projmux` key written by an earlier version is
  **not** removed automatically. Delete it manually if you want the scheme
  gone; leaving it in place is harmless because nothing produces the URI.
- The old public `focus --uri` compatibility input is removed. Machine-owned
  focus payloads use `projmux internal focus --uri`. No
  projmux code path produces such a URI any more.
- The `@projmux_uri_protocol_registered*` tmux markers are no longer read or
  written. Stale markers are inert.

The measurement trail for the retired design is kept for history in
[notify-os-focus-poc.md](notify-os-focus-poc.md).

## Usage Tracking

`projmux agent usage` and the status-bar usage segment store snapshots under:

```text
${PROJMUX_USAGE_STATE_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/projmux/usage}/snapshots.json
```

See [Usage tracking](usage-tracking.md) for adapter behavior, throttling, and
failure handling.

## Project Startup

The Registry (`registry.json`) is the only saved Project state; see
[session-restore.md](session-restore.md). projmux keeps no separate Project
snapshot store. Nothing reads the former
`${XDG_STATE_HOME:-$HOME/.local/state}/projmux/sessions/*.json` snapshot
files; they are removed by `config apply`. The app tmux status tick saves
nothing: generated status lines carry no auto-save job, and the hidden
`internal tmux autosave-session-state` route that older generated configs
still call is a silent no-op that writes nothing and records no diagnostics.
The `sessionstate-autosave` and `sessionstate-autosave-interval` files and the
per-Project `sessionstate-projects/<session>/autosave` files are removed by
`config apply`, together with the `sessions/` and `sessionstate-projects/`
directories once they are empty. Any other entry there is kept, and listed
by the apply that removes the files.
`PROJMUX_SESSIONSTATE_AUTOSAVE` is still ignored without a warning.

Opening a registered closed Project from the Alt-1 sidebar shows a native
`Start project` step with exactly `Continue project` and
`Clear layout and open`. A root that is not a registered Project skips that
step and opens fresh, which registers it. There is no setting that skips the
step for a registered Project.
An explicit `Continue project` on a root that is not a registered Project
refuses with zero writes and points to `Clear layout and open`.
`Clear layout and open` clears only the saved Window and Agent layout: the
folder, its files, `.projmux/config.toml`, and trust stay. It confirms first,
then atomically replaces the old Project graph
with a new Project UID and a new canonical Window/shell UID pair. Exactly one
same-root Project claimant remains. The root directory,
Git/worktree data, and the trust decision remain unchanged. Esc returns to
Projects with zero writes. After
the startup mode is selected, project automation trust is evaluated if needed.
The Alt-1 sidebar opens trust as the shared client-scoped `Trust project
automation` popup instead of inline sidebar rows. The selected open
continuation runs in a detached tmux job that can close the sidebar before trust
without depending on the self-closing sidebar process to keep running.
Deny/cancel refreshes the original sidebar query/selection context with a
visible status message. Existing sessions switch directly without a startup
picker.

Default `projmux shell` does not open a startup picker before attach. It
derives the default app session identity and startup directory from the
current project context when available; otherwise it uses the `home` target
and home directory.

The retired closed-Project startup setting's file under
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/` is not read, and `config apply`
removes it; see [Upgrading](upgrading.md#closed-project-startup-setting-removed).

Interactive `projmux quit` offers only the quit row and `Cancel`. Neither it
nor `quit --yes` / `quit --force` saves Project state.

## Decoration Mode

Settings > Appearance controls optional icon decoration per surface:

- `off` is the default and avoids icon-font assumptions.
- `symbol` restores Nerd Font-style folder, git-provider, and bell icons.
- `emoji` uses emoji decorators. GitHub remotes use a cat-style mark, GitLab
  remotes use a fox-style mark, and other remotes use a generic git branch mark.

The per-surface saved values live at:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-decoration-cwd
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-decoration-git
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-decoration-notify
```

The legacy `${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-decoration`
value is still read as the fallback default when a per-surface file is absent.

## Row 0 HUD Visibility

`Settings > Appearance > Status Bar` controls the two upper HUD components as
independent global presentation preferences:

- `Notifications HUD > Visible`
- `Agent Usage HUD > Visible`
- `Agent Usage HUD > Claude|Codex > Visible`
- each provider's supported HUD windows (`5h`, `Weekly`)

The saved values are `on` or `off` in these files:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-notifications-hud
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-agent-usage-hud
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-agent-usage-provider-claude
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-agent-usage-provider-codex
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-agent-usage-window-claude-5h
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-agent-usage-window-claude-weekly
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-agent-usage-window-codex-5h
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-agent-usage-window-codex-weekly
```

Missing, empty, and invalid values fall back to the
[central status bar default](#central-status-bar-defaults) for that file, and
without one resolve to `on` except the Codex `5h` window, whose ambient HUD
default is `off`; an explicit saved `on` restores it. Settings shows whether
the effective value came from `saved`, `central`, or `default` and marks an
invalid saved value as ignored. Saving a toggle regenerates the app
and standalone tmux output, and Settings source-reloads the generated app config
when it is running inside tmux.

Parent visibility gates only the effective projection. Turning the overall HUD
or a provider off does not rewrite its provider/window leaf files; turning the
parent back on restores the saved child selection. Provider rows are the
usage-supported providers that have a HUD window. Window rows come only from the explicit HUD
capability map, so opaque quota buckets never create settings. Antigravity has
no HUD window; `statusbar-visibility-agent-usage-*-antigravity*` files left by
older releases are ignored and never deleted.

Visibility does not enable or disable either producer. Hiding Notifications HUD
does not change the persistent queue, desktop delivery, or Notification
Sidebar. Hiding Agent Usage HUD does not change the `agent usage` command,
Provider snapshot cache, upstream API collection, quota, or refresh policy.
Provider/window leaves likewise filter only `projmux internal status usage`; explicit
`agent usage` table/JSON and the cached statusbar popup remain lossless.

## Row 1 Segment Visibility

`Settings > Appearance > Status Bar` controls these retained lower-row
components independently:

- `Project`
- `Working directory > Visible`
- `Git > Visible`
- `Clock`
- `Settings launcher`

Their global saved values are `on` or `off` in:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-project
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-working-directory
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-git
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-clock
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-visibility-settings-launcher
```

Missing, empty, and invalid values fall back to the
[central status bar default](#central-status-bar-defaults) for that file, and
without one resolve to `on`; the settings launcher has no central default.
Settings reports the effective value and whether it came from `saved`,
`central`, or `default`. Each save is an
atomic 0600 replacement, regenerates both app and standalone output, and
source-loads the generated app config when Settings is inside tmux. Off removes
the complete segment, including its mouse range and owned spacing. Working
directory/Git icon mode remains a separate setting, so icon `off` leaves the
text visible. Settings launcher `off` removes only its mouse chip; CLI and
keybinding entry remain.

Resources intentionally does not use one of these visibility files. Its
existing `${XDG_CONFIG_HOME:-$HOME/.config}/projmux/live-resources` value is
the only enabled source and controls both the segment and sampler/cache
mutation.

## Central Status Bar Defaults

The status bar visibility files above, except the settings launcher, have a
central default layer under them in:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/statusbar-defaults.json
```

It holds `on` or `off` per visibility file, keyed by the file name without its
`statusbar-visibility-` prefix (`clock`, `agent-usage-window-codex-5h`):

```json
{
  "visibility": {
    "clock": "off"
  }
}
```

A visibility value resolves in this order: a valid value in the file above,
then its central default, then the built-in default. Values other than `on` or
`off` in the central file are ignored.

Nothing edits the central file yet. `projmux config apply` fills it once from
the valid values of the visibility files, so it starts out matching what the
status bar shows:

- Once. A record at
  `${XDG_STATE_HOME:-~/.local/state}/projmux/statusbar-defaults-seeded` marks
  the copy done, and later applies copy nothing, whatever the visibility files
  say by then. The two copies may drift apart after that.
- Per key, never overwriting. A central value already stored stays.
- Valid values only. A missing, empty, or invalid visibility file copies
  nothing, so that key keeps following the built-in default.

When it copies anything, the apply prints one
`seeded central status bar defaults: copied N TUI value(s)` line. A failure is
reported on the same line, never fails the apply, and writes no record, so the
next apply tries again. Deleting both the central file and the record makes the
next apply copy again.

`make install` and `projmux update apply` run `projmux config apply`, so an
install through either copies right away. A plain `npm install -g projmux` runs
no install script, so it copies on the next `projmux config apply`. Until then
the central file is empty and the status bar is unchanged, because the
visibility files still decide.

## Live System Resources

`Settings > Appearance > Status Bar > Resources` controls the compact
CPU/memory segment on the lower status row. The saved global value is:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/projmux/live-resources
```

Accepted values are `off` (default) and `on`. A missing, empty, or invalid
saved value resolves to `off` with source `default`; valid saved values report
source `saved`. The feature is available on
macOS, native Linux, and WSL. Linux reads procfs directly; macOS reads Mach host
statistics and `hw.memsize`. Neither path launches `top`, `vm_stat`, `free`,
PowerShell, or another metrics process. On macOS, available memory is free plus
inactive pages, matching the reclaimable-memory intent of Linux
`MemAvailable`. In WSL the values describe the Linux guest/VM view, not total
Windows host utilization. These are host-scoped values and do not attribute
usage to a pane, window, project, or session.

When enabled, the compact segment is also the clickable `resources` statusbar
range and opens the Resource Inspector. Turning Resources off hides the segment
and stops its host sampler/cache writes; it does not disable the explicit
`projmux resources` inspector or a custom-bound
`Resources:Open` action. Inspector samples are memory-only for the popup
lifetime and are unrelated to the status segment's host CPU reference cache.

The display policy is fixed rather than configurable: CPU is normal below 70%,
warning at 70–89%, and critical at 90% or above; memory is normal below 75%,
warning at 75–89%, and critical at 90% or above. The two values are classified
and styled independently. Normal and unavailable (`--`) values use the
secondary status-text theme role, warnings use the warning role, and critical
values use the bold critical role. Visible severity words are omitted and each
percent uses a fixed four-column slot, including `%`, so metric transitions do
not resize the segment. No threshold values are stored in config.

The CPU delta cache is internal state at
`${XDG_STATE_HOME:-~/.local/state}/projmux/live-resources-sample.json`.
CPU reference samples older than 30 seconds are ignored and replaced on the
next refresh.

## Agent Profiles

An Agent profile is a named set of Agent start settings stored at
`<config dir>/profiles/<name>.toml` (by default
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/profiles/`).
Manage profiles with `projmux profile list|show|set|delete`, and start an
Agent from one with `projmux create agent --profile <name>` or a `role` label
(see [CLI guide](cli-guide.md#agent-profiles-at-create)).

A profile is one combination: the provider it is for, the stored instructions
it starts with, its model and effort, the roles that select it, and its
permissions. Every key is optional. Which items each provider applies, and
which it discloses as not applied or refuses, is in the
[CLI guide](cli-guide.md#agent-profiles-at-create).

A profile file is a strict subset of TOML:

- blank lines and `#` comments, on their own line or after a value;
- top-level `key = value` lines with a bare key;
- at most one `[permissions]` table; every key after it belongs to that table;
- values that are double-quoted strings or arrays of them. The only escapes are
  `\"` and `\\`; tabs, other control characters, and line breaks inside a
  string are refused. An array may span lines, hold comments, and end with a
  trailing comma.

Everything else is refused: unknown keys or tables, a second `[permissions]`, a
key given twice, quoted or dotted keys, literal or multi-line strings, numbers,
booleans, and inline tables. The file limit is 64 KiB.

| Key | Value |
| --- | --- |
| `project` | Project UID (`proj-` followed by 26 lowercase base32 characters). Omitted, the profile is global |
| `provider` | the Agent provider the profile is for: one of the ids `create agent --provider` accepts (`claude`, `codex`, `antigravity`, `grok`), spelled exactly. Omitted, the profile is provider-neutral |
| `instructions` | the name of stored instructions (`projmux instructions list`); the file must exist |
| `model` | a Claude model alias or name, the same shape `create --model` accepts; `projmux agent models` lists suggestions, and names outside that list are accepted too |
| `effort` | `low`, `medium`, `high`, `xhigh`, or `max` |
| `roles` | array of role names; each non-empty, without surrounding whitespace, listed once, and not listed by another profile |
| `[permissions]` `sandbox` | `read-only`, `workspace-write`, or `full-access` |
| `[permissions]` `approval` | `never`, `on-request`, or `untrusted` |
| `[permissions]` `allow`, `deny` | arrays of Claude permission rules: a tool name (`[A-Za-z][A-Za-z0-9_-]*`) optionally followed by one non-empty `(...)` specifier, such as `Edit`, `Bash(git status *)`, `Read(./docs/**)`, `WebFetch(domain:example.com)`, or `mcp__srv__tool` |

```toml
provider = "claude"
instructions = "reviewer"
model = "opus"
effort = "high"
roles = ["review"]

[permissions]
sandbox = "workspace-write"
approval = "on-request"
allow = ["Bash(git status *)", "Read(./docs/**)"]
deny = ["WebFetch(domain:example.com)"]
```

`project` scopes a profile to that Registry Project. Explicit profile selection
outside it refuses before creation with exit 2 (`profile-out-of-scope`), naming
the profile and its Project UID. Role mapping considers only global profiles
and profiles of the target Project. Resume and relaunch check the Agent's owning
Project again; a hand edit that puts its recorded profile outside that scope
refuses without changing the Agent. Project renames and root moves preserve the
UID and therefore the scope.

All profiles remain in one directory. Names and role claims are unique across
global profiles and every Project. `profile set` cannot change an existing
profile's scope (`profile-scope-changed`, exit 2); delete and recreate it to
change the scope. `profile list` shows every profile with a final `SCOPE` column
(`global` or the Project UID). `profile list --project <ref>` resolves a Registry
Project name or UID and shows global profiles plus that Project's profiles.
Invalid profiles remain visible without blocking valid ones. Older binaries
reject the new `project` key as `profile-key-unknown`; other profiles still work.
Deleting a Project does not delete its profiles.

`provider` binds the profile to one provider. A create of any other provider
-- `create agent --provider`, a `create <provider>` shortcut, a `role` label,
or a create from the UI -- refuses with exit 2 (`profile-provider-mismatch`,
naming both providers) before anything is written. A profile without
`provider` applies to every provider, and parses, digests, and applies exactly
as it did before the key existed. `create agent` may omit `--provider` when
the profile it selects names one: the profile's `provider` is then the Agent's
provider. A provider-neutral profile does not choose one, so `create agent`
still needs `--provider` with it. `profile set` refuses an unknown value with
exit 2 (`profile-provider-unknown`, listing the accepted providers) and writes
nothing. `model` is checked only for its shape, whatever the provider, and
`effort` takes the one vocabulary above.

`instructions` names the stored files `projmux instructions` manages: one
store, `<config dir>/personas/<name>.md`, and one profile key. What the
instructions do depends on the lane, exactly as for `create --instructions`:
Claude appends them to the system prompt, and
Codex sends the assembled managed instructions as `baseInstructions` on native
create and recalculates them on process/tmux resume and relaunch. Plain tmux
creation passes the private snapshot path via `model_instructions_file`, including
promptless and interactive-only creation; it keeps the existing control lane. This replaces
Codex's built-in base rather than appending it. The existing Agent and thread
are preserved. See [managed Codex instructions](cli-guide.md#managed-codex-base-instructions)
for fallback and the loaded-thread and historical developer limitations. A profile
keeps the instructions it names: `instructions delete <name>` refuses with
exit 2 (`profile-instructions-in-use`) while any stored profile that parses
names them, valid or not, and names each such profile. Change the profile with
`projmux profile set <name>` or remove it with `projmux profile delete <name>
--yes` first. Instructions removed by hand still make the profile invalid
(`profile-instructions-not-found`), and Agents that record it then refuse to
resume (`profile-resume-unavailable`) rather than resume without its
permissions.

Roles fail closed. Every profile that parses holds the roles it lists, valid
or not: `profile set` refuses a role another profile lists
(`profile-role-claimed`), `profile list` shows an invalid profile's roles, and
a `role` label whose one listing profile is invalid refuses the create
(`profile-role-profile-invalid`, naming the profile and its reason) instead of
creating the Agent without a profile. A valid profile that shares a role with
an invalid one is marked `profile-role-claimed`; the invalid one keeps its own
reason. Pass `--profile none` to create without a profile.

Profile names follow the instructions name rule, and `none` is reserved.
No profile is compiled into projmux: every profile is a file in
`<config dir>/profiles/`, and a name without a file is `profile-not-found`.
A first install creates [one such file](#the-default-profile-of-a-first-install).
A profile that lets an Agent read and never write lists no roles and sets
only its permissions:

```toml
# readonly.toml
[permissions]
sandbox = "read-only"
approval = "never"
deny = ["Edit", "Write", "NotebookEdit"]
```

Store it with `projmux profile set readonly --file readonly.toml`.

When a profile with `allow` or `deny` rules is applied to a Claude Agent, its
rules are written as a Claude settings file,
`{"permissions":{"allow":[...],"deny":[...]}}` (an empty list left out), to
`${XDG_STATE_HOME:-~/.local/state}/projmux/profile-settings/sha256-<hex>.json`
(directory 0700, file 0600, named by the sha256 of the bytes), and Claude is
started with `--settings <that file>`. Each resume writes it again from the
current profile.

Headless Claude creation, resume, same-host relaunch and moves into the process
host explicitly select `--permission-mode auto`, while retaining the profile's
allow/deny rules. This is a process launch policy, not a per-Agent setting, and
does not eliminate approval requests. Older deferred commands without exactly
one auto mode require explicit `agent relaunch` replacement before first input;
see [Operating Process-Hosted Agents](process-host-operations.md). Ordinary tmux
Claude and Codex policies are unchanged.

When a profile with `sandbox` or `approval` is applied to a Codex Agent, the
native lane sends them as the thread's `sandbox` and `approvalPolicy` on
`thread/start` and every native `thread/resume`. The thread's answer must
report the same policy, or create or resume is refused
(`codex-thread-policy-mismatch`). Promptless and `--interactive-only` creates,
and CLI resumes, pass the current profile policy as `codex -s <sandbox> -a
<approval>` or `codex -s <sandbox> -a <approval> resume`. On both lanes,
`full-access` becomes Codex's `danger-full-access`. Codex CLI accepts
`approval = "on-request"` and `"never"`; a profile with `approval = "untrusted"`
is refused on CLI lanes (`codex-cli-untrusted-approval-unsupported`) before
creating a Pane or resuming the Agent. The native lane still accepts it.
`allow` and `deny` are not given to Codex and appear as not applied in create
receipts.

### The Default profile of a first install

A first install creates one ordinary profile file,
`<config dir>/profiles/Default.toml`, when there is no profile yet. It sets
nothing, so it applies to every provider, adds no permission, and leaves the
model and effort to the provider. Its comments are the example to edit. Start
the first Agent from it with:

```sh
projmux create claude --profile Default
```

- When. `projmux config apply` creates it, and `make install` and
  `projmux update apply` run that. `npm install -g projmux` and `go install`
  run no projmux command, so there the first `projmux shell` creates it (not
  with `--no-install`). It prints one
  `created default Agent profile <path>` line.
- Only without profiles. When `profiles/` holds any `*.toml`, valid or not,
  nothing is created and no file is changed.
- Once. `${XDG_STATE_HOME:-~/.local/state}/projmux/default-profile-seeded`
  records that this was decided, also when profiles already existed. After you
  delete `Default.toml`, or every profile, installing or updating again does
  not bring it back. To get it again, delete that record while there is no
  profile and run `projmux config apply`.
- Never automatic. A create that names no profile does not use it, and
  `--profile none` works as before.

A failure is reported on one line, does not fail the install or the shell, and
writes no record, so the next run tries again.

## Project Link Rules

Project link rules turn a Project's labels into links, for example a
`jira=ABC-123` label into `https://jira.example.com/browse/ABC-123`. Each
Project has at most one rule file, `<config dir>/project-links/<project-uid>.json`
(by default `${XDG_CONFIG_HOME:-$HOME/.config}/projmux/project-links/`), named
by the Project UID (`proj-...`) so renaming the Project or moving its root
keeps its rules. The rules belong to the Project, and every surface shares
them: a Claude Agent's system prompt and a Codex Agent's base instructions show
them (see below), and [`projmux link-rules`](cli.md#projmux-link-rules) and any
external client that edits them read and write this same file. A missing file
means the Project has no rules.

```json
{
  "jira": ["https://jira.example.com", "https://jira.partner.example.com"],
  "repo": ["https://github.com/example/repo"],
  "urls": {"wiki": "https://wiki.example.com/spaces/APP"},
  "links": [
    {"labelKey": "jira", "template": "{jira}/browse/{value}"},
    {"labelKey": "partner", "template": "{jira[1]}/browse/{value}"},
    {"labelKey": "pr", "template": "{repo}/pull/{value}"},
    {"labelKey": "doc", "template": "{wiki}/{project.labels.team}/{value}"}
  ]
}
```

`jira` and `repo` are lists of base URLs, and `urls` names more base URLs.
projmux always writes all four fields.

| Placeholder | Becomes |
| --- | --- |
| `{value}` | The label value, path-escaped (`a/b c` becomes `a%2Fb%20c`). Required in every template. |
| `{jira[N]}`, `{repo[N]}` | The `N`th URL of `jira` or `repo`, counting from 0. `N` is decimal with no leading zero (`{jira[01]}` is refused). |
| `{jira}`, `{repo}` | The same as `{jira[0]}` and `{repo[0]}`. |
| `{<name>}` | The URL `urls` names `<name>`, such as `{wiki}`. |
| `{project.uid}` | The Project UID, path-escaped. |
| `{project.name}` | The Project name, path-escaped. |
| `{project.labels.<key>}` | The value of the Project's label `<key>`, path-escaped. |

A base URL is substituted with any trailing `/` trimmed. Every placeholder is
substituted in one pass, so text a substitution inserts is never expanded
again. A label value is one value: `a,b` makes one link (`a%2Cb`), not two.

The Project variables are the Project's UID, name and labels in the Registry,
and nothing else: its root directory, its annotations and its Windows are not
placeholders, and `{project.root}` is refused. A label whose rule uses a
Project label the Project does not have, or has empty, gets no link.

A rule file must pass these checks, both when it is written and when it is
read; a file that fails them, is not one JSON object of exactly these fields,
or is larger than 64 KiB is an error, never treated as empty. An error names
the field as a JSON path, such as `jira[3]`, `urls.wiki` or
`links[2].template`.

- `jira` and `repo` hold at most 16 URLs each, and `urls` at most 32. Each
  URL is an absolute `http` or `https` URL with a host, at most 2048 bytes,
  with no credentials (`user@`), no query, no fragment and no `{` or `}`.
- A `urls` name is a lowercase ASCII letter followed by at most 31 lowercase
  letters, digits, `_` or `-`. `value`, `jira`, `repo` and `project` are
  reserved and refused.
- `links` holds at most 64 rules.
- `labelKey` is 1 to 64 ASCII letters, digits, `.`, `_` or `-`, compared
  exactly (case-sensitive), and unique in the file.
- `template` is at most 2048 bytes, contains `{value}`, has no `{` or `}`
  outside a placeholder, and uses only the placeholders above: an index within
  its list (`{jira}` needs at least one Jira URL), a name `urls` defines, and
  a Project field that exists. `{project.labels.<key>}` is checked only for
  its key's syntax (the `labelKey` rules), because the label may be added
  later. Expanded with a sample value and a sample Project, the template is an
  absolute `http` or `https` URL without credentials.

Removing a URL that a template still uses is refused, like any other invalid
rule set, and leaves the file as it was.

### Rules in a Claude Agent's system prompt

A Claude Agent gets its Project's current rules in its system prompt: the
heading, the placeholders, the Jira and Repo URLs with their indices, the
named URLs, the Project variables with their current values, and each rule
with an example link resolved for that Project, as text appended with
`--append-system-prompt-file`. The Project is the one that owns
the Agent's Window in the Registry, never the one its working directory is
under. A Codex Agent gets them in its base instructions instead (see
[below](#rules-in-a-codex-agents-base-instructions)).

- Create passes the rules and records their digest on the Agent
  (`projmux.io/project-link-rules-digest`). With instructions too, Claude is
  given one file holding the instructions, a `---` separator, and the rules,
  because Claude keeps only the last `--append-system-prompt-file`. A
  resume-picker create also runs with the system prompt snapshot off, since
  the picked conversation recorded a prompt without the rules.
- A running Agent is not restarted when the rules change. The change applies
  from its next resume (`agent resume`, Continue, or the resume picker): when
  the Project's rules differ from the recorded digest (added, changed or
  removed, or the Project renamed or its labels changed, since the Project
  variables are part of the rendered rules), that resume passes the current
  rules, runs with `--system-prompt-snapshot off`, and records the new digest
  and `projmux.io/system-prompt-snapshot=off`, which stays off from then on.
  Rules equal to the recorded digest change nothing.
- A rule file that cannot be read does not stop a Claude Agent, in tmux or as a
  process: it starts without the rules, one `project-link-rules-unavailable` line on stderr says so, and
  its recorded digest is left as it was. An `agent resume` of a process Claude
  Agent passes the recorded rules instead, without a line.

### Rules in a Codex Agent's base instructions

A Codex Agent gets the same rendered rules as the last part of its
[managed base instructions](cli-guide.md#managed-codex-base-instructions), after
the agent guidance, the instructions and the Project common instructions.

- Every fresh create passes them and records their digest: a process create, a
  tmux create with a prompt, and a tmux create without a prompt or with
  `--interactive-only`. A resume-picker create does not pass or record them.
- A rule file that cannot be read refuses the fresh create, unlike a Claude
  create, on both hosts and with or without a prompt. The create exits 1 with
  `codex-managed-base-unavailable` and the read error on stderr, and starts no
  Codex conversation: a new Agent has no confirmed managed instructions to fall
  back on, and projmux does not start it on Codex's own defaults. There is no
  `project-link-rules-unavailable` line. The refused create leaves no
  Agent and no Pane, except that a process create with
  `--label projmux.io/protected=true` keeps both and names them on stderr.
  Correct the file, or remove it for a Project without rules, and create again.
- A resume or relaunch builds the managed instructions again with the current
  rules. If the rules cannot be read, it uses the Agent's last confirmed managed
  instructions as a whole, and refuses with the same reason when the Agent has
  none, as after a tmux create without a prompt. The limits of a refresh on a
  tmux Agent are in
  [managed Codex instructions](cli-guide.md#managed-codex-base-instructions).

The rendered rules and the instructions-and-rules files are content-addressed
below the state directory, in `project-links/`.

## Agent Guidance

Every managed Claude Agent gets a short agent guidance text at the front of
its system prompt, and a Codex Agent gets it at the front of its
[managed base instructions](cli-guide.md#managed-codex-base-instructions). It tells the Agent to
create other agents with `projmux create agent` instead of a subagent built
into its provider, and to
message them with `projmux agent message send` instead of a message channel
local to its provider. It also tells the Agent to ask the user for decisions
and approvals with its provider's question tool, unless other agents depend on
it to keep working: an open question pauses its turn and holds their messages.
Guidance is assembled in this order:

1. The current built-in default. Process-hosted Agents also receive the
   process-host paragraph at the end of this part.
2. Regular files directly inside `<config dir>/agent-guidance.d/` whose names
   end in `.md` (case sensitive), sorted by bytewise filename order. Numeric
   prefixes are optional. Symlinks, directories and other file types are ignored.
3. Your `<config dir>/agent-guidance.md`, appended to the built-in guidance.
   It no longer replaces the default. A missing or whitespace-only user part
   adds nothing, subject to the legacy off rule below.

Each nonempty part keeps its exact bytes, with two LF bytes between parts.
Each input and the complete assembly (including separators and process context)
are limited to 64 KiB. Read failures, invalid settings or oversized assemblies
make all guidance unavailable; a Claude Agent still starts and stderr reports
`agent-guidance-unavailable`, while a Codex fresh create is refused with
`codex-managed-base-unavailable`.

The config directory defaults to
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux`. Explicit policy lives in
`agent-guidance.json`:

```json
{
  "disabled": false,
  "disabledFragments": ["20-example.md"]
}
```

`disabled: true` turns off the built-in text, fragments and user text together.
`disabledFragments` skips only those fragment basenames; absent fragment names
are allowed. Unknown keys, invalid names and malformed JSON are errors. There
is no switch to disable just the built-in text. Settings are stored atomically
with private permissions. Use the host-global CLI without an Agent selector:

- `projmux agent guidance show` lists ordered sources, paths, effective on/off
  states and the final body. `--process` includes process-host context;
  `-o json` emits `disabled`, `disabledFragments`, `parts` (source, name, optional
  path, present, enabled), `text` and `digest`. Missing user input is shown too.
- `projmux agent guidance disable` / `enable` changes the whole switch and
  preserves fragment settings and all user/fragment file bytes.
- `projmux agent guidance disable 20-example.md` / `enable 20-example.md`
  changes only that fragment's mask, even while whole guidance is off. Names
  must be direct, case-sensitive `*.md` basenames; absent names are allowed.

Policy/file errors return a nonzero exit; malformed CLI arguments return exit 2.
These commands require neither tmux nor a running provider.

For compatibility, **without an explicit JSON settings file**, an existing
empty or whitespace-only `agent-guidance.md` still turns all guidance off.
With explicit enabled settings (including `{}`), a blank user file merely adds
nothing. To add your own guidance, write it in `agent-guidance.md`; remove that
file to remove your additions.

The first load or inspection migrates legacy user guidance once. It removes
only the longest exact historical built-in Default prefix and complete,
non-nested standalone `<!-- projmux-web:artifacts:begin -->` /
`<!-- projmux-web:artifacts:end -->` blocks. All other bytes remain, including
edited/unknown prefixes, incomplete markers and text outside managed blocks.
The original file is retained as `agent-guidance.md.bak` with its permissions;
a conflicting backup is preserved and migration fails without overwriting it.
A blank legacy file becomes explicit `disabled: true`; existing explicit
whole/fragment settings survive. Migration records its prepared/completed
receipt separately in private `agent-guidance-migration.json` and retries safely
after interrupted writes. Policy retains its existing two-key format so older
readers can still read it. Keep the separate receipt when editing policy.
Concurrent first loads serialize on `.agent-guidance.lock`.

A one-time stderr diagnostic states what was removed, what was retained and
that user guidance now **appends** instead of replacing the built-in default.
Completion is persisted before emitting it, so an abrupt exit at that point
can suppress the diagnostic rather than repeat it. To recover the old content,
copy the backup to a separate file first, then edit the user file as desired;
keep the completed receipt to prevent another migration. This does not create
or update any app-owned fragment; apps manage their own fragments separately.

- The guidance, the instructions, optional Project common instructions and the
  Project's label link rules reach Claude
  as one `--append-system-prompt-file`, in that order, each present only when
  the Agent has it and separated by a `---` line, because Claude keeps only
  the last file it is given.
- Create passes the current guidance and records its digest on the Agent
  (`projmux.io/agent-guidance-digest`).
- A change applies from the next Claude create or resume (`agent resume`,
  `agent relaunch`, Continue, or the resume picker). Running sessions are not
  restarted. A resume whose guidance differs from the recorded digest (changed,
  added to an Agent created before the guidance existed, or turned off) passes
  the current guidance, runs with `--system-prompt-snapshot off`, and records
  the new digest (or removes it) and `projmux.io/system-prompt-snapshot=off`.
  A resume-picker create always runs with the snapshot off while the guidance
  is on, since the picked conversation's recorded prompt cannot be shown to
  hold it. Guidance equal to the recorded digest changes nothing.
- A guidance assembly that cannot be read or exceeds its limits does not stop
  a Claude Agent: it starts without the guidance, one
  `agent-guidance-unavailable` line on stderr says so, and nothing is
  recorded. An `agent resume` of a process Claude Agent passes the recorded
  guidance instead, without a line.
- A Codex Agent receives the guidance on every fresh create: the guidance, a
  short paragraph projmux writes for that Agent, the instructions, Project
  common instructions and the Project's label link rules are its base
  instructions, in that order, each present only when the Agent has it and
  separated by the same `---` line, and the Agent records the guidance digest.
  The paragraph gives the Agent
  its own Agent UID, to pass as `--creator uid:<agent>` to
  `projmux create agent` and `--source uid:<agent>` to
  `projmux agent message send`, and tells it to name the target of its shell
  commands and add `--socket projmux` only to a command that defines that
  flag, such as `projmux delete pane` or `projmux agent relaunch`, never to
  `projmux create agent`, which has no such flag and uses the `projmux` app
  socket itself; it is left out when the guidance is off, and on a tmux create
  without a prompt or with `--interactive-only`. Guidance that cannot be read
  refuses the create with `codex-managed-base-unavailable`, as
  [unreadable link rules](#rules-in-a-codex-agents-base-instructions) do.
  A resume or relaunch builds the base instructions again with the current
  guidance, within the limits of
  [managed Codex instructions](cli-guide.md#managed-codex-base-instructions).

The guidance and the files composed from it are content-addressed below the
state directory, in `agent-guidance/`.

### Project common instructions

Each Project can add common instructions in
`<config dir>/project-guidance/<project-uid>.md`. The UID keeps the file attached
to the same Project when its name or root changes. Missing or whitespace-only
files add nothing; other content is used verbatim, up to 64 KiB. There is no
automatic cleanup when a Project is deleted.

Manage the file with `agent guidance read --project <ref>`,
`validate --project <ref> --file <path|->`,
`set --project <ref> --file <path|-> --if-match <revision>`, and
`delete --project <ref> --if-match <revision>`. Each supports `-o json`.
`-p` is an alias for `--project`. The explicit ref is a registered Project name or `uid:` ref; inactive Projects
are allowed. Empty `--project` is a usage error and never falls back to global
guidance. `reset` is global-only; `delete` requires `--project`.

Read returns raw presence, text, bytes and digest, the selected `projectUID`,
and separate `source`, `effectiveText` and `effectiveDigest` from the existing
load semantics. Thus an empty or whitespace-only file remains visible as raw
content while its effective source is off. Invalid existing UTF-8 is refused on
read; validate a valid candidate to obtain a revision that can replace it.
New candidates must be UTF-8 without NUL and at most 65536 bytes.

Read and validate do not create locks or other files. Set and delete require
the current revision and recheck it under the shared writer lock; stale state
is refused as `agent-guidance-stale`. The revision binds the Project UID,
file presence and exact bytes. These operations preserve global user guidance,
policy and fragments, and never write or repair Registry. See the
[SDK contract](sdk.md#project-guidance-editing) for typed results and cancellation.

Claude tmux and process launches receive one file in this order: global agent
guidance → persona instructions → Project common instructions → Project label
link rules. Codex fresh creates use the same order in base instructions,
with the existing identity paragraph after global guidance. Turning global
guidance off leaves Project instructions enabled and omits that identity paragraph.
No Project instructions means the previous launch bytes remain unchanged.

The launch stores a content-addressed snapshot below the state directory's
`project-guidance/` and records `projmux.io/project-guidance-digest` on the Agent.
Running Agents keep their current prompt. Claude create, resume, relaunch,
Continue topology replay and resume-picker launches read the current Project
file. A changed digest uses the new content, updates the annotation and turns
provider prompt snapshots off; removed instructions remove the digest. An
unchanged digest leaves the recorded snapshot mode alone.
`agent relaunch -o json` reports `project-guidance-changed` in `relaunchReasons`.
A Prepared Claude resume or relaunch freezes these instructions when its recipe
is prepared. Changes made while it waits for the first input apply on the next
resume or relaunch; the first input uses the prepared snapshot.

Unreadable, non-regular or oversized files let a Claude Agent start without Project
instructions and emit `project-guidance-unavailable`. Existing digest annotations
are preserved on this failure so a later readable launch can recover. Other
prompt layers remain enabled.
A Codex fresh create is refused instead, with `codex-managed-base-unavailable`,
as with [unreadable link rules](#rules-in-a-codex-agents-base-instructions).
A Codex resume or relaunch reads the current file again, within the limits of
[managed Codex instructions](cli-guide.md#managed-codex-base-instructions).

## Setting Layers

Settings live in two layers:

| Layer | Where | What |
| --- | --- | --- |
| central | `config.toml` central keys (`[ui] locale`, `[update]`, `[startup]`, `[hooks.*]`, `[env]`, `[ai] split_cwd_from`), `ai-enabled-agents`, `ai-new-window-mode`, `live-resources`, `statusbar-defaults.json`, `projdir`, `workdirs`, `pins`, `tags`, `project-hooks`, `desktop-notify-mode`, `ai-notify-dedupe-seconds`, `agent-question-window-seconds`, `agent-question-answering`, `agent-approval-window-seconds`, `agent-approval-answering`, `agent-default-host`, `agent-idle-sleep`, `experimental-claude-idle-helper`, `provider-accounts.json`, `ai-hook-actions.json`, `ai-semantic-policies.json`, `ai-hooks.d/`, `hooks/`, `personas/`, `profiles/`, `project-links/`, `project-guidance/` | product behavior every surface shares |
| TUI | `statusbar-visibility-*`, `statusbar-decoration*`, `ai-badge-style`, `runtime-diagnostics-visibility`, `keymap.toml`, `tmux-ai-split-mode`, `config.toml` `[theme]`, `[ui] native_keys`, `[ai] resume_*` | how the terminal looks and launches |

Central files live under `${XDG_CONFIG_HOME:-$HOME/.config}/projmux/`, except
`projdir` and `workdirs`, which always live under `$HOME/.config/projmux/` and
do not follow `XDG_CONFIG_HOME`.

Named Agent instructions continue to use the central `personas/` directory, which keeps its older name. The `projmux instructions` commands read and write its files.

TUI is the front layer: only the front entry points (`settings`, `shell`,
`switch`, `config render|apply|edit` and the internal namespace) read it. Every
other public route reads the central layer alone, except that a route opening a
picker may read that picker's theme and keys to paint it.


## Rare Tunables

These are intended for debugging or local policy, not routine setup:

| Variable | Purpose |
| --- | --- |
| `PROJMUX_TMUX_NOTIFY_DEDUPE_SECONDS` | Override the Settings/default collapse window for duplicate AI desktop notifications keyed on the pane-local AI notification key. The Settings value and default apply only when this env is unset or not a positive integer. |
| `PROJMUX_CODEX_TITLE_WATCH_INTERVAL` | Title-watch loop pacing for Codex panes. |
| `PROJMUX_CODEX_REPLY_SETTLE_LOOPS` | Reply-detection settle-loop pacing for Codex panes. |

### Editing host-global Agent guidance

`projmux agent guidance read -o json` reads the user addition without migration
or writes, including diagnostics journaling on failure. It returns `path`, `present`, `text`, `bytes`, `digest`, `revision`,
`maxBytes` (65536), `defaultText`, and `defaultDigest`. Missing and empty files
are distinct (`present=false` versus `true`). Built-in defaults are available
without reading an implementation package.

An existing file with invalid UTF-8 is refused as `agent-guidance-unreadable`
without changing it. Validate a valid replacement and use its revision with
set to repair that file. Existing NUL bytes round-trip through read unchanged;
new candidates still reject NUL.

Validate and save a candidate using a file or standard input:

```sh
projmux agent guidance validate --file ./guidance.md -o json
projmux agent guidance set --file ./guidance.md --if-match <revision> -o json
projmux agent guidance reset --if-match <revision> -o json
```

Use `--file -` for stdin. Validation returns candidate `text`, `bytes`, `digest`,
`revision`, `maxBytes`, `assembledBytes`, and `processAssembledBytes`. Candidates
must be UTF-8 without NUL, at most 64 KiB, and fit both effective tmux and process
assemblies under the current whole/fragment policy. Validation creates no config
directory, lock, migration receipt, policy, snapshot, or diagnostics journal,
including on candidate, filesystem, or usage errors.

Pass the opaque revision from read or validate to set/reset. It identifies the
current user bytes and existence, policy, and fragment inputs affecting assembly.
A change rejects the write with `agent-guidance-stale`; read/validate again.
Saving checks the revision and revalidates inside the policy writer lock. It
replaces only the user file atomically, retains its permissions (new files are
0600), and preserves whole/fragment policy. Application writers share this lock;
external editors that ignore it are outside the concurrency guarantee.

Reset removes the user file and restores the whole-guidance switch, retaining
fragment masks. It retains the existing reset limitation: removal and policy
update are separate operations, so a policy failure can follow successful
removal. Neither operation changes already running Agents. Existing
`show`, `enable`, and `disable` keep their behavior, including show's migration.

New editing failures include `agent-guidance-invalid`, `agent-guidance-too-large`,
`agent-guidance-unreadable`, and `agent-guidance-stale`. CLI diagnostics include
the reason token and cause; the SDK exposes these as typed `Refusal` codes.
The typed SDK methods are `ReadAgentGuidance`, `ValidateAgentGuidance`,
`WriteAgentGuidance`, `ResetAgentGuidance`, `InspectAgentGuidance`, and
`SetAgentGuidanceEnabled`, with result types in `pkg/projmux/core`.
