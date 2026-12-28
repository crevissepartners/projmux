package projmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/internal/integrations/tmuxopts"
	runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/testutil/liveguard"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// socketNameServers is a private TMUX_TMPDIR, so that every tmux name used by a
// test resolves inside it. The test itself addresses its servers by path only.
type socketNameServers struct{ dir string }

func (s socketNameServers) path(name string) string {
	return filepath.Join(s.dir, fmt.Sprintf("tmux-%d", os.Getuid()), name)
}

func (s socketNameServers) run(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := (tmux.ExecRunner{}).Run(context.Background(), "tmux", append([]string{"-S", s.path(name)}, args...)...)
	if err != nil {
		t.Fatalf("fixture tmux %s %v: %v %s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// paneUIDs lists each live Pane of one server as `%N uid`.
func (s socketNameServers) paneUIDs(t *testing.T, name string) []string {
	t.Helper()
	return strings.Split(s.run(t, name, "list-panes", "-a", "-F", "#{pane_id} #{"+tmuxopts.PaneUID+"}"), "\n")
}

func (s socketNameServers) has(t *testing.T, name, paneUID string) bool {
	t.Helper()
	return slices.ContainsFunc(s.paneUIDs(t, name), func(row string) bool { return strings.HasSuffix(row, " "+paneUID) })
}

// socketNameFixture is a Client whose Options.SocketPath is server "alpha", one
// Offline Claude Agent, and the named servers running.
func socketNameFixture(t *testing.T, names ...string) (*Client, string, socketNameServers) {
	t.Helper()
	liveguard.RequireActive(t)
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Fatal("fixture requires tmux:", err)
	}
	root := t.TempDir()
	home, bin, workspace := filepath.Join(root, "home"), filepath.Join(root, "home", "bin"), filepath.Join(root, "workspace")
	// Unix socket paths must stay short even under CI's long TMPDIR.
	dir, err := os.MkdirTemp("/tmp", "pmx-sn-")
	if err != nil {
		t.Fatal(err)
	}
	servers := socketNameServers{dir: dir}
	for _, path := range []string{bin, workspace, filepath.Dir(servers.path("x"))} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"projmux", "claude"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexec /bin/sh\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMUX_TMPDIR", dir)
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Cleanup(func() {
		sockets, _ := filepath.Glob(servers.path("*"))
		for _, socket := range sockets {
			_, _ = (tmux.ExecRunner{}).Run(context.Background(), "tmux", "-S", socket, "kill-server")
		}
		_ = os.RemoveAll(dir)
	})
	for _, name := range names {
		servers.run(t, name, "-f", "/dev/null", "new-session", "-d", "-s", "control", "-n", "control", "/bin/sh")
		servers.run(t, name, "set-option", "-g", tmuxopts.AppGlobal, "1")
		servers.run(t, name, "set-option", "-g", runtime.RuntimeMutationSocketNameOption, name)
	}
	c, err := NewClient(Options{HomeDir: home, ConfigDir: filepath.Join(root, "config"), StateDir: filepath.Join(root, "state"),
		SocketPath: servers.path("alpha"), DefaultShell: "/bin/sh", ProjmuxExecutable: filepath.Join(bin, "projmux")})
	if err != nil {
		t.Fatal(err)
	}
	c.agentEnvironment = map[string]string{"PATH": bin + ":/usr/bin:/bin"}
	project, err := c.CreateProject(context.Background(), core.CreateProjectRequest{Root: workspace, Name: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	var uid string
	if _, err := store.NewStore(store.PathFor(c.paths.StateDir)).Update(func(reg *metadata.Registry) error {
		mut := store.DefaultMutator()
		window := reg.WindowsOf(project.Project.Metadata.UID)[0].Metadata.UID
		agent, err := mut.CreateAgent(reg, window, metadata.CreateAgentOptions{Name: "worker", Provider: "claude", Workspace: metadata.AgentWorkspace{CWD: workspace}})
		if err != nil {
			return err
		}
		uid = agent.Metadata.UID
		row, _ := reg.Agent(uid)
		row.Status.Phase = metadata.PhaseOffline
		_, _, err = mut.RecordAgentSessionRef(reg, uid, metadata.AgentSessionObservation{Provider: "claude", SessionID: "11111111-2222-4333-8444-555555555555"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return c, uid, servers
}

// A relaunch and a delete that name a socket act on that server alone. The
// Client's own server also runs and holds a Pane that mirrors the very uid the
// operations stop, so a request that reached it would close that Pane.
func TestRelaunchAndDeleteBySocketNameStayOnThatServer(t *testing.T) {
	c, uid, servers := socketNameFixture(t, "alpha", "beta")
	ctx := context.Background()
	decoy := func(paneUID string) []string {
		servers.run(t, "alpha", "set-option", "-p", "-t", "control", tmuxopts.PaneUID, paneUID)
		return servers.paneUIDs(t, "alpha")
	}

	resumed, err := c.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: "uid:" + uid, SocketName: "beta"})
	if err != nil || resumed.Outcome != "resumed" || !servers.has(t, "beta", resumed.NewPaneUID) || servers.has(t, "alpha", resumed.NewPaneUID) {
		t.Fatalf("Offline relaunch by name: outcome=%q pane=%q err=%v", resumed.Outcome, resumed.NewPaneUID, err)
	}

	before := decoy(resumed.NewPaneUID)
	restarted, err := c.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: "uid:" + uid, SocketName: " beta ", Model: "opus", Confirm: true})
	if err != nil || restarted.Outcome != "restarted" || restarted.PaneUID != resumed.NewPaneUID || !restarted.Stop.Committed {
		t.Fatalf("Running relaunch by name: outcome=%q err=%v", restarted.Outcome, err)
	}
	if servers.has(t, "beta", resumed.NewPaneUID) || !servers.has(t, "beta", restarted.NewPaneUID) {
		t.Fatalf("beta panes after the restart: %v", servers.paneUIDs(t, "beta"))
	}
	if after := servers.paneUIDs(t, "alpha"); !slices.Equal(before, after) {
		t.Fatalf("the restart changed the other server: %v, was %v", after, before)
	}

	before = decoy(restarted.NewPaneUID)
	deleted, err := c.Delete(ctx, core.DeleteRequest{Kind: core.KindAgent, Ref: "uid:" + uid, SocketName: "beta", Confirm: true})
	if err != nil || !deleted.Committed || servers.has(t, "beta", restarted.NewPaneUID) {
		t.Fatalf("delete by name: committed=%t err=%v", deleted.Committed, err)
	}
	if after := servers.paneUIDs(t, "alpha"); !slices.Equal(before, after) {
		t.Fatalf("the delete changed the other server: %v, was %v", after, before)
	}
}

// A name no server answers to is refused before anything changes, and never
// falls back to the Client's own server.
func TestRelaunchBySocketNameRefusals(t *testing.T) {
	c, uid, servers := socketNameFixture(t, "alpha")
	path := store.PathFor(c.paths.StateDir)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	before := servers.paneUIDs(t, "alpha")
	for _, tc := range []struct {
		req  core.RelaunchAgentRequest
		code Code
	}{
		{core.RelaunchAgentRequest{SocketName: "absent"}, CodeRuntimeServerUnavailable},
		{core.RelaunchAgentRequest{SocketName: "alpha", SocketPath: servers.path("alpha")}, CodeRuntimeRequestInvalid},
	} {
		tc.req.Ref = "uid:" + uid
		_, err := c.RelaunchAgent(context.Background(), tc.req)
		var refusal *Refusal
		if !errors.As(err, &refusal) || refusal.Code != tc.code {
			t.Errorf("%+v: %v, want %s", tc.req, err, tc.code)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(raw) || !slices.Equal(before, servers.paneUIDs(t, "alpha")) {
		t.Fatalf("a refused relaunch changed the Registry or a server: %v", err)
	}
	// A dry run plans without asking any server.
	if out, err := c.RelaunchAgent(context.Background(), core.RelaunchAgentRequest{Ref: "uid:" + uid, SocketName: "absent", DryRun: true}); err != nil || out.Outcome != "would-resume" {
		t.Fatalf("dry run: %q %v", out.Outcome, err)
	}
}

// A resume that fails on a named server says how to retry there: a CLI resume
// would start the Agent on another server.
func TestRelaunchBySocketNameFailedResumeNamesTheServer(t *testing.T) {
	c, uid, servers := socketNameFixture(t, "alpha", "beta")
	ctx := context.Background()
	if _, err := c.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: "uid:" + uid, SocketName: "beta"}); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("injected session read failure")
	out, err := c.relaunchAgent(ctx, core.RelaunchAgentRequest{Ref: "uid:" + uid, SocketName: "beta", Model: "opus", Confirm: true},
		&failAfterKillRunner{cause: cause})
	if !errors.Is(err, cause) || out.Outcome != "resume-failed" || !out.Stop.Committed || out.Recovery != "" {
		t.Fatalf("outcome=%q committed=%t recovery=%q err=%v", out.Outcome, out.Stop.Committed, out.Recovery, err)
	}
	for _, text := range []string{err.Error(), strings.Join(out.Notices, "\n")} {
		if strings.Contains(text, "projmux agent") || !strings.Contains(text, "uid:"+uid) || !strings.Contains(text, `"beta" (`+servers.path("beta")+")") {
			t.Fatalf("retry guidance: %q", text)
		}
	}
	// The retry it names works, on that server.
	again, err := c.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: "uid:" + uid, SocketName: "beta", Model: "opus"})
	if err != nil || !servers.has(t, "beta", again.NewPaneUID) {
		t.Fatalf("retry: %q %v", again.Outcome, err)
	}
}

// failAfterKillRunner is the real runner until the Agent Pane is closed; then
// session lists fail.
type failAfterKillRunner struct {
	killed bool
	cause  error
}

func (r *failAfterKillRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if r.killed && slices.Contains(args, "list-sessions") {
		return nil, r.cause
	}
	r.killed = r.killed || slices.Contains(args, "kill-pane")
	return tmux.ExecRunner{}.Run(ctx, name, args...)
}

// The app socket's name with no server on it starts that server for an Offline
// Agent, as a request with no socket at all does.
func TestRelaunchByAppSocketNameStartsTheAppServer(t *testing.T) {
	c, uid, servers := socketNameFixture(t)
	if err := os.MkdirAll(c.paths.ConfigDir, 0700); err != nil {
		t.Fatal(err)
	}
	config := "set -g " + tmuxopts.AppGlobal + " 1\nset -g " + runtime.RuntimeMutationSocketNameOption + " " + DefaultAppSocketName + "\n"
	if err := os.WriteFile(filepath.Join(c.paths.ConfigDir, "tmux.conf"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := c.RelaunchAgent(context.Background(), core.RelaunchAgentRequest{Ref: "uid:" + uid, SocketName: DefaultAppSocketName})
	if err != nil || out.Outcome != "resumed" || !servers.has(t, DefaultAppSocketName, out.NewPaneUID) {
		t.Fatalf("outcome=%q err=%v cause=%v", out.Outcome, err, errors.Unwrap(err))
	}
	if _, err := os.Stat(servers.path("alpha")); !os.IsNotExist(err) {
		t.Fatalf("the Client's own server was started: %v", err)
	}
}

// relaunchNamedSocket gives a Running Agent no fallback, and the recovery names
// the socket on the one command that takes it.
func TestRelaunchSocketNameResolutionAndRecovery(t *testing.T) {
	socketNameFixture(t)
	ctx := context.Background()
	if path, err := relaunchNamedSocket(ctx, tmux.ExecRunner{}, DefaultAppSocketName, false); path != "" || err != nil {
		t.Fatalf("Offline on an absent app server: %q %v", path, err)
	}
	for _, name := range []string{DefaultAppSocketName, "other"} {
		var refusal *Refusal
		if _, err := relaunchNamedSocket(ctx, tmux.ExecRunner{}, name, true); !errors.As(err, &refusal) || refusal.Code != CodeRuntimeServerUnavailable {
			t.Fatalf("Running on an absent %s server: %v", name, err)
		}
	}
	plan := runtime.AgentResumePlan{ProjectUID: "project", WindowUID: "window"}
	for _, tc := range []struct {
		req  core.RelaunchAgentRequest
		want bool
	}{
		{core.RelaunchAgentRequest{SocketName: "beta"}, false},
		{core.RelaunchAgentRequest{SocketName: "beta", Reset: []string{"model"}}, true},
	} {
		if got := relaunchRecovery(tc.req, "agent", plan, false); strings.HasSuffix(got, " --socket "+runtime.ShellQuote("beta")) != tc.want {
			t.Errorf("recovery %q, want --socket %t", got, tc.want)
		}
	}
}
