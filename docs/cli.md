<!-- Code generated from the projmux command manifest (internal/cli/catalog.go). DO NOT EDIT. -->
<!-- Regenerate with: make docs -->

# CLI Reference

This page is generated from the projmux command manifest, the same source the
binary renders `projmux help` and `projmux <route> --help` from. Editing it by
hand is pointless: run `make docs` instead, and a drift test fails the build when the
checked-in page and the manifest disagree.

It documents the routes that exist in this build and nothing else. Contract
spellings a later release will introduce are absent on purpose, as is the
hidden internal plumbing namespace, which is not part of the public surface.

Prose that a manifest cannot hold -- the help boundary contract, exit codes,
per-flag behavior, and task-oriented walkthroughs -- lives in the
[CLI Task Guide](cli-guide.md).

## Selectorless authority

Each label describes what omission means for one graph route; explicit selectors still replace a natural target.

- `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.
- `explicit-target` — the route or caller must name the exact target.
- `refusal` — there is no safe selectorless action; refuse before output or mutation.
- `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Root parser bridges outside the route graph are censused from their parser token lists:

| Bridge | Selectorless authority |
| --- | --- |
| `<bare invocation>` | `natural-omitted` |
| `<root help flag:help>` | `explicit-fan-out` |
| `<root help flag:h>` | `explicit-fan-out` |
| `--version` | `explicit-fan-out` |
| `-version` | `explicit-fan-out` |

## Command effects

Every route declares one allowed-effect record over seven independent resource axes. A pipe separates conditional success outcomes; preflight refusal remains zero-effect. `domain-effect=null` means the route has no typed extension beyond this resource tuple.

The machine-readable manifest contains 275 route-effect records, including hidden plumbing that the public route sections omit.

| Axis | Closed vocabulary |
| --- | --- |
| `identity` | `unchanged|created|reused|removed|replaced` |
| `address` | `unchanged|allocated|renamed|released` |
| `topology` | `unchanged|established|reparented|removed|replaced` |
| `desired-state` | `unchanged|created|reused|removed|replaced` |
| `runtime` | `unchanged|materialized|already-live|reparented|stopped|partially-stopped|agents-stopped|preserved` |
| `focus` | `unchanged|moved-current-client|attached-caller` |
| `cardinality` | `unchanged|exact-one|one-or-more|zero-or-more` |
| `domain-effect` | `null|agent-delivery` |

## Commands

```
projmux <command> [args...]
```

| Command | Kind | Summary |
| --- | --- | --- |
| [`projmux agent`](#projmux-agent) | canonical | Manage Agent state, messages, waits, capabilities, integrations, and account usage |
| [`projmux attention`](#projmux-attention) | canonical | View and manage live tmux pane attention state |
| [`projmux attach`](#projmux-attach) | canonical | Enter a Project runtime from outside tmux |
| [`projmux config`](#projmux-config) | canonical | Edit AI split-mode, enabled-provider, default-agent-host, locale, and agent-question settings; render or apply generated tmux configuration |
| [`projmux create`](#projmux-create) | canonical | Create Projmux resources |
| [`projmux delete`](#projmux-delete) | canonical | Delete Projmux resources with an explicit cascade plan |
| [`projmux describe`](#projmux-describe) | canonical | Describe one Projmux resource |
| [`projmux doctor`](#projmux-doctor) | shortcut | Run read-only runtime and integration diagnostics |
| [`projmux diagnostics`](#projmux-diagnostics) | canonical | Read operational events or create an explicit local support report |
| [`projmux focus`](#projmux-focus) | canonical | Move the current client to a live resource |
| [`projmux get`](#projmux-get) | canonical | Read Projmux resources by selector |
| [`projmux hook`](#projmux-hook) | canonical | List, edit, validate, and trust lifecycle hook config |
| [`projmux label`](#projmux-label) | canonical | Set or remove Projmux resource metadata.labels after creation |
| [`projmux notification`](#projmux-notification) | canonical | Manage pending notification workflow state |
| [`projmux open`](#projmux-open) | canonical | Open a Project runtime and move the current client to it |
| [`projmux instructions`](#projmux-instructions) | canonical | List, show, edit, set, and delete Agent instruction files |
| [`projmux profile`](#projmux-profile) | canonical | List, show, parse, preview, set, and delete named Agent profiles |
| [`projmux link-rules`](#projmux-link-rules) | canonical | Show, replace, and delete one Project's label link rules |
| [`projmux skill`](#projmux-skill) | canonical | List, show, preview, write and delete Claude and Codex skills in their standard locations |
| [`projmux pin`](#projmux-pin) | canonical | Manage pinned project directories |
| [`projmux prune`](#projmux-prune) | canonical | Prune stale Projects and Agents |
| [`projmux quit`](#projmux-quit) | shortcut | Quit the app-owned projmux tmux runtime |
| [`projmux reconcile`](#projmux-reconcile) | canonical | Preview or repair Registry and exact tmux resource drift |
| [`projmux rebind`](#projmux-rebind) | canonical | Rebind a Project to a new absolute root without moving files |
| [`projmux rename`](#projmux-rename) | canonical | Rename a Projmux resource metadata.name |
| [`projmux resources`](#projmux-resources) | shortcut | Inspect live Project, Window, and Pane CPU/RSS attribution |
| [`projmux runtime`](#projmux-runtime) | canonical | Manage the live and ephemeral tmux runtime inventory |
| [`projmux settings`](#projmux-settings) | shortcut | Configure projmux |
| [`projmux setup`](#projmux-setup) | canonical | Probe terminal keys or remediate them with setup terminal |
| [`projmux shell`](#projmux-shell) | shortcut | Open the isolated projmux tmux app |
| [`projmux start`](#projmux-start) | canonical | Start a Project runtime without moving any client |
| [`projmux stop`](#projmux-stop) | canonical | Stop a Project runtime without unregistering anything |
| [`projmux switch`](#projmux-switch) | shortcut | Pick a project and compose create project with open project |
| [`projmux unregister`](#projmux-unregister) | canonical | Unregister Projects from the Registry while preserving runtime and files |
| [`projmux update`](#projmux-update) | canonical | Check installer-aware release update status |
| [`projmux welcome`](#projmux-welcome) | shortcut | Reprint the shell welcome guide |
| [`projmux window`](#projmux-window) | canonical | Open recent window navigation surfaces |
| [`projmux help`](#projmux-help) | canonical | Show bootstrap help |
| [`projmux version`](#projmux-version) | canonical | Print the current version |

## `projmux agent`

Manage Agent state, messages, waits, capabilities, integrations, and account usage

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent status [get [<agent-ref>] | set <unknown|idle|in_progress|approval_required|input_required|response_complete> [<agent-ref>]] [--agent <ref>]
projmux agent topic get|clear [<agent-ref>] [--agent <ref>]
projmux agent topic set <text> [<agent-ref>] [--agent <ref>]
projmux agent stop <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--reason <text>]
projmux agent mark-offline <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]
projmux agent resume <ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--model <model>] [--effort <level>] [--wait-for-peer] [--detach] [-o <mode>] [--reason <text>] [-- <prompt>]
projmux agent resume <ref> --dry-run [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
projmux agent relaunch <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--profile <name>|none] [--instructions <name>|none] [--model <model>] [--effort <level>] [--reset <item>[,...]|all] [--host tmux|process] [--detach] [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json] [--reason <text>] [-- <prompt>]
projmux agent turn start|steer <agent-ref> [--image <path>]... -- <text>
projmux agent turn deliver <agent-ref> [--image <path>]... -- <text>
projmux agent turn interrupt <agent-ref> [--via <client>]
projmux agent approval review <agent-ref> [--request <normalized-id>]
projmux agent approval list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
projmux agent approval answer <agent-ref> <request-id> (--allow | --deny) [--via <popup|cli|client>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
projmux agent review [<agent-ref>] [--agent <ref>] [--base <branch> | --commit <sha> | --instructions <text>]
projmux agent integrate <codex|claude|antigravity|tmux-bell> [--remove] [--dry-run]
projmux agent guidance show [--process] [-o json]
projmux agent guidance read [--project <ref> | -p <ref>] [-o json]
projmux agent guidance validate [--project <ref> | -p <ref>] --file <path|-> [-o json]
projmux agent guidance set [--project <ref> | -p <ref>] --file <path|-> --if-match <revision> [-o json]
projmux agent guidance reset --if-match <revision> [-o json]
projmux agent guidance delete {--project <ref> | -p <ref>} --if-match <revision> [-o json]
projmux agent guidance enable [fragment.md]
projmux agent guidance disable [fragment.md]
projmux agent usage [--model <codex|claude|antigravity|all>] [--window <name>] [--json] [--force]
projmux agent capabilities [<agent-ref> | --provider <codex|claude|antigravity|grok>] [-o json] [--json]
projmux agent models [--provider <claude|codex>] [-o json]
projmux agent message send <agent-ref> [--source <agent-ref>] [--message-ref <ref>] [--reply-to <ref>] [--ttl <duration>] -- <text>
projmux agent message send <agent-ref> --operator [--ttl <duration>] [--wait <duration>] -- <text>
projmux agent message status <message-ref> [-o json]
projmux agent wait <agent-ref> [--until idle] [--timeout <duration>] [-o json]
projmux agent question enable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
projmux agent question disable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
projmux agent question ask <agent-ref> --questions <JSON-array> [--expires-in <duration>] [-o json]
projmux agent question list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
projmux agent question answer <agent-ref> <question-id> [--option <n>=<label>]... [--index <n>=<k>]... [--text <n>=<text>]... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
projmux agent question decline <agent-ref> <question-id> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
projmux agent sessions list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
projmux agent sessions read <agent-ref> [--session <conversation-id>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
projmux agent sessions backfill [--dry-run] [-o json]
projmux agent sessions project <project-ref> [-o json]
projmux agent sessions attribute [--dry-run] [-o json]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux agent guidance`](#projmux-agent-guidance) | Inspect and control global or explicit Project Agent guidance |
| [`projmux agent status`](#projmux-agent-status) | Read or set semantic Agent interaction independently of lifecycle |
| [`projmux agent topic`](#projmux-agent-topic) | Read, set, or clear one exact Agent topic annotation |
| [`projmux agent stop`](#projmux-agent-stop) | Stop one exact process Agent after its provider Wait; preserve the Agent, Pane, and conversation |
| [`projmux agent mark-offline`](#projmux-agent-mark-offline) | Mark one process Agent whose host died Offline without starting its provider; preserve the Agent, Pane, and conversation |
| [`projmux agent resume`](#projmux-agent-resume) | Resume one retired process Agent with optional detached ownership, or rebind an Offline or Failed tmux Agent |
| [`projmux agent relaunch`](#projmux-agent-relaunch) | Restart one exact Claude, Codex, process Antigravity or process Grok Agent on the same conversation with another profile, instructions, model, or effort |
| [`projmux agent turn`](#projmux-agent-turn) | Send, steer, deliver or interrupt a turn on one exact Agent |
| [`projmux agent approval`](#projmux-agent-approval) | Review one exact pending native Codex approval, or list and answer Claude, Codex, process Antigravity and process Grok permission requests |
| [`projmux agent review`](#projmux-agent-review) | Start a native review on an exact-bound Codex Agent |
| [`projmux agent integrate`](#projmux-agent-integrate) | Install, remove, or preview provider hooks and tmux-bell integration |
| [`projmux agent usage`](#projmux-agent-usage) | Read provider account usage quota snapshots |
| [`projmux agent capabilities`](#projmux-agent-capabilities) | Read static provider support or one exact Agent's Registry-backed runtime eligibility |
| [`projmux agent models`](#projmux-agent-models) | List model suggestions for Claude (default) or Codex (app-server); other names are still accepted |
| [`projmux agent message`](#projmux-agent-message) | Exchange bounded untrusted coordination messages; --source selects a source Agent anchor, not caller authentication (default: active Pane) |
| [`projmux agent wait`](#projmux-agent-wait) | Wait read-only for one exact Agent's Registry-backed idle observation |
| [`projmux agent question`](#projmux-agent-question) | Answer one exact Claude, Codex or process Antigravity Agent's current or waiting questions |
| [`projmux agent sessions`](#projmux-agent-sessions) | List the conversations an Agent or a Project has moved through, read one of an Antigravity Agent, backfill past Claude sessions from delivered message frames, or persist their current Registry affiliation |

Canonical spelling: `projmux agent guidance show`, `projmux agent guidance read`, `projmux agent guidance validate`, `projmux agent guidance set`, `projmux agent guidance reset`, `projmux agent guidance delete`, `projmux agent guidance enable`, `projmux agent guidance disable`, `projmux agent status`, `projmux agent topic`, `projmux agent stop`, `projmux agent mark-offline`, `projmux agent resume`, `projmux agent relaunch`, `projmux agent turn start`, `projmux agent turn steer`, `projmux agent turn deliver`, `projmux agent turn interrupt`, `projmux agent approval review`, `projmux agent approval list`, `projmux agent approval answer`, `projmux agent review`, `projmux agent integrate`, `projmux agent usage`, `projmux agent capabilities`, `projmux agent models`, `projmux agent message send`, `projmux agent message status`, `projmux agent wait`, `projmux agent question enable`, `projmux agent question disable`, `projmux agent question ask`, `projmux agent question list`, `projmux agent question answer`, `projmux agent question decline`, `projmux agent sessions list`, `projmux agent sessions read`, `projmux agent sessions backfill`, `projmux agent sessions project`, `projmux agent sessions attribute`

### `projmux agent guidance`

Inspect and control global or explicit Project Agent guidance

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent guidance read [--project <ref> | -p <ref>] [-o json]
projmux agent guidance validate [--project <ref> | -p <ref>] --file <path|-> [-o json]
projmux agent guidance set [--project <ref> | -p <ref>] --file <path|-> --if-match <revision> [-o json]
projmux agent guidance reset --if-match <revision> [-o json]
projmux agent guidance delete {--project <ref> | -p <ref>} --if-match <revision> [-o json]
projmux agent guidance show [--process] [-o json]
projmux agent guidance enable [fragment.md]
projmux agent guidance disable [fragment.md]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux agent guidance read`](#projmux-agent-guidance-read) | Read raw guidance without writes; Project JSON includes oversize recovery metadata |
| [`projmux agent guidance validate`](#projmux-agent-guidance-validate) | Validate a candidate without writes; check assembly limits for global guidance |
| [`projmux agent guidance set`](#projmux-agent-guidance-set) | Atomically replace global user or Project guidance if the revision matches |
| [`projmux agent guidance reset`](#projmux-agent-guidance-reset) | Remove user guidance and restore the whole switch if the revision matches |
| [`projmux agent guidance delete`](#projmux-agent-guidance-delete) | Delete explicit Project guidance if its revision matches |
| [`projmux agent guidance show`](#projmux-agent-guidance-show) | Show ordered guidance sources, effective states, and the final body; migrate legacy guidance once |
| [`projmux agent guidance enable`](#projmux-agent-guidance-enable) | Enable whole guidance or one fragment basename without removing user content |
| [`projmux agent guidance disable`](#projmux-agent-guidance-disable) | Disable whole guidance or one fragment basename while preserving other policy |

Canonical spelling: `projmux agent guidance show`, `projmux agent guidance read`, `projmux agent guidance validate`, `projmux agent guidance set`, `projmux agent guidance reset`, `projmux agent guidance delete`, `projmux agent guidance enable`, `projmux agent guidance disable`

#### `projmux agent guidance read`

Read raw guidance without writes; Project JSON includes oversize recovery metadata

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent guidance read [--project <ref> | -p <ref>] [-o json]
```

Output modes (`-o`): `json`

#### `projmux agent guidance validate`

Validate a candidate without writes; check assembly limits for global guidance

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent guidance validate [--project <ref> | -p <ref>] --file <path|-> [-o json]
```

Output modes (`-o`): `json`

#### `projmux agent guidance set`

Atomically replace global user or Project guidance if the revision matches

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent guidance set [--project <ref> | -p <ref>] --file <path|-> --if-match <revision> [-o json]
```

Output modes (`-o`): `json`

#### `projmux agent guidance reset`

Remove user guidance and restore the whole switch if the revision matches

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent guidance reset --if-match <revision> [-o json]
```

Output modes (`-o`): `json`

#### `projmux agent guidance delete`

Delete explicit Project guidance if its revision matches

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent guidance delete {--project <ref> | -p <ref>} --if-match <revision> [-o json]
```

Output modes (`-o`): `json`

#### `projmux agent guidance show`

Show ordered guidance sources, effective states, and the final body; migrate legacy guidance once

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent guidance show [--process] [-o json]
```

Output modes (`-o`): `json`

#### `projmux agent guidance enable`

Enable whole guidance or one fragment basename without removing user content

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent guidance enable [fragment.md]
```

#### `projmux agent guidance disable`

Disable whole guidance or one fragment basename while preserving other policy

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent guidance disable [fragment.md]
```

### `projmux agent status`

Read or set semantic Agent interaction independently of lifecycle

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent status [get [<agent-ref>] | set <unknown|idle|in_progress|approval_required|input_required|response_complete> [<agent-ref>]] [--agent <ref>]
```

### `projmux agent topic`

Read, set, or clear one exact Agent topic annotation

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent topic get|clear [<agent-ref>] [--agent <ref>]
projmux agent topic set <text> [<agent-ref>] [--agent <ref>]
```

### `projmux agent stop`

Stop one exact process Agent after its provider Wait; preserve the Agent, Pane, and conversation

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=stopped`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent stop <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--reason <text>]
```

Process Agents only; tmux targets are refused before a control write. A detached deferred claim is released by exact claimant identity before child birth, without creating Wait evidence. After birth, success requires the exact generation's durable provider Wait and kernel retirement of its owner and provider. A target already stopped with that evidence is a no-op. A claimant the kernel proves gone counts as released. Unknown or stale owners never become successful stops. Resume uses the preserved conversation.

`--reason <text>` records why this was done: one line of UTF-8, 1 to 200 bytes after trimming, without control characters; anything else is a usage error before the command changes or records anything, and `--dry-run` only checks it. It is kept as written in the record of this command and nothing reads it to decide anything. It is the caller's claim, not a verified fact; do not put secrets in it.

### `projmux agent mark-offline`

Mark one process Agent whose host died Offline without starting its provider; preserve the Agent, Pane, and conversation

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent mark-offline <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]
```

Process Agents only; tmux targets are refused before a write with agent-mark-offline-process-unsupported. It proceeds only when the kernel proves both the recorded host and provider child absent, and proves it again inside the Registry transaction against the exact current activation. A live or unprovable owner is refused with agent-mark-offline-owner-present and nothing is written; use agent stop for a live owner.

Success clears the activation, records status.lastTermination source=reconcile classification=unknown without exit status, sets the Agent Offline and processSession.resumeState=resumable, and keeps the Agent UID, Pane UID, and conversation. No provider Wait evidence is created and the result is never a stop. A target already marked this way is a no-op (already offline). agent resume continues the same conversation.

This also happens by itself: the start of the tmux app, and every running or waiting process owner of the same state directory, 30 seconds after it starts and then every 1 to 2 minutes, makes Agents whose host is gone Offline. When the lost owner had already journaled its provider's Wait, that Wait is recorded instead of unknown, and an Agent without a recorded conversation becomes Offline without becoming resumable. An owner inside a nested PID namespace never does this, and the Agent of an owner that ran in one, or that an older projmux started, is left as it is, because its recorded PIDs prove nothing to others; agent mark-offline still works on it. While no owner and no app has run since the loss, the stored phase stays Running and the status reads unknown.

Other refusals: agent-mark-offline-not-host-lost (no recorded process host, for example already retired after Wait or pending), agent-mark-offline-conversation-unavailable (no resumable conversation recorded for the current generation), and agent-mark-offline-stale (the generation changed while it was read). The receipt operation is agent.mark-offline with every effect axis unchanged; -o receipt prints it and -o none prints nothing.

Output modes (`-o`): `receipt`, `none`

### `projmux agent resume`

Resume one retired process Agent with optional detached ownership, or rebind an Offline or Failed tmux Agent

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=reused|created`
- `address=unchanged|allocated`
- `topology=unchanged|established`
- `desired-state=unchanged|created`
- `runtime=materialized`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent resume <ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--model <model>] [--effort <level>] [--wait-for-peer] [--detach] [-o <mode>] [--reason <text>] [-- <prompt>]
projmux agent resume <ref> --dry-run [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
```

Reconnect the recorded conversation; supported paths can apply current profile settings and explicit model/effort. The Agent stays the same; tmux creates a new Pane, process keeps its Pane with a new generation.

Successful supported JSON results add settingsApplication with entries and notAppliedCount. Entries use setting/status/reason and optional value/requestedValue/nextAction; missing optional values mean unknown, while an empty value means explicit none. Ordered settings: profile, model, effort, instructions, agent-guidance, project-guidance, link-rules, workspace. Statuses: delivered (launch arguments or thread settings ready), recorded (recipe only), pending (frozen recipe awaiting first input), preserved, not-applied, unobserved. Only not-applied counts; profile recording does not prove every profile member reached the provider. No application projection is inferred from a dry-run or unchanged result. Codex refreshes its managed base on resume and relaunch; historical developer messages remain, and shared loaded-thread application is unconfirmed. Workspace value is the resolved CWD; additional roots retain their existing resource representation.

Logical settings group existing ResumeRecipeChange.Field values without renaming them: profile = profile/profileDigest; model = model; effort = effort; instructions = instructions/instructionsDigest; agent-guidance = guidanceDigest; project-guidance = projectGuidanceDigest; link-rules = linkRulesDigest; workspace = workspace.cwd/workspace.additionalWritableRoots. Counts are logical settings, not changed fields. Unknown fields stay unknown. nextAction is display-only text, never an executable instruction for consumers.

Options after -- are prompt text; a trailing registered option gets a stderr reminder without changing input. Existing process Agents are foreground-owned unless --detach is selected; with config agent-host=process, agent relaunch without --detach or --host detaches too, and --detach=false keeps it in the foreground. Turn interrupt controls a turn; agent stop waits for the process provider and owner retirement, or releases a child-free claim without fake Wait. Foreground EOF/INT/TERM ends the owned provider. A frozen recipe is recorded before first input; provider application is pending until startup.

Process resume keeps the Agent UID and Pane UID, starts a fresh owned host generation, and never creates a replacement conversation. It requires processSession.resumeState=resumable and no live owner.

When delete pane removed an Agent's process Pane row, a direct resume or relaunch restores that row under the same Pane UID from the Agent's retirement evidence and stays on the process host; --dry-run previews it and writes nothing. When the deletion is recorded but no evidence pairs with the last termination, it refuses with process-resume-not-resumable instead of starting in tmux; agent relaunch --host tmux still moves it.

Without --wait-for-peer, process Claude requires -- <prompt>: stream-json emits init only after the first user frame. Codex and Antigravity can reattach without a prompt. Antigravity requires ACP session loading and does not support --wait-for-peer. Its instructions accompany the first user turn. This is a new user turn; interrupted turns are not resent.

Process stdout starts with agent uid:<agent> pane uid:<pane> runtime=process foreground=owned. Other -o projections keep their format with ownership on stderr, none suppresses displays, and pane-id is refused. Foreground exit is actual provider Wait, including 128+signal; stdin EOF, INT and TERM stop only this owned provider. The receipt operation is agent.resume: identity reused, address/topology/desired-state unchanged, runtime materialized, and focus unchanged; tmux resume keeps its existing result without a receipt.

Process resume is foreground-owned by default: keep stdin open for the intended lifetime. --detach starts an independent owner and returns exit 0 only after exact owner/binding startup and output commit. Claude requires a prompt; Codex and Antigravity can reattach promptlessly. Ownership reports foreground=detached. Caller EOF, HUP, and caller exit do not end the resumed generation. Tmux targets are refused before mutation. Process-destination agent relaunch also supports --detach as an explicit restart.

--wait-for-peer claims one Offline, resumable Claude or Codex process Agent without starting its provider. It cannot be combined with a prompt or a tmux Agent. The first peer message resumes the recorded conversation as untrusted coordination; the remaining held messages follow in acceptance order. A claimed Claude or Codex Agent also accepts agent turn start as raw first input; a committed relaunch uses its frozen configuration.

A waiting claim prints agent uid:<agent> pane uid:<pane> runtime=process foreground=claimed, followed by the usual foreground=owned result after resume. Other -o modes put ownership on stderr; none suppresses output. In foreground mode, EOF, INT or TERM before provider startup release the claim and exit 0; after startup exit is actual provider Wait. --wait-for-peer --detach returns after an exact child-free claim handshake and survives caller EOF. It reports foreground=detached claim=waiting, with the selected output projection; first peer input starts a new generation of the same conversation. agent stop releases this exact detached claim without inventing child or Wait evidence; after provider birth it requires actual Wait.

Only one exact live claimant can own a deferred Agent. A second claim or ordinary resume is refused with process-resume-owned. A killed claimant is replaced on the next claim attempt, preserving undispatched messages until their deadlines; a potentially dispatched frame is failed with outcomeUnknown and never automatically resent.

Previous interrupted turns and expired controls remain in processSession.history. A killed owner without durable Wait evidence reads unknown and refuses a claim until its Agent is made Offline, by agent mark-offline or by the next look of a running process owner; nothing revives it automatically. Process Claude, Codex and Antigravity can change their launch configuration through agent relaunch.

The preceding killed-owner refusal has one exception: explicit CLI agent resume can recover a current process conversation when the kernel proves both its recorded owner and provider identities absent. It rechecks both inside the reservation transaction, records reconcile/unknown without exit status, and warns that the last turn may have been truncated. Either identity alive or unreadable, or a retired unknown record without identities, keeps the existing refusal. Automatic reattachment and deferred claims do not use this recovery.

Detached resume does not escape the nearest subreaper, cgroup, or PID namespace. Reboot, logout, and whole service/cgroup or PID namespace termination survival are not guaranteed. A Codex sandbox native tool may create a temporary namespace that ends with the tool; detached Agent survival there is not guaranteed.

Resume refusals are process-resume-not-resumable (no resumable record or unknown), process-resume-owned (exact live owner), and process-resume-refused (invalid, ambiguous, unretired, or provider-rejected evidence). They exit nonzero without falling back to a new conversation.

Process Codex resumes the recorded thread when a mismatched attention binding belongs to the same Agent and Pane and exact supervisor Wait evidence, or the Registry's record of the generation before, proves that older generation retired. Attention transfers after owned child birth, before provider initialization, so failed initialization can be retried. Without that proof it refuses before reserving a generation or invoking the provider. process-resume-attention-binding-mismatch reports recordedGeneration and attentionGeneration; Registry, Agent, conversation, and attention records remain unchanged. Inspect the Agent and resolve the attention ownership conflict before retrying; a terminal attention badge alone is not retirement evidence. A matching, absent or damaged attention record does not hold a resume back; the next writer keeps a copy of a damaged file. Process Claude does not refuse for an attention binding: it starts and leaves the other generation's record in place.

Tmux resume retains its existing syntax and detached behavior; process prompt and output options do not apply.

--dry-run previews whether a process Agent can resume now and changes nothing: no Registry or claim write, no provider and no tmux object. It reports resumable, the existing refusal token (process-resume-not-resumable, process-resume-owned, process-resume-refused) with its reason, the recorded generation and conversation ID, whether the owner was lost, and whether a prompt is required. A refusal is an answer with exit 0; an unresolved reference fails as usual. It does not check the provider binary, workspace, profile, instructions or attention ownership, so the resume can still refuse for those. It takes -o json; tmux Agents are refused as a usage error.

A Codex CLI resume reapplies the Agent's current Profile sandbox and approval. Codex CLI cannot apply approval=untrusted; that resume is refused before creating a Pane.

Codex keeps the developer instructions its thread started with; resume cannot replace them.

A native Codex resume applies the model and effort it launches with, and the Profile sandbox and approval, to its thread's later turns, the ones the TUI starts included.

--model and --effort are recorded on the Agent with the source resume (projmux.io/model-source, projmux.io/effort-source).

Model and effort are recorded with their launch source. In tmux, an explicit model or changed profile model is passed; otherwise the conversation keeps its model, whose current provider value is unobserved. Process resume passes the resolved model and effort to its new provider generation. Valid resolved effort is passed on supported paths. Codex refreshes its managed base at restart; historical developer messages remain.

The new Pane carries the name of the Agent's old Pane row; when delete pane left no such row, it is named <agent-name>-pane as create agent names it. A name that cannot be used leaves the automatic one, and a held name is disclosed in one stderr line.

`--reason <text>` records why this was done: one line of UTF-8, 1 to 200 bytes after trimming, without control characters; anything else is a usage error before the command changes or records anything, and `--dry-run` only checks it. It is kept as written in the record of this command and nothing reads it to decide anything. It is the caller's claim, not a verified fact; do not put secrets in it.

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `pane-id`, `none`, `receipt`

### `projmux agent relaunch`

Restart one exact Claude, Codex, process Antigravity or process Grok Agent on the same conversation with another profile, instructions, model, or effort

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged|reused`
- `address=unchanged`
- `topology=unchanged|replaced`
- `desired-state=unchanged|replaced`
- `runtime=unchanged|materialized`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent relaunch <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--profile <name>|none] [--instructions <name>|none] [--model <model>] [--effort <level>] [--reset <item>[,...]|all] [--host tmux|process] [--detach] [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json] [--reason <text>] [-- <prompt>]
```

Explicitly restart the same conversation with the resolved profile, overrides or resets. Settings support depends on host and provider; Codex refreshes its managed base while preserving historical developer messages.

Successful supported JSON results add settingsApplication with entries and notAppliedCount. Entries use setting/status/reason and optional value/requestedValue/nextAction; missing optional values mean unknown, while an empty value means explicit none. Ordered settings: profile, model, effort, instructions, agent-guidance, project-guidance, link-rules, workspace. Statuses: delivered (launch arguments or thread settings ready), recorded (recipe only), pending (frozen recipe awaiting first input), preserved, not-applied, unobserved. Only not-applied counts; profile recording does not prove every profile member reached the provider. No application projection is inferred from a dry-run or unchanged result. Codex refreshes its managed base on resume and relaunch; historical developer messages remain, and shared loaded-thread application is unconfirmed. Workspace value is the resolved CWD; additional roots retain their existing resource representation.

Logical settings group existing ResumeRecipeChange.Field values without renaming them: profile = profile/profileDigest; model = model; effort = effort; instructions = instructions/instructionsDigest; agent-guidance = guidanceDigest; project-guidance = projectGuidanceDigest; link-rules = linkRulesDigest; workspace = workspace.cwd/workspace.additionalWritableRoots. Counts are logical settings, not changed fields. Unknown fields stay unknown. nextAction is display-only text, never an executable instruction for consumers.

Options after -- are prompt text; a trailing registered option gets a stderr reminder without changing input. Existing process Agents are foreground-owned unless --detach is selected; with config agent-host=process, agent relaunch without --detach or --host detaches too, and --detach=false keeps it in the foreground. Turn interrupt controls a turn; agent stop waits for the process provider and owner retirement, or releases a child-free claim without fake Wait. Foreground EOF/INT/TERM ends the owned provider. A frozen recipe is recorded before first input; provider application is pending until startup.

Model and effort are recorded with their launch source. In tmux, an explicit model or changed profile model is passed; otherwise the conversation keeps its model, whose current provider value is unobserved. Process resume passes the resolved model and effort to its new provider generation. Valid resolved effort is passed on supported paths. Codex refreshes its managed base at restart; historical developer messages remain.

--profile switches the Agent's profile (none: no profile) and clears every override but the ones given with it; naming the profile it has keeps its overrides. --instructions overrides the instructions (none: no instructions), and --reset removes the overrides of instructions, model, or effort (all: every one) so they follow the profile again. It is all one restart.

A Codex Agent applies the new model, effort, sandbox, and approval to its thread's later turns. It refreshes its managed base instructions while retaining the same conversation, and refuses a profile switch that would keep the old sandbox or approval (relaunch-codex-permissions-kept), and, while Running in tmux, a restart whose Codex app server does not take thread/settings/update (relaunch-codex-settings-unsupported).

--detach applies only to a process destination, including --host process. It explicitly restarts even with unchanged settings or an already detached owner. The CLI returns exit 0 after an exact startup or child-free claim handshake and reports foreground=detached; later provider exit is read from termination records. Same-host promptless Claude retains its frozen recipe in a detached claim until the first peer input; agent stop releases a child-free claim without inventing Wait, or waits for the actual provider after birth. Unsupported tmux destinations, self-target, and unconfirmed busy restarts are refused before Stop; dry-run changes nothing. With config agent-host=process, a process Agent relaunched without --detach or --host detaches the same way, except that one with nothing to change reports unchanged and keeps running; --detach=false keeps the relaunch in the foreground. With the tmux default, and for tmux Agents, nothing detaches unless asked. Detached owners remain inside their subreaper, cgroup, and PID namespace: reboot, logout, and whole service/cgroup or PID namespace termination survival are not guaranteed, including temporary Codex sandbox native tool namespaces.

Without flags it restarts the Agent with the settings its profile and overrides resolve to now, or reports unchanged; -o json carries currentSettings, newSettings, and relaunchReasons.

When delete pane removed an Agent's process Pane row, a direct resume or relaunch restores that row under the same Pane UID from the Agent's retirement evidence and stays on the process host; --dry-run previews it and writes nothing. When the deletion is recorded but no evidence pairs with the last termination, it refuses with process-resume-not-resumable instead of starting in tmux; agent relaunch --host tmux still moves it.

Claude and Codex execution host changes use --host tmux|process; omitted keeps the current host. Moving preserves Agent UID and conversation, creates a new Pane, and adds host-changed to relaunchReasons. currentHost and targetHost describe both hosts. Claude moving to process requires -- <prompt>, including dry-run; Codex can resume without a prompt. Without --detach, the CLI owns the new process in the foreground; keep stdin open. Moving to tmux takes no first prompt and retires the process through exact supervisor Wait. Codex moving to process reserves the exact broker thread, drains admitted control, retires the old Pane, and waits for unsubscribe plus absence from the loaded catalog on the captured connection. An ACK alone is insufficient; another subscriber or an active turn can delay retirement. Same-thread input remains fenced until the new writer verifies its thread and commits readiness. Cancellation or uncertain retirement preserves an owner-private recovery journal; use its exact --host tmux --yes command to restore the previous recipe after target actual Wait and ownership CAS. Unknown target Wait, changed ownership, or a replaced broker runtime/endpoint refuses recovery without creating a conversation.

Recorded process resume recipe changes refuse before launch with safe recorded-to-current details. Use the exact UID command in the refusal: projmux agent relaunch uid:<agent> --detach (Claude adds -- <prompt>). Explicit relaunch preserves Agent UID, Pane UID, and the recorded conversation; relaunch-no-conversation remains the resume refusal token and does not mean conversation loss.

The process relaunch for Claude, Codex, Antigravity and Grok preserves the Agent UID, Pane UID, and recorded conversation. It stops the old owned child, waits for its durable supervisor Wait and host retirement, then starts a fresh generation, foreground-owned unless the relaunch detaches. If the recorded owner and child kernel identities are both absent, explicit same-host relaunch skips Stop and rechecks their absence with the exact record when reserving a fresh generation. Missing endpoints alone grant no recovery. Lost-host Claude execution requires a nonempty -- <prompt>; an omitted or blank prompt is refused before effects with an exact detached relaunch command. Dry-run accepts an omitted or blank prompt without effects and reports the execution requirement and exact command; JSON adds promptRequired and relaunchCommand only for this preview. Existing promptless claims for live or normally retired Claude hosts are unchanged. The lost generation retains unknown termination evidence, without an invented Wait or exit status. In the foreground, on the same process host, an omitted or whitespace-only Claude prompt stops the old provider and waits with foreground=claimed and no child, even when settings are unchanged. It durably freezes the new launch configuration until the first peer message or user agent turn start; the peer retains its coordination envelope and user text is raw. EOF before input releases the claim with exit 0 and preserves the configuration; SIGKILL permits exact reclaim via agent resume --wait-for-peer. A changed snapshot or conflicting resume override is refused. Other output modes put the claim on stderr. Codex and Antigravity can reattach without a prompt; dry-run requires no prompt. A prompt explicitly restarts a Running Agent even with unchanged settings; use agent turn start to keep the current provider. In foreground mode keep stdin open: EOF, INT, or TERM stops the new owned provider. A process self-target is refused before Stop. Codex resumes through a new dedicated app server after the old writer has an exact Wait; no settings probe is sent to the old writer. The existing resume barrier checks the new writer and uses thread/settings/update followed by another thread/resume when requested settings differ. An active-writer (-32600) refusal retains the recorded conversation and previous settings and prints an exact recovery command.

`--reason <text>` records why this was done: one line of UTF-8, 1 to 200 bytes after trimming, without control characters; anything else is a usage error before the command changes or records anything, and `--dry-run` only checks it. It is kept as written in the record of this command and nothing reads it to decide anything. It is the caller's claim, not a verified fact; do not put secrets in it.

Output modes (`-o`): `json`

### `projmux agent turn`

Send, steer, deliver or interrupt a turn on one exact Agent

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent turn start|steer <agent-ref> [--image <path>]... -- <text>
projmux agent turn deliver <agent-ref> [--image <path>]... -- <text>
projmux agent turn interrupt <agent-ref> [--via <client>]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux agent turn start`](#projmux-agent-turn-start) | Send a new turn to one exact idle Agent |
| [`projmux agent turn steer`](#projmux-agent-turn-steer) | Steer an active Codex or process Antigravity turn; delivery remains unconfirmed |
| [`projmux agent turn deliver`](#projmux-agent-turn-deliver) | Deliver one input as a new or steered turn to one exact Codex or process Antigravity Agent |
| [`projmux agent turn interrupt`](#projmux-agent-turn-interrupt) | Request interruption of a Codex, Claude, process Antigravity or process Grok turn |

Canonical spelling: `projmux agent turn start`, `projmux agent turn steer`, `projmux agent turn deliver`, `projmux agent turn interrupt`

#### `projmux agent turn start`

Send a new turn to one exact idle Agent

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent turn start <agent-ref> [--image <path>]... -- <text>
```

Only an image-capable Antigravity process accepts --image. Repeat it before -- to send local PNG, JPEG, GIF or WebP files with the text (64 files, 20 MiB each, 30 MiB total).

An idle Antigravity or Grok process Agent accepts text through its existing ACP session.

For an Offline, resumable Claude Agent with a live claimant, the claimant starts its owned provider using the exact raw text as the first frame. Success requires verified same-session init; concurrent pending input returns busy. The internal deadline is 30 seconds; expired or cancelled pending input is not submitted, and an uncertain handoff is never automatically replayed. Live Claude turns retain their existing behavior.

For a process-hosted Claude Agent with a running turn, including one Claude started itself, the text joins that turn and the result line adds delivery=joined running-turn=<turn> origin=<host|message|provider>. A pending permission or question (control-pending), 8 joined inputs or 262144 bytes per turn (joined-input-limit), a turn Claude has not visibly started (turn-not-open, or message-handoff-pending and message-handoff-expired for a peer message turn), an interrupt (interrupt-pending) or the turn's event limit (event-limit) refuse with busy, name the reason and write nothing. A peer message turn accepts joined input once Claude visibly starts it, even if its handoff outcome is late. An input Claude answers in a turn of its own after the result is recorded as written with unknown result attribution and is never resent.

#### `projmux agent turn steer`

Steer an active Codex or process Antigravity turn; delivery remains unconfirmed

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent turn steer <agent-ref> [--image <path>]... -- <text>
```

Only an image-capable Antigravity process accepts --image. Repeat it before -- to send local PNG, JPEG, GIF or WebP files with the text (64 files, 20 MiB each, 30 MiB total).

#### `projmux agent turn deliver`

Deliver one input as a new or steered turn to one exact Codex or process Antigravity Agent

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent turn deliver <agent-ref> [--image <path>]... -- <text>
```

Only an image-capable Antigravity process accepts --image. Repeat it before -- to send local PNG, JPEG, GIF or WebP files with the text (64 files, 20 MiB each, 30 MiB total).

The control epoch (tmux) or owned process host chooses start or steer from one lifecycle read. The receipt includes mode=start or mode=steer; steer confirms provider acceptance for Codex or a host write for Antigravity and keeps delivery=unconfirmed. Only an older tmux observer's invalid-operation refusal allows the legacy start-then-steer path. Other failures are never resent. Claude and Grok are unsupported. Quote the text as one argument after --; flag-shaped text stays input.

#### `projmux agent turn interrupt`

Request interruption of a Codex, Claude, process Antigravity or process Grok turn

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent turn interrupt <agent-ref> [--via <client>]
```

Antigravity and Grok process owners send session/cancel for the recorded active turn. Acceptance is not cancellation confirmation; wait for the prompt result before starting another turn.

Claude requires explicit --via <client>: cli, popup, or an operator client name of 1-32 lowercase ASCII letters, digits, and '-', starting with a letter; another name is refused as operator-client-invalid. The source is reported by the caller and does not prove which client was used or who the user is. A sent Esc confirms tmux delivery, not Claude cancellation. The private state file agent-turn-interrupt-audit.jsonl records the exact Agent and Pane UIDs, time, source, and delivery outcome.

### `projmux agent approval`

Review one exact pending native Codex approval, or list and answer Claude, Codex, process Antigravity and process Grok permission requests

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent approval review <agent-ref> [--request <normalized-id>]
projmux agent approval list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
projmux agent approval answer <agent-ref> <request-id> (--allow | --deny) [--via <popup|cli|client>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux agent approval review`](#projmux-agent-approval-review) | Review one exact pending native Codex approval |
| [`projmux agent approval list`](#projmux-agent-approval-list) | List one exact Agent's waiting permission requests with their full tool input |
| [`projmux agent approval answer`](#projmux-agent-approval-answer) | Allow or deny one waiting permission request once; the first answer wins |

Canonical spelling: `projmux agent approval review`, `projmux agent approval list`, `projmux agent approval answer`

#### `projmux agent approval review`

Review one exact pending native Codex approval

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent approval review <agent-ref> [--request <normalized-id>]
```

#### `projmux agent approval list`

List one exact Agent's waiting permission requests with their full tool input

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent approval list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
```

Process Antigravity and Grok list saved ACP requests with only the offered one-time answers. There is no tmux or review fallback.

A Claude Agent lists the permission requests captured while `config agent-approvals --answering projmux` is set.

A Codex Agent lists the pending approvals of its exact native control binding in either answering way: toolName is the approval kind, toolInput its details, answers the flags `agent approval answer` can send, and denyDecision what --deny sends (decline: the turn continues; cancel: the turn stops). An ambiguous request id, or one offering neither allow nor deny, is marked for `agent approval review`.

A listed request may already have been answered in Claude Code's own prompt, the Codex TUI, or `agent approval review`, which stay usable; the first answer wins.

Output modes (`-o`): `json`

#### `projmux agent approval answer`

Allow or deny one waiting permission request once; the first answer wins

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent approval answer <agent-ref> <request-id> (--allow | --deny) [--via <popup|cli|client>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
```

For process Antigravity and Grok, --allow records allow_once and --deny records reject_once only when offered. The owner delivers the saved decision; it never selects a persistent grant.

--allow runs that one tool call as requested; it never changes a permission rule or the tool input. --deny blocks it. Exactly one of them is required.

--via (default cli) is recorded in the audit log as the caller reports it; it is not verified. It takes popup, cli, or an operator client name under the same rule as `agent turn interrupt --via`; another name is refused as operator-client-invalid.

A second or late answer, or one on a request already answered in Claude Code's own prompt, is refused as permission-not-pending.

For a Codex Agent, --allow sends accept, never a widened grant; --deny sends decline when offered, otherwise cancel, which also interrupts the turn; nothing runs either way. A request offering no fitting decision is refused as permission-decision-unavailable, and the result line names the decision sent. It needs `config agent-approvals --answering projmux`, an unknown or ambiguous id is permission-not-pending, and the allowed or denied audit line is written before the answer is sent. `agent approval review` keeps every decision and the picker.

### `projmux agent review`

Start a native review on an exact-bound Codex Agent

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent review [<agent-ref>] [--agent <ref>] [--base <branch> | --commit <sha> | --instructions <text>]
```

### `projmux agent integrate`

Install, remove, or preview provider hooks and tmux-bell integration

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent integrate <codex|claude|antigravity|tmux-bell> [--remove] [--dry-run]
```

### `projmux agent usage`

Read provider account usage quota snapshots

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent usage [--model <codex|claude|antigravity|all>] [--window <name>] [--json] [--force]
projmux agent usage --history [--json] [--model <provider>] [--window <name>] [--metric <name>]
```

### `projmux agent capabilities`

Read static provider support or one exact Agent's Registry-backed runtime eligibility

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent capabilities [<agent-ref> | --provider <codex|claude|antigravity|grok>] [-o json] [--json]
```

Output modes (`-o`): `json`

### `projmux agent models`

List model suggestions for Claude (default) or Codex (app-server); other names are still accepted

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent models [--provider <claude|codex>] [-o json]
```

Output modes (`-o`): `json`

### `projmux agent message`

Exchange bounded untrusted coordination messages; --source selects a source Agent anchor, not caller authentication (default: active Pane)

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=agent-delivery`

```
projmux agent message send <agent-ref> [--source <agent-ref>] [--message-ref <ref>] [--reply-to <ref>] [--ttl <duration>] -- <text>
projmux agent message send <agent-ref> --operator [--ttl <duration>] [--wait <duration>] -- <text>
projmux agent message status <message-ref> [-o json]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux agent message send`](#projmux-agent-message-send) | Submit bounded peer coordination; --source selects a source Agent anchor, not caller authentication (default: active Pane); exits nonzero after printing a failed, refused, expired, or stale receipt |
| [`projmux agent message status`](#projmux-agent-message-status) | Read a payload-free broker delivery receipt |

Canonical spelling: `projmux agent message send`, `projmux agent message status`

#### `projmux agent message send`

Submit bounded peer coordination; --source selects a source Agent anchor, not caller authentication (default: active Pane); exits nonzero after printing a failed, refused, expired, or stale receipt

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=agent-delivery`

```
projmux agent message send <agent-ref> [--source <agent-ref>] [--message-ref <ref>] [--reply-to <ref>] [--ttl <duration>] -- <text>
projmux agent message send <agent-ref> --operator [--ttl <duration>] [--wait <duration>] -- <text>
```

#### `projmux agent message status`

Read a payload-free broker delivery receipt

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=agent-delivery`

```
projmux agent message status <message-ref> [-o json]
```

Output modes (`-o`): `json`

### `projmux agent wait`

Wait read-only for one exact Agent's Registry-backed idle observation

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent wait <agent-ref> [--until idle] [--timeout <duration>] [-o json]
```

Output modes (`-o`): `json`

### `projmux agent question`

Answer one exact Claude, Codex or process Antigravity Agent's current or waiting questions

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent question enable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
projmux agent question disable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
projmux agent question ask <agent-ref> --questions <JSON-array> [--expires-in <duration>] [-o json]
projmux agent question list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
projmux agent question answer <agent-ref> <question-id> [--option <n>=<label>]... [--index <n>=<k>]... [--text <n>=<text>]... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
projmux agent question decline <agent-ref> <question-id> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux agent question enable`](#projmux-agent-question-enable) | Deprecated compatibility command; questions follow the global setting; no effect |
| [`projmux agent question disable`](#projmux-agent-question-disable) | Deprecated compatibility command; questions follow the global setting; no effect |
| [`projmux agent question ask`](#projmux-agent-question-ask) | Record an asynchronous question and return immediately; results arrive as peer messages |
| [`projmux agent question list`](#projmux-agent-question-list) | List one exact Agent's waiting and recent questions |
| [`projmux agent question answer`](#projmux-agent-question-answer) | Answer one waiting question by option label, option number, or explicit free text |
| [`projmux agent question decline`](#projmux-agent-question-decline) | Decline a CLI async, native async Codex or process Antigravity question set |

Canonical spelling: `projmux agent question enable`, `projmux agent question disable`, `projmux agent question ask`, `projmux agent question list`, `projmux agent question answer`, `projmux agent question decline`

#### `projmux agent question enable`

Deprecated compatibility command; questions follow the global setting; no effect

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent question enable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
```

#### `projmux agent question disable`

Deprecated compatibility command; questions follow the global setting; no effect

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent question disable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
```

#### `projmux agent question ask`

Record an asynchronous question and return immediately; results arrive as peer messages

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent question ask <agent-ref> --questions <JSON-array> [--expires-in <duration>] [-o json]
```

Output modes (`-o`): `json`

#### `projmux agent question list`

List one exact Agent's waiting and recent questions

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent question list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
```

Output modes (`-o`): `json`

#### `projmux agent question answer`

Answer one waiting question by option label, option number, or explicit free text

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent question answer <agent-ref> <question-id> [--option <n>=<label>]... [--index <n>=<k>]... [--text <n>=<text>]... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
```

#### `projmux agent question decline`

Decline a CLI async, native async Codex or process Antigravity question set

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent question decline <agent-ref> <question-id> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
```

### `projmux agent sessions`

List the conversations an Agent or a Project has moved through, read one of an Antigravity Agent, backfill past Claude sessions from delivered message frames, or persist their current Registry affiliation

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent sessions list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
projmux agent sessions read <agent-ref> [--session <conversation-id>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
projmux agent sessions backfill [--dry-run] [-o json]
projmux agent sessions project <project-ref> [-o json]
projmux agent sessions attribute [--dry-run] [-o json]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux agent sessions list`](#projmux-agent-sessions-list) | List one exact Agent's recorded and current conversations in time order |
| [`projmux agent sessions read`](#projmux-agent-sessions-read) | Read one past conversation of an exact Antigravity Agent, by default its current one |
| [`projmux agent sessions backfill`](#projmux-agent-sessions-backfill) | Append past Claude sessions attributable to exactly one Agent by their delivered message frames as estimated history |
| [`projmux agent sessions project`](#projmux-agent-sessions-project) | List the conversations attributed to one exact Project, by recorded affiliation or the current Registry |
| [`projmux agent sessions attribute`](#projmux-agent-sessions-attribute) | Append the current Registry affiliation of sessions whose history rows carry no Project, so they stay attributed after their Agent is deleted |

Canonical spelling: `projmux agent sessions list`, `projmux agent sessions read`, `projmux agent sessions backfill`, `projmux agent sessions project`, `projmux agent sessions attribute`

#### `projmux agent sessions list`

List one exact Agent's recorded and current conversations in time order

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent sessions list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
```

Output modes (`-o`): `json`

#### `projmux agent sessions read`

Read one past conversation of an exact Antigravity Agent, by default its current one

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent sessions read <agent-ref> [--session <conversation-id>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]
```

projmux asks a separate Antigravity process to load the conversation and then ends it. It sends no prompt and uses no model turn; the Agent may be running or stopped.

The JSON projection holds the provider's update objects oldest first, in the shape live provider events carry, and omitted counts older updates left out beyond 16 MiB. Sent images are not replayed.

Refusals are sessions-provider-unsupported (not Antigravity), sessions-session-not-found (not in agent sessions list) and sessions-read-failed (not installed, not signed in, or refused by Antigravity).

Output modes (`-o`): `json`

#### `projmux agent sessions backfill`

Append past Claude sessions attributable to exactly one Agent by their delivered message frames as estimated history

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent sessions backfill [--dry-run] [-o json]
```

Output modes (`-o`): `json`

#### `projmux agent sessions project`

List the conversations attributed to one exact Project, by recorded affiliation or the current Registry

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux agent sessions project <project-ref> [-o json]
```

Output modes (`-o`): `json`

#### `projmux agent sessions attribute`

Append the current Registry affiliation of sessions whose history rows carry no Project, so they stay attributed after their Agent is deleted

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux agent sessions attribute [--dry-run] [-o json]
```

Output modes (`-o`): `json`

## `projmux attention`

View and manage live tmux pane attention state

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux attention toggle [pane]
projmux attention clear [pane]
projmux attention arm [pane]
projmux attention list [--json] [--all]
projmux attention window [window] [style]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux attention toggle`](#projmux-attention-toggle) | Toggle attention state for a pane |
| [`projmux attention clear`](#projmux-attention-clear) | Clear attention state for a pane |
| [`projmux attention arm`](#projmux-attention-arm) | Arm focus-only attention consumption |
| [`projmux attention list`](#projmux-attention-list) | List live pane attention state |
| [`projmux attention window`](#projmux-attention-window) | Render window-scoped attention badges |

Canonical spelling: `projmux attention list`, `projmux attention toggle`, `projmux attention clear`, `projmux attention arm`, `projmux attention window`

### `projmux attention toggle`

Toggle attention state for a pane

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux attention toggle [pane]
```

### `projmux attention clear`

Clear attention state for a pane

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux attention clear [pane]
```

### `projmux attention arm`

Arm focus-only attention consumption

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux attention arm [pane]
```

### `projmux attention list`

List live pane attention state

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux attention list [--json] [--all]
```

### `projmux attention window`

Render window-scoped attention badges

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux attention window [window] [style]
```

## `projmux attach`

Enter a Project runtime from outside tmux

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux attach project <ref>
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux attach project`](#projmux-attach-project) | Enter a Project runtime from outside tmux, materializing it when offline |

Canonical spelling: `projmux attach project`

### `projmux attach project`

Enter a Project runtime from outside tmux, materializing it when offline

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged|created`
- `address=unchanged|allocated`
- `topology=unchanged|established`
- `desired-state=unchanged|created`
- `runtime=materialized|already-live`
- `focus=attached-caller`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux attach project <ref>
```

## `projmux config`

Edit AI split-mode, enabled-provider, default-agent-host, locale, and agent-question settings; render or apply generated tmux configuration

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config edit [--get|--set <mode>]
projmux config providers [--enable <id>|--disable <id>]
projmux config accounts add <name> --provider <codex|claude> --root <absolute-directory> [-o json]
projmux config accounts list [-o json]
projmux config accounts remove <name|uid:account-…> [-o json]
projmux config locale [--set <value>]
projmux config agent-host [--default <tmux|process>]
projmux config agent-idle-sleep [--after <duration|off>]
projmux config resources [--set <on|off>]
projmux config ai-default-mode [--set <mode>]
projmux config statusbar-visibility [--key <leaf> --set <on|off>]
projmux config agent-questions [--answering <claude|projmux>] [--window <seconds|unlimited>]
projmux config agent-approvals [--answering <claude|projmux>] [--window <seconds>]
projmux config render standalone|app [--bin <path>]
projmux config apply [--bin <path>] [--config <path>] [--socket <name>] [--no-reload]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux config edit`](#projmux-config-edit) | Edit the AI split-mode configuration |
| [`projmux config providers`](#projmux-config-providers) | List AI providers as enabled or disabled; --enable or --disable changes one |
| [`projmux config accounts`](#projmux-config-accounts) | Register, list, or retire non-sensitive provider account references |
| [`projmux config locale`](#projmux-config-locale) | Show the [ui] locale setting and its config.toml; --set stores a new one |
| [`projmux config agent-questions`](#projmux-config-agent-questions) | Show how Claude and Codex agent questions are answered and how long they wait; --answering or --window changes them |
| [`projmux config agent-approvals`](#projmux-config-agent-approvals) | Show how agent permission requests are answered and how long a captured one waits; --answering or --window changes them |
| [`projmux config agent-host`](#projmux-config-agent-host) | Show the central default agent host; --default stores tmux or process |
| [`projmux config agent-idle-sleep`](#projmux-config-agent-idle-sleep) | Show how long an idle process Agent waits before it sleeps; --after stores a duration or off |
| [`projmux config resources`](#projmux-config-resources) | Read or change central resource sampling; returns JSON |
| [`projmux config ai-default-mode`](#projmux-config-ai-default-mode) | Read or change the central default AI window mode; returns JSON |
| [`projmux config statusbar-visibility`](#projmux-config-statusbar-visibility) | Read or patch central status bar visibility; returns JSON |
| [`projmux config render`](#projmux-config-render) | Print a generated tmux config to stdout; writes nothing |
| [`projmux config apply`](#projmux-config-apply) | Write the generated app tmux config and reload the live projmux server |

Canonical spelling: `projmux config edit`, `projmux config providers`, `projmux config accounts add`, `projmux config accounts list`, `projmux config accounts remove`, `projmux config locale`, `projmux config agent-questions`, `projmux config agent-approvals`, `projmux config agent-host`, `projmux config agent-idle-sleep`, `projmux config resources`, `projmux config ai-default-mode`, `projmux config statusbar-visibility`, `projmux config render`, `projmux config apply`

### `projmux config edit`

Edit the AI split-mode configuration

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config edit [--get|--set <mode>]
```

`--get` prints the TUI split default `tmux-ai-split-mode` when it holds a valid mode, else the central `ai-new-window-mode`, else `selective`. `--set` writes only `tmux-ai-split-mode`.

### `projmux config providers`

List AI providers as enabled or disabled; --enable or --disable changes one

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config providers
projmux config providers --enable <id>
projmux config providers --disable <id>
```

### `projmux config accounts`

Register, list, or retire non-sensitive provider account references

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config accounts add <name> --provider <codex|claude> --root <absolute-directory> [-o json]
projmux config accounts list [-o json]
projmux config accounts remove <name|uid:account-…> [-o json]
```

Registration only canonicalizes and stats an existing directory. Authentication remains unverified; no credentials, provider execution, or Agent lifecycle changes. Removal retains a tombstone; same-name re-registration creates a fresh UID. Unknown write outcomes must not be automatically retried.

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux config accounts add`](#projmux-config-accounts-add) | Register a non-sensitive provider directory reference |
| [`projmux config accounts list`](#projmux-config-accounts-list) | List active provider account references |
| [`projmux config accounts remove`](#projmux-config-accounts-remove) | Retire an exact account name or UID reference |

Canonical spelling: `projmux config accounts add`, `projmux config accounts list`, `projmux config accounts remove`

#### `projmux config accounts add`

Register a non-sensitive provider directory reference

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config accounts add <name> --provider <codex|claude> --root <absolute-directory> [-o json]
```

Output modes (`-o`): `json`

#### `projmux config accounts list`

List active provider account references

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config accounts list [-o json]
```

Output modes (`-o`): `json`

#### `projmux config accounts remove`

Retire an exact account name or UID reference

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config accounts remove <name|uid:account-…> [-o json]
```

Output modes (`-o`): `json`

### `projmux config locale`

Show the [ui] locale setting and its config.toml; --set stores a new one

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config locale
projmux config locale --set <value>
```

### `projmux config agent-questions`

Show how Claude and Codex agent questions are answered and how long they wait; --answering or --window changes them

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config agent-questions
projmux config agent-questions --answering <claude|projmux>
projmux config agent-questions --window <seconds|unlimited>
```

### `projmux config agent-approvals`

Show how agent permission requests are answered and how long a captured one waits; --answering or --window changes them

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config agent-approvals [--answering <claude|projmux>] [--window <seconds>]
```

`claude` (default) leaves every Claude request to Claude Code's own prompt and refuses `agent approval answer`. `projmux` also captures Claude permission requests and lets `agent approval answer` allow or deny Claude and Codex requests remotely; the provider's own prompt stays usable and the first answer wins.

Codex approvals are never captured: the provider holds them, `agent approval list` shows them in either way, and `agent approval review` answers them in either way.

--window is 60..3600 seconds (default 900); there is no unlimited value. An unanswered request expires with no decision.

### `projmux config agent-host`

Show the central default agent host; --default stores tmux or process

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config agent-host [--default <tmux|process>]
```

Reads and writes agent-default-host in the central config directory. Unset or invalid stored values read as tmux. Prints `default <host>` after a read or save. Public CLI new Agents follow this value when --host is omitted; process selects detached startup. Explicit --host wins, and explicit process retains foreground ownership.

### `projmux config agent-idle-sleep`

Show how long an idle process Agent waits before it sleeps; --after stores a duration or off

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config agent-idle-sleep [--after <duration|off>]
```

Reads and writes agent-idle-sleep in the central config directory. Unset reads as 30m; a stored value that cannot be read reads as off. --after takes a duration of at least 1m, such as 45m or 2h, or off. Prints `after <value>` after a read or save. Only a detached headless Claude or Codex Agent is put to sleep, and a running owner follows a changed value.

### `projmux config resources`

Read or change central resource sampling; returns JSON

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config resources [--set <on|off>]
```

Reads and writes live-resources only; default off. JSON resources reports effective, saved, source (default/saved), and invalid. Does not start sampling or reload tmux.

### `projmux config ai-default-mode`

Read or change the central default AI window mode; returns JSON

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config ai-default-mode [--set <mode>]
```

Modes: claude, codex, antigravity, selective, resume, shell. Default selective. Front overrides still win; saving does not launch a provider.

### `projmux config statusbar-visibility`

Read or patch central status bar visibility; returns JSON

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config statusbar-visibility [--key <leaf> --set <on|off>]
```

Reads all 12 central leaves in key order. --key and --set must appear together. Leaf keys: notifications-hud, agent-usage-hud, project, working-directory, git, clock, agent-usage-provider-claude, agent-usage-provider-codex, agent-usage-window-claude-5h, agent-usage-window-claude-weekly, agent-usage-window-codex-5h, agent-usage-window-codex-weekly. Defaults on except codex-5h off. settings-launcher is TUI only and refused. Patches preserve other values and unknown stored fields; concurrent writers are not serialized. Front overrides still win; their settings are not written. JSON reports effective, saved, source (default/central), and invalid with existing loader semantics.

### `projmux config render`

Print a generated tmux config to stdout; writes nothing

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config render standalone [--bin <path>]
projmux config render app [--bin <path>]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux config render standalone`](#projmux-config-render-standalone) | Print the snippet you source from your own tmux.conf |
| [`projmux config render app`](#projmux-config-render-app) | Print the config the app-owned projmux tmux server runs from |

#### `projmux config render standalone`

Print the snippet you source from your own tmux.conf

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config render standalone [--bin <path>]
```

Canonical spelling: `projmux config render`

#### `projmux config render app`

Print the config the app-owned projmux tmux server runs from

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config render app [--bin <path>]
```

Canonical spelling: `projmux config render`

### `projmux config apply`

Write the generated app tmux config and reload the live projmux server

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux config apply [--bin <path>] [--config <path>] [--socket <name>] [--no-reload]
```

## `projmux create`

Create Projmux resources

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux create project --root <absolute-path> [--name <name>] [--label key=value]... [-o <mode>]
projmux create window [--host tmux|process] [--project <ref> | -p <ref>] [--provider shell|<provider>] [--creator uid:<agent>] [--name <name>] [--label key=value]... [-o <mode>] [-- <payload>]
projmux create pane [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]
projmux create agent [--host tmux|process] [--detach] [--provider <provider>] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--interactive-only] [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]
projmux create codex [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--interactive-only] [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]
projmux create claude [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]
projmux create antigravity [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]
projmux create notification --text <s> --target <SESSION[:WINDOW[.PANE]]> [--socket <s>] [--severity info|warn|critical] [--source <source>] [--ttl <seconds>] [--id <id>] [--json]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux create project`](#projmux-create-project) | Register one exact filesystem path as a Registry Project; no runtime is materialized |
| [`projmux create window`](#projmux-create-window) | Create a Window below one Project, opening on a shell Pane or on one Agent; the runtime is materialized detached |
| [`projmux create pane`](#projmux-create-pane) | Create a shell Pane detached on an explicit Pane or the Window's exact shell or Agent anchor |
| [`projmux create agent`](#projmux-create-agent) | Create an Agent detached on an explicit Pane or the Window's exact shell or Agent anchor; --provider or the selected profile names the provider |
| [`projmux create notification`](#projmux-create-notification) | Create a pending notification row |

Provider shortcuts:

| Route | Summary |
| --- | --- |
| [`projmux create codex`](#projmux-create-codex) | Provider shortcut for create agent --provider codex |
| [`projmux create claude`](#projmux-create-claude) | Provider shortcut for create agent --provider claude |
| [`projmux create antigravity`](#projmux-create-antigravity) | Provider shortcut for create agent --provider antigravity |

Canonical spelling: `projmux create project`, `projmux create window`, `projmux create pane`, `projmux create agent`, `projmux create notification`, `projmux create codex`, `projmux create claude`, `projmux create antigravity`

### `projmux create project`

Register one exact filesystem path as a Registry Project; no runtime is materialized

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=created|reused`
- `address=allocated|unchanged`
- `topology=established|unchanged`
- `desired-state=created|reused`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux create project --root <absolute-path> [--name <name>] [--label key=value]... [-o <mode>]
```

Without `--name` a new Project is named after its root directory, sanitized into a valid name (`my repo` becomes `my-repo`). When that basename is empty (the filesystem root) or another Project already holds it, the Project is named by its exact uid instead; no numbered variant is ever invented.

An explicit `--name` that another Project holds exits 2 with no Registry write. A root that is already registered reuses its Project; an explicit `--name` there must match the stored name.

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `none`, `receipt`

### `projmux create window`

Create a Window below one Project, opening on a shell Pane or on one Agent; the runtime is materialized detached

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=created`
- `address=allocated`
- `topology=established`
- `desired-state=created`
- `runtime=materialized`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux create window [--host tmux|process] [--project <ref> | -p <ref>] [--provider shell|<provider>] [--creator uid:<agent>] [--name <name>] [--label key=value]... [-o <mode>] [-- <payload>]
```

`--creator uid:<agent>` declares the Agent that created this one. It is recorded as `projmux.io/creator-basis=explicit` with `projmux.io/creator-agent` only when no pane or process chain is observed; a valid pane chain wins over process-chain, which wins over a declaration, and a different declaration is reported on stderr. A value that names no Agent refuses the create before anything changes. The record is provenance, never authentication.

With an Agent --provider, omitted --host follows config agent-host; process selects detached startup. Without --host, a create run by a process-hosted Agent (observed from its process chain, never from --creator) is process-hosted with detached startup, whatever the saved default is. Shell-only Windows remain tmux. Explicit --host overrides the setting. --host process creates a virtual Window with one foreground-owned Claude, Codex, Antigravity or Grok Agent, no shell, and no tmux calls. It requires an explicit Project and --provider claude|codex|antigravity|grok; missing providers fail with process-window-provider-required and other providers (including shell) with process-window-provider-unsupported before any write. Keep stdin open; EOF stops the owned provider. The payload is the Agent initial task.

A virtual Window materializes when it needs tmux. create agent, create pane, and agent relaunch --host tmux use the requested Pane as its first tmux Pane without adding a shell. focus window uid:<ref> opens one shell. open and attach use an existing terminal Window, or materialize the primary Window with one shell when all Windows are virtual. Project picker and sidebar selection retain the virtual-primary-window refusal until virtual navigation is supported. Process Pane actions retain their process capability refusals.

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `pane-id`, `none`, `receipt`

### `projmux create pane`

Create a shell Pane detached on an explicit Pane or the Window's exact shell or Agent anchor

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=created`
- `address=allocated`
- `topology=established`
- `desired-state=created`
- `runtime=materialized`
- `focus=unchanged`
- `cardinality=one-or-more`
- `domain-effect=null`

```
projmux create pane [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]
```

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `pane-id`, `none`, `receipt`

### `projmux create agent`

Create an Agent detached on an explicit Pane or the Window's exact shell or Agent anchor; --provider or the selected profile names the provider

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=created`
- `address=allocated`
- `topology=established`
- `desired-state=created`
- `runtime=materialized`
- `focus=unchanged`
- `cardinality=one-or-more`
- `domain-effect=null`

```
projmux create agent [--host tmux|process] [--detach] [--provider <provider>] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--interactive-only] [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]
```

Omitted --host follows config agent-host --default tmux|process (unset: tmux). Without --host, a create run by a process-hosted Agent (observed from its process chain, never from --creator) is process-hosted with detached startup, whatever the saved default is. Inferred process returns after detached startup, regardless of tty or stdin; explicit --host overrides the setting, and explicit --host process owns one foreground Claude, Codex, Antigravity or Grok Agent without tmux. Antigravity uses agy acp and prefixes launch instructions to the first user prompt. Only text input is supported; reverse requests are rejected. Grok runs only on the process host, through grok agent stdio with the sign-in of grok login; it takes text turns, interrupts and approvals, and refuses images, input to a running turn, questions and agent messages. Without the grok CLI or its sign-in the create fails and names the missing step. It requires an exact Project or Window, and accepts --create-window --window <exact name> to ensure a virtual Window when absent (an existing name is reused). It refuses fan-out, Pane anchors, placement, interactive modes, and -o pane-id before creation.

Agent provider shortcuts accept the same host/detach policy. Explicit --detach=true or --detach=false overrides inferred lifetime; detach requires selected process. create agent --host process --detach returns exit 0 after verified startup and ownership; its Agent stays alive after stdin EOF, caller exit, terminal HUP, or caller provider group termination. Ownership reports foreground=detached; provider exit is read through existing termination records. agent stop stops one exact process generation after actual Wait and preserves its conversation. Direct create window --detach and tmux detach are unsupported. Reboot, logout, and whole service/cgroup or PID namespace termination survival are not guaranteed. An owner may reparent to the nearest subreaper; detachment does not escape its cgroup or PID namespace. Codex sandbox native tools may use a temporary PID namespace that ends with the tool, so detached Agents launched there may die after success.

Foreground process creation exits with the provider's actual Wait exit code (signals: 128 + signal number). EOF, INT, and TERM stop the owned provider. Provider content never appears on stdout. Default output starts with Agent/Pane UID ownership; other projections keep their existing stdout and put ownership on stderr; -o none suppresses both displays.

The foreground owner stops its provider on stdin EOF: </dev/null or closed stdin (CI steps, cron, nohup, or a noninteractive shell's &) can end it immediately. Keep stdin open, for example: `d=$(mktemp -d); mkfifo "$d/in"; exec 3<>"$d/in"; projmux create agent --host process --provider claude --project alpha <"$d/in"; exec 3>&-; rm -r "$d"`.

Measured isolated foreground CLI exits (exit always follows actual provider Wait, rather than the owner's signal):

| Owner/provider ending | Graceful EOF-aware stub | Provider requiring TERM |
| --- | --- | --- |
| Owner stdin EOF, including /dev/null | 0 | 143 |
| Owner INT or TERM | 0 | 128 + the provider's actual signal |
| Provider exits itself | Its exit code (tested: 9) | 143 for SIGTERM |

Process post-create hooks run only with [hooks.post-create] runtime="process"; this also opts the hook into process Agents, while tmux execution stays unchanged. Questions follow the global setting: native process questions use exact typed delivery; projmux questions retain their answer window. Approvals use agent approval commands. Default guidance explains process execution; off/custom guidance is unchanged.

An explicit `--provider` wins, and a profile that names another provider is refused. Without `--provider`, the provider is the one named by the profile that `--profile <name>` or a `role` creation label selects.

When neither decides it -- no profile, `--profile none`, or a profile without `provider` -- the create is refused as requiring `--provider`.

Codex applies --instructions only when a new Agent starts with a prompt through its native thread. A promptless or --interactive-only Codex create with instructions is refused before creation.

`--creator uid:<agent>` declares the Agent that created this one. It is recorded as `projmux.io/creator-basis=explicit` with `projmux.io/creator-agent` only when no pane or process chain is observed; a valid pane chain wins over process-chain, which wins over a declaration, and a different declaration is reported on stderr. A value that names no Agent refuses the create before anything changes. The record is provenance, never authentication.

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `pane-id`, `none`, `receipt`

### `projmux create notification`

Create a pending notification row

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux create notification --text <s> --target <SESSION[:WINDOW[.PANE]]> [--socket <s>] [--severity info|warn|critical] [--source <source>] [--ttl <seconds>] [--id <id>] [--json]
```

### `projmux create codex`

Provider shortcut for create agent --provider codex

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=created`
- `address=allocated`
- `topology=established`
- `desired-state=created`
- `runtime=materialized`
- `focus=unchanged`
- `cardinality=one-or-more`
- `domain-effect=null`

```
projmux create codex [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--interactive-only] [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]
```

Omitted --host follows config agent-host (unset: tmux; process: detached startup). Without --host, a create run by a process-hosted Agent (observed from its process chain, never from --creator) is process-hosted with detached startup, whatever the saved default is. Explicit --host wins; explicit process is foreground. --detach=true|false overrides process lifetime; tmux detach is unsupported. The process restrictions of create agent also apply.

Profile sandbox and approval apply on native and plain CLI creates. A plain CLI create with approval=untrusted is refused before creating an Agent.

Instructions from --instructions or a Profile apply when the create includes a prompt and opens a native thread. Promptless and --interactive-only creates with instructions are refused.

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `pane-id`, `none`, `receipt`

### `projmux create claude`

Provider shortcut for create agent --provider claude

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=created`
- `address=allocated`
- `topology=established`
- `desired-state=created`
- `runtime=materialized`
- `focus=unchanged`
- `cardinality=one-or-more`
- `domain-effect=null`

```
projmux create claude [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]
```

Omitted --host follows config agent-host (unset: tmux; process: detached startup). Without --host, a create run by a process-hosted Agent (observed from its process chain, never from --creator) is process-hosted with detached startup, whatever the saved default is. Explicit --host wins; explicit process is foreground. --detach=true|false overrides process lifetime; tmux detach is unsupported. The process restrictions of create agent also apply.

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `pane-id`, `none`, `receipt`

### `projmux create antigravity`

Provider shortcut for create agent --provider antigravity

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=created`
- `address=allocated`
- `topology=established`
- `desired-state=created`
- `runtime=materialized`
- `focus=unchanged`
- `cardinality=one-or-more`
- `domain-effect=null`

```
projmux create antigravity [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]
```

Omitted --host follows config agent-host (unset: tmux; process: detached startup). Without --host, a create run by a process-hosted Agent (observed from its process chain, never from --creator) is process-hosted with detached startup, whatever the saved default is. Explicit --host wins; explicit process is foreground. --detach=true|false overrides process lifetime; tmux detach is unsupported. The process restrictions of create agent also apply.

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `pane-id`, `none`, `receipt`

## `projmux delete`

Delete Projmux resources with an explicit cascade plan

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux delete project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]
projmux delete window [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]
projmux delete pane [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]
projmux delete agent [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes] [--reason <text>]
projmux delete notification <id> | --all
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux delete project`](#projmux-delete-project) | Deprecated alias of unregister project; unregisters Projects and Registry descendants while preserving roots, Git/worktrees, and runtime |
| [`projmux delete window`](#projmux-delete-window) | Delete Registry Windows and every descendant Agent and Pane, killing an exact live tmux mirror when present and first stopping any running process Agent of the plan through its owner host, as delete pane and delete agent do; no selector inside tmux means the active Window, and --all means every Window in the registry |
| [`projmux delete pane`](#projmux-delete-pane) | Delete Panes; an Agent-owned current Pane leaves its Agent Offline; no selector inside tmux means the active Pane, and --all means every Pane in the registry |
| [`projmux delete agent`](#projmux-delete-agent) | Delete Agents and their managed Panes; projmux.io/protected labels refuse deletion; no selector inside tmux means the active Agent, and --all means every Agent in the registry |
| [`projmux delete notification`](#projmux-delete-notification) | Delete pending notification rows |

Canonical spelling: `projmux unregister project`, `projmux delete window`, `projmux delete pane`, `projmux delete agent`, `projmux delete notification`

### `projmux delete project`

Deprecated alias of unregister project; unregisters Projects and Registry descendants while preserving roots, Git/worktrees, and runtime

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=removed`
- `address=released`
- `topology=removed`
- `desired-state=removed`
- `runtime=preserved`
- `focus=unchanged`
- `cardinality=one-or-more`
- `domain-effect=null`

```
projmux delete project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]
```

Aliases: `projects`

Canonical spelling: `projmux unregister project`

### `projmux delete window`

Delete Registry Windows and every descendant Agent and Pane, killing an exact live tmux mirror when present and first stopping any running process Agent of the plan through its owner host, as delete pane and delete agent do; no selector inside tmux means the active Window, and --all means every Window in the registry

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=removed`
- `address=released`
- `topology=removed`
- `desired-state=removed`
- `runtime=unchanged|stopped`
- `focus=unchanged|moved-current-client`
- `cardinality=one-or-more`
- `domain-effect=null`

```
projmux delete window [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]
```

Aliases: `windows`

### `projmux delete pane`

Delete Panes; an Agent-owned current Pane leaves its Agent Offline; no selector inside tmux means the active Pane, and --all means every Pane in the registry

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=removed`
- `address=released`
- `topology=removed`
- `desired-state=removed`
- `runtime=unchanged|stopped`
- `focus=unchanged|moved-current-client`
- `cardinality=one-or-more`
- `domain-effect=null`

```
projmux delete pane [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]
```

Aliases: `panes`

A selector that resolves to exactly one Pane deletes it without confirmation. No selector (the active Pane), --all, or several Panes need --yes, or a yes at the terminal prompt; without a terminal the delete is refused with exit 2. --dry-run only prints the plan.

### `projmux delete agent`

Delete Agents and their managed Panes; projmux.io/protected labels refuse deletion; no selector inside tmux means the active Agent, and --all means every Agent in the registry

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=removed`
- `address=released`
- `topology=removed`
- `desired-state=removed`
- `runtime=unchanged|stopped`
- `focus=unchanged|moved-current-client`
- `cardinality=one-or-more`
- `domain-effect=null`

```
projmux delete agent [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes] [--reason <text>]
```

Aliases: `agents`

`--reason <text>` records why this was done: one line of UTF-8, 1 to 200 bytes after trimming, without control characters; anything else is a usage error before the command changes or records anything, and `--dry-run` only checks it. It is kept as written in the record of this command and nothing reads it to decide anything. It is the caller's claim, not a verified fact; do not put secrets in it.

### `projmux delete notification`

Delete pending notification rows

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux delete notification <id> | --all
```

Aliases: `notifications`

## `projmux describe`

Describe one Projmux resource

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux describe project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... [-o <mode>]
projmux describe window [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]
projmux describe pane [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]
projmux describe agent [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux describe project`](#projmux-describe-project) | Describe one Project resource; with no selector inside tmux, the active Project |
| [`projmux describe window`](#projmux-describe-window) | Describe one Window resource; inside tmux a reference resolves within the active Project and no selector means the active Window |
| [`projmux describe pane`](#projmux-describe-pane) | Describe one Pane resource; inside tmux a reference resolves within the active Project and no selector means the active Pane |
| [`projmux describe agent`](#projmux-describe-agent) | Describe one Agent resource; inside tmux a reference resolves within the active Project and no selector means the Agent owning the active Pane |

Canonical spelling: `projmux describe project`, `projmux describe window`, `projmux describe pane`, `projmux describe agent`

### `projmux describe project`

Describe one Project resource; with no selector inside tmux, the active Project

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux describe project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... [-o <mode>]
```

Aliases: `projects`

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `none`

### `projmux describe window`

Describe one Window resource; inside tmux a reference resolves within the active Project and no selector means the active Window

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux describe window [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]
```

Aliases: `windows`

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `none`

### `projmux describe pane`

Describe one Pane resource; inside tmux a reference resolves within the active Project and no selector means the active Pane

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux describe pane [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]
```

Aliases: `panes`

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `none`

### `projmux describe agent`

Describe one Agent resource; inside tmux a reference resolves within the active Project and no selector means the Agent owning the active Pane

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux describe agent [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]
```

Aliases: `agents`

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `none`

## `projmux doctor`

Run read-only runtime and integration diagnostics

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux doctor [--json] [--section <name>] [--verbose]
```

## `projmux diagnostics`

Read operational events or create an explicit local support report

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux diagnostics log [--json] [--tail <n>] [--level info|warn|error] [--component <name>] [--path]
projmux diagnostics agent-hook [--tail <n>] [--json] [--path]
projmux diagnostics report [--output <path>]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux diagnostics log`](#projmux-diagnostics-log) | Read the bounded local operations journal |
| [`projmux diagnostics agent-hook`](#projmux-diagnostics-agent-hook) | Read the bounded Agent hook ingest journal |
| [`projmux diagnostics report`](#projmux-diagnostics-report) | Create an explicit redacted local support report |

Canonical spelling: `projmux diagnostics log`, `projmux diagnostics agent-hook`, `projmux diagnostics report`

### `projmux diagnostics log`

Read the bounded local operations journal

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux diagnostics log [--json] [--tail <n>] [--level info|warn|error] [--component <name>] [--path]
```

### `projmux diagnostics agent-hook`

Read the bounded Agent hook ingest journal

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux diagnostics agent-hook [--tail <n>] [--json] [--path]
```

### `projmux diagnostics report`

Create an explicit redacted local support report

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux diagnostics report [--output <path>]
```

## `projmux focus`

Move the current client to a live resource

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux focus project <ref> [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]
projmux focus window <ref> {--project <ref> | -p <ref>} [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]
projmux focus window uid:<uid> [--project <ref> | -p <ref>] [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]
projmux focus pane <ref> {--project <ref> | -p <ref>} {--window <ref> | -w <ref>} [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]
projmux focus pane uid:<uid> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>] [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux focus project`](#projmux-focus-project) | Move the current client to an already-live Project; never materializes |
| [`projmux focus window`](#projmux-focus-window) | Move the current client to a Window; a virtual Window uid materializes with one shell |
| [`projmux focus pane`](#projmux-focus-pane) | Move the current client to an already-live Pane in an exact live root session; never materializes |

Canonical spelling: `projmux focus project`, `projmux focus window`, `projmux focus pane`

### `projmux focus project`

Move the current client to an already-live Project; never materializes

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=moved-current-client`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux focus project <ref> [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]
```

`<ref>` is the live tmux session name, or `uid:<uid>` for a Registry Project, which resolves to its `status.session.name`. A `uid:` ref uses the Project's recorded socket; an explicit `--socket` naming another server exits 2. The resolved session must still be live.

### `projmux focus window`

Move the current client to a Window; a virtual Window uid materializes with one shell

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged|created`
- `address=unchanged|allocated`
- `topology=unchanged|established`
- `desired-state=unchanged|created`
- `runtime=unchanged|materialized`
- `focus=moved-current-client`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux focus window <ref> {--project <ref> | -p <ref>} [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]
projmux focus window uid:<uid> [--project <ref> | -p <ref>] [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]
```

A plain `<ref>` is a live window name or `@id` and requires `--project`. `uid:<uid>` names a Registry Window, which resolves to its `status.runtimeID` inside its owning Project's session, so `--project` is optional; when given it must be that Project (`uid:` or its session name) or the route exits 2. `--project uid:<uid>` also works with a plain `<ref>`.

A `uid:` resolution uses the Project's recorded socket; an explicit `--socket` naming another server exits 2. A virtual Window uid materializes with one shell in its Project session before navigation. If that socket has no tmux server, focus refuses without materialization and directs the caller to attach the Project first. A plain window reference must already be live.

### `projmux focus pane`

Move the current client to an already-live Pane in an exact live root session; never materializes

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=moved-current-client`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux focus pane <ref> {--project <ref> | -p <ref>} {--window <ref> | -w <ref>} [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]
projmux focus pane uid:<uid> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>] [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]
```

A plain `<ref>` is a live pane name or `%id` and requires `--project` and `--window`. `uid:<uid>` names a Registry Pane, which resolves to its `status.activation.runtimeID` inside its owning Window and Project, so both flags are optional; when given they must match that owner chain or the route exits 2. `--project` and `--window` also accept `uid:<uid>` with a plain `<ref>`.

A `uid:` resolution uses the Project's recorded socket; an explicit `--socket` naming another server exits 2. The resolved pane must still be live.

## `projmux get`

Read Projmux resources by selector

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux get project-candidates [-o json]
projmux get projects [--project <ref> | -p <ref>] [--selector key=value]... [-o <mode>]
projmux get windows [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]
projmux get panes [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]
projmux get agents [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]
projmux get pane --current -o cwd
projmux get pane [--current] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]
projmux get runtime sessions|windows|panes [--socket <name> | --socket-path <absolute>] [-o wide|json|none]
projmux get notifications [--json] [--live] [--limit <n>] [--ui table|sidebar] [--client <tty>] [--severity <severity>]... [--source <source>]...
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux get project-candidates`](#projmux-get-project-candidates) | List configured project candidate paths without writing pins or discovery memory |
| [`projmux get projects`](#projmux-get-projects) | List Project resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context |
| [`projmux get windows`](#projmux-get-windows) | List Window resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context; inside tmux defaults to the active managed root, and --all-projects lists the whole Registry |
| [`projmux get panes`](#projmux-get-panes) | List Pane resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context; inside tmux defaults to the active managed root, and --all-projects lists the whole Registry |
| [`projmux get agents`](#projmux-get-agents) | List Agent resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context; inside tmux defaults to the active managed root, and --all-projects lists the whole Registry |
| [`projmux get runtime`](#projmux-get-runtime) | List every tmux Session, Window, and Pane on one exact server with its attribution |
| [`projmux get notifications`](#projmux-get-notifications) | List pending notification rows |
| [`projmux get pane`](#projmux-get-pane) | Read one Pane resource; with no selector inside tmux, the active Pane |

Canonical spelling: `projmux get project-candidates`, `projmux get projects`, `projmux get windows`, `projmux get panes`, `projmux get agents`, `projmux get runtime sessions`, `projmux get runtime windows`, `projmux get runtime panes`, `projmux get notifications`, `projmux get pane`

### `projmux get project-candidates`

List configured project candidate paths without writing pins or discovery memory

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux get project-candidates [-o json]
```

Aliases: `project-candidate`

Output modes (`-o`): `json`

### `projmux get projects`

List Project resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux get projects [--project <ref> | -p <ref>] [--selector key=value]... [-o <mode>]
```

Aliases: `project`

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `none`, `wide`

### `projmux get windows`

List Window resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context; inside tmux defaults to the active managed root, and --all-projects lists the whole Registry

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux get windows [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]
```

Aliases: `window`

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `none`, `wide`

### `projmux get panes`

List Pane resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context; inside tmux defaults to the active managed root, and --all-projects lists the whole Registry

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux get panes [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]
```

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `none`, `wide`

### `projmux get agents`

List Agent resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context; inside tmux defaults to the active managed root, and --all-projects lists the whole Registry

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux get agents [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]
```

Aliases: `agent`

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `none`, `wide`

### `projmux get runtime`

List every tmux Session, Window, and Pane on one exact server with its attribution

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux get runtime sessions [--socket <name> | --socket-path <absolute>] [-o wide|json|none]
projmux get runtime windows [--socket <name> | --socket-path <absolute>] [-o wide|json|none]
projmux get runtime panes [--socket <name> | --socket-path <absolute>] [-o wide|json|none]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux get runtime sessions`](#projmux-get-runtime-sessions) | List every tmux session on one exact server with its attribution |
| [`projmux get runtime windows`](#projmux-get-runtime-windows) | List every tmux window on one exact server with its attribution |
| [`projmux get runtime panes`](#projmux-get-runtime-panes) | List every tmux pane on one exact server with its attribution |

Canonical spelling: `projmux get runtime sessions`, `projmux get runtime windows`, `projmux get runtime panes`

#### `projmux get runtime sessions`

List every tmux session on one exact server with its attribution

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux get runtime sessions [--socket <name> | --socket-path <absolute>] [-o wide|json|none]
```

Output modes (`-o`): `wide`, `json`, `none`

#### `projmux get runtime windows`

List every tmux window on one exact server with its attribution

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux get runtime windows [--socket <name> | --socket-path <absolute>] [-o wide|json|none]
```

Output modes (`-o`): `wide`, `json`, `none`

#### `projmux get runtime panes`

List every tmux pane on one exact server with its attribution

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux get runtime panes [--socket <name> | --socket-path <absolute>] [-o wide|json|none]
```

Output modes (`-o`): `wide`, `json`, `none`

### `projmux get notifications`

List pending notification rows

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux get notifications [--json] [--live] [--limit <n>] [--ui table|sidebar] [--client <tty>] [--severity <severity>]... [--source <source>]...
```

Aliases: `notification`

### `projmux get pane`

Read one Pane resource; with no selector inside tmux, the active Pane

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux get pane [--current] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]
```

Output modes (`-o`): `uid`, `name`, `ref`, `metadata`, `json`, `none`

Field projections (`-o`): `cwd`

## `projmux hook`

List, edit, validate, and trust lifecycle hook config

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux hook list [--global | --project | --effective]
projmux hook edit [--global | --project] [--editor] <event>
projmux hook validate
projmux hook trust [<project>]
projmux hook untrust [<project>]
```

Events:
  post-attach, post-create, pre-create, send-noti

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux hook list`](#projmux-hook-list) | List global and project lifecycle hooks |
| [`projmux hook edit`](#projmux-hook-edit) | Edit lifecycle hook config |
| [`projmux hook validate`](#projmux-hook-validate) | Validate lifecycle hook config |
| [`projmux hook trust`](#projmux-hook-trust) | Trust the current project hook config |
| [`projmux hook untrust`](#projmux-hook-untrust) | Revoke project hook config trust |

Canonical spelling: `projmux hook list`, `projmux hook edit`, `projmux hook validate`, `projmux hook trust`, `projmux hook untrust`

### `projmux hook list`

List global and project lifecycle hooks

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux hook list [--global | --project | --effective]
```

### `projmux hook edit`

Edit lifecycle hook config

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux hook edit [--global | --project] [--editor] <event>
```

### `projmux hook validate`

Validate lifecycle hook config

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux hook validate
```

### `projmux hook trust`

Trust the current project hook config

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux hook trust [<project>]
```

### `projmux hook untrust`

Revoke project hook config trust

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux hook untrust [<project>]
```

## `projmux label`

Set or remove Projmux resource metadata.labels after creation

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux label project [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--selector key=value]...
projmux label window [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
projmux label pane [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]...
projmux label agent [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux label project`](#projmux-label-project) | Set or remove Project labels; with no selector inside tmux, the active Project |
| [`projmux label window`](#projmux-label-window) | Set or remove Window labels; inside tmux a reference resolves within the active Project or ControlSession and no selector means the active Window |
| [`projmux label pane`](#projmux-label-pane) | Set or remove Pane labels; inside tmux a reference resolves within the active Project or ControlSession and no selector means the active Pane |
| [`projmux label agent`](#projmux-label-agent) | Set or remove Agent labels within the active Project or ControlSession without changing its name, topic, provider, or managed Pane |

Canonical spelling: `projmux label project`, `projmux label window`, `projmux label pane`, `projmux label agent`

### `projmux label project`

Set or remove Project labels; with no selector inside tmux, the active Project

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux label project [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--selector key=value]...
```

Aliases: `projects`

### `projmux label window`

Set or remove Window labels; inside tmux a reference resolves within the active Project or ControlSession and no selector means the active Window

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux label window [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
```

Aliases: `windows`

### `projmux label pane`

Set or remove Pane labels; inside tmux a reference resolves within the active Project or ControlSession and no selector means the active Pane

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux label pane [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]...
```

Aliases: `panes`

### `projmux label agent`

Set or remove Agent labels within the active Project or ControlSession without changing its name, topic, provider, or managed Pane

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux label agent [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...
```

Aliases: `agents`

## `projmux notification`

Manage pending notification workflow state

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux notification ack <id> | --all
projmux notification reconcile [--json]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux notification ack`](#projmux-notification-ack) | Acknowledge notification rows |
| [`projmux notification reconcile`](#projmux-notification-reconcile) | Reconcile the notification queue against live targets |

Canonical spelling: `projmux notification ack`, `projmux notification reconcile`

### `projmux notification ack`

Acknowledge notification rows

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux notification ack <id> | --all
```

### `projmux notification reconcile`

Reconcile the notification queue against live targets

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux notification reconcile [--json]
```

## `projmux open`

Open a Project runtime and move the current client to it

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux open project <ref> [-o receipt|none]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux open project`](#projmux-open-project) | Materialize an offline Project runtime when needed and move the current tmux client to it; outside tmux it refuses and points at attach |

Canonical spelling: `projmux open project`

### `projmux open project`

Materialize an offline Project runtime when needed and move the current tmux client to it; outside tmux it refuses and points at attach

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged|created`
- `address=unchanged|allocated`
- `topology=unchanged|established`
- `desired-state=unchanged|created`
- `runtime=materialized|already-live`
- `focus=moved-current-client`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux open project <ref> [-o receipt|none]
```

Output modes (`-o`): `receipt`, `none`

## `projmux instructions`

List, show, edit, set, and delete Agent instruction files

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux instructions list
projmux instructions show <name>
projmux instructions edit <name>
projmux instructions set <name> [--file <path> | -]
projmux instructions delete <name> --yes
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux instructions list`](#projmux-instructions-list) | List every stored instructions with their digest, size, and modification time |
| [`projmux instructions show`](#projmux-instructions-show) | Print one instruction's content exactly as stored |
| [`projmux instructions edit`](#projmux-instructions-edit) | Edit one instruction in $EDITOR or $VISUAL, creating it when missing |
| [`projmux instructions set`](#projmux-instructions-set) | Write one instruction from a file or stdin without an editor |
| [`projmux instructions delete`](#projmux-instructions-delete) | Delete one instruction file no profile names; Agents already started with it keep their snapshot |

Canonical spelling: `projmux instructions list`, `projmux instructions show`, `projmux instructions edit`, `projmux instructions set`, `projmux instructions delete`

### `projmux instructions list`

List every stored instructions with their digest, size, and modification time

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux instructions list
```

### `projmux instructions show`

Print one instruction's content exactly as stored

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux instructions show <name>
```

### `projmux instructions edit`

Edit one instruction in $EDITOR or $VISUAL, creating it when missing

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux instructions edit <name>
```

### `projmux instructions set`

Write one instruction from a file or stdin without an editor

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux instructions set <name> [--file <path> | -]
```

### `projmux instructions delete`

Delete one instruction file no profile names; Agents already started with it keep their snapshot

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux instructions delete <name> --yes
```

## `projmux profile`

List, show, parse, preview, set, and delete named Agent profiles

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux profile list [--project <ref> | -p <ref>]
projmux profile show <name>
projmux profile parse [--file <path | ->]
projmux profile preview <name> [--file <path | ->]
projmux profile set <name> [--file <path> | -]
projmux profile delete <name> --yes
```

Codex applies Profile sandbox and approval on native and CLI lanes. Codex CLI accepts approval=on-request or never; approval=untrusted requires the native lane.

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux profile list`](#projmux-profile-list) | List every stored profile with its source, the provider, instructions, model, effort, and roles it names, its digest, validity, and Project scope |
| [`projmux profile show`](#projmux-profile-show) | Print one profile's content exactly as stored |
| [`projmux profile parse`](#projmux-profile-parse) | Parse profile TOML from a file or stdin as typed JSON without reading storage |
| [`projmux profile preview`](#projmux-profile-preview) | Check a profile storage candidate from a file or stdin without writing files |
| [`projmux profile set`](#projmux-profile-set) | Validate one profile from a file or stdin and write it only when valid |
| [`projmux profile delete`](#projmux-profile-delete) | Delete one stored profile file |

Canonical spelling: `projmux profile list`, `projmux profile show`, `projmux profile parse`, `projmux profile preview`, `projmux profile set`, `projmux profile delete`

### `projmux profile list`

List every stored profile with its source, the provider, instructions, model, effort, and roles it names, its digest, validity, and Project scope

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux profile list [--project <ref> | -p <ref>]
```

### `projmux profile show`

Print one profile's content exactly as stored

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux profile show <name>
```

### `projmux profile parse`

Parse profile TOML from a file or stdin as typed JSON without reading storage

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux profile parse [--file <path | ->]
```

Returns project, provider, instructions, model, effort, roles and permissions as lower-camel JSON with non-null lists. Validates UTF-8, the 64 KiB byte limit and the current profile vocabulary without reading storage or the Registry. Named instructions need not exist. Omitted --file or --file - reads stdin. Invalid input exits 2 with its profile reason; I/O failures exit 1.

### `projmux profile preview`

Check a profile storage candidate from a file or stdin without writing files

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux profile preview <name> [--file <path | ->]
```

Returns name, digest, size, spec and dryRun=true as JSON. Checks the same name, size, parse, instructions, role and scope rules as profile set. Reserves nothing; profile set checks again. Omitted --file or --file - reads stdin. No files, directories, migrations, locks or Registry changes are made.

### `projmux profile set`

Validate one profile from a file or stdin and write it only when valid

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux profile set <name> [--file <path> | -]
```

### `projmux profile delete`

Delete one stored profile file

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux profile delete <name> --yes
```

## `projmux link-rules`

Show, replace, and delete one Project's label link rules

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux link-rules show <project-ref> [--allow-degraded-registry] [-o text|json]
projmux link-rules set <project-ref> [--allow-degraded-registry] [--file <path> | <path> | -] [--dry-run] [-o text|json]
projmux link-rules delete <project-ref> [--allow-degraded-registry] --yes [-o text|json]
```

Project refs are explicit names or uid:<project>; the Project must be registered. Set reads the stored JSON format (urls is a map), atomically replaces the whole file, and --dry-run previews the same validation without writing. Delete requires --yes and is idempotent. JSON lists are always arrays; unreadable files are refused rather than shown as empty rules.

Validation refusals carry invalid-link-rules, a field, and a reason (exit 2). Stored file read refusals carry link-rules-unreadable (exit 1). These commands never contact tmux or change Agents.

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux link-rules show`](#projmux-link-rules-show) | Show rules, example links, placeholders, and Project variables |
| [`projmux link-rules set`](#projmux-link-rules-set) | Validate and replace rules from stored-format JSON; omitted input reads stdin |
| [`projmux link-rules delete`](#projmux-link-rules-delete) | Delete the rule file and show the resulting empty rules |

Canonical spelling: `projmux link-rules show`, `projmux link-rules set`, `projmux link-rules delete`

### `projmux link-rules show`

Show rules, example links, placeholders, and Project variables

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux link-rules show <project-ref> [--allow-degraded-registry] [-o text|json]
```

Output modes (`-o`): `json`

### `projmux link-rules set`

Validate and replace rules from stored-format JSON; omitted input reads stdin

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux link-rules set <project-ref> [--allow-degraded-registry] [--file <path> | <path> | -] [--dry-run] [-o text|json]
```

Output modes (`-o`): `json`

### `projmux link-rules delete`

Delete the rule file and show the resulting empty rules

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux link-rules delete <project-ref> [--allow-degraded-registry] --yes [-o text|json]
```

Output modes (`-o`): `json`

## `projmux skill`

List, show, preview, write and delete Claude and Codex skills in their standard locations

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux skill list [--provider claude|codex] [--scope <scope>] [--project <ref> | -p <ref>] [-o text|json]
projmux skill show <name> --provider claude|codex --scope <scope> [--project <ref> | -p <ref>] [--path <relative path>] [-o text|json]
projmux skill preview <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] [--file <path | ->] [--expect-digest <digest>] [-o text|json]
projmux skill set <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] [--file <path | ->] [--expect-digest <digest>] [--yes] [--confirm-target <resolved path>]
projmux skill delete <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] --expect-digest <digest> --yes
```

A skill is a provider's file, not a Registry resource. list, show and preview only read; set and delete change one skill. No provider process runs. Claude: ~/.claude/skills, synced and plugin skills, managed skills, ~/.claude/commands/*.md. Codex: ~/.agents/skills, $CODEX_HOME/skills (default ~/.codex/skills) with its .system and plugin skills, /etc/codex/skills. -p adds one Project's .claude/skills, .claude/commands and .agents/skills under its root.

Scopes are user, codexHome, project, synced, plugin, system, admin and command; only user, codexHome and project are writable. Keys are <provider>/<scope>[/<project uid>]/<name>.

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux skill list`](#projmux-skill-list) | List skills with provider, scope, writability, symlink, digest, collision marks and errors |
| [`projmux skill show`](#projmux-skill-show) | Print one skill's SKILL.md, or one of its files, exactly as stored |
| [`projmux skill preview`](#projmux-skill-preview) | Check new SKILL.md content and report what set would need, without writing |
| [`projmux skill set`](#projmux-skill-set) | Create one skill, or replace the SKILL.md of one that has not changed since it was read |
| [`projmux skill delete`](#projmux-skill-delete) | Delete one skill: remove a linked folder's link, or move a real folder to the projmux trash |

Canonical spelling: `projmux skill list`, `projmux skill show`, `projmux skill preview`, `projmux skill set`, `projmux skill delete`

### `projmux skill list`

List skills with provider, scope, writability, symlink, digest, collision marks and errors

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux skill list [--provider claude|codex] [--scope <scope>] [--project <ref> | -p <ref>] [-o text|json]
```

Items with a broken header or link stay listed with error tokens. Claude names are marked shadowedBy in the order managed, user, project, with skills before commands; Codex skills listed under one name are counted as sameName.

Output modes (`-o`): `json`

### `projmux skill show`

Print one skill's SKILL.md, or one of its files, exactly as stored

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux skill show <name> --provider claude|codex --scope <scope> [--project <ref> | -p <ref>] [--path <relative path>] [-o text|json]
```

Files over 64 KiB are refused. --path must be relative to the skill folder, without .., and name UTF-8 text. Only auxiliary files are confined to the resolved skill folder: an auxiliary link that leaves it is refused, while a linked skill folder or SKILL.md is followed to its target. -o json adds the auxiliary file list and carries content as base64. A missing skill or file exits 1; other refusals exit 2 with their skill reason token.

Output modes (`-o`): `json`

### `projmux skill preview`

Check new SKILL.md content and report what set would need, without writing

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux skill preview <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] [--file <path | ->] [--expect-digest <digest>] [-o text|json]
```

Applies the checks of skill set and reports the resolved path, the escalations and the confirmations set would need. Without --expect-digest it plans a create. Omitted --file or --file - reads stdin.

Output modes (`-o`): `json`

### `projmux skill set`

Create one skill, or replace the SKILL.md of one that has not changed since it was read

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux skill set <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] [--file <path | ->] [--expect-digest <digest>] [--yes] [--confirm-target <resolved path>]
```

Without --expect-digest the skill is created and an existing one is refused (skill-exists); with it, SKILL.md must still have that digest (skill-changed). New names are lowercase letters, digits and single hyphens, at most 64 bytes (projmux limit). New Codex user skills go to ~/.agents/skills and are refused when $CODEX_HOME/skills has the name. Content is UTF-8 text of at most 64 KiB; auxiliary files are not written.

The file is replaced atomically and keeps its mode; a linked SKILL.md stays a link. A write through a link needs --confirm-target with the resolved path that preview reports. Adding or changing allowed-tools, hooks or shell, adding a command that runs when the skill loads, or a header that cannot be read needs --yes (skill-confirmation-required). Running provider sessions may pick the change up at once.

### `projmux skill delete`

Delete one skill: remove a linked folder's link, or move a real folder to the projmux trash

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux skill delete <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] --expect-digest <digest> --yes
```

--expect-digest and --yes are required. A linked skill folder loses only the link; its target is not touched. A real folder is renamed with everything in it into skill-trash under the projmux state directory. It is never copied: another file system is refused (skill-trash-unavailable). projmux does not empty or restore the trash.

## `projmux pin`

Manage pinned project directories

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux pin project list [--kind project|candidate]
projmux pin project add <dir|uid:uid>
projmux pin project remove <dir|uid:uid>
projmux pin project toggle <dir|uid:uid>
projmux pin project clear
projmux pin project migrate [--dry-run]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux pin project`](#projmux-pin-project) | Manage pinned project directories (canonical spelling) |

Canonical spelling: `projmux pin project`

### `projmux pin project`

Manage pinned project directories (canonical spelling)

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux pin project list [--kind project|candidate]
projmux pin project add <dir|uid:uid>
projmux pin project remove <dir|uid:uid>
projmux pin project toggle <dir|uid:uid>
projmux pin project clear
projmux pin project migrate [--dry-run]
```

Pins are presentation preferences in two kinds:
  project    a Registry Project uid; its root and name are projected from the Registry
  candidate  a filesystem path that no Registry Project claims

Discovery roots (workdirs) are a separate collection; manage them in `projmux settings`.

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux pin project list`](#projmux-pin-project-list) | List every pin as a typed row, optionally limited to one pin kind |
| [`projmux pin project add`](#projmux-pin-project-add) | Pin one project directory or Registry Project uid |
| [`projmux pin project remove`](#projmux-pin-project-remove) | Unpin one project directory or Registry Project uid |
| [`projmux pin project toggle`](#projmux-pin-project-toggle) | Pin or unpin one project directory or Registry Project uid |
| [`projmux pin project clear`](#projmux-pin-project-clear) | Remove every pin |
| [`projmux pin project migrate`](#projmux-pin-project-migrate) | Store the typed form of a legacy pin file, or report it with --dry-run |

#### `projmux pin project list`

List every pin as a typed row, optionally limited to one pin kind

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux pin project list [--kind project|candidate]
```

#### `projmux pin project add`

Pin one project directory or Registry Project uid

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux pin project add <dir|uid:uid>
```

#### `projmux pin project remove`

Unpin one project directory or Registry Project uid

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux pin project remove <dir|uid:uid>
```

#### `projmux pin project toggle`

Pin or unpin one project directory or Registry Project uid

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux pin project toggle <dir|uid:uid>
```

#### `projmux pin project clear`

Remove every pin

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux pin project clear
```

#### `projmux pin project migrate`

Store the typed form of a legacy pin file, or report it with --dry-run

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux pin project migrate [--dry-run]
```

## `projmux prune`

Prune stale Projects and Agents

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux prune project --missing --older-than <duration> [--yes]
projmux prune agent --older-than <duration> [--no-session-ref] [--no-pane] [--exclude <agent-ref>]... [--yes]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux prune agent`](#projmux-prune-agent) | Delete Offline or Failed Agents past a bounded age whose session ref or managed Panes are gone; live Panes and Running Agents are never selected |
| [`projmux prune project`](#projmux-prune-project) | Delete Projects whose spec.root has been missing for a bounded age |

Canonical spelling: `projmux prune agent`, `projmux prune project`

### `projmux prune agent`

Delete Offline or Failed Agents past a bounded age whose session ref or managed Panes are gone; live Panes and Running Agents are never selected

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=removed`
- `address=released`
- `topology=removed`
- `desired-state=removed`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux prune agent --older-than <duration> [--no-session-ref] [--no-pane] [--exclude <agent-ref>]... [--yes]
```

### `projmux prune project`

Delete Projects whose spec.root has been missing for a bounded age

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=removed`
- `address=released`
- `topology=removed`
- `desired-state=removed`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux prune project --missing --older-than <duration> [--yes]
```

A Project holding a Pending or Running process Agent is listed as kept and not selected. One holding an Agent asleep on a live agent resume --wait-for-peer claim is not selected, and one holding an unreadable claim is listed as kept.

## `projmux quit`

Quit the app-owned projmux tmux runtime

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=stopped`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux quit [--yes|--force]
```

## `projmux reconcile`

Preview or repair Registry and exact tmux resource drift

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux reconcile resources [--dry-run] [--materialize-project <name|uid:uid>] [--import-orphan-mirrors] [--yes] [--socket <name> | --socket-path <absolute>] [-o json]
projmux reconcile registry [--dry-run] [--source <name|absolute-path>] [--expect-source-checksum <sha256:hex>] [--expect-current-checksum <sha256:hex>] [--socket <name> | --socket-path <absolute>] [-o json]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux reconcile resources`](#projmux-reconcile-resources) | Preview or repair exact anchor-aware Registry and tmux topology on one exact socket |
| [`projmux reconcile registry`](#projmux-reconcile-registry) | Plan Registry state-loss recovery with zero writes, then restore one explicitly named verified source |

Canonical spelling: `projmux reconcile resources`, `projmux reconcile registry`

### `projmux reconcile resources`

Preview or repair exact anchor-aware Registry and tmux topology on one exact socket

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged|created`
- `address=unchanged|allocated`
- `topology=unchanged|established|reparented`
- `desired-state=unchanged|created|replaced`
- `runtime=unchanged|materialized`
- `focus=unchanged`
- `cardinality=exact-one|zero-or-more`
- `domain-effect=null`

```
projmux reconcile resources [--dry-run] [--materialize-project <name|uid:uid>] [--import-orphan-mirrors] [--yes] [--socket <name> | --socket-path <absolute>] [-o json]
```

Output modes (`-o`): `json`

### `projmux reconcile registry`

Plan Registry state-loss recovery with zero writes, then restore one explicitly named verified source

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged|created|removed|replaced`
- `address=unchanged|allocated|renamed|released`
- `topology=unchanged|established|reparented|removed|replaced`
- `desired-state=unchanged|created|removed|replaced`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux reconcile registry [--dry-run] [--source <name|absolute-path>] [--expect-source-checksum <sha256:hex>] [--expect-current-checksum <sha256:hex>] [--socket <name> | --socket-path <absolute>] [-o json]
```

Output modes (`-o`): `json`

## `projmux rebind`

Rebind a Project to a new absolute root without moving files

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux rebind project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... --root <absolute-path>
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux rebind project`](#projmux-rebind-project) | Rewrite one Project spec.root; no filesystem move, no heuristic uid merge |

Canonical spelling: `projmux rebind project`

### `projmux rebind project`

Rewrite one Project spec.root; no filesystem move, no heuristic uid merge

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=replaced`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux rebind project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... --root <absolute-path>
```

## `projmux rename`

Rename a Projmux resource metadata.name

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux rename project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... --name <name> [-o <mode>]
projmux rename window [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]
projmux rename pane [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]
projmux rename agent [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux rename project`](#projmux-rename-project) | Rename a Projmux Project resource; with no selector inside tmux, the active Project |
| [`projmux rename window`](#projmux-rename-window) | Rename a Projmux Window resource; inside tmux a reference resolves within the active Project or ControlSession, no selector means the active Window, and the tmux tab is renamed with it |
| [`projmux rename pane`](#projmux-rename-pane) | Rename a Projmux Pane resource; inside tmux a reference resolves within the active Project or ControlSession and no selector means the active Pane; does not change tmux pane_title |
| [`projmux rename agent`](#projmux-rename-agent) | Rename an Agent stable resource name within the active Project or ControlSession without changing its topic, provider, or managed Pane |

Canonical spelling: `projmux rename project`, `projmux rename window`, `projmux rename pane`, `projmux rename agent`

### `projmux rename project`

Rename a Projmux Project resource; with no selector inside tmux, the active Project

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=renamed`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux rename project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... --name <name> [-o <mode>]
```

Aliases: `projects`

Output modes (`-o`): `receipt`, `none`

### `projmux rename window`

Rename a Projmux Window resource; inside tmux a reference resolves within the active Project or ControlSession, no selector means the active Window, and the tmux tab is renamed with it

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=renamed`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux rename window [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]
```

Aliases: `windows`

Output modes (`-o`): `receipt`, `none`

### `projmux rename pane`

Rename a Projmux Pane resource; inside tmux a reference resolves within the active Project or ControlSession and no selector means the active Pane; does not change tmux pane_title

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=renamed`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux rename pane [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]
```

Aliases: `panes`

Output modes (`-o`): `receipt`, `none`

### `projmux rename agent`

Rename an Agent stable resource name within the active Project or ControlSession without changing its topic, provider, or managed Pane

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=renamed`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux rename agent [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]
```

Aliases: `agents`

Output modes (`-o`): `receipt`, `none`

## `projmux resources`

Inspect live Project, Window, and Pane CPU/RSS attribution

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux resources
```

## `projmux runtime`

Manage the live and ephemeral tmux runtime inventory

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux runtime sessions [--ui popup|sidebar]
projmux runtime diagnostics [--socket <name> | --socket-path <absolute>] [--ui popup|sidebar]
projmux runtime attach [--keep <n>] [--fallback home|ephemeral]
projmux runtime stop [<session>...]
projmux runtime tag list
projmux runtime tag clear
projmux runtime tag toggle <name>
projmux runtime prune [--keep <n>]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux runtime sessions`](#projmux-runtime-sessions) | Pick a live or ephemeral tmux session |
| [`projmux runtime diagnostics`](#projmux-runtime-diagnostics) | Inspect every tmux object on one exact server, with attribution and safe actions |
| [`projmux runtime attach`](#projmux-runtime-attach) | Attach a live or ephemeral runtime without Project identity |
| [`projmux runtime stop`](#projmux-runtime-stop) | Terminate live tmux sessions by tagged selection |
| [`projmux runtime tag`](#projmux-runtime-tag) | Manage the ephemeral tagged session selection |
| [`projmux runtime prune`](#projmux-runtime-prune) | Trim old ephemeral tmux sessions |

Canonical spelling: `projmux runtime sessions`, `projmux runtime diagnostics`, `projmux runtime attach`, `projmux runtime stop`, `projmux runtime tag`, `projmux runtime prune`

### `projmux runtime sessions`

Pick a live or ephemeral tmux session

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged|materialized|already-live|stopped`
- `focus=unchanged|moved-current-client|attached-caller`
- `cardinality=unchanged|exact-one`
- `domain-effect=null`

```
projmux runtime sessions [--ui popup|sidebar]
```

### `projmux runtime diagnostics`

Inspect every tmux object on one exact server, with attribution and safe actions

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged|materialized|already-live`
- `focus=unchanged|moved-current-client|attached-caller`
- `cardinality=unchanged|exact-one`
- `domain-effect=null`

```
projmux runtime diagnostics [--socket <name> | --socket-path <absolute>] [--ui popup|sidebar]
```

### `projmux runtime attach`

Attach a live or ephemeral runtime without Project identity

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=already-live`
- `focus=attached-caller`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux runtime attach [--keep <n>] [--fallback home|ephemeral]
```

### `projmux runtime stop`

Terminate live tmux sessions by tagged selection

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=stopped`
- `focus=unchanged`
- `cardinality=one-or-more`
- `domain-effect=null`

```
projmux runtime stop [<session>...]
```

### `projmux runtime tag`

Manage the ephemeral tagged session selection

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux runtime tag list
projmux runtime tag clear
projmux runtime tag toggle <name>
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux runtime tag list`](#projmux-runtime-tag-list) | Print the tagged session names, one per line |
| [`projmux runtime tag clear`](#projmux-runtime-tag-clear) | Clear the whole tagged session selection |
| [`projmux runtime tag toggle`](#projmux-runtime-tag-toggle) | Tag or untag one tmux session name |

#### `projmux runtime tag list`

Print the tagged session names, one per line

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux runtime tag list
```

#### `projmux runtime tag clear`

Clear the whole tagged session selection

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux runtime tag clear
```

#### `projmux runtime tag toggle`

Tag or untag one tmux session name

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux runtime tag toggle <name>
```

### `projmux runtime prune`

Trim old ephemeral tmux sessions

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=stopped`
- `focus=unchanged`
- `cardinality=zero-or-more`
- `domain-effect=null`

```
projmux runtime prune [--keep <n>]
```

## `projmux settings`

Configure projmux

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux settings
```

## `projmux setup`

Probe terminal keys or remediate them with setup terminal

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux setup [--timeout <duration>] [--non-interactive]
projmux setup terminal [terminal] [--apply] [--config <path>] [--allow-symlink]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux setup terminal`](#projmux-setup-terminal) | Show or apply terminal key remediation |

Canonical spelling: `projmux setup terminal`

### `projmux setup terminal`

Show or apply terminal key remediation

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux setup terminal [terminal] [--apply] [--config <path>] [--allow-symlink]
```

## `projmux shell`

Open the isolated projmux tmux app

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged|created|reused`
- `address=unchanged|allocated`
- `topology=unchanged|established`
- `desired-state=unchanged|created|reused`
- `runtime=materialized|already-live`
- `focus=attached-caller`
- `cardinality=exact-one|one-or-more`
- `domain-effect=null`

```
projmux shell [--session <name>] [--socket <name>] [--config <path>] [--bin <path>] [--no-install]
```

## `projmux start`

Start a Project runtime without moving any client

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux start project <ref> [-o receipt|none]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux start project`](#projmux-start-project) | Materialize an offline Project runtime detached; no client is moved and no Registry identity changes |

Canonical spelling: `projmux start project`

### `projmux start project`

Materialize an offline Project runtime detached; no client is moved and no Registry identity changes

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=materialized|already-live`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux start project <ref> [-o receipt|none]
```

Output modes (`-o`): `receipt`, `none`

## `projmux stop`

Stop a Project runtime without unregistering anything

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux stop project <ref> [-o receipt|none]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux stop project`](#projmux-stop-project) | Terminate the exact persistent tmux session of a Project; the Registry graph, root, and external assets are preserved |

Canonical spelling: `projmux stop project`

### `projmux stop project`

Terminate the exact persistent tmux session of a Project; the Registry graph, root, and external assets are preserved

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=stopped|partially-stopped|agents-stopped`
- `focus=unchanged|moved-current-client`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux stop project <ref> [-o receipt|none]
```

Stops Running headless Agents through their process hosts before terminating tmux; durable Wait confirmation shares one 10-second limit. A Project with only Running headless Agents can also be stopped. Receipts use runtime=stopped only for a live session and all selected Agents confirmed stopped, partially-stopped for confirmed stops mixed with failure or uncertainty, and agents-stopped when only Agents existed and all stopped. The Project action is stopped only when its session stopped; otherwise it is unchanged. Unconfirmed Agents remain Running and are named with project-stop-agents-still-running; the command exits nonzero after continuing the tmux stop. Retry stop project for remaining Agents. Project session Ctrl-X in the sidebar and session picker follows the same stop path.

Output modes (`-o`): `receipt`, `none`

## `projmux switch`

Pick a project and compose create project with open project

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged|created|reused|replaced`
- `address=unchanged|allocated|released`
- `topology=unchanged|established|replaced`
- `desired-state=unchanged|created|reused|replaced`
- `runtime=unchanged|materialized|already-live|stopped`
- `focus=unchanged|moved-current-client|attached-caller`
- `cardinality=unchanged|exact-one`
- `domain-effect=null`

```
projmux switch [--ui popup|sidebar] [--anchor <pane>]
projmux switch open <path>
projmux switch toggle-tag [path]
projmux switch toggle-pin [path]
projmux switch kill [path]
projmux switch preview [--ui popup|sidebar] [path]
projmux switch settings
projmux switch cycle-pane <path> <next|prev>
projmux switch cycle-window <path> <next|prev>
projmux switch sidebar-focus <path>
projmux switch sidebar-open --path <path> --anchor <pane> [--session <name>] [--mode <mode>] [--query <text>] [--client <client>]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux switch open`](#projmux-switch-open) | Open the project at a path the way the picker opens a selected row |
| [`projmux switch toggle-tag`](#projmux-switch-toggle-tag) | Toggle the picker tag on a project path; no path means the current directory |
| [`projmux switch toggle-pin`](#projmux-switch-toggle-pin) | Toggle the pin on a project path; no path means the current directory |
| [`projmux switch kill`](#projmux-switch-kill) | Stop the tmux session of a project path; no path means the current directory |
| [`projmux switch preview`](#projmux-switch-preview) | Render the picker preview of a project path; no path means the current directory |
| [`projmux switch settings`](#projmux-switch-settings) | Open the picker's pin settings menu |
| [`projmux switch cycle-pane`](#projmux-switch-cycle-pane) | Advance the picker preview pane cursor of a project path |
| [`projmux switch cycle-window`](#projmux-switch-cycle-window) | Advance the picker preview window cursor of a project path |
| [`projmux switch sidebar-focus`](#projmux-switch-sidebar-focus) | Move the client to the live session of a project path; a path with no live session does nothing |
| [`projmux switch sidebar-open`](#projmux-switch-sidebar-open) | Open a project the sidebar selected, anchored on an exact tmux Pane |

Canonical spelling: `projmux create project`, `projmux open project`

### `projmux switch open`

Open the project at a path the way the picker opens a selected row

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged|created|reused|replaced`
- `address=unchanged|allocated|released`
- `topology=unchanged|established|replaced`
- `desired-state=unchanged|created|reused|replaced`
- `runtime=unchanged|materialized|already-live`
- `focus=unchanged|moved-current-client|attached-caller`
- `cardinality=unchanged|exact-one`
- `domain-effect=null`

```
projmux switch open <path>
```

Canonical spelling: `projmux create project`, `projmux open project`

### `projmux switch toggle-tag`

Toggle the picker tag on a project path; no path means the current directory

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux switch toggle-tag [path]
```

### `projmux switch toggle-pin`

Toggle the pin on a project path; no path means the current directory

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=exact-one`
- `domain-effect=null`

```
projmux switch toggle-pin [path]
```

### `projmux switch kill`

Stop the tmux session of a project path; no path means the current directory

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged|stopped`
- `focus=unchanged|moved-current-client`
- `cardinality=unchanged|exact-one`
- `domain-effect=null`

```
projmux switch kill [path]
```

### `projmux switch preview`

Render the picker preview of a project path; no path means the current directory

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux switch preview [--ui popup|sidebar] [path]
```

### `projmux switch settings`

Open the picker's pin settings menu

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux switch settings
```

### `projmux switch cycle-pane`

Advance the picker preview pane cursor of a project path

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux switch cycle-pane <path> <next|prev>
```

### `projmux switch cycle-window`

Advance the picker preview window cursor of a project path

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux switch cycle-window <path> <next|prev>
```

### `projmux switch sidebar-focus`

Move the client to the live session of a project path; a path with no live session does nothing

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged|moved-current-client`
- `cardinality=unchanged|exact-one`
- `domain-effect=null`

```
projmux switch sidebar-focus <path>
```

### `projmux switch sidebar-open`

Open a project the sidebar selected, anchored on an exact tmux Pane

Selectorless authority: `explicit-target` — the route or caller must name the exact target.

Allowed effects:

- `identity=unchanged|created|reused|replaced`
- `address=unchanged|allocated|released`
- `topology=unchanged|established|replaced`
- `desired-state=unchanged|created|reused|replaced`
- `runtime=unchanged|materialized|already-live`
- `focus=unchanged|moved-current-client|attached-caller`
- `cardinality=unchanged|exact-one`
- `domain-effect=null`

```
projmux switch sidebar-open --path <path> --anchor <pane> [--session <name>] [--mode <mode>] [--query <text>] [--client <client>]
```

Canonical spelling: `projmux create project`, `projmux open project`

## `projmux unregister`

Unregister Projects from the Registry while preserving runtime and files

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux unregister project [<ref>...] [--project <ref> | -p <ref>] [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux unregister project`](#projmux-unregister-project) | Unregister Projects and their Registry descendants while preserving roots, Git/worktrees, and runtime |

Canonical spelling: `projmux unregister project`

### `projmux unregister project`

Unregister Projects and their Registry descendants while preserving roots, Git/worktrees, and runtime

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=removed`
- `address=released`
- `topology=removed`
- `desired-state=removed`
- `runtime=preserved`
- `focus=unchanged`
- `cardinality=one-or-more`
- `domain-effect=null`

```
projmux unregister project [<ref>...] [--project <ref> | -p <ref>] [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]
```

Aliases: `projects`

Also ends the detached processes that only kept the removed Agents asleep. Running providers are left alone.

## `projmux update`

Check installer-aware release update status

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux update status [--json]
projmux update check [--json]
projmux update apply [--dry-run] [--no-apply] [--from <absolute-binary>] [--target <absolute-path>]
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux update status`](#projmux-update-status) | Show read-only update status |
| [`projmux update check`](#projmux-update-check) | Check for a newer release and refresh the cache |
| [`projmux update apply`](#projmux-update-apply) | Apply an available update |

Canonical spelling: `projmux update status`, `projmux update check`, `projmux update apply`

### `projmux update status`

Show read-only update status

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux update status [--json]
```

### `projmux update check`

Check for a newer release and refresh the cache

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux update check [--json]
```

### `projmux update apply`

Apply an available update

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux update apply [--dry-run] [--no-apply] [--from <absolute-binary>] [--target <absolute-path>]
```

--from accepts an executable regular-file candidate at an absolute path and pins a private copy. --target selects an existing executable regular file at an absolute path; npm package updates do not support --target.

Binary candidates are probed with version -o json in an isolated HOME. Go resolves latest to an exact module version, and GitHub pins the release and verified asset digest; a changed channel is refused before any config apply or binary replacement.

Schema bump, downgrade, or unknown metadata is refused before publication. Follow the manual stop, backup, install, and resume procedure in docs/registry.md. Automatic fleet stop, backup, and resume are not implemented yet.

Channel --dry-run is a pure preview: candidate digest and schema stay unknown until download/build preparation. --from --dry-run probes the pinned copy and reports its digest and schema judgment. Both show the installation target and whether PATH resolves the same file.

npm cannot judge the candidate schema before publication and retains its existing installation behavior. Expected refusal errors may append the diagnostics journal; Registry, configuration, and other state remain unchanged.

## `projmux welcome`

Reprint the shell welcome guide

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux welcome [--popup [--force]]
```

## `projmux window`

Open recent window navigation surfaces

Selectorless authority: `refusal` — there is no safe selectorless action; refuse before output or mutation.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux window record
projmux window recent
```

Subcommands:

| Route | Summary |
| --- | --- |
| [`projmux window record`](#projmux-window-record) | Record the current window into the MRU store |
| [`projmux window recent`](#projmux-window-recent) | Open the recent-window navigation picker |

Canonical spelling: `projmux get windows`, `projmux describe window`, `projmux create window`, `projmux focus window`, `projmux rename window`

### `projmux window record`

Record the current window into the MRU store

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux window record
```

Canonical spelling: `projmux get windows`

### `projmux window recent`

Open the recent-window navigation picker

Selectorless authority: `natural-omitted` — omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged|materialized|already-live`
- `focus=unchanged|moved-current-client|attached-caller`
- `cardinality=unchanged|exact-one`
- `domain-effect=null`

```
projmux window recent
```

Canonical spelling: `projmux get windows`

## `projmux help`

Show bootstrap help

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux help
projmux --help
projmux <route> --help
```

## `projmux version`

Print the current version

Selectorless authority: `explicit-fan-out` — the route spelling is an intentional global or whole-set opt-in.

Allowed effects:

- `identity=unchanged`
- `address=unchanged`
- `topology=unchanged`
- `desired-state=unchanged`
- `runtime=unchanged`
- `focus=unchanged`
- `cardinality=unchanged`
- `domain-effect=null`

```
projmux version [-o json]
projmux --version [-o json]
```

The JSON output arguments are exactly -o json or --output json (space-separated; equals forms and other formats are not accepted). -o json emits version, commit, and schema_version without reading or writing Registry/config state. commit is unknown when the build has no VCS revision stamp. --version and -version accept the same JSON option; plain version output is unchanged.

Output modes (`-o`): `json`
