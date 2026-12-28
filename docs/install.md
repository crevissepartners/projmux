# Install

The recommended install path is npm:

```sh
npm install -g projmux
projmux version
```

The `projmux` npm package installs a small Node.js shim plus one
platform-specific Go binary package for Linux and macOS on x64 or arm64. The
shim sets `PROJMUX_INSTALLER=npm` so Settings > About and `projmux update`
can use npm-aware update guidance.

After installing, run:

```sh
projmux doctor
```

`doctor` performs read-only diagnostics for runtime tools such as `tmux`,
`git`, and `stty`.

If the npm shim reports `unsupported or incomplete npm install`, or a live
pre-0.13 app server is missing its logical socket marker, use the canonical
[Troubleshooting](troubleshooting.md) diagnosis and recovery steps. Doctor is
read-only; its displayed remediation is never executed automatically.

Provider integrations are opt-in and use the canonical installer spelling:

```sh
projmux agent integrate codex
projmux agent integrate claude
projmux agent integrate antigravity
projmux agent integrate tmux-bell
```

These installers write managed producers that call
`projmux internal agent-hook ingest ...`. Existing markerless hooks remain
user-owned and are never rewritten.

Start the tmux app with:

```sh
projmux shell
```

Each `projmux shell` launch prints a short welcome with the current version,
detach/exit keys, a bootstrap reminder, and cached release status when
available. Press Enter to continue into the shell.

The first launch also creates a starter Agent profile when you have none; see
[The Default profile of a first install](configuration.md#the-default-profile-of-a-first-install).

If an update is available, the same shell-entry prompt uses one action
vocabulary: Enter continues, `u` upgrades by invoking `projmux update apply`,
and `s` skips that latest release tag until a newer tag appears. For `source`
or unknown installer sources, `u` prints installer guidance and then continues
shell entry.

To revisit the guide later, run `projmux welcome`, or use Settings > About >
Welcome inside the app to open it in a visible viewer. Set `PROJMUX_WELCOME=off` before
launching `projmux shell` to suppress legacy automatic attach popups without
disabling the shell prompt or manual command.

## Supported platforms

Supported build targets are Linux and macOS on amd64 and arm64. That matrix is
the whole contract. The release workflow builds only those four, and no CI job
builds any other `GOOS`. `GOOS=windows` compilation is not supported or
guaranteed, and the repository has no `_windows.go` files and no
`//go:build windows` or `//go:build !windows` constraints. WSL is not a separate
target: it runs the Linux build under the Linux contract, and WSL-specific
behavior such as `PROJMUX_WSL_TOAST_ICON_DIR` stays inside that build.

## Runtime Tools

Normal use needs:

- Node.js and npm for the npm install channel.
- tmux 3.4 or newer.

Useful optional tools:

- `git` for branch/status metadata.
- `notify-send` on Linux, or `powershell.exe` under WSL, for built-in desktop
  notifications.

## Go Install

Use this only when npm is not the right fit for your machine or workflow:

```sh
go install github.com/crevissepartners/projmux/cmd/projmux@latest
```

This requires Go 1.24 or newer. The binary is written to `$(go env GOBIN)` when
set, otherwise `$(go env GOPATH)/bin` (usually `~/go/bin`). Make sure that
directory is on `PATH`.

Go-managed installs can update through:

```sh
projmux update apply
```

See [Upgrading](upgrading.md) for version pinning and installer-specific
update behavior.

## Source Checkout

Source installs are for contributors or users who intentionally track a local
checkout:

```sh
git clone https://github.com/crevissepartners/projmux.git
cd projmux
make install
```

`make install` builds the candidate, uses that candidate to run
`config apply --bin <install-target>` before publication, atomically replaces
`$(go env GOPATH)/bin/projmux`, and runs the installed binary's `config apply`
again as post-publication verification. This ordering migrates a pre-0.13 live
server's exact logical socket marker before a consumer that requires it becomes
reachable. A convergence or publication failure is non-zero and prints the
exact `projmux config apply --socket <name>` recovery. Successful installs then
reconcile the notify queue through `projmux notification reconcile`. Override
the destination with `INSTALL_DIR=/usr/local/bin`.

Rust is not required. On Linux, when `cargo` is on `PATH`, `make install` also
builds the experimental
[`projmux-idle-helper`](configuration.md#experimental-small-idle-helper-for-claude)
and puts it beside `projmux`; without `cargo`, or when that build fails, it says
so in one line and installs projmux as usual.

In a linked worktree, `go build` stamps the enclosing checkout's `vcs.revision`
(Go only treats a `.git` directory as a repository root), so `make build` there
stamps no revision and says why. Prove a build's provenance with the binary's
sha256 and the merge commit, not `vcs.revision`; a worktree build without
`vcs.revision` is expected.

Update source checkouts with the repository workflow:

```sh
git pull --ff-only
make install
```

## GitHub Release Binary

GitHub Release tarballs are supported by the updater when the install is
marked as release-managed:

```sh
export PROJMUX_INSTALLER=github-release
```

With that set, `projmux update apply` downloads and verifies the latest matching
release asset, converges the exact live route before replacement, atomically
replaces the current executable, and reapplies the live tmux config as
post-publication verification. A Linux archive's `projmux-idle-helper` is put
beside the executable in the same run.
`--no-apply` skips the live reload only — the new binary still migrates the
keymap schema and marker-owned provider files, then writes the generated
config. It prints the exact explicit apply required before ordinary mutation
and does not touch a live tmux bell hook. See
[Upgrading](upgrading.md#managed-agent-hook-producer-migration).

## npm Packaging Details

Repository packaging and publish details are maintained in
[npm Distribution](npm-distribution.md). That document is for maintainers; end
users should not need it for installation.

For incomplete optional dependencies, Doctor findings, and live app socket
marker recovery, see [Troubleshooting](troubleshooting.md).
