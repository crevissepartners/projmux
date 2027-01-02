# Go SDK

## Config and state paths

`ResolvePaths(ResolvePathsOptions{})` returns `Paths{ConfigDir, StateDir}`
using the CLI's HOME/XDG resolver, without constructing a Client. Both paths
include the `projmux` suffix. It reads no files (including locale, profiles,
guidance or Registry), creates no directories, changes no environment variables,
and contacts no tmux server or provider. Existence and write access are not
checked. Effects inside caller-supplied callbacks belong to the caller.

```go
paths, err := projmux.ResolvePaths(projmux.ResolvePathsOptions{})
if errors.Is(err, projmux.ErrHomeDirRequired) {
    // Ask the operator to provide HOME or the missing absolute XDG home.
    return err
}
if err != nil { return err }
settingsPath := filepath.Join(paths.ConfigDir, "web.toml")
```

`HomeDir func() (string, error)` and `LookupEnv func(string) string` callbacks
allow explicit inputs. Each nil callback independently uses `os.UserHomeDir`
or `os.Getenv`; a callback returning an empty string does not request a fallback.
`ResolvePathsOptions.HomeDir` is unrelated to `Options.HomeDir`, which selects
the home for session naming and for the Client's provider files and processes.
It changes neither config nor state directories.

Resolution calls HomeDir first. If it fails, the error is wrapped as
`resolve home directory: %w` and no environment callback runs. Otherwise it
collects `XDG_CONFIG_HOME`, then `XDG_STATE_HOME`, before resolving config and
then state. Absolute XDG values are whitespace-trimmed and cleaned. Blank,
relative and literal tilde XDG values are treated as unset, using
`HOME/.config/projmux` or `HOME/.local/state/projmux`. Relative HOME values and
spaces within HOME retain the CLI's existing path semantics.

When HomeDir successfully returns an empty or blank home with no error, two
absolute XDG homes still succeed. With the default nil HomeDir callback, an
unset or empty HOME causes `os.UserHomeDir` to fail before XDG inputs are read,
even when both XDG homes are absolute. That OS error is wrapped as
`resolve home directory: $HOME is not defined` and does not match
`ErrHomeDirRequired`. After HomeDir succeeds, a missing fallback
returns the existing error text `HOME or an absolute XDG_CONFIG_HOME is required`
or `HOME or an absolute XDG_STATE_HOME is required`, matching the public
`ErrHomeDirRequired` sentinel through `errors.Is`. Config errors take precedence,
but both environment callbacks have already run. Every error returns zero Paths;
wrapped callback errors retain their original cause.

`MaxProjectLinkRulesBytes` and `MaxAgentGuidanceBytes` are the byte limits the
SDK's own validators enforce, defined by them rather than copied. A stored
link rules file larger than `MaxProjectLinkRulesBytes` is a
`CodeLinkRulesUnreadable` read refusal, and rules whose stored encoding would
be larger are a `CodeInvalidLinkRules` write refusal on field `links`. Host-global
or Project guidance larger than `MaxAgentGuidanceBytes` is a
`CodeAgentGuidanceTooLarge` refusal. Rules or Project guidance of exactly the
limit are accepted. Host-global guidance is also refused with
`CodeAgentGuidanceTooLarge` when, while guidance is enabled, the built-in text,
the process note, fragments and it together would be larger than the same
limit; `AssembledBytes` and `ProcessAssembledBytes` report those sizes.
A caller that bounds a JSON request body before decoding it should leave room
for escaping, at most six bytes per input byte, so that one byte past the limit
still reaches the validator and gets its refusal rather than a transport error.

### Config file paths

These `Paths` methods compute, from `ConfigDir` and `StateDir` alone, the
setting files a frontend reads or watches. Each returns what the CLI uses for
the same directories, pinned by `TestPathsFileGettersEqualInternal`. They read
nothing, the file need not exist, and they compute only these 15 paths; they
never resolve a directory themselves, so `ResolvePaths` remains the way to
obtain both directories.

| Method | File |
| --- | --- |
| `PinFile()`, `GlobalConfigFile()` | persistent pin state; the optional global `config.toml` |
| `AgentQuestionWindowSecondsFile()`, `AgentQuestionAnsweringFile()` | saved question window seconds and answering way |
| `AgentApprovalWindowSecondsFile()`, `AgentApprovalAnsweringFile()` | saved permission window seconds and answering way |
| `TmuxAISplitModeFile()`, `AIEnabledAgentsFile()` | TUI AI split mode; enabled AI agent providers |
| `StatusbarNotificationsHUDVisibilityFile()`, `StatusbarAgentUsageHUDVisibilityFile()` | HUD visibility leaves |
| `StatusbarGitVisibilityFile()`, `StatusbarClockVisibilityFile()`, `StatusbarProjectVisibilityFile()` | segment visibility leaves |
| `StatusbarDefaultsFile()`, `LiveResourcesFile()` | central statusbar defaults; live resources toggle |

`Paths.RegistryFile()` is separate from these 15 setting files: it returns the
Registry file the CLI reads and writes for `StateDir`, pinned by
`TestPathsRegistryFileEqualsInternal`. It only computes the path; the file need
not exist.

### Default Codex model reader

`ListDefaultCodexModels(ctx)` returns the Codex model suggestions from the same
reader `Client.Models` uses when `Options.CodexModelLister` is nil. It attaches
to the existing endpoint through its official read-only probe and proxy and
never starts, stops or configures the daemon. It adds no bound beyond the attach's own
probe timeout (the 15 second bound belongs to `Client.Models`), so pass a context with a deadline; an expired
context fails with its error and starts nothing. `Client.Models` still returns
the Claude list for Claude and refuses unsupported providers.

## Host-global Agent guidance

`ReadAgentGuidance(ctx)` returns `core.AgentGuidanceFile`: user-file presence,
text, byte count, digest, revision, limit, path, and built-in `DefaultText` /
`DefaultDigest`. It performs no migration or writes.
`ValidateAgentGuidance(ctx, content)` returns `core.AgentGuidanceValidation`,
including both effective assembly sizes and the revision of current inputs,
without creating directories, locks, receipts, policy, or snapshots.

Pass that revision to `WriteAgentGuidance(ctx, content, revision)` or
`ResetAgentGuidance(ctx, revision)`. Writes recheck current inputs and candidate
validation under the shared policy lock. A changed user file, policy, or active
fragment input produces `CodeAgentGuidanceStale`; read/validate again.
`CodeAgentGuidanceInvalid`, `CodeAgentGuidanceTooLarge`, and
`CodeAgentGuidanceUnreadable` classify other editing failures. Refusals retain
the underlying error through `errors.Is` / `errors.As`; context cancellation
is returned as a context error. External editors ignoring the lock are outside
the concurrency guarantee. Reset retains the existing multi-file limitation:
user removal can succeed before policy restoration fails.

`InspectAgentGuidance(ctx, process)` and
`SetAgentGuidanceEnabled(ctx, fragment, enabled)` correspond to existing CLI
show/enable/disable behavior. Inspection includes first-use migration. Its
Go-only `Source` metadata reports the existing assembly classification
(`default`, `file`, or `off`) and is omitted from JSON. An empty
fragment selects the whole switch; a basename selects its fragment mask.
See [guidance editing](configuration.md#editing-host-global-agent-guidance)
for JSON fields, the UTF-8/NUL and 64 KiB limits, and policy preservation.

## Host resource support

`projmux.ResourcesSupported() bool` reports whether the current build supports
statusbar host resources: Linux (including WSL) and macOS with cgo return `true`;
macOS without cgo returns `false`. No Client, context, or configuration path is
needed, and there is no error or refusal result.

```go
supported := projmux.ResourcesSupported()
```

This call does not sample metrics, update the CPU cache, read or write files,
or contact a runtime, CLI, or provider. It does not read or change the saved or
effective resources setting; `GetConfig(ConfigStatusbarResources)` retains its
existing central configuration meaning.

## Host system samples

`Client.SampleSystem(ctx)` returns `core.SystemSample` with `Supported` and
nullable integer `CPUPercent`/`MemoryPercent` (0–100). It uses the existing
[statusbar host sampler](configuration.md#live-system-resources): Linux/WSL
procfs, or macOS Mach statistics and `hw.memsize` when built with cgo. macOS
without cgo is unsupported. WSL reports the Linux guest/VM view. These values
describe the host, without attribution to a Project, Window, Pane or Agent.
No metrics process or provider API is called.

```go
client, err := projmux.NewClient(projmux.Options{StateDir: "/absolute/projmux-state"})
if err != nil { return err }
sample, err := client.SampleSystem(ctx)
if err != nil { return err }
if sample.Supported && sample.MemoryPercent != nil {
    fmt.Println(*sample.MemoryPercent)
}
```

Sampling **updates the CPU delta cache**, so this is not an effect-free read.
The only write destination is `live-resources-sample.json` under the explicit
`Options.StateDir`, or the HOME/XDG state directory captured by `NewClient`.
Clients sharing that directory also share the statusbar's CPU reference; a
sample can change the next caller's delta interval. References older than 30
seconds are replaced without a CPU percentage. The first sample, invalid or
reset counters, or unavailable inputs can also yield nil. Memory availability
is independent of CPU availability. `Supported=false` means the platform has
no sampler, with both percentages nil; `Supported=true` does not guarantee
either percentage is available. Cache failures retain the sampler's best
effort behavior and are not returned as errors.

An already-canceled context prevents sampling and cache writes. Cancellation
after the synchronous sampler starts does not undo its effects. Each returned
pointer belongs to the caller. Sampling neither reads nor changes statusbar
enablement and does not collect usage history; explicit SDK sampling works
independently of the Resources display setting. Existing CLI/statusbar behavior
is unchanged.

## Deletion preflight

See [Agent deletion protection](registry.md#agent-deletion-protection).

`Client.PreflightDelete(ctx, core.DeleteRequest{Kind: core.KindAgent, Ref: "uid:..."})`
checks the Registry cascade without runtime access or writes, including process
Agents and Project graphs. Call it before stopping a provider for deletion.
Protected Agents produce `*projmux.Refusal` with `CodeAgentProtected`
(`agent-protected`) and `AgentUID` identifying the protected Agent, without
parsing the message. This is the same token used by CLI delete, unregister and prune.
`Delete` and `UnregisterProject` also check previews and locked execution.
Preflight is a snapshot check, not authorization for a later runtime effect;
frontends must still use the deletion executor's locked admission when executing.
Remove the label with `projmux label agent <ref> projmux.io/protected-`
before retrying.

Each `DeletePlan.Targets[i].Owner` carries the target's owner chain exactly as
the CLI delete plan prints it after `owner=`, for example
`project/alpha window/main`. It is empty for a target without an owner, such as
the Project `UnregisterProject` removes, and cascade `Descendants` have no owner.

`Client.Delete` returns the CLI's process Agent classification in
`DeleteResult.Processes`: AgentUID, WindowUID, RootKind, RootUID, Runtime,
Evidence and HostPID. Dry runs and confirmation refusals include the reviewed
plan; a committed deletion includes the final classification, including
`stopped` after an owner Stop and confirmed Wait. Execution errors retain the
preflight evidence, which does not prove that the runtime is still unchanged.
Runtime is the CLI's live classification, separate from Registry Agent phase;
HostPID is zero when no live owner PID is reported. The returned slice belongs
to the caller. Owner credentials and private admission evidence are excluded.
`PreflightDelete` continues to check Registry protection without runtime access.

For tmux Agent cleanup, `Client.Delete` with `KindAgent` finds tmux only in
absolute directories on the PATH captured when the Client was created, even
if the ambient PATH later changes. A missing captured tmux or cleanup failure
is returned to the caller. Relative PATH entries and Clients created without
tmux on their captured PATH are not supported by this guarantee. No tmux
executable option is added: `Options.ProjmuxExecutable` names projmux, not
tmux. CLI behavior and SDK Window/Pane deletion are unchanged.

`Client.Delete` addresses tmux through `DeleteRequest.SocketName`, a socket name
as the CLI's `--socket`, or `DeleteRequest.SocketPath`, an absolute path as
`--socket-path`. Setting both is refused with `runtime-request-invalid`. Either
one replaces `Options.SocketPath`, and a blank `SocketName` is unset. When all
three are empty a tmux plan is refused with `delete-transport-required`: no app
or default socket is assumed.

A name reaches a server that is not running, which a path known only from a
running server cannot. With `SocketName: "projmux"` and no server, the result is
the CLI's for `--socket projmux`: a Window is planned and deleted from the
Registry only, with no tmux target, and a Pane or Agent is refused with
`delete-runtime-refused` because an absent server is no deletion authority for
it.

For all three kinds the name is passed to tmux as `-L`, so tmux itself resolves
it below `TMUX_TMPDIR` and applies its own socket directory checks. `KindAgent`
runs tmux in the captured environment described above, so the Client captures
`TMUX_TMPDIR` together with PATH when it is created and Agent deletion, no other
operation, passes it to tmux; an empty value is not passed. For Window and Pane,
tmux inherits the environment at call time; they differ from Agent only if the
process changes `TMUX_TMPDIR` after `NewClient`.

When a tmux command of an Agent delete fails, the refusal message names that
command and its arguments, as the CLI's does.

Instruction/profile metadata, process input UI descriptors, question session
metadata and running Agent aggregates that the corresponding CLI output does
not expose are outside these result projections. Existing `ListProfiles.Valid`
and capabilities `Agent.Phase` remain available on those separate reads.

## Shell Window and Pane creation

`Client.CreateWindow(ctx, core.CreateWindowRequest{Project: "uid:..."})` creates
one shell Window. `Client.CreatePane(ctx, core.CreatePaneRequest{Project:
"uid:...", Window: "uid:...", Placement: "right", CwdFrom: "project"})` creates
one shell Pane, using the stored Window anchor unless `Pane` names another one.
Results include the CLI JSON projection and operation receipt.

Set `Options.ProjmuxExecutable` to an absolute executable from the same projmux
build as the SDK for supervised shell children. No PATH search or implicit
executable fallback is performed. Request `SocketPath` overrides the Option;
explicit sockets require a live server with exact PID, resource UID and root
proof. The empty route uses the app server and can start it. SDK calls can record `create.outcome` measurements through the optional
`Options.CreateRecorder` described below.


## tmux Agent creation

`Client.CreateAgent(ctx, core.CreateAgentRequest{Project: "uid:...", Window:
"uid:...", Provider: "claude", Name: "worker"})` creates one tmux Agent through
the same transaction, provider launch plan, hooks and rollback as the CLI.
It supports Claude, Antigravity, native prompted Codex, payload-free Codex and
`InteractiveOnly` Codex.
`Pane` selects an optional anchor; `Creator` accepts only an explicit `uid:`
Agent declaration and records `creator-basis=explicit` without inferring a caller.
`Operator: core.NewOperatorCreator("<client>")` records an in-process operator
client as the creator (`creator-basis=operator`) on the Agent and its Pane,
under the same rule as the CLI's in-process operator seam. It takes precedence
over `Creator`, which must still name an Agent and is then reported in
`Notices` with the CLI's stderr line
`creator declaration not recorded: operator-client (--creator uid:<agent>)`.
`core.OperatorCreator` has no exported field, so decoded request data (JSON, a
form, a `Creator` string) never names an operator; its zero value names none. A
client name outside the operator client rule refuses with
`CodeCreateCreatorInvalid` before anything changes. The SDK does not know who
called it: attaching `Operator` only for a request the operator made is the
caller's responsibility. Detached process creates carry it to the owner route as
a typed request field, never as argv.
Profiles, instructions, model, effort, workspace roots and placement use the
CLI's existing validation. Set `Options.ProjmuxExecutable` from the same build.

`Client.PreflightCreateAgent(ctx, req)` answers, before the caller creates a
Window for the Agent, the refusals `CreateAgent` would give the same
`CreateAgentRequest` for its profile, instructions and model, with the same
`Code` and message as `CreateAgent` and `projmux create agent`. It runs the
checks `CreateAgent` runs before its first effect, in the same order, and reads
the stored instructions the request or its profile names; it writes nothing,
runs no tmux command and starts no process. `Window` may be empty, and a named
Window or Pane is only parsed, not resolved. A process request is first refused
as `CreateAgent` refuses its shape, and a provider its profile chooses must be
Claude, Codex, Antigravity or Grok. Without a refusal it returns `core.CreateAgentPreflight` with
the provider the create will run, the profile's when the request names none.
It does not authorize the create: `CreateAgent` checks again, so settings
changed in between decide. It cannot answer what only the create's effects
reveal: a Window or Pane that does not resolve, an instructions or profile
settings snapshot that cannot be written, Codex native preparation, a missing
Project root or the workspace. A request with more than one defect can meet a
different first refusal in the detached process creator, which checks in
another order.

Prompted Codex uses the existing official app-server endpoint and the CLI's native
thread/start and initial turn path. Instructions and profile settings are applied
when the thread starts. The captured provider PATH, CODEX_HOME and HomeDir reach
read-only readiness probes, proxy connections, the tmux attachment and the
observer child. Config, State and Registry routing is explicit throughout;
provider state is a separate domain. This does not start or restart a daemon.
An unavailable endpoint refuses with `CodeCreateNativeCodexUnavailable` before
resources are committed. An indeterminate provider RPC is never retried or
silently switched to another launch lane. SDK Codex resume uses the same native endpoint.

An activation timeout or failure after commit preserves the Agent and Pane.
`CreateAgent` returns their projection, receipt and PaneID **together with**
`CodeCreateActivationUnconfirmed`; inspect the returned Agent before retrying.
Context cancellation prevents admission only. The tmux server owns an admitted
provider's lifetime, and cancelling the caller does not stop it.

`Client.CreateWindowFromIntent(ctx, intent)` creates a new Window in an explicit
Project from one `core.WindowCreateIntent`, with either its shell Pane (`Agent`
nil) or a new Agent, in one transaction. A tmux Agent commits the shape
`projmux create window --provider` commits: the Agent's Pane splits off the
Window's initial shell, the shell is retired, and the Window holds only the
Agent Pane. A failure on the way leaves neither the Window nor the Agent. A
process Agent requires `Detach` and goes through the process creator, which
reserves and rolls back the Window together with the Agent. `Host` defaults to
tmux; no host is inferred from the config. `Name` and `Labels` are the
Window's; `Agent.Name` and `Agent.Labels` are the Agent's. The Agent has its
name from the start, so its first session history row records it. Empty
`Agent.Name` generates one, the Agent's UID. The preflight and the create both
refuse an invalid name (`CodeResourceNameInvalid`) and a taken one
(`CodeResourceNameConflict`) before anything is created. A name is taken when
another Agent of the Project has it, or a Pane has `<name>-pane`, the name the
Agent's Pane gets.

The Agent half is checked by the validator `CreateAgent` runs, so its refusals
keep `CreateAgent`'s `Code` and words, and `Creator` and `Operator` follow
`CreateAgent`'s precedence. `Agent.CwdFrom` `pane` with an exact `uid:`
`Agent.CwdPane` of the same Project starts the Agent in that Pane's directory
under the split rule: inside the Project tree it is used, otherwise the Agent
starts in the Project root and `Notices` carries the fallback line. A tmux
create always refuses a provider the providers setting has switched off;
`RequireEnabledProvider` asks the same of a process intent, in the preflight
and again in the create. `Client.PreflightWindowIntent(ctx, intent)` runs every check the
create runs before its first effect and returns `core.WindowIntentPreview`
(shell, host, provider, profile, cwd source); like `PreflightCreateAgent` it
writes nothing and does not authorize the create.

`Client.ListResumeCandidates(ctx, core.ResumeCandidateQuery{Project, Provider, Cwd})`
lists the recorded sessions the CLI resume picker lists for the same
directory, in the same order: the same enabled providers, scan depth, row
limit, per-provider budgets, Codex catalog routes and collision rules. `Cwd`
is absolute and defaults to the Project root; `Provider` empty lists every
enabled provider. A `core.ResumeCandidate` carries what a selection needs
(`Provider`, `Conversation`, `Source`, `Cwd`) and the row summary (`Title`,
`Branch`, `UpdatedAt`). For Claude transcripts and Codex rollouts these come
from at most the first 100 lines of each file scanned, so `Title` can be text
of the conversation; the last messages and the turn count the picker shows for
a focused row are not read. Reading the
Codex catalog may start the default Codex app-server proxy, as the picker
does. Each call runs its own discovery and shares no state with another call.

`Agent.Resume` names one candidate to continue in the new Agent, on tmux only:
a process intent with `Resume` is refused before any effect, with no tmux
fallback. The Agent inherits its launch values and profile from the Agents
that record the conversation, as the picker's create does, so `Profile`,
`Instructions`, `Model`, `Effort`, `Payload` and `CwdFrom` `pane` are refused
with it, and `Agent.Provider`, when set, must equal `Resume.Provider`. For a
Claude, Antigravity or Codex rollout selection the preflight and the create
both list the selection's directory again, without the Codex catalog, and
refuse a selection that is no longer a candidate (`resume-candidate-stale`)
before any effect; inside the transaction, holders that disagree about the
profile refuse the create. The new Agent records the conversation as its
session in the same transaction.

A Codex app-server candidate resumes on the native lane, as the picker's
create does: the thread is resumed on the default Codex app-server endpoint
of its state domain with the policy of the inherited profile, and the new
Pane attaches to it. The preflight checks only its shape and does not read
the Codex catalog; the create finds the row again in the catalog right
before its transaction and refuses before any effect a row that is gone
(`resume-candidate-stale`) or whose endpoint or generation no longer
resolves to a current route.

`core.WindowIntentResult` carries the Window, the Agent, the `create.window`
receipt with the Agent row, the remaining PaneID and, for process, the
`Binding`. An unconfirmed tmux activation returns them together with
`CodeCreateActivationUnconfirmed`; a process startup failure returns a
`Refusal` whose `CreateProcessError` keeps the exact recovery references.

`Client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:..."})` rebinds an
Offline or Failed Claude, Antigravity or native Codex tmux Agent to a new Pane, preserving its
Agent UID and provider conversation. Project and Window optionally scope Ref;
Model, Effort and SocketPath use the CLI's resume rules.
The result includes Agent, Projection, Receipt, PaneID and notices. It returns
immediately after commit, without waiting for activation acknowledgement,
like CLI `agent resume`; transaction failures roll back. Cancellation prevents
admission only. Process targets, including retired process candidates, return
`CodeResumeProcessUnsupported`. Native Codex resumes the exact stored thread with current profile policy, model
and effort settings on its stored state domain or the current default endpoint
of that same domain. Missing native lifecycle, a different provider state domain
or a still-listening retired endpoint refuses with `CodeResumeNativeCodexUnavailable`.
No new thread or turn is submitted, and an uncertain resume RPC is never retried.
`CodeResumeNativeCodexUnsupported` remains exported for source compatibility.
The captured HOME, CODEX_HOME and PATH also reach resume proxies, attachment and
observer recovery; Config, State, Registry, executable and tmux socket stay explicit. Prompt input is not
exposed. The same `Options.ProjmuxExecutable` contract applies. The tmux CLI
rejects `-o`; the SDK receipt uses its shared operation receipt model.

`ResumeAgent` and `RelaunchAgent` take no Labels input and do not change the
labels of the Agent they act on. Tests cover a process Agent resumed after its
host was lost and a Claude Agent relaunched from tmux to process and back; both
keep the labels a caller set.


Invalid `Options.ProjmuxExecutable` values in `ResumeAgent` and `RelaunchAgent`
now return `CodeExecutableInvalid` (`executable-invalid`) before effects, replacing
their previous `CodeCreateExecutableInvalid` result. Consumers matching those
errors should update their code checks. `CreateAgent`, `CreateWindow`, and
`CreatePane` retain `CodeCreateExecutableInvalid` (`create-executable-invalid`);
the existing constant remains exported. Tmux relaunch dry runs and unchanged
plans retain their behavior without requiring an executable. Process planning
requires the same-build executable for its internal owned executor.


## Optional create outcome recording

Set `Options.CreateRecorder` to a `func(projmux.CreateOutcome) error` to receive
one measurement per Window, Pane, Agent or Resume transaction. All types are
public; an embedding application needs no `internal` imports. Nil disables
recording. The SDK neither chooses a journal path nor reads environment variables
for recording. The caller owns the sink, its run ID and journal formatting.

```go
client, err := projmux.NewClient(projmux.Options{
    ConfigDir: "/absolute/config/projmux",
    StateDir: "/absolute/state/projmux",
    ProjmuxExecutable: "/absolute/bin/projmux",
    CreateRecorder: func(outcome projmux.CreateOutcome) error {
        // Append to your explicitly configured sink here.
        // Kind: window/pane/agent/resume; Result: success/error.
        return recordCreateOutcome(outcome)
    },
})
```

The callback runs synchronously after the Registry lock is released and all
transaction rollback and lease cleanup finish. Input validation and cancellation
before transaction admission produce no callback. A route refusal after admission
produces an error outcome with no lock timing. Each admitted transaction records
separately, including multiple calls on one Client. A successful commit records
success even if later projection or Agent activation acknowledgement fails;
inspect the method's result and error for that later failure.

`Duration` includes transaction execution and cleanup, excluding recording.
`LockHeld` starts at mutation entry and ends when Store update returns, excluding
lock wait. `Phases` tiles that hold with guard, first reconcile, operation, second
reconcile, reproof and store write/unlock; nil marks a phase never entered.
`SpawnToRelease`, for Agent/Resume only, measures the first supervised child spawn
through Store update return. These are the CLI's raw measurements, before journal
rounding/clamping. To preserve its event shape, write `create.outcome`, component
`create`, operation `Kind`, result `Result`, and duration/lock/phase/spawn fields in
milliseconds. Omit nil fields; the CLI clamps lock to duration and spawn to lock,
and drops phase fields if their rounded sum exceeds lock.

All duration pointers belong to the callback and can be retained or changed.
Errors and panics from the callback are ignored; they cannot alter the creation
result. Keep the callback short: its execution delays the method's return.
Concurrent Client methods may invoke it concurrently, so synchronize shared sinks.
The SDK starts no recording goroutine and does not retry failed records.

## Central default host setting

The central default host preference is available through
`GetConfig(ctx, core.ConfigAgentHost)` and
`SetConfig(ctx, core.ConfigUpdate{Key: core.ConfigAgentHost, DefaultHost: &host})`.
`ConfigValue.DefaultHost` is `tmux` (default) or `process`; a nil update pointer
preserves the saved value. Invalid input returns `CodeConfigValueInvalid`
and cancellation before admission writes nothing. This API uses the client's
explicit ConfigDir and the same `agent-default-host` file as the CLI and Settings.
It stores the preference only; SDK creation keeps its existing tmux contract.

## Central idle Agent sleep setting

`GetConfig(ctx, core.ConfigAgentIdleSleep)` and
`SetConfig(ctx, core.ConfigUpdate{Key: core.ConfigAgentIdleSleep, SleepAfter: &after})`
read and write the same `agent-idle-sleep` file as
`config agent-idle-sleep` and Settings. `ConfigValue.SleepAfter` is `off` or a
duration of at least one minute; the default is `30m`. A nil update pointer
preserves the saved value. Invalid input returns `CodeConfigValueInvalid` and
writes nothing. A detached headless Claude Agent follows the setting; see
[Idle sleep](process-host-operations.md#idle-sleep).

## Central resources, mode and visibility

`GetConfig` and `SetConfig` also accept these additive keys:

| Key | Read field | Update field | Default |
| --- | --- | --- | --- |
| `core.ConfigStatusbarResources` (`statusbar.resources`) | `Resources *core.ConfigToggleState` | `Resources *string` (`on`/`off`) | `off` |
| `core.ConfigAIDefaultMode` (`ai.defaultMode`) | `DefaultMode string` | `DefaultMode *string` | `selective` |
| `core.ConfigStatusbarVisibility` (`statusbar.visibility`) | `Visibility []core.ConfigVisibilityState` | `Visibility map[string]string` patch | `on`, except Codex 5h `off` |

Modes are `claude`, `codex`, `antigravity`, `selective`, `resume`, and `shell`
(case sensitive). Nil pointers and an empty visibility patch preserve storage.
Toggle states contain `Effective`, `Saved`, `Source`, and `Invalid`; visibility
states also contain `Key`, sorted ascending. Resources source is `default` or
`saved`; visibility source is `default` or `central`. Existing loader semantics
apply: invalid resource text appears in `Invalid`, while invalid central
visibility values are omitted by the loader and read as built-in defaults.
The three new read fields use `omitempty`, preserving existing five-key JSON.

Central visibility keys are `notifications-hud`, `agent-usage-hud`, `project`,
`working-directory`, `git`, `clock`, `agent-usage-provider-claude`,
`agent-usage-provider-codex`, `agent-usage-window-claude-5h`,
`agent-usage-window-claude-weekly`, `agent-usage-window-codex-5h`, and
`agent-usage-window-codex-weekly`. `settings-launcher` is TUI only and refused.
A patch validates every leaf and value before one atomic replacement of
`statusbar-defaults.json`. It preserves unspecified leaves, invalid untouched
values, and unknown stored fields. Concurrent writers are not serialized;
there is no compare-and-swap guarantee.

These methods use only the client's explicit central ConfigDir. Invalid
keys/leaves return `CodeConfigKeyInvalid`; invalid values return
`CodeConfigValueInvalid`. Invalid input or cancellation before write admission
preserves bytes, mode and mtime in explicit ConfigDir/StateDir. Admitted atomic
writes finish without interrupting the replacement. They do not read or write
TUI leaves or `web.toml`, reload tmux, start providers, or change the Registry.
Valid overrides in those files continue to take priority over central visibility.

The CLI routes are `config resources [--set <on|off>]`,
`config ai-default-mode [--set <mode>]`, and
`config statusbar-visibility [--key <leaf> --set <on|off>]`. Each read or write
returns its key's JSON projection (`key` plus `resources`, `defaultMode`, or
`visibility`); state field names are lowercase and arrays are never null.
The CLI preserves its existing bootstrap migration and error journal policy;
it does not promise that the entire HOME remains unwritten. Invalid CLI inputs
exit 2. Existing five-key CLI output is unchanged.

### Public names for status bar values, the unlimited question window, Codex policy mismatch and usage errors

These names are additive: they carry the values the internal packages already
use, so a consumer need not import `internal` to compare against them. Each is
pinned equal to its internal source by `pkg/projmux/values_test.go`; no existing
public name, CLI output or screen changes.

| Name | Meaning |
| --- | --- |
| `core.StatusbarVisibility`, `StatusbarVisibilityOn` (`on`), `StatusbarVisibilityOff` (`off`) | Effective visibility text, as in `ConfigVisibilityState.Effective` and `ConfigToggleState.Effective` |
| `core.StatusbarVisibilitySource`, `...SourceDefault` (`default`), `...SourceSaved` (`saved`), `...SourceCentral` (`central`) | Where a value came from, as in the `Source` fields. Resources use default or saved; central visibility uses default or central |
| `core.StatusbarVisibilityState`, `core.DefaultStatusbarVisibilityState()` | Effective, Saved, Source and Invalid of one leaf; the default state is Effective `on`, Source `default`, nothing stored |
| `core.AgentQuestionWindowUnlimitedWord` (`unlimited`) | The `ConfigValue.Window` text of a question window that lasts until answered |
| `core.AgentQuestionWindowUnlimitedSeconds` (`604785`) | The seconds that window is installed as: the 7 day question hook timeout minus a 15 second margin. Compare against it rather than copying the number |
| `projmux.ErrCodexThreadPolicyMismatch`, `projmux.CodexThreadPolicyMismatchReason` (`codex-thread-policy-mismatch`) | A Codex thread answered with a sandbox or approval policy other than the requested one. Use `errors.Is` with the sentinel on any wrapped error, including a `*Refusal` through `Unwrap`; the token starts the error text. It is never a safe fallback |
| `projmux.IsUsageError(err)` | Whether err, or an error it wraps, carries the metadata usage marker (invalid user input). The CLI maps such an error to exit 2 only when nothing in the chain states an explicit exit code; an explicit exit code wins. nil and ordinary errors are false |
| `core.ResourceAPIVersion` (`projmux.io/v1alpha1`) | The apiVersion stamped on every Registry resource |
| `core.AnnotationAgentProfile` (`projmux.io/profile`), `AnnotationAgentModel` (`projmux.io/model`), `AnnotationAgentEffort` (`projmux.io/effort`), `AnnotationAgentProjectLinkRulesDigest` (`projmux.io/project-link-rules-digest`), `AnnotationCreatorAgent` (`projmux.io/creator-agent`) | The Agent annotation keys under `metadata.annotations` |
| `core.NotifyFileName` (`notify.json`) | Basename of the notification queue file in the state directory |
| `core.AgentQuestionAnswering`, `AgentQuestionAnsweringClaude` (`claude`), `AgentQuestionAnsweringProjmux` (`projmux`); `core.AgentApprovalAnswering`, `AgentApprovalAnsweringClaude`, `AgentApprovalAnsweringProjmux` | The way a Claude question or permission request is answered, as in `ConfigValue.Answering` |
| `core.DefaultAgentQuestionWindowSeconds`, `DefaultAgentApprovalWindowSeconds` (`900`) | The window used when nothing valid is saved |
| `projmux.MaxPersonaBytes` | The byte limit of one persona file, defined by the persona validator rather than copied |
| `projmux.MaxProfileBytes` (`65536`) | The byte limit of one profile file, defined by the profile validator rather than copied. A larger candidate is `CodeProfileTooLarge`. Pinned equal by `TestPublicConstantsEqualInternal` |
| `projmux.MaxMessagePayloadBytes` (`4096`) | The byte limit of one agent message payload, derived from the core message constant rather than copied; `4096` is the current value. A larger payload is a `CodeMessageInvalidInput` refusal whose message carries the reason `envelope-payload-too-large`. Pinned equal by `TestPublicConstantsEqualInternal` |
| `projmux.WriteUsage(w, lines)`, `projmux.SetUsage(fs, lines)` | Write, or make a FlagSet print on a parse failure, `lines` as the CLI's `Usage:` block, for a route the caller keeps outside the public catalog. The block format has one definition in the CLI (`internal/cli/usageblock`); the lines are the caller's. No lines write nothing. Pinned byte-equal to `cli.WriteRouteUsage` by `TestPublicUsageEqualsCatalogRoute` |
| `projmux.ReadTmuxMirror(ctx, lookupEnv)`, `projmux.ReadTmuxMirrorAt(ctx, paneID, lookupEnv)` | Read the tmux mirror of a pane as `TmuxMirror{PaneID, PaneUID, WindowUID, Inside}`: `ReadTmuxMirror` for the pane the caller runs in (`$TMUX_PANE` and `$TMUX` from `lookupEnv`, both non-blank), `ReadTmuxMirrorAt` for an explicitly named pane (non-blank `paneID` and `$TMUX` from `lookupEnv`). The SDK never reads the process environment; the caller passes its own `os.Getenv`, and a nil `lookupEnv` is outside tmux. Every tmux call is pinned to the server `$TMUX` names (the part before the first comma, run as `tmux -S <path>`), not to the server the process environment names; a `$TMUX` that starts with a comma still gives `Inside` and `PaneID` but empty uids and no tmux run. Outside tmux `Inside` is false, every field is empty and tmux is not contacted. A failed or empty read is an empty uid, never an error or refusal code. Read-only; unlike the CLI, which reads only the uid a route needs, both uids are read when inside. The rule lives in `internal/integrations/metadata`; pinned equal to the CLI active-target lookup by `TestTmuxMirrorPublicEqualsActiveTargetObservation`, the server choice by `TestTmuxMirrorPinsTheServerNamedByLookupEnv` and `TestTmuxMirrorEmptySocketRunsNoTmux`, and `TestActiveTargetLookupMatchesPublicTmuxMirror` |
| `projmux.ReadProcessAncestry(pid)`, `projmux.ProcessAncestryMaxSteps` (`64`), `projmux.CodeProcessAncestryUnobservable` (`process-ancestry-unobservable`) | Read the identity of `pid` and of each ancestor as `[]ProcessIdentity`, nearest first, for at most `ProcessAncestryMaxSteps` processes; the walk ends at a parent of 1 or lower or at a process that is its own parent, and a longer chain is cut at the bound without an error. The caller passes its own pid (`os.Getpid()`); the SDK does not read it. A step that cannot be read returns the identities read so far together with a `*Refusal` whose Code is `CodeProcessAncestryUnobservable`, whose `Error()` is the cause's text and whose `errors.Is` reaches the cause; a pid of 0 or less is an empty chain with the same refusal. **A partial chain is not evidence of who acted**: do not read it as proof that the process has, or lacks, an ancestor. The walk has one definition in `internal/integrations/agents/localipc`, shared with the CLI creator provenance. Pinned by `TestProcessAncestryEqualsLegacyBody`, `TestProcessAncestryFailureReturnsPartialChain`, `TestProcessAncestryBoundsTheChainAtSixtyFourWithoutError`, `TestProcessAncestryPublicEqualsLocalIPC`, `TestProcessAncestryFailureIsPartialChainWithRefusal`, `TestProcessAncestryNonPositivePIDIsEmptyChainAndRefusal` and `TestProcessCreatorAncestryEqualsPublicReadProcessAncestry` |
| `(*projmux.PreparedRegistrySnapshot).ResolveProcessChainAgent(chain, chainErr)`, `projmux.ProcessChainAgent{AgentUID, PaneUID}`, `projmux.ProcessChainSkip` with `ProcessChainSkipUnobservable` (`process-chain-unobservable`), `ProcessChainSkipIdentityMismatch` (`process-child-identity-mismatch`), `ProcessChainSkipBindingMismatch` (`process-binding-mismatch`) and `ProcessChainSkipAmbiguous` (`process-child-ambiguous`) | Find the single process Agent whose provider child is the nearest valid matching one in a caller's ancestry. A nearer recorded child that fails the identity or binding check does not stop the search; that failure becomes a skip only when no farther valid child is found. `chain` and `chainErr` are the two results of `ReadProcessAncestry`, passed through unchanged; the caller's user id is read by the SDK (`os.Getuid()`). The answer is one of three: **found** (`AgentUID` and `PaneUID` set, skip empty), **skipped** (empty Agent, one of the four tokens: refused evidence, and a partial walk never proves an actor) or **none** (both empty, nothing to observe, also the answer for a handle that was not prepared). The tokens are a closed public spelling; the sentence that explains one is the caller's. A caller that needs the Pane confirmed reads `Snapshot()` and checks that the Agent's `PaneRef` names `PaneUID`. The judgment has one definition, `Registry.ResolveProcessChainActor` in `internal/core/metadata`, shared with the CLI creator provenance, and the ancestry bound (`64`) is `metadata.ProcessChainMaxSteps`. Pinned by `TestProcessChainAgentEqualsRegistryJudgment`, `TestProcessChainAgentUnpreparedHandleObservesNothing` and `TestProcessChainSkipSpellingIsPinned` |
| `(*projmux.Client).ReadCommandActor(ctx, projmux.CommandActorRequest{PID, LookupEnv})`, `projmux.CommandActorPaneChain` (`pane-chain`), `projmux.CommandActorProcessChain` (`process-chain`), `projmux.CommandActorNoAgentAncestor` (`no-agent-ancestor`) | Name the Agent that ran a command, as `core.RecordActor{AgentUID, PaneUID, Basis}`: the answer the CLI records as the actor of its own stops, resumes and relaunches. A CLI deletion is judged by the same code, but proves the Pane only on the server the deletion addresses: one that addresses no tmux server, or another than `$TMUX` names, records `anchor-server-unproven` or `anchor-server-mismatch` where this read names the Agent. A command passes `os.Getpid()` and `os.Getenv`; the SDK reads neither for it. The tmux Pane the process runs in is judged first, then its process ancestors, whatever `Options.SocketPath` is: at most one question goes to the server `$TMUX` names, for a bounded time. Both uids are set or both are empty. With no proven Agent the uids are empty, there is no error, and `Basis` says why: `no-agent-ancestor` when every ancestor was read and none is an Agent's (it does not prove that a human ran the command), otherwise the token of the check that stopped the judgment. A nil `LookupEnv` leaves only the process ancestors, and a `PID` that cannot be read names no Agent. An error is an unreadable Registry or an ended context. Read-only, and provenance rather than authentication. Use this instead of joining `ReadTmuxMirror`, `ReadProcessAncestry` and `ResolveProcessChainAgent`. The judgment has one definition, `ObserveCommandActor` in `internal/services/mutations/runtime`, shared with the CLI; pinned by `TestReadCommandActorEqualsCLIActor` and `TestReadCommandActorWithoutEvidence` |
| `(*projmux.PreparedRegistrySnapshot).DeleteCascade(kind, uid)` | Read the resources one delete of `(kind, uid)` removes besides the target, as `[]core.DeleteResource{Kind, UID, Name}` in the same items and order `mutations.CascadeOf` collects for that one target. A delete plan for several Panes at once may append a virtual Window the targets empty together; this method does not include it. The collecting rule has one definition, `mutations.CascadeOf`; the method only copies its items. A Project lists each Window followed by that Window's cascade; a Window lists each Agent followed by its Panes, then its own Panes; an Agent lists its Panes; a Pane is a leaf. Deleting the last Pane or Agent of a virtual Window also lists the parent Window and then the Agents that stay in it, so the result is not only what lies below the target. An item carries no Pane runtime; read it from `Snapshot()` of the same handle. The cascade is collected from the rows' owner references, and whether `(kind, uid)` is an actual resource of that kind is not checked. An orphan row of a degraded handle (a Window whose Project is missing) or a uid of the wrong kind (a `KindAgent` lookup with a Window uid) therefore returns the rows that name it, as `CascadeOf` does; a caller that needs the target to exist checks `Snapshot()` first. The result is nil exactly when `CascadeOf` collects nothing for `(kind, uid)`, the virtual Window tail included, and for a handle that was not prepared or a kind other than Project, Window, Agent or Pane, with no error. The caller owns the slice. Pinned by `TestDeleteCascadeEqualsInternal`, `TestDeleteCascadeVirtualWindowTail`, `TestDeleteCascadeNilForNothingToCascade`, `TestDeleteCascadeOrphanWindowFollowsCascadeOf`, `TestDeleteCascadeWrongKindUIDFollowsCascadeOf` and `TestDeleteCascadeResultIsCopied` |
| `(*projmux.PreparedRegistrySnapshot).ProcessAgentPane(agentUID)` | Read a copy of the one process Pane the Agent `agentUID` owns, found by the internal rule the CLI uses for process Agents: `ok` is true when the Agent owns exactly one Pane whose runtime is process. `ambiguous` is true, with `ok` false and the zero Pane, when it owns more than one. Both are false, with the zero Pane, when it owns none, when the copy fails, for an `agentUID` with no Agent row (the internal rule does not check for the Agent row), and for a handle that was not prepared. There is no error, the handle's rows are read and not changed, and the caller owns the result. The rule has one definition, `ProcessAgentPane` in `internal/services/mutations/runtime`; the method adds only the Agent-row check and the copy. Pinned by `TestProcessAgentPaneEqualsInternal`, `TestProcessAgentPaneNotFoundForUnpreparedHandleAndMissingAgent`, `TestProcessAgentPaneNotFoundForMissingAgentWithOrphanProcessPane` and `TestProcessAgentPaneReturnsACopy` |
| `(*projmux.PreparedRegistrySnapshot).RelaunchCurrentHost(agentUID)` | Read the host a plain relaunch of the Agent `agentUID` launches on, exactly as the CLI relaunch decides it: `"process"` when exactly one Pane the Agent owns is a process Pane, else `"tmux"` (no process Pane, or more than one). One case is decided on more than the held rows: for an Agent with no Pane row whose retirement evidence on disk restores its deleted headless Pane, the rule is applied to an in-memory copy carrying that row, so the answer is `"process"`. It returns `""` for a handle that was not prepared and for an `agentUID` with no Agent row; the internal rule does not check for the Agent row. There is no error, and nothing is written: neither the handle's rows nor the Registry. The rule has one definition, `RelaunchCurrentHost` in `internal/services/mutations/runtime`; the method adds the empty answers and that projection. It is not the host `ReadAgentDisplaySettingsFromSnapshot` shows, which follows the Pane the Agent's `PaneRef` names. Pinned by `TestRelaunchCurrentHostEqualsInternal`, `TestRelaunchCurrentHostEmptyForUnpreparedHandleAndMissingAgentDiffersFromInternal` and `TestRelaunchCurrentHostEmptyForMissingAgentWithOrphanProcessPane` |
| `projmux.CodeProfileOutOfScope` (`profile-out-of-scope`) | The refusal Code of a profile scoped to one Project that is used in another. Pinned equal to the internal reason by `TestPublicClassificationParity` |
| `projmux.AINewWindowModes()` | The modes a new AI window can open with, in the order refusals name them; the caller owns the returned slice |

### Profile not-applied reasons

`projmux.ProfileNotAppliedCodexCommandRulesUnsupported`
(`codex-command-rules-unsupported`) identifies profile allow or deny rules
that a Codex launch did not apply. `projmux.ProfileNotAppliedProviderOptionUnsupported`
(`provider-option-unsupported`) identifies profile model or effort settings
that the selected provider did not support. They are launch result reasons,
not refusal codes.

### Usage HUD helpers

`projmux.UsageHUDProviders()` returns the providers the usage HUD can show as
`[]core.UsageHUDProvider`, in the order the CLI and Settings list them (Claude,
then Codex today). Each entry carries `ID`, the `Model` name its usage
snapshots carry, `DisplayName`, and `Windows` as `[]core.UsageHUDWindow`. A
window carries `Window` (`core.UsageWindow`), the stable `Key`, the display
`Label` and `DefaultVisibility` (`core.StatusbarVisibility`), the built-in value
used when nothing is saved. Pinned equal to the internal capability table by
`TestUsageHUDProvidersEqualInternal`.

`projmux.UsageModelLabel(model)` returns the label the HUD shows for a model
name: `Claude` or `Codex` ignoring case, `?` for an empty name, and otherwise
the name with its first rune upper case and the rest lower case. Pinned equal
to the CLI label by `TestUsageModelLabelEqualsInternal`.

`projmux.LookupUsageHUDProvider(provider)` and
`projmux.LookupUsageHUDWindow(provider, window)` look up canonical capabilities
by provider ID and window key. Both trim surrounding whitespace and ignore case.
An unknown ID or key returns the zero value and false. A returned provider's
windows are in catalog order and are owned by the caller.

`projmux.UsageErrorSummary(err)` formats a usage load error like the CLI HUD:
nil yields an empty string, whitespace-only error text yields `unknown`, and
trimmed text over 72 bytes is shortened to its first 69 bytes followed by
`...`. Interior newlines are preserved. The cut is by byte, not by rune.

These helpers read no state and need no Client. Changing a returned value
affects no later call.

### Usage display

```go
display, err := client.ReadUsageDisplay(ctx, core.UsageDisplayRequest{})
file, err := client.UsageCacheFile()
```

`ReadUsageDisplay` reads the saved state `GetUsage` reads, for the same enabled
providers, and returns what the CLI's usage displays show from it, chosen by the
rules the CLI uses. It never collects usage or calls a provider, and refuses as
`GetUsage` does; it adds no refusal code.

| Field | Meaning |
| --- | --- |
| `HUD` | The windows of the status bar's usage segment, in its order, before the bar leaves any out for lack of width |
| `Rows` | The rows the usage popup lists, in its order. Visibility does not filter them |
| `Unsupported` | The enabled providers without usage support, with the label the popup shows |
| `LastSync`, `LastSyncSource` | The popup's sync time and where it comes from: `core.UsageSyncSourceLastCollect`, `core.UsageSyncSourceCacheMTime`, or `""` when unknown |
| `SyncStale` | Whether the popup dims that time as old, at the time of the read (more than one minute) |
| `CacheModTime` | The cache file's modification time; zero when it is missing |

Each `core.UsageDisplayRow` carries the saved `Snapshot`, the `WindowLabel` the
popup and `agent usage` show, and `Fallback`, the classification of that
snapshot's source: a Codex row read from the fallback source (the status bar
marks the provider label, not each window). `WindowLabel` is cut to at most 72
runes, and only the bucket and the metadata names in it are escaped: an unknown
window value is kept as saved, so a caller that draws the label escapes it for
its own output. The model label is
`projmux.UsageModelLabel(row.Snapshot.Model)`. The status bar segment names a
window by `Snapshot.Window`.

`UsageDisplayRequest.Visible` chooses the HUD rows. nil uses the visibility saved
in Settings, as the status bar does. A function is asked once per provider with
window `""` (false hides all of that provider's windows) and once per window with
its `UsageHUDWindow.Key`.

`UsageCacheFile` returns the file both reads use, for a caller that watches it;
the file need not exist. It lies in `Options.UsageStateDir`, or
`StateDir/usage`. The SDK does not read `PROJMUX_USAGE_STATE_DIR`, so a caller
that shares the CLI's overridden directory passes it as `UsageStateDir`.

Pinned against the CLI by `TestUsageDisplaySDKCLIParity`.

### Claude approval request id judgement

`projmux.IsClaudeApprovalRequestID(id)` reports whether `id` has the shape of a
permission request id projmux mints for a Claude Agent: `permission-` followed
by 16 lowercase hexadecimal digits, with nothing before or after; `id` is not
trimmed. `AnswerApproval` trims `RequestID` for Claude and process Antigravity or Grok Agents and refuses it with
`CodePermissionNotFound` before it is answered when this is false. A true result
does not mean the request exists or is pending. It is the rule behind that
refusal, not a second copy (`TestIsClaudeApprovalRequestIDEqualsInternal`).

It reads nothing, needs no Client and never fails.

### Owner-private socket listener

`projmux.ListenPrivateSocket(path)` listens on a Unix socket only its owner can
reach and returns a `*projmux.PrivateSocketListener`. The listener is a
`net.Listener` (`Accept`, `Close`, `Addr`), so `http.Serve` takes it as it is,
and `Path()` returns the path it was created with. It takes no Client and
reads no Registry.

The path must be absolute, clean and at most 100 bytes; anything else is
refused. Pass a directory used for this socket alone: a parent directory that
does not exist is created as `0700`, and one that already exists and belongs to
the current user is changed to `0700`, and that change stays even when the
listen is then refused. The socket is `0600`. A dead socket the current user
owns is replaced. A path with a live socket, or with a regular file, a symlink
or another user's socket, is refused and left as it was. The error text is the
one the projmux commands report for the same path
(`TestListenPrivateSocketEqualsInternal`).

`Close` removes the socket path only while it still names the socket this
listener created; a different socket, or nothing, at the path is left alone
(`TestListenPrivateSocketCloseKeepsReplacementAndIsRepeatable`). The check and
the removal are two steps, not one atomic step, so a replacement that arrives at
the same path while `Close` runs can be removed: do not run another listener on
the same path at the same time. A second `Close` returns the error of closing a
closed listener and repeats the same identity-checked cleanup. Linux and macOS
only.

### Settings provider list

`projmux.ListSettingsProviders()` returns the agent providers a settings screen
offers as `[]core.SettingsProvider`, in the order the CLI and picker settings
list them (Claude, Codex, Antigravity today). Each entry carries `ID`,
`DisplayName`, `SettingsVisible` (true for every returned entry) and
`IntegrationCommand`, the CLI command that installs the provider's hook
integration (empty when there is none). It does not expose the provider's
capability flags. Pinned equal to the internal registry by
`TestListSettingsProvidersEqualsInternal`.

`projmux.FindSettingsProvider(id)` returns the entry an id names and `true`,
ignoring case and surrounding space the way the enabled-agents file is read;
an empty or unknown id reports `false`. `core.ProviderClaude`, `ProviderCodex`
and `ProviderAntigravity` are the three ids. `core.ProviderGrok` is an Agent
provider without a settings entry. `ConfigProviders` keeps its
meaning: it reports which of these providers are enabled, not their names.

Both functions read nothing and need no Client. The caller owns every returned
value; changing it affects no later call.

## SetConfig refusal fields

An input that `SetConfig` rejects is a `*Refusal` for every key. Besides `Code`
and the unchanged `Error()` text it carries:

- `Field`: the `ConfigUpdate` field that was rejected;
- `CLIInput`: the CLI route and flag of that field, empty when the CLI message
  does not start with one;
- `Reason`: the rest of the CLI message.

`CLIInput + Reason` is byte for byte the message the CLI prints for the same
input. `Reason` is not trimmed, so after a `CLIInput` it starts with the
separator, for example ` requires a provider id: ...` (leading space) or
`: invalid window "0"; want ...` (leading colon). A caller with its own label
for the field can write the label followed by `Reason`. When `CLIInput` is
empty, `Reason` is the whole message; an unknown key, which no CLI route
accepts, is one such case.

| `Field` | `CLIInput` |
| --- | --- |
| `ConfigUpdate.Provider` | `config providers --enable` or `config providers --disable`, following `Enabled` |
| `ConfigUpdate.Locale` | `config locale --set` for an empty value; empty for an unsupported one |
| `ConfigUpdate.Answering` | `config agent-questions --answering` or `config agent-approvals --answering`, following `Key` |
| `ConfigUpdate.Window` | `config agent-questions --window` or `config agent-approvals --window`, following `Key` |
| `ConfigUpdate.DefaultHost` | `config agent-host --default` |
| `ConfigUpdate.SleepAfter` | `config agent-idle-sleep --after` |
| `ConfigUpdate.Resources` | `config resources --set` |
| `ConfigUpdate.DefaultMode` | `config ai-default-mode --set` |
| `ConfigUpdate.Visibility` | `config statusbar-visibility --set` for a value; empty for an unknown leaf |
| `ConfigUpdate.Key` | empty |

A visibility patch reports the first rejected leaf in sorted order. A
`GetConfig` refusal leaves all three empty, and no other operation sets
`CLIInput`.

## Refresh account usage and append usage history

```go
cache, err := client.RefreshUsage(ctx, core.UsageRefreshRequest{Force: false})
err = client.AppendUsageHistory(ctx, []core.UsageMetricPoint{{
    Name: "agent.live.count", Provider: "codex", Value: 2, ObservedAt: time.Now(),
}})
```

Both use the usage directory `GetUsage` reads: `Options.UsageStateDir`, or
`StateDir/usage`. `PROJMUX_USAGE_STATE_DIR` is a CLI override the SDK never
reads, so a caller that shares the CLI's overridden directory passes it as
`UsageStateDir`.

`RefreshUsage` collects from the providers enabled for the Client, writes the
snapshots, backoff and `usage.percent` history as the CLI does, and returns what
`GetUsage` reads afterwards. This can make network requests, run `codex`
and `agy` subprocesses, and rewrite Claude's credentials file after a token refresh.

- It collects with the status line's authority, not `agent usage`'s: it never
  starts a Codex daemon. Without a running app-server, Codex usage comes from
  the newest rollout instead of the native account lane.
- Claude credentials and Codex rollouts are read below the Client's `HomeDir`.
  Codex subprocesses get only the `PATH`, `CODEX_HOME` and `HomeDir` captured by
  `NewClient`. `agy usage --json`, which reads the Antigravity weekly limit,
  gets only that `PATH` and `HomeDir`. When it cannot be read, the saved
  Antigravity rows are removed.
- Claude HTTP requests follow the calling process's standard Go proxy
  environment (`HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`), not an environment
  captured by `NewClient`.
- Without `Force` there is no collection throttle, only active backoff is
  honored. Calling it often can make a provider answer 429 and start a backoff;
  the caller owns the refresh period. `Force` also clears active backoff, as
  `--force` does.
- A provider failure, a state lock timeout or a failed save is not an error, as
  the command only warns about it. The failure text is dropped, so no credential
  path or account value is returned; read `StaleReason` and `Backoff`. When
  saving failed, the result is the previously saved state, whereas the command
  prints the rows it holds in memory.
- Errors are: an already canceled context (no effect), a context canceled during
  collection (what was saved stays saved), unresolved paths, and, unlike the
  command, a saved state that cannot be read afterwards.

### Periodic refresh

```go
result, err := client.RefreshUsageIfDue(ctx)
// result.Refreshed, result.Failures; read the rows with GetUsage
```

`RefreshUsageIfDue` is the status line's refresh without rendering, for a caller
that refreshes on its own timer. It differs from `RefreshUsage`:

- It collects only the adapters past the status line's throttle (30 seconds,
  and longer for a provider that asks for it), so it is safe to call often.
  Active backoff is kept.
- It first applies the Codex native event batch a running watcher published, if
  the watcher heartbeat and the batch are fresh; Codex is then not collected in
  that call. It starts neither a Codex daemon nor the watcher.
- `Refreshed` reports that a batch was applied or an adapter was walked. With no
  usage provider enabled nothing happens.
- `Failures` is empty exactly when the refresh had no error. Each entry has a
  `Provider` (a usage provider, or `projmux` for its own state) and a `Reason`
  token as the operations journal spells it; `refresh-failed` is any failure
  outside the providers that has no token of its own, such as a failed save. No
  error text, path or account value is returned.
- It writes the same operations journal rows as the status line, to
  `StateDir/logs/operations.jsonl`; `Options.UsageStateDir` does not move them.
  One Client journals each provider, source and failure once, so keep one
  Client for the lifetime of the timer. While appending a row the journal also
  reads the calling process's home directory, only to abbreviate message text,
  which usage rows do not carry.
- Environment, network and credential behavior are those described for
  `RefreshUsage` above.
- Errors are: an already canceled context (no effect), unresolved paths, and a
  context canceled during collection, which returns the result with the error.

### Append usage history

`AppendUsageHistory` appends to the history `GetUsageHistory` and
`agent usage --history` read, with the store's lock, one-minute deduplication per
series and 30-day retention; points in the future or past retention are
dropped. An empty batch does nothing. A point without `Name` or `ObservedAt`, or
with a non-finite `Value`, refuses the whole batch.

## Legacy AI split mode

`Client.GetAISplitMode() core.AISplitModeState` reads the first valid TUI
`tmux-ai-split-mode`, then central `ai-new-window-mode`, then `selective`.
`Source` is `tui`, `central`, or `default`. Missing, empty, invalid, unreadable
files and path resolution failures retain that fallback behavior. Paths remain
the client's captured ConfigDir; reads retain TUI front-read tracking.

`Client.SetAISplitMode(mode string) (core.AISplitModeState, error)` trims
and validates the existing case-sensitive modes before I/O. Invalid input returns
`CodeConfigValueInvalid`. It writes the TUI file with a trailing newline and
returns the saved mode with `Source="tui"`. Save errors return
`CodeAISplitModeSaveFailed` (`ai-split-mode-save-failed`), retaining the
original error text and context unchanged, with the I/O cause available through
`errors.Is`/`errors.As`. Path-resolution failures retain the legacy
`save AI split default` context; mkdir/write failures retain their PathError text.

GetAISplitMode and SetAISplitMode preserve the synchronous legacy settings contract and take no context; they do not observe cancellation.
SetAISplitMode uses a non-atomic plain write (0644 on creation, subject to umask; existing file mode preserved).
Unlike context-taking atomic APIs, these opt-in methods preserve the old
synchronous settings behavior. An interrupted write may leave partial content;
there is no atomic replacement or multi-call transaction guarantee.

Only after a successful save, the setter reads current `TMUX`, `TMUX_PANE`, and
`PATH` for the legacy best-effort `tmux -u display-message` with inherited stdio.
An empty `TMUX` suppresses display; display failures do not undo storage success.
It uses the ambient tmux context, independently of Options.SocketPath.
The existing central `GetConfig`/`SetConfig` paths, cancellation and atomic
semantics are unchanged. This API defines no HTTP error mapping.

## Process Agent stop

`Client.StopAgent(ctx, core.StopAgentRequest{Ref: "uid:..."})` stops one process
Agent through the same executor as CLI `agent stop`. `Project` and `Window`
optionally scope the explicit reference. Set `Binding` from the observed Pane
when the caller needs to require that exact generation; a replacement is refused
before effects. Tmux Agents and ambiguous process Pane ownership are unsupported.

Like CLI `agent stop`, it reads a Registry that decodes but fails validation, so
the provider is still asked to stop, except that a Pane whose Binding names
another Agent or Pane is refused as `stop-agent-stale` before any effect.
Registry writes stay validated: such a stop
cannot record a running generation's Wait and returns
`agent-stop-wait-unconfirmed`. A Registry that does not decode is refused before
effects.

The call returns only after the exact generation's actual termination evidence
and owner retirement are observed. Agent, Pane and provider conversation remain
available for public CLI resume. An already retired generation with matching
Wait evidence succeeds without another control request. A child-free detached
claim is released under the same guard as provider birth, without fabricating
termination evidence; `ClaimReleased` distinguishes this result.

Use explicit `Options.ConfigDir` and `Options.StateDir` for isolated callers.
Stop uses the owned host's exact socket and kernel identity directly; it neither
starts an executable nor invokes the CLI, and needs no `ProjmuxExecutable`.
Cancellation prevents admission. After admission, retirement finishes separately
from caller cancellation, bounded by the earlier caller deadline or ten seconds.
Once the provider has ended, the owner still has to record its Wait, and that
write may wait for the Registry lock: the bound is then the earlier caller
deadline or thirty more seconds, and it ends early when the owner is gone
without a record. When only the explicit stop mark cannot be
recorded, the Stop still succeeds without it.

`StopAgentResult` includes `AgentUID`, `PaneUID`, `Binding`, and any observed
`Termination` on failure as well as success. `Stopped=false` does not imply the
provider survived. Typed `Refusal.Code` distinguishes stale/busy targets,
unsupported process targets, unconfirmed Wait or claim release, and execution
failure. Inspect the returned exact refs and generation before using public
stop/resume/delete recovery; do not automatically replay an uncertain Stop.

Retired generations must retain private evidence of the exact owner and child
birth identities as well as their actual Wait receipt. The Wait writer preserves
that evidence before clearing Registry activation; an admitted Stop can also
preserve its original exact activation when stopping an older running owner.
CLI and SDK now refuse an already retired legacy generation without this evidence
with `agent-stop-wait-unconfirmed`, rather than treating Offline plus Wait as
proof of owner retirement. This refusal sends no control or signal and leaves
Registry resources unchanged. Inspect the exact Agent/generation before using
public resume or delete recovery; uncertain retirement is not automatically
retried. Claim lock admission honors caller cancellation and deadlines, including
when another birth or claim release holds the guard.

### Stop a process Agent only while it is idle

`Client.StopAgentIfIdle(ctx, core.StopAgentIfIdleRequest{Ref: "uid:..."})` is
`StopAgent` for an Agent that has nothing to do. Looking first and stopping
afterwards cuts a turn that starts in between. Here the Agent's owner looks and
stops in one step: a turn that began before keeps the Agent running, and one sent
after is refused. A turn the provider opens by itself counts once the provider
reports it. Supported for Claude and Codex process Agents.

| Outcome | What it means |
| --- | --- |
| no error, `Stopped` | The Agent was idle and is stopped, with the same evidence as `StopAgent` |
| `stop-agent-not-idle` | The Agent had work. Nothing was changed, and `Blockers` names the work by kind and count |
| `stop-agent-if-idle-unsupported` | The owner does not know this request: an Antigravity or Grok owner, or one started by an older projmux, which a relaunch replaces. It was not stopped |
| anything else | As in `StopAgent`, including outcomes that leave open whether the provider stopped |

Idle is the judgment behind `SleepBlockers` of `describe agent`, without a quiet
time: [the blockers](process-host-operations.md#reading-its-state) are
`turn`, `request`, `message`, `background`, `wakeup`, `cron`, `settings` and
`unknown`. What cannot be read is `unknown` and keeps the Agent;
`BlockerReason` can say why. A sleeping Agent, or one waiting for its first input,
is idle unless input for it waits, which is a `message`.

`cron` and `settings` never end by themselves, so an Agent that has them would
never be stopped. `Accept` may name these two, and no other, to stop in spite of
them. What the stop then loses:

- `cron`: no scheduled job of Claude fires while the Agent is stopped, and a
  one-shot job whose time passes then is lost. Claude brings a conversation's jobs
  back only when that conversation is resumed. Jobs in the working directory's
  `.claude/scheduled_tasks.json` stay in that file.
- `settings`: a model or permission mode of Claude, or a sandbox or approval
  policy of Codex, that was changed while the Agent ran. The next start uses the
  Agent's recorded settings.

The request only stops. To restart, plan the relaunch with `DryRun`, call
`StopAgentIfIdle`, then `RelaunchAgent`.

### Stop an observed process Agent

`Client.StopObservedProcessAgent(ctx, binding)` takes all seven fields of the
`core.ProcessBinding` from a Pane observation and returns only an error. It
does not select an Agent by name or follow a replacement. If the initial
Registry read shows that the exact Pane or session is gone or replaced,
the call succeeds without recording new stop intent. If the Pane still
holds the same binding but its Agent is missing, success requires an exact
supervisor Wait on the Pane. Incomplete or ambiguous bindings and a target
that changes during the shared stop barrier are refused as `stop-agent-stale`.

For a matching Agent, this method waits for the same confirmed retirement or
claim release as `StopAgent`. Cancellation prevents admission; after admission,
retirement has the same bounds as `StopAgent` and is not interrupted by
cancellation alone. An initial no-op can succeed on a canceled
context. Registry read errors retain their cause, even if the context is
canceled, and are never treated as absence.

## Observe a process Agent

`Client.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: "uid:..."})`
observes one exact process Agent generation, and
`Client.ReadAgentProcessEvents(ctx, core.AgentProcessEventsRequest{...})` reads
its events after a sequence cursor. Both read the generation's owner without
changing it: cancelling a read or losing the connection never stops the owner
or provider and never records a Wait.

- `Agent` must be one exact `uid:` reference. A zero `Binding` reads the
  current generation once and returns its `Binding` (Host, Pane, Generation);
  pass it to later reads. A Binding built from a graph `GraphProcessKey` is a
  request, not authority: each read compares it again with the live host and
  generation and never follows a newer generation.
- The Snapshot carries the state, whether a turn is running, the number of open
  control requests, the CLI's attention projection, the owner mode, the host and
  child process identities, and `Exit` from actual Wait evidence only. Session,
  connection and turn identifiers and request content are not part of it; read
  session IDs with `ListAgentSessions` and open requests with `ListQuestions`
  and `ListApprovals`.
- The Snapshot also carries the owner's advertised `Protocol` and `Actions`;
  `Running` is the owner's Turn, so a turn can be interrupted when
  `Protocol >= 1`, `Running` and `Actions` contains `interrupt`. `OwnerSocket`
  (device and inode) is the identity of the socket `ReadAgentProcess` read;
  pass it back as `AgentProcessRequest.OwnerSocket` to refuse a replaced
  socket (a zero `Inode` skips the check).
- `Compaction` is set while the provider compacts its context, with `StartedAt`
  as the time the owner observed the start. It is nil otherwise, in a final
  Snapshot, and from an owner built before the field.
- An owner proven gone before any read is a `CodeProcessOwnerUnreachable`
  refusal (`ErrProcessOwnerUnreachable`, unchanged) whose `Refusal.Reason` is
  `owner-identity-gone` (recorded owner process absent or reused),
  `owner-socket-gone` (socket path missing) or `owner-socket-replaced` (not a
  socket, or a different identity than requested). An empty `Reason` is a
  transient or unknown failure. A recorded Wait, a closed generation or a newer
  generation still wins as the final Snapshot, `ErrProcessClosed` or
  `ErrProcessStale`.
- An event batch lists ascending events after `After`; `Next` is the next
  `After`. `Gap` reports events the host itself dropped (its `stream-gap` event
  is in the batch) and `Snapshot` resynchronizes. `More` reports that the
  answer frame left events for the next read. `Omitted` names returned events
  whose provider payload did not fit one frame; their identity and `Exit` are
  kept. `Terminal` reports a generation that ended with its final Snapshot.
- A call's owner reads and repeats share one owner read deadline (5s); the
  Registry file reads and scheduling delay around them are outside that budget,
  so it is not a strict wall-clock bound. `Wait` is how long a long poll waits
  for a new event after `After`: zero reads once, and any value is capped at
  5s. It never shortens the read of a slow owner. When the owner answered but
  no event followed, the call returns an empty batch. The SDK repeats the read
  without a polling goroutine, and reads the Registry again between reads, so a
  generation that ends during the wait returns its final Snapshot. A cancel
  also ends a read the owner has not answered yet.
- Refusals are `*Refusal` values whose `Unwrap` reaches both a sentinel and the
  original cause: `stale-binding` (`ErrProcessStale`) for another generation,
  `process-closed` (`ErrProcessClosed`) for a retired generation with no final
  evidence, `process-host-unsupported-read` (`ErrProcessReadUnsupported`) for an
  owner built before it served event reads (no request is sent to it), and
  `process-owner-unreachable` (`ErrProcessOwnerUnreachable`) for an owner that
  did not answer within the call, which is not a provider exit.

### Read live Antigravity text and tool calls

For a process Antigravity or Grok Agent, pass the binding from `ReadAgentProcess` to
`ReadAgentProcessEvents`. Start at `After: 0` for the retained events of that
generation. Keep the binding and advance to each batch's `Next`. A snapshot
can be ahead of the returned events; do not use its sequence as the cursor.

- `turn-started` opens the turn. Display the submitted input at the sender;
  the host does not synthesize another user message from its launch prompt.
  Ignore unknown update types and skip `user_message_chunk` here to avoid
  duplicating the submitted input.
- Each `provider-event` carries the **update object** from ACP
  `session/update` (`params.update`), not a JSON-RPC envelope. Dispatch on
  `sessionUpdate`. Append text blocks from `agent_message_chunk` in sequence;
  keep `agent_thought_chunk` separate. For example:
  `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hello"}}`.
- Index `tool_call` by `toolCallId` within the turn. Apply only fields present
  in subsequent `tool_call_update` objects for that ID. A partial update can
  change status without repeating the title. Handle missing earlier data
  after a gap or an omitted payload; a later update can still arrive.
- `control-pending`, `control-answered` and `control-expired` mark permission
  and question transitions. Use `ListApprovals` and `ListQuestions` for saved
  request IDs, not event tokens.
  `permission-rejected` carries a fixed `reason` for oversized requests and
  duplicate RPC IDs, without the original request data.
- `steer-result` reports an additional prompt response by `operation`. It does
  not end the turn. Wait for `turn-result` even if the extra prompt failed.
- A `usage_update` in a `provider-event` carries the context window as `used` and
  `size`, and the token counts Antigravity
  reports for the turn in `_meta.antigravity.turnUsage`:
  `inputTokens`, `outputTokens`, `cachedReadTokens`, `cachedWriteTokens`,
  `thoughtTokens` and `totalTokens`. `turn-result` can repeat them in `usage`.
  Show only fields that are present. The account quota has no structured form.
- `turn-result` carries the prompt result (including `stopReason`) or an
  error with its numeric code. A connection loss can end the generation
  without a prompt result.
  At turn or generation end, clear any remaining in-progress tool indicators
  without assuming success: an omitted update can hide both ID and status.

These are bounded live events, not a transcript archive. Session loading does
not feed old messages into the live turn; use `ReadAgentConversation` for them.
Treat all payloads as untrusted provider data, not instructions to execute.

## Read every process Agent's attention

`Client.ReadProcessAttention(ctx, core.ProcessAttentionRequest{})` returns the
badge of every process Agent that has one. Whatever the number of Agents, it
reads the process attention store file once, loads the Registry once when the
store is not empty, and never touches an owner socket.

For Antigravity, each pending permission produces a critical notification
without tool input, and each pending question one without its text. A stream gap reports an error without ending a running
turn. The primary result determines completion after all steering replies:
`end_turn` and `cancelled` give a completion notice; refusals, limits and
RPC failures give an error notice.

- `core.ProcessAttention.Agents` maps an Agent UID (without `uid:`) to a
  `core.ProcessAttentionBadge`: `in_progress`, `approval_required`,
  `input_required` or `response_complete`. An Agent with no badge is absent. The
  map belongs to the caller.
- An Agent is listed when its current declaration has a stored record of the
  same binding and provider, a nonempty generation and no `Terminal` mark, and
  the record's badge (aggregated with its open requests) is one of the four.
- The source is the durable store, not the Registry's interactions, so it
  differs from `AgentProcessSnapshot.Attention` and can show a badge for an
  owner that is already gone.
- A missing or empty store is an empty map with no error and no Registry read.
  A damaged store is a `CodeProcessAttentionDamaged` refusal
  (`process-attention-damaged`) whose `Unwrap` reaches `ErrProcessAttentionDamaged`
  and the original cause; the read never repairs the store.

## Mark a process Agent whose host died offline

`Client.MarkAgentOffline(ctx, core.MarkAgentOfflineRequest{Ref: "uid:..."})`
retires one process Agent whose recorded host and provider child are both gone,
through the same executor as CLI `agent mark-offline`. `Project` and `Window`
optionally scope the reference; a nonzero `Binding` requires that exact recorded
generation and a different one is refused with `agent-mark-offline-stale` before
effects. It starts, signals, and invokes no provider and no CLI subprocess.

The kernel must prove both recorded identities absent, and the proof is repeated
inside the Registry transaction against the exact current activation. Success
clears the activation, records `status.lastTermination` with source `reconcile`
and classification `unknown` and no exit status, sets the Agent `Offline` and
`processSession.resumeState=resumable`, and keeps the Agent UID, Pane UID, and
conversation. This is not Wait evidence and never a stop; public CLI resume
continues the same conversation. A relaunch without a first prompt, including a
Claude resume prepared to wait for its first input, accepts this exact record
of the same generation as the old child's retirement, as it accepts a Wait, and
the first input continues the same conversation. An Agent that already holds
this exact record returns `Changed=false` without a write.

`MarkAgentOfflineResult` includes `AgentUID`, `PaneUID`, `Binding`,
`Termination`, `Changed`, and the `agent.mark-offline` `Receipt`. Typed
`Refusal.Code` values match the CLI tokens: `agent-mark-offline-process-unsupported`
(tmux or ambiguous), `agent-mark-offline-owner-present` (an identity is alive or
its absence cannot be proven; use `StopAgent`), `agent-mark-offline-not-host-lost`
(no recorded process host), `agent-mark-offline-conversation-unavailable`, and
`agent-mark-offline-stale`. Every refusal leaves the Registry unchanged.

## Read a host-lost verdict from a prepared snapshot

`Client.ReadAgentHostLostFromPrepared(ctx, prepared, core.ReadAgentHostLostRequest{Ref: "uid:..."})`
judges, without writing anything, whether one process Agent lost its host. It
takes a `*PreparedRegistrySnapshot` the caller already holds (see
`PrepareRegistrySnapshot`) and starts no process. `Project` and `Window`
optionally scope `Ref`. The only observation outside the handle is the kernel
identity of the recorded host process and provider child, each read once per
call. A nil, unprepared or foreign-state-root handle is a `Refusal` with
`CodePreparedSnapshotInvalid`; cancellation is checked on entry before the
handle. An empty `Ref` is `CodeSelectorInvalid`, an Agent with two process
Panes is `CodeResumePlanInvalid`, and selector failures match the other
resource reads.

`AgentHostLostVerdict` reports `HostIdentityAbsent` and `ChildIdentityAbsent`
(the kernel proved that identity gone or replaced), `ActivationAbsent` (both),
and `Candidate`, the same judgement that `MarkAgentOffline` and a
host-lost resume start from. `Binding` is the recorded
activation's generation, `PaneUID` its Pane, and `Conversation` the provider
conversation of the process session record (the Claude session or the Codex
thread), set only for a candidate. `History` and `LastTermination` are, for a
candidate, copies of the session record's resume history and of the candidate
Pane's last termination evidence, and nil otherwise (also nil when none is
recorded); every call returns new copies, so two verdicts are `==` only when
both are nil and callers compare verdicts with `reflect.DeepEqual`. A tmux Agent, an Agent whose host is alive,
and an Agent without a recorded activation are a verdict with `Candidate=false`
and no error.

Three limits matter to a caller. `Candidate=true` is evidence for the host-lost
recovery branch of a resume, not an acceptance: the
launch record, the deferred claim and the provider are judged there,
an ordinary retired or activation-less resume is `Candidate=false`, and a Codex
Agent can be a candidate here. The two
identity reasons are independent, so `ChildIdentityAbsent` can be true beside a
live host. A cancellation during the kernel reads returns the context error and
a zero verdict. `Conversation` comes from the Registry session record, not from the
prepared launch sidecar. The handle rows and the kernel observation are read
one after another, not as one atomic snapshot, and a handle older than a
rewritten Registry judges the rows it holds.

## Classify a process Agent before stopping it

`client.PreflightStopAgentFromPrepared(ctx, handle, "uid:…")` returns a
`core.ProcessStopPreflight`: the Agent, Pane and Window uids, the recorded
process binding, the observed owner runtime (`running`, `offline` or `unknown`)
and its evidence. It is the classification `projmux delete agent` makes of a
process Agent before it stops or removes it. `StopAgent` and `projmux agent
stop` do not make this classification and are unchanged. The Registry comes from
the handle and the Registry file is not read again; the deferred claim, the
retirement record and the kernel identity of the owner and child are read.
Nothing is written or signaled, the Agent is not held, and delete protection is
not applied.

A classification refusal has the delete's own text and code,
`process-delete-refused`, `process-host-unavailable` or
`process-delete-stop-unconfirmed`, with a zero preflight; `errors.As` with
`*projmux.StopPreflightError` reaches the observed `Runtime`. The reference must
be one exact `uid:`, as for the delete
(`TestPreflightStopAgentFromPreparedEqualsDeleteClassification`,
`TestPreparedResumeAndStopPreflightRefusals`).

### Exact Wait and process identity judgements

`handle.ProcessWaitRetired(preflight)` answers, from the handle alone, whether
the exact Wait of the Agent that a `core.ProcessStopPreflight` named is
recorded: the Agent is offline, its Pane has no activation and still carries the
preflight's binding, and the Pane and the Agent hold the same termination for
that binding. It is the Registry half of the check `projmux delete agent` makes
after a stop; the delete also reads the kernel identity of the owner. Only
`AgentUID`, `PaneUID` and `Binding` of the preflight are read, so the answer of
`PreflightStopAgentFromPrepared` is the input; judge it against a handle prepared
after the stop. `false` means the Wait is not proven, including a nil or zero
handle. The state root of the handle is not checked: rows copied from another
root are judged as they are. Nothing is read from disk or the kernel
(`TestProcessWaitRetiredEqualsInternal`).

`projmux.ProcessIdentityValid(identity)` reports whether a `core.ProcessIdentity`
passes the Registry's rule: PID above zero, `Start` non-empty, at most 160 bytes
and free of CR, LF and NUL; `OwnerUID` is not judged
(`TestProcessIdentityValidEqualsInternal`).

`ResumeCandidateCode` and `Client.StopAgent` already give what the internal
resume-candidate token and the exact-generation stop give. One difference to
know: for a uid with no Agent row, `ResumeCandidateCode` returns `ok` false with
an empty code, while the internal token reads from the other rows of the
Registry: `process-resume-refused` when the uid owns two or more process Panes,
and `process-resume-not-resumable` otherwise.

## Delete a headless Agent

`Client.Delete(ctx, core.DeleteRequest{Kind: core.KindAgent, Ref: "uid:...",
DryRun: true})` previews one exact process Agent without stopping its provider
or claimant. Set `Confirm: true` and clear `DryRun` to execute the reviewed
request. Project and Window can scope the exact UID. Process Agent deletion
requires no tmux socket; an explicitly supplied SocketPath must still be
absolute, and `SocketName` with `SocketPath` is refused.

`Kind: core.KindWindow` on a virtual process Window, and `Kind: core.KindPane`
on a process Pane, delete through the same executor and admission as the CLI.
`DeleteResult.Processes` lists every member Agent that is stopped and removed
with the Window, and `Plan.Affected` shows the cascade, including the virtual
Window that goes with its last Pane. `Confirm` follows the CLI rule: a lone leaf
Pane needs none, every other plan does.

An Offline or Failed Agent of a virtual process Window that has no Pane is
deleted from the Registry only, when `Ref` is its exact `uid:`, exactly as the
CLI does; the live tmux server the request routes to must still answer. The same
Agent Pending or Running, or addressed by name, is refused with the CLI's text.

A Pane or Agent plan that mixes tmux and process resources (for example one
`Ref` that names a tmux Pane and a process Pane) is refused with
`delete-process-unsupported`, and nothing is changed. When the live preflight
shared with the CLI refuses the plan, the message is the CLI's own refusal text,
byte for byte. When that preflight plans a live kill for a mixed plan, the CLI
goes ahead but the SDK refuses with its own message.

The one exception is an Agent addressed by exact `uid:` that the preflight
deletes from the Registry only. Such an Agent is Offline or Failed, has no pane
reference, and every one of its Panes is marked `MissingRuntime` and none is live
in tmux. It is deleted as the CLI does, and as with the CLI no provider is
stopped.

A Window plan that mixes a tmux Window with a process Window, or whose tmux
Window holds a process Pane, is deleted like the CLI does. The shared executor
first stops every running process Agent of the plan through its owner host, one
at a time, and waits for the exact Wait receipt; then it kills the tmux Window
and deletes the Registry rows. `DeleteResult.Processes` lists those Agents with
the runtime each ended in (`stopped`, `offline`, `unknown`). If an owner host
cannot be reached or a stop is not confirmed, the call is refused with the
existing process delete code, the tmux Window and the Registry are unchanged,
and an Agent already stopped stays Offline and resumable. Deleting a tmux Agent
or a Registry-only Agent is supported as before.

CLI and SDK use the same delete executor and protected `delete-stop` owner
admission. Protection and the exact cascade are rechecked before Stop or claim
release. A born provider must record its actual Wait for the same binding, and
both its owner and child must retire in the kernel before deletion. A child
that survives its owner refuses deletion. A child-free detached claim is
released under its birth guard, without a signal or a fabricated Wait, before
its Agent and managed Pane are removed. Existing empty virtual Window cleanup
is preserved. Cancellation prevents admission; admitted retirement and deletion
finish independently of later caller cancellation.

Inactive offline/unknown Registry cleanup keeps existing CLI parity when no
owner/child witness or claim is available. This differs from `StopAgent`, which
refuses an unwitnessed retired generation. Present private retirement evidence
must confirm exact owner/child retirement. Previously, CLI claim deletion could remove Registry resources and return while
the claimant remained alive. The shared executor now durably requests claim
release and waits for the claimant to retire before removing those resources.
A claim whose claimant is proven gone needs no release: its file is removed.
The existing CLI runtime/evidence projection, text and receipt remain unchanged
for claim cleanup; no provider Wait is invented.

The SDK uses its frozen explicit Config/State/Registry roots and never invokes a
CLI subprocess. Failures preserve their cause and the reviewed exact resources
in `DeleteResult.Plan`; `Committed: false` can follow an admitted Stop or claim
release. Inspect those resources and their termination evidence before using
exact public stop/resume/delete recovery commands. Do not automatically replay
an uncertain deletion. Successful results carry the deletion receipt,
OperationID and any best-effort deletion-record warning in Notice.

## Exact Agent turn control

`StartTurn`, `SteerTurn`, `DeliverTurn` and `InterruptTurn` accept
`core.TurnRequest{Ref: "uid:..."}` and return `core.TurnResult`.
Project and Window optionally scope the explicit reference. Text is required for
input; Generation and process Binding optionally pin an observed activation.
Use the client's explicit ConfigDir, StateDir, HomeDir and SocketPath. No active
Pane or ambient operator identity is inferred.

Native Codex supports all four actions. Existing process Codex owners support
start, steer, deliver and interrupt; Claude process owners support start and
interrupt. Claude tmux supports interrupt with explicit caller-reported `Via`,
validated using the CLI's client-name rule. The durable audit precedes one Esc;
`Delivery="sent"` means tmux accepted the key, with cancellation unconfirmed.

A Claude tmux interrupt has the CLI's 10-second deadline and reports a failed
tmux command in the CLI's words. Without `SocketPath`, it first resolves the app
socket as `agent turn interrupt` does outside tmux, under the `TMUX_TMPDIR`
captured by `NewClient`: a running server that is not proven app-owned is
refused with `claude turn interrupt unavailable: resolve exact tmux socket: ...`.
An explicit `SocketPath` names the exact server and skips that proof. The
inherited `TMUX` is never read.

For Antigravity process owners advertising `image-input-v1` in `Actions`,
`StartTurn`, `SteerTurn` and `DeliverTurn` accept `TurnRequest.Images`
(`*core.TurnImages`) alongside nonblank `Text`. For example, set
`Images: &core.TurnImages{png, jpg}` with raw bytes, not paths or base64.
Leave the pointer nil for text alone; a non-nil empty batch is invalid.
Requests remain comparable with `==`, which compares image pointers,
not contents. Use `reflect.DeepEqual` to compare contents.
The owner sends one prompt with text first and images in slice order. Keep
the bytes unchanged until the call returns. The SDK checks PNG, JPEG, GIF
or WebP signatures, not full decodability. Limits are 64 images, 20 MiB
per image and 30 MiB total, separate from the control envelope limit.
Invalid image data or sizes return `CodeTurnInvalidInput` before submission.
Other providers, tmux, interrupt and older owners without the capability
refuse image input; there is no fallback to text alone. As with text,
inspect an unknown outcome before retrying.

Grok process owners support `StartTurn` and `InterruptTurn` only.
Antigravity process owners support all four actions. `SteerTurn` writes an
additional ACP prompt to the running session. `DeliverTurn` starts if idle
and steers otherwise. A change of turn during admission is refused, not
retried. For these two actions `ThreadID` names the session and `TurnID`
the original host operation. A steer reports `Acceptance="host"` and
`Delivery="unconfirmed"`: ACP does not pin a prompt to a provider turn or
acknowledge consumption. Completion may race the write. Each additional
response emits a `steer-result` process event with the input's `operation`,
`stopReason` and `error` (null or an RPC code object). The host publishes
the original `turn-result` only after all replies, in either arrival order.
The default host fences up to 255 additional prompts per turn. Further
inputs are refused as stale before writing. If a reply never comes, stop
the owner rather than replaying the input.

`InterruptTurn`
requires a recorded active turn and sends one ACP `session/cancel` notification
for that session. `Accepted` confirms the write only. Final updates may arrive
until the prompt result; `stopReason: "cancelled"` confirms cancellation.
Idle, stale and repeated cancellation requests are refused. If the first
turn was cancelled, the next input includes launch guidance again.

Claude tmux input and Claude steer/deliver remain unsupported.

A child-free deferred claim changes only one call: `StartTurn` on a resumable
Claude or Codex process Agent whose claim is live and not stopping. The CLI hands that
first input to the waiting claimant. The SDK does so only with
`TurnRequest.AllowDeferredFirstInput`; without it the call is refused before
effects with `CodeTurnDeferredUnsupported`. Every other call ignores the claim
and returns what the CLI returns for the retired Agent, such as `CodeTurnStale`
or `CodeTurnProviderUnsupported`, with the same message. `SteerTurn`,
`DeliverTurn` and `InterruptTurn` never read the claim, so the field does not
change their result.

### Hand a first input to a waiting claim

With `AllowDeferredFirstInput`, `StartTurn` records the input under the claim
guard as `agent turn start` does, and the claimant starts the provider with it.
The claim is not released first, and an earlier first input wins. For a detached
claim, an `agent stop` that finished or was requested before the claimant takes
the input also wins.

The field also applies to a foreground claim: the terminal that holds it
receives the input. `agent stop` does not release a foreground claim, so an
input handed over after such a stop still starts the Agent. A caller that must
not do that leaves the field off for a claim that
`PreflightStopAgentFromPrepared` refuses with `process-delete-refused`; it
refuses every foreground claim. That preflight is an observation: a foreground
claim that replaces the observed claim before the hand-over is not excluded.

| Outcome | `TurnResult` and `Refusal.Code` |
| --- | --- |
| The provider accepted the input | No error; `Accepted`, `Process`, `Mode="start"`, `Operation` is the claimant's turn and `Generation` the new generation |
| `Binding` or `Generation` names another generation; nothing recorded | `CodeTurnStale` |
| Already stopped, stop requested, or no claimant; nothing recorded | `CodeTurnDeferredNotWaiting` (`turn-deferred-not-waiting`) |
| Another first input or a held peer message is first, or the message store stayed locked; nothing recorded | `CodeTurnBusy` |
| Text over 32768 bytes; nothing recorded | `turn-input-too-large` |
| Recorded, but ended before any provider write (a stop won, or time ran out) | `CodeTurnDeferredNotDelivered` (`turn-deferred-not-delivered`), `OutcomeUnknown=false` |
| Whether the provider received it is unknown | `CodeTurnTransportUncertain`, `OutcomeUnknown=true`; do not send it again |

When `StartTurn` succeeds, the Registry already shows the generation named in
`TurnResult.Generation`. `Generation` is empty only when the Registry no longer
pairs that turn with a generation, for example after another resume.

The wait ends 30 seconds after the input is recorded, or at the caller's earlier
deadline. Taking the claim guard can add up to 2 seconds, looking for a held
peer message up to 2 more, and recording a cancellation up to 2 more. A caller
that leaves during the lookup records nothing.

When the context ends, the input is not delivered only if the SDK records the
cancellation under the claim guard before the claimant takes the input; the
call then returns the context's error. When the claimant already took it, or
the cancellation could not be recorded, the call reports an unknown outcome. An
input whose cancellation was not recorded can still be taken within 30 seconds
of being recorded, so do not send it again. A result recorded at that same moment is returned as it is.

A process Codex or Antigravity steer that finds no turn to join is refused with
`CodeTurnBusy`. Its message is the CLI's error line, including the next step
(``; next: `projmux agent turn start uid:... -- <text>` ``). Busy refusals of
other actions carry no next step.

For a promptless Claude created through the process CLI, `StartTurn` accepts the
first input even when its verified `SessionStart` precedes the call. Stream
readiness still requires matching `system/init`; the hook alone is insufficient.
`DeliverTurn` retains its existing Claude unsupported refusal with no input
write. Remote process control has a 64 KiB JSON envelope limit, including
escaped text and routing fields.

`handle.CheckTurnInput(agentUID, action, text)` on a prepared Registry snapshot
reports, before anything is sent, whether `text` fits that envelope for one
`"start"`, `"steer"` or `"deliver"` input to the process Agent as the handle
records it. It builds the frame the send builds and measures it with the encoder
that frames it. It judges size only and reads no file: nil does not mean that
the input is admitted. A blank text (empty or whitespace only) is not refused
for being blank by either size judgement, while a send refuses it with
`CodeTurnInvalidInput`; the size limit applies to it as to any text. An input
over the limit is `CodeTurnInputTooLarge` (`turn-input-too-large`); sending it
anyway fails as before. An unknown action is `CodeTurnInvalidInput`, an unknown
Agent `CodeResourceNotFound`, and a handle that was not prepared
`CodePreparedSnapshotInvalid`. An Agent without a current process activation of
its own on its recorded Pane is `CodeTurnStale`, including a degraded snapshot
whose Pane records another Agent or Pane (`TestSDKTurnInputSizeEqualsProcessSend`,
`TestCheckTurnInputRefusals`,
`TestCheckProcessTurnInputRefusesAnotherAgentsActivation`).

`projmux.CheckNewAgentTurnInput(text)` applies the same turn-envelope rule to a
first turn start of a process Agent that does not exist yet, with identifiers as
long as a create makes them and a session id of the longest length a host
accepts. A text it admits fits that first input when the session id and every
binding id, those of the reused Project and Window included, are ids JSON encodes
without escapes within the length a create makes (Claude issues UUIDs and projmux
uids need no escape); wider encodings are not covered. It does not judge the
create itself: a create writes its first message to the provider without this envelope and accepts
longer ones, up to the 1 MiB provider frame limit
(`TestCheckNewAgentTurnInput`, `TestWidestNewProcessBindingCoversGenerators`).

Deliver asks the native epoch or process owner to select idle start or busy
steer once. Only an explicit native `invalid-operation` refusal permits the
legacy start, then `turn-in-progress`, then steer path. Transport loss, timeout,
stale bindings and uncertain receipts never replay input. Codex steer preserves
`Acceptance="provider"` and `Delivery="unconfirmed"`.

Cancellation reaches admission, native authority fencing, Registry rechecks and
bounded transport. Inspect the result even when an error is returned: exact
refs, turn IDs and observed acceptance survive a later recording failure.
`OutcomeUnknown` identifies an indeterminate transport or malformed acceptance;
`Accepted` does not mean provider completion. Control replies may collapse lost
steer receipts into `stale-turn` or an incomplete process refusal. These ambiguous
responses conservatively report `OutcomeUnknown`; explicit pre-write binding
and socket refusals remain known. For explicit process start or
interrupt, `Operation` and the legacy CLI-compatible `TurnID` identify the host
request. Codex deliver/steer typed receipts instead identify the provider turn; a
public session read observes that provider turn separately. Inspect current identity before
recovery rather than automatically resubmitting. `*projmux.Refusal` exposes
provider/control/transport reason codes; context errors remain ordinary errors.
These methods invoke shared execution directly, without a CLI subprocess,
provider creation, Stop, resume or daemon changes.

## Process Antigravity approvals

Process Grok Agents use the same calls and fields.

Use `ListApprovals` for an exact process Agent. A pending ACP request appears
after the owner saves it. Inspect `ToolInput` (the original `toolCall` and
`allowOnce` / `rejectOnce` flags), `Answers` and `Answerable`. When denial is
offered, `DenyDecision` is `reject_once`. Pass the saved ID to `AnswerApproval`
with `Allow: true` for `allow_once` or false for `reject_once`. No persistent
choice, native review or tmux fallback is available. An unavailable decision
returns `CodePermissionDecisionUnavailable` without settling the request.

The receipt confirms an audited store decision, not tool execution. A killed
owner may leave a waiting record until its deadline; a decision saved after
that owner died cannot reach the provider. If the
host is busy before writing, the owner retries only a still-pending token.
Do not resubmit a saved answer. A closed or answered request returns
`CodePermissionNotPending`; expiration returns `CodePermissionExpired`.
The owner cancels unanswered expired requests without selecting an option.

## File-only approval reads

```go
list, err := client.ListApprovalsWithOptions(ctx, "uid:agent-…",
    core.ApprovalListOptions{FileOnly: true})
if err != nil {
    return err
}
switch list.ReadMode {
case core.ApprovalReadModeStored:
    // Claude's saved waiting requests, with the existing answering and ToolInput DTO.
case core.ApprovalReadModeSingleRead:
    // This provider needs a separate ListApprovals call if live reads are wanted.
}
```

`FileOnly` selects the Agent from a degraded read-only Registry snapshot. It
never observes a runtime, invokes tmux or a provider/host RPC, acquires a
mutation lock, reconciles or writes the Registry, or starts a provider. Every
normalized non-Claude provider receives `single-read` success metadata with
its own Provider and AgentUID and an empty requests array. An empty array alone
is not a provider classification. Opening the saved source can fail before
classification; Claude store errors are returned without live fallback.
`stored` preserves the existing waiting-only, effective-expiration projection,
answering policy and ToolInput display fields. Reads leave source bytes,
permissions and modification times unchanged.

`ListApprovals` and `ListApprovalsWithOptions` with zero options retain their
existing live/store selection, refusal codes and JSON bytes. Their optional
`readMode` field is omitted. No new refusal token is introduced.

## Agent questions

For captured source metadata, opt in explicitly:

```go
list, err := client.ListQuestionsWithOptions(ctx, "uid:agent-…",
    core.QuestionListOptions{IncludeSource: true})
```

The envelope's optional `provider`, `runtime` (`core.RuntimeKind`), and `phase`
(`core.AgentPhase`) describe the exact recorded Agent and its owned Pane.
`session` is present only for a running process whose captured conversation
passed the before/after fence: Claude session ID or Codex thread ID. These
values describe this read; they are not control credentials or a guarantee
about subsequent reads. Missing ownership or an unidentified running
conversation is refused with `CodeQuestionStale`. Agent/Pane ownership,
activation, binding, generation, operation, provider, phase, conversation and
connection changes discard the entire result with that code. Progress,
observation timestamps and ordinary turn updates do not change source identity.

Optional `QuestionView.ItemID` and `ExactQuestion.ItemID` (`itemId` in JSON)
come exclusively from the same Agent's async record's opaque RequestID.
History keeps its recorded ID across generations. Exact async views use a
same-Agent, same-QuestionID saved record after source fencing. Native questions,
CLI async-message questions, absent records/IDs and other Agents supply no
item ID; values returned by a custom dispatcher cannot inject one.

Process history has `CanAnswer=false`; use `ExactQuestions` for current native
and async host state. Opt-in unmatched history preserves its saved State and
Disposition: an unavailable delivery does not turn a waiting question into
closed/process-stale. Actual saved transitions and same-ID exact projections
retain their existing meaning. Stopped process reads omit session and exact questions,
preserve partial/empty saved history even on saved-source errors, and never
query the host. Running process reads query the existing host with the supplied
context. CLI async-message records keep their independent Agent-UID policy
and answerability. A saved file that cannot be read hides only its own
questions: `UnreadableDeliveries` names it, as in
[stored questions](#stored-questions), and the read fails only when none of the
three files can be read. `ExactQuestions` then holds the questions the host could
read without the damaged file, and keeps its Agent running: a question in that
file stays pending until the file reads again. A host started by an earlier
version still refuses the read with `CodeQuestionStale` or ends its Agent. For a process Agent whose saved source cannot be
opened at all, no file is read, all three are named, and a successful exact read
remains available. No provider is started. This API does not batch reads or set a polling timeout; callers own
batch deadlines, concurrency limits and per-Agent unavailable reporting.

`ListQuestions` and zero options preserve the original behavior, error order
and JSON bytes, with source fields and item IDs omitted. A held question of a
running process Agent reads `CanAnswer=true` only while its host still lists it. This is an explicit
existing-host read option, not a file-only question API.


`Client.ListQuestions(ctx, "uid:agent-…")` reads the CLI's redacted question
projection. Use its opaque question ID and `CanAnswer`, including the captured
deadline and exact process generation. A completed original turn does not end a
still-valid async question. Older hosts and dispatchers remain read-only.

Submit every prompt explicitly in one `AnswerQuestion` call. Question and option
indexes are 1-based; use exactly one Option, Index, or Text per selection.

```go
text := "An explicit answer"
result, err := client.AnswerQuestion(ctx, projmux.AnswerQuestionRequest{
    Agent: "uid:agent-…", QuestionID: question.ID,
    Selections: []core.QuestionSelection{{Question: 1, Text: &text}},
})
// Inspect result even when err != nil: unknown delivery preserves the ID.
if result.Delivery == "async" && result.Outcome == "unknown" {
    // Lock the form. Do not resend this submission.
    return err
}
if err != nil { return err }
```

An async success returns `Delivery: "async"`, `Outcome: "submitted"` after ordinary
operator start/steer acceptance and durable app receipt settlement. This does not
prove model consumption or a completed answer, and adds no native per-question
RPC or acknowledgement. Readback uses `closed` / `async-submitted` /
`CanAnswer: false`. `CodeQuestionDeliveryUnknown` preserves the same ID and
`Outcome: "unknown"` with the error; its retained claim uses `async-unknown`. Never retry an
unknown submission. A repeated attempt returns `CodeQuestionNotPending` without
asserting that an earlier attempt had no effect.

The call receipt and a later exact, valid read are separate observations. A
submitted-row rename followed by a directory fsync error can leave an unknown
call receipt while a later read shows `async-submitted`. Preserve the original
receipt and error: the visible row is additional current storage evidence, not
retroactive call success, proof of crash durability, or model receipt/consumption.
An `async-unknown` row, read error, or absence does not resolve uncertainty. Keep
`CanAnswer: false` and never resend. When storage fails, a call's proven absence
of native input (`not-submitted`) and its visible stored disposition must also
be kept distinct; a retained unknown claim does not prove native input occurred.

`MaxAsyncQuestionTextBytes` is 4096 UTF-8 bytes per original, untrimmed direct
text. `MaxAsyncQuestionSelectionsBytes` is 16384 bytes for the normalized zero-based
`map[int]Selection` encoded by Go's `encoding/json`, including JSON escapes and
all fields. Private IPC retains its 65536-byte frame bound and native frames keep
their existing limits. Overflow returns `CodeQuestionAnswerTooLarge`; there is no
truncation or splitting. A set containing any secret prompt requires the native
surface (`CodeQuestionSecretNativeOnly`).

`CodeQuestionNotFound`, `CodeQuestionExpired`, `CodeQuestionStale`,
`CodeQuestionClosed`, `CodeQuestionBusy`, and `CodeQuestionHostUnsupported`
distinguish admission refusals. After validation the host locks the form before
claiming durable submission. A storage or proven pre-write admission failure
keeps it locked without native input; when storage is writable, readback uses
`closed` / `async-not-submitted`. Preserve storage errors and use the native
surface. Terminal history can disappear through normal pruning or generation
replacement without reopening the submission. `UpdatedAt` is a store state-change
time; no provider-acceptance or model-consumption timestamp is added.

Existing `Options.QuestionDispatcher` implementations retain their interface.
An implementation can additionally implement `QuestionReceiptDispatcher` to
return async answer receipts; implementations without it cannot submit async
answers. Blocking Codex, Claude, and legacy question contracts remain unchanged.

A process Antigravity form is a `held-question` that is answered with the same
call. `DeclineQuestion` sends the protocol's own decline for the whole form and
returns `Delivery: "held-question"`, `Outcome: "submitted"`; readback is
`closed` / `answered-direct`. A repeat is refused with `CodeQuestionClosed`,
and `Outcome: "unknown"` must not be resent.

For a current async set with `CanDecline: true`, call
`client.DeclineQuestion(ctx, agentRef, questionID)`. It returns a distinct
`core.QuestionDeclineResult`; its `Outcome: "submitted"` means an operator
non-answer notice was submitted, not an answer, native cancellation, or proof
of model receipt. The original turn may already have completed. The notice
covers the whole set and takes no selections. Successful readback is
`closed` / `async-declined` / `CanAnswer: false` / `CanDecline: false`.
Answer and decline race for the same once claim. A repeat returns
`CodeQuestionNotPending`; an earlier answer is never labeled a submitted
non-answer notice, nor is an earlier decline labeled a submitted answer.
Keep both actions locked for unknown or post-fence not-submitted outcomes,
including when a later valid read shows `async-declined`. Preserve the original
receipt and error; read failure or missing history never permits a resend.

`CodeQuestionDeclineUnsupported` covers blocking Codex, Claude, legacy, old
hosts, and dispatchers without decline support. Missing `CanDecline` means
false, independently of `CanAnswer`. Secret sets require the native surface.
An optional `QuestionDeclineReceiptDispatcher` supplies
`DeclineQuestionReceipt(context.Context, string, string)
(core.QuestionDeclineResult, error)` without extending `QuestionDispatcher` or
requiring `QuestionReceiptDispatcher`. A decline-only dispatcher can advertise
that capability while async answers remain unavailable. Wrapped errors retain
`errors.Is`/`errors.As` causes alongside typed outcome metadata. Already canceled
contexts before admission return the ordinary context error with no dispatch.

See [Headless Codex async questions](codex-async-questions.md).

### Stored questions

`Client.ReadStoredQuestions(ctx, "uid:agent-…")` returns the Agent's saved
questions as they are stored: held, then async, then CLI async records, each
oldest first, with `ItemID` on async ones. Unlike `ListQuestions` it asks no
host, needs no Pane and does not close a waiting async question that no host
holds. An elapsed deadline still reads as expired and a secret answer is left
out, and a held Codex question set with a secret prompt reads `CanAnswer`
false; `Provider`, `Runtime`, `Phase`, `Session` and `ExactQuestions` are empty.
`Client.ReadStoredQuestion(ctx, agentRef, questionID)` returns one of those
views; no such question of that Agent is a `CodeQuestionNotFound` refusal. Each
call reads the Registry once to resolve the Agent, and writes nothing.

The three kinds of question are saved in three files, and a damaged or
unreadable file hides only its own questions. The list returns the others and
names each unreadable file in `UnreadableDeliveries` (`unreadableDeliveries` in
JSON, omitted when every file was read) by the `Delivery` of its questions:
`held-question`, `async` or `async-message`. Check it before you treat the list
as complete. The list fails only when none of the files can be read.
`ReadStoredQuestion` finds a question in any readable file; when it finds none
and a file could not be read, it returns that file's error and not
`CodeQuestionNotFound`, since the question may be in it. `ListQuestions` and
`agent question list` still fail when a file cannot be read.

The stored view's `Delivery` tells what `AnswerQuestion` does without a process
host: an `async-message` question can be answered, while an `async` one needs
its current host and is refused as before without it.

### Reading many Agents with one Registry read

Each call above reads the Registry itself, so a consumer that asks every Agent
reads the same file once or more per Agent. `Client.NewAgentReads()` returns a
reader that shares that read. It opens no file until it is used and is safe for
concurrent calls, so make one per request and keep the request's own limits,
timeouts and per-Agent error handling. For a read that repeats, such as checking
whether process hosts are alive, you may keep one reader for as long as your
process runs. It reuses the Registry, never an earlier answer about a host: each
call looks at the host's current state.

```go
reads := client.NewAgentReads()
questions, err := reads.ListQuestionsWithSource(ctx, "uid:agent-…")
approvals, err := reads.ListApprovalsFileOnly(ctx, "uid:agent-…")
stored, err := reads.ReadStoredQuestions(ctx, "uid:agent-…")
one, err := reads.ReadStoredQuestion(ctx, "uid:agent-…", questionID)
snapshot, err := reads.ReadRegistrySnapshot(ctx)
process, err := reads.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: "uid:agent-…"})
```

| `AgentReads` method | Same value and refusals as |
| --- | --- |
| `ListQuestionsWithSource` | `ListQuestionsWithOptions` with `IncludeSource` |
| `ListApprovalsFileOnly` | `ListApprovalsWithOptions` with `FileOnly` |
| `ReadStoredQuestions` | `Client.ReadStoredQuestions` |
| `ReadStoredQuestion` | `Client.ReadStoredQuestion` |
| `ReadRegistrySnapshot` | `Client.ReadRegistrySnapshot` |
| `ReadAgentProcess` | `Client.ReadAgentProcess` |

Wherever the Client method reads the Registry, including before and after a
question list asks a running Agent's process host, the reader stats the file. It
uses the held Registry while the file is the same one and reads it again there
otherwise, so a change made during a read is judged the same way
(`question-stale`). `ReadAgentProcess` reads it once before it looks at the
host, and checks it again only when the host is gone or does not answer. The
file is therefore opened once, plus once per change seen, however many Agents are
read.
A failed read, or one during which the file changed, is not reused. An empty file
or an older schema, which the file alone does not decide, is read again every
time. Question and approval stores are read as before, and nothing is written.
There is no answer, decline or review method: use the Client.

## Stop a Project including headless Agents

`Client.StopProject(ctx, core.StopProjectRequest{Ref: "uid:..."})` stops the
Project's Running process Agents and its exact persistent tmux session through
the same batch executor as CLI `stop project`. Explicit ConfigDir, StateDir,
Registry and socket routing remain frozen on the Client. A process-only Project
can stop its born Agents when tmux is absent; no CLI subprocess or provider
executable is started. Project, desired topology, Agent, Pane and conversation
identities remain available for public CLI resume.

Process Stops dispatch concurrently with one shared deadline, bounded by the
earlier caller deadline or ten seconds. A process Agent whose provider has ended
gets the same thirty more seconds as `StopAgent`. Cancellation prevents admission;
admitted Stop and tmux compensation finish independently of later cancellation.
A child-free claim keeps the CLI Project-stop refusal policy: Running is retained
and no termination evidence is fabricated. This differs from `StopAgent`'s
individual claim release. Inactive Projects without a live session or Running
process Agent retain `CodeProjectNotLive`.

Born success requires the exact generation's actual Wait and both owner and child
kernel retirement. Previously CLI Project stop could confirm success after an
unreadable owner identity, or while its child still lived. Such uncertainty now
refuses success; the existing CLI failure token, timeout text and recovery
instructions remain stable. Typed causes remain available through error unwrap.

`StopProjectResult.Receipt` includes confirmed Agent stops even when another
owner or tmux fails. A failed tmux stop leaves the Project receipt action unchanged;
a successful tmux stop remains reported even when a process owner refuses.
`effects.runtime` is `stopped` only when a live tmux session and all selected
process Agents stopped. It is `partially-stopped` when confirmed stops coexist
with a failure or unconfirmed stop, and `agents-stopped` when no session existed
and all selected process Agents stopped. With no session, the Project action is
`unchanged`; confirmed Agent actions are `stopped`. The public `core.RuntimeEffect`
constants include `RuntimePartiallyStopped` and `RuntimeAgentsStopped`. Consumers
must accept these additional values; the receipt version and fields are unchanged.
`Stopped=false` does not mean that every runtime survived. `Interruptions` and
`OperationID` retain the existing tmux evidence/compensation summary. Inspect the
exact affected resources and failed Agent names/UIDs before public
stop/resume/delete recovery; do not automatically replay an uncertain Stop.
Failures use `CodeProjectStopExecutionFailed` with the original causes.
`CodeProjectHasRunningProcessAgents` remains exported for source compatibility;
Running process Agents no longer cause a batch preflight refusal.

### Recorded process resume recipe refusals

No current resume path produces this detail. The preparation entries that did
were removed; `ResumeAgent` resolves the settings again instead of refusing a
changed recipe. The types are kept for compatibility:
`*projmux.ResumeRecipeChangedError` (also `*core.ResumeRecipeChangedError`) still
matches with `errors.As` when a failed owner reply carries the detail, and the
shape below describes it.

The JSON fields are `Code` (`process-resume-refused`), `Reason`
(`relaunch-no-conversation`), `agentUID`, `changes`, `relaunchCommand`, and
`guidance`. Each change has `field`, `reason`, `recorded`, and `current`.
Values are string arrays: scalars have one element, including `""` for an empty
value; writable roots retain their order and use `[]` for no roots. Unknown
reasons have field `unknown` and values `["<unknown>"]`.

Fields appear in stable order: `profile`, `profileDigest`, `instructions`,
`instructionsDigest`, `model`, `effort`, `guidanceDigest`,
`projectGuidanceDigest`, `linkRulesDigest`, unknown reasons sorted by token,
`workspace.cwd`, and `workspace.additionalWritableRoots`. Only differences
reported by the existing resume guard are included. Profile changes include
name and digest; content changes expose digests, never instructions/profile
bodies, environment, credentials, or link URLs. Existing reason tokens and CLI
exit behavior remain unchanged; the human refusal adds these differences and
recovery guidance.

`relaunchCommand` names the exact Agent UID:
`projmux agent relaunch uid:<agent> --detach`; Claude adds `-- <prompt>`
(replace the placeholder with your next message). Explicit process relaunch
uses current settings and preserves the Agent UID, Pane UID, and recorded
conversation. `relaunch-no-conversation` still identifies the resume refusal;
it does not report conversation loss. Present the structured guidance directly
instead of parsing the error string. Relaunch remains an explicit user action.

## Provider account references

`Client.RegisterAccount(ctx, core.RegisterAccountRequest)` registers a
non-sensitive reference to an existing absolute provider directory.
`Client.ListAccounts(ctx)` returns active references; `Client.RemoveAccount(ctx,
core.RemoveAccountRequest)` retires an exact active name or `uid:account-…`.
All three use the Client's captured ConfigDir and the same catalog service as
`config accounts`. Authentication is always `unverified`; no credentials or
provider APIs are read and no provider is started.

```go
account, err := client.RegisterAccount(ctx, core.RegisterAccountRequest{
    Name: "work", Provider: "codex", Root: "/absolute/existing/root",
})
if err != nil { return err }
_, err = client.RemoveAccount(ctx, core.RemoveAccountRequest{Ref: "uid:" + account.UID})
```

`core.ProviderAccount` contains UID, Name, Provider, Root, Version, State, and
AuthenticationStatus only. Active names are globally unique; symlink aliases of
the same provider/root are duplicates. Removal keeps a tombstone and repeated
removal by UID returns `removed`. Re-registering the name creates a fresh UID.
Returned slices and values belong to the caller. `*projmux.Refusal` exposes
`CodeAccount*` reasons; `CodeAccountWriteUnknown` must not be automatically
retried. Cancellation retains `errors.Is` context identity. See
[provider account references](accounts.md) for storage and failure semantics.

### Detached process Agent creation

`CreateAgentRequest{Host: "process", Detach: true}` starts one Claude, Codex, Antigravity or Grok
Agent in the explicitly named Project and Window. Omitted `Host` continues to
mean tmux; the SDK does not infer the configured default host. Foreground process
ownership, tmux split placement, Pane anchors, and alternative launch lanes are
unsupported for this request.

Set `Options.ProjmuxExecutable` to the absolute executable of the same build.
The client freezes its explicit Home, Config and State directories and provider
environment at construction. Arbitrary absolute Config/State directories are
supported; they need not end in `projmux`. Creation uses the shared internal owned
launcher and startup identity/binding commit protocol. It does not invoke the
public `create agent` command or change the caller's environment.

The returned `CreateAgentResult.Binding` identifies the exact Agent, Pane and
owner generation; `PaneID` is empty because there is no tmux Pane. A successful
return transfers lifetime to the independent owner. Canceling the request or
exiting the SDK caller afterward does not stop the provider. Startup cancellation
and failure settle through the owned rollback path. Failures retain typed codes
and `CreateProcessError` causes with exact owner and binding references; a nonzero Binding identifies exact recovery resources when cleanup
cannot be confirmed. Inspect that generation before using `StopAgent` or `Delete`;
an uncertain startup must not be automatically retried.

A failed process post-create hook is `CodeProcessPostCreateHookFailed`
(`process-post-create-hook-failed`) in both `Refusal.Code` and
`CreateProcessError.Code`, for `CreateAgent`. Earlier
builds returned `create-execution-failed` for it; callers that matched that code
for a hook failure should match the new one. The Agent is rolled back, the
Binding and owner references and the message are unchanged, and any other
execution failure keeps `create-execution-failed`. Match the `Code`, not the
message.

### Relaunch an Agent

`Client.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: "uid:..."})` uses the
CLI's shared restart plan and stop/rebind sequence for an exact Claude, Codex or process Antigravity
Agent. Project and Window optionally scope the explicit reference; no current
Pane or caller Agent is inferred. `SocketName` is a tmux socket name as the CLI's
`--socket`, and `SocketPath` an absolute path as `--socket-path`. Setting both is
refused with `runtime-request-invalid`, either one replaces `Options.SocketPath`,
and a blank `SocketName` is unset. A name is resolved once, right before the
Stop, to the path of the server that answers to it; the Stop, its observation
and the resume all address that path, so none of them can reach another server.
A name no server answers to is refused with `runtime-server-unavailable` before
anything changes. The one exception is the app socket's name for an Agent with
no Pane to stop, which starts the app server as a request with no socket at all
does. The name is resolved below the `TMUX_TMPDIR` of the process at call time;
when the source or destination is a process host, below the one `NewClient`
captured, where the detached owner also starts a missing app server. A CLI
resume picks the server it runs in, so a failed Stop or resume on a socket,
whether `SocketName`, `SocketPath` or `Options.SocketPath` chose it, leaves
`Recovery` empty, and `Notices` names the socket and the SDK retry.
`DryRun` asks no server. Process Agents and public CLI host moves are supported as described below. Configure explicit Home, Config, State and socket paths,
and an absolute `Options.ProjmuxExecutable` from the same build.

`Profile` and `Instructions` are pointers: nil leaves the selection unchanged;
a pointer to `""` selects none. `Reset` contains `instructions`, `model` or
`effort` and cannot reset an item also explicitly set by the request. Profile,
instructions, model, effort and reset retain the CLI's layered settings rules.
A Running Agent with unchanged settings is left alone; an explicit Model always
restarts it. Offline and Failed Agents resume without Stop.

`DryRun` returns the plan without writes. A busy Running Agent requires
`Confirm`; this can interrupt its current turn. Cancellation prevents admission.
After Stop is admitted, rebind or failure recovery finishes independently of
later caller cancellation. The Agent UID and provider conversation are preserved;
a committed tmux rebind creates a new Pane/generation. Success acknowledges the
commit, not provider activation, a model response or terminal rendering.

`Capabilities` reports the five Codex process controls (`turn.start`,
`turn.steer`, `turn.deliver`, `turn.interrupt`, `approval.review`) from the
current owned process activation and matching durable thread, without requiring
tmux broker epochs. Stale, retired or mismatched process identities are not
eligible. Tmux authority checks are unchanged. This remains
Registry evidence, not a live execution guarantee: `LiveVerified` stays false,
and mutations revalidate the actual provider authority at execution time.

For Antigravity, `stop`, `mark-offline`, `relaunch`, the question actions and all four turn actions require a
process Pane. Turn identity is the operation tracked by the ACP host, not a
Codex thread. Availability does not probe session loading or process liveness.
`question.list` stays available on a stopped Agent; `question.enable` and
`question.disable` are unsupported. Grok follows the same rules for the actions
it supports; the question, message, steer and deliver actions are unsupported.

`CurrentModel` and `CurrentEffort` are the model and effort the Agent records,
the CLI's `currentModel` and `currentEffort`; they can differ from
`CurrentSettings`, which holds what the layers resolve to now.
`SettingsApplication` is the CLI's `settingsApplication`, computed by the same
shared code: `Entries` with `Setting`, `Status`, `Reason`, `Value`,
`RequestedValue` and `NextAction`, plus `NotAppliedCount`. It is nil until the
resume step completes, so a dry run, an unchanged outcome or a refusal before
resume leaves it nil. Process relaunches fill these fields from the CLI JSON.

Inspect the result even when the call fails: `Stop` and `Resume` retain their
receipts, `Outcome` distinguishes a failed Stop from failed resume, and `Recovery`
names the exact target when the relaunch used no socket. A failed Stop is observed as alive, closed or unknown;
closed can continue with a notice, while alive and unknown refuse success.
If the fresh Registry phase then refuses resume, `Recovery` is empty.
The error and notice identify the Agent and selected socket; when Stop was
attempted, they also identify the old Pane.
Inspect Registry and runtime state before further action; no immediate recovery
command is available. Other resumable failures name the recovery command or the
SDK retry.
Typed `*projmux.Refusal` codes and wrapped causes distinguish those results.
Native Codex uses its existing same-thread settings-update/verification protocol;
it never creates a new thread or turn as fallback. Do not automatically replay
an uncertain operation or a recovery command.

## Agent and Project session history

`Client.ListAgentSessions(ctx, projmux.ListAgentSessionsRequest{Agent:
"uid:...", Project: "uid:...", Windows: []string{"uid:..."}, Labels:
[]string{"team=review"}})` returns `core.AgentSessionsList`. `Agent` is required;
Project, Windows and Labels are the explicit scopes and AND label filters from
`agent sessions list`. No active Pane, current directory or implicit scope is
used. `Client.ListProjectSessions(ctx, projmux.ListProjectSessionsRequest{
Project: "uid:..."})` returns `core.ProjectSessionsList`. Its only selector is
one required Project name or `uid:` reference, as on `agent sessions project`.
A removed Project can be read only by its exact canonical Project UID; its
`ProjectName` is empty.

Both methods use the Client's captured HomeDir, ConfigDir and StateDir without
changing the environment. They share the CLI's read service and preserve its
current/history join, ordering, recorded affiliations, removed Agent membership,
corrupt-line counts, unattributed and ambiguous session counts, and JSON keys.
Missing history produces an empty session array. Returned slices and optional
time pointers belong to the caller; modifying them cannot affect later reads.
Cancellation before admission reads nothing, and neither successful nor refused
reads write Registry or history state.

Selection failures use the existing `CodeSelectorInvalid`,
`CodeResourceNotFound` and `CodeSelectorAmbiguous` typed refusals. A provider
without session history returns `CodeSessionsProviderUnsupported`. Registry read
failures use `CodeRegistryUnavailable`; history filesystem errors and context
cancellation remain ordinary errors.

`TranscriptPath` is recorded metadata only. Codex paths that the CLI leaves
empty remain empty. These methods never read transcript contents, discover
provider accounts or transcript locations, backfill history, or infer new
Project affiliations. They do not start or contact a provider.

### Read a past Antigravity conversation

`Client.ReadAgentConversation(ctx, projmux.ReadAgentConversationRequest{Agent:
"uid:...", SessionID: "..."})` returns `core.AgentConversation` for one
conversation of the Agent's own session list, or its current one when `SessionID`
is empty. It matches `agent sessions read -o json`. `Updates` are ACP
`session/update` objects, oldest first, in the shape of the `provider-event`
payloads of `ReadAgentProcessEvents`, and here `user_message_chunk` is the only
record of the user's text, including the guidance sent with the first prompt.
Images are not replayed. `Omitted` counts older updates left out beyond 16 MiB.

The read starts a separate Antigravity process in the Agent's working directory,
loads the conversation, and ends it. It takes seconds, sends no prompt, writes no
projmux state, and works while the Agent runs or after it stopped; cancel ctx to
abandon it. Updates of a turn still running may be missing, and its open tool call
is replayed as `failed`: use the live events for that turn.

Refusals are `CodeSessionsProviderUnsupported` for another provider, whose rows
carry a `TranscriptPath` instead, `CodeSessionsSessionNotFound` for a
conversation that is not in the list, and `CodeSessionsReadFailed` when
Antigravity is not installed, not signed in, or refuses the load.

### Session lists from a prepared Registry snapshot

A caller that already holds a `*PreparedRegistrySnapshot` can list sessions
without reading the Registry again.
`Client.ListAgentSessionsFromPrepared(ctx, prepared, agent)` returns the
`core.AgentSessionsList` that `ListAgentSessions` returns for the same Registry
and history, and `Client.ListProjectSessionsFromPrepared(ctx, prepared,
project)` returns the `core.ProjectSessionsList` of `ListProjectSessions`. The
`agent` and `project` strings follow `ListAgentSessionsRequest.Agent` and
`ListProjectSessionsRequest.Project` (a name, or `uid:<uid>` for an exact
match; a removed Project is read by its exact Project UID). The Agent read has
no Project, Window or label scope. Only the history file is read: a Registry
file that changes after the handle was prepared does not change the result.
Selection and provider refusals are those of the Registry-reading calls. A nil
or zero handle, or one prepared by a Client with a different state root, is a
`CodePreparedSnapshotInvalid` refusal. The handle is never written, concurrent
calls with one handle are supported, results are caller-owned, and
cancellation before admission reads nothing.

Two pure functions join rows the caller already holds, for example the rows of
`ListRecordedSessions`. `CurrentAgentSession(agent core.Agent)` builds the
current row from the session reference stored in `agent.Status.SessionRef`
(the Claude session and transcript path, or the Codex thread); it reports false
when there is no reference, no Agent UID, an empty session id or a provider
without session history. `MergeAgentSessions(history, current)` joins history
rows and an optional current row into one row per Agent, provider and session,
in time order, by the rule the session lists use. Neither reads a file, and
their results own their pointers.

## Refusal text shared with the CLI

Creation name validation, Agent launch settings (including profiles,
instructions, model and effort), approval provider refusals, notification store
failures, and Project name exhaustion preserve the public CLI error text.
These messages can contain CLI flags such as `--effort`; callers should inspect
`Refusal.Code` for classification instead of parsing messages. Existing Code
values are unchanged.

`Rename` accepts exact Window, Pane and Agent references under a ControlSession
root as well as under a Project. It uses the same Registry transaction and
runtime mirror checks as CLI rename, without deriving an active target.

## Shared refusal codes and runtime names

These constants carry the values the CLI uses, so a consumer needs no copy.

| Constant | Meaning |
| --- | --- |
| `CodeProcessDeleteStopUnconfirmed` | `process-delete-stop-unconfirmed`: a delete whose process Agent Stop has no exact Wait receipt. |
| `CodeProjectStopAgentsStillRunning` | `project-stop-agents-still-running`: a Project stop that names process Agents which did not stop. |
| `CodeProcessResumeNotResumable` | `process-resume-not-resumable`: a process Agent with nothing to resume. |
| `CodeProcessResumeOwned` | `process-resume-owned`: a process Agent that already has a live owner. |
| `CodeProcessResumeRefused` | `process-resume-refused`: a process resume the recorded state does not admit. |
| `ProcessObservationReadLimit` | The budget a Registry process inventory observation gives each owner once its probe has a slot. The caller's deadline or the one for the whole inventory can shorten it. `ReadAgentProcess` has its own, separate budget. |
| `DefaultAppSocketName` | The tmux socket name of the projmux app server. |
| `RuntimeAnchorPaneEnv` | The name of the environment variable that carries the runtime mutation anchor Pane. The SDK does not read it. |

The five `Code` values are the tokens the CLI starts these refusals with. Not
every SDK call reports them in `Refusal.Code`.

## Split start source, socket path and first-input claim

These three reads give a consumer the values the CLI computes. None of them
reads the process environment, writes tmux or Registry state, or starts a
server or provider.

### Where a UI split starts

`ResolveSplitCWDSource(ctx, core.SplitCWDSourceRequest{From, ProjectRoot})`
resolves the source of a UI split the way the keybinding split and the Settings
row do. `From` decides first, then `[ai] split_cwd_from` in
`<ProjectRoot>/.projmux/config.toml`, then the global `config.toml` of the
config directory `NewClient` captured (`Options.ConfigDir` when set), then
`project`. A missing, unknown or unreadable value skips its tier, so no config
content is an error. The result is `Source` (`SplitCWDSourceProject` or
`SplitCWDSourcePane`) and `Origin` (`SplitCWDOriginFlag`,
`SplitCWDOriginProject`, `SplitCWDOriginGlobal` or `SplitCWDOriginDefault`).
A blank `ProjectRoot` reads no Project config; a relative one is refused with
`CodeRuntimeRequestInvalid`. Reading the global config applies the CLI's
permission repair to that file and its directory; no content is written. The
CLI's own `--cwd-from` flag does not use these tiers.

### Tmux socket path

`ReadRuntimeSocketPath(ctx, RuntimeSocketPathRequest{SocketName})` returns the
`#{socket_path}` the server on that socket name reports, resolved below the
`TMUX_TMPDIR` `NewClient` captured. A blank `SocketName` uses the Client's
route: `Options.SocketPath`, else the app socket. With `Options.SocketPath` and
no `SocketName`, that value is returned without asking any server, so it does
not prove that a server runs.

A read the server did not answer is a `Refusal` with
`CodeRuntimeServerUnavailable`: no server on the socket, a failed tmux command
or an empty answer. `Error()` is the tmux command's own failure as the CLI
reports it, and the failure stays reachable through `errors.Unwrap`. A canceled
or expired context returns the context error.

### First-input claim of an Agent

`ReadDeferredClaimState(ctx, DeferredClaimRequest{Ref, Project, Window, Prepared})`
observes the claim a process Agent's owner holds while it waits for the first
input. `Prepared` is optional: a handle from `PrepareRegistrySnapshot` of the
same state root, so a caller reading many Agents decodes the Registry once. The
claim itself is read on every call, with no claim guard.

| Field | Meaning |
| --- | --- |
| `AgentUID` | The resolved Agent. |
| `Present` | A claim is recorded. The fields below are zero without one. |
| `Provider` | The provider the claim names. |
| `StopRequested` | The claim carries a stop request. |
| `Inflight` | A first input was selected and its provider write is not settled. |
| `Live` | The claiming process still runs. |
| `RegistryMatch` | The claim names the Agent's recorded process session. |
| `Waiting` | Exactly `Present`, and `Provider` equal to the Agent's spec provider, and not `StopRequested`, and not `Inflight`, and `Live`, and `RegistryMatch`. It does not check the Agent's phase or whether a Pane is live. |

An Agent without a claim, including a tmux Agent, is a state with `Present`
false. A missing or ambiguous Agent refuses as the other exact Agent calls do.
A damaged claim record is refused with `CodeProcessResumeRefused` and the CLI's
message. A handle `PrepareRegistrySnapshot` did not make, or one of another
state root, is refused with `CodePreparedSnapshotInvalid`.

`ReadDeferredClaimStates(ctx, DeferredClaimsRequest{Refs, Project, Window, Prepared})`
reads the claims of several Agents with one Registry read and one Agent selector
built for the call, not one per ref. `Project`, `Window`
and `Prepared` mean what they mean for `ReadDeferredClaimState`; a `Prepared`
handle reads no Registry at all. It returns one `DeferredClaimResult{Ref, State, Err}`
per ref, in the order of `Refs`, and each equals what `ReadDeferredClaimState`
returns for that ref, error included, so one blank, malformed, missing,
ambiguous or damaged ref does not hide the others. Only a call-level problem
returns an error and no results: a handle that is not usable, a Registry that
cannot be read, or a canceled context. An empty `Refs` returns an empty slice and
reads nothing. Nothing is written and no claim guard is taken.

## Notification queue change signals

`SubscribeNotificationChanges(ctx)` returns a `<-chan struct{}` that signals
changes of the saved notification queue, and `PublishNotificationChange(ctx)`
signals them. Both use the Unix datagram sockets the CLI uses, so an SDK
subscriber receives what the notify sidebar receives, and a sidebar receives an
SDK publish.

Subscribe first, then call `ListNotifications`, and list again after every
signal:

- There is no initial signal and a signal carries no value.
- The channel holds one pending signal. Several publishes may be merged into
  one, and a slow receiver never blocks a publisher. Delivery is best effort.
- Only publishing paths send a signal: `create notification` and
  `notification push`, the Agent attention and hook producers,
  `notification reconcile`, and `PublishNotificationChange`. `notification ack`,
  `delete notification`, sidebar and focus acknowledgements, the process Agent
  attention projection and `AckNotifications` change the queue without a signal;
  call `PublishNotificationChange` when others should reload.
- Canceling `ctx` closes the channel and removes the socket. A subscription that
  is never canceled keeps its socket until the process exits. A later publish
  removes the sockets of processes that no longer run.

The sockets live in `notify-queue-events` below the captured state directory.
When that path is too long for a Unix socket, the temp directory `NewClient`
captured is used, then a short per-user path below `/tmp`. A `TMPDIR` change
after `NewClient` is not seen, and a CLI run with a different `TMPDIR` can then
choose a different directory. A shared directory must be a real directory owned
by the user with mode `0700`.

Publishing with no subscriber succeeds, and a socket that cannot be written is
skipped. A context already canceled returns its error. A publish checks it only
before it starts: a started publish tries every socket, each write bounded by
20ms, without stopping on cancel.

A `Refusal` with `CodeNotificationEventsUnavailable`
(`notification-events-unavailable`), whose `Unwrap` reaches the cause, reports:

- for both calls, a socket path that is too long in every candidate directory;
- for `SubscribeNotificationChanges`, a directory that cannot be prepared (an
  untrusted shared directory included) or a socket that cannot be bound;
- for `PublishNotificationChange`, a shared directory that fails the trust check.

A directory below the state directory that cannot be used gives a publish no
signal and a nil error, as in the CLI. Parity is pinned by
`TestSDKSubscribeNotificationChangesReceivesCLIPublish`,
`TestSDKPublishNotificationChangeReachesCLISubscriber`,
`TestSDKNotificationChangeSocketEqualsCLI`,
`TestSDKNotificationEventsRefusal` and
`TestNotificationEventsUseCapturedTempDir`.

## Peer messages and receipts

`Client.SendMessage(ctx, projmux.SendMessageRequest{Source: "uid:agent-…",
Target: "uid:agent-…", Text: "untrusted coordination"})` submits the same peer
coordination as CLI `agent message send`. Both references must resolve to exactly
one Agent. Source selects an unverified Agent anchor; it does not authenticate the
caller, grant operator authority, or select a user-input channel. No active Pane,
current directory or inherited tmux actor is inferred.

`MessageRef` optionally supplies the CLI's idempotency reference. After current route admission, a repeated matching reference returns its
stored receipt without dispatching again; a
changed immutable envelope refuses. `ReplyTo` preserves conversation correlation,
exact conversation incarnations and the original deadline. Operator-origin
messages cannot be replied to through a peer route. `TTL` zero selects ten
minutes; positive values are bounded by 24 hours. Payloads retain the existing
4096-byte UTF-8 limit, and Claude's serialized auth-plus-content frame retains its
8192-byte limit. There is no truncation, splitting or automatic retry.

Use the Client's explicit Home, Config, State and socket paths. Claude sends also
require an absolute `Options.ProjmuxExecutable` of this build so held delivery can
use the existing internal release helper with those same captured paths. That
helper inherits no provider messaging credentials or active Pane context. Sending
to an existing child-free deferred claim retains its existing held receipt and
claimant-driven first-peer delivery; this API does not create a new owner.

Both methods return `core.MessageReceipt`, including MessageRef, ConversationRef,
ReplyTo, opaque Source and Target fences, Deadline and Delivery. Delivery.State
uses `accepted`, `held`, `delivered`, `refused`, `expired`, `stale` or `failed`.
`Delivery.OutcomeUnknown` is a separate boolean; preserve it and Reason even when
the call returns an error. Delivered acknowledges peer context acceptance, not
model consumption, a response, or completion. A held receipt preserves the CLI's
existing release order and deadline. An uncertain outcome must never be
interpreted as a proven absence of delivery or automatically resent.

`Client.MessageStatus(ctx, messageRef)` follows the original receipt without
submitting input. Terminal receipts are returned as stored. Nonterminal reads can
persist the CLI's existing expiry, removed/stale target, or provider status
projection; status is not a promise of a write-free filesystem read. The result
is a snapshot whose values belong to the caller.

Inspect a partial receipt on error before recovery. Typed `*projmux.Refusal`
codes distinguish invalid input, missing messages, immutable retry mismatches,
route unavailability and delivery failures. Context cancellation remains available
through `errors.Is`. Qualification, provider creation, user turn input and
operator authentication are separate APIs and are not added by peer messaging.

### Operator messages

`Client.SendOperatorMessage(ctx, projmux.OperatorMessageRequest{Operator:
core.NewMessageOperator("<client>"), Target: "uid:agent-…", Payload: "…"})` sends
operator coordination input to one Claude Agent: the operator origin
(`{"kind":"operator","client":"<client>"}`) and operator authority, no source
route and no reply. `core.MessageOperator` has an unexported client name, so
decoding request data (JSON, a form, a peer envelope or a `Source` string) never
produces one; its zero value names none and is refused. A client name outside
the operator client rule refuses with `CodeMessageInvalidInput` before anything
is read or written. The SDK does not authenticate the person: confirm who the
operator is before you attach `Operator`, as with `CreateAgentRequest.Operator`.

The send runs the same target resolution, capability and route refusals, frame
pre-check, acceptance, delivery or hold as a peer send, with errors spelled
`<client> message send`. `MessageRef`, `TTL`, the payload and frame limits and
`Options.ProjmuxExecutable` behave as for `SendMessage`. The result carries the
`core.MessageReceipt`, the rendered Claude push `ContentBytes`, and the `Action`
the receipt names: the held action of a held receipt, the failure action of a
terminal undelivered one, and empty otherwise. An error with a receipt
`MessageRef` means the message was accepted; never resend it, and read an
uncertain outcome with `MessageStatus`.

Operator input to any target but Claude is refused with the reason
`operator-origin-target-not-claude` before the target's route is resolved or
anything is written; a Codex Agent takes operator input as native turns instead.
`projmux.CodeOperatorOriginTargetNotClaude` is that reason and the refusal's
`Code`, and `projmux.ErrOperatorOriginTargetNotClaude` matches it under
`errors.Is`, including through wrapping. `SendMessage` never sends operator
input.

### Operator requests

`projmux agent message send <agent-ref> --operator [--ttl <duration>] [--wait
<duration>] -- <text>` sends nothing. It queues one operator request and prints
its ID; a person approves it later in an approving client, and only that
approval sends the message, once. The CLI has no approve or reject
command. An unapproved request expires at its deadline (default ten minutes,
at most 24 hours) and nothing is sent, so a build whose client does not know
this feature leaves every request to expire.

The queue is one private file under the state directory (mode 0600, one
exclusive lock). A request is `pending` until an approval claims it, then
`delivering`, then `delivered` or `failed`; a pending request past its deadline
reads as `expired`. A request that reached `delivering` is never claimed again,
so the same request is never sent again automatically. Its outcome is then
unknown, not failed: queueing a new request for the same text can deliver it
twice, so read the target Agent's messages (or `MessageStatus` when a message
ref is known) before deciding.

- `Client.ListOperatorRequests(ctx)` returns every request, oldest first, with
  the full body, its `BodySHA256`, the target Agent UID, the requester's pid,
  start and terminal as evidence, and the receipt once one exists. It changes
  nothing. `agent message send --operator --wait` reads the same queue through
  the same service read.
- `Client.ApproveOperatorRequest(ctx, projmux.ApproveOperatorRequestRequest{ID:
  "operator-request-...", BodySHA256: "..."})` is the only path that sends. It
  claims the request under the store lock only when the request is pending, not
  past its deadline, and its stored body has the digest the approver was shown;
  then it sends as `SendOperatorMessage` does, under the operator client
  `cli-approved`, and keeps the receipt on the request. The result is the
  same `OperatorMessageResult` a direct send returns, and `--wait` prints the
  stored receipt the way a peer send prints it. A second approval, a late one, a
  changed body, an unknown ID and an unreadable store each refuse and send
  nothing, with the codes `CodeOperatorRequestNotPending`,
  `CodeOperatorRequestExpired`, `CodeOperatorRequestBodyMismatch`,
  `CodeOperatorRequestNotFound` and `CodeOperatorRequestStoreUnavailable`. A
  send that ran but whose result could not be recorded returns
  `CodeOperatorRequestRecordFailed`, and the request stays `delivering` and is
  never claimed again. When the result's `Receipt` has a `MessageRef`, the
  message was accepted and may have been sent: read the receipt, and
  `MessageStatus` with that ref, before queueing the same text again, unless
  you accept a possible duplicate. When it has none, the send ended before it
  had a receipt, there is no ref to give `MessageStatus`, and the error text
  holds the send's own cause. A target
  that is gone or not Claude ends the request as `failed` and is not retried.
  This is the one SDK entry whose only caller is a client that has confirmed
  the person. The SDK does not check a session or authenticate anyone: that the
  approver is the person, for example through a browser session, is the
  caller's responsibility, and the operator client name `cli-approved` records
  only that the request came from the CLI and was approved through this entry.
- Text that the message send would refuse (over 4,096 bytes, not valid UTF-8,
  or holding a NUL) is refused when the request is queued, not at approval.

`--operator` is refused when the caller's process ancestry holds a managed
Agent's process or a provider process (by process name), or when any step of
the ancestry cannot be read. This is an early refusal, not a boundary: a
process can rename itself, and one that detaches from its parent (a double
fork, a service manager) leaves the ancestry. A projmux shell Pane that no
Agent owns passes. Within one Unix user nothing here is a security boundary: an
Agent could build a program on this SDK, or edit the queue file or a client's
session files, and no check in the CLI stops that. Closing it takes an approver
that runs as another Unix user or holds a secret only the person knows.

### Read-only message archives

`Client.ReadMessageArchive(ctx)` returns `core.MessageArchive`: live `Records`
with full `Payload`, reclaim-log `History` without bodies, and `Skipped` for
malformed or ref-less history lines (blank lines do not count).

Payload access: **권한: 같은 사용자의 StateDir 읽기, 비밀 처리 없음**.
Live bodies are exposed without redaction or secret filtering. Consumers decide
where they may display or forward them; this API adds no network endpoint.

The Client uses only its captured `StateDir`, including an explicit absolute
`Options.StateDir` override. It directly shares CORE's archive reader and store
validation, without Registry, provider or tmux observation. Missing files are
empty; read or store validation errors keep their original text and wrapped
causes and return no partial archive. Legacy store conversion happens in memory,
without migration writes. Unknown history keys and known fields from higher
history schemas retain the existing reader's meaning.

Live records preserve message/conversation/reply refs, full routes, origin and
all `MessageDelivery` fields, including reason and outcome uncertainty.
`PayloadBytes` is the UTF-8 byte length. History preserves schema version, refs,
state, acceptance time, payload length/digest, origin and both full or narrow
routes. An empty digest means it was not recorded. `Operator` on both shapes
comes from CORE's existing origin judgment; callers need not copy that policy.

Order and duplicates remain store → history.jsonl → history.jsonl.1, including
messages present in both live and history or repeated across generations.
Deduplication, sorting, graph aggregation and relay decisions belong to the
consumer. Slices are caller-owned, preserve nil/empty shape, and cannot change
later calls. Reads create nothing and take no lock. A store read observes one
complete renamed version, but there is no atomic snapshot across the three files.

`Client.ReadMessageArchive` checks cancellation before admission and after a
successful synchronous read. It cannot interrupt an ongoing file read; a reader
error takes precedence over cancellation during that read. Cancellation
returns a context error and no partial result. Existing `SendMessage` and
`MessageStatus` behavior is unchanged.

### Read-only deletion, termination and lifecycle records

Three calls read the record files of the Client's captured `StateDir`. A caller
needs neither their paths nor their formats.

| Call | Result | A row matches `AgentUID` when |
| --- | --- | --- |
| `Client.ReadDeletionRecords(ctx, request)` | `core.DeletionRecords`: deletions that were asked for and automatic Agent removals | the Agent is among `Targets` or `Affected` |
| `Client.ReadTerminationRecords(ctx, request)` | `core.TerminationRecords`: post-exit evidence, `core.TerminationEvidence` | `AgentUID` of the evidence is it |
| `Client.ReadAgentLifecycleRecords(ctx, request)` | `core.AgentLifecycleRecords`: CLI stop, resume and relaunch, `stop project`, idle sleep, and message wakes | `Agent.UID` is it |

`request` is `core.ReadRecordsRequest{AgentUID: "agent-…"}`; an empty
`AgentUID` returns every row. The actor of a row is never matched.

The deletion records also hold the rows of Agents that projmux removed by
itself: `Via` is `automatic` and the actor has no uids. When a recovery could
not read which Agents it removed, its row has empty `Targets` and `Affected`, so
no `AgentUID` matches it; read with an empty `AgentUID` to see it.

Rows are in file order and are not sorted, merged or deduplicated. A missing
file is an empty result. A line that does not decode, a deletion or lifecycle
line with another `schemaVersion`, and a termination line whose known fields all
hold zero values are left out and counted in `Skipped`, which covers the whole
file whatever the request selects. Blank lines do not count. A line that another process is still
appending can count in one read and be returned by the next. String values such
as `Basis`, `Operation`, `Via`, `Phase`, `Result`, `Source` and
`Classification` are returned as written, including ones this version does not
know. A file that cannot be read is an error with no partial result.

The reads take no lock, create and change nothing, and observe no Registry,
provider or tmux state. Cancellation is checked before and after each
synchronous read and cannot interrupt it.

`Reason` on a deletion or lifecycle row is what the caller wrote with
`--reason`, or the token projmux records for what it stops itself:
`idle-sleep` on a row with `Via` `automatic`, and `stop-project` on the stops of
`stop project`. A row written without a reason, or by a release that predates
it, has an empty `Reason`. Termination rows have none.

What the rows do not say:

- A `Reason` is the caller's claim as written, not something projmux verified,
  and an empty one means only that none was given.
- An empty actor does not mean that a human asked. `Actor.Basis` says what was
  read, and the records are provenance, not authentication.
- A resume that a message caused has `Via` `message`, one `settled` line and no
  `Reason`. Its `Actor` is the Agent that sent the message (`Basis`
  `message-source`), or has empty uids for operator input (`Basis`
  `message-operator`). The message itself is not in the row.
- A `requested` lifecycle line can stay without a `settled` one, for instance
  when the command was killed. `settled` means the start or the stop is over,
  not that the Agent ended.
- The three records are not joined into one event. The keys for joining them
  are Agent and Pane uids, the generation and `OperationID`.

What each command records is specified in the
[resource metadata model](design/resource-metadata-model.md).

### Detached process Agent resume

`Client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:agent-…",
Detach: true, Prompt: "continue"})` resumes an existing process Agent through
the same internal detached execution service as CLI `agent resume --detach`.
Claude requires a nonempty Prompt; Codex, Antigravity and Grok permit promptless resume. Agent UID,
Pane UID and provider conversation remain the same, with a fresh owner generation.
The process result has no tmux PaneID. `Binding` identifies the exact generation;
provide the last observed Binding in the request to refuse a changed generation.
Project and Window optionally scope the explicit Ref.

For Claude or Codex, `WaitForPeer: true` requires an empty Prompt. Success sets `ClaimWaiting` and
acknowledges an exact child-free owner claim with the previous Binding. The first
peer input starts the preserved conversation under a new generation. Stopping
that claim before birth releases it without inventing a provider Wait record.
Use the born binding from a fresh resource read after peer delivery.

`HostLost` chooses what a resume does with an Agent whose host process and child
are both gone (a same-host, kernel-proven absence, re-proved on every request).
Empty keeps today's behavior: a host-lost Agent is accepted, except with
`WaitForPeer`. `core.ResumeHostLostRequire` resumes only a host-lost Agent; an
Agent that is merely Offline is refused with `process-resume-not-resumable`, and
one whose owner is alive with `process-resume-owned`, before anything changes.
`core.ResumeHostLostRefuse` refuses a host-lost Agent with
`process-resume-not-resumable` and changes nothing. Both refusals carry the
existing `process-resume-refused` code, with the token in the message. An
unknown value, `require` with `WaitForPeer`, or any value on a tmux Agent is
refused with `resume-request-invalid` before effects. A request that sets a
policy fails closed when it reaches an executable that predates the field. The
decision is made in the owner process, and the reservation then compares the
recorded generation and the resume recipe again and, for a host-lost Agent,
re-proves that the owner and provider are absent. If the record or recipe
changed in between, the resume is refused with `process-resume-refused`; if
the absence can no longer be proven, with `process-resume-not-resumable`. Claude
still needs its first input.

Process requests require Detach and reject SocketPath.
The zero values preserve the tmux resume API; process-specific inputs on tmux
Agents refuse before effects. Use `RelaunchAgent` for process relaunch and host moves.

Use an absolute `Options.ProjmuxExecutable` from the same build. The constructor's
captured Home, Config, State and provider environment reach the detached owner
and supervisor, including arbitrary absolute Config/State directories. Later
ambient environment changes do not alter the request. No account selection or
AccountRef is added: captured CODEX_HOME and CLAUDE_CONFIG_DIR retain their existing
meaning. Authentication files are neither read nor copied by this API.

Cancellation before admission prevents execution. Startup cancellation settles
through the owned rollback path; after success, caller cancellation or exit does
not stop the detached owner. Inspect partial results on error: `*projmux.Refusal`
contains a typed code and wraps `*projmux.ResumeProcessError` with Owner and Binding.
Unknown cleanup retains exact recovery resources and must not be automatically
retried. A committed generation that later exits retains its actual termination
record; a child-free claim does not prove provider birth or a response.


### Resume preview

`ResumeAgent`, `RelaunchAgent` and both previews treat an Agent whose process
Pane row was removed by `delete pane` as a process Agent; see [Resuming after the
Pane was deleted](process-host-operations.md#resuming-after-the-pane-was-deleted).
`ResumeCandidateCode` reads records only and does not restore that row, so it
reports such an Agent as not resumable.

`ResumeAgentRequest{Ref: "uid:agent-…", DryRun: true}` asks whether a process
Agent can resume now, with the judgement `agent resume --dry-run` uses, and
changes nothing: no Registry or claim write, no provider process and no tmux
object. `Options.ProjmuxExecutable` is not needed. The result carries only
`Preview`, a `core.AgentResumePreview` whose JSON is the CLI's `-o json` output:

| Field | Meaning |
| --- | --- |
| `agentUID` | The selected Agent. |
| `resumable` | The stored records admit this resume. |
| `code`, `reason` | When not resumable, the token (`process-resume-not-resumable`, `process-resume-owned` or `process-resume-refused`) and the refusal text. |
| `binding` | The generation recorded on the process Pane; zero when no single process Pane records one. |
| `conversationID` | The recorded Claude session or Codex thread. |
| `hostLost` | The admitted resume recovers an Agent whose host and provider are both absent. |
| `promptRequired` | The resume needs a first prompt (process Claude). |

A resume refusal is a successful preview with `resumable: false`. An unresolved
reference returns the usual refusal. `Detach` is accepted, `HostLost` applies as
it does to a resume, and a nonzero `Binding` that differs from the recorded one
returns `resume-plan-invalid`. Any other launch input, and a tmux Agent, returns
`resume-request-invalid`.

The preview covers the stored record, the deferred claim and the owner's kernel
identity. It does not check the provider binary, workspace, profile,
instructions or attention ownership, and the state can change afterwards, so a
resume can still refuse.

#### Several Agents from one prepared snapshot

`client.PreviewResumeFromPrepared(ctx, handle, core.PreviewResumeRequest{Refs,
HostLost})` returns one `ResumePreviewItem{Ref, Preview, Err}` for each Ref, in
order, with the answer `DryRun` gives for the same `HostLost`. The Registry comes
from the handle and the Registry file is not read again; the deferred claim of
each Agent and the kernel identity of a recorded owner are still read. A Ref
that cannot be judged, such as an unknown or tmux Agent, is that item's `Err`
with the `DryRun` code and does not affect the others. An unknown `HostLost`, a
handle that was not prepared by this state root and a canceled context return an
error and no items (`TestPreviewResumeFromPreparedEqualsDryRun`).

`handle.ResumeCandidateCode(agentUID)` is the judgement of the records alone:
`""` for a resume candidate, otherwise `process-resume-not-resumable` or
`process-resume-refused`. `ok` is false, with an empty code, only for a handle
that was not prepared or a uid with no Agent row. It reads no file or kernel
identity and does not validate the Registry, so `""` is not an admission: a live
claim or owner or a damaged Registry can still refuse, and an Agent that lost its
host reads as not a candidate although a resume may recover it
(`TestResumeCandidateCode`).

### Process relaunch and execution host moves

Antigravity and Grok support same-host process relaunch only. Each loads the saved ACP
session and applies model and effort before the first prompt. Instructions
accompany that prompt, even when it comes after the relaunch.

`RelaunchAgentRequest{Ref: "uid:agent-…", Detach: true}` restarts an existing
process Claude, Codex, Antigravity or Grok Agent through the same internal owned executor as CLI
`agent relaunch --detach`, even when its settings are unchanged. `Prompt` supplies
explicit first input. Promptless same-host Claude instead returns `ClaimWaiting`
with an exact child-free claim and a frozen launch recipe. The first peer input
starts that recipe in the preserved conversation. Stopping the claim before
birth releases it without inventing an actual Wait record.

Set `Host: "process", Detach: true` to move a tmux Agent into an independent
process owner; Claude requires a Prompt for this move. Set `Host: "tmux"` with an
explicit `SocketName` or absolute `SocketPath` to move a process Agent into tmux. Unsupported
public CLI combinations refuse before Stop. SDK foreground process ownership is
unsupported. Omitted Host retains the source host and never uses the configured
creation default. Existing tmux-only calls retain their behavior.

Agent UID and conversation are preserved; same-host process relaunch also keeps
the Pane UID and starts a fresh owner generation. `CurrentHost`, `TargetHost`,
`Binding` and `ClaimWaiting` identify the result. An optional request Binding
fences the source generation. DryRun, self-target, busy without Confirm, stale
bindings and unsupported requests cannot stop the source. Old process writers
must pass exact Stop, actual Wait and retirement barriers before replacement.

A Codex Agent whose earlier host move left an unfinished transfer behaves as in
`agent relaunch`: that transfer takes precedence over every relaunch, on tmux
and process sources alike. `DryRun` and every request other than the exact
recovery one refuse before any effect with the CLI's text and its recovery
command; the Code is `relaunch-request-invalid`, where the CLI exits with a
usage error. Checks that run before this one on the same path (`Detach` for a
process destination, Codex prompt and provider checks) and a failure of the
exact recovery itself keep their own Codes. The exact recovery request is
`Host: "tmux", Confirm: true` with no Model, Effort, Profile, Instructions, Reset
or Prompt. It runs the CLI recovery through `Options.ProjmuxExecutable` and
reports `Outcome` `resumed`, `CurrentHost` and `TargetHost` `tmux`, and the
recovered `NewPaneUID`.

Use `Options.ProjmuxExecutable` from the same build. Frozen Home, Config, State
and captured provider environment reach the existing internal owner, including
arbitrary absolute Config/State roots. The SDK reads or changes no ambient
environment during the operation and does not select accounts or read/copy
credentials. No public CLI command is used as an execution subprocess.

Cancellation prevents admission; admitted tmux rebind/recovery finishes despite
later cancellation. Process startup failure or cancellation settles through the
owned rollback path. After a successful detached handshake, caller cancellation
or exit cannot stop its owner. Success proves ownership/commit, not a response.
Inspect partial results and `*projmux.RelaunchProcessError` (Owner, Binding, Code)
through `*projmux.Refusal` and errors.As. `CodeRelaunchSelfTarget` and
`CodeRelaunchSourceStale` distinguish those refusals; wrapped causes retain context
and stale-binding identity. Unknown cleanup never means Offline success; inspect
the exact resources before public Stop/Resume/Delete recovery and do not retry
automatically. The existing CLI admission and output contracts are unchanged.
`CodeRelaunchProcessUnsupported` remains exported for source compatibility.

`RelaunchAgentRequest.AllowHostLost` (default false) opts a same-host process
relaunch into the CLI `agent relaunch` recovery of an Agent whose host process
and child are both gone. CORE proves the absence again; the only caller
evidence is the optional `Binding` fence. With false or omitted the request is
refused as today, and the SDK never invents a Wait or ownership evidence. True
on an Agent that is not host-lost behaves like false.

Before any effect, `CodeRelaunchRequestInvalid` refuses true with a tmux source
or destination, a host move, or an unfinished Codex host transfer. It also
refuses the execution of a lost-host Claude relaunch with an empty `Prompt`; this
applies only to a Claude Agent that is actually host-lost, and a `DryRun` of it is
not refused.

The owner that relaunches a process Agent compares its record with the one the
caller read. With `Confirm`, a turn or pending control recorded in between does
not make the source stale; without `Confirm` it still does. `--yes` of
`agent relaunch --detach` works the same way.

`CodeRelaunchSourceStale` refuses a stale `Binding`. It also refuses a
host-lost source that changed after planning; that classification is limited to
the `host-lost preparation source changed` refusal.

The result carries the CLI's own answers for that lost-host Claude relaunch with
an empty `Prompt`. `PromptRequired` is true and `RelaunchCommand` names the CLI
recovery (`projmux agent relaunch uid:<agent> --detach --yes -- <prompt>`), in a
`DryRun` result and also in the partial result that accompanies the refusal of its
execution. Both stay empty and false otherwise. The SDK copies them and never
computes them.

`RelaunchAgentRequest.Prepare` (default false) asks a same-host process Claude
relaunch with `Detach` and an empty `Prompt` for a frozen, ownerless recipe
instead of the waiting claim. The result carries `Preparation`, a
`core.AgentResumePreparation` proof, and `ClaimWaiting` is false: the Agent is Offline on
its own Pane with no owner, claim or child, and `Outcome` reads as it does for
`ClaimWaiting`. Start the first input with `ResumeAgent` (`Detach`, `Prompt`,
`Binding: proof.Binding`), which fences the observed generation. The proof is
observed evidence, not authorization, and no request takes it back. Omitted or
false, the relaunch keeps the waiting claim and `Preparation` stays nil.
`Prepare` keeps this shape for a `DryRun` too: a `DryRun` of the right shape only
plans and has no `Preparation`. A Codex Agent, a non-empty `Prompt`, a tmux source
or destination, a host move, or a missing `Detach` is refused before any effect
with `CodeRelaunchRequestInvalid`.

## Profile name validation

`projmux.ValidateProfileName(name string) error` checks a name without a Client
or context. It uses the existing profile name rules, preserves case, and rejects
the reserved name `none`. It does not trim or normalize the input, check whether
a profile exists, access the environment, files, Registry, paths or network,
write anything, or take locks.

A valid name returns nil. Invalid names return `*projmux.Refusal` with
`CodeProfileNameInvalid` or `CodeProfileNameReserved`; `Name` and error text
preserve the existing profile refusal. `projmux.ReservedProfileName` is the
reserved name, `none`.

```go
if err := projmux.ValidateProfileName(name); err != nil {
    var refusal *projmux.Refusal
    if errors.As(err, &refusal) {
        fmt.Println(refusal.Code, refusal.Name)
    }
    return err
}
```

## Provider name normalization

`projmux.NormalizeProvider(provider string) string` maps a provider spelling to
its registered id (`codex`, `claude`, `antigravity`, `grok`) the way Agent records are
classified: it ignores case and surrounding space and returns an empty string
for an empty or unknown provider. It needs no Client or context and reads no
environment, file, Registry or network.

## Profile parsing and previews

`Client.ParseProfile(ctx, content)` checks UTF-8, the 64 KiB byte limit and
profile TOML vocabulary, returning `core.ProfileSpec`. It does not read profile,
instructions or Registry storage. Named instructions need not exist for parsing.
`ProfileSpec` exposes project, provider, instructions, model, effort, roles and
`ProfilePermissions` (sandbox, approval, allow, deny). `HasPermissions()` is true
when any permission value is set; empty tables and lists return false. Returned
lists encode as `[]`, and JSON fields use lower camel case.

`Client.PreviewProfile(ctx, name, content)` checks a storage candidate with the
same name, size, parse, instructions existence, role claim and immutable scope
rules as `WriteProfile`. It returns `core.ProfilePreview` with name, raw-byte
digest, byte size, spec and `DryRun: true`. Success reserves nothing: a later
write repeats all checks. Preview creates no files, directories, migrations or
locks, and does not read or change the Registry. Context cancellation returns a
context error; invalid profiles return the existing typed `CodeProfile*`
refusals and no partial result. I/O errors remain ordinary errors.

The matching CLI commands are `projmux profile parse [--file <path>]` and
`projmux profile preview <name> [--file <path>]`. Omitting `--file`, or using
`--file -`, reads stdin. Both commands print typed JSON, exit 2 for invalid input
and exit 1 for I/O failures. Existing `profile show` and `profile set` output is
unchanged; raw bytes remain available through `ReadProfile`.

These operations cover profile TOML and local storage admission. Bundle JSON,
bundled instructions, overwrite decisions, permission expansion confirmation
and atomic bundle import are outside this API.

### Replacing a profile and restoring its original

`Client.RecreateProfile(ctx, name, content, true)` replaces an existing profile
and permits a project scope change. It returns the existing
`core.ProfileWriteResult`. Confirmation is required. Cancellation, name validation,
confirmation, the new content's 64 KiB limit and writable path resolution precede
snapshot admission. The original must exist, fit the limit and pass pure parsing;
named instructions and role claims need not currently be usable.

The store prepares a same-directory snapshot before calling its existing Delete
and Write operations. New content receives every existing Write validation. If
Write fails, the store restores only the original bytes captured by that call,
without checking instructions or role claims again. A successful restoration
returns the original Write error and a zero result; the original file mode is preserved, including 0600 and 0640.
This intentionally changes the former app recovery behavior, which normalized
nonstandard original modes to 0600. A successful replacement uses Write's 0600 mode. Cancellation after admission
does not interrupt restoration. A readable in-directory symlink follows the
existing store behavior: Delete removes the link itself and restoration produces
a regular file, leaving its former target untouched.

If restoration also fails, `*projmux.Refusal` has
`CodeProfileRestoreFailed` (`profile-restore-failed`). Its message identifies the
profile, says the original was not restored and gives the retained snapshot path.
Both replacement and restoration causes remain traversable with `errors.Is` and
`errors.As`; the replacement's typed refusal is available below `Refusal.Unwrap()`.
Inspect the profile and retained snapshot before recovering or retrying. This is
not a successful replacement or a claim that nothing changed. The API accepts no
caller-supplied restoration bytes, path or mode. It does not provide crash
recovery or serialize concurrent external edits. Existing Write, Delete and
Preview behavior is unchanged; this operation adds no CLI command.

### Project guidance editing

`ReadProjectGuidance(ctx, projectRef)`, `ValidateProjectGuidance(ctx, projectRef,
content)`, `WriteProjectGuidance(ctx, projectRef, content, revision)` and
`DeleteProjectGuidance(ctx, projectRef, revision)` share the CLI's `agent guidance
read/validate/set --project <ref>` and `delete --project <ref>` service. A ref is an
explicit registered Project name or `uid:` ref; inactive Projects are supported.
An empty ref is refused. These methods read Registry through the same degraded,
read-only resource loader: a graph-invalid Registry can still select its Project,
while malformed, unsupported and lost Registry state is refused without repair.

`core.ProjectGuidanceFile` carries `projectUID`, `path`, `present`, raw `text`,
`bytes`, `digest`, `revision` and `maxBytes` (65536). The separate `source`,
`effectiveText` and `effectiveDigest` retain the existing Project guidance load
meaning: absent, empty and whitespace-only files are off. Raw bytes still
identify each stored state within the limit. Existing NUL is returned unchanged; invalid UTF-8
reads are refused with `agent-guidance-unreadable`. Validate a valid candidate to
obtain the current revision and replace invalid existing UTF-8 without reading it
as text. Candidates must be UTF-8 without NUL and fit the byte limit.

Existing oversized **Project** files return metadata with `oversize: true`,
`bytes` equal to the actual file size, `prefixBytes` equal to 65537 and
`prefixDigest` equal to the SHA-256 of those leading bytes. Total file reads are
bounded to 65537 bytes per state observation. `text`, `digest`, `source`,
`effectiveText` and `effectiveDigest` are empty; no partial body is returned or
used as effective guidance, and oversized bodies are not fully UTF-8 checked.
CLI `agent guidance read --project <ref> -o json` returns the same metadata;
plain reads retain `agent-guidance-too-large` with empty stdout. Global guidance
editing retains its existing oversized-file refusal.

The oversized file's revision binds the selected UID, presence, actual size,
file identity (device/inode), mtime and prefix digest. Inconsistent stat
observations return `agent-guidance-unreadable` without retrying. Use the revision
from read or validate to replace the file with a candidate within the limit, or
to delete it. A changed size, identity, mtime or prefix yields
`agent-guidance-stale`. A suffix-only edit that restores size, mtime and identity
is outside this bounded fingerprint guarantee. Recovery clears `oversize`,
`prefixDigest` and `prefixBytes`; normal raw revisions remain unchanged.
These three additive fields are always present in Project JSON (false/empty/zero
for normal files), which affects exact JSON comparisons and unkeyed Go struct
literals.

`core.ProjectGuidanceValidation` returns candidate text, bytes, digest, maxBytes,
projectUID and the current target revision. Read and validate create no locks,
directories, migration receipts or snapshots. A revision identifies the selected
Project UID, raw bytes and presence (or the bounded fingerprint above). Write and delete require it; stale inputs
return `agent-guidance-stale`. Both recheck under the shared guidance writer lock
and preserve global user guidance, policy and fragments. Writes use the existing
atomic save and permission policy. Deleting an absent file with its current
revision succeeds. Context cancellation or deadline before writer admission is
preserved without changing guidance; an admitted atomic mutation finishes.
External editors that ignore the lock are outside this concurrency guarantee.

## Project link rules in a degraded Registry

The existing `ReadProjectLinkRules`, `WriteProjectLinkRules`, and
`DeleteProjectLinkRules` methods require a valid Registry. Their `WithOptions`
variants accept a final value argument, `core.ProjectLinkRulesOptions`:

```go
options := core.ProjectLinkRulesOptions{AllowDegradedRegistry: true}
rules, err := client.ReadProjectLinkRulesWithOptions(ctx, "uid:proj-...", options)
preview, err := client.WriteProjectLinkRulesWithOptions(ctx, "uid:proj-...", input, true, options)
empty, err := client.DeleteProjectLinkRulesWithOptions(ctx, "uid:proj-...", true, options)
```

Omitting the option, or setting it to false, preserves strict behavior and result
JSON. CLI `link-rules show`, `set`, and `delete` accept the corresponding
`--allow-degraded-registry` boolean flag. This is a per-call choice, with no
saved setting or environment toggle.

Opting in permits link rules CRUD when an unrelated resource has a dangling
owner. Registry access stays read-only. The raw Project reference must match
exactly one row, and its UID must occur exactly once across all Projects, before
selector deduplication. A unique UID reference works even when another Project
shares its name. Missing, ambiguous, invalid, malformed, unsupported, lost, and
unreadable inputs retain the existing typed refusal codes. Rule validation,
`dryRun`, deletion confirmation, and result fields retain their existing meaning.

SDK reads, target resolution, validation, dry runs, and cancellation before
mutation admission leave the explicit Config/State paths unchanged, including
Registry and target/non-target rules bytes, directory modes, and modification
times. After admission, existing writer semantics apply: I/O errors or permission
repair can leave partial effects such as created directories. These methods add
no rollback or concurrency guarantee. CLI bootstrap, diagnostics journaling, and
legacy migration retain their existing policy; the CLI does not promise an
unchanged entire HOME directory.

### Project link rules by UID

`Client.ReadProjectLinkRulesByUID(ctx, projectUID)` returns
`core.ProjectLinkRulesRead`: the stored `Rules` of the bare Project UID and the
`*core.FileIdentity` of the file they were read from. It reads no Registry and
does not check that the Project exists, so a missing or malformed Registry does
not affect it; `ReadProjectLinkRules` keeps its selector, Registry admission and
result. The file is read with the same bounded, validating, symlink-confined
read: a missing file or directory is the zero rules with a nil identity and no
error, and nothing is created, locked or repaired; a malformed, invalid,
unreadable, non-regular, escaping or oversized file is a
`CodeLinkRulesUnreadable` refusal whose `errors.Is` and `errors.As` reach the
read's cause. An empty, `uid:`-prefixed or otherwise non-UID value is a
`CodeSelectorInvalid` refusal.

`FileIdentity` (device, inode, size, modification time and change time) is set
only when the stats taken immediately before and after the read find the same
regular file; compare whole values. It is not a content digest and proves
nothing about the Project or permissions. Cancellation is checked on entry and
before returning success, and a read failure takes precedence over it. The
result belongs to the caller.

`Client.ProjectLinkRulesDir()` returns the directory holding every Project's
rule file, for a caller that watches it for changes: a write or delete renames
or removes an entry. It only computes the path, reads no Registry and creates
nothing, so the directory may not exist.

### Agent deletion protection label

`SetAgentProtection` changes only `projmux.io/protected` on one existing Agent.
Use an explicit `uid:` ref, or a single name with explicit `Project`/`Window`
scope; the SDK never infers a target from an active Pane, cwd or environment.
Both Project and ControlSession descendants and tmux/process Agents are supported.

```go
result, err := client.SetAgentProtection(ctx, core.SetAgentProtectionRequest{
    Ref: "uid:agent-example",
    Protected: true,
})
// Set Protected: false to remove the key.
```

True writes the value `true`; false removes the key even if its old value is a
legacy value. Other labels, fields and relationships remain unchanged. `Agent`
is the projection from the same Registry commit; `Changed` is false on repeats.
The shared CLI label service performs the locked existence check and CORE write,
without CLI subprocesses, tmux or provider calls.

Handle `*projmux.Refusal` with `errors.As`: `CodeSelectorInvalid`,
`CodeSelectorAmbiguous`, `CodeResourceNotFound` and `CodeRegistryUnavailable`
distinguish selector and storage failures. A target that disappears before the
locked write returns `CodeResourceNotFound`. Cancellation before the locked write
preserves `errors.Is(err, context.Canceled)`/`context.DeadlineExceeded`; once the
write starts, the existing Store transaction completes.

Protection is still evaluated by the existing delete policy: presence of the
reserved key, including legacy values, protects deletion. After removing it,
call `PreflightDelete` again before any deletion effects. Profiles may still
protect an Agent. Setting the label grants no deletion permission. Session
authorization and the consumer's `agent.protection` mutation lock remain the
consumer's responsibility; this method supplies neither.

The SDK writes no diagnostics journal for refusals; recording a refusal is the
caller's job. The one SDK entrance that writes the operations journal is
`RefreshUsageIfDue`, which records usage collection outcomes only.

### Process resume results

Successful process `ResumeAgent` returns `MayBeTruncated` from the independent
owner's existing CORE `Previous.MayBeTruncated` value. True advises that prior
input may have been cut off; it proves neither actual truncation nor actual
Wait. A host-lost resume also returns this boolean. Failures, tmux, claim waiting and CORE results without that advisory
return false. Existing
Notices and CLI output are unchanged. Read the prior generation's
`LastTermination` (`reconcile` / `unknown`, no invented exit code) and
`ProcessSession.History` through `GetResource` on its Pane; the Agent exposes
the same termination evidence.

A successful `ResumeAgent`, process or tmux, returns `SettingsApplication`: the
CLI's `settingsApplication` for the same resume, computed by the same shared code
(`Entries` and `NotAppliedCount`, as in `RelaunchAgentResult`). A process resume
reports it from the independent owner, from the frozen record when one exists, for
ordinary and host-lost resumes alike. It is nil for failures and claim waiting,
and when `Options.ProjmuxExecutable` is an owner built before this field. CLI
output is unchanged.

## Stored Registry snapshot without observation

`Client.ReadRegistrySnapshot(ctx)` returns one caller-owned
`core.RegistrySnapshot` with the stored envelope (`APIVersion`,
`SchemaVersion`, `UpdatedAt`) and non-nil `Projects`, `ControlSessions`,
`Windows`, `Panes`, `Agents`, and `NameReservations` slices.
It reads the captured Registry once through the CLI's degraded read-only loader.
It preserves stored values, row order, duplicate UIDs, Offline Agents, and
nested data. It adds no runtime context or ownership resolution. Consumers
that follow owner references should use the first matching Project or Window
in these slices and process Agent rows directly, without deduplicating by UID.

```go
snapshot, err := client.ReadRegistrySnapshot(ctx)
if err != nil {
    return err
}
for _, agent := range snapshot.Agents {
    fmt.Println(agent.Metadata.UID, agent.Metadata.Name)
}
```

Pane rows keep their stored order. A Pane's runtime kind is its stored
`Spec.Runtime`; read it with `Spec.Runtime.EffectiveKind()`, which reports
`tmux` for legacy rows that stored no runtime. The stored value is not
rewritten.

This call performs no tmux observation, provider contact, locking, writing,
migration save, or permission repair. Its JSON has the stored Registry's keys
in the stored order, with every collection present; it exposes no Registry
path. The envelope, ControlSession and NameReservation fields were added after
the first release of this call, so its JSON now carries them as well. The
existing public resource values include their stored status fields, which are
returned unchanged and may be stale.
`ListResources`, `GetResource`, and `ObserveRuntime` retain their existing
observation behavior.

First use returns empty slices without creating state. Initialized missing or
empty state, malformed JSON, unsupported schema, and file read failures keep
the existing `CodeRegistryUnavailable` refusal and detail. Decodeable invalid
graphs remain readable. Cancellation is checked before captured path errors
and before returning success. A loader or projection failure wins over
cancellation during that work; cancellation does not interrupt file I/O.

### Reusing a held snapshot while the file is unchanged

`Client.ReadRegistrySnapshotCached(ctx, previous)` returns a
`core.RegistrySnapshotRead`: the `Snapshot`, the `RegistryIdentity` of the file
it was read from, and `Reused`. With a nil `previous`, or one whose identity is
nil or differs from the file's current stat, it stats the file, reads it once
exactly as `ReadRegistrySnapshot` does, and stats it again; the identity is set
only when both stats succeed and agree. When `previous.RegistryIdentity` equals
the current stat, the file is neither read nor decoded: `previous.Snapshot` is
returned as is, sharing its memory, with `Reused` set.

The SDK keeps no cache; the caller holds `previous` and decides how long to
keep it. Treat a held snapshot as read-only, and call `RegistrySnapshot.Clone()`
for an independent copy: Clone allocates every nested slice, map and pointer
anew and keeps nil and empty values, row order and values exactly. A snapshot
the caller changed is not re-validated against the file.

```go
var held *core.RegistrySnapshotRead
read, err := client.ReadRegistrySnapshotCached(ctx, held)
if err != nil {
    return err
}
held = &read // read.Reused reports that nothing was decoded
```

A first-use missing file reads empty with a nil identity, so it is read again
on every call. Registry failures are the `CodeRegistryUnavailable` refusal and
detail of `ReadRegistrySnapshot`, and `errors.Is` and `errors.As` reach the
loader's cause (for example a schema that is too new). Cancellation is checked
on entry and before returning success.

## One coherent resource graph and its Registry file identity

`Client.ObserveResourceGraph(ctx, projmux.ResourceGraphRequest{...})` returns
one `core.ResourceGraph` built from a single observation: it stats the Registry
file, reads the Registry once through the CLI's degraded read-only loader,
stats the file again, then observes the selected tmux server once and the
process hosts that Registry declares once, and resolves them with the graph
rules the CLI uses. `Graph` is a `core.ResourceGraphView` whose JSON is the
CLI's internal graph JSON byte for byte: Projects, ControlSessions, Windows,
Panes and Agents with their class, status and owner chain, every observed tmux
object with its attribution, conflicts, and the scopes that could not be read.
Kind-by-kind reads would join different Registry reads; this call never does.

`ResourceGraphRequest` routes exactly like `RuntimeRequest`: `SocketName`
corresponds to `--socket`, `SocketPath` must be absolute, both together are a
`CodeRuntimeRequestInvalid` refusal, and empty fields use an explicit
`Options.SocketPath`, otherwise no server. TMUX and the app/default socket are
never consulted. Without a server, or when the server cannot be read, the rows
tmux would judge have status `unknown` and `Graph.Unavailable` names the tmux
scope. A process host that cannot be read leaves its process Pane `unknown`
with no `Graph.Unavailable` entry. Neither is an error.

`RegistryIdentity` is the `core.RegistryFileIdentity` of the file the rows were
read from. It is set only when both stats succeed and agree; a replacement in
between, or a file that cannot be stat'ed, leaves it nil and the graph is still
returned.

```go
observed, err := client.ObserveResourceGraph(ctx, projmux.ResourceGraphRequest{SocketName: "projmux"})
if err != nil {
    return err
}
for _, pane := range observed.Graph.Panes {
    fmt.Println(pane.Pane.Metadata.UID, pane.Class, pane.Status)
}
```

A Pane node judged as a process child carries `Process`, a
`core.GraphProcessKey` with the host, Pane and generation of that child, and
its Agent node carries a copy. Tmux Panes carry nil. A key whose host could not
be resolved still names the Pane and generation; `Valid()` reports whether all
three are set. `Process` is excluded from JSON, so the graph JSON is unchanged.
The key is observation evidence only and grants no process admission, binding
or control.

### A graph from a held snapshot and process evidence

`Client.ObserveResourceGraphFromSnapshot(ctx, snapshot, projmux.ResourceGraphOverlayRequest{...})`
returns the graph `ObserveResourceGraph` would return for that Registry, from a
`core.RegistrySnapshot` and a `core.GraphProcessInventory` the caller already
holds. The Registry is not read or stat'ed and no process host is observed,
even when `Processes` is empty; only the selected tmux server is observed,
once. `SocketName` and `SocketPath` route exactly as in `ResourceGraphRequest`.

`GraphProcessInventory` keeps `Declared` process keys apart from `Observed`
`GraphProcessObservation` values, each a key and a `Status` of `live`,
`offline` or `unknown` (any other value counts as `unknown`; a failed host read
is `unknown`, never `offline`). A Pane stored with the process runtime is
always treated as declared. Without a matching declared key and observation
for its current generation its status is `unknown`, and Window and Project
status aggregate from it as they do in `ObserveResourceGraph`.

```go
graph, err := client.ObserveResourceGraphFromSnapshot(ctx, read.Snapshot, projmux.ResourceGraphOverlayRequest{
    SocketName:       "projmux",
    Processes:        processes, // core.GraphProcessInventory the caller holds
    RegistryIdentity: read.RegistryIdentity,
})
```

The result's `RegistryIdentity` is a copy of the request's: the caller's own
record of the file the snapshot came from, not a new stat and not proof that
the snapshot matches the file. Neither input is changed, and the result owns
its nested values. Cancellation is checked between the steps.

None of these calls writes tmux, the Registry, provider hosts, or the caller's
stderr. Process hosts are only observed by `ObserveResourceGraph`, within the
CLI's existing read budgets; no process admission, binding or control
authority is returned.
`ReadRegistrySnapshot`, `ListResources`, `GetResource`, and `ObserveRuntime`
keep their existing behavior.

### Declaring, admitting and copying process evidence

A caller that holds a `core.GraphProcessInventory` can ask the same questions
the CLI asks of a process Pane without a Client:

```go
declared := projmux.GraphProcessDeclares(processes, pane)
key, err := projmux.AdmitGraphProcess(processes, pane, core.GraphProcessStop)
held := processes.Clone() // shares no memory with processes
```

`GraphProcessDeclares(processes, pane)` reports whether `processes` declares
the child of `pane` for the Pane's activation generation. A Pane stored with
the process runtime is always declared.

`AdmitGraphProcess(processes, pane, action)` takes one of the eleven
`core.GraphProcessAction` values (`GraphProcessAttach`, `GraphProcessFocus`,
`GraphProcessKeys`, `GraphProcessCapture`, `GraphProcessPopup`,
`GraphProcessRelaunch`, `GraphProcessCreatePane`, `GraphProcessSplit`,
`GraphProcessTurn`, `GraphProcessInterrupt`, `GraphProcessStop`). It returns
the declared `core.GraphProcessKey` only for turn, interrupt and stop when the
child is exactly live; every other input is an error before anything runs. The
error text equals the internal admission error text for the same input
(`process-<action>-unsupported`, `process-host-unavailable`,
`process-capability-unsupported`, or `process target is not declared for this
Pane generation`). Only that text is promised, not an error type, and the
returned key is not a binding or control authority by itself.
`GraphProcessInventory.Clone()` copies both slices; a nil slice stays nil.

### Prepared Registry snapshots and graphs from observed values

A caller that resolves graphs repeatedly can decode the Registry once and keep
the Registry read apart from the runtime observation:

```go
prepared, reuse, err := client.PrepareRegistrySnapshot(ctx, held) // held may be nil
if err != nil {
    return err // held is unchanged and still usable
}
held = prepared // reuse.Reused: nothing was read or decoded

inventory, err := client.ObserveGraphInventory(ctx, projmux.GraphObservationRequest{SocketName: "projmux"})
if err != nil {
    return err
}
graph, err := client.ResolveResourceGraphFromPrepared(ctx, prepared, projmux.PreparedGraphOverlay{
    Runtime:   inventory,
    Processes: processes, // core.GraphProcessInventory the caller holds
})
if err != nil {
    return err
}
contexts := projmux.NewResourceContextProjector(graph)
fmt.Println(contexts.For(core.KindWindow, windowUID).Value)
```

`Client.PrepareRegistrySnapshot(ctx, previous)` returns an immutable
`*PreparedRegistrySnapshot` and a `SnapshotReuse` with the file `Identity` and
`Reused`. When `previous` was prepared from this Client's state root and its
identity equals the file's current stat, `previous` itself is returned and the
Registry is neither read nor decoded. Otherwise the Registry is read once
between two stats, exactly as `ReadRegistrySnapshotCached` reads it: a nil or
foreign `previous`, a nil identity, a stat failure, a first-use missing file or
a rewrite between the stats never reuses. The state root is compared as a
value, so a symlinked state directory is a different root. A failure returns
no handle, keeps `ReadRegistrySnapshotCached`'s refusal and cause, and leaves
`previous` unchanged and usable. The SDK keeps no cache or watcher.

`PreparedRegistrySnapshot.Snapshot()` returns an independent clone of the rows,
equal to `ReadRegistrySnapshot` for the same file state; a caller may call it
once per handle and share it read-only. `IsVirtualWindow(windowUID)` applies
the Registry's exact eligible-anchor rule: the Window is virtual when that
anchor Pane is process-hosted, whatever the Agent phase or host liveness.

`PrepareRegistrySnapshot` reads the Registry as a degraded read-only load: a
Registry that fails structural validation still prepares, and the handle holds
its rows. It has no separate loader for that case. Whether the rows are valid is
a verdict the caller asks for on the handle:

```go
if err := handle.Validate(); err != nil { // *Refusal, CodePreparedRegistryInvalid
	// errors.Is / errors.As reach the Registry's own validation error.
}
pane, ok := handle.PaneInWindow(windowUID, paneUID)       // core.Pane copy
anchor, ok := handle.WindowAnchor(windowUID)              // core.Pane copy
activation, provider, ok := handle.CurrentProcessActivation(binding) // binding is a core.ProcessBinding
```

`Validate()` is the Registry's own structural check. Failure is a
`Refusal` with `CodePreparedRegistryInvalid` whose cause is that validation
error, reachable through `errors.Is` and `errors.As`; a nil, zero or
unprepared handle is a `CodePreparedSnapshotInvalid` refusal. `PaneInWindow`
reports a Pane that belongs to the Window through the exact owner chain; it does
not require an Agent Pane to be its Agent's current Pane. `WindowAnchor` is
stricter: the Window's required anchor under the same rule `IsVirtualWindow`
uses. `CurrentProcessActivation` returns the current process activation of the
binding and its Agent's provider; it checks ownership and generation, never
host liveness or control authority, and a retired binding is not current. Each
lookup returns the zero value and false for an unknown, mismatched or
ineligible request, for a handle that was not prepared, and, for the Pane
lookups, when the copy cannot be made. The returned values are copies the
caller owns, so changing one changes neither the handle nor the next call. The
methods take no Client, so a handle from another state root is not detected
here; use it with the Client that prepared it. They read no file and are safe
for concurrent use.

### Registry file identity and degraded reads

`Client.ReadRegistryFileIdentity(ctx)` returns the `core.RegistryFileIdentity`
of the Registry file from a stat alone: it opens, reads, locks and repairs
nothing, so a caller can poll it to notice a rewrite and then read with
`PrepareRegistrySnapshot` or `ReadRegistrySnapshotCached`. Compare whole values.
A missing or unstatable file is an error (it wraps the stat failure, so
`errors.Is(err, os.ErrNotExist)` works), never a zero identity.

`Client.ReadDegradedRegistrySnapshot(ctx)` reads the Registry once, read-only,
and returns a `core.DegradedRegistrySnapshot`: `Snapshot` holds the same rows
`ReadRegistrySnapshot` returns, `Degraded` reports that they fail the
Registry's structural validation, and `Reason` is that validation error's text.
A Registry that fails validation is not refused, which is what separates this
read from a refusal-first reader. Malformed, unsupported or lost bytes are still
refused as `ReadRegistrySnapshot` refuses them, and a first-use missing file
reads empty and valid. It locks, writes and repairs nothing.

`Client.GetResourceViewFromPrepared(ctx, handle, kind, uid, contexts)` and
`Client.ListResourceViewsFromPrepared(ctx, handle, kind, uids, contexts)` read
resources with their context from the handle: a `core.ProjectView`,
`core.WindowView`, `core.PaneView` or `core.AgentView`, and the
`core.ResourceList` envelope of them. For the same Registry and the same
context observation a view encodes to the bytes of its item in
`get <kind> -o json`, and the embedded resource is the one `GetResource`
returns (the bytes `get pane -o json` prints). `uid` is an exact uid; no name,
scope or label selector is resolved. `contexts` is a `ContextProjector`,
normally `NewResourceContextProjector` of a graph resolved from the same handle;
an unknown resource, or the zero projector, gives the zero context.

```go
view, err := client.GetResourceViewFromPrepared(ctx, handle, core.KindAgent, agentUID, contexts)
list, err := client.ListResourceViewsFromPrepared(ctx, handle, core.KindAgent, agentUIDs, contexts)
```

A list keeps the order of `uids`, so the bytes of a CLI list need that list's
order. A uid with no row of the kind is left out of a list without an error and
a repeated uid repeats its item; no match gives empty, non-nil `Items`. The
single read refuses an unknown uid with `CodeResourceNotFound`. An unsupported
kind is `CodeSelectorInvalid`, and a nil or zero handle, or one prepared from a
different state root, is `CodePreparedSnapshotInvalid`. Neither call reads the
Registry file again or observes a runtime, so a Registry rewritten or removed
after the handle was prepared changes nothing. As in the CLI, an Agent's
interaction is aged against the current time. The caller owns the result
(`TestPreparedResourceViewsSDKCLIParity`,
`TestPreparedResourceViewsReadOnlyTheHandle`,
`TestPreparedResourceViewsOrderAndUnknownUIDs` and
`TestPreparedResourceViewsRefusals`).

`Client.GetAgentFromPrepared(ctx, handle, uid)` and
`Client.ListAgentsFromPrepared(ctx, handle, uids)` return Agents from the handle
as `core.Agent` values, moved straight from the snapshot rows: no internal copy
and no JSON round trip, which is what a reader of many Agents pays for in
`GetResourceViewFromPrepared`. The result is the Agent that view embeds (the
three read rules apply: an empty workspace takes the owning Project's root, the
interaction is aged against the current time, and an empty activation state
reads as not requested), and it encodes to the same bytes. A block that is zero
after those rules, such as an unknown interaction or a not-requested activation
with nothing else, is the zero value, as in that view. `uid` is an exact uid. A
list keeps the order of `uids`, leaves out a uid with no Agent without an error,
repeats a repeated uid, and gives an empty, non-nil slice when nothing matches.
The single read refuses an unknown uid with `CodeResourceNotFound`, and a nil or
zero handle, or one prepared from a different state root, with
`CodePreparedSnapshotInvalid`. The Registry file is not read again, and the
caller owns the result: it shares no map, slice or pointer with the handle or
another result
(`TestPreparedAgentProjectionEqualsExistingResourceProjection`,
`TestPreparedAgentProjectionAllocatesLessThanExistingResourceProjection`,
`TestPreparedAgentProjectionSharesNothing`,
`TestPreparedAgentProjectionFieldList`, `TestGetAgentFromPreparedEqualsResourceView`
and `TestGetAgentFromPreparedRefusals`).

`projmux.MatchesProcessWait(binding, receipt)` reports whether `receipt`, a
`*core.TerminationEvidence` such as a Pane's `status.lastTermination`, is the
supervisor Wait of exactly the generation `binding` names: supervisor source
with an observation time, the same Pane, Agent, generation and operation, and a
coherent exit status and classification. It is the rule the CLI applies to
decide that a generation has ended, from the same definition. A nil receipt is
false. It reads nothing, grants no authority and does not check that the
binding is current (`TestMatchesProcessWaitEqualsInternal`).

`projmux.SameConversation(a, b)` reports whether two `*core.AgentSessionRef`
values, such as an Agent's `status.sessionRef` read at two times, point at the
same conversation, by the rule the CLI applies from the same definition.
`observedAt` does not take part, and neither do a Codex ref's
`hasStartedTurn`, `lifecycle` and `handoverResume`. Two nil refs are the same;
one nil ref is not. It reads nothing and grants no authority
(`TestSameConversationEqualsInternal`).

`projmux.ParseLabelCondition(raw)` parses one `key=value` label condition the way
the CLI parses one `--selector`: key and value lose surrounding space, the value
may be empty (it matches a label set to the empty string) and the key may not.
It returns a `core.LabelCondition` with `Key`, `Value` and `String()`
(`key=value`). A bad input is a `*Refusal` with `CodeSelectorInvalid` whose
`Error()` text is the CLI's own message, `--selector` wording included, and whose
cause is reachable through `errors.As`. Pinned equal to the CLI parser by
`TestParseLabelConditionEqualsInternal`.

`handle.AgentsMatchingLabels(projectUID, conditions)` returns the uids of the
Agents of one Project whose labels satisfy every condition, in the order
`get agents --project uid:<projectUID> --selector ...` lists them. `projectUID`
is an exact uid, never a name. No condition returns every Agent of the Project;
no match returns an empty slice. A missing Project is `CodeResourceNotFound`,
an empty `projectUID` is `CodeSelectorInvalid`, and a handle that was not
prepared is `CodePreparedSnapshotInvalid`. It reads only the held rows, never
the Registry file or tmux, takes no Client and the caller owns the returned
slice (`TestAgentsMatchingLabelsEqualsInternal`,
`TestAgentsMatchingLabelsMatchesListedAgents`, `TestAgentsMatchingLabelsRefusals`
and `TestAgentsMatchingLabelsResultIsCopied`).

`handle.DeleteCascade(kind, uid)` returns what one delete of the resource
removes besides the resource itself, as `[]core.DeleteResource`: the same items and
order `mutations.CascadeOf` collects for that one target. A delete plan for
several Panes at once may append a virtual Window the targets empty together;
this method does not include it. A Project lists each Window followed by that
Window's cascade, a Window lists each Agent followed by its Panes and then its
own Panes, an Agent lists its Panes and a Pane is a leaf. Deleting the last
Pane or Agent of a virtual Window also lists the parent Window and then the
Agents that stay in it. An item has no Pane runtime; read it from `Snapshot()`
of the same handle. The cascade is collected from the rows' owner references, and
whether `(kind, uid)` is an actual resource of that kind is not checked. An
orphan row of a degraded handle (a Window whose Project is missing) or a uid of
the wrong kind (a `KindAgent` lookup with a Window uid) therefore returns the
rows that name it, as `CascadeOf` does; a caller that needs the target to exist
checks `Snapshot()` first. The result is nil exactly when `CascadeOf` collects
nothing for `(kind, uid)`, the virtual Window tail included, and for a handle
that was not prepared or a kind other than Project, Window, Agent or Pane, never
an error. It reads only the held rows and the
caller owns the slice (`TestDeleteCascadeEqualsInternal`,
`TestDeleteCascadeOrphanWindowFollowsCascadeOf` and
`TestDeleteCascadeWrongKindUIDFollowsCascadeOf`).

`handle.RelaunchCurrentHost(agentUID)` returns the host a plain relaunch of
that Agent launches on: `"process"` when exactly one Pane the Agent owns is a
process Pane, else `"tmux"`, the value the CLI relaunch decides from. One case
is decided on more than the held rows: for an Agent with no Pane row whose
retirement evidence on disk restores its deleted headless Pane, the rule is
applied to an in-memory copy carrying that row. Nothing is written
(`TestDeletedProcessPaneSettingsReportTheRelaunchHost`). It returns `""` for a
handle that was not prepared and for an `agentUID` with no Agent row, where the
internal rule does not check for the Agent row, never an error
(`TestRelaunchCurrentHostEqualsInternal`,
`TestRelaunchCurrentHostEmptyForUnpreparedHandleAndMissingAgentDiffersFromInternal` and
`TestRelaunchCurrentHostEmptyForMissingAgentWithOrphanProcessPane`).

`handle.ProcessAgentPane(agentUID)` returns a copy of the one process Pane that
Agent owns, found by the internal rule the CLI uses for process Agents: `ok` is
true when the Agent owns exactly one Pane whose runtime is process, and
`ambiguous` is true, with `ok` false and the zero Pane, when it owns more than
one. Both are false, with the zero Pane, when it owns none, when the copy
fails, for an `agentUID` with no Agent row, where the internal rule does not
check for the Agent row, and for a handle that was not prepared, never an
error. It reads only the held rows and the caller owns the result
(`TestProcessAgentPaneEqualsInternal`,
`TestProcessAgentPaneNotFoundForUnpreparedHandleAndMissingAgent`,
`TestProcessAgentPaneNotFoundForMissingAgentWithOrphanProcessPane` and
`TestProcessAgentPaneReturnsACopy`).

`Client.ObserveGraphInventory(ctx, projmux.GraphObservationRequest{...})`
observes the selected tmux server once and returns a
`core.GraphRuntimeInventory`: the transport, host mode, sessions, windows,
panes and unavailable scopes. It reads no Registry and observes no process
host. Routing is that of `RuntimeRequest`, including the
`CodeRuntimeRequestInvalid` refusals; an unreadable server is reported in
`Unavailable`, not as an error.

`Client.ResolveResourceGraphFromPrepared(ctx, prepared, overlay)` is a pure
computation: it reads and stats no file, observes no tmux server or process
host and reads no clock. The same handle and equal `Runtime` and `Processes`
values give an equal graph (order, empty slices, conflicts and process keys
included), so a caller can keep its last graph while the handle and the
observed values are unchanged and resolve only when they change. File identity
never stands in for runtime evidence. The graph rules, the `unknown` process
Panes and the graph JSON are those of `ObserveResourceGraphFromSnapshot`, and
the result's `RegistryIdentity` is a copy of the handle's. A nil or zero handle,
or one prepared by a Client of another state root, is a
`CodePreparedSnapshotInvalid` (`prepared-snapshot-invalid`) refusal. A handle
grants no authority and cannot be serialized.

`NewResourceContextProjector(graph)` indexes one graph and its `For(kind, uid)`
returns a `core.ResourceContext`: `Value`, `Source` and `Observed`, by the
CLI's precedence, which differs by kind:

- Window: its live name, then the topic of the Agent that owns its anchor Pane,
  that Agent's provider, the anchor Pane's command, and the Window fallback name.
- Agent: its topic, then its provider.
- Pane: the topic of the Agent that owns it, then its live title, then its
  command. It never uses the provider, so a Pane whose Agent has a topic reports
  that topic with `Observed` false even while it has a live title.
- Project: the base name of its root. ControlSession: its session name.

A live Window name or Pane title counts only from a managed runtime ref. An unknown
UID or kind is the zero value; it never falls back to the resource name. The
projector copies what it reads, so later changes to the graph do not reach it.
Contexts are presentation only; they are not admission evidence, and mutations
re-validate their own targets.

## Agent settings without relaunch admission

`Client.ReadAgentSettings(ctx, core.ReadAgentSettingsRequest{AgentUIDs: ...})`
returns, for each selected Agent, the settings its plain `agent relaunch` would
resolve, without admitting that relaunch. An Agent whose headless Pane row was
deleted reports the `process` host its relaunch restores, or
`process-resume-not-resumable` when the deletion is recorded without evidence;
the read writes nothing. An empty `AgentUIDs` selects every
Agent in the Registry; otherwise it holds bare Agent UIDs, read once each, and
a UID the Registry does not hold yields an entry with `Unavailable`
`resource-not-found`. An empty or `uid:`-prefixed UID is a `CodeSelectorInvalid`
refusal. `Agents` are in UID order.

Each `core.AgentSettingsResolution` carries `Provider`, the `Host` the relaunch
launches on (`tmux`, or `process` for an Agent with exactly one process Pane),
and `Current`, `New` and `Reasons`: the same values `agent relaunch --dry-run
-o json` reports as `currentSettings`, `newSettings` and `relaunchReasons`. The
SDK builds the request with the code the CLI relaunch uses for that host,
including the agent guidance and the Project's label link rules, and resolves it with
the same resolution. `core.AgentLaunchSettings` JSON is the CLI's
`currentSettings` JSON byte for byte, so `json.Marshal(resolution.Current)` can
stand in for it. Only Claude, Codex and process Antigravity or Grok Agents are layered; others have
`Layered` false and no settings. When the settings cannot be resolved now and
the relaunch would be refused for it, `Unavailable` holds that refusal token
(`relaunch-no-conversation`, or the profile's own token) and the settings are
zero.

One call reads the Registry once, through the degraded read-only loader, and
never locks, repairs or writes it. It contacts no tmux server, process host or
provider, writes no instructions snapshot, and checks no phase, interaction,
conversation or Codex preflight: a Pending, busy or Running Agent is resolved
like any other, and a resolution does not say the relaunch would be admitted.
The agent guidance is planned at most once per provider and host and the label
link rules at most once per provider and Project; that planning writes what
every launch plan writes, their content-addressed snapshots and the guidance's
one-time first-use migration. The settings application of a relaunch and the
internal resolution fields are not returned.

```go
read, err := client.ReadAgentSettings(ctx, core.ReadAgentSettingsRequest{})
if err != nil {
    return err
}
for _, agent := range read.Agents {
    if !agent.Layered || agent.Unavailable != "" {
        continue
    }
    current, _ := json.Marshal(agent.Current) // the CLI's currentSettings JSON
    fmt.Println(agent.AgentUID, string(current), agent.Reasons)
}
```

### Display settings from a held snapshot

`Client.ReadAgentDisplaySettingsFromSnapshot(ctx, snapshot, request)` resolves
the same settings for the Agent rows of a `core.RegistrySnapshot` the caller
holds, without reading the Registry. `ReadAgentSettings` and its results,
including their JSON, are unchanged.

- An empty `AgentUIDs` selects every row; otherwise only rows with those bare
  UIDs, with request duplicates ignored and the same `CodeSelectorInvalid`
  refusal. Results follow snapshot row order and keep duplicate UID rows, each
  resolved from its own annotations. Requested UIDs without a row follow in UID
  order with `Unavailable` `resource-not-found`.
- A row's inputs are its UID, owner Window, provider (its declared one, else
  its conversation's), annotations and `PaneRef`; the host is `process` when
  that Pane is a process Pane, else `tmux`; its Project is the Project owning
  that Window, read by UID, name and labels. Nothing else in the snapshot is
  read: other rows, other Window fields, `UpdatedAt` and the remaining
  resources cannot change a result. Unselected rows and unknown UIDs plan and
  resolve nothing.
- The request is built with the code `ReadAgentSettings` uses. A Window or
  Project missing from the snapshot omits only the Project's prompt parts, and
  instructions that cannot be read now keep the settings; neither makes the row
  `Unavailable`. `Unavailable` is set only when the recorded profile cannot be
  resolved, with the same tokens, and for unknown UIDs.
- `Cacheable` (`json:"cacheable,omitempty"`) is true when the row was planned
  and resolved without an observed failure, and false when a prompt part could
  not be read, snapshotted or migrated, the instructions could not be read, or
  `Unavailable` is set. An off part, or one omitted for a missing Project, is
  not a failure. It describes this call only; do not cache a false result.
  `ReadAgentSettings` leaves it false.
- A result also depends on the agent guidance, its policy, fragments and
  migration receipt, the Project's guidance and link rules, the profiles
  and personas the annotations name, the built-in guidance of this build and
  the captured state directory. Planning writes what every launch plan writes,
  content-addressed snapshots and the guidance's one-time first-use migration,
  and shares the agent guidance per provider and host and the label link rules
  per provider and Project among the selected rows only.

```go
read, err := client.ReadAgentDisplaySettingsFromSnapshot(ctx, held.Snapshot, core.ReadAgentSettingsRequest{AgentUIDs: uids})
if err != nil {
    return err
}
for _, agent := range read.Agents {
    if agent.Cacheable {
        cache[agent.AgentUID] = agent
    }
}
```

### Complete recorded session history

`Client.ListRecordedSessions(ctx)` returns `core.RecordedSessionsList` with
`Sessions []core.AgentSession` and `CorruptLines int`. It reads the complete
history in the captured StateDir, including deleted Agents and missing Projects,
without reading the Registry or adding current sessions. Missing or corrupt
Registry state does not prevent this read. Agents follow their first appearance
in the file; each Agent's rows use CORE duplicate merging and stable time order.
Skipped nonempty lines are counted across the whole file. No provider filter,
pagination or arbitrary row limit is applied.

Missing history returns `sessions: []`. Path resolution and history read errors
are returned. A context canceled before admission reads nothing. Returned slices
and optional time pointers are caller-owned. This method writes no state, opens
no transcripts and contacts neither tmux nor the network; it does not aggregate
usage or change the existing Agent and Project session APIs.

### Agent persona attach and detach

`AttachAgentPersona(ctx, core.AttachAgentPersonaRequest{Ref: "uid:…", Persona: "reviewer"})`
and `DetachAgentPersona(ctx, core.DetachAgentPersonaRequest{Ref: "uid:…"})` share
`agent persona attach|detach` policy and execution. They support Claude tmux
Agents and keep the Agent identity and existing conversation. Both record the
instructions source as `attach` and turn the system prompt snapshot off.
`RelaunchAgent` continues to record the `relaunch` source.

Supply an exact UID or a name with explicit Project/Window scope. The SDK has no
ambient caller Pane; the CLI additionally refuses its own Pane. `SocketPath` is
an absolute tmux socket path and means that exact server, which must be live; a
path with no server is refused: an Offline Agent's resume fails with
`create-route-refused` (the CLI ignores `--socket-path` for an Offline Agent, so
this differs on purpose). An empty value falls back to `Options.SocketPath`, and
when that is empty too to the logical app socket `projmux`, as CLI
`--socket projmux`. An Offline or Failed Agent that is really resumed starts the
app server when none runs; a dry run never starts one. A Running Agent's Pane is
closed on the live app server and resumed there, and a Running Agent whose
server is gone is refused with the CLI's own sentence.
`DryRun` writes no snapshots or Registry/runtime state. `Confirm` permits
interrupting a busy or unknown interaction. Running Agents already using the
same persona digest and resolved settings return `unchanged`.

Always inspect `AgentPersonaResult` even when an error is returned. It preserves
the CLI plan projection and supplies `Notices` and `Recovery` for failed stops
and resumes. A failed stop restores the previous persona unless the old Pane is
known closed. Resume errors keep the new annotations, known new Pane and original cause.
A CLI resume picks the server it runs in, so when a change on a socket path,
whether `SocketPath` or `Options.SocketPath` chose it, needs a retry, `Recovery`
is empty and `Notices` names the socket and the SDK retry. Without one,
Recovery reruns the persona command after a stop whose outcome is unknown.
Recovery suggests resume only for confirmed Offline with no known new Pane;
Running, unobserved or partial results require exact Agent/Pane/socket state inspection.
No operation is automatically retried. Errors support
`errors.As(err, &refusal)` with persona reason codes, existing selector/Registry
codes, and `process-relaunch-unsupported`. `CodePersonaProviderUnsupported` and
`CodePersonaUnavailable` carry the same values as the CLI's persona reasons. Cancellation before admission retains
`errors.Is`; after admission, stop and recovery complete independently of it.
Session authorization and consumer mutation locks remain with the caller.


### Save and apply statusbar resources

`client.SetStatusbarResources(value)` is an opt-in synchronous method with no
context argument. It accepts only trimmed exact `on` or `off`. Invalid input
returns `CodeConfigValueInvalid` before effects; unsupported builds return
`CodeStatusbarResourcesUnsupported` before resolving paths or saving.

```go
result, err := client.SetStatusbarResources("on")
if err != nil {
    // Saved can be true even when preparing or applying failed.
    fmt.Println(result.Saved, result.Prepared.Status, result.Live.Status)
}
```

`core.StatusbarResourcesApplyResult` contains `Mode`, `Saved`, `Prepared` and
`Live`. Each stage has string `Status` (`ok`, `skipped`, `failed`) and `Detail`.
A save failure returns `CodeStatusbarResourcesSaveFailed`. After a successful
save, preparation failure returns `CodeStatusbarResourcesPrepareFailed` with
Saved true and Live skipped; application failure returns
`CodeStatusbarResourcesApplyFailed` with Saved true, Prepared ok and Live failed.
The returned `*projmux.Refusal` keeps the original message and wraps the cause
for `errors.Is`, `errors.As` and `errors.Unwrap`, including the original
loader/route errors' existing wrapping limits.

The method uses captured ConfigDir/StateDir/HomeDir/DefaultShell and the explicit
absolute same-build `Options.ProjmuxExecutable`. A ConfigDir is the actual
settings directory, including an arbitrary basename. No XDG parent or executable
path is inferred. Missing or invalid helper input fails preparation **after**
saving. The setter never executes the helper itself; the complete generated
config embeds it. When tmux sources that config, it starts `<helper> window
record` once in the background with `run-shell -b`, and the same config's
`after-select-window` and `client-session-changed` hooks start it again later.
The setter neither waits for that command nor reports its result. Exact
generated bytes skip a rewrite on repeated calls.

An explicit SocketPath selects only that exact app-owned physical socket. With
no SocketPath, the method explicitly selects the logical app socket `projmux`.
It ignores ambient TMUX, TMUX_PANE and private anchors, refuses foreign or
standalone servers, and shares the existing server-generation guards and
sequence retirement before `source-file`. There is no socket fallback.

Once admitted, the operation finishes synchronously without cancellation.
Failure preserves completed file and tmux effects; there is no rollback or
multi-call transaction, and concurrent saves are not serialized. Existing
GetConfig/SetConfig keep their central-storage behavior and do not acquire
this apply contract.

### Read central statusbar defaults

`client.GetCentralStatusbarDefaults()` is an opt-in synchronous read with no
context argument, no error and no refusal. It returns the twelve central
visibility leaves of `core.ConfigStatusbarVisibility` as
`[]core.ConfigVisibilityState`, sorted by `Key`, in a new slice on every call.

```go
for _, leaf := range client.GetCentralStatusbarDefaults() {
    fmt.Println(leaf.Key, leaf.Effective, leaf.Source)
}
```

A valid stored value reads as Source `central` with `Saved` set. Without one
the leaf reads as Source `default` with its built-in value: `on`, except a
usage window takes its capability default, so Codex 5h is `off`. Unlike
`GetConfig(core.ConfigStatusbarVisibility)`, which returns an empty value and
the error, a ConfigDir that cannot be resolved and a central file that cannot
be read or parsed also read as those defaults. This is the fallback the
receiver-less app readers have always used; the
error is not reported and no other value is normalized.

The method reads only `statusbar-defaults.json` in the captured ConfigDir. It
reads no TUI leaf or `web.toml`, writes nothing, samples nothing, does not
touch the Registry, tmux or providers, and observes no cancellation.
GetConfig and SetConfig are unchanged.

## Claude hook integration preview and apply

`Client.PreviewClaudeHooks(ctx, core.ClaudeHooksRequest{Remove: ...})` returns
the plan `projmux agent integrate claude` (with `--remove` when `Remove`) makes
for Claude Code's `.claude/settings.json` under the Client's `HomeDir`, and
writes nothing. The plan is the command's own: the same code reads the file,
finds the projmux-managed entries and builds `Next`, and the installed events
come from the embedded Claude hook catalog merged with the
`ai-hooks.d/claude.json` override in the Client's ConfigDir. `Path`, `Exists`,
`Current`, `Next`, `Changed`, `Conflict` and `Action` are the command's plan
and outcome text; `Base` is the lowercase hex SHA-256 of `Current`, or empty
when the file does not exist. A conflict the command would refuse is the
plan's `Conflict`, not an error. A file that cannot be read or parsed is a
`CodeClaudeSettingsUnreadable` (`claude-settings-unreadable`) refusal.

`Client.ApplyClaudeHooks(ctx, core.ApplyClaudeHooksRequest{Remove, Base})`
plans again and carries the plan out as the command does. It is refused with
`CodeClaudeSettingsChanged` (`claude-settings-changed`) when `Base` is not the
`Base` of the file it now reads (`Refusal.Reason == "since-plan"`), with `CodeClaudeHooksConflict`
(`claude-hooks-conflict`) when the plan has a `Conflict`, and with
`CodeClaudeSettingsUnreadable` as the preview is. A plan with nothing to change
writes nothing and returns `Changed` false. Otherwise the file is replaced with
the command's writer: atomically, keeping an existing file's mode and a
symbolic link's target, and refused with `CodeClaudeSettingsChanged` if the
file stopped holding the bytes it read before the replace
(`Refusal.Reason == "while-writing"`). Both refusals preserve the external edit;
classify them using `Code` and `Reason`, not the message or unwrapped cause.
The existing Code, Field, error text and wrapped-cause behavior are unchanged.
That check is a
re-read, not a lock; applies are serialized only within one process. The
command's dry-run diff lines and any localized text are not returned.

```go
plan, err := client.PreviewClaudeHooks(ctx, core.ClaudeHooksRequest{})
if err != nil {
    return err
}
if plan.Conflict != "" || !plan.Changed {
    fmt.Println(plan.Action, plan.Conflict)
    return nil
}
result, err := client.ApplyClaudeHooks(ctx, core.ApplyClaudeHooksRequest{Base: plan.Base})
var refusal *projmux.Refusal
if errors.As(err, &refusal) && refusal.Code == projmux.CodeClaudeSettingsChanged {
    switch refusal.Reason {
    case "since-plan":
        // The preview is stale: preview again before applying.
    case "while-writing":
        // The file changed during apply: inspect the external edit and re-preview.
    }
}
```

### Claude hook status per event

`Client.ReadClaudeHookStatus(ctx, event)` reports whether the settings file
under the Client's `HomeDir` holds the entry `projmux agent integrate claude`
writes for `core.ClaudeHookQuestion` (`PreToolUse`, matcher `AskUserQuestion`)
or `core.ClaudeHookPermission` (`PermissionRequest`), as `installed`, `missing`
or `unknown`, with the settings `Path`. `installed` means the managed marker is
present; neither the command body nor that the hook works is verified. It
parses the file and recognizes the managed command as the command does, and
judges that event only: another event's malformed entries or a broken hook catalog override, which refuse the
preview, do not affect it. A blank or `null` file is `missing`. `unknown`
carries one `Reason` and is not an error: `home-unavailable`,
`settings-missing`, `settings-unreadable`, `settings-invalid` (not one JSON
object, including a byte order mark or a comment), `hooks-invalid` or
`event-not-array`. Any other event is a `CodeClaudeHookEventInvalid`
(`claude-hook-event-invalid`) refusal. Nothing is written.

## Reading the cause of a refusal

A `*Refusal` can hold the error that caused it, and `Refusal.Unwrap` returns it.
The functions below look for one typed value anywhere in that chain, as
`errors.Is` and `errors.As` do. They add no refusal and change no existing
`Code`, text or JSON; each gives the answer the same check on the internal
cause gives for the same error. `IsResourceNotFound` also accepts the `Code`
`resource-not-found` alone, so it recognizes every refusal that names a missing
resource, with or without a cause.

| Function | Returns `true` when the chain holds |
| --- | --- |
| `IsResourceNotFound(err)` | A `CodeResourceNotFound` refusal, or the not-found cause of a resource uid. |
| `IsResourceNameConflict(err)` | The cause of an explicit name that another resource of the kind already uses. |
| `IsResourceNameInvalid(err)` | The cause of a name that cannot be a stable query key. |
| `PersonaReason(err)` | A persona store refusal, or else a restart-specific persona refusal. It returns that refusal's token and `true`, or `"", false`. |
| `AgentPersonaRestartReason(err)` | A typed Agent persona restart refusal. It returns the first restart reason in `errors.As` order and `true` even if that reason is empty. Store refusals and codes alone do not match. Compare the reason with `string(CodePersonaSelfTarget)` for the self-target case. |
| `ProfileReason(err)` | A profile refusal. It returns that refusal's token and `true`, or `"", false`. |
| `ProcessDeleteRefusalOf(err)` | The typed refusal of a process Agent delete. It returns its token and runtime (empty when the refusal names none) and `true`, or `"", "", false`. |

Apart from the not-found `Code`, each function reports only a typed value that is
in the chain. A path that
returns the refusal as a `*Refusal` with a `Code` and no cause has no typed value
for these functions to find: read `Code` there. Whether a path that does keep its
cause has such a value depends on what failed, not on the path. Examples:

- A failed profile restore has the outer `Code` `profile-restore-failed`. Its
  chain holds the error of the failed write and the error of the failed restore.
  `ProfileReason` is `true` only when one of them is a profile refusal (for
  example `profile-instructions-not-found`). When both are I/O errors it
  returns `"", false`, and both I/O errors stay in the chain.
- A resume of an Agent whose recorded profile is gone has the `Code`
  `profile-resume-unavailable`. Its chain holds no profile refusal, so
  `ProfileReason` returns `"", false`.

Refusals can sit side by side in one joined error, so `PersonaReason` and
`ProfileReason` can both return `true` for the same error. `PersonaReason`
reports a persona store refusal before a restart-specific refusal, whichever
order they are joined in.

### Reading a cause

`IsResource*` and the other cause reads return `true` only when the error chain
holds the matching cause. The exception is `IsResourceNotFound`, which is also
`true` for every `*Refusal` with the `Code` `resource-not-found`. Any other `*Refusal` with a given `Code` may hold no cause, so
do not infer whether a cause is present from the `Code` alone. Two examples:

- A `CreateWindow` request with `Name` `.` is refused with `resource-name-invalid`
  and no cause, so `IsResourceNameInvalid` is `false`.
- A `Rename` whose transaction fails on a name that is already in use returns a
  `*Refusal` with `resource-name-conflict` that keeps the cause, so
  `IsResourceNameConflict` is `true`.
