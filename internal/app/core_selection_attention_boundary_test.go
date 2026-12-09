package app

import (
	"bytes"
	"errors"
	"flag"
	"path/filepath"
	"testing"

	"github.com/crevissepartners/projmux/internal/cli"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/tmuxopts"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestCatalogMultilineFlagFailureKeepsStderrAndUsageVerdict(t *testing.T) {
	var stderr bytes.Buffer
	flags := flag.NewFlagSet("runtime tag", flag.ContinueOnError)
	flags.SetOutput(&stderr)
	cli.SetRouteUsage(flags)
	cause := flags.Parse([]string{"--invalid"})
	if cause == nil {
		t.Fatal("unknown flag accepted")
	}
	err := cli.FlagParseError(cause)
	want := "flag provided but not defined: -invalid\nUsage:\n" +
		"  projmux runtime tag list\n" +
		"  projmux runtime tag clear\n" +
		"  projmux runtime tag toggle <name>\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
	if !errors.Is(err, cause) || err.Error() != "flag provided but not defined: -invalid" {
		t.Fatalf("flag error lost or absorbed usage output: %v", err)
	}
	verdict := cli.ClassifyFailure(err, metadata.IsUsageError(err))
	if verdict.ExitCode != 2 || verdict.Kind != cli.FailureUsage || !verdict.Reported || verdict.Print {
		t.Fatalf("reported parse verdict = %+v", verdict)
	}
}

func TestPublicVersionMatchesCLIFromSameBuild(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("PROJMUX_STATE_DIR", filepath.Join(root, "state"))
	t.Setenv(internalClaudeDialogueProfileEnv, "")
	client, err := projmux.NewClient(projmux.Options{HomeDir: root, ConfigDir: filepath.Join(root, "config"), StateDir: filepath.Join(root, "state")})
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if err := New().execute([]string{"version"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	got := client.Version()
	if got == "" || stdout.String() != "projmux "+got+"\n" || stderr.Len() != 0 {
		t.Fatalf("version = %q, CLI stdout=%q stderr=%q", got, stdout.String(), stderr.String())
	}
}

func TestManagedWindowAndPaneTmuxOptionNames(t *testing.T) {
	if tmuxopts.WindowUID != "@projmux_window_uid" || tmuxopts.PaneUID != "@projmux_pane_uid" {
		t.Fatalf("managed identity options: Window=%q Pane=%q", tmuxopts.WindowUID, tmuxopts.PaneUID)
	}
}

func TestControlOwnedAgentRenamePreservesPreparedOwnerAndReadback(t *testing.T) {
	fixture := newFakeResourceStore(t)
	fixture.registry = metadata.NewRegistry()
	control := seedControlOwnedGraph(t, fixture, nil, "control-fixture")
	mutator := store.DefaultMutator()
	agent, err := mutator.CreateAgent(&fixture.registry, control.window.Metadata.UID, metadata.CreateAgentOptions{
		Name: "worker-before", Provider: "claude", OperationID: "seed-agent",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = mutator.AttachAgentPane(&fixture.registry, agent.Metadata.UID, metadata.BootstrapPane{Name: "worker-pane"}, "seed-pane"); err != nil {
		t.Fatal(err)
	}
	_, _, client := renameState(t, fixture.registry)
	before, _, err := client.PrepareRegistrySnapshot(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Rename(t.Context(), core.RenameRequest{
		Kind: core.KindAgent, Ref: "uid:" + agent.Metadata.UID, Name: "worker-after",
	})
	if err != nil || !result.Committed {
		t.Fatalf("rename = %+v / %v", result, err)
	}
	readback, cache, err := client.PrepareRegistrySnapshot(t.Context(), before)
	if err != nil || cache.Reused || readback == before {
		t.Fatalf("rename must refresh prepared read: %+v / %v", cache, err)
	}
	old, fresh := before.Snapshot(), readback.Snapshot()
	if len(old.Agents) != 1 || old.Agents[0].Metadata.Name != "worker-before" ||
		len(fresh.Agents) != 1 || fresh.Agents[0].Metadata.Name != "worker-after" || fresh.Agents[0].Metadata.UID != agent.Metadata.UID ||
		fresh.Agents[0].Metadata.OwnerRef == nil || fresh.Agents[0].Metadata.OwnerRef.UID != control.window.Metadata.UID ||
		fresh.Agents[0].Status.PaneRef == "" || fresh.Agents[0].Status.PaneRef != old.Agents[0].Status.PaneRef {
		t.Fatalf("rename changed identity or left stale data: before=%+v after=%+v", old.Agents, fresh.Agents)
	}
	if len(fresh.ControlSessions) != 1 || fresh.ControlSessions[0].Spec.Session != "control-fixture" ||
		len(fresh.Windows) != 1 || fresh.Windows[0].Metadata.OwnerRef == nil ||
		fresh.Windows[0].Metadata.OwnerRef.Kind != core.KindControlSession ||
		fresh.Windows[0].Metadata.OwnerRef.UID != fresh.ControlSessions[0].Metadata.UID {
		t.Fatalf("control scope lost: windows=%+v sessions=%+v", fresh.Windows, fresh.ControlSessions)
	}
}
