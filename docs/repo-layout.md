# Repository Layout

## Current layout

The tree lists every top-level `internal/` directory and a few of the packages
below them. It is not a full package list.
`TestRepoMapsListEveryTopLevelInternalDirectory` in `internal/tools/gendocs`
fails when a top-level `internal/` directory is missing from this tree or from
the [architecture layer table](architecture.md#layers), or when a path in this
tree does not exist.

A derived tree can list the top-level directories it adds in an optional
`docs/repo-layout.local.md` table instead of editing these maps. The test
counts that table toward both maps, and every path it lists must exist.

```text
projmux/
  cmd/
    projmux/
  internal/
    aiprovider/
    app/
    cli/
    config/
    core/
      candidates/
      pins/
      preview/
      sessions/
    diagnostics/
    i18n/
    integrations/
      agents/
        codexappserver/
      hooks/
      metadata/
      mux/
      procfsresources/
      processhost/
      tmux/
      tmuxexec/
      tmuxopts/
    platformkeys/
    services/
      instructions/
    state/
    systemstatus/
    testutil/
    theme/
    tools/
      gendocs/
      gennotices/
      sdkboundary/
    ui/
      picker/
      pickercompat/
      projmuxpicker/
      render/
    version/
  pkg/
    projmux/
  docs/
  npm/
  scripts/
  test/
    integration/
    e2e/
    install/
    sdk/
```

## Notes

- `cmd/projmux` contains only CLI wiring.
- `internal/app` implements the commands and wires the other packages together.
- `pkg/projmux` exposes the experimental v0 SDK for instructions, resources, runtime observations, models, profiles, central settings, saved usage and notifications; package documentation defines paths, cancellation and compatibility.
- `pkg/projmux/core` defines independent public resource, runtime, model, profile, setting, usage and notification types without internal imports.
- `internal/services` contains execution and saved-state reading services shared by CLI and SDK; its settings, usage and notifications packages retain the existing file formats and validators.
- `internal/tools/sdkboundary` checks implementation imports and public signatures with compiler export data.
- `test/sdk` contains independent consumer and boundary fixture modules (`GOWORK=off`).
- `internal/cli` owns the canonical command catalog, help, output, and receipts.
- `internal/core` contains product behavior that should be testable without tmux.
- `internal/aiprovider` is the AI provider registry: IDs, names, binaries, and capability flags.
- `internal/diagnostics` is the bounded operational event journal that `projmux diagnostics` reads.
- `internal/i18n` holds the message catalog and locales; `internal/theme` holds the built-in palette and theme resolution.
- `internal/platformkeys` captures physical key chords for native keybindings. Only macOS builds have a real
  source; other platforms get a stub.
- `internal/systemstatus` samples host CPU and memory for the status bar.
- `internal/testutil` holds test-only support packages. Product code never imports them.
- `internal/version` holds the release version string that release-please bumps.
- `internal/tools/gendocs` is a build-time `main` package, not part of the shipped
  binary. `make docs` runs it to regenerate `docs/cli.md` from the command manifest.
- `internal/tools/gennotices` is a build-time `main` package too. `make notices` runs it
  to regenerate `THIRD_PARTY_NOTICES` from the modules `./cmd/projmux` links.
- `internal/integrations/processhost` owns provider process lifetime, dedicated
  supervisors, bounded streams, and exact-binding control; see its
  [contract](../internal/integrations/processhost/README.md).
- `internal/integrations/agents/codexappserver` owns Codex JSON-RPC framing,
  handshake, sessions, and turns for the process host and compatibility probes.
- `internal/core/metadata` owns schema v5 process bindings and current activation
  validation; see [Registry schema v5](registry.md).
- `internal/integrations/tmux` should be the only place that knows tmux command strings and output formats.
- `internal/ui/picker` and `internal/ui/projmuxpicker` own native picker behavior.
- `internal/ui/pickercompat` is an internal compatibility option/result shape for older app call sites. It is not a runtime backend; product code should route through the native picker.
- `scripts/` is for development tooling only, not product logic.
