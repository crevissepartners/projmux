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

// The recovery command of a failed SDK persona change is typed as it is into
// the product CLI, outside tmux. A change on a tmux socket path has no such
// command: the CLI resumes on the server it runs in, so the notice names the
// SDK retry instead.
func TestAgentPersonaSDKRecoveryCommandRunsInTheCLI(t *testing.T) {
	personaAppSocketGuard(t)
	relaunchProviderFence(t)
	requireRealTmux(t)
	binary := sdkCreateBinary(t)
	home := sdkAgentHome(t)
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	t.Setenv("PATH", filepath.Dir(binary)+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Cleanup(func() { personaAppKillServers(t) })

	// typeRecovery runs the command in a shell and checks the Agent it leaves.
	typeRecovery := func(t *testing.T, f personaAppFixture, action, recovery string) {
		t.Helper()
		if raw, err := exec.CommandContext(context.Background(), "/bin/sh", "-c", recovery).CombinedOutput(); err != nil {
			t.Fatalf("the CLI refused %q: %v\n%s", recovery, err, raw)
		}
		waitSDKResumeBirth(t, f.state, f.uid)
		a, _ := personaAppRegistry(t, f.state).Agent(f.uid)
		if a.Status.Phase != metadata.PhaseRunning || (metadata.PersonaAnnotationsOf(*a).Persona == "reviewer") != (action == "attach") {
			t.Fatalf("after %q: phase=%s annotations=%v", recovery, a.Status.Phase, a.Metadata.Annotations)
		}
	}
	wantSocketRetry := func(t *testing.T, f personaAppFixture, action, socket string, out core.AgentPersonaResult, err error) {
		t.Helper()
		notices := strings.Join(out.Notices, "\n")
		method := map[string]string{"attach": "AttachAgentPersona", "detach": "DetachAgentPersona"}[action]
		if out.Recovery != "" || !strings.Contains(notices, socket) || !strings.Contains(notices, "uid:"+f.uid) || !strings.Contains(notices, method) || strings.Contains(notices+err.Error(), "projmux agent") {
			t.Fatalf("recovery=%q notices=%q err=%v", out.Recovery, out.Notices, err)
		}
	}

	for _, action := range []string{"attach", "detach"} {
		t.Run("resume failed/app socket/"+action, func(t *testing.T) {
			personaAppKillServers(t)
			f := personaAppNewFixture(t, binary, home, "", metadata.PhaseOffline)
			// Without a tmux.conf the app server cannot start as the app's.
			conf := filepath.Join(f.config, "tmux.conf")
			if err := os.Rename(conf, conf+".off"); err != nil {
				t.Fatal(err)
			}
			out, err := personaAppSDK(f, action, "", false)
			if err == nil {
				t.Fatalf("the resume did not fail: %+v", out)
			}
			t.Logf("recovery=%q err=%v", out.Recovery, err)
			personaAppKillServers(t)
			if err := os.Rename(conf+".off", conf); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(out.Recovery, "projmux agent resume uid:"+f.uid) {
				t.Fatalf("recovery=%q", out.Recovery)
			}
			typeRecovery(t, f, action, out.Recovery)
		})
		for _, where := range []string{"request", "options"} {
			t.Run("resume failed/socket path/"+where+"/"+action, func(t *testing.T) {
				personaAppKillServers(t)
				// A server that carries no app marker refuses the resume.
				socket, run := sdkCreateSocket(t)
				run("set-option", "-gu", tmuxopts.AppGlobal)
				run("set-option", "-gu", runtimeMutationSocketNameOption)
				optionsSocket, requestSocket := "", socket
				if where == "options" {
					optionsSocket, requestSocket = socket, ""
				}
				f := personaAppNewFixture(t, binary, home, optionsSocket, metadata.PhaseOffline)
				out, err := personaAppSDK(f, action, requestSocket, false)
				if err == nil {
					t.Fatalf("the resume did not fail: %+v", out)
				}
				t.Logf("recovery=%q notices=%q err=%v", out.Recovery, out.Notices, err)
				if out.Recovery != "" {
					typeRecovery(t, f, action, out.Recovery)
				}
				wantSocketRetry(t, f, action, socket, out, err)
			})
		}
		for _, path := range []bool{false, true} {
			name := "stop unknown/app socket/"
			if path {
				name = "stop unknown/socket path/"
			}
			t.Run(name+action, func(t *testing.T) {
				personaAppKillServers(t)
				f := personaAppNewFixture(t, binary, home, "", metadata.PhaseOffline)
				socket := ""
				if path {
					socket, _ = sdkCreateSocket(t)
				} else {
					personaAppStartServer(t)
				}
				if _, err := f.client.ResumeAgent(context.Background(), core.ResumeAgentRequest{Ref: "uid:" + f.uid, SocketPath: socket}); err != nil {
					t.Fatal(err)
				}
				waitSDKResumeBirth(t, f.state, f.uid)
				if action == "detach" {
					if _, err := personaAppSDK(f, "attach", socket, false); err != nil {
						t.Fatal(err)
					}
					waitSDKResumeBirth(t, f.state, f.uid)
				}
				before, _ := personaAppRegistry(t, f.state).Agent(f.uid)

				fixTmux := personaBreakTmuxAtKill(t)
				out, err := personaAppSDK(f, action, socket, false)
				fixTmux()
				var refusal *projmux.Refusal
				if !errors.As(err, &refusal) || !strings.Contains(err.Error(), "could not be observed") {
					t.Fatalf("the stop was not unknown: %+v %v", out, err)
				}
				t.Logf("recovery=%q notices=%q err=%v", out.Recovery, out.Notices, err)
				if path {
					wantSocketRetry(t, f, action, socket, out, err)
					return
				}
				typeRecovery(t, f, action, out.Recovery)
				if after, _ := personaAppRegistry(t, f.state).Agent(f.uid); after.Status.PaneRef == before.Status.PaneRef {
					t.Fatalf("%q did not restart the Agent", out.Recovery)
				}
			})
		}
	}
}

// personaBreakTmuxAtKill makes tmux fail from the first kill on, until the
// returned func runs: the stop fails and its Pane cannot be observed.
func personaBreakTmuxAtKill(t *testing.T) func() {
	t.Helper()
	dir, tmuxPath := t.TempDir(), requireRealTmux(t)
	down := filepath.Join(dir, "down")
	script := "#!/bin/sh\ncase \" $* \" in *' kill-'*) : >" + shellQuote(down) + ";; esac\n" +
		"[ -e " + shellQuote(down) + " ] && { echo 'fixture tmux is down' >&2; exit 1; }\nexec " + shellQuote(tmuxPath) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+path)
	return func() {
		if _, err := os.Stat(down); err != nil {
			t.Fatalf("the change never reached a kill: %v", err)
		}
		t.Setenv("PATH", path)
	}
}
