package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/tmuxopts"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// The recovery command of a failed SDK relaunch is typed as it is into the
// product CLI. A relaunch on a tmux socket has no such command: the CLI resumes
// on the server it runs in, so the notice names the SDK retry instead.
func TestRelaunchAgentSDKRecoveryCommandRunsInTheCLI(t *testing.T) {
	relaunchProviderFence(t)
	requireRealTmux(t)
	binary := sdkCreateBinary(t)
	none := ""
	for _, tc := range []struct {
		name    string
		req     core.RelaunchAgentRequest
		command string
	}{
		{name: "plain", command: "projmux agent resume "},
		{name: "model and effort", req: core.RelaunchAgentRequest{Model: "sonnet", Effort: "high"}, command: "projmux agent resume "},
		{name: "layers", req: core.RelaunchAgentRequest{Profile: &none, Instructions: &none, Reset: []string{"model", "effort"}}, command: "projmux agent relaunch "},
		{name: "socket path", req: core.RelaunchAgentRequest{Model: "sonnet", SocketPath: "set below"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			home, root := sdkAgentHome(t), t.TempDir()
			state, config := filepath.Join(t.TempDir(), "projmux"), filepath.Join(t.TempDir(), "projmux")
			t.Setenv("XDG_STATE_HOME", filepath.Dir(state))
			t.Setenv("XDG_CONFIG_HOME", filepath.Dir(config))
			t.Setenv("TMUX", "")
			t.Setenv("TMUX_PANE", "")
			t.Setenv("PATH", filepath.Dir(binary)+string(os.PathListSeparator)+os.Getenv("PATH"))
			// Unix socket paths must stay short even under CI's long TMPDIR.
			sockets, err := os.MkdirTemp("/tmp", "pmx-rr-")
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("TMUX_TMPDIR", sockets)
			t.Cleanup(func() {
				found, _ := filepath.Glob(filepath.Join(sockets, "tmux-*", "*"))
				for _, socket := range found {
					sdkCreateKillServer(t, socket)
				}
				_ = os.RemoveAll(sockets)
			})
			client, err := projmux.NewClient(projmux.Options{StateDir: state, ConfigDir: config, HomeDir: home, DefaultShell: "/bin/sh", ProjmuxExecutable: binary})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.CreateProject(ctx, core.CreateProjectRequest{Root: root, Name: "sample"}); err != nil {
				t.Fatal(err)
			}
			uid := seedSDKResumeAgent(t, state, projectRegistry(t, state).Windows[0].Metadata.UID, "claude", root, metadata.PhaseOffline)
			if tc.req.SocketPath != "" {
				// A server that carries no app marker refuses the resume.
				var run func(...string) string
				tc.req.SocketPath, run = sdkCreateSocket(t)
				run("set-option", "-gu", tmuxopts.AppGlobal)
				run("set-option", "-gu", runtimeMutationSocketNameOption)
			}

			// Without a tmux.conf the app server cannot start as the app's.
			tc.req.Ref = "uid:" + uid
			out, err := client.RelaunchAgent(ctx, tc.req)
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || refusal.Code != projmux.CodeRelaunchExecutionFailed || out.Outcome != "resume-failed" {
				t.Fatalf("the relaunch did not fail its resume: outcome=%q err=%v", out.Outcome, err)
			}
			t.Logf("recovery=%q notices=%q cause=%v", out.Recovery, out.Notices, errors.Unwrap(err))

			if err := os.MkdirAll(config, 0o700); err != nil {
				t.Fatal(err)
			}
			conf := "set -g " + tmuxopts.AppGlobal + " 1\nset -g " + runtimeMutationSocketNameOption + " " + defaultAppSocket + "\n"
			if err := os.WriteFile(filepath.Join(config, "tmux.conf"), []byte(conf), 0o600); err != nil {
				t.Fatal(err)
			}
			if out.Recovery != "" {
				if raw, err := exec.CommandContext(ctx, "/bin/sh", "-c", out.Recovery).CombinedOutput(); err != nil {
					t.Fatalf("the CLI refused %q: %v\n%s", out.Recovery, err, raw)
				}
				waitSDKResumeBirth(t, state, uid)
			}
			if tc.command == "" {
				notices := strings.Join(out.Notices, "\n")
				if out.Recovery != "" || !strings.Contains(notices, tc.req.SocketPath) || !strings.Contains(notices, "uid:"+uid) || strings.Contains(notices+err.Error(), "projmux agent") {
					t.Fatalf("recovery=%q notices=%q err=%v", out.Recovery, out.Notices, err)
				}
				return
			}
			if !strings.HasPrefix(out.Recovery, tc.command) || !strings.HasSuffix(err.Error(), out.Recovery) {
				t.Fatalf("recovery=%q err=%v", out.Recovery, err)
			}
			reg := projectRegistry(t, state)
			agent, _ := reg.Agent(uid)
			if agent.Status.Phase != metadata.PhaseRunning || agent.Metadata.Annotations[metadata.AnnotationAgentModel] != tc.req.Model {
				t.Fatalf("after %q: phase=%s annotations=%v", out.Recovery, agent.Status.Phase, agent.Metadata.Annotations)
			}
		})
	}
}
