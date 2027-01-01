# Usage tracking

`projmux agent usage` and `projmux internal status usage` report authoritative fixed-window
utilisation for Claude/Codex/Antigravity.
`--model all`, the tmux
HUD, and the statusbar usage popup use Settings > AI Settings > Enabled
agents as the source of truth, so disabled providers are
not refreshed or rendered on ambient/all surfaces. Explicit read-only
requests such as `projmux agent usage --model claude` or `--model codex`
still collect and render that provider even when it is disabled.

Every adapter reads the upstream's own account view. projmux does
not infer quota, cadence, reset timestamps, or account limits from screen
scraping, tokens, history, OAuth/cache files, or binary strings.

Antigravity rows appear in `agent usage`, its history and the statusbar usage
popup. The ambient HUD has no Antigravity window, so the status line and its
Settings are unchanged. projmux does not read the Antigravity statusLine.
Rows an older Antigravity adapter left in `snapshots.json` are replaced or
removed by the first collection, and leftover `usage/antigravity-*.json`
sidecars and Antigravity statusbar visibility files are neither read nor
deleted.

Claude keeps the canonical aggregate `five_hour` and `seven_day` rows and also
preserves structurally valid typed `limits[]` rows as named account quotas for
inspection surfaces. These named rows never participate in the ambient status
projection.

## Adapters

### Claude (`internal/core/usage/adapters/claude`)

OAuth-authenticated HTTPS fetch:

- `GET https://api.anthropic.com/api/oauth/usage` with the bearer token
  read from `~/.claude/.credentials.json`.
- On HTTP 401 the adapter performs a single refresh round-trip:
  `POST https://api.anthropic.com/api/oauth/token` with the stored
  refresh token, then rewrites `.credentials.json` with the rotated
  access/refresh pair before retrying the usage call.
- Tokens are never logged.

Throttle: 5 minutes (`ThrottleHinter`). The `60s` cadence used in 0.3
trips 429 in practice, so the adapter raises the manager's per-adapter
floor.

429 backoff (`BackoffStater`):

- Base `30m`, doubling per consecutive 429, cap `60m`.
- A `Retry-After` header (when ≥ 60s) raises the floor.
- During backoff `Collect` short-circuits — no network call, prior
  rows are preserved.
- A clean 200 resets the consecutive counter.
- `--force` (BackoffResetter) clears the persisted state and attempts
  the call regardless of streak.
- Canonical `five_hour` and `seven_day` blocks remain `5h` and `weekly`.
  Each valid typed `limits[]` row becomes `window=quota` with the exact opaque
  `group` copied to `bucket`. The snapshot also preserves `kind`, `severity`,
  `is_active`, and nullable `scope`, model ID, and surface metadata; percent and
  reset remain the authoritative common snapshot fields.
- A model-scoped quota renders as `quota/<group> · <model display name>` in
  text and popup inspection. Control characters and tmux format introducers are
  escaped and the display label is bounded, while the stored identity remains
  byte-for-byte unchanged. No model-family inference, aliasing, aggregation, or
  percentage-to-count derivation is performed.
- `limits[]` is capped at 64 rows and required field presence/types are checked
  explicitly. Validation is **row-level**: a row that fails a field check is
  dropped, the remaining rows still reach the snapshot, and the drop is
  reported through the warning channel (see [Collection
  failures](#collection-failures)). Only two shape failures still abort the
  whole collection so the manager retains the complete last-known-good Claude
  slice: a `limits` value that is not a JSON array, and a row count above the
  64-row cap. A valid aggregate-only response succeeds and therefore removes
  obsolete named rows.
- Null legacy top-level model hints and unknown experiment keys are ignored.
  Billing/credit blocks such as `extra_usage` and `spend` are not ingested or
  rendered.

### Codex (`internal/core/usage/adapters/codex`)

The native Codex app-server account API is primary:

- An explicit `projmux agent usage` request reuses the app-server
  ensure-ready lifecycle, then opens one initialized official stdio-proxy
  connection and calls `account/rateLimits/read` with a bounded deadline.
  Automatic HUD refreshes probe/read an already-running daemon but do not gain
  daemon-start authority.
- When `rateLimitsByLimitId` is present it is the authoritative multi-bucket
  view; the backward-compatible `rateLimits` mirror is not duplicated. Each
  bucket preserves its map key, nullable `limitId`, nullable `limitName`,
  primary/secondary slot, percentage, nullable reset, and nullable cadence.
  `300` and `10080` minutes project to `5h` and `weekly`. Missing or unknown
  positive cadences remain lossless `quota` rows instead of disappearing.
- `account/rateLimits/updated` is merged sparsely into the just-read native
  snapshot during one bounded event-settle window. Null account metadata does
  not clear a prior label or identity. The event-refreshed rows then use the
  same Manager throttle, replace, store, and last-known-good path as a read.
- Validation is row-level. A malformed bucket/window is dropped with a bounded,
  field-only warning while valid siblings remain native. Native and rollout
  rows are never combined in one invocation.

When app-server is unavailable, unsupported, disconnected, timed out, or the
account exposes no supported rate-limit bucket (including API-key-style
accounts), the adapter invokes the existing newest-rollout collector exactly
once without attempting login, logout, token refresh, or config writes:

- Walks `${HOME}/.codex/sessions/<YYYY>/<MM>/<DD>/rollout-*.jsonl`
  newest-first by mtime (NOT filename — Dropbox-synced rollouts can
  arrive out of order).
- Caps the search to 8 days back so a stale tree never blocks the
  status interval.
- Parses each line until it finds the latest `token_count` record's
  `rate_limits` payload:
  ```json
  {
    "limit_id": "codex",
    "primary": { "used_percent": 8.0, "resets_at": "..." },
    "secondary": { "used_percent": 4.5, "resets_at": "..." }
  }
  ```
- `primary` → 5h window, `secondary` → weekly window. Window classification is
  by `window_minutes` (`300` → 5h, `10080` → weekly); an unrecognised cadence is
  a window this build does not render, not a defective row, so it is skipped
  silently.
- A slot that is present but carries no `used_percent` is a defective row: it is
  dropped and reported rather than projected as a genuine `0%`.

Codex shares the manager's default `30s` throttle (no
`ThrottleHinter`) and does not implement `BackoffStater`. A successful
rollout fallback row records `source=rollout` plus the closed fallback reason.
If neither lane produces rows, Manager preserves the previous source/value and
adds a closed `stale_reason` to the last-known-good row.

The reason vocabulary is `app-server-unavailable`, `app-server-unsupported`,
`account-unsupported`, `app-server-timeout`, `app-server-protocol-error`,
`app-server-disconnected`, and `unknown`. An unclassified Codex refresh error
uses `unknown`: the failure is confirmed, but there is no evidence for a known
category. It does not mean an absent observation or a successful refresh.
A daemon-not-running health result remains `app-server-unavailable`; no daemon
or authentication-specific reason is inferred from raw error text. Reasons
never contain raw errors, paths, accounts, or credentials. Fresh native rows
omit both reason fields. The full CLI table, CLI JSON, and SDK saved usage
expose the same codes in the existing fallback/stale fields; the compact HUD
continues to show only its existing provenance/stale indication.

### Antigravity (`internal/core/usage/adapters/antigravity`)

Runs `agy usage --json`, seen in agy 1.6.7. It prints the account quota without
starting a conversation or spending tokens:

```json
{"command": {"data": {"groups": [{"buckets": [{
  "id": "gemini-weekly", "window": "weekly",
  "remaining_fraction": 0.75, "reset_time": "2030-01-08T00:00:00Z"
}]}]}}}
```

- Each `weekly` bucket becomes one `weekly` row. `bucket` is the upstream `id`,
  the percentage is `(1 - remaining_fraction) * 100`, and the reset is
  `reset_time`. An account can have more than one weekly bucket. Buckets of
  another window are skipped silently.
- A weekly bucket without an id, a fraction from 0 to 1, or a readable reset
  time is dropped and reported, and the other buckets are still read. No value
  is filled in for it.
- `agy` is looked up on `PATH` and runs in the home directory, without the
  `TMUX`, `TMUX_PANE` and `PROJMUX_*` variables, and is ended after 15 seconds.
- When `agy` is not installed, signed out, too old, too slow, or reports no
  usable weekly bucket, the saved Antigravity rows are removed: an unreadable
  limit shows as absent. This is unlike a failed Claude or Codex collection,
  which keeps the last known rows. Recorded history stays. The warning names
  the kind of failure and never carries `agy` output.

Throttle: 5 minutes (`ThrottleHinter`), because one run takes a few seconds.
There is no `BackoffStater`.

## Snapshot store

```
${PROJMUX_USAGE_STATE_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/projmux/usage}/snapshots.json
```

JSON document keyed by adapter, recording:

- per-window `Snapshot{Model, Window, Bucket, Pct, Limit, ResetsAt,
  ResetInSeconds, UpdatedAt, NamedQuota}`; `Bucket` is populated only for
  `window=quota`, and `NamedQuota` is populated only when an upstream typed
  named-quota contract supplies the metadata
- per-adapter `last_collect` timestamp (drives the throttle)
- per-adapter `rows_from`: when the collection that last set or removed the
  rows started. One that started earlier and ends later leaves them alone.
- per-adapter `Backoff{Until, Consecutive}` (drives the cooldown)

Adapters of one refresh run at the same time, so a slow one does not use up
another one's time.

A persistent `.snapshots.json.lock` next to the file serializes every
read-modify-write across the processes on one machine. The lock is never held
during an adapter call. Instead, a throttled refresh records `last_collect`
for the adapters it is about to walk before it calls them, so concurrent
refreshes collect each adapter once per throttle window. A refresh that cannot
take the lock within one second walks nothing and fails with a lock-timeout
error, which the operations journal records as `failure=state-lock-timeout`
(see [Collection failures](#collection-failures)). A healthy wait takes milliseconds,
so repeated rows point at a stuck lock holder. The lock does not coordinate
machines that share a synced directory.

## Metric history

Fresh observations are appended to daily `usage/history/YYYY-MM-DD.jsonl` segments in the same state
directory as `snapshots.json`. The snapshot file keeps its version 2 shape and
continues to hold only the latest values. History starts when this version is
installed; there is no backfill or interpolation.

Each JSON line has `name`, numeric `value`, and UTC `observed_at`, plus optional
`provider`, `window`, `bucket`, and `resets_at`. Names and units are:

| Name | Unit | Labels | Source |
| --- | --- | --- | --- |
| `usage.percent` | percent | provider, window, optional bucket | Fresh Claude/Codex/Antigravity quota result |
| `system.cpu.percent` | percent | none | Existing live-resources CPU delta sampler; warm-up/unsupported samples are omitted |
| `system.memory.percent` | percent | none | Existing live-resources memory sampler |
| `system.fs.available_bytes` | bytes | none | Filesystem containing the state directory, using available blocks |
| `agent.live.count` | agents | provider | Existing all-Project resource observation, counting only `StatusLive` Agent rows; unknown observations are omitted |

Live Agent counts are recorded only when an explicit `reconcile resources`
command already resolves the all-Project graph. They can therefore be sparse;
missing intervals are not zero and are not interpolated. This history does not
start a new runtime observation on `status resources`, `get`, or `describe`.
When the last Agent of a provider is deleted, no zero point is recorded for
that provider; an absent point cannot distinguish zero from unavailable.

Example:

```json
{"name":"usage.percent","value":42,"observed_at":"2026-10-05T00:00:00Z","provider":"codex","window":"weekly","resets_at":"2026-10-12T00:00:00Z"}
```

`Store.ReadHistory(HistoryFilter)` is the CORE reader. `projmux agent usage
--history [--json] [--model <provider>] [--window <name>] [--metric <name>]`
reads only this local dataset. JSON is an array of the line schema, sorted by
`observed_at`. `--model` filters the `provider` label; metrics without that
label appear only with `--model all`. History combined with `--force` is a
usage error before collection. The ordinary `agent usage` output is unchanged.

One series (`name` plus all three labels) records at most once per minute;
unchanged values from a new observation can be recorded again after that
interval. Reads hide values older than 30 days. The next write or prune
physically removes them. A separate bounded `.history.lock` protects readers,
concurrent writers, pruning, and the small `.history.index.json` limiter cache.
The status-line resources sampler skips one history observation if that lock is
busy, without delaying the displayed CPU/memory value. In a representative
30-day workload of six 1-minute series, 259,200 rows used 28.8 MB of JSONL
(about 1 MB per day); actual size depends on labels and observed series.
Malformed rows and IO/lock failures return errors rather than empty series.
Unrelated backup or swap filenames in the history directory are ignored;
malformed or nonregular date-named `.jsonl` segments still return an error.
An uncommitted `.history.tmp-*` file left by an interrupted prune is ignored;
the committed daily segment remains authoritative. The next write removes
abandoned temporary files.
If history writing fails after a fresh usage collection, the latest snapshot
remains saved and the failure is returned and recorded as
`history-write-failed` in diagnostics. The next existing collection retries.

Adapter failures merge over the prior slice rather than replacing it,
so a 429 keeps the last known good rows visible. Antigravity is the exception:
its failure removes its own rows. A *partial* collect — some
rows dropped, some kept — still counts as a successful refresh for the models
it touched, so the surviving rows replace the prior slice rather than
preserving it. Force-redirect the
file at install time via `PROJMUX_USAGE_STATE_DIR` to share the cache
across machines (Dropbox, iCloud Drive).

## CLI

### `projmux agent usage`

```
projmux agent usage [--model codex|claude|antigravity|all] [--window 5h|weekly|context|quota|all]
              [--json] [--force|-f]
```

For `--model all`, calls `Manager.Collect` (or `ForceCollect` with
`--force`) only for providers enabled in Settings > AI Settings >
Enabled agents, filters by window, and renders the tab-aligned table:

```
MODEL        WINDOW                 PCT  RESETS_AT                 RESET_IN  STALE  SOURCE      REASON
codex        5h/codex · General     12%  2026-05-07T14:00:00+09:00 -         app-server
claude       5h                     80%  2026-05-07T14:00:00+09:00 -
claude       quota/group-redacted · Model Redacted Alpha  38%  2031-02-03T15:05:06+09:00  -  *
```

`SOURCE`/`REASON` are included when source-aware rows are present. Native
Codex rows report `app-server`; fresh rollout fallback and retained
last-known-good rows report their closed fallback/stale reasons. `STALE` is
`*` when `now - UpdatedAt > 10m`. A `--json` payload returns
the `Snapshot` array; if any adapter is in backoff, the wrapper
`{snapshots, backoff: {model: {until, consecutive}}}` is emitted
instead. A backoff note is appended to the human table:

```
claude is in backoff, try again in 30m (use --force to bypass)
```

When no AI agents are enabled, all-model table output contains no
provider rows and prints a short Settings hint. `--json` returns an
empty array. Explicit `--model claude`, `--model codex` and
`--model antigravity` bypass the
enabled-agent filter for read-only inspection and collect/render only the
requested adapter. Legacy cached `window=context` rows are suppressed in text and JSON output. `--window quota` selects only
account buckets; `--window weekly` never matches an opaque quota bucket named
`weekly`. `--window context` remains an accepted compatibility filter and
returns no Usage rows.

### `projmux internal status usage`

```
projmux internal status usage [--max-width N] [--force|-f]
```

The HUD bar wired to the tmux status interval. It scopes the registry to
enabled AI agents, then triggers an opportunistic refresh:
`MaybeCollect(throttle=30s)` (subject to per-adapter throttle and active
backoff). Disabled providers are not refreshed just to be hidden. Errors
are swallowed unless `PROJMUX_USAGE_DEBUG` is set. Then it loads the
cache, filters to the same enabled-agent scope, applies provider/window
presentation preferences, and renders. Preference filtering therefore happens
after collection, throttle/backoff, and cache load. If no AI
agents are enabled, the status segment emits nothing.

The HUD first derives an ambient projection separate from lossless account
snapshots. The explicit HUD capability map admits only Claude/Codex `5h` and
`weekly`. Context, named quota buckets, and cached rows from providers without
a capability (Antigravity) do not participate in
status width. Claude `limits[]` named/model rows are also
excluded; only its aggregate official `5h` and `weekly` rows reach the HUD.
The Settings provider list consumes `aiprovider.UsageSupported()` order without
the providers that have no HUD window, and a window toggle exists only when this same projection seam declares it. A future
provider or an opaque bucket cannot manufacture a window row.
For native Codex multi-bucket rows, the exact `codex` bucket wins the HUD
projection, then the legacy empty bucket, then lexical bucket order. The HUD
compact identity is derived from that same row: a healthy authoritative
`app-server` row is simply `Codex`, a retained last-known-good row is
`Codex [stale]`, and a fallback row keeps the bare `Codex` text while the HUD
paints its label with the dedicated `provenance` theme color. Blank, malformed,
or future non-stale provenance also fails conservatively to that same fallback
presentation rather than looking native or expanding the compact vocabulary.

That label used to spend 11 cells on a ` [fallback]` tag. It now spends none in
the HUD and one in the text tiers, which is what the user asked for:
*"이거 간단한 로드맵 거리긴한대 codex[fallback] 하단 status 바대신 주황색의 Codex가나오는게어때"*
and, once the color-rule options were laid out, *"B로 가자"* — a role color of its
own rather than a reused threshold color, with `[stale]` left alone. That role
color is the public `provenance` theme token (`colour208` in the fallback
theme); see [theme-palette.md](theme-palette.md).

Below the bar tiers the segment is colorless, so a fallback row spells
`Codex^ 5h:17%` there, or `X^ 5h:17%` at the single-letter tier: one ASCII cell
in place of the tag. A client that cannot paint color, or a theme that sets
`provenance` to the ordinary label color, therefore shows no fallback signal in
the HUD at all — the recovery path is the full surface below.
The exact raw source and closed fallback/stale reason stay
in `agent usage --model codex` table/JSON output and in
`projmux diagnostics log --component usage`; compact labels never replace
those fields.

Settings > Appearance > Status Bar > Agent Usage HUD can hide the whole HUD,
a provider, or one supported window. Parent off states preserve child saved
values. The filter is ambient-only: `agent usage` table/JSON, explicit model or
window reads, `CachedState` popup data, provider enablement, refresh/backoff,
and snapshot bytes are unchanged. After filtering, official/secondary is
recomputed; a weekly-only provider keeps weekly as its official window through
the normal width shed order.

As `--max-width` shrinks the segment does not fall to a coarser whole-segment
tier. It sheds **one optional element at a time** — a cosmetic age indicator
first, a provider's *second* window bar much later — so one provider's
decoration can no longer cost another provider its official window bar. The
staleness marker and every provider's official window survive the entire order.

That order is defined in exactly one place in code, `usageShedOrder` in
`internal/app/usagecmd/usage.go`, and documented in exactly one place in prose:
[statusbar.md → Usage element drop order](statusbar.md#usage-element-drop-order).
It is deliberately not repeated here.

The age indicator is the HUD's staleness signal, and it uses the same two
thresholds as the `STALE` column and the JSON `stale` flag — `staleAfter` (10m)
and `veryStaleAfter` (1h). There is no separate age constant:

| age | indicator | color |
| --- | --- | --- |
| `< 1m` | none | — |
| `1m` … `10m` | `(3m)` | dim grey |
| `> 10m` … `1h` | `(15m~)` | muted grey |
| `> 1h` | `(3h~~)` | muted grey |

The `~` / `~~` markers are the legacy stale vocabulary, carried inside the
indicator while the age text is still rendered and glued to the label once the
drop order has shed it. Staleness stays muted however far the segment has
degraded: warning and critical colors are reserved for usage thresholds, not
cache age. A healthy Codex row does not need a cosmetic age indicator, while a
retained Codex last-known-good row opts in and carries the compact `[stale]`
identity. Its exact closed stale reason remains available on the full table,
JSON, and diagnostics surfaces.

The statusbar usage **popup**'s sync line is a different surface with a
different meaning (last successful collect, 60s amber threshold) and is
unaffected by these thresholds.

## Collection failures

When a collection fails, the failure is visible in three places:

1. **The rest of the response survives.** A defective row is dropped, never
   substituted — no synthesized `0%`, zero time, or invented reset. The healthy
   rows still refresh, so a single broken row can no longer freeze a provider's
   whole slice while `last_collect` keeps advancing.
2. **A bounded warning.** `projmux agent usage` prints one line to stderr:

   ```
   usage: warning: claude: skipped 2 usage rows: row 0: missing kind; row 2: missing resets_at
   ```

   Reasons are row-index plus field-name context only. Raw upstream values,
   reset timestamps, opaque bucket identities, and wrapped decoder messages are
   never included — decoder errors routinely quote the offending input. The
   reason list is capped at five entries with a `(+N more)` suffix so a hostile
   payload cannot dictate the length of the line.
3. **The operations journal.** Each failing provider produces one
   `usage.collect.outcome` row in the private journal
   (`internal/diagnostics`), readable with:

   ```
   projmux diagnostics log --component usage --tail 20
   ```

   The row carries the provider and closed source/failure enums and nothing else:
   `collect-failed` (whole-adapter failure, `level=error`) or `rows-skipped`
   (partial failure, `level=info`). A whole Claude failure names its class in
   place of `collect-failed`, also at `level=error`:
   `credentials-unavailable` (no credentials path resolved, or the credentials
   file is missing, unreadable, or unparseable), `credentials-token-empty`,
   `auth-rejected` (a 401 the stored refresh token could not recover from: no
   refresh token, a failed refresh round-trip, or another 401 for the refreshed
   token), `rate-limited` (429), `http-status` (any other non-200 response),
   `network-error` (the request could not be built or sent, or its body could
   not be read), or `response-invalid` (a 200 body that did not parse). The
   class comes from the adapter's typed error, never from its message text. A
   failure without a class stays `collect-failed`, and so does every whole
   Codex or Antigravity failure. Status codes, paths, upstream bodies, and
   credentials never reach the row. Codex rollout fallback records
   `source=rollout` plus its closed fallback reason; retained data records
   `source=last-known-good` plus its closed stale reason. A refresh that timed
   out on the snapshot state lock records one `provider=projmux`
   `failure=state-lock-timeout` row at `level=error`, without a source: no
   adapter ran, so no provider owns it, and adapter failures that came with
   the timeout keep their own rows. A history write that failed after the
   snapshots were saved records `failure=history-write-failed` in the same
   shape, and a refresh that failed for any other reason outside the adapters,
   such as a snapshot save, records `failure=refresh-failed`; adapter failures
   that came with either keep their own rows. The status line,
   the status bar refresh gesture, `projmux agent usage` and the SDK's periodic
   refresh all record this way. A healthy native
   collection writes no row at all. Identical `(provider, source, failure)`
   tuples are recorded at most once per
   process run — the same suppression the notify/focus recorder uses — so a
   repeating failure cannot flood the bounded journal. Journal writes are
   best-effort and never change what the usage command returns.

   Because `projmux internal status usage` runs as a short-lived process per refresh,
   the once-per-run suppression bounds repeats within a single invocation; the
   cross-invocation rate is bounded by the adapter throttle instead.

### Statusbar usage popup

`projmux internal statusbar click usage` renders a native-framed popup from the same
cache instead of shelling out to `projmux agent usage`. The popup filters rows and
sync metadata to the same enabled-agent scope as the ambient HUD. This keeps
`projmux agent usage --json` stable for CLI consumers while giving the
tmux click path a structured table with aligned rows, right-aligned numeric
values, dim unavailable cells, amber usage at 80%, and red usage at 95%.

The popup suppresses legacy cached context rows while preserving every valid
named quota ID, reset, and freshness value. Its columns are data-driven: when
no displayed row has authoritative absolute token counts, `USED`, `LIMIT`, and
`LEFT` are omitted together. If any row has real counts, all three columns are
shown; percent-only rows use unavailable cells. Counts are never derived from
percentages.

Named Claude rows use the same bounded, injection-safe label as text output and
include their reset plus per-row `AGE`. JSON retains exact opaque group/model
identity, nullable scope fields, `updated_at`, and the derived `stale` flag.

The popup sync line uses the maximum authoritative `LastCollect` timestamp from
the cache. If that field is unavailable, it falls back to the snapshots file
mtime. The sync line turns amber when the timestamp is more than 60 seconds
old. Enter closes the popup.

## Force semantics

`--force` / `-f` does two things:

1. Bypasses the per-adapter throttle gate so every adapter's `Collect`
   runs even if `now - last_collect < throttle`.
2. Calls `BackoffResetter.ResetBackoff` on adapters that implement it,
   clearing the in-memory and on-disk backoff so the network call
   attempts regardless of any active 429 cooldown.

A force that itself returns 429 records a fresh `consecutive=1` —
forcing does NOT preserve the prior streak (the user explicitly chose
to attempt now). Bind it to a tmux key (e.g. `prefix U`) for a manual
"refresh now" gesture.

## Environment variables

| Variable | Effect |
| --- | --- |
| `PROJMUX_USAGE_STATE_DIR` | Override snapshot directory. Resolved verbatim, no `~` expansion. |
| `PROJMUX_USAGE_DEBUG` | Surface adapter errors from `internal status usage` to stderr. |
| `PROJMUX_USAGE_LIMITS_PATH` | Deprecated; read but ignored (limits come from upstream APIs). |
