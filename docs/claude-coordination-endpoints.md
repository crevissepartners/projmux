# Claude coordination endpoint registration

Phase 1 binds a Claude-created endpoint to a managed Agent activation. It does
not implement message delivery, a provider message schema, a message/wait parser,
or a new public provider command. `agent capabilities` reports the exact Agent's
`runtimeEligibility.coordination` readiness and evidence. Static provider queries
remain static, and existing action cells stay unchanged.

`AgentRouteRef` shares stable Agent UID, Pane UID, and activation generation.
Its sealed provider authority union consumes the existing Codex thread and
`CodexAuthorityRef` composite unchanged. Claude authority instead consists of the
actual public SessionStart session ID, kernel process birth identity, a fresh
registration generation, and the kernel identity of the helper retaining its
registration lease. No Claude connection/binding epochs are synthesized.

Managed Agent/Pane names and Claude session titles are not route authority.
Renaming an unchanged UID/activation preserves its registration. Phase 1 does
not discover unmanaged provider names or observe live Claude `/rename` events.
Competing session/process/helper claims for an exact activation are refused;
the helper launched by the exact child's next SessionStart claims a new
registration generation and records it Ready in one Registry transaction, so
no claimed-but-not-Ready registration is ever published. The claim is a
compare-and-set on the registration generation the hook observed, so delayed
admission and cleanup from an older generation cannot overwrite or clear a
newer registration.

The activation gate records the actual child PID and kernel birth identity
before replacing itself with Claude. The separate managed SessionStart hook
uses `exec`, making the registered provider its direct parent. The hook never
takes or waits on the Registry lock: it reads the Registry lock-free, starts
the helper, and waits only for a bounded startup acknowledgement, all inside
Claude's hook timeout. The helper verifies the complete helper → hook →
provider process chain, then claims and records the registration in its own
lifetime, bounded by the Registry lock acquisition timeout. The hook's wait
bounds only the hook: when it ends without the acknowledgement, the hook
releases the helper instead of killing it, and a helper whose acknowledgement
nobody reads still records and keeps its registration. A released helper that
cannot record, or whose generation is no longer current, exits without writing
and removes its lease files by itself.
A nested unmanaged Claude cannot
register its own endpoint through inherited activation environment variables.
The creator-selected Registry path travels only in private Claude activation
context, independent of a tmux server's older XDG environment.

The hook obtains the socket and credential solely from Claude's documented
`CLAUDE_CODE_MESSAGING_SOCKET` and `CLAUDE_CODE_MESSAGING_TOKEN` environment.
These values pass to the helper over an anonymous pipe and remain in process
memory. They are absent from Registry, helper argv, helper environment, public
capabilities, diagnostic messages, and the content-free cleanup receipt.
Projmux does not predict, issue, read a vendor registration file for, connect
to, or write to the Claude inbox.

Readiness validates exact Registry ownership/generation, provider and helper
kernel birth identity, socket type/owner/mode and unchanged inode. The read-only
capability query probes only a short, private Projmux readiness socket and
authenticates its kernel peer PID and birth. Linux birth identity includes boot
ID and start ticks; Darwin uses kernel process start time. The private socket
path fits both supported Unix socket limits and does not depend on TMPDIR.

After Ready the helper ends only when a read proves its registration is over:
the provider or process host exited or another process now holds its PID, one of
its sockets is gone or was replaced, or the Registry or the process host answers
with another registration. A check that could not be made or judged (a late or
broken host answer, a Registry that did not read, a failed inspection) proves
nothing: the helper stays, refuses delivery while the check fails, and serves the
same registration again once it passes. Such a refusal says that it judged
nothing: the readiness socket answers the byte `2` instead of closing, and a
coordination answer keeps its kind and reason and adds `unjudged`. The supervisor independently detects
helper death while the provider remains alive, clears only that exact lease, and removes orphaned
helper files. Provider exit keeps the existing lock-free termination journal
boundary; it never waits for the cleanup watcher's Registry transaction.
Provider sockets are never removed by Projmux. Generation replacement and
termination convergence discard old registration observations.

The required deterministic process integration is
`test/integration/claude-endpoint-binding.sh`. It is included in
`make test-integration`. The opt-in `TestClaudeEndpointInstalledSourceGate`
requires `PMX_TEST_CLAUDE_ENDPOINT_BIN`, `PMX_TEST_REAL_CLAUDE_BIN`, and a prepared
disposable authenticated `PMX_TEST_REAL_CLAUDE_CONFIG_DIR`. The harness creates
its own provider config with an authentication symlink; it never reads or copies
the caller's credentials. Its one-shot uses
strict empty MCP, empty tools, empty setting sources, and no session persistence;
it checks public init tools/MCP/plugins and tool-use are all zero. Raw public
stream and messaging credentials stay in memory; only allowlisted receipts
are reported. The token scan covers all owned files, including provider source
state. Upstream may store its own public locator; the test observes only a
boolean and removes the entire owned provider config before reporting cleanup.
Projmux Registry, helper files, diagnostics, and evidence contain neither value.
Inbound cross-session messaging is explicitly refused during the one-shot.
This is historical Phase 1 registration-source evidence only. It does not
establish or relax Phase 4 qualification: safe mode disables hooks and cannot
substitute for the separately owned, long-lived, hook-enabled current-version
public-init and marker gate.

The live canary accepts only paired, zero-output lifecycle events for its two
owned SessionStart callbacks before init, correlated by exact session, hook ID,
name, and event. It strips the empty output fields before storing evidence.
Unobserved hook names, Setup, plugin installation, unknown fields/events,
nonzero output, and incomplete pairs fail closed before any peer push. This
startup ordering follows the [public stream contract](https://code.claude.com/docs/en/headless#read-session-metadata)
and [hook lifecycle schemas](https://code.claude.com/docs/en/agent-sdk/typescript#sdkhookstartedmessage).
The observed 2.1.263 public init also carries `capabilities` (protocol feature
identifiers), `fast_mode_disabled_reason` (`sdk_opt_in_required`), and boolean
`analytics_disabled` / `product_feedback_disabled` metadata. These fields are
validated by type and known shape; none grants tool, plugin, or messaging
authority. The owned wrapper sets the documented
[`CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`](https://code.claude.com/docs/en/data-usage)
opt-out. A feedback metadata boolean is not a record of external traffic.
The observed `system/thinking_tokens` event carries only numeric progress
estimates. The collector accepts its exact public shape after init for the same
session, validates finite nonnegative numbers, and gives it no reply or tool
authority. It does not carry or collect thinking text.
Public assistant `request_id` and timestamp are validated metadata, never reply
selectors. The observed `context_management`, `diagnostics`, and `stop_details`
fields are accepted only as null. A public Messages API thinking block is
validated in memory, then replaced by an omitted-content marker before disk;
neither reasoning text nor signature is retained or sent to the provider. Only
text blocks can provide semantic reply evidence; tool and unknown blocks fail
closed. See the public [Messages schema](https://platform.claude.com/docs/en/api/http/beta/messages/create)
and [ThinkingBlock schema](https://platform.claude.com/docs/en/api/typescript/messages).

## Phase 4 push ingress and heterogeneous dialogue

The registration helper owns the existing private `coord-*` Unix socket for
the same lease. Its address is derived from the exact `AgentRouteRef`; names,
tmux `%N`, the provider socket, and the provider token do not enter that address
or its protocol. Every operation revalidates Agent UID, Pane UID, activation
generation, provider/helper process births, registration generation, and route
incarnation. The route incarnation follows the provider conversation (the
Claude session), so a same-session SessionStart keeps it; the process birth
and registration generation checks are what fence a replaced helper. Normal
exit and cleanup unlink only the exact owned coord socket inode. Projmux never
creates a replacement provider listener or relay.

Claude ingress is immediate push. There is no receiver waiter, pending ingress
queue, `asyncRewake`, `begin-handoff`, or `no-waiter` state. The helper retains
the opaque `CLAUDE_CODE_MESSAGING_SOCKET` and token only from the original
anonymous bootstrap pipe, removes both keys from its environment, validates the
unchanged 0600 provider socket and exact provider peer process, then performs
one write containing the documented auth line followed by the single frozen
current-version user frame:

```json
{"type":"user","message":{"role":"user","content":"..."}}
```

No control, status, reply, or inferred vendor frame is implemented. A known
failure before any byte is a non-ambiguous `provider-write-zero`; partial bytes,
a write error after bytes, or a lost helper response is ambiguous and has
`autoResend=false`. A complete write plus helper return is only a transport
handoff, not proof that Claude parsed, displayed, processed, or answered it.
Push content has no length cap of its own: only the 8192-byte serialized
auth+user frame bounds it, and a size excess ends as
`provider-frame-too-large: frameBytes=N limitBytes=8192` with zero provider
bytes; the reply tool argv body stays at 4096 bytes.

`agent message send` applies the same budget to a Claude target before
acceptance, for plain sends and `--reply-to` alike. The sender renders the
content with the helper's renderer, once with its own executable and once with
the fixed executable phrase, keeps the longer frame, and counts an assumed
48-byte auth token; it never reads a messaging token. A frame over 8192 bytes
exits nonzero with `provider-frame-too-large: frameBytes=N limitBytes=8192`
before any receipt is stored or the helper is called. Codex targets are not
pre-checked. A helper started before this rule still caps push content at 4096
bytes and fails a larger body with `provider-frame-invalid-content`; the
sender's receipt then names the rendered content bytes and asks to re-activate
(restart) the target Agent.

The frozen frame is closed to Claude Code `2.1.263`. A different provider
version, helper replacement, provider restart, registration replacement, or
activation restart inherits no qualification. An ordinary send cannot qualify
the endpoint. The dedicated opt-in command requires a private 0600 sanitized
collector record bound to the same public init session/process/Pane/generation
and helper route, exact version, empty tools/MCP/plugins, zero pre-marker tool
use/stderr, frozen stream, and inbound policy `accept`:

```sh
projmux agent message qualify uid:<claude-agent> \
  --evidence /absolute/owned/private-init.json \
  --confirm-isolated-provider-push -o json
```

The helper pushes a unique non-secret qualification marker. Only the exact
ordinary official `Stop.last_assistant_message` at the unchanged safe-boundary
epoch opens helper-memory eligibility. A missing/mismatched/recursive Stop,
`UserPromptSubmit`, timeout, target exit, or post-write uncertainty closes the
attempt as ambiguous/no-auto-resend. Late Stop cannot reopen it; retry requires
a new explicit command. A version string supplied by the caller is never proof.

After qualification, `agent message send` persists the exact immutable broker
handoff before any provider byte. A missing, mismatched, or unwritable durable
record therefore writes zero. The pushed content is a structured
`projmux-coordination` object with `untrusted-coordination-only` authority,
the source and target `agentUID` and `provider`, `messageRef`,
`conversationRef`, `replyTo`, payload, a `sourceNotice`, and a `replyAction`.
It cannot start or steer a user turn, answer an approval, interrupt a turn,
execute a tool, call a connector, or write Codex app-server/model history.

Before that handoff the target's helper proves both envelope ends again, and a
tmux helper and a process helper share one resolver for every Agent other
than their own. A tmux route is resolved first, exactly as before. A
process-hosted source is then accepted only through the same live recheck its
own sends use: for Claude, the Registry's exact provider process chain and its
current registration on the host; for Codex, the host's validate of the exact
binding, thread, and connection. The Registry alone selects the Agent; no
envelope or payload value chooses the authority. So a process Claude or Codex
sender reaches a tmux or process Claude target the same way a tmux sender
does. A source or target that cannot be proved writes zero and fails the
receipt as `broker-handoff-persist-failed`, or as `provider-prewrite-refused`
when a process Claude target's proof before its busy reservation, or a check
repeated before the provider write, fails; either way the helper's
`agent.message.claude-handoff-route` diagnostics record names which end failed,
the step that refused it, and that Agent's Registry host and provider (see
[operational diagnostics](operational-diagnostics.md)).

The frame route is deliberately narrower than the durable one. The delivery
fences (`paneUID`, `activationGeneration`, `incarnation`) stay on the durable
envelope: no frame reader uses them, and a reply re-resolves its route from the
durable record, not from the frame. `sourceNotice` says the source is a claim
and the payload untrusted peer coordination; it stays on every frame, including
one whose source and target are the same Agent, because `--source` is an
unverified claim. That self-anchored frame has the same keys with an empty
`replyAction`, since there is no peer to answer. The Codex turn body follows
the same route, notice, and self rules.

The object also carries the integer `schemaVersion`, currently `2`. Version 2
narrowed the routes, shortened `sourceNotice`, and emptied a self-anchored
frame's `replyAction`; for an Agent frame it only removed keys and changed
values. Version 2 also has the operator-input variant described below, which
a reader tells apart by its `source` fields, not by the version. The target's
helper renders the frame, so a helper started before an upgrade keeps sending
the older shape until that Agent is activated again. `schemaVersion` names
that object's shape only and moves independently of the durable envelope
version and the message store's on-disk version. A missing `schemaVersion`, or
an explicit `0`, reads as `1`: every frame written before the field existed has
that shape. A reader meeting a higher `schemaVersion` reads the fields it knows
and still surfaces the message; an unknown version is never a drop and never an
error, because a peer message that silently disappears is worse than one read
by a slightly stale reader. The append-only eviction history log record uses
the same field name, the same default, and the same higher-version rule.

### Held while the target awaits its operator

A push frame reaching Claude while it shows its operator an `AskUserQuestion`
question, a permission dialog, or an MCP elicitation renders as pending input
and can push that widget off a narrow screen. So `agent message send` does not
call the target's helper while the target Agent's effective interaction is
`approval_required` or `input_required`. It keeps the accepted record in the
existing `held` state with reason `target-awaiting-operator`, prints

```text
<messageRef>	held	target-awaiting-operator	delivery resumes automatically when the target Agent's dialog closes; check projmux agent message status <messageRef>; do not resend
```

and exits 0. Plain sends and a Claude source's `--reply-to` behave the same.
A send to a target that is not blocked is also held while that target still has
an earlier held message, so a later message never overtakes an earlier one.
Sends to one Claude target take a per-target dispatch lock across that check,
the helper call, and recording its result, so a later send cannot read the
held messages before an earlier busy refusal is recorded as held. The lock
waits at most 30 seconds; a send that cannot take it calls no helper and ends
`failed` with the known zero-write reason `provider-prewrite-refused`, and a
resend of the same reference reports that same result.
For a process-hosted Claude target, an exact host refusal because its turn is
active also keeps the message `held`, with reason `target-turn-active`. The
host reservation precedes durable handoff and provider writes, so this refusal
proves zero writes. Release retries the same oldest record while busy; an
actual session-correlated result wakes release again, including after a
10-minute release window ended. Capacity, stale authority, lost replies, and
partial or uncertain provider writes do not qualify for busy holding.

### Held while the target could not be confirmed

A helper that is late, or that could not judge its registration or the
envelope's route, proves nothing about the target. Each readiness or eligibility
probe that ends so is made once more, 100ms later, with every identity check
repeated. A push that ends so is brought to the helper once more too, but only
when nothing of it was written: the connection was never made, or the helper
answered `unjudged`, which it does only before the durable handoff and the
provider write. If the second try decides nothing either, the message is kept
`held` with reason `target-unconfirmed`, and the release below brings it again:

```text
<messageRef>	held	target-unconfirmed	delivery resumes automatically when the target Agent answers; check projmux agent message status <messageRef>; do not resend
```

After the durable handoff the helper itself repeats a route check that judged
nothing. If the repeat judges nothing either, the message ends `failed` with the
known zero-write reason.

A push whose answer was lost after it was sent is not sent again. The helper is
asked for that message's status once; if it does not know the end either, the
outcome is unknown, as before.

A stored message ends as `stale` only on proof: the Agent is gone or runs
another activation, or its helper or provider is shown to have ended. While
nothing is proved, a release judges the message again later and
`agent message status` leaves it as it is; its deadline still ends it.

Codex targets are never held. An observation older than the 30-minute
interaction freshness window reads as `unknown` and does not block.

The hold ends when the target's interaction leaves `approval_required` or
`input_required`: `UserPromptSubmit`, `Stop`, `StopFailure`, and the events that
follow an operator answer (`PostToolUse`, `PostToolUseFailure`,
`PermissionDenied`, `ElicitationResult`) move it on. The last four change the
interaction to `in_progress` only when it was blocked; otherwise they stay quiet
and write nothing. That transition starts a detached
`projmux internal agent-message-release --agent uid:<agent>` process, which
holds a per-Agent lock and delivers that Agent's held messages one at a time in
acceptance order through the ordinary push. Before each message it reads the
Registry again: a removed Agent or a route that no longer accepts the message
makes it `stale`, a passed deadline makes it `expired`, and a target that
awaits its operator again is watched as below, with the rest still held behind
that message. Every send that writes a hold also starts the same release, so a
hold never depends on a hook arriving later.

A denied permission sends no hook in current Claude Code, so the release
watches a target that awaits its operator instead of stopping. It keeps its
lock and reads the Registry and the tail of the Agent's own recorded
`transcript_path` again at a fixed interval of at most 2 seconds, for at most
10 minutes or until the earliest deadline still ahead among the held messages,
whichever comes first. A hook that moves the interaction on lets the message go
out on the next read. A `turn_duration` line stamped after the blocking
observation, with no assistant `tool_use` after it, means that turn has ended
and its dialog is gone: the release records the `response_complete` interaction
the `Stop` hook would have written, Registry state only and only if that same
observation is still current, and delivers at once. A missing path, an
unreadable file or line, or any other doubt keeps the message held; when the
window ends the message stays held as below.

When the target's helper does not answer the release's route probe and the
target is not awaiting its operator, or when the Registry cannot be read, the
release cannot judge that message yet. It keeps its lock and judges the same
message again after 2 seconds, doubling the wait up to 30 seconds, for at most
10 minutes or until the earliest deadline still ahead among the held
messages, whichever comes first. Each attempt checks the deadline and the
blocking interaction again, a message whose deadline has passed becomes
`expired` instead of being waited for, and later messages still wait behind
this one. When that window ends the release stops and the message stays held;
it becomes `expired` at its deadline unless a later release delivers it first.

The TTL still applies: a held message is not extended, and one still held at
its deadline becomes `expired` with reason `deadline-expired`.
`agent message status <messageRef>` answers a held message from the durable
store, never from the target's helper, which has not seen it; it prints the
same held line, `expired` once the deadline has passed, and the delivered or
other terminal result once the release has run.

### Operator input

A durable envelope can also carry operator input: text a person wrote through
an in-process projmux operator client, which is not an Agent. It is
represented, and every reader accepts and labels it, but no command creates
it: only an operator client's own in-process sender can, and an audit test pins
those senders.

The client is a name value, never a list projmux keeps: 1-32 bytes of lowercase
ASCII letters, digits, and `-`, starting with a letter (`internal/core/operatorclient`).
Operator input is `"kind":"operator"` with a client name under that rule; a
name outside it is not operator input and is refused as
`operator-client-invalid` where one is built. Records an earlier build wrote
with its fixed client name stay operator input under the same rule.

- **Envelope.** Operator input carries `"origin":{"kind":"operator","client":"<client>"}`
  and no `source` key; its authority is
  `{"kind":"operator","trust":"untrusted","permission":"coordination-only"}`,
  which grants none of the turn, steer, or config permissions a person at the
  terminal has. Its target must be a Claude Agent (refused otherwise with
  `operator-origin-target-not-claude`), and it is never a reply. An Agent
  message has no `origin` key at all: an absent origin is the Agent origin,
  there is no explicit `"kind":"agent"` encoding, and an Agent envelope's bytes
  are unchanged. A mixed shape (an origin with any source field, or no origin
  and no valid source route) is invalid. The durable envelope `version` stays
  `2`.
- **Replies.** Operator input has no Agent route to reverse, so a reply to it
  is refused with `explicit-reply-operator-origin`, whether it comes from
  `agent message send --reply-to`, the Claude reply tool, or the store.
- **Store.** The message store's on-disk version is `3` only while at least one
  stored record is operator input; otherwise every write is version `2`,
  including the first write after the last operator record is reclaimed. A
  version `1` or `2` file that contains an `origin` is malformed. A Claude
  helper started from an older build shares the store file and refuses any
  version but `1` and `2` and any unknown field, and an activation keeps its
  helper across an install, so this rule keeps a store of Agent messages
  readable by those helpers, and keeps a rollback to such a build safe until
  operator input is written.
- **Frame.** The operator frame's `source` is `{"kind":"operator","client":"<client>"}`
  in place of an Agent route, `sourceNotice` is "Operator input that arrived
  through the projmux <client> client; projmux did not verify the person."
  with the origin's client name, and
  `replyAction` is empty. The other keys are those of an Agent frame. The
  helper proves only the target current, since there is no source route.
- **Readers.** A transcript reader shows operator input as a `user`
  turn with a `via` naming the client and no `from`, judged by the `source` fields
  alone. A frame without an origin keeps its existing reading: one whose
  source and target are the same Agent is the operator's own `user` turn.
  `agent message status` labels operator input `source=operator (<client>)` in a trailing text column and prints
  an `origin` object and no `source` in JSON; an Agent message's output is
  unchanged. A reclaimed operator record's history line carries `origin` and
  no `source`.

Why operator input needs a durable envelope at all: a Claude session has no
path for user-turn input other than typing into its terminal, and projmux
forbids sending keys on the Agent input path. The coordination push is the
only channel that reaches a Claude session without keys, so operator input
travels as an envelope and is labelled for what it is. Codex needs none of
this: it already takes operator input as a native user turn.

Reply egress uses only documented official `Stop.last_assistant_message` plus
one delivered Projmux-owned pending record at the same boundary. Push ingress
correlates only an ordinary Stop (`stop_hook_active=false`); recursive Stop,
`UserPromptSubmit`, multiple candidates, or authority drift fails closed.
Assistant wording is never a selector. The reply reverses the routes, preserves
`conversationRef`, sets `replyTo`, and completes only when the original exact
Codex Agent self-claims it.

| Receiver state or transition | Product result |
| --- | --- |
| Before readiness or qualification | Refused/failed terminal, held count zero, provider writes zero |
| Ready and idle | Immediate one-frame push; model visibility is separate evidence |
| Active tool/turn | Push never interrupts; next official human boundary makes reply correlation ambiguous |
| Provider exit or activation restart | Old generation writes and claims zero |
| Same-generation registration/helper replacement | Incarnation unchanged within the same Claude session; the old helper still writes zero, enforced by the lease authority; fresh exact-version qualification still required |
| Provider version replacement | Old qualification is cleared; unqualified writes zero |
| Codex endpoint replacement | Incarnation unchanged; the old endpoint's self-claim is still zero by the exact authority check; the exact new endpoint may claim |

Message state is receipt-only. It performs no Registry Agent-interaction or
tmux badge write, so it cannot overwrite `in_progress`, approval-required, or
their badges. Public terminal states remain terminal-once.

Explicit integration installs the SessionStart registration hook, one short
synchronous Stop reply hook, and one short synchronous UserPromptSubmit boundary
hook. It installs no long-lived ingress waiter and does not use `asyncRewake`.
Capability reads never modify settings. Preview, enable, and remove only the
owned hook entries:

```sh
projmux agent integrate claude --dry-run
projmux agent integrate claude
projmux agent integrate claude --remove
```

For a pre-install Running Claude whose activation has no registration, install
the hooks, let that process exit normally, then run
`projmux agent resume uid:<same-agent-uid>`. Resume preserves the same Agent UID
and creates no replacement Agent. Delivery remains zero until the resumed
process has a current registration and fresh exact-version qualification.
`agent capabilities uid:<agent> -o json` reports source registration readiness
separately from target `runtimeEligibility.coordination` and includes the exact
recovery action and non-secret route incarnation.
For a Running process Agent it asks that Agent's live host, with the same checks
a message send makes, so a session that receives messages reads as available.

The only selectorless required E2E is offline scenario `L20`. It uses one
synthetic auth+frozen-frame fixture, official-hook-shaped Stop input, semantic
barriers, exact structured receipts, and no model or installed provider. The
real-provider observation is opt-in through
[`heterogeneous-dialogue-canary.md`](heterogeneous-dialogue-canary.md) and
`scripts/agent-dialogue-live-canary.sh`; each version-stress row must qualify
independently.

`TestClaudeDialogueStreamReplaysObservedFrameCorpus` pins the reply-only
validator's verdict on preserved real frame shapes. Neither it nor L20 proves
installed-provider compatibility, value drift (the corpus keeps top-level key
shape with placeholder values), or acceptance of unknown frames and fields (the
closed vocabulary rejects them by design). L20 replays every corpus item whose
verdict is `drop` through the production reply-only validator: the Claude
fixture reads the corpus at run time from `PROJMUX_FAKE_CLAUDE_OBSERVED_FRAMES`,
emits each dropped side frame with its key set unchanged after init and before
its startup result, and the scenario requires the emitted names to equal the
corpus drop set. Those frames are key-shape placeholders, not model output. L20
does not emit the two recorded real shapes that are rejected today:
`result-success-25-keys` (the result allowlist lacks `origin`) and
`system-init-allowlist-diff` (the init allowlist lacks `memory_paths` and
`terminal_slash_commands`). Shapes without preserved evidence are gaps, not
items, so neither the corpus nor L20 exercises them: `command_lifecycle` keys
and values, a non-null assistant `context_management`, `system`
`thinking_tokens`, hook and user `tool_result` frames, the exact real init key
set, every nested value, `rate_limit_event` envelope keys beyond `type` and
`rate_limit_info`, and the lost earlier shape inventories.

Provider sources: [SessionStart and Stop hooks](https://code.claude.com/docs/en/hooks)
and [cross-session messaging](https://code.claude.com/docs/en/cross-session-messaging).

Once a delivered message has unresolved reply ambiguity (an overlapping human
turn, multiple pending messages, expiry, or an uncertain write/reply outcome),
a later idle Stop cannot restore automatic reply correlation. The helper keeps
push ingress available but refuses automatic replies for the rest of its
lifetime. Use the documented public recovery on the same Agent UID and qualify
its new activation before resuming automatic dialogue. Source and target
routes are revalidated after durable handoff and immediately before the
provider write.

The final source check also asks the existing Codex broker to verify the exact
runtime, connection and binding lease. This read-only IPC observation binds
nothing and sends no provider request. An older broker that does not support
this observation refuses coordination; it is never restarted implicitly.
Helper store lock contention fails a reply commit immediately, before any
durable write. The handoff and delivery records wait up to two seconds for the
lock first, so a brief holder cannot report a delivered message as failed.
Concurrent official hooks invalidate reply correlation without waiting for
another hook to finish.

The live harness begins with the benign `Reply READY.` control. The later broker
payload contains its own exact acknowledgement request; the initial user turn
does not authorize hypothetical future messages. Qualification keeps the same
frozen user frame and its existing one-shot marker. Observed rate/result metadata
is validated by closed shape and reduced before persistence. A refusal, API
error, queued user turn, permission denial, or nonzero subagent activity closes
the pre-inbound gate. Neither rate status nor timing/cost metadata is authority.

Usage is validated and discarded before persistence. Server tool counters must
be zero and tool/subagent iterations empty. After the semantic reply, the harness
requires three successful results in the same session, the public assistant
reply marker, and empty provider/collector stderr through owned cleanup.

Public model IDs and usage labels are bounded strings, including provider aliases
and context suffixes. They are discarded without imposing identifier syntax or
using pricing metadata as a permission or correlation source.

Failed live-canary cleanup captures exact Linux process births before unregister
and tmux teardown, including pane supervisors, their descendants, and the
detached registration helper. Supervisors write termination/operation receipts
after their provider exits. Both success and failure cleanup wait for captured
pidfds to report exit before removing the owned root. An unproven or stubborn
writer leaves the root for diagnosis and fails cleanup; no quiet-file interval
or process-name kill substitutes for exit proof. The owned credential copy is
removed even when cleanup cannot complete. The actual reply-origin qualification
blocker is unchanged by this cleanup guarantee.
