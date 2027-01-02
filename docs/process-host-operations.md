# Operating Process-Hosted Agents

`projmux create agent --host process` runs one Claude, Codex, Antigravity or Grok Agent without
tmux, for scripts and CI. The creating command is the Agent's **owner**: it
stays in the foreground by default, and the Agent lives exactly as long as that command.
Add `--detach` to create an independent owner and return after verified startup.
Alternatively, save `projmux config agent-host --default process` and omit
`--host` on new CLI Agent creation, provider shortcuts, or
`create window --provider claude|codex|antigravity|grok`. These inferred process creates use
independent owners by default. Explicit `--host` overrides the preference;
Agent routes and shortcuts also accept `--detach=false` for foreground lifetime.
Unsupported tmux topology is refused before creation. Shell-only Windows and
Panes retain tmux behavior, and direct Window creation has no `--detach` flag.
For example:

```sh
projmux create agent --host process --detach --provider codex --project alpha --window workers --name build-helper -- "Review the build failures"
projmux agent stop uid:<agent>
```

Detached creation also supports `--create-window`. It returns exit 0 after the
owner identity, generation, hook, and initial input admission are confirmed.
Stdin can be `/dev/null`; caller exit, terminal HUP, and termination of the
caller provider group do not stop the new Agent. Its owner has no caller
stdin/stdout/stderr descriptor and keeps a private bounded diagnostic log in
`<state-dir>/process-owners/`. Provider content and the initial task are not
written to that log. Later provider exit is read through termination records.

`agent stop` accepts one exact process Agent, waits for actual provider Wait
and owner retirement, and preserves the Agent, Pane, and conversation. An
already stopped target with exact Wait evidence is a no-op. An unknown owner
or stale generation is refused; inspect it with `describe agent` before retrying.
Use `agent resume <agent-ref> --detach -- <prompt>` to continue the same
conversation under a new independent owner. Claude needs a prompt; Codex, Antigravity and Grok can
resume without one. Antigravity and Grok require ACP `session/load`; the first user
turn includes the current instructions. For Claude or Codex, add `--wait-for-peer --detach` to return with a child-free
claim: the first coordination message starts the same conversation and remaining
messages follow in acceptance order. `agent stop` releases this claim by exact
claimant identity without writing provider Wait; after child birth it waits for
actual provider Wait. Foreground resume remains the default, including its
stdin EOF and provider exit contract. `agent relaunch <agent-ref> --detach`
restarts an existing process Agent under a new independent owner, even with
unchanged settings or an already detached owner. It also supports an existing
`--host process` destination. With `config agent-host` set to `process`, a
relaunch of a process Agent without `--detach` or `--host` detaches too;
`--detach=false` keeps it in the foreground. Success follows exact startup or child-free claim
handshake; unsupported tmux destinations and self-target/busy refusals occur
before Stop, and dry-run changes nothing. Direct `create window --detach` is
unsupported.
Detachment does not promise survival across reboot, logout, or termination of
a whole service/cgroup or PID namespace. An orphaned owner can reparent to
the nearest subreaper; `setsid` does not move it out of that cgroup or namespace.
Codex sandbox native tools can run in a temporary PID namespace which ends with
the tool. A detached Agent launched there can return success and then die when
that namespace ends. Run the CLI from a caller whose lifetime domain stays
alive; detachment does not provide namespace escape or automatic recovery.
This page covers what you see and do while such an Agent runs. Creation flags,
output, exit codes, and the opt-in `post-create` hook contract are in
[Process Host Post-Create](hooks.md#process-host-post-create). The Registry
fields are in [Registry process evidence](registry.md#process-evidence).

Every headless Claude launch explicitly selects `--permission-mode auto`: fresh
creation, resume, same-host relaunch and moves into the process host share the
same policy. Deferred launches freeze that argument with the rest of their
prepared command and replay it unchanged. Auto does not guarantee that Claude
will never ask for approval; profile allow/deny rules still apply. Ordinary
tmux Claude and Codex launch policies are unchanged.

An older deferred recipe without exactly one auto mode is refused before
provider spawn or configuration writes. Use `projmux agent relaunch <agent-ref>`
from an external terminal to explicitly prepare a new auto recipe, then submit
first input; add `-- <first-prompt>` to start it immediately. Replacement retains
the existing conversation and exact claim/recipe checks. Projmux does not edit
the old argv or migrate it automatically.

## Lifecycle contract

These rules are public CLI contract for process-hosted Agents.

- `create agent --host process` publicly creates a foreground-owned Claude, Codex, Antigravity or Grok Agent by default; stdin EOF and signals retain their existing provider Wait exit contract.
- `create agent --host process --detach` (including `--create-window`) opts into an independent owner and returns exit 0 only after startup and an exact identity/binding handshake.
- A detached create or resume has 30 seconds to start. One that is still waiting for the Registry lock after 25 seconds, and has waited for at least one second, fails then with `process-detached-registry-lock-wait`, which names the lock and, when it can be observed, the process that holds it; the command returns after its owner has cleaned up, as after any failed start. Any other slow startup ends at the 30-second deadline.
- A create that is refused, or that is cancelled or reaches its deadline while its provider starts, removes the Agent, Pane and Window it reserved. A detached create whose owner could not do that fails with `process-detached-cleanup-unconfirmed` as soon as the owner has ended: it names the remaining Agent and Pane and a cleanup command. When the owner ended without saying what it reserved, it names the Agents reserved since that create began that never started as possibly remaining, because another create may have reserved them.
- Its provider remains controllable after caller exit; later provider exit is observed through termination records.
- `agent stop <exact-ref>` supports process Agents only, waits for actual provider Wait and owner retirement, and preserves Agent, Pane, and conversation.
- `agent resume --detach` preserves Agent, Pane, and conversation with a fresh independent owner generation; Claude requires a prompt and Codex, Antigravity and Grok can reattach promptlessly.
- `--wait-for-peer --detach` returns after an exact child-free claim handshake; first peer input starts the preserved conversation, and `agent stop` releases the claim without fake Wait before birth or waits for actual Wait after birth.
- A waiting claim gives Claude up to 60 seconds, and no longer than the message deadline, to start when it wakes; an ordinary resume and a create keep 10 seconds. `agent stop` ends the wait at once. When a failed wake's provider sent its init at any point before it ended, or the input's write had started and the provider's output or end was not fully observed, the message is recorded as `provider-handoff-outcome-unknown` rather than refused, because the provider may have the input. Otherwise it is refused. A message deadline that passes during the wake is recorded as `deadline-expired` even so, unless its handoff was already recorded: nothing sends an expired message again.
- Reboot, logout, and whole service/cgroup or PID namespace termination survival are outside this contract.
- Owners may reparent to the nearest subreaper; detachment does not escape cgroups or PID namespaces, including temporary Codex sandbox native tool namespaces.
- Direct `create window --detach` and tmux stop/detached resume are unsupported.
- `agent relaunch --detach` supports existing process Agents and `--host process` destinations, explicitly restarting even with unchanged settings under an independent new owner after the existing writer and actual Wait/retirement barriers.
- Same-host promptless Claude returns an exact child-free frozen-recipe claim handshake; first peer input starts the same conversation, and stop preserves child-free versus actual Wait semantics.
- With `config agent-host` set to `process`, `agent relaunch` of a process Agent without `--detach` or `--host` detaches the same way. A Running Agent with nothing to change still reports `unchanged` and is not restarted.
- `--detach=false`, an explicit `--host process` without `--detach`, and the `tmux` default keep relaunch in the foreground with its existing unchanged/output/exit behavior.
- Unsupported tmux destinations, self-target, busy refusals, and dry-run occur before Stop.
- For public CLI new Agents (`create agent`, provider shortcuts, and `create window --provider <Agent provider>`), omitted `--host` follows central `config agent-host` (unset: tmux; process: detached startup).
- Explicit host overrides that setting; explicit process retains foreground ownership.
- A create run by a process-hosted Agent without `--host` is process-hosted with detached startup, whatever the saved default is. Only the observed process chain counts, never `--creator`.
- `delete pane` on a process Pane does not make its Agent a tmux Agent. See [Resuming after the Pane was deleted](#resuming-after-the-pane-was-deleted).
- Agent routes and shortcuts accept explicit `--detach=true|false` to override process lifetime.
- Shell-only Windows/Panes, internal TUI topology, SDK creation, and existing Agent resume/relaunch retain their contracts.
- Unsupported process combinations fail before effects with no tmux fallback.

## Driving the Agent from another terminal

A process Agent has no terminal of its own, so every interaction goes through
its exact Agent reference:

| Task | Command |
| --- | --- |
| Send a turn as the operator | `projmux agent turn start <agent-ref> -- <text>` |
| Interrupt the current turn | `projmux agent turn interrupt <agent-ref> --via cli` (Claude) or `projmux agent turn interrupt <agent-ref>` (Codex, Antigravity or Grok) |
| Answer a question | `projmux agent question list <agent-ref>`, then `projmux agent question answer <agent-ref> <question-id> --option <n>=<label>`; for Antigravity, `projmux agent question decline <agent-ref> <question-id>` skips it |
| Answer a permission request | `projmux agent approval list <agent-ref>`, then `projmux agent approval answer <agent-ref> <request-id> --allow` or `--deny` |
| Coordinate from another Agent | `projmux agent message send <agent-ref> --source <agent-ref> -- <text>` |
| Change Antigravity process settings | `projmux agent relaunch <agent-ref> --model <model> --detach` (requires ACP session loading; guidance accompanies the next prompt) |
| Change a Claude launch configuration | `projmux agent relaunch <agent-ref> --model <model> -- <first-prompt>` (foreground caller; busy Agents require `--yes`) |
| Stop and preserve its conversation | `projmux agent stop <agent-ref>` |
| Inspect it | `projmux describe agent <agent-ref>` |

`agent turn start` delivers your text as a plain user turn. `agent message send`
keeps the peer coordination envelope, so the model sees it as a message from
another Agent rather than as operator input.

Questions and approvals are always captured for process Agents, whatever the
question channel or central answering setting says, because there is no
provider screen to answer them on. They appear in `projmux attention list` and
as notifications until answered.

An Agent that waits after `agent resume --wait-for-peer` also takes `agent turn
start`: the text resumes its conversation once, as your own text. For Codex, a
`/goal <objective>` input registers that goal. Messages held behind it follow in
order when that turn ends, each within its own deadline; the input's 30-second
limit covers only starting the provider and taking the text.

A Codex Agent runs one turn at a time. A turn start while another turn or
message is still in progress is refused with `process admission capacity
exhausted` and exit status 1; wait for the turn to finish, or interrupt it,
then retry.

If a background command finishes after its turn has ended, the host ignores
late output that names the same thread and a different turn. It keeps running
without changing the current turn. Approvals and questions still require the
current turn.

A Claude Agent follows the turns Claude itself reports. A turn opens with the
first provider frame, such as `system/init`, and closes with its `result`.
Claude also opens turns on its own once the conversation exists: a background
task finishing, a message from another Claude Code session, or a scheduled
wake-up. The host follows those turns instead of stopping the Agent. A
permission or question inside one is answered the usual way.

The host keeps at most 1 MiB of one Claude output line. A longer line, for
example the result of reading a photo, does not stop the Agent. The host does
not keep its content: process event readers, such as the Go SDK, get a small
payload with the frame's `type`, the fields that carry turn state, and
`projmux_dropped` with the `reason` (`frame-limit`), the line's `bytes` and the
`limit`. The turn continues, and Claude itself still has the content. A tool
permission request over the limit cannot be shown or approved, so the host
denies it and tells Claude why; if that answer cannot be sent, the Agent is
stopped. This covers Claude output only, not Codex.

Peer messages join a visibly open, bound Claude turn through Claude's native
peer socket. Claude folds the untrusted coordination envelope into its next
tool boundary with a peer marker; the host does not write a user frame to
stdin or open another turn. A successful send is `delivered` with reason
`provider-native-peer-joined`. This proves the native write and helper receipt,
not that Claude followed or replied to the message.

Pending permission/question controls, an interrupt, a turn not yet visibly
open, a pending/expired message handoff, or a full joined-input/event budget
keep peer messages `held target-turn-active` with zero native writes. Held
messages resume automatically when consumption frees join capacity or after
the turn ends, and expire at their existing deadline. Partial or uncertain
writes are never retried. Native peer admission and operator input share the
same limit of 8 joins without consumption evidence and 262144 bytes
(serialized coordination content for peers, prompt content for operator input).
A proved zero-write peer failure releases its budget without ending the
running turn; a missing or uncertain handoff retains admission evidence.
After a confirmed write (stdin return for operator input, helper finish for
peers), a new root `stream_event` `message_start` on the same session and turn
releases that join's count and bytes. Other output and a repeated start for
the same model message and subagent starts do not release capacity. A finish arriving after that
boundary waits for the next model request; a finish after the turn ends does
not charge or free another turn. `joined-inputs-consumed` records the released
operations, bytes, and model message. This is request-boundary evidence, not an
input-specific acknowledgement: a write racing the CLI's queue fold can enter
the following request instead. The queue remains bounded; the host preserves
unconfirmed and uncertain joins rather than assuming their consumption.
Events for consumed joins with confirmed writes become completed history even
within the running turn: they no longer count against event admission and can
be evicted with the existing `stream-gap` marker. Unconsumed or uncertain joins,
pending requests, and turn transitions remain protected. Answered or expired
control history still counts against the running turn's event limit.
Claude's own inbound peer policy still applies; host delivery does not override
it.

`agent turn start` while a Claude turn is running joins that turn. The text is
written to Claude, which reads it at its next tool boundary and answers within
the same turn, as typing into the terminal would. The result line adds
`delivery=joined running-turn=<turn> origin=<host|message|provider>`; `turn=`
still names your input's operation. A joined input is refused, with nothing
written and exit status 1, when:

| Reason | When |
| --- | --- |
| `control-pending` | A permission or question in the running turn is unanswered; answer it first |
| `joined-input-limit` | The running turn holds 8 joins without consumption evidence or 262144 bytes of them |
| `turn-not-open` | Claude has not yet visibly started the admitted turn |
| `message-handoff-pending` | A peer message turn is reserved and Claude has not yet visibly started it |
| `message-handoff-expired` | A peer message handoff never reported its outcome and Claude never visibly started the turn |
| `interrupt-pending` | An interrupt of the running turn is in flight |
| `event-limit` | The running turn holds the host's event limit |

Each refusal reads `process admission capacity exhausted: <reason>: <advice>`.
Input sent while the owner is putting an idle Agent to sleep is refused the same
way with the reason `going-to-sleep`, joined or not: nothing was written, and the
same input wakes the Agent a moment later.
A turn started for a peer message accepts joined input as soon as Claude
visibly starts it, even when the handoff outcome is late or never arrives.

If a joined input reaches Claude just as its turn ends, Claude may answer it in
a turn of its own. The stream cannot tell that turn from one Claude started for
another reason, so the host records the input as written with its result
attribution unknown. It is never sent again.

Terminal operations have no meaning for a process Pane and are refused before
anything changes, with a stable token as the error prefix:

| Token | Refused operation |
| --- | --- |
| `process-attach-unsupported`, `process-focus-unsupported` | Attaching to or focusing the Pane |
| `process-send-keys-unsupported`, `process-capture-unsupported` | Sending keys to or capturing the Pane |
| `process-popup-unsupported`, `process-relaunch-unsupported` | Opening a popup on, or relaunching, the Pane |
| `process-create-pane-unsupported`, `process-split-unsupported` | Using the Pane as the anchor of a new Pane |
| `process-host-unavailable` | A turn, interrupt, or answer when the owner cannot be reached |
| `process-host-unsupported-action` | A request the owner does not implement, typically because an older projmux started it; relaunch the Agent to run a current owner |

A CLI asynchronous question result arrives as one peer message, identified by
`kind: "projmux-question-result"` and `questionId`. Its `answers` keys are question
positions starting at `"1"`. Match them to the original question order from
`projmux agent question list <agent-ref> -o json`. If `answersFrom` is
`"agent question list"`, all answers were omitted from the message because they
would exceed its 2048-byte budget; read the complete answers from that list.
Questions and options are never repeated in new result messages. See the
[question result format and legacy outbox compatibility](hooks.md#nonblocking-cli-questions).

## Grok Agents

`projmux create agent --provider grok --host process` runs the Grok CLI as
`grok agent --no-leader stdio` and drives it over ACP. There is no tmux launch.
Install the CLI so that `grok` is on `PATH` or in `~/.local/bin`, then sign in once
with `grok login` in a terminal. Without either, the create fails, names the
missing step and leaves no running Agent.

- `--model` and `--effort` select the session's own `model` and
  `reasoning_effort` options. A value the session does not offer is refused
  with the offered list.
- Instructions and guidance are added to the system prompt of a new
  conversation. Grok keeps a conversation's original prompt when it loads it,
  so after `agent resume` or `agent relaunch` they precede the next input.
- Turns, interrupts, approvals, stop, resume and relaunch work as for an
  Antigravity process Agent. An interrupted turn ends with `cancelled`.
- Grok decides what needs approval. An Agent starts in its `ask` mode, which
  still runs read-only tools and commands, `mkdir` and `touch` without asking;
  `permission_mode` and the rules in Grok's own configuration apply. Denying a
  request ends the turn with `cancelled`.
- Images, input to a running turn (`steer`, `deliver`), question cards, agent
  messages, usage, session history and hooks integration are not supported and
  are refused. `projmux agent capabilities --provider grok` lists what is.
- Work a Grok subagent reports in its own session is not in the Agent's
  events; its result is. Its permission requests are.
- `XAI_API_KEY` is not passed on, so an Agent uses the signed-in account and
  never an inherited API key. Grok also reads Claude Code's hooks by default;
  projmux turns that off for its Agents (`GROK_CLAUDE_HOOKS_ENABLED=false`).

### What Grok uploads

Checked on Grok CLI 1.0.122. Besides the model requests themselves, the CLI can
send your files and sessions to xAI. projmux does not change these settings;
set them in `~/.grok/config.toml` before the first launch:

```toml
[harness]
disable_workspace_teleport = true  # no per-turn snapshot of the workspace

[telemetry]
trace_upload = false               # no session traces

[features]
telemetry = false                  # no usage telemetry
feedback = false
```

- `disable_workspace_teleport` is the switch for workspace snapshots, the
  feature that uploads code. Older releases called it
  `disable_codebase_upload`. It has no environment variable.
- `trace_upload` follows `telemetry` when unset, and xAI's remote settings can
  turn an unset `telemetry` on. Set both. `GROK_TELEMETRY_TRACE_UPLOAD` and
  `GROK_TELEMETRY_ENABLED` are the environment equivalents, and projmux passes
  them on.
- Whether xAI keeps or trains on your conversations is a separate account
  setting: `/privacy` in the Grok CLI.

## Codex goals

A Codex goal makes a thread keep working by itself: when a turn ends, Codex
opens the next one until the goal is complete, blocked, out of budget or usage,
or paused. For a process Codex Agent, your own input of the form
`/goal <objective>` registers one. It works as the first prompt of
`create agent`, as the prompt of `agent resume` or `agent relaunch`, and through
`agent turn start`, `steer` and `deliver`. The input is sent to the model
unchanged, and projmux then sets the objective (the text after `/goal`) as an
active goal without a token budget. It spends model usage until the goal stops.

Nothing is registered for another Agent's message, an answer to a question,
`/goal` alone, `/goal clear`, `pause`, `resume` or `edit`, or an objective over
4000 characters. A tmux Codex Agent is not covered.

| Action | The goal afterwards |
| --- | --- |
| `agent turn interrupt` | paused |
| `agent stop`, `stop project`, the Go SDK stop calls | paused |
| `agent relaunch`, a move between hosts, `delete` | unchanged |
| Owner ended by stdin EOF or a signal, a lost owner, a reboot | unchanged |

An unchanged active goal continues as soon as the thread is resumed. A paused
goal stays paused: resuming the Agent asks the model nothing, and sending
`/goal <objective>` again turns it on. While a goal is running, a turn is almost
always in progress, so use `agent turn deliver` or `steer` rather than `start`.

Deleting the Pane does not stop a goal: `delete pane` ends the running process
and leaves an active goal active. When the Window keeps another Pane, the Agent
remains, and the goal can continue when it is
[resumed](#resuming-after-the-pane-was-deleted). Deleting the last Pane of a
headless Window also deletes the
[Window and the Agent](registry.md#virtual-window-lifecycle). Either way, run
`agent stop` first to stop the goal.

While a goal is active, a turn that completes sends no completion notice and the
Agent stays in progress; the turn in which the goal completes, blocks, runs out,
is paused or is cleared sends it. An interrupted or failed turn, an approval, a
question and an error notify as they do without a goal.

Registration and pausing never fail the input, interrupt or stop that caused
them, and the input is never sent twice. If Codex refuses the request (the goals
feature is off, or the version has no goals) or does not answer within a few
seconds, projmux records an `agent.goal`
[diagnostic](operational-diagnostics.md#headless-codex-goals) without the
objective. An owner started by an older projmux neither registers nor pauses
goals until the Agent is relaunched.

## Codex spawned agents

A process Codex Agent may spawn agents of its own, which run as further threads
of the same app-server. The Agent's turn, goal, questions, approvals and results
are those of its own conversation only: what another thread reports does not
change them.

**An approval request of a spawned agent is refused without asking the user.**
projmux answers a command or file change approval with `decline`, a permission
request with no permissions, an MCP elicitation with `decline`, and any other
request with an error, so the spawned agent continues without what it asked for.
No answer ever grants anything. projmux tries to record each refusal as an
`agent.subagent`
[diagnostic](operational-diagnostics.md#headless-codex-spawned-threads), without
holding up the conversation for it. A spawned agent inherits the approval policy of the Agent, so a policy that does
not ask leaves it nothing to ask. Its messages to the user are not shown. A
finished spawned agent is not loaded again when the Agent is resumed; the Agent
brings it back with `resume_agent`.

## Reading its state

`projmux describe agent <agent-ref>` and `projmux describe pane` add these rows
for a process Pane. They never include provider content.

| Row | Meaning |
| --- | --- |
| `RuntimeKind` | `process` |
| `ProcessHost` | Identifier of the owner that runs this generation |
| `HostPID` | PID of the owner command |
| `ChildPID` | PID of the provider process |
| `ResumeState` | `resumable` after the owner recorded the provider's exit for an established conversation; `unknown` while it runs or when no exit was recorded |
| `PendingControls` | Number of unanswered questions and approvals |

`HostPID` and `ChildPID` appear until the owner records the provider's exit.

`describe agent` also asks the running owner which build it is:

| Row | Meaning |
| --- | --- |
| `HostRevision` | The 40-character commit the owner was built from, or `unknown` when the owner cannot be reached within a short read budget, was started by a projmux that predates this row, or was built without a commit |

An owner keeps running the binary it started with, so after an upgrade
`HostRevision` tells you which Agents still run an older owner until you
relaunch or resume them. `describe -o json` stays the stored Registry
resource and does not carry this live row.

For a running Claude or Codex Agent, `describe agent` also asks the owner what
stopping the provider now would lose. Nothing is stopped or put to sleep by this read.

| Row | Meaning |
| --- | --- |
| `SleepBlockers` | `none`, or `kind=count` for each blocker below. `unknown (the owner did not report)` when no owner answers, including one started by a projmux that predates this row |
| `IdleSince` | When the last turn ended or the last background notification arrived. Absent while a turn runs or before any activity |

| Blocker | What it counts |
| --- | --- |
| `turn` | A turn is running |
| `request` | Unanswered permissions and questions |
| `message` | Peer messages being handed over, accepted or held for the Agent, or sent by this generation of it and not yet ended |
| `background` | Claude: background Bash, Monitor and subagent tasks. Codex: commands still running after their turn, and spawned agents that have not finished |
| `wakeup` | A scheduled wake-up, or a goal that continues by itself. Claude: a `ScheduleWakeup` that has not fired. Codex: an `active` goal |
| `cron` | Claude only. Cron jobs by ID, including those in the working directory's `.claude/scheduled_tasks.json`. A one-shot job stops counting 90 seconds after both its time and the last turn |
| `settings` | A setting that waking would undo differs from what this generation started with. Claude: the model or permission mode. Codex: the sandbox, and the approval policy when a profile sets one |
| `unknown` | Something could not be read, so it counts as busy |

A resumed Claude conversation gets its cron jobs back from the CLI, so the owner
reads them once from the recorded transcript; the report stays `unknown` when
that file cannot be read. A Claude `/goal` is not counted: a live goal keeps its
turn open.
Processes that detached themselves from the provider are not visible to it.

For Codex the owner counts what its app-server reported. Only when that names
nothing does it also ask the app-server, within two seconds, for the commands
each loaded thread still runs and for the goal. When a read fails, for example
with a Codex that lacks `thread/backgroundTerminals/list` or goals, the row is
`unknown=1` with the reason in parentheses, and the Agent counts as busy. A
command detached with `&` or `setsid` is not visible.

The owner answers observation with control protocol 1. Next to its process
identities and state it reports `Protocol` (`1`), `Revision` (the same commit,
empty when unknown), `Actions` (the requests it implements), `Turn` (whether a
provider turn is running), `TurnID` (that turn's identifier, which the owner
knows before the Registry records it), `Pending` (the number of unanswered
questions and approvals, never their content), `OwnerMode` (`foreground` when
stdin EOF ends the owner lifetime, `detached` when the launcher supplies only
explicit stop or signal lifetime), and `Coordination` (the Claude coordination
version the owner's build speaks). An answer without these fields comes from an
owner that predates them and is read as protocol 0; an answer without
`Coordination` alone leaves that version unknown. `agent turn interrupt`, and
`agent turn steer` and `deliver` to Antigravity, name the turn in `TurnID`, so
they reach a turn that has just started; when the owner reports none they name
the turn the Registry records. Only `deliver` to an Antigravity owner that
answers that it runs no turn names none, so it starts a turn even while the
Registry still records the one that ended. Public creation with
`--detach` reports `OwnerMode=detached`; ordinary create, resume, deferred
claim, and relaunch retain foreground lifetimes unless explicit `--detach` is
selected.

`Status` in `describe` and `get` is `live` while the owner answers and
`offline` after the owner recorded the provider's exit. When the owner cannot
be reached and no exit was recorded, for example after the owner
was killed with `SIGKILL`, the status is `unknown`: projmux does not guess that
the provider stopped.

Registry inventory reads probe at most eight owners concurrently. Each owner
gets up to 250 ms after its probe starts; time waiting for a slot does not use
that allowance. A separate two-second cap (or an earlier caller deadline)
bounds the whole set of owner reads, including queueing. Owners left unread
or timed out remain `unknown`, with their declarations retained. A diagnostic
on stderr reports `process observation deadline: owner_timeouts=N total_limited=N`
when deadlines leave owners unknown. These counts carry no provider content.

A retired Pane with no activation needs no owner IPC or probe slot. Its exact
recorded supervisor Wait, matching Agent/Pane receipts, binding, and offline
Agent phase still determine `offline`; missing or mismatched evidence remains
`unknown`. Reads and execution admission use the same evidence rules. The
longer inventory cap does not grant control from stale or missing evidence.

## Installing while owners run

An install never stops or replaces a running owner. `make install` lists the
live owners in its residue census, each with its Agent, provider, `Revision`,
and coordination version (`coordination unknown` when the owner does not report
one), and leaves them on the build they started with.

Before it publishes anything, `make install` runs `projmux internal
install-preflight`. When the new build would migrate the Registry to a newer
`schemaVersion`, or a live Claude owner reports a coordination version the new
build does not speak, and at least one owner is live, the install stops with
exit 1. The binary and the live config stay unchanged, and the message lists
the owners and how to stop them: end each foreground owner (Ctrl-C or close its
standard input), or use `agent stop` for an exact process Agent, install again, then `projmux agent resume <agent-ref>`.
`projmux delete agent <agent-ref>` also stops an owner, but it removes the
Agent, which then cannot be resumed. An owner whose coordination version is
unknown does not stop an install. A live owner is the recorded host process of
a current process activation, matched by pid and start time, so owners a long-lived
external host runs are included.

## Stopping the Agent

The owner stops its provider and records the provider's actual exit when its
standard input reaches end of file or it receives `SIGINT` or `SIGTERM`. Keep
standard input open for as long as the Agent should run; see
[Process Host Post-Create](hooks.md#process-host-post-create) for a pattern and
the exit codes.

Process control trusts the operating-system user, as tmux does. Any program
running as the same user can stop a process Agent, for example with
`kill -TERM <HostPID>`, just as any such program can kill a tmux Pane. Run
untrusted programs under a different user if they must not stop your Agents.

## When a Claude registration helper has ended

A process Claude Agent sends and receives messages through a registration helper
that its `SessionStart` hook starts. If the helper ends while the provider keeps
running, `agent message send` refuses that Agent, as sender or as target, and so
does an SDK send. Nothing registers the helper again until the session starts
anew, so the refusal says how to get there:

- Only when the helper is proved to have ended, the refusal says to retry the
  send shortly and, if it is refused the same way, to run `projmux agent stop
  uid:<agent>` and then `projmux agent resume uid:<agent> --detach -- <prompt>`.
  Stopping ends the session and loses the turn it is running. Run both from
  outside that Agent's own session, because the stop ends it.
  Before stopping, check that the provider is still enabled and the Agent's
  working directory exists. A resume needs both, and `agent resume --dry-run`
  refuses a running Agent for its owner, so it cannot tell.
- When the provider may still be running and nothing proves the helper gone, for
  example when the owner did not answer, the helper has not registered yet, or
  the Agent is going to sleep, the refusal says only to retry the send shortly.
  Do not stop the Agent on that.
- When the provider or its owner is gone, or the Agent is stopped or asleep, the
  refusal names no next action.

Only the final refusal of a send carries these words. `agent message status`
and other checks of the same route add none.

The words follow the existing refusal, whose leading text, exit code, and
receipt fields are unchanged. An operator request that was approved and then
refused keeps the same text in its `failure` field. tmux-hosted Claude Agents and
Codex Agents are refused as before.

## Message handoff expiry

When another Agent sends a message to a process Claude Agent, the owner reserves
the Agent's single turn for that message until the provider confirms it. If the
outcome is still unconfirmed after 30 seconds, the reservation expires:

- projmux raises an error notification for the Agent;
- the reserved turn stays taken, so later messages to this Agent are held and
  `agent turn start` is refused with `message-handoff-expired`, unless Claude
  has visibly started the turn, in which case the input joins it;
- projmux does not assume the message arrived, does not resend it, and does not
  stop the provider.

If the provider later finishes that turn, the Agent becomes idle again and
accepts input. Otherwise stop the owner and continue in a new generation with
[`projmux agent resume`](cli.md#projmux-agent-resume); the stopped generation
never reopens.

Process Codex Agents have no such reservation. A message to an idle Codex
Agent starts a Codex turn, and one to a Codex Agent that is running a turn is
steered into that exact turn, as with a tmux Codex Agent. Its receipt settles
as soon as Codex accepts or refuses that turn or steer: `delivered` with the
reason `host-turn-accepted` for a start or `host-turn-steered` for a steer. A
refused or uncertain steer is never retried as a new turn; its receipt is
`refused` with `provider-refused`, or `failed` with
`delivery-outcome-unknown`.

## Damaged attention store

Process attention state lives in
`${XDG_STATE_HOME:-$HOME/.local/state}/projmux/process-attention.json`. Commands
that only read it report a damaged file as an error and leave it unchanged; the
status bar keeps showing tmux attention and reports only the process read
error. The
next owner that writes attention state first copies the damaged bytes to
`process-attention.json.damaged-<random>` in the same directory, then starts a
new empty store; each running owner restores its own entry on its next update.
If the copy fails, the original file is left as it was.

projmux never deletes these backups. Inspect them if you need the lost state,
then remove them yourself:

```sh
ls "${XDG_STATE_HOME:-$HOME/.local/state}"/projmux/process-attention.json.damaged-*
rm "${XDG_STATE_HOME:-$HOME/.local/state}"/projmux/process-attention.json.damaged-*
```

## Failed checks

The owner stops its provider only on proof that this run is over: the Registry
holds another generation of the Agent, the recorded process is gone or its pid
belongs to another process, or the provider's control is closed. A check or a
write that merely failed proves nothing. A Registry that cannot be read or
written, a lock that stays busy, a process that cannot be inspected and a
question or approval that cannot be saved all leave the provider running, and
the owner tries again on its own, a second or less after each try.

Meanwhile nothing is decided. A pending question or approval is neither answered
nor closed, and an answer you already gave is delivered once the check succeeds.
A provider that waits for one stays in its turn. Until the failure ends:

- `projmux attention list` and the notification still say that the Agent waits.
- A request that could not be saved yet is not in `agent approval list` or
  `agent question list`, so it cannot be answered yet. `PendingControls` still
  counts it.
- While the Registry cannot be written, `PendingControls` keeps its last recorded
  count. `agent stop` ends the provider but reports
  `agent-stop-wait-unconfirmed`, because the end cannot be recorded either.
- While the Registry cannot be read, commands that read it fail, `attention list`
  and `agent stop` among them.
- `projmux diagnostics log --component agent` shows why the owner retries; see
  [saved question and approval retries](operational-diagnostics.md#saved-question-and-approval-retries).
- While the provider's process cannot be inspected, the host may refuse an
  explicit `agent stop` too, because it cannot confirm what it would stop.
- When only the question or approval file fails, `agent stop` works as usual.

When the saved record of a pending question or approval is gone, an answer it
held is gone too and is never assumed. The owner saves the request again as
waiting, and you are asked once more. A blocking question or approval gets a new
answer window; an async question keeps its deadline.

An answer the host took but failed to write is never repeated, because the
provider may have read part of it, so the owner stops that provider. An answer
the host refused before it took the request stays pending like the rest.

## Damaged question file

Saved questions live in
`${XDG_STATE_HOME:-$HOME/.local/state}/projmux/agent-questions/questions.json`,
and Codex async ones in `.async/questions.json` beside it. A process Agent keeps
running when its host cannot read one of these files. The questions in that file
stay pending: the failed read decides nothing about them, and projmux does not
write over the file. A deadline already set is not extended. Approvals and the questions of the other file work as before. The
host reads the file again on its own, at least once a second, and continues once
it is valid. `agent question list` fails while the file is damaged; an SDK
source read names the file in `UnreadableDeliveries`. A failure to save a new
question into a readable file, or to close the record of an ended one, is tried
again as well.

The owner journals why it retries and that it caught up; see
[saved question and approval retries](operational-diagnostics.md#saved-question-and-approval-retries).

## Damaged approval file

Saved approvals live in
`${XDG_STATE_HOME:-$HOME/.local/state}/projmux/agent-approvals/requests.json`. A
process Agent keeps running when its host cannot read this file. Its approvals
stay pending, neither allowed nor denied, and projmux does not write over the
file. A deadline already set is not extended. Questions work as before. The host
reads the file again on its own, at least once a second, and continues once it is
valid. `agent approval list` and `agent approval answer` fail while the file is
damaged. A failure to save a new approval into a readable file is tried again as
well.

The owner journals that it retries and that it caught up; see
[saved question and approval retries](operational-diagnostics.md#saved-question-and-approval-retries).

## Changing the launch configuration

Use [`agent relaunch`](cli.md#projmux-agent-relaunch) from an external terminal
to change a process Claude or Codex Agent's model, effort or profile. It keeps
the Agent, Pane and conversation, stops the old owned provider, verifies its
actual supervisor Wait and owner retirement, then starts a new owner. Add
`--detach` to return after exact startup while the new owner runs independently.
Without it, keep stdin open for that foreground owner's lifetime. Codex can reattach without
one. On the same process host, an omitted or whitespace-only Claude prompt
instead stops the old provider and waits without a child, even with unchanged
settings. With `--detach` it returns the relaunch result and
`foreground=detached claim=waiting` after exact claim handshake, with no new
provider generation or invented Wait. The first peer starts the frozen recipe
on the same conversation. `agent stop` releases a child-free claim by exact
identity; after birth it waits for the provider's actual Wait. Without `--detach`
it prints `foreground=claimed`, then the usual relaunch result after first input. JSON puts ownership lines on stderr. The new resolved arguments,
workspace and referenced configuration snapshots are durably frozen in private
state; the environment and first input are not part of that launch record.

Private samehost consumers can receive a typed `Preview`, `Unchanged`, `Owned`
or `Prepared` result. `Owned` carries the actual target, synchronization and an
independent lifetime: the receiver registers its exact Wait before acknowledging
success, and registration failure or shutdown cancels that target and completes
its durable Wait. Ending the producer request after handoff leaves the child
owned by the receiver. The existing self-target and confirmation guards still
apply; an owning consumer must Stop, finish actual Wait and read fresh Offline
state before applying another configuration.

Claude preparation without first input returns `Prepared` with its durable
recipe proof and retained conversation/last termination, with no child, active
claim or standby waiter. A private explicit Resume validates an existing frozen
plan without replacing it; when absent, it prepares the recorded configuration
through the samehost planner and refuses implicit recipe drift. `Prepared` has no
live lifetime to register. The first actual user input acquires the existing
claim and uses the frozen resume engine. These are CORE producer contracts for
a future consumer; they do not establish a user-interface surface. Public relaunch defaults to foreground ownership, stdin/signal cancellation and
deferred peer waiting. Create, resume and process-destination relaunch support
explicit `--detach` with verified startup and the same lifetime limits.

The first peer message starts that configuration with its existing untrusted
coordination envelope. An operator can instead submit `agent turn start` from
another terminal; that text becomes the raw first user frame. Success is
reported only after verified same-session init. Concurrent accepted input is
refused as busy. The internal user deadline is 30 seconds: pending cancellation
or expiry prevents submission, while an uncertain handoff is reported without
automatic replay. Terminal input records remove the raw text.

EOF, INT or TERM before input release the claim and exit 0, preserving the
configuration. After SIGKILL, `agent resume <agent-ref> --wait-for-peer` reclaims
it. A changed referenced snapshot or a conflicting model/effort override is
refused without replacing the stored configuration. Failed startup retains the
new configuration only with exact supervisor Wait and the same conversation;
ambiguous evidence requires inspection. Prompt-bearing relaunch retains its
existing failure recovery. Claude host transfer still requires a prompt.

Codex rebuilds the managed base at create, resume and relaunch. A dedicated
process app server cold-resumes the same thread with `baseInstructions`; Codex's
built-in base is excluded. A profile switch that would silently keep the previous
sandbox or approval policy is still refused before Stop. An unreadable managed
component falls back to the last confirmed complete managed snapshot, with a
not-refreshed application result; a first application without a confirmed snapshot
fails explicitly. A refused update can recover the previous base only after this
connection unsubscribes and the same thread is witnessed unloaded. An uncertain
transport outcome or a thread still held by another subscriber remains an explicit
failure, with the confirmed snapshot retained. No replacement conversation is created.
Historical developer instructions are preserved; a changed legacy recipe adds a
current managed developer context to the existing history. Model conflict resolution
is unverified. See [managed Codex instructions](cli-guide.md#managed-codex-base-instructions).
The new writer uses `thread/resume` after the old dedicated app server exits; an
active-writer (`-32600`) refusal does not create a replacement conversation.

## Idle sleep

The owner of a detached headless Claude or Codex Agent stops its provider once
nothing has kept it busy for the [configured time](configuration.md#idle-agent-sleep)
(`30m` unless set; `off` turns it off), then waits for the next input the way
[`agent resume --wait-for-peer`](#waiting-to-resume-on-a-peer-message) does.
The next peer message, the Agent's own notice, a question answer or an operator
input wakes the same conversation in a new generation. Any
[sleep blocker](#reading-its-state), a held message included, keeps the provider
running. Foreground owners, SDK or embedding consumers that hold the lifetime
and tmux Agents are never put to sleep. A sleeping Agent does not survive a
reboot.

A message the Agent sent keeps its provider running too, for as long as the
message is `accepted` or `held`: delivery usually proves the sender as it was
when it sent, so a message of a sender that slept meanwhile could end
undelivered. This
applies to detached headless Claude and Codex senders alike, whatever the target
is; the others never sleep. The Agent can sleep again once the message is
`delivered`, `refused`, `stale`, `failed` or `expired`. Every message has a
deadline of at most 24 hours, after which it no longer counts even if nobody
read its receipt. `agent stop` is not held back, and it does not cancel what the
Agent sent: a message still held then may be delivered or may end undelivered.

A Codex conversation is stopped only when its rollout file exists, which the
app-server writes with the first turn, so an Agent without a turn keeps running.
Before the stop the owner asks the app-server for loaded threads, background
terminals and the goal; a read that fails or a report of work during them keeps
the provider. A spawned thread that had finished is not loaded again by the
woken Agent: the model brings it back with `resume_agent`. A goal that is
paused, or that the app-server marked blocked or complete, stays as it was.

While the provider is being stopped, a sender waits and its message is held until
the Agent wakes. This includes the Agent's own notice sent from outside its
provider, such as by a watcher. Operator input is refused with the reason
`going-to-sleep` and nothing is written; `agent question list` succeeds and
lists no pending question. `agent stop` and `delete` are accepted
throughout: they either stop the provider before the Agent goes to sleep or wait
for the transition and then stop or delete as they do for any waiting Agent.

`agent resume`, `agent relaunch` and moving a sleeping Agent to another host end
its waiting claim and go on, once every other check has passed; a dry run ends
nothing. While the Agent is still going to sleep, a resume is refused because
the Agent still has its host until the provider's end is recorded; after that
and before the claim stands, one of these waits for the claim first. While a
message or input is waking the Agent, or messages wait after a wake that failed,
they are refused as busy. A failure after
the claim ended leaves the Agent offline and names the command to run; no
message wakes it until then. A claim made by `agent resume --wait-for-peer` is
not ended this way: run `agent stop` first. A Claude `agent relaunch` without a
prompt leaves a waiting claim of that kind, as it does for a running Agent.

A provider still running about four seconds after the stop, for example in a
slow exit hook, is killed with its process group. The Agent still goes to sleep
when that end is recorded as resumable and the Agent could still be woken. If the
provider died by itself, its end is not confirmed, or the waiting claim cannot be
made, the Agent is left offline and resumable, one notification is pushed, and it
is not retried.

As with `agent stop`, an `agent message send` from the provider's exit hook is
refused, whoever it is addressed to: its sender is no longer eligible. Nothing is
accepted and the command exits 1.

When a wake fails, the Agent goes back to sleep with its messages held, and one
notification is pushed for a message's wake. The owner does not try again by
itself: the next new message or operator input wakes the Agent once more. A new
message is delivered after the older ones, and an operator input goes ahead of
them; each is delivered once. The input that met the failed wake is refused and
not run later. To start such an Agent by hand, run `agent stop` first, which
leaves the messages to their deadlines; until then they keep the Agent from
sleeping. When the failed provider's end is not recorded or no waiting claim can
be made, the Agent is left offline as after a failed sleep, and if its
conversation can no longer be resumed the messages end as `failed`. An older
projmux that sends the operator input is refused as busy while messages are held,
so update every projmux that shares the state.

If the owner of a sleeping Agent dies, a message held for that Agent is not
delivered by an ordinary `agent resume`. Claim it with
[`agent resume --wait-for-peer`](#waiting-to-resume-on-a-peer-message);
otherwise it expires at its deadline and the sender learns that.

`projmux diagnostics log --component agent` shows an `agent.sleep` record with
code `sleep.asleep`, `sleep.woken` or `sleep.failed`, carrying only `agent_uid`
and `pane_uid`, plus `disposition: forced-stop` on a `sleep.asleep` whose
provider had to be killed.

Waking takes several more steps after the provider has the first message. A
failed file or store step is retried. A Claude Agent is not stopped when it keeps
failing: messages still waiting are handed to the ordinary held-message
release. The exception is the step that lets the owner show the provider's
questions and approvals: without it the provider is stopped and one notification
is pushed. Codex has no such release, so there any step that keeps failing stops
the provider and one notification is pushed. The
message it was already given is not sent again; the others stay held until their
deadline. An Agent that idle sleep put to sleep then sleeps again, and the next
new message or operator input delivers each once, as after any failed wake. A
claim made by `agent resume --wait-for-peer` ends, and the
[next such claim](#waiting-to-resume-on-a-peer-message) delivers each once. When those cannot even be addressed for that claim, the
owner stops the provider and then keeps its own claim, trying again up to every
30 seconds until they are addressed, their deadlines pass, `agent stop` or
`delete` is asked, or the owner ends. Until then `agent resume` and
`agent relaunch` are refused; to start the Agent at once, run `agent stop` first,
which leaves those messages to their deadlines. Input from a person sent
meanwhile is not run and ends as `busy`. A peer message or own notice accepted
meanwhile is held and wakes nothing by itself; `agent resume --wait-for-peer`
takes it over. If the owner dies while the store
still cannot be written, those messages end as stale. A failed takeover step is recorded as `sleep.handover-failed`
with the step's name in `disposition`. A failure while the waiting messages are
then handed over to the ordinary release, or while that release is started, gets
no record of its own.

## Waiting to resume on a peer message

An Offline Agent with a recorded resumable conversation can have one claimant,
without starting a provider yet:

```sh
projmux agent resume <agent-ref> --wait-for-peer
```

This works for Claude and Codex. Add `--detach` to return after exact child-free
claim ownership is confirmed. Caller EOF does not release a detached claim.
`agent stop <agent-ref>` releases it without a child or new Wait record. Once
the first peer wakes the provider, Stop uses actual provider Wait instead.

A claimant that was killed leaves its claim file behind. Once the kernel proves
that exact process gone, stop and delete go on and remove the file. Stop keeps it
when it names a message that may have reached the provider; delete removes it
with the Agent. Resume and relaunch replace the claim of any claimant they cannot
confirm to be running.

Stop and delete still refuse when nothing is proven: the command or the claimant
runs in a nested PID namespace, a live process with the recorded PID differs only
in its boot ID, or an older version wrote the claim and no record says that its
process was visible. If that claimant is known to be gone, replace its claim with
`agent resume <agent-ref> --wait-for-peer --detach`, then stop or delete the Agent.

`unregister project` also ends the detached claimants of the Agents it removed.
It leaves a running provider and a foreground `--wait-for-peer` command alone. A
claimant not confirmed ended within ten seconds, or the earlier deadline of an SDK
caller, is reported as a warning.

An `Offline` Agent with such a claim is asleep, not stopped. The claim must be
live, match the Registry, name the Agent's provider, hold no selected input and
carry no stop request. `get agents` then prints `sleeping` in the `STATUS`
column, and `describe agent` prints it in the `Status` row. The stored phase
stays `Offline`, and structured output is unchanged.

`prune project` does not select a Project that holds such an Agent, or one that
holds a `Pending` or `Running` process Agent, so a waking or working Agent keeps
its Project even when the root is gone. Phase alone decides for `Pending` and
`Running`, and the Project is listed as `kept ... agent=pending` or
`kept ... agent=running`. A lost host, for example after a reboot, leaves its
Agent recorded as `Running` until a running process owner or the start of the
tmux app finds it and makes it `Offline`. The Agent of an owner that ran in a
nested PID namespace is left alone, because its PIDs prove nothing outside.
`agent mark-offline` retires a lost host at once,
and `unregister project` removes a Project by name. A Project holding a claim file that cannot be read is listed as
`kept ... claim=unreadable`. For an `Offline` Agent, a dead claimant, a stop
request, or a claim that no longer matches protects nothing. The selection is
judged again under lock before deleting, and a Project that became kept refuses
the whole run with the reason. `delete` and `agent stop` on a named resource act
as before.

In foreground mode, keep stdin open: EOF, `SIGINT`, or `SIGTERM`
before resume releases the claim and exits 0. With `</dev/null` or a cron stdin,
the command ends immediately. After resume the command owns the provider and
reports its actual exit, as ordinary `agent resume` does.

Foreground default output starts with
`agent uid:<agent> pane uid:<pane> runtime=process foreground=claimed`;
successful resume then prints the existing `foreground=owned` result.
Detached claims report `foreground=detached claim=waiting`, and other selected
projections keep their format with ownership on stderr. `-o none` suppresses
output. The waiting flag cannot accompany a prompt or a tmux Agent.

While that exact claimant process lives, peer sends are accepted with
`held` / `target-awaiting-resume` and exit 0. Check `agent message status <ref>`;
do not resend. The oldest unexpired message becomes the original conversation's
first frame, retaining its untrusted coordination envelope. The remaining held
messages follow in acceptance order after each provider turn finishes, within
their deadlines. Two accepted at the same instant keep the order they were
stored in, except those handed to the ordinary held-message release, which
follow in message ref order. A send that reached its target just before the
claim stood is held for it in the same way instead of being pushed, whether a
sleeping owner or you made the claim. Successful receipts become `delivered`.
The first receipt retains the retired target generation; subsequent receipts
show the resumed generation with the same Agent, Pane, provider and
conversation incarnation.

The waiting Agent's own notices wake it the same way: a send whose `--source`
and target are both that Agent (a CI watch reporting back to it, for example),
and the answer to its `agent question ask`. They keep their place among other
peers' messages. This needs the same live claim, matching the Registry and not
being stopped. The waiting Agent still cannot send to any other Agent, and
`--reply-to` on its own message stays refused.

When a held message cannot wake the Agent, a `Process attention error`
notification is queued for a person. A message the provider was not given stays
`held` / `target-awaiting-resume`, in its place before the others. A sleeping
Agent [sleeps again](#idle-sleep) with them; any other claim ends, and the next
claim delivers all of them, once each and in order. This also holds when a
person's input started the failed wake; that input itself ends and is not run
later. Nothing tries the wake again by itself, and a message still held at its
deadline ends as `expired`. projmux cannot tell a provider that failed for a
moment from one that can never resume, for example because its conversation file
is gone or its login has ended: such messages stay held until their deadline.
Once the provider has the text, the receipt is `failed` with an unknown outcome
and nothing sends it again. Claude has it from its `init` message on, so a
message whose resume fails before `init` stays held. Codex has it once the turn
request is written, unless the server answers with an error. A message whose
deadline passes during the resume ends as `expired`. The notice
carries no message text. It lists as inactive, since no live generation backs
it, and `projmux notification ack <id>` removes it. A resume a person stopped
queues no notice.

A second claimant or ordinary resume is refused with `process-resume-owned`.
Without a live claim, sending to an Offline Agent keeps its existing refusal.
Claims use the exact OS process identity and a private state file; a restarted
claimant can replace a dead claim, including after `SIGKILL`, and wake preserved
messages. This does not automatically restart Agents. Resume failures leave the
conversation resumable and the selected message held; expired messages settle as
`expired`. A crash after a
frame might have been submitted settles that message as `failed` with
`outcomeUnknown`, without replaying it.

Claude explicit replies (`agent message send --reply-to`) use this deferred
route after the source's existing reply checks. Claude helpers run the binary
image used at SessionStart: helpers started before this feature was installed
retain the previous refusal until their Agent is relaunched. Installing the
binary does not replace those running helpers.

## Resuming after the Pane was deleted

`delete pane` on a process Agent removes the Pane row. The Agent keeps a record
of which process Pane was removed. A direct `agent resume` or `agent relaunch`
(CLI or SDK) restores the row under the same Pane UID when the retirement
evidence of the last generation pairs with the Agent's last termination, and
then runs on the process host as usual. `--dry-run`, `describe`, `get`, `list`
and SDK previews never write the row back.

Refusals the arguments alone decide, such as a Claude resume without a prompt, an
invalid `--model` or `--effort`, or a tmux socket on a process relaunch, come
before the row is written back. A relaunch is first planned as `--dry-run` plans
it, so what the preview refuses leaves the Registry unchanged too. A later
refusal, such as a missing provider binary or a failed launch, or a resume's
profile or workspace problem, can leave the restored Offline process Pane row in
place, even where the message says nothing was changed. The Agent, its conversation and its Pane UID are as before
the deletion, and calling again keeps exactly that one row.

When the deletion is recorded but no evidence pairs with it, resume and
relaunch refuse with `process-resume-not-resumable` rather than start the Agent
in tmux, also when the evidence disappears while the call waits for the Registry.
While a Codex host transfer of the Agent is pending, no row is restored and the
transfer's own recovery applies.
The SDK deadline and cancellation cover that wait, and agent settings reads report
the same host and refusal. When the Agent has a recorded conversation and is Offline or Failed,
the refusal names `projmux agent relaunch uid:<agent> --host tmux`, which moves
it to tmux on request. An Agent with neither a record nor evidence is treated
as a tmux Agent, as before. Opening the Agent in a tmux Pane clears the record.

A Pane deleted by an older projmux build leaves no record; the Agent is restored
only when the retirement evidence pairs. An older build keeps the record on the
Agent but ignores it.

## Moving an Agent between hosts

`agent relaunch --host process -- <first-prompt>` moves an interactive Claude
Agent to a foreground process owner by default. Add `--detach` for a new
independent owner after exact startup. `agent relaunch --host tmux` moves it back
to an interactive Pane after the process owner records the old child's actual
Wait. Both directions preserve the Agent UID and provider session, create a new
Pane, and remove the old Pane. Omitting `--host` keeps the current host.

Claude moves to process with a nonempty first prompt, including dry-run.
Codex can move without a prompt:

```sh
projmux agent relaunch <agent-ref> --host process --yes
projmux agent relaunch <agent-ref> --host tmux --yes
```

Codex keeps the same Agent, thread and rollout and creates a new Pane in either
direction. Moving to tmux takes no first prompt. Keep stdin open while the
process owner should run. Omitting `--host` retains the existing host.

`--dry-run -o json` reports `currentHost`, `targetHost`, and the additive
`host-changed` relaunch reason. Busy Agents require `--yes`. If the exact old writer's
retirement is unknown, no new child starts. A failed target launch retains the
previous launch recipe and conversation; follow its exact recovery command.


For tmux-to-process Codex moves, projmux freezes only the exact thread's broker
admission, drains admitted work, stops its interactive Pane, and waits until
the installed app server reports the thread absent from its complete loaded
list. An unsubscribe acknowledgement alone does not prove retirement. Other
threads and the shared daemon keep running. The new dedicated writer resumes
that thread and its settings before input is admitted. Moving back waits for
the dedicated child's actual exit before the shared endpoint resumes it.

If a move or its caller fails after retirement starts, the thread remains
fenced. Run the exact recovery command printed by the failed operation,
using `agent relaunch <agent-ref> --host tmux --yes` with the original socket
and without launch overrides or a prompt. Recovery first proves any target
writer stopped and checks the current source and target recipe; it refuses
unknown exits and changed state. It then resumes the original thread with a
fresh native activation and completes the reservation after that writer is
ready. Successful recovery retains the failed target's actual exit in the
private operation record. A dry-run or refusal starts no provider and changes
no stored recipe. The same instruction, sandbox and approval guards
apply to moves as to existing relaunch operations.

## Recovering a conversation after its owner was lost

Explicit CLI `agent resume <agent-ref> -- <prompt>` can recover a current
process conversation after both its owner and provider disappeared, including
across a reboot. The kernel must prove absence of both recorded PID, owner UID
and birth identities. A live identity, unreadable identity, or incomplete
conversation keeps the existing refusal. PID reuse does not revive the old
process identity. Read-only queries never record this convergence. Automatic
reattachment by other callers, deferred claims and relaunch retain their existing
behavior.

Resume rechecks the two identities inside its reservation transaction and
atomically records `reconcile`/`unknown` termination and reserves a fresh generation.
It preserves the Agent UID, Pane UID and Claude session or Codex thread.
`ResumeState` remains `unknown`: no exit code, signal or supervisor Wait is
invented. A record already retired as unknown, with no process identities left,
cannot use this recovery path.

The resume output warns `last turn may have been truncated`. The existing
`processSession.history` records that generation, its `interruptedTurnID` and
expired controls; an interrupted turn may be incomplete and is never replayed.
The same warning appears when the lost generation was already made `Offline`,
by `agent mark-offline` or by itself, before the resume.
The unknown termination receipt is preserved until a later actual termination
supersedes it. If startup fails before a child is spawned, the dead activation is
restored so a later explicit retry must prove absence again.

The retired generation's lease directory is removed only if it is still the
same inspected directory, belongs to the current UID, has mode 0700 and is empty.
Residual sockets and files are left for inspection; recovery never recursively
removes them.

### Explicit stop observation

After a successful explicit `agent stop` / SDK `StopAgent`, or the confirmed
process-Agent portion of `stop project` / SDK `StopProject`, the current
`ProcessSessionRecord` carries `StopRequested: true` (`stopRequested` in JSON).
Read it through SDK Pane resources or `describe pane -o json`. It records an
explicit request, not the identity of a human actor. A successful child-free
detached claim stop can carry the mark without creating a new Wait or termination
record; project stop retains its existing refusal of child-free claims.

The mark is written only after actual retirement/release, on the same binding.
The Agent is stopped whether or not the mark is written: when only the mark
cannot be recorded, the Stop still succeeds without it, and `agent stop` and
`stop project` say so on stderr. A newer generation in its place is still refused as stale. Failed or stale stops, natural
exits, internal delete/relaunch cleanup, and an ineffectual stop of an already
Offline natural exit do not add it. Repeated stops preserve an existing mark.
Resume candidates retain it and remain eligible: explicit resume is still allowed.
A new generation starts without it; restoring an unspawned resume reservation
restores the previous generation's record.

This is an optional observation in Registry schema 5, not a schema upgrade.
Missing or false means only “no recorded explicit stop request,” not proof that
no request occurred. False is omitted from JSON. Older writers may discard the
mark. It must never establish safety, ownership, retirement evidence, or permission
to resume; the actual Wait, classifications, and existing authority checks remain
unchanged. Plain output and flags are unchanged.
