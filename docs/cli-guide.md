# CLI Task Guide

The hand-maintained half of the CLI documentation: what each command is for,
which flags change its behavior, and the contracts a route listing cannot
express.

The route inventory itself is not here. [CLI Reference](cli.md) is generated
from the command manifest the binary renders its own help from, so it is the
authority on which routes, sub-routes, output modes, and field projections
exist in a given build. This guide is the authority on everything a one-line
summary leaves out. When the two disagree about whether a route exists, the
generated page is right and this one is stale.

Run `projmux help` for the live top-level list, or `projmux <cmd> --help` /
`projmux <cmd> help` for the per-command usage string. See
[Help boundary](#help-boundary) for the exit-code and stream contract shared by
every `--help` invocation.

Exit codes:

- `0` — success.
- `1` — runtime failure.
- `2` — usage error (unknown flag, bad enum, missing required flag, a
  positional argument the route does not accept, or an unknown or missing
  subcommand) or a deterministic semantic exit (e.g. `focus` cannot resolve
  the target).
- A flag parse failure on a public route (an unknown flag, a missing flag
  value, or a malformed boolean) prints the reason line first and then the
  route's `Usage:` block, byte-identical to the one `projmux <route> --help`
  prints, on stderr; stdout stays empty and the exit code is `2`. The Go flag
  package's own `Usage of <route>:` flag listing is never printed.
- The hidden `projmux internal …` plumbing is outside this table: it follows
  its caller's contract (generated tmux config, provider hooks, supervisors),
  so a flag error there keeps its existing exit code and output.

## Help boundary

Help is handled once, at the root, from the shared command manifest rather than
by each leaf parser. Matching is on the flag **name** — the part after the
leading dashes and before any `=` — so every spelling the Go `flag` package
treats as help goes through this one boundary: `--help`, `-help`, `--h`, `-h`,
and any `=value` form of those (`--help=true`, `--help=false`, ...). `flag`
returns its help result for all of them regardless of the value, so aligning
with it keeps one notion of help; the boundary never interprets a flag value:

- Every help invocation exits `0`, writes to **stdout** only, records no
  operational error, and performs no tmux, runtime, or lifecycle-migration
  access. This includes nested routes (`projmux config edit --help`) and the
  hidden internal namespace (`projmux internal popup-wait-key --help`).
- Help resolves to the deepest documented route and shows its summary, usage
  synopsis, sub-routes, route-local output projections, and the canonical route
  spelling it will move to. The synopsis names the route's flags (for example
  `projmux setup terminal [terminal] [--apply] [--config <path>]
  [--allow-symlink]`); the per-flag prose descriptions come from the command's
  own parser and are not reproduced here.
- A help flag after the first bare `--` is payload, not help:
  `projmux create agent -- --help` forwards `--help` to the launched process
  unchanged.
- An unknown command keeps its `unknown command: <token>` error and exit `1`
  even with `--help`, and `projmux help` / bare `projmux` keep printing the
  top-level list.
- On a command that has sub-commands, a bare `help` word right after it (before
  any `--`) prints that command's help, whatever follows it: `projmux agent help`
  and `projmux agent help instructions` both print `projmux agent --help`. A
  command without sub-commands receives `help` as an ordinary argument, and a
  `help` after `--` is payload.
- Because a help invocation runs no handler, it is never recorded as a state
  change in the operations journal, at any depth — `projmux agent topic set --help`
  logs neither an error nor a state-changing success.

## Command inventory

The full route list -- every public top-level command, its sub-routes, its
usage synopsis, its shared `-o` output modes, and its route-local field
projections -- lives in the generated [CLI Reference](cli.md). That page is
rendered from the same command manifest the binary renders `projmux help`
from and is verified against it on every `make test`, so it cannot drift.
Nothing in this guide restates it.

Every executable route and root-level parser bridge in that same graph has one
**selectorless authority** class. The label describes what omission means; it
does not prevent a route from accepting an explicit selector:

- `natural-omitted` — omission resolves one predictable current resource or a
  documented contextual read/scope, such as an active-root inventory or picker;
  supplying any selector replaces that natural target or scope instead of
  blending with it. Current Pane/Window mutations still require one exact
  resource.
- `explicit-target` — the route or its generated caller must name the exact
  target; ambient tmux context cannot supply or narrow it.
- `refusal` — the node has no safe selectorless action, so omission refuses
  before output or mutation. Namespace nodes use this class when only a child
  route is executable.
- `explicit-fan-out` — the route spelling is an intentional global or
  whole-set operation. Resource mutations never enter this class merely
  because a selector happened to match several rows.

The generated reference and `projmux <route> --help` print the class projected
from the graph. Completeness tests census every graph node plus bare/help/version
root bridges and reject missing, duplicate, conflicting, or unknown rows.

## Resource selectors and the active target

Plural Registry reads (`get projects|windows|panes|agents`) default to
`NAME STATUS ACTIONS`: the route already selects the kind. Removing the previous
KIND column changes these tables from four columns to three and moves NAME,
STATUS and ACTIONS one position left, so existing positional parsers can break.
Use `-o wide` to retain KIND, context, source/observation, owner chain, session,
termination and age; `-o json` retains each resource's `kind`, full resource and
invocation context. Mixed Registry/Runtime pickers keep KIND in both profiles.
Wide stdout preserves full values at every terminal width. See [Column profiles](column-profiles.md)
for the exact per-kind matrix and migration from the previous default output.

STATUS in `get` and `describe` is observed on the tmux server the caller is
attached to (`$TMUX`). Outside tmux -- another terminal, an IDE, a script --
they observe the app server `-L projmux`, so a live Window reads `live` there
too; with no app server running, rows read `offline`.

STATUS is one of `live`, `offline`, `unknown`, or `missing-root`. `offline`
means the server was read and no runtime object mirrors the resource.
`unknown` means the server could not be read, so the resource was neither seen
running nor seen absent. An `unknown` row offers only `delete` in ACTIONS -- no
`start`, `resume`, or `open` -- because starting something that may already be
running is not safe. A Project's STATUS and ACTIONS both come from the same
observation of its session, not from the stored session projection. `-o json`
is unchanged: it carries no STATUS, and `context.observed` still reports
whether the context was observed.

The resource routes (`get`, `describe`, `create`, `rename`, `label`, `rebind`,
`delete`, `agent resume`) address stored resources through one shared selector
grammar.

The grammar in one paragraph: a value is either `uid:<uid>` or a bare
`metadata.name`. There is no bare-uid form, values are never split on commas,
and an ephemeral context value, a `spec.root` path, or a raw tmux
`%N`/`@N`/`$N` handle never resolves anything. `--project`/`-p` occurs at most once and fixes the
Project scope; `--window`/`-w` and `--pane` repeat and union in argv order;
`--selector key=value`
repeats and ANDs. A singular route also accepts the target as a positional
`<ref>`, which may appear before or after the flags. How many resolved targets
each `<verb, kind>` pair accepts is a declared matrix, not a per-route rule, and
a violation is exit `2` with a candidate listing bounded to five rows.

`-p` always means Project, never Pane; Pane has no shorthand. The three plural
reads `get windows|panes|agents` also accept `-A` as the exact alias of
`--all-projects`. That escape is mutually exclusive with either spelling of the
Project selector and is not registered on any other route. Long-only,
short-only, and mixed scope occurrences share the same value sinks, so repeated
Window order, cardinality, output, and mutation plans do not depend on spelling.
For resource-backed `create pane|agent|<provider>`, only aliases before the
first `--` are Projmux scope flags; every token after it, including `-p`, `-w`,
`--project`, and `--window`, remains opaque payload in its original order.

### Empty selector: the active tmux target

Inside tmux, an invocation that carries **no selector at all** addresses the
resource you are looking at instead of the whole registry:

```
projmux describe pane            # the active pane
projmux describe window          # the window the active pane is in
projmux describe project         # the Project that owns that window
projmux describe agent           # the Agent that owns the active pane
projmux rename pane --name build # renames the active pane
projmux rebind project --root /new/path
projmux get pane -o uid
```

The contract:

- **Omission is the only spelling.** There is no `--pane current` and no
  `--pane active`. Those are legal `metadata.name` values today — `rename pane
  --name current` succeeds — so a sentinel token would silently shadow a real
  resource.
- **"No selector at all" means exactly that.** Any positional `<ref>`, any
  `--project`/`-p`, `--window`/`-w`, `--pane`, or any `--selector` label keeps
  picking the target itself. The active *target* is never blended into a
  partially specified selector. The active *Project* is a separate rule and does
  apply to a reference -- see [Reference scope](#reference-scope-the-active-project-namespace)
  below.
- **Only the singular routes, `delete`, and `create`.** The plural reads (`get
  projects|windows|panes|agents`) stay 0..N inventories over their whole scope.
  `delete window|pane|agent` with neither a selector nor `--all` targets the
  active Window, Pane, or Agent and asks before removing it -- see
  [Delete confirmation](#delete-confirmation); `--all` still means every one in
  the registry. `create` has its own spelling of the same rule --
  see [Create scope](#create-scope) -- because a create resolves a scope to put
  something *into* rather than a target to act *on*.
- **Inside tmux is decided by `$TMUX_PANE` plus `$TMUX`**, not by whether a tmux
  server answers. A bare `display-message` from outside a client still succeeds
  and answers for the most-recently-used session; projmux never uses that.
  Outside tmux the empty-selector invocations keep their previous
  `matched N ..., want exactly one` error and exit `2`.
- **No persistent scope.** There is no `set-context` equivalent and no stored
  "current pane": the target is read from tmux focus on every invocation, so
  there is nothing to go stale and nothing to invalidate.
- **`projmux describe pane` with no selector is the preview.** Because every
  verb in this family resolves through the same seam, whatever `describe pane`
  shows is exactly what `rename pane --name X` will act on;
  `projmux get pane -o uid` (or `-o name`) gives the same answer as a scalar.

Resolution reads only two tmux options — `@projmux_pane_uid` on the active pane
and `@projmux_window_uid` on its window — and derives every ancestor from
registry `ownerRef`. The session-scoped `@projmux_project_uid` is deliberately
not consulted.

### Delete confirmation

`delete window|pane|agent` and `unregister project` ask before they remove
anything, with one exception: a `delete pane` whose selector resolves to
exactly one Pane deletes it without asking. The selector is anything the
operator typed -- a positional `<ref>`, a `--project`/`-p`,
`--window`/`-w`, or `--pane` scope, or a `--selector` label. The argv already
names the one resource that goes away, and a Pane is a leaf: it cascades to
nothing, an Agent that owned it stays as an Offline resource, and deleting a
Window's last Pane starts a replacement shell first, so the Window and its
session stay.

Everything else asks: `delete pane` with no selector (the active Pane inside
tmux), `--all`, a selector that matches several Panes, and every `delete
window`, `delete agent`, and `unregister project`. Asking means `--yes`
proceeds; without it, a terminal prompts and a declined answer exits `2`, and
a caller with no terminal is refused with exit `2` and a `needs confirmation`
message. Either way the answer is settled before anything is deleted.
`--dry-run` prints the full target and cascade plan and deletes nothing, with
or without `--yes`. To preview a single named Pane, pass `--dry-run`: without
it the Pane is already gone.

### Plural read scope: the active managed root

Inside tmux, selector-omitted `get windows|panes|agents` derives one exact
managed root from the active Window's Registry `ownerRef`:

- a Project-owned Window lists only that Project's descendants;
- a ControlSession-owned Window, including Home, lists only that
  ControlSession's descendants;
- a missing Window mirror, a foreign Window uid, or a Window without one exact
  existing Project or ControlSession owner is exit `2` with zero stdout. It
  never falls through to the whole Registry.

The default narrows the Window universe and does not pick a target. Name and
label selectors keep their existing meaning inside that root. An applicable
explicit `uid:` occurrence is opaque Registry-global authority: like explicit
`--project`/`-p` and `--all-projects`/`-A`, it bypasses active-target observation
entirely, including from a foreign tmux Pane. The two whole-set spellings retain
their existing meaning and include ControlSession descendants. Outside tmux, an
omitted root keeps the historical whole-Registry inventory without probing a
default server.

For the four Registry-backed plural reads, `get
projects|windows|panes|agents -o json` adds a top-level `context` object to
every resource item. Its `value`, `source`, and `observed` keys are always
present, including as empty strings and `false` when no context is available.
The values come from the same invocation snapshot used to resolve and render
the item: only an exact UID-bound live Window name or Pane title sets
`observed: true`; Project and Agent context, Registry fallbacks, and unmatched
runtime objects remain unobserved. This is a read projection, not stored
resource state or selector authority. It does not change `-o metadata`, the
Registry schema, singular `describe ... -o json`, or `get pane -o
json`; an empty plural result remains one List document with `"items": []`.

### Reference scope: the active Project namespace

A descendant `metadata.name` is unique across its Project or ControlSession root
for the same kind, never across the whole registry. Direct ownership remains
Window-owned for Agents and Window/Agent-owned for Panes. Inside a managed root,
a bare descendant name is therefore resolved in the root that owns the active
Window, which is the same universe the plural reads use in that context:

```
projmux describe window zsh    # the Window named zsh in *this* Project
projmux describe pane log      # the Pane named log in this Project
projmux describe agent codex   # the Agent named codex in this Project
projmux rename window zsh --name review
projmux rename pane log --name build
```

The Project-only read matrix is `describe window|pane|agent`. Generic
`rename window|pane|agent` uses the same narrowing rule but accepts either the
active Project or ControlSession as the exact owner root. `describe project`
and `rename project` are not in either matrix — a Project has no enclosing
root — and `delete`, `rebind`, and `agent resume` keep their selector meaning.

The contract:

- **It narrows the search, it does not pick the target.** The Project fixes the
  universe and nothing else. The active Window and the active Pane are not used
  to break a tie, so two same-named resources inside the one Project stay the
  ordinary bounded `matched N ..., want exactly one` ambiguity. Resolving that
  is what `--window`/`--pane` and a `uid:` reference are for.
- **Explicit `--project`/`-p` wins, with zero observations.** Naming a Project
  never costs a tmux round trip and never depends on the pane you are sitting
  in.
- **A `uid:` reference is scoped too.** A uid that belongs to another Project is
  a no-match, not a cross-Project hit. Pass `--project` to address it.
- **Outside tmux nothing changes.** The whole registry is searched and the
  previous `matched N ..., want exactly one` ambiguity is unchanged. No default
  tmux server is probed.
- **Inside tmux a broken owner chain refuses.** A pane carrying no
  `@projmux_window_uid`, a mirrored Window uid the registry does not hold, or a
  Window with no exact existing Project or ControlSession owner is exit `2`
  with zero bytes on stdout and zero mutations for generic rename. It is never
  a silent fallback to the whole registry.

### Create scope

`create window|pane|agent|<provider>` is resource-backed on every spelling.
There is no mode flag and no second parser: the same argv means the same thing
whether or not `--project` is present, and `-w`, `--create-window`, `--pane`,
`--selector`, `--placement`, `--cwd-from`, `--name`, `--label`, `-o`, and the
`--` payload all reach the same parser either way. `--cwd` and `--add-dir` are
provider create flags: they are defined on `create agent` and the three provider
shortcuts, not on `create window` or `create pane`.

`--cwd-from project|pane` selects where the new split starts. `project` (the
default) starts it in the owner Project root. `pane` starts it in the active
Pane's live directory while that directory is inside the owner Project root, and
otherwise starts it in the root and says so in one stderr line; it never
refuses. The flag cannot be combined with `--cwd`, which names an Agent working
directory outright.

On the CLI the flag is the only input: `create pane`, `create agent`, and the
provider shortcuts never read `[ai] split_cwd_from`, so with no `--cwd-from`
they always start in the owner Project root, whatever the global or project
config says. A CLI result is determined by its arguments, and scripts must not
change behavior because someone changed a Settings value. That config (and the
`AI > New splits start in` Settings row that writes it) only decides splits
started from the UI -- keybinding splits, the launcher, the resume picker's new
row, and the Pane menu -- in the order flag > project config > global config >
default. See [configuration.md](configuration.md).

The scope resolves in two branches:

- **Explicit `--project`/`-p` wins**, inside tmux and outside it. The active
  tmux target is not consulted at all.
- **With no explicit scope occurrence, the Project comes from the active managed runtime**:
  the `@projmux_window_uid` mirrored on the pane you are in, and that Window's
  registry `ownerRef`. This is the same seam the empty-selector reads use.

The Window and the anchor Pane follow the *whole* scope rather than the Project
flag alone:

```
projmux create codex                       # active Project, active Window, split from the active Pane
projmux create codex -p alpha -w hi --create-window  # exact Project, new Window "hi"
projmux create codex -p beta -w main        # everything explicit
projmux create pane -p alpha                # exactly alpha's primary Window
projmux create pane -p alpha --all-windows  # every Window of alpha; a deliberate fan-out
```

One explicit scope occurrence (`--project`, `--window`, `--pane`, `--selector`,
`--all-windows`, or `--primary-window`) makes the whole scope explicit, so
naming a Window never picks up an anchor from somewhere you did not address.
With a scope but no `--pane`, the
split anchor is the target Window's role-agnostic `spec.anchorPaneRef`. A
shell-required offline operation may plan a lazy direct
`spec.defaultShellPaneRef` without replacing an Agent anchor. A missing or stale
anchor is exit `2` rather than a silent alternate-Pane repair.

#### Target cardinality

`create pane|agent|<provider>` targets a *set* of Windows, and the argv says
which set:

| spelling | target set |
| --- | --- |
| whole scope omitted, inside a managed Pane | the active Window, anchored on the active Pane |
| `--project P` alone | exactly `P`'s `spec.primaryWindowRef` Window |
| `--project P --primary-window` | the same Window, spelled out |
| `--project P --all-windows` | **every Window of P**; the opt-in fan-out |
| `--project P --window W...` | the named Windows, deduplicated in argv order |
| `--project P --selector k=v...` | the Windows whose labels match; zero matches refuses |
| `--project P --pane X...` | the owning Window of each named Pane |
| `--create-window --window <name>` | the ensured Window |

`--project P` with no Window selector means exactly one Window: the Project's
`spec.primaryWindowRef`. An earlier release spelled the same thing as "every
Window of P" and spent a release printing a deprecation notice naming this
default and both flags; the notice is gone now that the default is what it
named. The whole-Project fan-out is not gone with it -- it is `--all-windows`,
which resolves the identical set that spelling used to resolve.

Omitting the scope entirely is a different thing and did not change. Inside a
managed Pane, `projmux create pane` with no `--project` at all still splits the
Window you are looking at, anchored on the Pane you are in.

`--all-windows` and `--primary-window` each fix the target set outright, so
neither can be combined with `--window`, `--pane`, `--selector`,
`--create-window`, or with the other one. Every such pair is exit `2` before any
Registry write, tmux object, or provider launch. An empty `--all-windows` set
refuses the same way, and so does a missing, dangling, or cross-Project
`spec.primaryWindowRef` -- for `--primary-window` and for the bare `--project`
default alike, since they share one preflight. The refusal names the spelling
you actually typed.

The `-o receipt` projection reports the target planner's decision in
`selectedWindowUIDs`, so `create pane`, `create agent`, and the three provider
shortcuts report the identical selected set for identical argv.

An exact existing Window or Pane can reveal its owner Project through Registry
`ownerRef`. A Window named with `--create-window` does not exist yet and cannot;
without `--project` that spelling refuses and names `--project <ref>` as the
remedy, even when the invocation happens inside a managed Pane.

Refusals are exit `2` with zero Registry writes and zero tmux mutations, and
they name `--project` as the fix:

- outside tmux with no `--project` — no default server is probed;
- inside Home, a control session, an unattributed pane, or a foreign pane —
  none of those carry a managed identity, and projmux never invents a Project
  from `$HOME`, a session name, or a cwd;
- a mirrored uid the Registry does not hold, or a Window whose owning Project is
  gone — a `recoverable` runtime is reported, never adopted.

Every create is **detached**: no create moves the client. Use `focus pane` or
`-o pane-id` when you want to end up in the new pane. One exception: the human
intent route `internal tmux window-create` (the `window.create` key and the
Window menu New At End) moves the pressing client to the new Window after its
create commits and then opens that Window's first Pane with the saved launch
default; public `create` stays detached and never reads that saved default. A natural create validates
the inherited exact route and Pane containment. An explicit resource scope
binds the selected app resource route without letting unrelated inherited
`TMUX`/`TMUX_PANE` choose or change the resource target; exact Project plus
`--create-window` therefore uses the validated app logical `-L` route on its
first attempt, with no `env -u` workaround. `agent resume` binds the same way,
and for the same reason: the Agent it rebinds is one exact reference and the
Pane it splits is that Agent's Window's stored `spec.anchorPaneRef`, so no
anchor Pane has to be typed or inherited to name a target that is already
named. Unsetting `TMUX` is not a substitute for either — it selects the
detached branch, which asks for an explicit `--anchor %N` instead of asking for
less. Runtime safety remains independent
and may refuse before mutation. An inherited app-owned `TMUX` socket/PID stays
route evidence: projmux validates its exact `-S` path, ownership/logical
markers, logical `-L` alias, and PID while ignoring unrelated `TMUX_PANE`
containment. Outside tmux it validates the default app `-L` route. Marker,
physical-socket, server-PID, generation, and owner reobservation remain
mandatory. Commands that explicitly select an existing live `--socket-path`
keep that exact `-S` route unchanged.

#### Splits started from a popup

The split UI's own pickers (`M-7`, `M-4`/`C-r`, the pane context menu, and the
default split key when the saved mode is `selective` or `resume`) run inside a
`display-popup`. tmux exports `$TMUX` to a popup job and deliberately exports no
`$TMUX_PANE`, because a popup is not a pane — so the picker has no inherited
target of its own while still knowing, from the keypress that opened it, which
pane the operator was in. That pane travels on the create intent as an explicit
anchor and resolves Project, Window and split anchor through the same identity
mirror a pane-hosted invocation reads.

The anchor is something the split UI hands to `create`, never something `create`
reads from the environment. `$TMUX_SPLIT_TARGET_PANE` is not a scope override:
typing `projmux create pane --placement right` inside a popup is still an
invocation with no target and still refuses with the `--project` usage error
above, and no read, rename, or delete verb consults it.

#### Managed pane context menu

The generated `MouseDown3Pane` menu treats its Horizontal Split, Vertical
Split, and Kill entries as Projmux resource actions. Both splits pass the exact
clicked pane through the popup-origin anchor above and reach the same canonical
`create pane` materializer as the CLI, so the new pane receives a Registry uid.
Kill on a pane with `@projmux_pane_uid` resolves that anchor's mirrored uid and
reaches canonical `delete pane`, including its printed delete result; a pane
without the mirror runs tmux's own `kill-pane` instead of being refused. The
menu never falls back to a raw tmux mutation when either route refuses. The
reason is displayed on the exact client that opened the menu instead of being
lost as a `run-shell` exit code. The app config's `prefix >` and
`M-MouseDown3Pane` Pane menus follow the same rules, and its `prefix <`,
`MouseDown3Status`, and `M-MouseDown3Status` Window menus route Kill on a
mirrored Window to canonical `delete window`; see
[Managed menus](keybindings.md#managed-menus).

tmux Respawn has no equivalent in the current resource model: it preserves the
same pane handle, layout, Registry uid, and original command, while canonical
delete plus create removes that identity and creates another one (and may end
the Window or Project session when it deletes the last pane). The generated
menu therefore omits Respawn entirely and does not expose a refusal handler or
invent a replace operation. User-authored tmux bindings remain outside this
managed-menu contract.

#### Managed close keys

The generated app config routes tmux's `prefix x` and `prefix &` through the
same resource routes whenever the target carries a Registry identity mirror.
`prefix x` on a Pane with `@projmux_pane_uid` confirms on the exact client, then
runs the Pane menu Kill route above: canonical `delete pane` with an
`intentional` termination receipt. The Agent that owned the Pane stays in the
Registry as Offline with a `deleted` exit, which Continue never replays.
`prefix &` on a Window with
`@projmux_window_uid` confirms, then runs `internal tmux window-delete`, which is
canonical `delete window` on that exact Window; a Project's last Window leaves a
zero-Window Project. A refusal is shown on that client and never falls back to
a raw kill. A target without the mirror keeps tmux's stock `confirm-before`
prompt and kill, with no Registry write. See
[Managed close keys](keybindings.md#managed-close-keys) for changing or
disabling the keys.

### Rename and rebind live convergence

`rename project|window|pane` commits the selected Registry `metadata.name` and
then updates only its exact UID-bound live transport fields:

- Project: `@projmux_project_name` (never the tmux session name)
- Window: `@projmux_window_name` and the tmux tab `window_name` (never
  `displayName`)
- Pane: `@projmux_pane_label` (never raw `pane_title`)

The Window tab converges only when the invocation has a proven runtime route,
which is what running inside the projmux tmux runtime gives it. Outside one the
rename is Registry-only: it exits zero and prints one line on stderr saying the
tab still shows the old name until a rename runs inside that runtime. There is
no flag for either behavior; the next time that Window is materialized from the
Registry, the tab carries the committed name.

`rename agent` changes only the Agent's stable root-scoped `metadata.name`.
It does not change the Agent topic, provider, lifecycle state, or managed Pane
name/title. `create agent` derives the managed Pane's name from the Agent's
once, at create; nothing keeps the two in sync afterwards, so `rename pane`
stays free to move the Pane name anywhere and `rename agent` still touches
exactly one resource. `rebind project` preserves uid and session name, moves no files,
and updates only `spec.root` plus the exact session's
`@projmux_project_path` anchor.

The Registry commit is authoritative. Inside tmux, immediate convergence uses
only the inherited absolute socket path (`tmux -S`) and stable `$N`/`@N`/`%N`
handles. Outside tmux the command probes no default server and remains
Registry-only. If the exact UID is not present on that transport, or its
inventory cannot establish that it is live, the command succeeds with offline
drift that a later explicit-socket `projmux reconcile resources` can converge.
If an exact live target is found but its option write fails, or more than one
live object claims the UID, the command exits nonzero, states that Registry data
already committed, and names the same public reconcile route as the retry. A
valid unique Project UID wins over the old path after rebind; unknown and
duplicate UID claims remain fail-closed.

### Labels after creation

`projmux label project|window|pane|agent` writes `metadata.labels` on exactly
one resolved resource. It is the post-creation half of `create --label`, which
keeps its exact behavior: the same field, written by two routes at two moments.
A label change has no live projection at all -- no tmux option, no tab, no pane
title -- so the Registry commit is the whole operation and there is nothing to
converge afterwards.

The operand grammar is Kubernetes': `key=value` sets a label, `key=` sets it to
the empty string, and `key-` removes it. Set and remove operands may be mixed in
one invocation, and a key named twice is refused rather than resolved by argv
order.

Two properties follow from that grammar and are worth stating outright:

- **Shape decides what a positional token is, never the Registry.** A token
  carrying `=` is always a label operand, and it can never be a resource name
  anyway, because `=` is not a legal name rune. A token ending in `-` is always
  a removal. A resource whose `metadata.name` happens to end in `-` is therefore
  addressed by `uid:<uid>` or by its scope flag rather than positionally.
- **There is no `--overwrite` guard and no value policy.** Setting a key that
  already holds a value overwrites it, and removing a key that is absent
  succeeds and changes nothing; both report the resulting label set. A label
  value has no length or character-set rule here, unlike in Kubernetes. The
  syntax is borrowed; the value constraints deliberately are not, because
  `create --label` has never had them and one field must not have two contracts
  depending on which route wrote it.

Because nothing constrains the characters of a key or value, the human-readable
lines that print a metadata map quote the ones that would break them. The
`label` result line and the `Labels:` and `Annotations:` rows of `describe`
spell each pair as `key=value` on one line, and a key or value renders in Go
`strconv.Quote` form when it holds a character `strconv.IsPrint` rejects (a
newline, tab, CR, ESC, or other control or format character; the ASCII space
is printable), is not valid UTF-8, or starts with `"`. So a value written as
`$'line1\nline2'` prints as `k="line1\nline2"`, and a key written as
`$'bad\nkey'` prints as `"bad\nkey"=v`. Every other key and value, including
printable non-ASCII text, prints exactly as stored. Quoting is display only:
the stored value, `--selector`, and `-o json` keep the original bytes.

What belongs in a label is decided by one question: is this a value you will
ever filter on? `--selector key=value` reads labels and only labels, so
classification that selects (`role=epic-owner`, `phase=task-0`) belongs there.
A value that is unique per resource -- a link, an artifact path -- fills the
selector space with keys nothing will ever match and belongs in an annotation
instead.

### Agent topic, interaction, activation, and workspace

`projmux agent capabilities --provider <codex|claude|antigravity>` prints the
static action matrix without opening the Registry or consulting tmux, provider
transport, or an app-server process. Passing an Agent reference (or omitting it
inside an Agent-owned Pane) adds current Registry-backed eligibility and the
exact Pane activation generation; Codex rows also expose the stored connection
and binding epochs. The runtime object reports `evidence=registry`,
`registryReady`, and `liveVerified=false`; capability reads do not claim a
live check that mutating routes must perform for themselves. Static `mode`,
current Registry-backed `available`, and
`completionPrecision` are separate fields. Use `-o json` for the stable machine
projection.

For Antigravity, `stop`, `mark-offline`, `relaunch`, the question actions and all four turn actions are process-only.
A new turn needs an idle ACP session on the current generation. `question.list`
stays available on a stopped Agent, whose saved history it reads. `message.send`
and `message.status` are process-only too. `usage` reads the
account's weekly limit; the tokens of a process session are in
its live events. `question.enable`
and `question.disable` are unsupported because they change nothing there. The
matrix has no decline row: `canDecline` on a listed question says whether that
question takes `agent question decline`.
Use `agent turn steer <agent-ref> -- <text>` during a running turn or
`agent turn deliver <agent-ref> -- <text>` to start if idle and steer otherwise.
A steer receipt (`acceptance=host delivery=unconfirmed`) confirms only a
write to the ACP session. The provider can finish while the input is in
flight. Do not resend automatically.

On an image-capable Antigravity process session, add one `--image <path>`
per file after the Agent reference, before the text delimiter:

```sh
projmux agent turn start uid:… --image before.png --image after.png -- "Compare these screens"
```

The same syntax works for `steer` and `deliver`. The CLI reads regular files
relative to its working directory or by absolute path. It sends the required
text first, then file bytes in argument order, not file paths. Use PNG, JPEG,
GIF or WebP (64 files at most, 20 MiB each, 30 MiB total). A missing or
unsupported file refuses the entire request. There is no text-only fallback.

Use `projmux agent turn interrupt <agent-ref>` to request cancellation of the
current process turn without stopping the Agent. Success means the host wrote
the request, not that cancellation won the race with completion. Wait for the
turn to finish before sending another input.
`mark-offline` checks that both owner and child are absent at execution,
not during the capability read.

`projmux agent models [--provider claude] [-o json]` lists, in order, the
Claude model names projmux suggests for `create --model` and a Profile `model`:
one name per line, or `{"provider","models","acceptsUnlisted":true}` with
`-o json`. It reads a fixed list without opening the Registry, tmux, a provider
process, or the network. The list is a suggestion, not an allowlist: any other
well-formed model name is still accepted. `--provider codex` (or any other
provider projmux does not apply a model to) is a usage error rather than an
empty list.

The closed static modes are `generic-registry`, `provider-resume`,
`native-exact-control`, `provider-hook`, `read-only-adapter`, and
`unsupported`. `message.send`, `message.status`, and `wait.idle` are provider-neutral commands whose availability is decided from
the exact Agent's provider and current activation capability. There is no
provider-specific `agent codex`, `agent claude`, or `agent antigravity`
namespace.

```sh
projmux agent message send [--message-ref <ref>] [--ttl 10m] uid:<target-agent> -- "coordination text"
projmux agent message status <message-ref> [-o json]
projmux agent wait uid:<agent> [--timeout 30s] [-o json]
```

Message send requires an exact current managed source and target and never
creates an Agent. The envelope is untrusted coordination data, not a user turn,
tool request, approval, interrupt, or model-history write. A Claude target must
have a current exact registration. Claude delivery ends at one full-frame
auth+user-frame provider handoff plus helper receipt, not model processing. A
correlated model reply is a separate envelope with the original
`conversationRef` and `replyTo`. Codex delivery ends when the exact target Agent
self-claims that envelope. Message lifecycle updates neither Agent interaction
state nor tmux badges.

`--source` names the source Agent; it does not prove the caller is that Agent.
A Codex Agent's shell commands run under the shared Codex app server, outside
the Agent's Pane, so they have no current Agent and must pass `--source
uid:<agent>`; see [Codex app-server health](configuration.md#codex-app-server-health).
When the source is a Claude Agent with a registered Claude process and the
sending process does not descend from that process, the send still proceeds
exactly as before (same receipt, delivery, and exit status), but it prints one
`agent message send: warning:` line on stderr naming the source Agent UID, its
registered Claude session, the caller pid, and `CLAUDE_CODE_SESSION_ID` when
set, and records one `agent.message.foreign-source` event readable with
`projmux diagnostics log --component agent`. It usually means another Claude
session, such as a `claude --resume` in another terminal or a background
session left by `/exit` "Move to background", is sending as that Agent: end
that session, or send from the registered one. Nothing is judged when the
process lineage cannot be read, and a Claude `--reply-to` is already refused
for such a caller.

Claude messaging is opt-in through `projmux agent integrate claude`. The
integration installs no receiver waiter or `asyncRewake`; ingress is immediate
through the exact registered provider socket. Capability JSON keeps Claude
source send/status availability tied to its registration lease and reports
target ingress eligibility separately under
`runtimeEligibility.coordination`. If an existing pre-install session has no
lease, preview and enable integration, let that process exit normally, then run
`projmux agent resume uid:<same-agent-uid>`; the UID is preserved and no Agent
is recreated. Delivery remains zero until registration is ready. Use `projmux agent integrate claude --remove` to remove only managed
hooks.

`agent turn start`, `agent turn steer`, `agent turn interrupt`, and
`agent approval review` use the live Codex app-server connection only when the
selected Agent, its owned Pane, activation generation, thread, current turn,
and connection epoch still match exactly. `start` sends only the exact thread
id and one text input. Immediately before that write it reads one bounded,
content-free lifecycle snapshot: fresh active/in-progress returns
`turn-in-progress`, fresh idle/terminal repairs stale cached state and starts
once, and so does a fresh system-error thread (left by a provider error) whose
latest turn is not in progress. An unavailable or inconsistent snapshot returns
`turn-state-unavailable` with no turn mutation; its line says the read failed,
returned a different thread, or names the observed thread and turn state
(for example `thread=system-error turn=in-progress`). Broker read admission refusals
remain visible as `lifecycle-retry` or `lifecycle-busy`. `steer` also reads that
content-free snapshot before any write and submits exactly once only when it
still proves the same exact active turn. Fresh idle, terminal, or different-turn
state returns `no-active-turn`; an unavailable or inconsistent read, including
a fence mismatch after the read, returns `turn-state-unavailable`. Both are
nonzero exits with zero `turn/steer` writes. A successful steer prints the exact
machine-readable receipt `acceptance=provider delivery=unconfirmed`. Exit zero
means the provider accepted the body-free `turn/steer` request; it does not
confirm TUI display, model consumption, or goal continuation. `interrupt`
supplies the cached exact turn id without adopting the steer preflight in this
phase. These commands never install sticky model, effort, cwd, sandbox,
permission, or collaboration overrides.

Codex coordination delivery chooses start or steer inside one native control
operation from one lifecycle snapshot. If that read returns `lifecycle-retry`,
it waits through the fixed retry window and reads once more before any write;
no provider write is ever retried.
An older observer that refuses this operation with `invalid-operation` gets one legacy start attempt, followed by steer only for `turn-in-progress`.

Approval review shows only the safe one-shot intersection supplied by the
exact pending request. Command, file, and network requests are limited to
`accept`, `decline`, and `cancel`; permission grants echo the received supported
profile with `scope=turn` and `strictAutoReview=null`. Session grants, policy or
network amendments, unstable root grants, legacy approval mutations, and
automatic approval are unavailable. The request envelope and raw JSON-RPC id
remain only in connection memory; reconnect, resolution, ambiguity, or any
identity mismatch produces no provider write. Approval queue rows advertise
`Review pending approval` only while that responder exists, otherwise they
advertise the exact-Agent `Open Codex` focus fallback; resolution removes the
row. Neither route stores prompt, command, path, permission, or request content.

`agent approval list` and `agent approval answer` read and settle the same
pending Codex approvals without a picker, over the same exact binding:

```sh
projmux agent approval list <agent-ref> [-o json]
projmux agent approval answer <agent-ref> <request-id> --allow|--deny [--via popup|cli|<client>]
```

`list` works whatever `agent-approval-answering` says and prints it. Each
request shows its normalized id, `waiting`, the approval kind as `toolName`
(`command`, `file-change`, `permissions`), its full details as `toolInput`,
which of `allow` and `deny` `answer` can send (`answers`), and what `--deny`
would send (`denyDecision`; in text `deny(decline: the turn continues)` or
`deny(cancel: the turn stops)`). A request whose id is ambiguous across raw
JSON-RPC ids, or that offers neither, is marked for `agent approval review`.
`answer` needs `projmux config agent-approvals --answering projmux` (otherwise
`permission-answering-off`, with no broker call). It sends exactly one
decision: `accept` for `--allow`, never a widened grant or exec-policy
amendment; for `--deny`, `decline` when the request offers it, so the turn
continues, and otherwise `cancel`, which also interrupts the turn. Real Codex
command approvals may offer `accept` and `cancel` without `decline`, so a deny
there stops the turn. Nothing runs either way. A request offering no fitting
decision (a permission grant for both flags, or `--allow` on a file change with
a root grant) is refused as `permission-decision-unavailable`, and an unknown
or ambiguous id as `permission-not-pending`. The result line names the
decision sent, for example `7 denied for agent/codex (decision cancel; the turn
stops)`. `review` keeps the picker, the grant decision, and `Open Codex`. The Codex TUI, `review`, and `answer`
all stay usable, and the first answer wins: a later one is refused by the
provider or finds the request gone. Before sending, `answer` appends an
`allowed` or `denied` line to the agent approval audit log (see
[hooks.md](hooks.md#answering-claude-permission-requests-in-projmux)); if that
line cannot be written nothing is sent.

For a **process Antigravity** Agent, use the same `agent approval list`
and `agent approval answer` commands, not `review`. The owner saves ACP
requests for the configured approval window regardless of Claude's answering
setting. Inspect the complete tool call in `toolInput.toolCall` and use only
the listed one-time answers. `--allow` selects `allow_once`; `--deny` selects
`reject_once`. Neither flag grants permanent access. If the choice is absent,
`permission-decision-unavailable` leaves the request waiting. The first saved
answer wins. A successful answer means recorded, not that the tool ran.
An expired or closed request cannot be answered. Interrupting the turn also
cancels pending requests. Antigravity in tmux does not support these commands.

Its questions use `agent question list`, `answer` and `decline`; see
[hooks.md](hooks.md). An answer or decline is sent once and never repeated.

`agent topic get|set|clear` and `agent status get|set` resolve exactly one
Agent, either from an explicit Agent reference or from the Agent-owned active
managed Pane. Topic is a non-identifying Registry annotation. Interaction is a
separate semantic field with the closed values `unknown`, `idle`,
`in_progress`, `approval_required`, `input_required`, and
`response_complete`; it never changes the Agent lifecycle
`Pending`/`Running`/`Offline`/`Failed`. Offline, Failed, unbound, and stale
observations read as current `unknown`, so a completed badge cannot survive as
current state after its Pane is gone.

`agent status set` always records the closed `manual` source; there is no public
free-form source flag. Compatibility `ai status` and provider hooks forward to
the same Agent authority with the closed `compatibility-ai` and `provider-hook`
sources. Registries written before this field existed may still be read with an
empty source, but new mutations cannot persist arbitrary prompt, credential, or
operator text as provenance.

For a Running Agent, the exact pane's topic and
`@projmux_ai_state`/`@projmux_ai_badge_kind`/`@projmux_attention_state` are live
projections of Registry authority. A failed exact write exits nonzero after the
Registry commit and names `projmux reconcile resources` as the retry. An
Offline topic stays stored and is projected when `agent resume` creates the new
managed Pane. Window badges remain derived presentation: Agent semantic badges
and shell Pane manual attention share the existing priority reducer, while
`dot`/`emoji`/`off`, glyphs, colors, and the Window aggregate are never stored
in resource metadata.

A clean managed process exit is topology authority only through the exact
generated `pane-exited` hook. The supervisor must have durably journaled a
same-generation `normal` receipt, the hook must name the exact `%N` Pane and
the owner Window must carry its exact last-positive `$N/@N` binding on the same
socket, and fresh preflight plus locked observations must still resolve the
same Registry owner chain. This includes Windows re-materialized by Project
start/Continue topology replay: the replay records each Window it materializes
with its live `$N/@N` in the same commit. A non-last Pane is removed while its directly owning
Agent is retained Offline with its conversation identity. For a last Pane, that evidence is retained until a
matching `window-unlinked` hook removes the Window; a final Project Window also
removes its Window descendants while retaining the exact Project uid, root,
reservation, pins, and external assets as a valid zero-Window
Project. Managed runtime Stop is different: it stops only the exact runtime and
keeps the complete desired Project/Window/Pane graph closed for a same-UID
Continue. Shell and Claude/Codex clean exit have the same result; `/exit`, pane
content, prompt, history, and transcript are never parsed. `abnormal`,
`killed`, `unknown`, stale/resumed bindings, empty or unavailable inventory,
permission failure, and foreign-host/window observations keep their diagnostic
rows and produce no automatic delete plan.
Every teardown decision on this hook path appends one
`topology.teardown.decision` journal record (`projmux diagnostics log
--component topology`) with its `delete-window`/`delete-pane-agent`/`retain`/
`refuse` decision, `topology.teardown.<reason>` code, Window/Pane UID, and
termination classification. An unpaired `window-unlinked` records `retain`
with `topology.teardown.awaiting-pane-exit` when it first waits and again when
its bounded pair wait is exhausted; `kill-window` closes surface this way,
because tmux fires no `pane-exited` for them.

For `pane-exited`, tmux supplies `%N` as `#{hook_pane}`. Its current-context
session/window formats may already name a surviving client Window, so the owner
pair comes from the Window's last live Registry observation. The separate
`window-unlinked` hook supplies exact `#{hook_session}` and `#{hook_window}`;
only a matching causal pair authorizes last-Pane Window deletion.

An offline historical Window with no stored causal last-Pane receipt is not
absence-only migration authority and is never auto-deleted. Recover it with the
canonical exact route, `projmux delete window uid:<window-uid> --socket <name>
--yes` (or the corresponding `--socket-path`/inherited absolute `$TMUX` route).
Deleting a Project's last exact Window retains the Project with zero Windows;
within the runtime/startup lifecycle table, explicit `delete project --yes` is
the unregister operation. Runtime absence, managed Stop, ordinary Window close,
and Fresh never invoke the separately scoped filesystem-missing `prune project`
administrative policy.

Resource-backed Agent create accepts provider-neutral `--cwd <absolute>` and
repeatable `--add-dir <absolute>`. Explicit paths must exist, resolve without a
symlink escape, and remain inside a registered Project tree; only Codex and
Claude accept additional writable roots. These flags change the Agent's
effective launch workspace, not the Window's owning Project. The Agent stores
the effective cwd and exact caller-provided additional roots, while its managed
Pane stores the effective cwd. Provider argv translation (`-C`/`--add-dir`) is
an implementation detail rather than roadmap prompt knowledge.

The default owner Project root is subject to the same existing-directory and
canonical-path validation before create performs any Registry or tmux mutation.
Resume revalidates the persisted workspace against the current registered-root
and provider rules before creating a Pane. A pre-workspace Agent projects its
owner Project root from `get`/`describe`, and a successful resume persists that
normalized effective workspace without changing Window Project ownership.

When `create agent -- <initial-prompt>` is used, normal resource creation and
provider activation are distinct. Projmux first waits up to thirty-five seconds
for an exact provider `SessionStart`; that readiness evidence leaves activation
`pending` and opens an independent twelve-second initial-task acknowledgement
window. A `UserPromptSubmit` acknowledgement may also arrive directly before
the readiness observer sees `SessionStart`. The two stages are independently
bounded, so provider startup plus a late acknowledgement may take more than
either bound alone but never more than forty-seven seconds. Both bounds are
sized from measured provider startup on a loaded machine, with headroom past
the measured peak, because a provider that is merely slow is not a failed one;
they are not sized for a dead provider, which is why exceeding them still
reports failure. Neither stage captures pane content or stores the prompt.
Acknowledgement returns success and the requested exact `%N` output.

If activation still cannot be confirmed, the command exits nonzero. A nonzero
exit here does not mean the Agent is gone or unusable: the Agent and its
managed Pane were created and are still live, and nothing is rolled back. The
diagnostic therefore names the exact Agent UID and Pane first and orders the
remediation cheapest-first — re-read the committed activation with `projmux get
agent uid:<uid>`, since a provider hook that arrives after the bound still
refines the activation to `acknowledged`; then look at the Pane or the provider
transcript for the initial task and retry it through the provider if it never
arrived; and only when neither read shows activation evidence, clean up with
`projmux delete agent uid:<uid> --yes`. Deletion is the last option rather than
the first, because a caller that acts on the exit code alone would otherwise
remove an Agent that is already working.

Activation metadata is bounded to provider-hook provenance and fixed
acknowledged/timed-out/failed diagnostics. Provider error strings and initial
prompt text are never stored. `pending` can become `unconfirmed` and a later
exact hook can refine either state to `acknowledged`; acknowledged never moves
backward. Late refinement must quote the same Agent, Pane uid, activation
generation, and recorded live `%N`, so a hook from a replaced materialization
cannot acknowledge its replacement. Codex and Claude initial payloads use the
same acknowledgement and result contract; provider-specific prompt content is
not evidence. Resource-backed Agent create and resume do not
start the legacy title/content watcher; that watcher remains only for legacy
non-resource panes and exits before reading title or capture content if resource
identity appears.

### When the active target is not a Projmux resource

A pane created outside the registry-backed routes carries no
`@projmux_pane_uid`, so "the active pane is not a Pane resource" is an ordinary
situation rather than a corner case. When that happens the command **refuses**:

```
$ projmux describe pane
resolve pane: no selector was given and the active tmux pane %46 carries no
@projmux_pane_uid; nothing was selected, so pass an explicit resource reference
or --selector
```

It exits `2`, writes nothing to stdout, selects no other resource, and creates
and mutates nothing. The message is deliberately *not* the
`matched N ..., want exactly one` ambiguity error: that wording plus its
candidate listing would read as ordinary ambiguity and hide the real cause. The
variants name what was inspected — a missing `@projmux_window_uid`, a mirrored
uid the registry does not hold, or an active pane that is a shell Pane with no
owning Agent.

### `get pane --current` is a different route

`projmux get pane --current -o cwd` is unrelated to the fallback and is not
deprecated by it. It never reads the resource registry: it prints the live tmux
`#{pane_current_path}` of the focused pane as a bare path scalar, and `cwd` is
the only projection it accepts. `projmux get pane` with no selector resolves a
registry **Pane resource** and renders the shared resource projection. Different
source, different output, different failure surface — both stay.

## reconcile resources

```text
projmux reconcile resources [--dry-run] [--materialize-project <name|uid:uid>] [--socket <name> | --socket-path <absolute>] [-o json]
```

`reconcile resources` is the explicit repair boundary for drift between the
authoritative resource Registry and one exact tmux server. `--dry-run` and the
default execute mode use the same deterministic plan. The plan classifies
missing, stale, foreign, and orphan state; separates Registry changes from tmux
mirror writes; and reports the target plus changed, no-op, and failed counts.
`-o json` emits the same item keys, order, outcomes, remaining drift, completed
stages, and retry command as structured data.

Socket selection is fail closed:

- `--socket <name>` means exactly `tmux -L <name>`.
- `--socket-path <absolute>` means exactly `tmux -S <absolute>`.
- The two flags are mutually exclusive.
- With neither flag, an invocation inside tmux inherits only the absolute
  socket path from `$TMUX` and uses `-S`.
- With neither flag outside tmux, the command is a usage error before the
  Registry, filesystem, or tmux is mutated. There is no default-socket guess or
  fallback to another server.

Dry-run performs only reads: Registry bytes, tmux options/window names, and
other filesystem state stay unchanged. Execute rebuilds the plan from current
state while holding the Registry lock, commits Registry authority first, then
prevalidates every exact live UID target before replaying the planned mirror
writes. A repeat against converged state is a no-op. Foreign or ambiguous live
UIDs are reported and refused rather than merged or replaced; unrelated
resources and sockets are not touched.

If Registry commit or a live mirror write fails, the result identifies the
completed stages, replans the remaining drift, and prints an exact
`projmux reconcile resources ...` retry. Registry commit failure publishes no
planned UID into tmux; a later tmux failure leaves the already durable Registry
identity authoritative and retryable.

`doctor`, `get`, and `describe` remain read-only. `doctor` reports general
runtime/integration health; `reconcile resources` is the opt-in repair command.
It does not run `config apply`, reload unrelated configuration, reconstruct a
missing Registry, heuristically merge identities, or turn a read verb into a
write transaction.

`--materialize-project <name|uid:uid>` is the explicit activation opt-in for
one exact Registry Project. Its separate pure plan treats Registry insertion
order as desired topology and reports a missing persistent session, each
missing Window, and each missing Window-owned `role=shell` Pane. Execute creates
only that missing subset on the selected socket, mirrors the existing Registry
UID/name/owner graph, preserves each Pane's stored CWD, and is a true no-op when
the graph is already live. The option is exact-one: repeating it is a usage
error, and the reported retry preserves both the selector and socket route.

Opening a closed Project is the other activation authority for that same
engine. The Alt-1 sidebar/`switch open` path materializes the selected Project's
declared shell topology on the app's own `-L projmux` socket and moves the
client only after it converges; a refusal, a failed preflight, or a rolled-back
partial leaves the client where it was and reports the exact stage. The
activation is pinned to the session the open targets, so a Project whose
Registry projects a different session name is refused instead of populating a
session the open never reaches. A registered closed Project always gets the
startup screen, which has exactly two neutral actions; a root that is not a
registered Project never gets it and opens fresh. There is no setting that
skips the screen. `Continue
project` materializes current Registry desired state with the same Project UID.
A retained graph keeps descendant UIDs; a
zero-Window Project atomically receives a new canonical Window/shell UID chain.
A root that is not a registered Project cannot be continued: Continue is an
explicit zero-write refusal that points to `Clear layout and open`, with no Fresh
fallback. `Clear layout and open` is the one startup row that replaces identity, and it asks
before it does. Choosing it opens a confirmation naming the exact old Project
UID and its Window/Pane/Agent counts; declining returns to the startup rows
with zero Registry writes, and an unreadable confirmation declines rather than
proceeds. An unregistered root has no identity to replace and is not asked.
Confirmed, it atomically replaces the same-root graph with a new Project UID
and new canonical Window/shell UIDs, then hands off only after ordinary
materialization. A repeat replaces identity again. The root, git/worktrees,
trust decision, and unrelated roots remain unchanged.

Materialization launches or resumes declared Agents through the canonical
provider/trust path and creates their managed Agent-owned Panes. An individual
Agent refusal preserves the committed desired Registry and emits an item notice
for retry. It never directly executes `Pane.spec.command`; that field remains a
one-time name seed. A new Window binds only its own tmux-created primary Pane. On an existing Window,
every pre-existing uid-less Pane is refused rather than adopted; foreign,
duplicate, wrong-owner, or otherwise ambiguous UID state is refused before the
first create. Layout uses the existing deterministic right-axis equalizer and does
not promise historic geometry. Canonical Registry deletion removes desired
topology, so a deleted Window or Pane is not recreated; raw runtime loss while
the resource remains is drift and is materialized. A non-implicit offline
Window target (an explicit reference or `--all`) can be canonically deleted
Registry-only: its complete Agent/Pane cascade is shown under `--dry-run`, no
tmux object is killed, and unrelated live objects and sockets are untouched. A
unique live mirror keeps the exact-kill path, while duplicate, foreign,
stale-owner, inventory-failure, and revalidation-race states are refused.
The selected Window's Registry `ownerRef` is authoritative in that preflight:
a Project uses its `status.session` plus the optional matching Project uid
mirror, while a ControlSession uses its exact `spec.session` and requires that
no Project uid mirror contaminate the control session. Window, Pane, and Agent
deletes preserve that `(root kind, root uid)` chain in the signed live plan and
report a final-window cascade with its actual root kind.

Pane and Agent Registry-only deletion is deliberately narrower. It accepts
only an explicit exact `uid:` selector: a Pane must carry durable
`MissingRuntime=True/RuntimeUnbound` evidence, and an Agent must be `Offline`
or `Failed` with no `paneRef` (with every retained descendant Pane also marked
`MissingRuntime`). Both phases are accepted under the same authority; the
reported evidence names the phase, such as `Failed` or
`Offline+MissingRuntime`. The exact routed server must answer with a non-empty
socket identity and a non-empty Pane inventory that proves the target has zero
mirrors.
A missing server, empty or failed inventory, unavailable or permission-denied
transport, implicit/name/scope/`--all` selection, and duplicate or foreign
mirrors are not absence authority and make zero writes. Dry-run and apply sign
the same socket, owner/root chain, lifecycle evidence, Pane activation
generation, and Agent binding; locked revalidation refuses zero-to-live,
live-to-zero, owner, generation, duplicate, or foreign changes. A successful
Registry-only result reports that no tmux Pane was killed, preserves the owning
Window/root/socket and all siblings, and repeating the exact apply returns the
ordinary no-match result.

A name, scope, or active-target delete of a target that carries that evidence
still refuses with the live-mirror refusal, but the refusal then names the
typed resource's exact form to run instead —
`projmux delete pane|agent uid:<uid> --socket-path <server> --dry-run`, then the
same command with `--yes` — and says which evidence qualifies it. A target the
`uid:` form would refuse too, such as a Pane without `MissingRuntime` or a
`Running` Agent, gets no such pointer.

`delete window|pane|agent` names the server its live half addresses the same
way `reconcile resources` does: `--socket <name>`, `--socket-path <absolute>`,
or the inherited absolute `$TMUX`. Outside tmux with neither flag it refuses
rather than reaching for the app's own socket, so a delete issued against an
isolated server can never inventory one host and kill objects on another.

Before it kills anything, a delete commits an intentional termination receipt
against every Pane whose process it is about to end, in its own Registry
transaction. If that write fails, nothing live is touched; if the delete then
refuses for any other reason, the receipt is withdrawn again. The receipt is
what tells a later reader that a process disappeared because someone asked for
it, rather than because it crashed.

## get runtime

```text
projmux get runtime sessions|windows|panes [--socket <name> | --socket-path <absolute>] [-o wide|json|none]
```

`get runtime` is the read-only escape hatch onto one exact tmux server. The
resource reads (`get projects|windows|panes|agents`) enumerate the Registry;
this one enumerates the machine, including everything projmux does not own, and
it accepts no selector because most of what it reports has no name to resolve.
Its kinds are tmux object kinds, not resource kinds, and they have no singular
spelling for the same reason.

Every row carries the attribution the resolved resource graph decided from exact
evidence -- `managed`, `recoverable`, `control`, `ephemeral`, `unattributed`,
`foreign`, `conflict` -- the reason for it, the stable tmux id, the fully
qualified coordinate (`<session>`, `<session>:@N`, `<session>:@N.%N`), and, for a
managed object, the Registry resource it is bound to. A refused object is named
and explained and is never handed a resource identity.

Socket selection is the same fail-closed rule `reconcile resources` uses, with
one difference at the end:

- `--socket <name>` means exactly `tmux -L <name>`.
- `--socket-path <absolute>` means exactly `tmux -S <absolute>`.
- The two flags are mutually exclusive.
- With neither flag, an invocation inside tmux inherits only the absolute socket
  path from `$TMUX` and uses `-S`.
- With neither flag outside tmux the read still succeeds. It returns the
  unavailable projection: no items, every scope reported unobservable with a
  reason, and zero tmux calls. There is no default-socket guess, and a sibling
  socket is never read.

The default table contains identity, containment and classification columns;
`-o wide` adds UID, RESOURCE and REASON with full, unbounded values. The
[exact profiles](column-profiles.md) do not change with terminal width. Each
human projection is preceded by a header line naming the host mode
and the exact transport, plus one line per scope that could not be observed. The
header is always printed, even when the table is empty: "no sessions" is only
trustworthy next to which server was asked and whether the answer could be taken
at all. `-o json` emits the same data as a stable `Runtime{Session,Window,Pane}List`
envelope; `-o none` prints nothing. The Registry projections (`uid`, `name`,
`ref`, `metadata`) are deliberately not offered, because most of what this route
returns has none of them.

The read writes nothing: the Registry is opened without being created, the
observation issues one option probe and three list queries whatever the size of
the server, and no write verb is ever sent.

## runtime diagnostics

```text
projmux runtime diagnostics [--socket <name> | --socket-path <absolute>] [--ui popup|sidebar]
```

The interactive half of the same read. It lists every tmux object on the exact
server in containment order with an attribution tally, and it is deliberately
separate from `projmux runtime sessions`: that picker lists recent sessions so
you can open one, this one lists everything so you can understand it.

Selecting a row opens its action menu, which offers only routes that already
exist:

- **Focus** hands `projmux focus` the row's exact coordinate and the server's own
  `#{socket_path}`. It moves a client and never materializes anything.
- **Attach** forwards to `projmux attach project uid:<uid>`, and is offered only
  for a session bound to a Registry Project while you are outside tmux.
- **Open Resource Inspector** opens `projmux resources` unchanged.

An action that does not apply is listed with the reason instead of being hidden:
"no Registry Project claims this session; diagnostics never adopts one" is the
diagnostic. There is no adopt, import, rename, or kill action, and opening the
surface writes nothing.

## reconcile registry

```text
projmux reconcile registry [--dry-run] [--source <name|absolute-path>] [--expect-source-checksum <sha256:hex>] [--expect-current-checksum <sha256:hex>] [--socket <name> | --socket-path <absolute>] [-o json]
```

`reconcile registry` is the recovery boundary for the Registry itself. It is a
sibling of `reconcile resources`, not a stronger version of it: `reconcile
resources` converges a Registry that loads, and this route runs when the
Registry is the thing that is wrong.

Planning writes nothing. With no `--source` — and with `--dry-run` at any time —
the command reads the current `registry.json`, the `registry.initialized`
marker, and the bounded copies under `recovery/`, then reports:

- the current state as `valid`, `first-use`, `missing`, `empty`, `malformed`,
  `schema-too-new`, `invalid`, or `unreadable`, with a `sha256:` digest of the
  exact bytes;
- every candidate newest first, each marked `eligible` or `rejected` with the
  reason, its digest, size, mtime, schema version, and the
  projects/windows/panes/agents/reservations it holds;
- the exact guarded command that would restore the candidate it suggests.

No lock is taken, no permission is repaired, and `<state>/projmux/metadata/` is
not created — a preview is safe against a first-use state directory and against
one nobody should be writing to yet.

Restoring requires `--source`. There is no "restore the newest" mode: which copy
is the truth is a judgment about which mutations were wanted. A source is an
exact copy name, a unique fragment of one, or an absolute path to a copy carried
from elsewhere; a fragment matching several copies is refused rather than ranked.
An explicit path gets exactly the same verification as a bounded copy.

Verification is fail closed. Malformed JSON, an empty file, an envelope newer
than this build, and a graph with a duplicate uid, a dangling `ownerRef`, or a
broken name reservation are all refused with the current Registry byte-identical.
A verified current-v4 source is published **verbatim**. A verified v3 source is
instead imported as one atomic compatibility migration: the exact source bytes
are written to a versioned backup, a checksum-bearing content-free migration
report is published beside it, and the deterministic canonical v4 bytes are
staged and committed as the live Registry. A repeat restore compares against
the canonical publish checksum and writes no new Registry, backup, or report.

The bytes being replaced are kept first, at
`recovery/replaced-<stamp>-<seq>.json`. Unlike the write-side copies this keeps
content that does not verify: a damaged Registry is the only remaining evidence
if the restore turns out to be the wrong call, and the preserved copy is offered
back as a candidate. Replaced copies are their own bounded family, so a restore
never consumes the automatic write history.

Race guards are the operator's tie to the plan they read:

- `--expect-source-checksum <sha256:hex>` refuses unless the source still hashes
  to that digest.
- `--expect-current-checksum <sha256:hex>` refuses unless the current Registry
  still does.
- Both are what the printed `next:` command already carries, so copy-pasting the
  preview's suggestion is guarded by construction.

Underneath, the source is re-read and re-verified under the store lock, the
staged copy is re-validated, and both inputs are re-hashed immediately before the
single atomic rename. Anything that moved refuses with nothing published, no
preserved copy, and no staged file left behind, and says to re-run the preview. A
repeat restore is a byte no-op: no rename, no preserved copy, no marker write.
Restoring into a state directory with no marker publishes one, so a later loss on
that machine reads as state loss rather than as a fresh first use.

When recovery is needed and no verified copy exists, the report adds a mirror
diagnostic — and it is **only** a diagnostic. It reports the Projmux identity the
one exact tmux server still carries (Project/Window/Pane uids, mirrored names,
the Project root, and containment resolved from stable tmux ids) beside a fixed
statement of what no mirror can return: offline resources, every Agent (no tmux
option carries an Agent uid), an Agent-owned Pane's `ownerRef`, the name
reservation table, `spec.anchorPaneRef`, `spec.defaultShellPaneRef`, and labels/annotations/timestamps/
status. Panes carrying a provider option are counted as proof that Agents existed
whose uids are nowhere on the server. Nothing is imported and no Registry is
generated from fragments. Socket selection follows the same `--socket` /
`--socket-path` / inherited-`$TMUX` rule as `reconcile resources`, except that
having no exact target is reported as a reason rather than being a usage error:
a restore is a filesystem operation, so recovery must work on a machine with no
tmux server. The diagnostic is skipped entirely when a verified copy exists or
the Registry is healthy.

## Internal plumbing (`projmux internal ...`)

`internal` is a hidden namespace for the routes generated tmux config, tmux
hooks, popup payloads, and provider hooks invoke. Nothing under it is meant to
be typed at a prompt, so it is absent from `projmux help` and from the
generated [CLI Reference](cli.md). It is listed here because operators still
have to recognize these spellings when they show up in a generated config, a
hook payload, or a `make install` log.

| Route | Purpose |
| --- | --- |
| `internal tmux` | Generated config render/install/apply, popup entry helpers, pane rebalance/rename, and the retained no-op `autosave-session-state`. |
| `internal status` | Status bar segment renderers (`git`, `project`, `usage`, `notify`, `resources`). |
| `internal statusbar` | Status bar click and shortcut dispatch (`click`, `usage-refresh`). |
| `internal preview` | Persisted preview cursor (`cycle-pane`, `cycle-window`, `select`). |
| `internal session-popup` | Session popup preview/open and popup cursor movement. |
| `internal agent-hook` | Provider hook ingest (`ingest`) and the legacy non-resource pane title watcher (`watch-title`). |
| `internal focus` | Machine focus ingress used by statusbar and notification-sidebar actions. |
| `internal key-broker` | Darwin physical key transport. |
| `internal popup-wait-key` | Single-key reader that closes a display-only popup. |

The old pre-namespace top-level aliases have been removed. Invoking `status`,
`statusbar`, `preview`, `session-popup`, `tmux`, `key-broker`, or
`popup-wait-key` as the first token is an unknown command (exit 1). Generated
payloads use the `internal` routes above.

The tmux plumbing has public equivalents where an operator needs them:

| internal spelling | public spelling |
| --- | --- |
| `projmux internal tmux print-config` | `projmux config render standalone` |
| `projmux internal tmux print-app-config` | `projmux config render app` |
| `projmux internal tmux apply` | `projmux config apply` |
| `projmux internal tmux install` | *(none — installer plumbing)* |
| `projmux internal tmux install-app` | *(none — installer plumbing)* |

The public spellings forward to the same internal handlers. `make install`
calls `projmux config apply`.

The complete compatibility-to-canonical removal record, including intentional
error differences, is maintained in the [Legacy CLI Retirement Ledger](legacy-cli-retirement.md).

`install` and `install-app` deliberately have no public spelling. They write and
wire up config files as part of the install pipeline rather than answering an
operator's question, so they stay reachable only as `projmux internal tmux ...`.

## switch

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

Project picker. With no positional argument, opens the configured picker popup
or sidebar (depending on entry helper). `switch open <path>` jumps directly. The
sub-verbs are entry hooks invoked by tmux keybindings (e.g.
`sidebar-focus` is wired to the sidebar's focus binding so navigation keeps
the active session in sync).

`switch` composes the canonical Project routes rather than aliasing one of
them: a live row focuses, an offline row is `open project`, and an unregistered
candidate row is `create project` followed by `open project`. That is why its
canonical spelling is those two routes and not `focus project`, which never
materializes anything.

Settings > Labs remains available for experimental settings, but picker
selection/source rows have been retired. The native picker is always used, and
there is no picker selection configuration or migration behavior.

## setup

```
projmux setup [--timeout DURATION] [--non-interactive]
```

Probes the guaranteed launch defaults (`Alt-1..5`) plus transport candidates
such as `Ctrl-N`, `Ctrl-Shift-{R,L,M}`, `Ctrl-M`, and
`Alt-Shift-{Left,Right}`. Reports whether each key arrived as the expected
plain bytes, an unsupported legacy/app-specific sequence, an unknown sequence,
or a timeout. `--non-interactive` skips the TTY probe and prints the expected
key map. Default `--timeout` is `5s`. Run it outside tmux after trying
`projmux shell`; `Alt-1..5` are the only guaranteed zero-config defaults.
Settings > Keybindings edits in-app action aliases; terminal delivery
diagnostics stay in this CLI flow.

## setup terminal

```
projmux setup terminal [terminal] [--apply] [--config <path>]
                              [--allow-symlink]
```

Previews or applies terminal-specific key delivery mappings for supported
terminals when `projmux setup` reports swallowed shortcuts. When `terminal` is
omitted, autodetects from `$TERM_PROGRAM`/`$TERMINAL_EMULATOR`.
Known terminals: `ghostty`, `windows-terminal`. Default is a read-only
preview; pass `--apply` to write (timestamped `.bak.<timestamp>` is created). Refuses to
write through a symlink unless `--allow-symlink` is passed (dotfiles repos).
`--config <path>` overrides the candidate list when the adapter has more
than one default location (Ghostty `config` vs `config.ghostty`). If setup
shows every key arriving, skip terminal remediation.

## doctor

```
projmux doctor [--json] [--section deps|runtime|integrations|logs] [--verbose]
```

Runs read-only diagnostics, including a dependency check for `tmux ≥ 3.4`,
`git`, and `stty` (POSIX only), then reports read-only AI notify integration diagnostics
for Codex hooks, Claude Code hooks, Antigravity hooks, and the tmux bell
fallback. AI notify integration statuses are `installed`, `missing`, or
`conflict`; missing or conflicting integrations are informational and do not
make doctor fail.

The default text report shows per-section summaries plus failing or warning
items. `--verbose` adds successful checks and complete typed detail, including
versions, paths, confidence/source metadata, and displayed remediation.
`--section` projects the same inventory used by text and JSON: `deps` selects
dependencies, and `integrations` selects AI notify integrations. `runtime`
selects the fixed `tmux` backend, an actual one-second read-only probe of the
app socket, generated-versus-live config digest state, and a
`projmux_process_vintage` census of this executable's live children by role and
image age. That census is provider-neutral and counts every child, naming
per-pane supervisors and keeping an `other` remainder so a route it has no name
for cannot shrink the total; on a platform with no process table it reports
`unknown` rather than claiming currency. `logs` selects the
state/log/journal presence, private permissions and metadata-only writability
checks plus a bounded aggregate of recent safe operational error codes. These
sections expose only closed status codes and counts: no path, socket name,
routing identity, message, config content, or argv is rendered.
The recent-error count is the size of the newest 20-record window, not a
lifetime total; `logs.recent-errors.bounded` means older errors were omitted.
The probe captures at most 4 KiB, generated config inspection reads at most
1 MiB, and the journal seam reads at most 5 MiB.
Symlinks and non-regular inputs are rejected without following or blocking on
them. The closed `privacy-unverified` warning stays in the finding schema for
a path whose privacy cannot be established from its mode bits, but no supported
platform reports it: Linux and macOS are the only build targets and POSIX mode
bits are authoritative on both, so a readable path always resolves to a
private or insecure classification. Doctor never changes permissions.

JSON reports have integer `schema_version: 2`. An unfiltered report retains the
existing typed `dependencies` and `ai_notify_integrations` detail and adds ordered
`runtime` and `logs` finding arrays. Every finding has closed `severity`,
stable `code`, and closed `remediation`; bounded aggregates may add `count`
and `safe_codes`. A filtered report contains only the selected typed field(s).
`--verbose` is accepted with `--json` but does not change JSON fields or values.

Default and verbose text exit non-zero only when their projected dependency
inventory contains a required missing or stale dependency. A non-`deps`
section exits `0`. JSON preserves its successful exit after emitting a report,
even when required dependencies are missing or stale.

Doctor is read-only for every flag combination. It never creates or repairs
state/log paths, installs packages, runs displayed remediation, changes
terminal or tmux state, generates/applies config, migrates files, or writes
operational-log outcomes. Missing, malformed, or permission-denied journals
degrade to typed log findings without failing the command. The removed `--install-missing`,
`--include-optional`, and Doctor `--dry-run` mutation flags fail as unknown
usage with an exact instruction to remove the flag and run displayed
remediation explicitly outside Doctor; they are never ignored. Doctor does not
diagnose terminal key delivery; use `projmux setup` for that.

JSON migration: consumers must switch on `schema_version` before decoding.
Version 2 changes the previously empty/reserved `runtime` and `logs` arrays to
the typed finding shape above; field meanings inside the version 1 dependency
and integration inventories are unchanged. The former `session_state_resume`
and `session_state_prune` fields are no longer emitted. Consumers that only
understand version 1 must reject version 2 rather than decoding the new arrays
as the old empty placeholder shape.

`Settings > Notifications > Delivery sources` shows active Codex, Claude, and
Antigravity hooks plus tmux statuses, conflicts, config paths, and
copyable AI integration commands where available. Its summary/detail also shows
whether `PROJMUX_NOTIFY_HOOK` overrides the built-in desktop sender. Settings
does not install or remove external Codex, Claude, Antigravity, or tmux notify
wiring. Pending in-app queue rows remain owned by the statusbar/sidebar rather
than a standalone Settings row.

## diagnostics

```
projmux diagnostics log [--tail N] [--json]
                        [--level info|warn|error] [--component NAME] [--path]
projmux diagnostics report [--output <path>]
```

Reads the local operational event journal through the same tolerant JSONL
reader used by every output mode. The default text view shows the newest 50
valid records. `--tail N` changes that bound, `--json` emits the selected
records as JSONL, and `--level` / `--component` filter before tailing. `--path`
prints the resolved path without creating or reading the log.

Successful state-changing top-level commands produce one `info` outcome, and
every top-level command error produces one `error` outcome. Successful
high-frequency/read-only commands such as `internal status`, `internal
agent-hook ingest`, `attention arm`/`clear`/`window`, `internal tmux
autosave-session-state`, `window record`, and
successful `diagnostics log` views do not produce an event. Errors from those
automatic hook/poll paths still produce one safe `error` outcome. Successful
direct command help and explicit `--dry-run` preview modes also remain
read-only and do not produce an event. The automatic `internal tmux converge`
route still appends one typed `topology.teardown.decision` record per Window or
Pane teardown decision it consumes. Journal failures are a best-effort side
channel and never change command output or exit status. See
[operational-diagnostics.md](operational-diagnostics.md) for the file,
retention, concurrency, and privacy contracts.

`internal agent-hook watch-title` emits a bounded common lifecycle: one start, one terminal
pane-gone/hook-active stop, and at most one copy of each closed watcher failure
tuple per process. Normal polling iterations emit nothing. AI hook ingest emits
common events only for malformed/read/oversized payloads, unmatched or invalid
targets, unsupported event classification, and route failures. Provider event
names, payloads, prompt/tool/transcript values, notification text, pane
metadata, paths, UUIDs, and conversation/session IDs are never stored. Normal
state/notify/quiet/dedupe hook results stay zero-volume in the common AI family;
the existing notify transition remains the owner when notification behavior
occurs.

Session create/attach/switch/kill and `config apply` use correlated
`lifecycle.start`/`lifecycle.outcome` records instead of a duplicate generic
top-level outcome. The text and JSONL views expose only the closed safe
`operation` and optional `code` enums; session names, socket paths, tmux
targets, subprocess argv, and generated configuration are never recorded.

`diagnostics report` is the explicit consent boundary for creating one local
private `tar.gz` support archive. The invocation first prints a redacted
destination label, the complete included/omitted entry list, stable omission reasons, report
schema, and redaction mode; the first parent/temp/archive write happens only
after that preview is successfully written. `--output` selects the local
destination. Without it, the command uses a timestamped archive in the current
directory. Existing destinations are never replaced.

The archive contains `manifest.json`, safe projmux version/platform/backend
metadata, a redacted projection of Doctor JSON schema version 2,
config presence states (never values), up to 50 recent errors from the existing
bounded operations reader, and count-only AI ingest diagnostics. Paths,
session/window/pane/thread/routing identifiers, run IDs, tool/version output,
commands, guidance, reasons, and other free text are field-scoped hashes unless they
match a closed diagnostic enum/static-name allowlist. Raw config/environment
values, argv/stdin, prompts, notification text, pane output, transcripts, and
hook payloads are never collected. Missing, corrupt, or unreadable sources are
recorded as stable manifest omissions. Report collection does not repair source
permissions, migrate hooks, append an operational outcome, contact a network,
upload, create an issue, or run in the background; only the explicitly selected
output parent/temp/archive can be written.

The redacted Doctor projection keeps `schema_version`, closed runtime/log
finding enums, and structural/count
numbers as numbers. Numeric routing fields such as `window_index` and
`pane_index` become field-scoped hash strings under `default-hash-v1`; consumers
must treat this support projection as redacted evidence rather than decoding it
back into the unredacted Doctor Go types.

## Project runtime lifecycle

```
projmux start project <ref> [-o receipt|none]
projmux open project <ref> [-o receipt|none]
projmux attach project <ref>
projmux focus project <ref>
projmux stop project <ref> [-o receipt|none]
projmux unregister project [<ref>...] [--all] [--dry-run] [--yes]
```

Five verbs that address one Project and change one thing each. They are
separate spellings because a Project has two independent states -- it is
registered in the Registry, and its persistent tmux session is or is not
running -- and one verb that moved both was the reason it was never obvious
which of them a command had touched.

| Verb | Registry | Runtime | Client |
| --- | --- | --- | --- |
| `create project` | creates or reuses the Project, its canonical Window, and its shell | not started | not moved |
| `start project` | unchanged | materialized when offline | not moved |
| `open project` | unchanged | materialized when offline | moved to the Project |
| `attach project` | unchanged; an absolute root no Project claims is registered as a new Project | materialized when offline | the outside caller attaches |
| `focus project` | unchanged | never materialized | moved to the Project |
| `stop project` | unchanged | the exact session ends | existing safe fallback |
| `unregister project` | the Project subtree is removed | **preserved** | not moved |

`open project` and `attach project` are the same operation seen from the two
sides of a tmux client. Inside tmux, `open` moves the client you are in and
`attach` refuses with a pointer at `focus project`; outside tmux, `attach`
attaches the caller and `open` refuses with a pointer at `attach`. Both
refusals happen before anything is materialized.

`stop project` refuses an offline target rather than succeeding silently: it
declares exactly one runtime outcome, and reporting `runtime=stopped` for a
session that was never running would be false. `unregister project` is the
inverse -- it removes the Registry graph and deliberately leaves the running
session, the root, and Git/worktrees exactly as they were. The one process it
ends is a detached owner that only kept a removed Agent asleep.

`delete project` is a deprecated alias of `unregister project`. It keeps its
exact behavior and its exact stdout; it adds one deprecation line on stderr and
one `compatibilityWarnings` entry in the receipt. It is not scheduled for
removal in this release.

The reference for a Project can be `uid:<uid>`, a bare `metadata.name`, or the
absolute root path the Project claims. `start`, `open`, `attach`, and `stop
project` resolve these forms with one resolver, and a `uid:` or name that
matches no Project is refused with exit 2 before anything is written or
started. `attach project` also accepts an
absolute path no Project claims yet: it registers that root as a new Project
and then attaches, where `open project` refuses the same path and points at
`projmux create project --root`.

A Project registered without `--name` -- by `create project`, by opening an
unregistered directory, or by `Clear layout and open` -- is named after its root
directory, sanitized into a valid name (`~/src/my repo` becomes `my-repo`). If
that basename sanitizes to nothing or another Project already holds it, the new
Project is named by its exact uid instead; a numbered variant is never invented.
`Clear layout and open` keeps an operator-chosen name, but not a name shaped
like a Project uid. Windows, Panes, and Agents keep their exact-uid automatic
names.

### Operation receipts

Every create, rename, delete, and Project lifecycle route reports what it did
as one `OperationReceipt/v1` record. The default human result prints it as a
trailing line; `-o receipt` prints the same record as JSON.

```
receipt operation=open.project identity=unchanged address=unchanged topology=unchanged \
  desired-state=unchanged runtime=materialized focus=moved-current-client \
  projects=1 windows=0 panes=0 agents=0
```

The six effect axes use the same enum values `projmux <route> --help` and the
generated reference advertise as *allowed*, so a result can be compared against
the contract without translating between two vocabularies. A receipt whose
actual tuple is not one the route declares is refused before it is printed.

The JSON projection adds `target`, `selectedWindowUIDs`, `affectedUIDs` (every
resource the operation touched and what happened to it), `compatibilityWarnings`,
and a `domainEffect` slot that is `null` for every route today. The existing
`-o uid|name|ref|metadata|json|pane-id|none` projections are unchanged.

One consequence is visible immediately: registering a root that is already a
Project now says `reused`, not `created`, and its receipt says
`identity=reused` with address, topology, and desired state unchanged.

## focus

```
projmux focus project <ref> [--socket <path>] [--client <tty>] [--json]
projmux focus window <ref> -p <project-ref> [--socket <path>] [--client <tty>] [--json]
projmux focus pane <ref> -p <project-ref> -w <window-ref> [--socket <path>] [--json]
```

Moves one attached client to an exact live Project, Window, or Pane. It never
materializes an offline resource or force-detaches another client. `--socket`
is explicit; when omitted, it is derived from `$TMUX`.

Generated statusbar and notification-sidebar payloads use the hidden
`projmux internal focus` spelling. The old public `focus --target|--uri`
machine argv has been removed.

`projmux focus` stops at the tmux layer. It never asks the host terminal
window to come forward, in any Desktop notification mode.

`--client` is a preferred origin tmux client. In-app consumers such as the
status bar and notify sidebar pass the clicked client so focus redirects that
display first. If that client is gone, focus falls back to an attached client
already viewing the target session, then the stable first attached client.
Toast clicks do not pass `--client`.

The removed public `--uri`/`--target` ingress is not accepted here. Generated
machine payloads use `projmux internal focus`; human callers select an exact
Project, Window, or Pane with the public kind routes above.

Exit codes:

- `0` — focused (or the notify-only fallback fired).
- `2` — target session/window/pane could not be resolved
  (`focusExitNotResolved`).

`--source`/`--kind` are telemetry labels logged when
`PROJMUX_FOCUS_DEBUG` is set. `--json` prints a single-line JSON payload
with `{ok, fallback, target, socket, resolved_session, client, dispatch,
session_state, window_state, pane_state, reason, note}`. Callers can
distinguish unresolved sessions (`reason=session-unresolved`, exit 2),
session rename/prefix fallback (`session_state=fallback`), window index
fallback (`window_state=index-fallback-session`), pane index fallback
(`pane_state=index-fallback-window`), and explicit id failures
(`window-id-unresolved` / `pane-id-unresolved`, exit 2).

## notification queue

Pending AI notification queue. `attention` is live tmux pane state; the queue is
the explicit-ack pending notification source of truth used by the status-bar
notify segment and notify sidebar. It is not the source of truth for all live pane attention. See
[notify-queue.md](notify-queue.md) for the full data model.

Use only the canonical queue spellings:

```
projmux create notification --text <s> --target <SESSION[:WINDOW[.PANE]]> ...
projmux get notifications [--live] [--json] [--limit N] ...
projmux notification ack <id> | --all
projmux notification reconcile [--json]
```

- `create notification` — append (or refresh, with `--id`) one entry. `--ttl` defaults to
  `600` seconds as freshness metadata; expiration does not remove rows from
  `get notifications` and is considered only by reconcile together with a gone
  target. Reconcile also retains only the newest 256 rows. `--text` is hard-capped to 80 runes (longer text is
  truncated server-side). After a successful queue write, projmux sends a
  best-effort refresh event to open native notify sidebars and, if configured,
  runs declarative `[hooks.send-noti]` and waits until it exits or its timeout. Event delivery
  failure does not fail the queue write; reopening the sidebar still shows the
  latest queue. The hook gets a JSON payload on stdin plus
  `PROJMUX_NOTIFY_*` env vars, and it does not replace the normal desktop
  notification path.
- `get notifications` — newest-first pending queue table `ID AGE SEV SRC TARGET TEXT`
  (or JSON). `--severity` and `--source` are repeatable filters.
  `--live` adds a non-mutating explanation table (or JSON report) that
  compares queued entries with live pane attention. It calls out manual
  reply badges that do not queue because no AI agent is attached, live AI
  reply panes missing a queue entry, matched AI reply entries, inactive
  (`queue-stale`) queue entries whose live pane EXISTS but no longer matches
  reply+agent state, and gone (`queue-gone`) entries whose pane is absent from
  the real tmux live pane inventory (or which have no routable target).
  `--ui=sidebar` opens the compact interactive notify list where Enter
  focuses and acks live or inactive-routable targets, cleans gone/unroutable
  targets without focusing, `a` acks the selected row, `x` clears non-critical
  rows, and `Ctrl-X` clears all; opening or navigating the sidebar does not ack.
  While open, the native
  sidebar refreshes its row list on successful queue-write events without an
  Alt-2 close/reopen toggle, using the same deferred refresh path as `a` and
  `x`. The sidebar is a pane/session-grouped inbox whose collapsed rows are
  fixed three-line cards: project/session, agent/provider, and newest age on
  line 1; topic/pane-title/task context plus severity/live-state metadata on
  line 2; and the latest notification preview on line 3. Hidden queue ids
  remain action values, but the sidebar has no search input. `--client` is used
  by tmux popup launchers to keep row-select focus on the clicked client.
- `ack <id>` removes one entry; `--all` flushes the queue.
- `reconcile` — walks `tmux list-panes -a` and back-fills entries for
  panes whose attention state is `reply` AND whose AI agent option is
  set, reporting stale `ai:` entries that no longer match a live pane without
  acking them.
  Soft-fails (no error, populated `errors` field in the summary) when
  tmux is not running. Use this as the recovery path when the queue and
  live pane state drift.

## agent usage

Authoritative AI account usage. See [usage-tracking.md](usage-tracking.md)
for adapter detail.

```
projmux agent usage [--model codex|claude|antigravity|all] [--window 5h|weekly|context|quota|all]
                    [--json] [--force|-f]
```

Renders a tab-aligned `MODEL WINDOW PCT RESETS_AT RESET_IN STALE` table; appends a
backoff note when an adapter is in 429 cooldown. `--force` clears any
active backoff and bypasses the per-adapter throttle floor (Claude and
Antigravity `5m`, Codex shares the global `30s`). `--json` emits the snapshot array; when
backoff is active the wrapper `{snapshots, backoff}` object is emitted
instead.

Claude keeps the canonical aggregate `5h` and `weekly` rows and projects each
valid typed upstream `limits[]` entry as a named `quota/<exact group>` row.
Model-scoped rows append the exact upstream model display identity in text
output; terminal controls are escaped and the visible label is bounded without
normalizing the stored identity. JSON preserves the typed named-quota metadata,
including nullable scope/model ID/surface, reset, `updated_at`, and `stale`.
These percent-only rows never synthesize token counts. A malformed limits block
fails that adapter refresh so the prior complete Claude slice remains visible;
a valid aggregate-only response replaces and removes obsolete named rows.

Antigravity shows one `weekly/<upstream id>` row per weekly limit, read with
`agy usage --json`. When `agy` is missing, signed out or cannot be read, there
is no Antigravity row; the other providers are not affected.
Conversation-local context stays private
hook/notify diagnostic metadata, and cached context rows of earlier releases are
suppressed from text and JSON output. `--window quota` selects named account
rows; opaque IDs such as `weekly` are not aliases for the fixed `weekly` window.
`--window context` remains accepted for compatibility and returns no Usage rows.

## resources

```
projmux resources
```

Opens the native, read-only Resource Inspector. It samples only while this
interactive process is alive, paints `warming` immediately, then refreshes at
a non-overlapping two-second cadence. Right or Enter drills Project → Window →
Pane → Pane detail; Left returns (and is a no-op at the root), while Esc closes
the popup at every depth. Search matches the current scope's display name and
stable tmux id. Tab cycles CPU, Memory, and Name sorting; Ctrl-R requests an
immediate refresh. A plain `r` remains search input.

CPU list values are host-capacity share; pane detail also shows
core-equivalent CPU. Project and window rows count panes, while pane rows count
the attributed processes. Pane rows and detail share the resolved pane identity
and label the tmux current command, PID/SID, pane id, and TTY separately. Memory
is explicitly an RSS sum (shared pages can be counted more than once) plus its
host ratio. Concrete projects and `No project match` are the only project
drill-down groups; non-drillable `Other / unattributed` remains explicit.
Defensive ambiguous attribution stays in its stable internal bucket, is
included in Attributed totals, and appears only as a bounded CPU/RSS/pane
diagnostic rather than a project row. Warming, partial, unavailable, unknown,
and overage states also remain explicit. No process
command list, mutation, history, graph, daemon, or persistence
telemetry is created. Linux/tmux provides attribution; unsupported platforms
show an unavailable reason rather than zero metrics.

Only Resource Inspector anomalies (`unavailable`, `partial`, `stale`, closed
collection-stage errors, and scan-budget exhaustion) enter the private bounded
operations journal. Identical persistent anomalies are transition-coalesced;
healthy periodic samples and refreshes emit zero records. These records contain
no CPU/RSS values, PID/process detail, project/tmux identity, path/title/command,
or arbitrary error/status text. `diagnostics report` includes only error-level
closed resource outcomes; local-only partial/stale info rows are omitted.

This is distinct from `projmux internal status resources`, which remains the short
host-only statusbar renderer.

## internal status

Per-segment status-bar renderers. All are silent on failure — the
tmux status interval polls them and must never produce a stack trace.

```
projmux internal status git    [path]
projmux internal status usage  [--max-width N] [--force|-f]
projmux internal status notify [--max-width N]
projmux internal status resources
```

- `git` — `#[bold,fg=colour16,bg=colour45] <branch> <state> #[default]` for
  the pane's `pane_current_path` (or the supplied path). Empty when not in a
  repo. `<state>` is omitted when clean, otherwise it may include `*` for
  local changes, `+N` staged entries, and `↑N`/`↓N` ahead/behind counts, with
  compact per-token colors in tmux output.
- `usage` — HUD-style provider blocks containing only official `5h` and
  `weekly` windows from Claude and Codex; named quotas and context never
  consume status width. Claude typed `limits[]`
  named/model rows are likewise excluded, so only its aggregate `5h` and
  `weekly` rows reach the status line. Narrow tiers keep one primary window per
  provider (`5h`, otherwise `weekly`) before hard truncation.
  Triggers an opportunistic, throttled refresh (per-adapter
  throttle, `30s` floor) so a stale cache self-heals.
- `notify` — newest-first HUD block with project, state, optional agent, text,
  age, and `+<extras>`. Window/pane ids remain routable metadata but are not
  displayed in the compact HUD. Degrades through width tiers; default
  `--max-width` is `200` runes.
- `resources` — macOS/Linux/WSL aggregate `CPU N%  MEM N%`. Linux uses
  `/proc/stat` and `/proc/meminfo`; macOS uses native Mach host statistics.
  CPU needs two invocations to establish a delta and renders `--` for the first
  sample. CPU independently warns at 70–89% and becomes bold critical at 90% or
  above; memory independently warns at 75–89% and becomes bold critical at 90%
  or above. Normal and unavailable values use the secondary status-text role.
  These values are host-scoped rather than pane/window/project/session
  attribution. WSL reports the Linux guest/VM view. Unsupported platforms and
  unreadable system metrics produce no error output.

## internal statusbar

```
projmux internal statusbar click <range-id> [--socket <s>] [--client <tty>]
                                            [--mouse-x N] [--mouse-y N]
projmux internal statusbar usage-refresh
```

Click/keyboard dispatcher for the two-line status bar. Implemented range ids:
`session pwd git resources usage notify settings`. Window-list clicks on
row 1 are handled natively by the binding (`if-shell -F` on the bare `window`
range runs `select-window -t =`); if a `window|<idx>` token reaches the
dispatcher it selects `:<idx>`, and a bare `window` token is a no-op. The
empty range and unknown range ids are no-ops. The binding passes only
`#{mouse_status_range}` and `#{client_tty}`; `--mouse-window <v>` is accepted
for compatibility with bindings from older releases and ignored. `session`
opens the existing-session popup; `pwd` shows the current pane path in a
native-framed display-only popup; `git` opens the project switcher popup;
`settings` toggles the settings popup for the tmux client; `usage` opens the
detailed cached account-usage popup. Legacy context rows are suppressed and
named quotas retain exact identity/reset/freshness values. Claude model-scoped
rows distinguish the exact group and model display identity with bounded,
terminal-safe labels; JSON retains their full typed metadata. `USED`, `LIMIT`,
and `LEFT` appear together only when at least one displayed row has real
absolute counts; percent-only datasets omit those columns rather than
synthesizing counts.
`notify` focuses and acks the newest actionable queue target. The internal `usage-refresh` shortcut entry point
runs the same throttled, per-adapter collection policy as `internal status usage` and
then reopens the display-only usage popup from cache.
`MouseDown1Status` errors are
swallowed and surfaced as `display-message` toasts so a transient
failure does not raise a tmux error popup. See [statusbar.md](statusbar.md).

## attention

```
projmux attention toggle [pane]
projmux attention clear  [pane]
projmux attention arm    [pane]
projmux attention list   [--json] [--all]
projmux attention window [window] [style]
```

Toggles the `✳` pane title prefix and the `@projmux_attention_state` pane
option. `toggle` flips between cleared and `reply`; `clear` always
clears; `arm` sets a pre-reply armed state used by the AI flow. The
optional pane is the exact pane invoking the command: when it is omitted,
Projmux requires inherited `$TMUX` plus an exact `$TMUX_PANE=%N` and verifies
that same pane with a targeted tmux read before changing attention state. From
outside tmux, or when that evidence is missing, malformed, or stale, pass an
explicit pane target instead; the command fails without writing attention
state. Explicit targets used by generated focus hooks keep their existing
meaning.
producer side pushes the matching entry into the notify queue when the pane
has an associated AI agent option; clearing attention does not ack the queue
row (manual toggles on shell panes do not push). `list` reads `tmux list-panes -a` and shows live pane
attention state without reading or mutating the notify queue; by default
it shows panes with an attention option or title marker, and `--all`
includes every pane. `window` renders the status-bar window badge for the
supplied window.

## Agent creation and hook ingress

```
projmux create agent --provider <claude|codex|antigravity> [--project <ref>] [--window <ref>]... [--create-window] [--placement right|down] ...
projmux create pane [--project <ref>] [--window <ref>]... [--create-window] [--placement right|down] ...
projmux config edit [--get|--set <mode>]
projmux agent status [get [<agent-ref>] | set <unknown|idle|in_progress|approval_required|input_required|response_complete> [<agent-ref>]] [--agent <ref>]
projmux agent topic get|clear [<agent-ref>] [--agent <ref>]
projmux agent topic set <text> [<agent-ref>] [--agent <ref>]
projmux agent capabilities [<agent-ref> | --provider <codex|claude|antigravity>] [-o json]
projmux agent models [--provider claude] [-o json]
projmux internal agent-hook watch-title [pane]
projmux internal agent-hook ingest codex-hook [--pane <pane_uid|pane_id>] < payload.json
projmux internal agent-hook ingest claude-hook [--pane <pane_uid|pane_id>] < payload.json
projmux internal agent-hook ingest antigravity-hook [--event <PreInvocation|PostInvocation|PostToolUse|Stop>] [--pane <pane_uid|pane_id>] < payload.json
projmux internal agent-hook ingest bell --pane <pane_id>
projmux diagnostics agent-hook [--tail N] [--json] [--path]
projmux agent integrate codex [--dry-run] [--remove]
projmux agent integrate claude [--dry-run] [--remove]
projmux agent integrate antigravity [--dry-run] [--remove]
projmux agent integrate tmux-bell [--dry-run] [--remove]
```

These routes manage the Agent lifecycle and the per-pane state machine that drives
the `attention` badge, the `notify` queue producer, and the desktop
notifier. `status set waiting` is the trigger that flips a pane to the
reply-ready state — that transition pushes an `ai:<session>:<pane>`
entry into the notify queue.
Use `projmux diagnostics agent-hook` for the bounded ingest journal.
The durable semantic status badge is stored separately in
`@projmux_ai_badge_kind` as `approval_required`, `input_required`,
`response_complete`, `in_progress`, or unset. The live status surfaces color
those values with action-required amber-orange, success green, and progress
yellow respectively. That palette is independent from notify queue
`--severity` and from OS desktop notification urgency; a critical approval row
can still render a non-red action-required status badge.

`create agent --provider ...` selects a provider without changing the saved
default. Concrete provider invocations create a new Agent and a new managed
Pane every time; existing managed AI panes in the same project/session are
not selected or reused, and rebinding an existing conversation is `agent
resume`, a different verb. The scope of the new resources follows
[Create scope](#create-scope).

The managed Pane is named `<agent-name>-pane`. With an explicit `--name
reviewer` that is `reviewer-pane`; with no `--name` the Agent's own name is its
exact full UID, so the Pane is `<agent-uid>-pane` -- readable as *that Agent's
pane*, and still never the Pane's own UID. A launcher no longer has to issue a
follow-up `rename pane` to get that spelling, and one that still does gets a
successful no-op. Two consequences are worth knowing:

- If `<agent-name>-pane` is already used by another Pane anywhere in the same
  Project or ControlSession, the create refuses with exit code 2 and zero
  Registry, tmux, and provider writes. No suffix is invented.
- An Agent name may be the full 128 bytes a name allows, which would make the
  derived Pane name 133 bytes and invalid. That single case falls back to the
  ordinary automatic Pane name -- the Pane's exact full UID -- rather than
  refusing a create that works today.

`rename pane` remains unrestricted on a managed Pane, and renaming the Agent
afterwards does not move the Pane name. The provider picker remains available through
`internal agent-pane picker`. Arguments after `--` are extra arguments appended to
the resolved `claude`, `codex`, or `agy` executable inside the managed wrapper;
projmux still sets the context directory, tmux title, AI pane metadata, and
split layout.

A prompted Codex create — provider `codex` with exactly one non-empty payload
operand — requires native authority. If the app-server endpoint is not ready or
attachable, if `--add-dir` roots cannot be negotiated, or if the selector
resolves several Windows, the create refuses with zero Registry and zero tmux
mutations instead of silently producing a plain-CLI Agent with no native turn
control. `--interactive-only` is the one public spelling that asks for that
plain Agent on purpose; it is Codex-only and equivalent on `create agent
--provider codex` and the `create codex` shortcut. Empty-prompt creates,
multi-operand payloads, `agent resume`, Claude, and Antigravity are unaffected.
See [Codex Native-Required Create Migration](codex-native-required-migration.md).

An Agent can be given named instructions: `create agent --provider claude
--instructions <name>` (and `create claude --instructions <name>`) appends the
stored content to the new session's system prompt through Claude's
`--append-system-prompt-file`; it never replaces the system prompt, so Claude
Code's own tool instructions stay. Manage the files with `projmux instructions
list|show|edit|set|delete` (`edit` opens `$EDITOR`, then `$VISUAL`; `set
<name> --file <path>` or `-` writes without an editor). The files are
`<config dir>/personas/<name>.md` (by default
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/personas/`), with a 64 KiB limit.
The directory keeps its older name; no `instructions/` directory is created.
The older command and flag names are listed under
[Deprecated instruction spellings](#deprecated-instruction-spellings).
`delete` refuses, with exit 2
and `profile-instructions-in-use`, instructions that a stored
[profile](configuration.md#agent-profiles) names -- valid or not -- lists
each such profile, and deletes nothing; change or delete those profiles
first. Instructions no profile names delete as before.

The content is copied when an Agent starts: create copies it to the existing
content-addressed snapshot `<state dir>/personas/sha256-<hex>.md`, passes only
that path on the Claude command line, and records the existing
`projmux.io/persona` and `projmux.io/persona-digest` keys on the Agent; the
keys, too, keep their older name. `agent resume`,
`agent relaunch`, Continue/topology replay, and a resume-picker create compare
the current content of the instructions the Agent's
[settings layers](#settings-layers) name with the recorded digest: when the
file was edited, or the layers name other instructions, they pass a snapshot
of the current content, record its digest and
`projmux.io/system-prompt-snapshot=off`, and the Claude launch passes
`--system-prompt-snapshot off`; when nothing changed they pass the recorded
snapshot again. Instructions that cannot be read now keep the recorded
snapshot, with one `persona-unavailable` line (on stderr for `agent resume`,
among the replay notices for Continue; a resume-picker create, which already
discloses what of the inherited snapshot it cannot re-pass, adds no line).
An Agent with the old keys and snapshot resumes
without migration. If the snapshot is gone, resume proceeds without the
instructions and discloses one `persona-unavailable` line (on stderr for
`agent resume`, among the replay notices for Continue). Missing, oversized,
or badly named files refuse with the stable `persona-not-found`,
`persona-too-large`, or `persona-name-invalid` reason and write no Registry,
tmux, or snapshot state.

A Codex Agent can be given named instructions directly or through a Profile
on creation
(`create agent --provider codex --instructions <name> -- <prompt>`, or
`create codex --instructions <name> -- <prompt>`). This lane opens a thread of
its own. The assembled common guidance, user additions, named role instructions,
Project instructions and link rules travel privately as `baseInstructions`, never
as prompt text on a process command line. The Agent records its named instruction
recipe and the digest of the last confirmed managed composition. See the lifecycle
contract below.

### Managed Codex base instructions

Native Codex process and tmux creation sends the current managed composition as
its entire base, excluding Codex's built-in base. Resume and relaunch rebuild that
composition while preserving the same Agent, thread and conversation history.
Running turns do not reload guidance. Claude's instruction delivery is unchanged.

If any managed component cannot be read or composed, the whole last confirmed
managed snapshot is used and `settingsApplication` marks the instruction components
`not-applied` with reason `managed-base-not-refreshed`. A first application with no
confirmed managed snapshot, such as every fresh create, refuses with
`codex-managed-base-unavailable`; it never falls back to Codex defaults.
Preparing or writing a snapshot does not confirm provider delivery. The annotations
`projmux.io/codex-managed-base-digest`, `projmux.io/codex-managed-base-mode` and
`projmux.io/codex-managed-base-status` record the confirmed managed recipe, creation
mode, and delivery limitation. They contain no instruction text.

Codex 0.163.0 applies a resume base override when loading an unloaded thread. It
ignores that override when the thread is already loaded. Dedicated process resumes
use a fresh app server. A shared tmux app server can retain a thread through another
subscriber; even a preceding loaded-list read cannot exclude a concurrent load.
Shared-thread base application remains unconfirmed and is disclosed as not refreshed.
Projmux does not stop the daemon or evict other subscribers to force an update.

Threads created by older Projmux versions have historical developer instructions.
They remain in the history: resume's `developerInstructions` and config overrides
do not replace them. A changed managed recipe on such a legacy thread appends one
superseding current managed developer context through `thread/inject_items`, without
starting a user turn or deleting history. A new managed-base Agent does not receive
this compatibility append on every restart. This proves context delivery, not the
model's resolution of conflicting historical instructions.

If transmission is refused, fallback resumes the same thread with its confirmed
previous managed base only after this connection's subscription is removed and the
thread is witnessed unloaded. Unknown transport outcomes, failed fallback, or another
subscriber preventing retirement remain explicit failures; no fresh thread is used.
The previous confirmed recipe is retained rather than recording the attempted one.

A successful app-server response witnesses the requested delivery. It does not prove
model behavior. Rollout `session_meta.base_instructions` can retain the original base
even after a resume override; that record is not proof of the next request's base.

The plain tmux lane, including promptless and `--interactive-only` creation,
keeps its existing control and fanout behavior. It passes only the content-addressed
snapshot path through Codex's `model_instructions_file` configuration. The snapshot
is validated before launch; its private body never reaches argv. Common guidance
off still allows role and Project instructions, and an entirely empty managed
composition explicitly replaces the provider base with an empty composition.
The plain preparation precedes UID allocation, so it omits the native lane's
Agent identity paragraph. `base-file-requested` distinguishes this transport
from a confirmed app-server base response: it records mode `base` to avoid legacy
context injection, but does not promote the file to the confirmed fallback digest.
A later failure before any confirmed native application explicitly refuses.
Other providers retain their existing instruction guards.

An existing Claude Agent's named instructions are changed with
`projmux agent relaunch <agent-ref> --instructions <name>` and removed with
`--instructions none`, both described below. A change of instructions after the
conversation started records `projmux.io/system-prompt-snapshot=off`. The key
is sticky and makes every later resume of that Agent pass
`--system-prompt-snapshot off`: Claude records the system prompt of a
conversation's first request and replays that record on resume, so without it
instructions given after the conversation started would be ignored on the next
resume. In steady state that costs little: each resume re-creates a
byte-identical system prompt, so the prompt cache still hits and the extra cost
is a few dozen cache-creation tokens per resume (measured +4 to +45); after the
environment context in the system prompt changes (date, git state, CLAUDE.md),
the first resume can re-cache the prompt prefix once.

A Claude Agent created with `--effort <level>` records it as `projmux.io/effort`
on the Agent, because Claude does not restore a conversation's effort on
resume. Every resume passes it again as `--effort <level>`: `agent resume`,
Continue/topology replay, and the restart of `agent relaunch`. A recorded
value that is not one of `low`, `medium`, `high`, `xhigh`, or `max` is
skipped, the resume still proceeds, and one `effort-invalid` line is disclosed
where a `persona-unavailable` line would be. The model given with `--model`
(or filled in by a profile) is recorded as `projmux.io/model`, exactly as it
was passed, but never passed again: Claude restores the conversation's model
itself on resume, and passing the create-time model would override a `/model`
switch made in the session. The record is the requested model, not
necessarily the one the provider runs now. A create without `--model` records
no model.

`projmux agent resume <ref> [--model <model>] [--effort <level>]` resumes an
Offline or Failed Claude or Codex Agent on the same UID and conversation with
another model or effort. `--model` is passed on that launch only and recorded
as `projmux.io/model`; the provider's conversation keeps the model on later
resumes, which do not pass it again. `--effort` is recorded as
`projmux.io/effort`, so later plain resumes pass it again. Both are recorded in
the resume's own transaction, so a resume that fails rolls back and records
neither. A resume without `--model` leaves a recorded model as it was. On a
Codex Agent the native resume also applies the model and effort it launches
with to the thread, together with the profile's sandbox and approval, so the
thread's next turns -- started by projmux or typed in the TUI -- run with them
(see `agent relaunch` below). Both flags take create's values and refusals: any
other provider and an invalid model or effort are
refused before anything changes (`nothing was changed`).

`projmux agent relaunch <agent-ref> [--profile <name>|none] [--instructions
<name>|none] [--model <model>] [--effort <level>] [--reset <item>[,...]|all]
[--project <ref>] [--window <ref>] [--host tmux|process] [--detach] [--yes]
[--dry-run] [--socket <name> | --socket-path <absolute>] [-o json]` restarts one
existing Claude, Codex or process Antigravity Agent on the same UID and the same provider conversation
with other settings, all in one restart. Same-host process Agents keep
their Pane UID as well and use a fresh generation. Its lifetime follows
`config agent-host` when neither `--detach` nor `--host` is given: with `tmux`
(or unset) it is foreground-owned, and with `process` it detaches as `--detach`
does, except that a Running Agent with nothing to change reports `unchanged` and
is left alone. `--detach=false` keeps it in the foreground. A tmux Agent stays in
tmux with either default.
`--detach` applies to process destinations, including `--host process`, and
explicitly restarts even with unchanged settings or an already detached owner.
It returns exit 0 after exact startup or a child-free claim handshake under an
independent new owner; later provider exit is read from termination records.

On the same process host, Claude without `-- <prompt>` freezes the resolved
recipe and waits without a child. Foreground mode waits for first input;
`--detach` returns `foreground=detached claim=waiting`. First peer input starts
that frozen recipe on the same conversation. `agent stop` releases the exact
claim without fake Wait before birth, or waits for actual provider Wait after
birth. A Claude host transfer to process requires a nonempty prompt, including
dry-run. Codex and Antigravity can reattach without a prompt and send no synthetic turn.
Antigravity loads the recorded ACP session and applies the model and effort.
Instructions accompany the first input. The provider can still reject settings
after the old process stops; correct any incompatible profile and use
`agent resume <agent-ref> --detach` rather than replaying rejected options.
Same-host `--dry-run` needs no prompt. Giving a prompt explicitly restarts a
Running process Agent even when its launch settings are unchanged; use
`agent turn start` to send a turn while keeping the current provider.

In the foreground, the caller keeps stdin open for the Agent's lifetime;
EOF, INT, or TERM stops only the new owned provider. Detached ownership survives
caller EOF, HUP, and exit, within the existing cgroup and PID namespace lifetime.
Reboot, logout, or termination of the whole service/cgroup or PID namespace,
including temporary Codex sandbox native tool namespaces, are not guaranteed.
The old child must have an actual durable supervisor Wait and its owner must
retire before the new child starts. Self-target, unconfirmed busy
restarts, and unsupported tmux destinations with `--detach` are refused before
Stop; dry-run changes nothing.
Process Codex resumes the recorded thread through a new dedicated app server.
It sends no settings probe to the old writer. The existing resume barrier checks
the new writer's model, effort, approval and sandbox, using
`thread/settings/update` and another `thread/resume` when needed. If the
provider refuses an active writer (`-32600`), the error retains that refusal and prints the exact recovery
command. The recorded conversation and previous launch settings remain intact.

Claude process launches receive the new composite instructions file together
with `--system-prompt-snapshot off` when the instructions change. A failure
preserves the recorded conversation and restores the previous launch settings;
the printed recovery command includes the requested settings and first prompt. If
owned-child retirement or recipe restoration is still unconfirmed, the error
first gives an exact `describe agent` command. Relaunch remains refused until
exact Wait evidence makes the Agent Offline; the recovery command is conditional
on that retirement.

It is the one way to change an Agent's
[settings layers](#settings-layers):

- `--profile <name>` switches the Agent to that profile (`none`: to no
  profile). A switch clears every override: the instructions, model, and
  effort take the new profile's values (none where it sets none), its
  permissions apply, and only the overrides given with it (`--instructions`,
  `--model`, `--effort`) are overrides again. The profile is recorded with
  `projmux.io/profile-source=relaunch`. Naming the profile the Agent already
  has is no switch: its overrides stay. This is how an Agent created before
  profiles, or created without one, gets a profile; a `role` label is read
  only when an Agent is created, never by a relaunch.
- `--instructions <name>` overrides the instructions (`none`: explicitly no
  instructions), `--model` and `--effort` override the model and the effort.
- `--reset <item>[,...]` removes the override of `instructions`, `model`, or
  `effort` (`all`: of every item), so the item takes the profile's current
  value again, or none where the profile sets none or there is no profile. A
  model left without a value is not passed and its recorded value is removed.
  Giving an item a value and resetting it in the same command is a usage
  error.

Without `--detach` or any of these settings flags, it restarts the Agent with
the settings its layers resolve
to now -- after a profile edit, for example -- and reports `unchanged` when
they are what the Agent runs already. A Running Agent's managed
Pane is closed through `delete pane`, and the Agent is brought back through the
`agent resume` rebind with the overrides (outcome `restarted`, with the new
Pane in `newPaneUID`); an Offline or Failed Agent is only resumed (outcome
`resumed`). The new Pane carries the closed Pane's name unless that name was
its own uid; when the name cannot be carried (another Pane took it), the new
Pane keeps its automatic name and stderr says why in one `projmux: agent/<name>
new Pane keeps an automatic name: <reason>` line. An Offline or Failed Agent,
here and on `agent resume`, carries the name of its old Pane row instead; when
no such row is left -- `delete pane` removed it -- the new Pane is named
`<agent-name>-pane`, as `create agent` names it. That name falls back to the
automatic one the same way: with the same stderr line when another resource
holds it, and silently when it is too long to be a name. A name given with
`rename pane` is not remembered once its row is gone. The settings are recorded by the rebind transaction -- the profile,
`projmux.io/model`, `projmux.io/effort`, the instructions, and their sources --
so a failed launch records none of them; later plain resumes pass the effort
again but not the model. Nothing is written before the stop. On a Codex Agent the model and effort ride the
native resume as `-m <model>` and `-c model_reasoning_effort=<level>`, and the
native resume applies them, with the profile's sandbox and approval, to the
thread itself: the TUI flags alone change nothing, because the shared Codex
app server keeps the thread loaded and the thread keeps the settings it runs
with on `thread/resume`. When the thread's answer differs from what the launch
runs with, the resume sends the experimental `thread/settings/update` request
on the same connection and reads the thread again, so its next turns --
started by projmux or typed in the TUI -- run with the new model, effort,
sandbox, and approval. A thread that still reports others fails the resume,
which rolls back.

The refusals all happen before any Registry, tmux, or Pane change, ending with
`nothing was changed`: a provider other than Claude or Codex
(`relaunch-provider-unsupported`); an invalid model or effort (create's
refusal); an Agent with no stored conversation, one that is not Running,
Offline, or Failed, or one whose final resume would be refused (a Codex thread
with no durable endpoint included) (`relaunch-no-conversation`); the Agent
whose managed Pane the command runs in (`relaunch-self-target`) -- an
environment inherited from that Pane is not enough on its own, the command must
be one of that Pane's processes, and when that cannot be determined the refusal
says so; and a Running Agent whose interaction is not `idle` or
`response_complete` -- `unknown` included -- without `--yes`
(`relaunch-agent-busy`). A change to the layers
adds its own: a profile that does not exist or that `profile list` marks
invalid (the store's reason, such as `profile-not-found`) or that names another
provider (`profile-provider-mismatch`); instructions that cannot be read
(`persona-not-found`), named or brought by a profile or a reset; on a Codex
Agent, a profile switch that
would leave the thread on the old profile's sandbox or approval, because the
new profile sets none where the old one set one or cannot be read
(`relaunch-codex-permissions-kept`: a Codex resume can set a sandbox or an
approval but not remove one). A Codex switch to a profile with the same
instructions and both permissions, and any model or effort, is allowed, and
the new sandbox and approval apply to the thread. Before it stops a Running
Codex Agent, the relaunch sends its thread a `thread/settings/update` that
changes nothing, and refuses when the Codex app server does not take it
(`relaunch-codex-settings-unsupported`): the resume after the stop could not
apply the new settings.
Outside tmux the stop needs `--socket <name>` or `--socket-path <absolute>`,
exactly as `delete pane` does. Without `--detach`, a Running Agent without
`--model` whose
settings, `--effort` included, resolve to exactly what it was launched with,
whose agent guidance and Project label link rules are the ones it recorded,
and whose `--profile`, `--instructions`, or `--reset` changes no recorded value,
source, or profile, reports `unchanged` and restarts nothing; `--model` always restarts, because the
recorded model is the last one requested, not necessarily the one the provider
runs now (a `/model` switch in the session is not observed). `--dry-run` changes nothing and
reports `would-restart` or `would-resume`.

`-o json` prints exactly one object with `action` (`relaunch`), `dryRun`,
`outcome` (`unchanged`, `restarted`, `resumed`, `would-restart`, or
`would-resume`), `agentUID`, `agentName`, `provider`, `phase`, `interaction`,
`paneUID`, `newPaneUID`, `currentEffort` (the recorded effort),
`currentModel` (the recorded model, the last one requested), `newEffort`
(the requested effort; empty when only `--model` is given, and the recorded
effort carries on), `newModel`, `restart`, `confirmationRequired`,
`unchanged`, `currentSettings` and `newSettings` (the settings as the Agent
recorded them and as the relaunch runs them: `profile` with `name`, `digest`,
and `source`, and `instructions`, `model`, and `effort` each with `value`,
`source` -- empty when not known -- `profileValue`, and `override`), and
`relaunchReasons` (why the relaunch would launch something other than what the
Agent recorded, in this order: `profile-changed`, `instructions-changed`,
`instructions-content-changed`, `model-changed`, `effort-changed`,
`guidance-changed` (the current agent guidance digest differs from the
recorded `projmux.io/agent-guidance-digest`: guidance added, edited, or turned
off), `link-rules-changed` (the Project's current label link rules digest
differs from the recorded `projmux.io/project-link-rules-digest`); empty when
it would not. The last two are Claude only, since only a Claude resume
passes the current guidance and rules -- a Codex thread keeps the ones it
was created with -- and change no setting); the empty string fields before
`currentSettings` are omitted. A switched profile, overridden or reset items,
and their sources show on the `newSettings` side. Without `-o json` the output
of the stop and the resume is followed by one result line, which also names
the profile and the instructions when their names change (`profile=role
instructions=lead`, `none` for none).

If closing the managed Pane reports an error, the command checks whether that
Pane is still alive: if it is, the old session keeps running and the command
fails with the Registry unchanged; if it is already closed, the resume proceeds
with a warning on stderr; if it cannot tell, stderr prints the same
`projmux agent relaunch` command to re-run. If the resume fails after the stop,
the Agent stays Offline with its previous settings and stderr prints the
`projmux agent resume uid:<agent> --project uid:<project> --window
uid:<window> --model <model> --effort <level>` command, with the flags that
were given, that finishes the job; after `--profile`, `--instructions`, or
`--reset`, which `agent resume` cannot carry, it prints the same
`projmux agent relaunch` command instead, which only resumes the Offline Agent.
When the resume failed because a Codex thread did not take the new settings,
the same flags would fail the same way, so it prints a plain
`projmux agent resume uid:<agent> --project uid:<project> --window
uid:<window>`, which resumes the Agent with its previous settings.

A Claude conversation opened from the resume picker creates a new Agent, and
when Agents in the Registry already record that conversation (in any Project or
Window, live or not) the new Agent inherits their launch values: the named
instructions and their snapshot (`projmux.io/persona`, `projmux.io/persona-digest`), the
system prompt snapshot mode (`projmux.io/system-prompt-snapshot`), and the
effort (`projmux.io/effort`). It launches with them and records them, so its own
later resumes behave like theirs; a snapshot that is gone or an effort Claude
would not take is disclosed with `persona-unavailable` or `effort-invalid`, as
on `agent resume`. Inheritance happens only when every such Agent records the
same values; if they disagree, nothing is inherited and one
`launch-values-ambiguous` notice names them. The creator, topic, and
labels of those Agents are never inherited, and they keep their conversation
and annotations. A Codex picker selection inherits the two stored
instruction keys under the same agreement rule and nothing else -- the snapshot mode and the effort
are Claude launch options -- and it changes no argv, because the thread
already carries the instructions. Antigravity picker selections inherit nothing.

### Deprecated instruction spellings

These spellings are no longer in `projmux help`, in any route's help listing or
synopsis, or in the [CLI reference](cli.md). Each still runs with the stdout,
`-o json`, exit code, and reason tokens it had and still answers `--help`; it
adds one line on stderr that names its replacement:

```text
projmux: persona list is deprecated; use `projmux instructions list` instead.
```

None is scheduled for removal in this release.

| Deprecated | Use |
| --- | --- |
| `projmux persona list\|show\|edit\|set\|delete` | `projmux instructions list\|show\|edit\|set\|delete` |
| `--persona <name>` on `create agent`, `create claude`, and `create codex` | `--instructions <name>` |
| `projmux agent instructions attach <agent-ref> <name>`, `projmux agent persona attach <agent-ref> <persona>` | `projmux agent relaunch <agent-ref> --instructions <name>` |
| `projmux agent instructions detach <agent-ref>`, `projmux agent persona detach <agent-ref>` | `projmux agent relaunch <agent-ref> --instructions none` |

`projmux persona` and `--persona` read and write the same files and record
the same keys as `projmux instructions` and `--instructions`; their output says
`persona` where the replacement says `instructions`. A create given both
`--instructions` and `--persona` is refused.

An attach (`projmux agent instructions attach <agent-ref> <name>`) or a detach
(`projmux agent instructions detach <agent-ref>`, both with `[--project <ref>]
[--window <ref>] [--yes] [--dry-run] [-o json]`) is the relaunch in the table
above, recorded with the source `attach` and printed in the attach's own output: the same
restart, the same [settings layers](#settings-layers), and the same launch.
`agent persona attach|detach` is the same command and says `persona` where
`agent instructions attach|detach` says `instructions`. Both names operate on
the same Agent keys, snapshot, and digest. The Agent keeps its uid and provider
conversation. A Running Agent's managed Pane is closed through
`delete pane`, which leaves it Offline, and the Agent is resumed through the
same rebind `agent resume` uses, on a new managed Pane; an Offline or Failed
Agent is only resumed. Before that the command writes the snapshot and records
`projmux.io/persona`, `projmux.io/persona-digest`, and
`projmux.io/system-prompt-snapshot=off` in one Registry change (detach removes
the first two). A Running Agent whose interaction is not `idle` or
`response_complete` -- `unknown` included -- is refused with
`persona-agent-busy` unless `--yes` confirms cutting its turn, and `--dry-run`
(`-o json` for scripts) reports the target, its interaction, the current and
new instructions, and whether that confirmation is required without changing
anything. The Agent whose managed Pane the command runs in is refused with
`persona-self-target`: an environment inherited from that Pane is not enough on
its own, the command must be one of that Pane's processes, and when that cannot
be determined the refusal says so. An Agent with no stored conversation is
refused with `persona-no-conversation`. Attaching the instructions an Agent already runs with,
same name and same content digest, with the snapshot mode off, reports
`unchanged` and restarts nothing, unless the Agent's other settings resolve to
something else (a profile edit, for example); after the instructions file is
edited the digest differs and the attach restarts with the new snapshot. Unlike
`agent relaunch`, which writes nothing before the stop, an attach records the
instructions before it, so a plain `agent resume` finishes an attach whose
resume failed. Outside tmux the stop needs `--socket <name>` or
`--socket-path <absolute>`, exactly as `delete pane` does. Refusals leave no
snapshot, Registry, or Pane change. If the resume fails after the stop, the
Agent stays Offline with its new annotations and stderr prints the
`projmux agent resume uid:<agent> --project uid:<project> --window uid:<window>`
command that finishes the job with the instructions. If closing the managed Pane
reports an error, the command checks whether that Pane is still alive: if it
is, the previous annotations are restored; if it is already closed, the new
annotations are kept and the resume proceeds with a warning on stderr (a failed
resume prints the recovery command above); if it cannot tell, the previous
annotations are restored and stderr prints the command to re-run.

### Agent profiles at create

`create agent --profile <name>` (and the provider shortcuts) starts the Agent
from a [profile](configuration.md#agent-profiles). Without `--profile`, a
`--label role=<role>` selects the one profile whose `roles` lists that role; a
role no profile lists selects none. A role that several profiles list
(`profile-role-claimed`) refuses the create: remove the role from all but one
of the listed profiles, or pass `--profile none`. A role whose one listing
profile is invalid (`profile-role-profile-invalid`, naming the profile and its
own reason) refuses too, rather than create the Agent without that profile's
permissions: fix the profile, or pass `--profile none`. `--profile none`
applies no profile and does no role mapping. The label is read only at
creation. A profile that is missing, or that `profile list` marks invalid --
including `profile-role-claimed` -- refuses the create with exit 2 and its
reason token, whether it is named with `--profile` or selected by a role.

A profile that names a `provider` applies only to Agents of that provider. Any
other provider refuses the create with exit 2 (`profile-provider-mismatch`,
naming both providers) before anything is written or launched, on every lane:
`create agent --provider <p>`, the `create <provider>` shortcuts, a role label,
and a create from the UI. A profile without `provider` applies to every
provider.

`create agent` may omit `--provider` when the profile it selects -- by
`--profile` or by a role label -- names one; the Agent is then created with
that provider, exactly as if `--provider` had spelled it. With a profile
`reviewer` that sets `provider = "codex"`:

```sh
projmux create agent --profile reviewer --project alpha --window main -- "review the diff"
```

An explicit `--provider` still wins and is still refused when it differs from
the profile's. A profile that cannot be resolved refuses with its own reason.
Without a profile, with `--profile none`, or with a profile that names no
provider, `create agent` still requires `--provider`.

An explicit flag wins over the profile item it overlaps: `--instructions` over
`instructions`, `--model` over `model`, `--effort` over `effort`. The profile's instructions go through the same path as
`--instructions` (snapshot and `projmux.io/persona*` annotations, and the same
Codex lane rule), its effort is recorded as `projmux.io/effort`, and its model
as `projmux.io/model`. On
Claude, `allow` and `deny` are passed as `--settings <snapshot>`. Claude does
not get `sandbox` (`claude-sandbox-bash-only`: its sandbox confines only Bash)
or `approval` (`claude-no-matching-permission-mode`).

Codex applies `sandbox` and `approval` on every create and resume lane. A
prompted native create sends them on `thread/start`, and a native resume sends
them on `thread/resume`; a policy mismatch refuses the operation
(`codex-thread-policy-mismatch`). Promptless and `--interactive-only` creates
and CLI resumes pass `-s <sandbox>` and `-a <approval>` before the workspace
and resume arguments. `full-access` is spelled `danger-full-access` for Codex.
The CLI accepts `approval = "on-request"` or `"never"`. It refuses a profile
with `approval = "untrusted"` before launch
(`codex-cli-untrusted-approval-unsupported`); the native lane still accepts it.
Codex does not get `allow` or `deny` (`codex-command-rules-unsupported`),
which remain visible as skipped items. Codex applies Profile `model` and
`effort`. Any other provider refuses a profile with permissions
(`profile-permissions-unsupported-provider`) and skips `model` and `effort`
(`provider-option-unsupported`) except for Antigravity on the process host.

Antigravity process creation uses `agy acp` in the selected working directory.
It applies model and effort via the session options, not command-line flags.
The first user prompt includes enabled Agent guidance and identity, profile
instructions, Project guidance and link rules as user text. This is not a
system prompt. Additional writable roots and permission profiles are refused.
Permission requests and questions wait for `agent approval answer` and `agent
question answer`. Upgrade all readers and writers of a shared Registry before creating an Antigravity
process Agent. Older clients may refuse writes after encountering this record.

The Agent records `projmux.io/profile` and `projmux.io/profile-digest`. The
result names the profile and each item that was not applied, with its reason:
`profile name=<name> digest=<digest>` and `profile-not-applied item=<item>
provider=<provider> reason=<token>` lines after the receipt line, a `profile`
object (`name`, `digest`, `notApplied`) in `-o receipt`, and the same lines on
stderr for the other projections. Items replaced by a flag are disclosed as
`overridden-by-flag`. A create that applies no profile prints exactly what it
printed before.

Every Claude resume of such an Agent -- `agent resume`, Continue/topology
replay, and the resume picker -- re-reads the profile by name, passes its
current rules as `--settings`, and records the new digest. A profile that is
gone or invalid -- including one now marked `profile-role-claimed` -- refuses
the resume (`profile-resume-unavailable`, naming the underlying reason); there is no
resume without its permissions. `agent resume`, `agent relaunch`, and
Continue/topology replay also take the profile's current instructions, model,
and effort for the items the Agent does not override
([settings layers](#settings-layers)); the resume picker resolves the values it
inherits the same way, each an override of the new Agent. A resume
picker selection inherits the profile when every Agent recording the
conversation records the same one, and refuses when they disagree.

A native Codex resume of such an Agent -- `agent resume`, and a resume picker
selection of an app-server thread -- re-reads the profile by name the same
way, sends its current `sandbox` and `approval` on `thread/resume`, and
records the new digest. A thread that is already loaded keeps the policy it
runs with, so a resume whose answer reports another policy is refused
(`codex-thread-policy-mismatch`) and nothing is committed. Continue/topology
replay and a resume picker rollout row resume Codex as `codex resume <id>`,
which cannot carry a policy: when the Agent's profile now sets any permission
they refuse (`profile-resume-unavailable`), and a
profile without permissions resumes as before. An Agent without a profile
sends exactly the request it sent before.

Each of those settings records where it came from, beside its value, so
`describe agent -o json` tells a profile item apart from an override. The
keys are `projmux.io/profile-source`, `projmux.io/instructions-source`,
`projmux.io/model-source`, and `projmux.io/effort-source`; the values keep
their own keys (`projmux.io/profile`, `projmux.io/persona`, `projmux.io/model`,
`projmux.io/effort`), whose meaning does not change.

| Source | Written by |
| --- | --- |
| `flag` | `create agent` (and a UI create) for `--profile`, `--instructions`, `--model`, and `--effort` |
| `role` | `projmux.io/profile-source` only: the profile a `role` label selected |
| `profile` | item sources only: the item the create's profile filled in, or that a resume, a relaunch `--reset`, or a relaunch `--profile` switch put in the profile layer |
| `inherited` | a resume picker selection, for the profile, instructions, and effort it inherited |
| `resume` | `agent resume --model/--effort` |
| `relaunch` | `agent relaunch`: `--profile` (for `projmux.io/profile-source`), `--instructions`, `--model`, and `--effort` |
| `attach` | `projmux.io/instructions-source` only: the deprecated attach and detach ([Deprecated instruction spellings](#deprecated-instruction-spellings)) |

An item source other than `profile` means the value overrides the profile.
After a detach the Agent records `projmux.io/instructions-source=attach`
without `projmux.io/persona`: it was explicitly given no instructions. Every
source is written in the same transaction as its value, so a launch that fails
rolls back both, a restored attach or detach restores both, and a command that
writes no value writes no source. An Agent without a source key recorded its
value before sources were, and the source is unknown. The source keys are not
part of the resume picker's inheritance agreement: Agents that record the same
values with different sources still agree.

<a id="settings-layers"></a>
**Settings layers.** `agent resume`, `agent relaunch`, Continue (the topology
replay that brings a Project's Agents back), and a resume-picker create launch
an Agent with its settings resolved from two layers: an item the Agent overrides keeps the
recorded value, and an item it does not override takes the profile's value as
the profile is now (none when the profile sets none). The items are the
instructions, the model, and the effort; permissions come only from the
profile. So an edit to a profile reaches every Agent that uses it on its next
`agent resume`, plain `agent relaunch`, or Continue, except for the items that
Agent overrides, and each of those launches of one Agent passes the same
model, effort, and instructions:

- The effort is passed on every launch, as before.
- The model is passed only when the resolved model differs from the recorded
  `projmux.io/model` (a profile whose model changed); an unchanged model is not
  passed, so the provider restores the conversation's own, a `/model` switch
  included.
- The instructions are passed as a snapshot of their current content, with
  the system prompt snapshot off, when their name or content changed, as
  described above. Codex rebuilds the managed base at this boundary, with the
  fallback and historical developer compatibility limits described in
  [managed Codex instructions](#managed-codex-base-instructions).

The launch records each value and source it ran with in its own transaction.
An item without a source key predates sources; its layer is decided from its
value: equal to the profile's current value means the profile layer, which the
launch then records as `profile`, and anything else -- a value the profile does
not set, or no value where the profile sets one -- is an override of unknown
source that keeps no source key. An Agent without a profile overrides every
item. So the first resume after the upgrade launches exactly what the Agent
launched before.

A resume-picker create resolves the Agent it records the same way: the
values and the profile it inherits from the Agents that already hold the
conversation are that Agent's record, where each inherited value is an
override (source `inherited`) and an item nothing inherited follows the
profile. Inherited instructions whose file was edited therefore launch as a
snapshot of the new content with the system prompt snapshot off, exactly as
`agent resume` of the new Agent would. No model is inherited, so none is
passed. Which values are inherited, and when holders disagree, is unchanged.

The layers change only through `agent relaunch` (and the deprecated attach and
detach, which run the same restart): `--profile` switches the profile
layer and clears the overrides, `--instructions`, `--model`, and `--effort`
add overrides, and `--reset` removes them. An item with neither a profile nor
an override has no value and no source.

Automation callers get the new pane's handle from `-o pane-id` on the canonical
create routes: `projmux create agent --provider <p> --placement right -o pane-id`
and `projmux create pane --placement right -o pane-id` each print exactly the
managed Pane's `%N` followed by one newline. See
[AI Agent Shortcuts](ai-agent-shortcuts.md) for the shortcut spellings.

Every Projmux split surface produces the same canonical create intent. The
default `ai-split-right/down` binding reads the saved split mode and turns it
into one intent -- a provider Agent, a shell Pane, or one of the two pickers --
and the `Alt-7` picker and the resume picker do the same with what the operator
selected. Only the create route's materializer runs tmux's `split-window`, so a
pane opened from the UI is a Registry resource on the same terms as one asked for
by name, and a failed launch leaves zero Registry and zero tmux mutations. A raw
unmanaged split exists only where you make one yourself.

The resume picker lists the newest deduplicated Claude, Codex, and Antigravity
resume sessions for the current project, with `[+ New Session]` pinned first.
If there are no resume sessions it goes straight to the existing selective
picker. Selecting a row creates a managed Agent whose pane joins that
conversation -- `claude --resume <id>`, `codex resume <id>`, or
`agy --conversation <uuid>`. Rebinding an Agent the Registry already has is
`projmux agent resume`, a different verb that never falls back to a fresh
conversation.

Codex rows come from one source per picker invocation. A healthy app-server is
primary: `thread/list` is paged with opaque cursors, non-archived and explicit
`cli`/`vscode`/`appServer` source filters, provider recency ordering, and exact
cwd/depth filtering. Rows preserve the exact thread id plus provider name,
branch, and runtime status; an unnamed thread uses only its short id, never its
prompt preview. The row suffix displays native or rollout source, confidence,
status, and any closed fallback reason. Unsupported, unavailable, protocol, or
malformed-pagination results discard the native partial result and run the
existing rollout scan once. Selecting a native row resumes that same thread id
through the native lane; selecting a fallback row keeps the current CLI lane.
Claude and Antigravity discovery and launch semantics are unchanged.

`projmux agent review [<agent-ref>]` starts a native Codex review for
uncommitted changes by default. Use exactly one of `--base <branch>`, `--commit
<sha>`, or `--instructions <text>` to choose another review target. The action
is available only when the selected Running Codex Agent still has an exact live
Pane/thread binding and the current app-server supports `review/start`; every
other case reports review as unavailable without changing the Agent. This route
projects only the initial response into interaction status. It does not claim
the later notification-driven completion lifecycle.

Live Antigravity hook resume metadata remains a separate,
high-confidence lane; it is not enumerated from disk by the picker. Within the
picker's disk discovery, source order is the workspace-to-latest-UUID mapping
in `cache/last_conversations.json`, workspace-bearing summarized rows in
`cache/conversation_metadata.json`, then legacy `history.jsonl`. The two cache
sources require a normalized UUID and an exact regular
`conversations/<uuid>.db`; only DB existence and mtime are read. SQLite content,
prompt/transcript text, sidecars, symlinks, and arbitrary paths are never used.
The cache is only the history floor exposed by upstream v1.1.12, not a complete
conversation history. Cache rows have medium confidence and blank turns;
`last_conversations` uses a short UUID title, while metadata uses only a safe
summary. Legacy history is low confidence. Missing/malformed cache, stale
missing-DB mappings, workspace-less metadata, and unknown fields degrade
without failing Claude/Codex or legacy discovery.
`Settings > Global > AI > Enabled providers`, or
`projmux config providers [--enable <id> | --disable <id>]` through the same
writer, controls Claude/Codex/Antigravity launch visibility. Disabled
providers are hidden from the selective picker and from the
default-mode picker. A saved default that later becomes disabled fails clearly
instead of falling back to another agent. Direct
Canonical `create agent --provider <p>` launches and the provider shortcuts also
fail when disabled. If all AI agents are disabled, the selective picker still offers the
plain `shell` split and shows guidance to re-enable Claude/Codex/Antigravity.
While at least one agent is enabled, the selective picker also offers a `resume`
row between the agents and `shell`; it opens the resume session list in the
same popup.
For user-level skill, slash-command, editor, or launcher registrations that
call this contract, see [AI Agent Shortcuts](ai-agent-shortcuts.md).

`ingest codex-hook` is the hook-facing entrypoint for Codex hooks-engine JSON.
It reads one JSON payload from stdin and handles the default Codex hook catalog
`PreToolUse`, `PermissionRequest`, `PostToolUse`, `PreCompact`, `PostCompact`,
`SessionStart`, `UserPromptSubmit`, and `Stop` as exposed by Codex CLI 0.130.0.
It accepts the common Codex hook fields `hook_event_name`/`event_name`,
`thread_id`, `session_id`, `turn_id`, `cwd`, `transcript_path`, `model`,
`tool_name`, nested `tool.name`, `tool_input`, and `input`. `UserPromptSubmit`
marks the matched pane hook-active and moves it to thinking/busy without
pushing a queue entry. `Stop` pushes an info completion row. `PermissionRequest`
pushes a critical approval row with the tool name and concise action summary.
The other Codex events are quiet: they mark the pane hook-active and write
ingest diagnostics, but do not push notify queue entries.
For event names without a specialized notify/state handler, ingest falls back
to quiet/log-only handling. A local catalog entry with `"action": "quiet"`
therefore lets newly discovered events be installed and observed without
creating notification noise; `"notify"` and `"state"` still require a built-in
handler before they can change pane state or push queue rows.
Runtime action overrides from
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-hook-actions.json` take
precedence over catalog `action` during ingest, including known events such as
`Stop` and `PermissionRequest`. These overrides are managed by
`Settings > Notifications > Agent event behavior` and do not change the catalog
`install` field used by `projmux agent integrate codex`. A runtime `notify`
override for a known Codex event without a specialized handler, such as
`PreToolUse` or `PostToolUse`, pushes a short generic in-app row like
`PreToolUse · Bash` with agent/category metadata. Generic rows are
queue/sidebar/statusbar only and
do not dispatch OS desktop notifications, `PROJMUX_NOTIFY_HOOK`, or
`[hooks.send-noti]`.

`ingest claude-hook` is the hook-facing entrypoint for Claude Code hooks. It
reads one JSON payload from stdin and handles the default Claude Code 2.1.140
hook catalog: `PreToolUse`, `PostToolUse`, `PostToolUseFailure`,
`PostToolBatch`, `PermissionDenied`, `Notification`, `UserPromptSubmit`,
`UserPromptExpansion`, `SessionStart`, `Stop`, `StopFailure`,
`SubagentStart`, `SubagentStop`, `PreCompact`, `PostCompact`, `SessionEnd`,
`PermissionRequest`, `Setup`, `TeammateIdle`, `TaskCreated`,
`TaskCompleted`, `Elicitation`, `ElicitationResult`, `ConfigChange`,
`InstructionsLoaded`, `WorktreeCreate`, `WorktreeRemove`, `CwdChanged`, and
`FileChanged`. It uses the same pane matching order as Codex ingest
(`$TMUX_PANE`, payload `cwd`, then cached session id), marks matched panes
hook-active, and writes metadata-bearing notify queue entries only for
reply-ready, input-ready, approval-required, error, and teammate-idle events.
`SubagentStop` and the other lifecycle/tool events are quiet: they mark the
pane hook-active and write ingest diagnostics, but do not push notify queue
entries. `UserPromptSubmit` only moves the pane to thinking/busy and does not
push a queue entry.
Unknown Claude events also fall back to quiet/log-only handling after pane
matching. Catalog `action` is honored for quiet fallback events; notify/state
actions need built-in handlers for event-specific body text and state changes.
Runtime action overrides from
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-hook-actions.json` take
precedence over catalog `action` for known Claude events too; for example a
noisy notify event can be made state-only or quiet without changing installed
Claude hook commands.

`ingest antigravity-hook` is the hook entrypoint for
Antigravity CLI `agy` payloads. Official v1.1.12 hook commands must pass their
event identity explicitly, for example
`projmux internal agent-hook ingest antigravity-hook --event Stop`; the official stdin payload
does not carry an event field. The explicit selector is authoritative, while
payload `eventName` and its legacy aliases remain fallback inputs for existing
manual wiring. `projmux agent integrate antigravity` manages exactly the named
`projmux` entry in `~/.gemini/config/hooks.json`. It never creates or writes
`~/.gemini/antigravity-cli/settings.json` and does not judge its `statusLine`;
only `--remove` also strips a `statusLine` that an older projmux installed
(its command carries `projmux-managed:antigravity-statusline:v1`), and
`projmux config apply` removes that legacy entry on upgrade. It preserves every
other named entry and unknown JSON value, resolves the running projmux
executable to a stable absolute path, and supports `--dry-run` and `--remove`.
An existing
unmanaged `projmux` entry, another Antigravity projmux ingest command, malformed
JSON, symlinks, and read/write permission failures are reported without
rewriting the file. Doctor and Settings also report a managed entry as `stale`
when its absolute executable, event/schema wiring, or stdout fallback differs
from the current plan; the displayed install command refreshes it.

The embedded v1.1.12 catalog contains the five official events `PreToolUse`,
`PostToolUse`, `PreInvocation`, `PostInvocation`, and `Stop`. The managed entry
installs `PreInvocation`, `PostInvocation`, `PostToolUse`, and `Stop`, each with
an explicit `--event`; `PreToolUse` remains disabled because its response can
change permission policy. A leftover `--event Statusline` call from an older
statusLine bridge exits 0 with empty stdout and changes nothing.

`PreInvocation` moves the matched pane to thinking/busy without notifying.
`PostInvocation` and `PostToolUse` remain quiet bookkeeping paths, with tool
errors retained in ingest diagnostics. `Stop` keeps the completion/error notify
classification. Hook stdout is `{}` for the three non-Stop managed events and
`{"decision":"stop"}` for Stop, including a shell fallback if ingest fails, so
the hook cannot force continuation or synthesize a permission decision.
A new `PreInvocation` resets the pane to thinking for the next generation.
Antigravity has no official approval-required or mid-turn busy event, so
projmux reports neither for Antigravity.

The managed JSON is the install source of truth. The command
`agy -p '/hooks' --output-format json` is a read-only runtime diagnostic for
confirming loaded event names and sources; projmux never uses `/hooks` output
to rewrite `hooks.json`.

`workspacePaths` uses the first non-empty path as a cwd matching candidate;
an absent or empty array does not invent a cwd. Inherited `$TMUX_PANE` remains
the first pane attribution source. A Stop with non-empty `error`, explicit
`ERROR`, or a `MAX_STEPS_EXCEEDED` family reason pushes a critical error row.
`NO_TOOL_CALL`, `MODEL_STOP`, and known normal reasons push an info completion;
unknown reasons remain info completions with diagnostic metadata rather than
being promoted to critical. Official camelCase fields retained by the parser
also include `artifactDirectoryPath`, `modelName`, `invocationNum`,
`initialNumSteps`, `toolCall`, `stepIdx`, `executionNum`, and `fullyIdle`.
Antigravity notify metadata uses `agent=antigravity`. Antigravity ingest stores
`conversationId` as pane thread metadata for matching and as Agent resume
metadata. Resume uses `agy --conversation <uuid>` when that id is present and
UUID-shaped and is refused otherwise. The hooks record no usage,
context, or quota; `agent usage` reads the weekly limit on its own. Transcript contents are not read.

The canonical `internal agent-hook ingest bell --pane <pane_id>` route is the
narrow tmux-bell fallback ingest path.
It does not require the pane to be AI-managed. Projmux resolves session,
window, pane, title, command, and socket metadata from tmux, pushes an info
queue row such as `bell · <pane title>`, and suppresses repeat bell rows from
the same pane for 5 seconds.

`diagnostics agent-hook` prints recent ingest diagnostics from
`$XDG_STATE_HOME/projmux/ai-ingest.log`, or `~/.local/state/projmux/ai-ingest.log`
when `XDG_STATE_HOME` is unset. Ingest paths append compact JSONL records for
parse errors, unsupported events, missing pane matches, deduped bells,
state-only transitions, quiet high-volume events, and notify pushes. Raw hook
payloads are not stored. The log is capped at 1 MiB and trimmed to the most
recent roughly 512 KiB when it grows past the cap. Use `--json` for raw JSONL
and `--path` to print the resolved file path.

The bounded log and its 1 MiB/roughly 512 KiB retention remain available to the
canonical diagnostics consumer and support-report count summary. The common
operations journal carries only the safe anomalous classification and watcher
lifecycle described above; both diagnostic stores continue to run in parallel.
See [legacy-diagnostics-inventory.md](legacy-diagnostics-inventory.md).

For `Stop`, projmux uses the payload's `last_assistant_message` when it is not
blank; otherwise it reads `transcript_path` when present and extracts the last
assistant text from the transcript tail; if that is unavailable, it falls back
to a generic Claude completion row. `PermissionRequest` rows expose the tool
name plus a concise input summary, preferring Bash commands, file paths, and
URLs when those fields exist.

Hook row text is intentionally compact: agent label, event category, then the
best available summary. Structured details remain in queue metadata and are
available from `get notifications --json`; the sidebar does not add a separate
metadata detail view.

The extra Claude events accept conservative field aliases while Claude's event
schemas settle. `StopFailure` reads `error_type`/`errorType`/`failure_type` and
`error_message`/`errorMessage`/`message`/`reason`, plus nested
`error.type|name|code` and `error.message|text|reason`. `SubagentStop` reads
`subagent_type`/`subagentType`/`agent_type`, `subagent_id`/`subagentId`, and
nested `subagent.type|name|kind|id`. `TeammateIdle` reads
`teammate_name`/`teammateName`, `teammate_id`/`teammateId`,
`teammate_context`/`teammateContext`/`context`/`reason`/`message`, and nested
`teammate.name|id|context|status|reason|message`.

Claude Code hook ingest is available through `ingest claude-hook`, but
`integrate claude` is the opt-in user-level wiring command for
`~/.claude/settings.json`. It installs command hooks for every event whose
effective Claude hook catalog entry has `"install": true`. The embedded default
catalog is based on Claude Code 2.1.140 and lives at
`internal/services/hookcatalog/catalogs/claude.json`; a local override may be placed at
`${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-hooks.d/claude.json` to disable
or add events before projmux itself is released:

```json
{
  "provider": "claude",
  "events": [
    { "name": "Stop", "install": false, "action": "notify" },
    { "name": "FutureEvent", "install": true, "action": "quiet" }
  ]
}
```

The embedded Claude catalog contains all 29 Claude Code 2.1.140 events:
`PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PostToolBatch`,
`PermissionDenied`, `Notification`, `UserPromptSubmit`,
`UserPromptExpansion`, `SessionStart`, `Stop`, `StopFailure`,
`SubagentStart`, `SubagentStop`, `PreCompact`, `PostCompact`, `SessionEnd`,
`PermissionRequest`, `Setup`, `TeammateIdle`, `TaskCreated`,
`TaskCompleted`, `Elicitation`, `ElicitationResult`, `ConfigChange`,
`InstructionsLoaded`, `WorktreeCreate`, `WorktreeRemove`, `CwdChanged`, and
`FileChanged`. `SubagentStop` remains quiet/log-only.

The managed command receives Claude's hook JSON on stdin, keeps stdout/stderr
quiet, and exits successfully even if ingest fails so it does not block Claude
Code behavior. `--dry-run` previews the JSON update, and `--remove` deletes
only commands carrying the projmux marker. Removal and unmanaged conflict
detection scan every `hooks` event in the settings file rather than trusting the
current catalog, so stale managed events from older catalogs are still removed.
Existing unrelated Claude settings and hooks are preserved. If any event already
contains an unmanaged `projmux internal agent-hook ingest claude-hook` command, projmux refuses
to install over it and leaves the settings file untouched.

`projmux agent integrate codex` manages a hooks-engine
block in `~/.codex/config.toml`. It enables `[features] hooks = true`,
merging into an existing `[features]` table when present, and installs broad
command hooks for every event whose effective Codex hook catalog entry has
`"install": true`. The embedded default catalog is based on Codex CLI 0.130.0
and lives at `internal/services/hookcatalog/catalogs/codex.json`; a local override may
be placed at `${XDG_CONFIG_HOME:-$HOME/.config}/projmux/ai-hooks.d/codex.json`:

```json
{
  "provider": "codex",
  "events": [
    { "name": "Stop", "install": false, "action": "notify" },
    { "name": "FutureEvent", "install": true, "action": "quiet" }
  ]
}
```

The embedded Codex catalog contains the 8 Codex CLI 0.130.0 events
`PreToolUse`, `PermissionRequest`, `PostToolUse`, `PreCompact`,
`PostCompact`, `SessionStart`, `UserPromptSubmit`, and `Stop`.

```toml
[features]
hooks = true

[[hooks.PreToolUse]]
matcher = "*"
[[hooks.PreToolUse.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook >/dev/null 2>&1 || true"

[[hooks.PermissionRequest]]
matcher = "*"
[[hooks.PermissionRequest.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook >/dev/null 2>&1 || true"

[[hooks.PostToolUse]]
matcher = "*"
[[hooks.PostToolUse.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook >/dev/null 2>&1 || true"

[[hooks.PreCompact]]
matcher = "*"
[[hooks.PreCompact.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook >/dev/null 2>&1 || true"

[[hooks.PostCompact]]
matcher = "*"
[[hooks.PostCompact.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook >/dev/null 2>&1 || true"

[[hooks.SessionStart]]
matcher = "*"
[[hooks.SessionStart.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook >/dev/null 2>&1 || true"

[[hooks.UserPromptSubmit]]
matcher = "*"
[[hooks.UserPromptSubmit.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook >/dev/null 2>&1 || true"

[[hooks.Stop]]
matcher = "*"
[[hooks.Stop.hooks]]
type = "command"
command = "projmux internal agent-hook ingest codex-hook >/dev/null 2>&1 || true"
```

Codex hooks are the default integration mode. The hooks install is idempotent,
preserves unrelated Codex config and unmanaged hook entries, and refuses to
install over unmanaged projmux Codex hook commands it cannot safely own.
`--remove` removes projmux-managed Codex hooks wiring. `--dry-run` prints the
planned change without writing. Codex may still require reviewing or trusting
the hook through its `/hooks` flow before commands run.

`integrate tmux-bell` is opt-in server-level tmux wiring for arbitrary tools
that emit BEL or OSC 9. It applies `allow-passthrough on`, `monitor-bell on`,
`bell-action other`, and appends a marked `alert-bell` hook that invokes
`projmux internal agent-hook ingest bell --pane "#{pane_id}"`. `--dry-run` prints the tmux
commands. tmux `alert-bell` is a window alert and does not expose
`#{hook_pane}` on tmux 3.4, so `#{pane_id}` is the best available pane context.
`--remove` unsets only hook entries carrying the projmux marker and leaves
user-owned `alert-bell` hooks alone.

## internal tmux

```
projmux internal tmux popup-toggle [--client <key>] <mode>
projmux internal tmux popup-switch
projmux internal tmux popup-sessions
projmux internal tmux popup-preview <session>
projmux internal tmux rebalance-panes
projmux internal tmux rename-pane <pane> <label>
projmux internal tmux window-rename --client <key> --anchor <%pane> (--name-stdin | -- <name>)
projmux internal tmux pane-rename   --client <key> --anchor <%pane> (--name-stdin | -- <name>)
projmux internal tmux print-config     [--bin <path>]
projmux internal tmux print-app-config [--bin <path>]
projmux internal tmux install     [--bin <path>] [--config <path>] [--include <path>]
projmux internal tmux install-app [--bin <path>] [--config <path>]
projmux internal tmux apply
```

Helpers tmux's keybindings and the install pipeline call into. Modes
accepted by `popup-toggle` mirror the historical sessionizer surface:
`session-popup`, `sessionizer`, `sessionizer-sidebar`,
`notify-sidebar`, `recent-windows`, `resource-inspector`, `ai-split-picker-right`,
`ai-split-picker-down`, `ai-split-resume-right`, `ai-split-resume-down`,
`ai-split-settings`.
`rename-pane` is a label-only helper: it sets only the pane-scoped
`@projmux_pane_label`, and an empty label clears the option. It does not change
the Registry Pane name, so the next Continue restores that name, and it does not
change the raw tmux pane title, AI topic, or AI topic manual-ownership flag. No
generated binding uses it.
`window-rename` and `pane-rename` are the generated rename routes behind the
`rename-window` and `rename-pane-label` keybinding actions and the Window menu
Rename item. They resolve the anchor Pane to its exact Registry Window or Pane
and rename it through the same owner as `projmux rename window|pane`, then
report one line to the client. The generated bindings pass the prompt response
with `--name-stdin` inside a quoted here-document; see
[keybindings.md](keybindings.md#rename-keys) for the input rules. The retired `rename-pane-topic`
keymap action is no longer accepted: replace a stale
`[bindings.rename-pane-topic]` table with `[bindings.rename-pane-label]`.
The `projmux agent topic set/clear` commands keep
AI topic ownership separate from the user pane label and raw pane title.
`apply` regenerates the app tmux config and reloads the live `-L projmux`
server without restarting it. `make install` and `projmux update apply` invoke
it before binary publication and again afterward for verification. Settings > Keybindings normally runs the same
save/config/reload flow automatically; use `projmux config apply` (or its
hidden equivalent `projmux internal tmux apply`) as the CLI recovery or sync path after
hand-editing `keymap.toml`, after saving Settings outside tmux, or after
resolving a reported config-generation or live-reload failure. Reload also
removes the known retired no-prefix `C-t` pane-label binding from older live
servers before installing current bindings. If the current keymap assigns `C-t`
to another action, that current action is bound after cleanup and remains the
owner.

## profile

```
projmux profile list
projmux profile show <name>
projmux profile set <name> [--file <path> | -]
projmux profile delete <name> --yes
```

A profile is a named set of Agent start settings -- provider, instructions,
model, effort, roles, and permissions -- kept in `<config dir>/profiles/<name>.toml`.
The file format and vocabulary are in
[Configuration](configuration.md#agent-profiles). These commands store and
validate profiles; `create agent --profile <name>` applies one (see
[Agent profiles at create](#agent-profiles-at-create)).

- `list` prints `NAME SOURCE PROVIDER INSTRUCTIONS MODEL EFFORT ROLES DIGEST
  VALID` for every profile. `SOURCE` is `user`, and `DIGEST` is
  `sha256:<hex>` over the file bytes. An item the profile does not name is
  `-`; so is `PROVIDER` for a provider-neutral profile. A file that fails
  validation stays listed as `no (<reason>)` and does not hide the others;
  when it still parses, it shows what it names, roles included, and a file
  that does not parse shows `-` for each item.
- `show` prints the stored bytes exactly.
- `set` validates the whole file first and writes it atomically (0600) only
  when it is valid; `-` or no `--file` reads stdin. A refusal exits 2, prints
  one stable reason (`profile-syntax-invalid`, `profile-key-unknown`,
  `profile-table-unknown`, `profile-value-invalid`, `profile-provider-unknown`,
  `profile-instructions-not-found`, `profile-role-duplicate`,
  `profile-role-claimed`, `profile-name-invalid`, `profile-name-reserved`, or
  `profile-too-large`), and leaves any existing file unchanged.
- `delete` removes a user file. A missing profile is `profile-not-found` (exit
  1).

## config

```
projmux config edit [--get|--set <mode>]
projmux config render standalone [--bin <path>]
projmux config render app        [--bin <path>]
projmux config apply             [--bin <path>] [--config <path>] [--socket <name>]
```

The public configuration domain. Every route here is a parity alias over the
handler that already owned the behavior — identical stdout, stderr, exit code,
and side effects. `edit` forwards to the existing AI split-mode settings
picker and preserves its `--get`/`--set` forms; `render` and `apply` forward to
the existing `tmux` handler. The general `settings` UI remains a separate
shortcut and is not renamed by this route.

`render` takes the artifact as a positional token because projmux generates two
different tmux configs, not two views of one:

- `standalone` is the snippet you source from your own `~/.tmux.conf`. It prints
  to stdout and writes nothing. Equivalent to `projmux internal tmux print-config`.
- `app` is the config the app-owned `-L projmux` server runs from. It carries the
  default shell and the app-only bindings on top of the standalone content, and
  it also only prints. Equivalent to `projmux internal tmux print-app-config`.

A bare `projmux config render` is a usage error (exit 2) listing the two
artifacts. There is deliberately no default: silently choosing one would leave
the other with no obvious public spelling, which is the gap this route exists to
close.

`apply` takes no artifact. It writes the app tmux config and reloads the live
`-L projmux` server, which is one operation over one file. Equivalent to
`projmux internal tmux apply`.

Writing the standalone snippet and wiring the `source-file` line into your
`~/.tmux.conf` is `projmux internal tmux install`, and writing the app config without
reloading is `projmux internal tmux install-app`. Both are install-pipeline plumbing and
have no public spelling; see
[Internal plumbing](#internal-plumbing-projmux-internal-).

## update

```
projmux update status [--json]
projmux update check  [--json]
projmux update apply  [--dry-run] [--no-apply]
```

Installer-aware update status foundation. `status` is read-only: it
prints the current version, cached latest GitHub Release tag when present,
cache freshness (`fresh`, `stale`, or `unknown`), update state, detected
installer source, and cache path. It never reaches the network, so it is
safe for interactive use and shell startup paths.

`check` fetches the latest GitHub Release metadata for
`crevissepartners/projmux`, atomically writes
`${XDG_CACHE_HOME:-~/.cache}/projmux/update.json`, then prints the concise
latest/update/cache result. `--json` emits the same machine-readable
status shape for both subcommands.

`projmux shell` reads the same cache before opening the isolated tmux app.
When the cache is missing or stale, shell startup attempts a bounded
best-effort refresh, then continues even if the network check fails. When a
fresh cached update is available, the shell welcome uses Enter=Continue,
`u`=Upgrade, and `s`=Skip until next. Upgrade invokes only
`projmux update apply`; Skip until next writes the latest release tag to
`${XDG_CACHE_HOME:-~/.cache}/projmux/update-skip.json` and suppresses that tag
until a newer latest release appears.

Installer detection honors an explicit
`PROJMUX_INSTALLER=npm|go|github-release|source` first. When it is unset,
detection falls back to inspecting the running binary: an npm install tree
(`node_modules/@projmux/...`) is reported as `npm`, a `go install …@latest`
binary in `$GOBIN`/`$GOPATH/bin`/`~/go/bin` as `go`, and a local `go build`
(`make install`) — which reports a `(devel)` main-module version — as `source`.
`github-release` installs are indistinguishable from a hand-placed binary and
still require an explicit `PROJMUX_INSTALLER=github-release`. Anything else is
reported as `unknown` with guidance.
`apply` is installer-aware and only runs after explicit user selection.
For npm installs, the current binary first runs `config apply --bin` with the
exact published target. Only after that succeeds does it run
`npm install -g projmux@latest` (which reliably
crosses minor/major versions where `npm update -g` does not, and re-resolves
the per-platform optional dependency) and then runs the new binary's
`projmux config apply` as post-publication verification. A failed preparation
does not invoke the installer; later failures are non-zero and print the exact
`projmux config apply --socket projmux` recovery. With `--no-apply`, the
pre-publication live convergence is omitted and the post-update step uses
`--no-reload`: it still migrates marker-owned files and writes generated
configuration without accessing live tmux, then explicitly reports that live
apply remains required. For Go installs, it uses the same ordering around the existing atomic
replacement implementation. For `github-release` installs, it downloads the latest
matching `projmux_<version>_<goos>_<goarch>.tar.gz` release asset, extracts the
binary, pre-converges, atomically replaces the current executable, then performs the same
apply/`--no-reload` convergence. `source` installs report an
actionable error to update the checkout with `git pull --ff-only && make install`.

## welcome

```
projmux welcome [--popup [--force]]
```

Prints the shell-entry release prompt and bootstrap reminder without starting
tmux. This is useful when you want to revisit the welcome view at any time.

`--popup` is the tmux attach-helper form. It shows the popup only when a
pending attach welcome marker exists. `--popup --force` opens the popup without
consulting pending or skip state. Passing positional arguments prints usage and
returns a usage error.

## runtime / pin / prune / internal helpers

The live tmux inventory is under `runtime`: `runtime sessions`, `runtime
attach`, `runtime stop`, `runtime tag`, and `runtime prune`. Project pins use
`pin project list|add|remove|toggle|clear|migrate`; `list` takes `--kind
project|candidate` and `migrate` takes `--dry-run`. Resource retention uses `prune
agent|project`.

Popup-marker, preview, status, and tmux configuration plumbing is hidden under
`internal session-popup`, `internal preview`, `internal status`, `internal
statusbar`, and `internal tmux`. Generated configuration is their producer;
human configuration work should prefer `config render` and `config apply`.

## shell / attach / settings / quit

- `shell` — boot the isolated `-L projmux` tmux server with the
  generated config. The generated app config uses absolute `$SHELL` as the
  tmux default shell when set, otherwise `/bin/sh`. `shell` starts or attaches
  the app session directly after resolving the target app session name and
  startup directory. Alt-1 sidebar open of a registered closed Project shows a
  two-action picker containing exactly `Continue project` and
  `Clear layout and open`; Esc returns to Projects without writing config. A
  root that is not a registered Project skips the picker and opens fresh.
  `Continue
  project` on a root that is not a registered Project, including a deleted one,
  refuses with zero Registry writes and points to `Clear layout and open`. `Clear layout and open` confirms the
  exact old Project UID and its counts, then atomically replaces the Project
  with a new Project/Window/shell UID chain and one same-root claimant. A
  declined confirmation returns to the startup rows and writes nothing.
  Repeating it allocates another new identity. Neither action modifies the
  project directory, git/worktrees, unrelated roots, or trust state.
- `quit` — open an action picker with `Quit projmux` and `Cancel`. `Quit
  projmux` runs the physical-socket, app-marker, and logical-route guarded
  shutdown; missing servers and runtimes without the app marker are no-ops.
  Quit never saves Project state. Non-interactive `--yes` and
  `--force` callers use the same shutdown route without the picker; the
  default command always uses the action picker.
- `attach project <ref>` — enter a Project runtime from outside tmux.
  Automatic live-runtime attachment is `runtime attach`.
- `settings` — interactive configuration UI for the project picker, AI
  splits, Notifications, Appearance mode, Project Root management, the
  switcher's saved workdirs list, Labs (experimental), Settings > Keybindings,
  and About/Update status. The keybinding flow is a single
  `Settings > Keybindings` action list with simplified action details for
  aliases and reset. Key save/reset automatically writes the key list,
  regenerates the app config, and reloads the running tmux session when
  possible; skipped or failed stages show `projmux config apply` as the recovery
  or sync command. Terminal diagnostics and terminal mapping application stay
  in the `projmux shell` -> `projmux setup` -> `projmux setup terminal`
  remediation path.
  The compact About section contains Version, Source, real update
  status/actions, Welcome, and Quit. It does not duplicate static setup or
  diagnostics guides: use `projmux setup` for key-delivery diagnosis,
  `projmux setup terminal` for supported terminal remediation, and the
  read-only `projmux doctor` report for dependency/runtime diagnostics. In Project
  Picker, `Project Root` manages the saved primary root
  (`$HOME/.config/projmux/projdir`) and displays whether the effective
  value comes from `PROJMUX_PROJDIR`, tmux `@projmux_projdir`, saved config, or
  no configured source. When no source is configured, the direct-set prompt
  starts with `$HOME` as an editable fallback, but `$HOME` is not used as the
  effective root unless saved. `Workdirs` remains separate: those entries are
  additional search roots, not the primary root. Appearance stores per-surface
  path/git/notify icon decoration as `off` (default), `symbol`, or `emoji` and
  updates the matching live tmux option when available. Labs remains
  available for experimental settings. The About section reads the cached
  update status without network access;
  selecting Check Updates runs `projmux update check`, Update Now runs
  `projmux update apply`, and Welcome opens a Settings-native viewer
  independent of shell skip state. `Settings > About > Quit projmux` routes
  through the same `projmux quit` action picker. Settings mutations surface
  their handled success/failure as a transient passive row inside the native
  popup; selecting the next action clears or replaces that row.

## See also

- [cli.md](cli.md) — the generated CLI reference: the authoritative route,
  sub-route, output-mode, and field-projection inventory for this build.
- [npm-distribution.md](npm-distribution.md) — npm binary package layout.
- [statusbar.md](statusbar.md) — two-line layout and click range catalogue.
- [notify-queue.md](notify-queue.md) — queue file format and lifecycle.
- [usage-tracking.md](usage-tracking.md) — adapter HTTP/file behaviour.
- [keybindings.md](keybindings.md) — terminal key delivery and aliases.
- [hooks.md](hooks.md) — lifecycle hooks, startup commands, and `send-noti` payload contract.
