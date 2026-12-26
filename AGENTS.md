# Agent Guide

Pull requests are accepted from maintainers only. Everyone else, please open an issue.

## Commands

Run these in order for every change.

```sh
# start
pwd
git status --short

# base check (on failure: rebase onto origin/main first)
git fetch origin main
git merge-base --is-ancestor origin/main HEAD

# Local checks
make fmt
# go fix and compile changed Go packages; non-zero if they cannot be listed
( set -o pipefail; base=$(git merge-base origin/main HEAD) &&
  { git -c core.quotePath=false diff --no-renames --name-only "$base" -- '*.go' &&
    git -c core.quotePath=false ls-files --others --exclude-standard -- '*.go'; } |
  sed -e '/\/testdata\//d' -e '/^test\/sdk\//d' -e 's|[^/]*$||' -e 's|^|./|' | sort -u |
  xargs -r go list -e -f '{{if or .GoFiles .CgoFiles .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' |
  xargs -r sh -c 'go fix "$@" && go test -run "^$" "$@"' _ )
# go test -run '^(TestName|OtherTest)$' ./path/to/package   # only the tests this branch added or changed
# plus the static contracts for what changed: docs/testing.md#static-contracts-by-changed-path

# publish: re-run the base check right before pushing
git fetch origin main
git merge-base --is-ancestor origin/main HEAD
git push -u origin <branch>            # after a rebase: git push --force-with-lease
gh pr create --title '<type>(<scope>): <summary>' --body-file <body.md>   # body: docs/pr-guideline.md

# CI checks on the same head: the five required checks (`Format`, `Unit Tests`, `NPM Packages`,
# `Integration Tests`, `E2E Tests`) and the aggregate `Test`. Integration and e2e are judged here, not run locally.
gh pr checks <num> --watch

# merge only when the Local checks passed and, on the same head, the five required checks and
# `Test` are green. Do not queue with --auto: it waits only for the required checks, not `Test`.
gh pr merge <num> --squash --delete-branch   # primary checkout

# from a linked worktree, merge without --delete-branch (it checks out `main`, which another worktree holds)
# and delete the remote branch separately
gh pr merge <num> --squash
git push origin --delete <branch>

# after merge only (never before the merge and pull)
git pull --ff-only
make install
```

## Scope
- `projmux` is a standalone tmux session-management application: keep portable session-management behavior in it and machine-local policy outside.
- This file is the shareable, tool-agnostic repo contract. Personal recipes and machine-local memos belong in untracked notes such as `AGENTS.local.md`.

## Repo map
| Path | Purpose |
| --- | --- |
| `cmd/projmux` | Entrypoint; CLI wiring only. |
| `pkg/projmux` | Experimental v0 public Go SDK. |
| `internal/app`, `internal/cli`, `internal/services` | Commands; command catalog and output; execution shared by CLI and SDK. |
| `internal/core` | Product rules and state, testable without tmux. |
| `internal/integrations` | Adapters: tmux, AI agents, hooks, metadata, session state. |
| `internal/config`, `internal/state` | Config, saved settings, file-backed state. |
| `internal/ui`, `internal/i18n`, `internal/theme` | Picker and rendering, messages, colors. |
| `internal/aiprovider`, `internal/diagnostics`, `internal/platformkeys`, `internal/systemstatus`, `internal/version` | Small single-purpose packages. |
| `internal/testutil`, `internal/tools` | Test-only support (product code never imports it); build-time tools. |
| `test/`, `scripts/`, `npm/`, `docs/` | Suites; dev and CI tooling (no product logic); npm packages; docs. |

See [architecture](docs/architecture.md), [repo layout](docs/repo-layout.md), [testing](docs/testing.md), [registry](docs/registry.md), and [CLI](docs/cli.md).

## Workflow
- One branch per task: `feat/`, `fix/`, `docs/`, `refactor/`, or `chore/<topic>`. Use a separate checkout/worktree when parallel work would collide.
- One agent per checkout; never share a dirty one. Do not overwrite another agent's files: work around them or coordinate a handoff.
- Check ancestry before every first push or force-push. If `main` advanced, rebase.
- Passing tests never excuses `make fmt` or `go fix`. Publish as soon as the Local checks pass; CI judges the other tests, deadcode, integration, and e2e on the same head.
- If a Local or CI check fails, do not merge: fix it and publish a new head (Local checks, then new CI). After a CI failure, reproduce only the failed test locally.
- Any rebase invalidates earlier Local and CI evidence: rerun the Local checks, publish, and wait for new CI.
- Never run `make install` before the merge and `git pull --ff-only`: that state has not cleared CI.
- After merge, retire the worktree if you used one.
- Report blockers early, especially file overlap. At handoff, state the branch, worktree path, changed files, and risks.

## PR
- Squash by default. The title becomes the commit subject release-please parses: write a Conventional Commit.
- Body: the six sections of [docs/pr-guideline.md](docs/pr-guideline.md). Before you start, read [what goes in one change](docs/pr-guideline.md#what-goes-in-one-change).
- `main` is protected (ruleset `main-protect`): no direct push, even for admins. Every change ships through a PR.
- Merge only with the five required checks and `Test` green, though the ruleset does not require `Test`.
- Never rename or split a required job without an aggregate under the old name ([why](docs/pr-guideline.md#branch-protection-in-effect)).

## Testing
When adding a feature, add or update the test in the layer it belongs to: [test layers](docs/testing.md#test-layers).

## Security
- Never commit credentials or tokens (gitleaks: `.gitleaks.toml`).
- Before changing `.security/`, a scanner version, or a reviewed baseline, read [Security gates](docs/testing.md#security-gates).
- Commit generated files with the change: `make security-pin-refresh` after adding or removing a Go package; `make notices` after changing a linked module or the `go.mod` toolchain.

## Compatibility
- Supported targets are Linux and macOS on amd64 and arm64, nothing else ([details](docs/install.md#supported-platforms)). Do not add `_windows.go` files or `windows` build constraints.
- The post-create hook contract (`[hooks.post-create]`, `PROJMUX_*` env vars, 5s timeout) is public API. Adding, removing, or renaming a `PROJMUX_*` variable takes a `feat(hooks): ...` title; leave versions to release-please.
- The [process Agent lifecycle](docs/process-host-operations.md#lifecycle-contract) is public CLI contract.
- Environment: [hooks](docs/hooks.md#environment), [variables](docs/configuration.md#environment-variables), [rare tunables](docs/configuration.md#rare-tunables).
- Releases: release-please owns versions, `CHANGELOG.md`, and release notes. Before touching release config or candidates, read [docs/release.md](docs/release.md).
