package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/tmuxopts"
)

// TestDeleteHintIsTypeableForAnySocket reads the commands a refused delete
// names and types them as they are into a shell, against a real tmux server
// whose socket holds characters the shell would split on or expand.
func TestDeleteHintIsTypeableForAnySocket(t *testing.T) {
	personaAppSocketGuard(t)
	relaunchProviderFence(t)
	tmuxPath := requireRealTmux(t)
	binary := sdkCreateBinary(t)
	home := sdkAgentHome(t)
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	t.Setenv("PATH", filepath.Dir(binary)+string(os.PathListSeparator)+os.Getenv("PATH"))

	for _, test := range []struct {
		name, flag, socket string
		quoted             bool
	}{
		{name: "plain path", flag: "--socket-path", socket: "plain"},
		{name: "path with a space", flag: "--socket-path", socket: "my sockets", quoted: true},
		{name: "path with a quote and a variable", flag: "--socket-path", socket: "it's $HOME", quoted: true},
		{name: "path with shell operators", flag: "--socket-path", socket: "a;b&c|d*(e)`f`\"g\"\\h", quoted: true},
		{name: "plain name", flag: "--socket", socket: "hint-plain"},
		{name: "name with a space", flag: "--socket", socket: "hint it's $x", quoted: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := personaAppNewFixture(t, binary, home, "", metadata.PhaseOffline)
			agent, ok := personaAppRegistry(t, f.state).Agent(f.uid)
			if !ok {
				t.Fatalf("missing Agent %s", f.uid)
			}
			value, route, marker := test.socket, "-L", test.socket
			if test.flag == "--socket-path" {
				base, err := os.MkdirTemp(os.Getenv("TMUX_TMPDIR"), "hint-")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.RemoveAll(base) })
				dir := filepath.Join(base, test.socket)
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				value, route, marker = filepath.Join(dir, "s"), "-S", "projmux"
			}
			run := func(args ...string) string {
				t.Helper()
				out, err := exec.Command(tmuxPath, append([]string{route, value}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("tmux %v: %v %s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			run("-f", "/dev/null", "new-session", "-d", "-s", "control", "-n", "control", "/bin/sh")
			socketPath := run("display-message", "-p", "#{socket_path}")
			t.Cleanup(func() {
				sdkCreateKillServer(t, socketPath)
				_ = os.Remove(socketPath)
			})
			run("set-option", "-g", tmuxopts.AppGlobal, "1")
			run("set-option", "-g", runtimeMutationSocketNameOption, marker)

			out, err := exec.Command(binary, "delete", "agent", agent.Metadata.Name, test.flag, value, "--dry-run").CombinedOutput()
			if err == nil {
				t.Fatalf("a delete by name was not refused: %s", out)
			}
			_, rest, okRun := strings.Cut(string(out), "run `")
			dryRun, rest, okThen := strings.Cut(rest, "`, then `")
			confirm, _, okYes := strings.Cut(rest, " --yes`")
			if !okRun || !okThen || !okYes {
				t.Fatalf("the refusal names no commands: %s", out)
			}
			confirm += " --yes"
			t.Logf("named: %s", confirm)
			if !test.quoted && !strings.HasSuffix(confirm, " "+test.flag+" "+value+" --yes") {
				t.Fatalf("a plain socket is not spelled as it is: %s", confirm)
			}

			if out, err := exec.Command("/bin/sh", "-c", dryRun).CombinedOutput(); err != nil || !strings.Contains(string(out), "dry-run: nothing was deleted") {
				t.Fatalf("the CLI refused %s: %v\n%s", dryRun, err, out)
			}
			if out, err := exec.Command("/bin/sh", "-c", confirm).CombinedOutput(); err != nil {
				t.Fatalf("the CLI refused %s: %v\n%s", confirm, err, out)
			}
			if _, ok := personaAppRegistry(t, f.state).Agent(f.uid); ok {
				t.Fatalf("%s left the Agent in the Registry", confirm)
			}
		})
	}
}
