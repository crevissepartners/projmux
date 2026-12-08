package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/testutil/liveguard"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func isolateBoundaryTmux(t *testing.T) string {
	t.Helper()
	liveguard.RequireActive(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(key, t.TempDir())
	}
	for _, key := range []string{"TMUX", "TMUX_PANE", runtimeMutationAnchorPaneEnv} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestNamedWindowConflictBeforeRuntimeCreation(t *testing.T) {
	home := isolateBoundaryTmux(t)
	socket, run := sdkCreateSocket(t)
	if !filepath.IsAbs(socket) {
		t.Fatalf("fixture must use an absolute socket path: %q", socket)
	}
	absent := filepath.Join(filepath.Dir(socket), "absent")
	config := t.TempDir()
	reg := resourceFixtureRegistry(t)
	project, _ := reg.Project("prj-beta")
	project.Spec.Root = t.TempDir()
	sdkState, _, _ := renameState(t, reg)
	cliState, _, _ := renameState(t, reg)
	sdkBefore, cliBefore := projectRegistryBytes(t, sdkState), projectRegistryBytes(t, cliState)
	client, err := projmux.NewClient(projmux.Options{StateDir: sdkState, HomeDir: home, ConfigDir: config, SocketPath: socket, DefaultShell: "/bin/sh", ProjmuxExecutable: "/bin/sh"})
	if err != nil {
		t.Fatal(err)
	}
	const ref = "uid:prj-beta"
	refuse := func(req core.CreateWindowRequest, want projmux.Code) string {
		t.Helper()
		got, err := client.CreateWindow(context.Background(), req)
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != want || got.Window.Metadata.UID != "" || got.PaneID != "" {
			t.Fatalf("CreateWindow(%+v): result=%+v err=%v, want %s without a result", req, got, err, want)
		}
		if projectRegistryBytes(t, sdkState) != sdkBefore {
			t.Fatal("SDK refusal rewrote Registry")
		}
		return refusal.Error()
	}
	const name = "main"
	unnamed := refuse(core.CreateWindowRequest{Project: ref, SocketPath: absent}, projmux.CodeCreateRouteRefused)
	named := refuse(core.CreateWindowRequest{Project: ref, SocketPath: absent, Name: name}, projmux.CodeCreateRouteRefused)
	if named != unnamed || !strings.Contains(named, absent) {
		t.Fatalf("absent route refusal: named=%q unnamed=%q", named, unnamed)
	}
	if _, err := os.Stat(absent); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refusal created a server on the absent route: %v", err)
	}

	const format = "#{session_name}|#{window_id}|#{window_name}|#{pane_id}"
	before := run("list-panes", "-a", "-F", format)
	if run("list-sessions", "-F", "#{session_name}") != "control" {
		t.Fatal("fixture should contain only the unrelated session")
	}
	named = refuse(core.CreateWindowRequest{Project: ref, Name: name}, projmux.CodeResourceNameConflict)
	if got := run("list-panes", "-a", "-F", format); got != before {
		t.Fatalf("SDK conflict changed tmux: %q -> %q", before, got)
	}
	out, cliErr := sdkCreateCLI(t, cliState, config, socket, "/bin/sh", "window", "--project", ref, "--name", name)
	var usage *UsageError
	if !errors.As(cliErr, &usage) || cliErr.Error() != named || out != "" {
		t.Fatalf("CLI=%v output=%q, SDK=%q; want the same name conflict", cliErr, out, named)
	}
	if projectRegistryBytes(t, cliState) != cliBefore || run("list-panes", "-a", "-F", format) != before {
		t.Fatal("CLI conflict changed the Registry or unrelated session")
	}
}
