package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/app/usagecmd"
	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/usage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/sessionhistory"
	savedusage "github.com/crevissepartners/projmux/internal/services/usage"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// TestUsageCacheRootOverrideIsReadAlikeByCLIAndSDK requires the CLI's trimmed
// relative cache override and an SDK client given the same directory to read
// one cache, not the default one, to hide the same HUD rows under a caller's
// visibility without saving it, and to summarize a damaged cache alike.
func TestUsageCacheRootOverrideIsReadAlikeByCLIAndSDK(t *testing.T) {
	ctx := context.Background()
	root, work := t.TempDir(), t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Chdir(work)
	t.Setenv(usagecmd.StateDirEnvVar, " cache-root ")
	_, _, paths := settingsClient(t, root)
	override := filepath.Join(work, "cache-root")
	client, err := projmux.NewClient(projmux.Options{ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, UsageStateDir: override})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	row := func(model string, window usage.Window, pct float64) usage.Snapshot {
		return usage.Snapshot{Model: model, Window: window, Pct: pct, UpdatedAt: now}
	}
	snapshots := []usage.Snapshot{row("claude", usage.Window5h, 11), row("claude", usage.WindowWeekly, 40), row("codex", usage.WindowWeekly, 23)}
	if err := usage.NewStore(override).SaveState(usage.State{Snapshots: snapshots}); err != nil {
		t.Fatal(err)
	}
	decoy := usage.State{Snapshots: []usage.Snapshot{row("claude", usage.WindowWeekly, 99)}}
	if err := usage.NewStore(filepath.Join(paths.StateDir, "usage")).SaveState(decoy); err != nil {
		t.Fatal(err)
	}

	cmd := usagecmd.New(func() time.Time { return now })
	file, err := cmd.SnapshotCacheFile()
	if err != nil || file != usage.NewStore("cache-root").FilePath() {
		t.Fatalf("CLI cache file %q %v", file, err)
	}
	raw, _, mtime, err := cmd.CachedState()
	if err != nil {
		t.Fatal(err)
	}
	cached, err := client.GetUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bar := statusbarUsageStateFromCache(raw, mtime)
	if len(cached.Snapshots) != len(snapshots) || encodedJSON(t, cached.Snapshots) != encodedJSON(t, bar.Snapshots) {
		t.Fatalf("SDK %+v, CLI %+v", cached.Snapshots, bar.Snapshots)
	}

	savedView := encodedJSON(t, cmd.HUDSnapshots(bar.Snapshots))
	display, err := client.ReadUsageDisplay(ctx, core.UsageDisplayRequest{Visible: func(provider, window string) bool {
		return provider != "codex" && window != "5h"
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := usagecmd.HUDSnapshotsWithVisibility(bar.Snapshots, func(provider aiprovider.ID, window string) bool {
		return provider != aiprovider.Codex && window != "5h"
	})
	var got []core.UsageSnapshot
	for _, shown := range display.HUD {
		got = append(got, shown.Snapshot)
	}
	if len(want) != 1 || want[0].Model != "claude" || want[0].Window != usage.WindowWeekly || encodedJSON(t, got) != encodedJSON(t, want) {
		t.Fatalf("SDK HUD %+v, CLI HUD %+v", got, want)
	}
	if encodedJSON(t, cmd.HUDSnapshots(bar.Snapshots)) != savedView || len(settingsFiles(t, paths)) != 0 {
		t.Fatal("a caller's visibility changed what is saved")
	}

	// Absolute from here on, so both errors name one path.
	t.Setenv(usagecmd.StateDirEnvVar, override)
	if err := os.WriteFile(usage.NewStore(override).FilePath(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, _, cliErr := usagecmd.New(nil).CachedState()
	_, sdkErr := client.GetUsage(ctx)
	if cliErr == nil || sdkErr == nil {
		t.Fatalf("damaged cache read: CLI %v SDK %v", cliErr, sdkErr)
	}
	if cli, sdk := savedusage.ErrorSummary(cliErr), projmux.UsageErrorSummary(sdkErr); cli == "" || cli != sdk {
		t.Fatalf("summaries differ: CLI %q SDK %q", cli, sdk)
	}
}

// TestUsageHUDKeySpellingsResolveAlike requires the CLI lookups, the public
// lookups and the saved visibility file path to accept the same provider and
// window spellings.
func TestUsageHUDKeySpellingsResolveAlike(t *testing.T) {
	_, _, paths := settingsClient(t, t.TempDir())
	providers := []string{"", " ", "nope", "claude", "CLAUDE", " Codex ", "codex", "antigravity"}
	windows := []string{"", " ", "nope", "5h", "5H", " weekly ", "WEEKLY"}
	for _, provider := range providers {
		internal, ok := agentUsageProviderCapability(provider)
		public, publicOK := projmux.LookupUsageHUDProvider(provider)
		if ok != publicOK || public.ID != string(internal.ID) {
			t.Fatalf("provider %q: CLI %q %v, public %q %v", provider, internal.ID, ok, public.ID, publicOK)
		}
		for _, window := range windows {
			internalWindow, windowOK := agentUsageWindowCapability(provider, window)
			publicWindow, publicWindowOK := projmux.LookupUsageHUDWindow(provider, window)
			if windowOK != publicWindowOK || publicWindow.Key != internalWindow.Key {
				t.Fatalf("window %q/%q: CLI %q %v, public %q %v", provider, window, internalWindow.Key, windowOK, publicWindow.Key, publicWindowOK)
			}
			path, pathOK := agentUsageVisibilityPath(paths, agentUsageVisibilityLeaf{provider: provider, window: window})
			wantPath := ""
			switch {
			case ok && (window == "" || window == " "):
				wantPath = paths.StatusbarAgentUsageProviderVisibilityFile(public.ID)
			case windowOK:
				wantPath = paths.StatusbarAgentUsageWindowVisibilityFile(public.ID, publicWindow.Key)
			}
			if path != wantPath || pathOK != (wantPath != "") {
				t.Fatalf("path %q/%q: %q %v, want %q", provider, window, path, pathOK, wantPath)
			}
		}
	}
	if window, ok := projmux.LookupUsageHUDWindow(" CODEX ", " WEEKLY "); !ok || window.Key != "weekly" {
		t.Fatalf("padded spelling: %+v %v", window, ok)
	}
}

// TestUnsupportedUsageLabelFallsBackToTheModel covers the labels of an enabled
// provider without usage support, an unset one included.
func TestUnsupportedUsageLabelFallsBackToTheModel(t *testing.T) {
	for _, test := range []struct {
		provider usagecmd.UnsupportedProvider
		want     string
	}{
		{usagecmd.UnsupportedProvider{}, ""},
		{usagecmd.UnsupportedProvider{Model: "m"}, "m"},
		{usagecmd.UnsupportedProvider{Model: "m", Label: " "}, "m"},
		{usagecmd.UnsupportedProvider{Model: "m", Label: " Label ", Reason: "r"}, "Label"},
		{usagecmd.UnsupportedProvider{Label: "Only"}, "Only"},
	} {
		if got := savedusage.UnsupportedLabel(test.provider); got != test.want {
			t.Fatalf("%+v: %q, want %q", test.provider, got, test.want)
		}
	}
}

// TestProviderToggleCancellationAndAdmissionReachTheCLI requires a canceled
// provider toggle to write nothing, and one admitted on a context detached from
// that cancellation to be saved where the CLI reads it.
func TestProviderToggleCancellationAndAdmissionReachTheCLI(t *testing.T) {
	root := t.TempDir()
	client, command, paths := settingsClient(t, root)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	update := core.ConfigUpdate{Key: core.ConfigProviders, Provider: "codex", Enabled: false}
	if _, err := client.SetConfig(canceled, update); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if files := settingsFiles(t, paths); len(files) != 0 {
		t.Fatalf("a canceled toggle wrote %v", files)
	}
	enabled := func() []config.AIAgentProvider { return aiEnabledAgents(command.homeDir, command.lookupEnv) }
	if !slices.Contains(enabled(), config.AIAgentProvider("codex")) {
		t.Fatalf("codex is not enabled by default: %v", enabled())
	}
	if _, err := client.SetConfig(context.WithoutCancel(canceled), update); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(enabled(), config.AIAgentProvider("codex")) {
		t.Fatalf("the CLI still reads codex as enabled: %v", enabled())
	}
	saved := settingsFiles(t, paths)
	if _, err := client.SetConfig(context.Background(), update); err != nil || !reflect.DeepEqual(saved, settingsFiles(t, paths)) {
		t.Fatalf("repeating the toggle changed the files: %v", err)
	}
}

// TestSettingsProviderSpellingsBeyondTheIDs covers inputs that name no
// provider or several, every ID's catalog entry, and usage labels of names that
// are models rather than providers.
func TestSettingsProviderSpellingsBeyondTheIDs(t *testing.T) {
	for _, input := range []string{"shell", "claude,codex", "nope", "unknown AI agent provider"} {
		if provider, ok := projmux.FindSettingsProvider(input); ok || len(config.NormalizeAIEnabledAgents([]string{input})) != 0 {
			t.Fatalf("%q resolved to %+v", input, provider)
		}
	}
	for _, id := range []string{core.ProviderClaude, core.ProviderCodex, core.ProviderAntigravity} {
		internal, ok := aiprovider.Lookup(id)
		public, publicOK := projmux.FindSettingsProvider(id)
		if !ok || !publicOK || public.ID != string(internal.ID) {
			t.Fatalf("%s: internal %+v %v, public %+v %v", id, internal.ID, ok, public, publicOK)
		}
	}
	for input, want := range map[string]string{"opus": "Opus", "sonnet": "Sonnet", "gpt-5": "Gpt-5", "unknown-model": "Unknown-model"} {
		if got := projmux.UsageModelLabel(input); got != want || usagecmd.ModelDisplayLabel(input) != want {
			t.Fatalf("label %q: %q, want %q", input, got, want)
		}
	}
}

// TestModelListingProviderSpellings requires the model catalog to accept a
// provider ID in any case and padding, to default an empty one to Claude, to
// ask the Codex lister only for Codex and to refuse the rest by type.
func TestModelListingProviderSpellings(t *testing.T) {
	calls := 0
	client, err := projmux.NewClient(projmux.Options{CodexModelLister: func(context.Context) ([]string, error) {
		calls++
		return []string{"listed-model"}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		input, provider string
		code            projmux.Code
		lists           bool
	}{
		{input: "", provider: "claude"},
		{input: "claude", provider: "claude"},
		{input: " CLAUDE ", provider: "claude"},
		{input: "codex", provider: "codex", lists: true},
		{input: " Codex ", provider: "codex", lists: true},
		{input: "antigravity", code: projmux.CodeModelsUnsupported},
		{input: " ", code: projmux.CodeProviderInvalid},
		{input: "claude,codex", code: projmux.CodeProviderInvalid},
		{input: "shell", code: projmux.CodeProviderInvalid},
	} {
		before := calls
		models, err := client.Models(context.Background(), test.input)
		if test.code != "" {
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || refusal.Code != test.code {
				t.Fatalf("%q: %v, want %s", test.input, err, test.code)
			}
		} else if err != nil || models.Provider != test.provider || !models.AcceptsUnlisted {
			t.Fatalf("%q: %+v %v", test.input, models, err)
		}
		if (calls != before) != test.lists {
			t.Fatalf("%q: lister calls %d to %d", test.input, before, calls)
		}
	}
}

// TestSessionListOfAnAgentWithoutProviderKeepsOnlyTheCurrentRow requires saved
// history of an Agent that records no provider to be left out, and its current
// conversation to be listed.
func TestSessionListOfAnAgentWithoutProviderKeepsOnlyTheCurrentRow(t *testing.T) {
	state := t.TempDir()
	at := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	agent := coremetadata.Agent{}
	agent.Metadata.UID = "agent-without-provider"
	if err := sessionhistory.Append(state, sessionhistory.Record{AgentUID: agent.Metadata.UID, Provider: sessionhistory.ProviderClaude, SessionID: "earlier", ObservedAt: at, Source: sessionhistory.SourceObserved}); err != nil {
		t.Fatal(err)
	}
	empty, err := sessionhistory.List(state, agent)
	if err != nil || len(empty.Sessions) != 0 {
		t.Fatalf("without a current conversation: %+v %v", empty, err)
	}
	agent.Status.SessionRef = &coremetadata.AgentSessionRef{Provider: "claude", ObservedAt: at.Add(time.Hour), Claude: &coremetadata.ClaudeSessionRef{SessionID: "current"}}
	listed, err := sessionhistory.List(state, agent)
	if err != nil || len(listed.Sessions) != 1 || listed.Sessions[0].SessionID != "current" || listed.Sessions[0].Source != sessionhistory.SourceCurrent {
		t.Fatalf("with a current conversation: %+v %v", listed, err)
	}
}
