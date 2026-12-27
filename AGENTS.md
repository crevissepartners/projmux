# Agent Guide

Pull requests are accepted from maintainers only. Everyone else, please open an issue.

## Every change

1. Branch from current `origin/main`, one topic per branch, one agent per checkout.
2. `make fmt`, `go fix` on changed packages, and the tests you added or changed. CI judges everything else.
3. `git fetch origin main && git merge-base --is-ancestor origin/main HEAD`, then push. Rebase first if it fails.
4. Open a pull request with a Conventional Commit title and the sections of [docs/pr-guideline.md](docs/pr-guideline.md).
5. Squash-merge only when the five required checks and `Test` are green on that head.
6. `make install` only from merged `main`.

## Never

- Commit credentials, or push to `main` directly.
- Name a private consumer or a machine-local policy in this repository.
- Add Windows files or build constraints.
- Change a public contract by accident: commands, flags, config keys, `PROJMUX_*` hook variables, the process Agent lifecycle.
- Edit versions, `CHANGELOG.md` or release notes by hand.

## Look it up

- [Architecture](docs/architecture.md), [repo layout](docs/repo-layout.md), [CLI](docs/cli.md)
- [Testing and security gates](docs/testing.md): read before touching `.security/`. A new or removed Go package needs `make security-pin-refresh`; a changed linked module needs `make notices`.
- [Hooks](docs/hooks.md), [configuration](docs/configuration.md), [release](docs/release.md)
