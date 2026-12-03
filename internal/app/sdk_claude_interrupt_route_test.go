package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	inttmux "github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// claudeRouteTmux is a shell tmux that answers the route proof and the Claude
// interrupt reads for the mode named in its mode file. It logs every argv with
// the TMUX_TMPDIR it received, and never starts or contacts a tmux server.
const claudeRouteTmux = `#!/bin/sh
dir=${0%/*}
mode=$(cat "$dir/mode")
printf '%s|%s\n' "$*" "${TMUX_TMPDIR-}" >>"$dir/log"
target=$2
shift 2
[ "$1" = -u ] && shift
if [ "$mode" = no-server ]; then
	printf '%s\n' 'error connecting to /fake/default (No such file or directory)' >&2
	exit 1
fi
case "$1" in
display-message)
	case "$*" in
	*' -t '*) printf '%s\n' '%7\037pan-alpha-codex\0370' ;;
	*'#{socket_path}')
		if [ "$mode" = probe-failure ]; then
			printf '%s\n' 'protocol version mismatch' >&2
			exit 1
		fi
		if [ "$mode" = socket-changed ] && [ "$target" = renamed ]; then
			printf '%s\n' /fake/other
		else
			printf '%s\n' /fake/default
		fi
		;;
	*'#{pid}')
		if [ "$mode" = pid-unreadable ]; then printf '\n'; else printf '%s\n' 4242; fi
		;;
	esac
	;;
show-options)
	case "$3" in
	@projmux_app) if [ "$mode" != not-app-owned ]; then printf '%s\n' 1; fi ;;
	@projmux_socket_name) if [ "$mode" != no-marker ]; then printf '%s\n' renamed; fi ;;
	esac
	;;
list-panes) printf '%s\n' 'pan-alpha-codex\037%7' ;;
send-keys) ;;
*) exit 1 ;;
esac
`

type claudeRouteFixture struct {
	root, tools string
}

func newClaudeRouteFixture(t *testing.T) claudeRouteFixture {
	t.Helper()
	root := t.TempDir()
	f := claudeRouteFixture{root: root, tools: filepath.Join(root, "tools")}
	if err := os.Mkdir(f.tools, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.tools, "tmux"), []byte(claudeRouteTmux), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", f.tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TMUX_TMPDIR", filepath.Join(root, "captured"))
	return f
}

func (f claudeRouteFixture) mode(t *testing.T, mode string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.tools, "mode"), []byte(mode), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.tools, "log"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f claudeRouteFixture) log(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.tools, "log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// cli is the command with its production route and runner, outside tmux.
func (f claudeRouteFixture) cli(t *testing.T) (*agentCommand, *fakeResourceStore, string) {
	t.Helper()
	cmd, resources, _, _ := claudeTurnFixture(t)
	for i := range resources.registry.Agents {
		if resources.registry.Agents[i].Metadata.UID == "agt-alpha-codex" {
			resources.registry.Agents[i].Status.Interaction.ObservedAt = time.Now()
		}
	}
	cmd.now = time.Now
	state := t.TempDir()
	cmd.controlPaths = func() (config.Paths, error) { return config.Paths{StateDir: state}, nil }
	cmd.controlRoute = func(ctx context.Context) (runtimeMutationRoute, error) {
		return resolveExactObjectRuntimeMutationRoute(ctx, inttmux.ExecRunner{}, func(string) string { return "" })
	}
	cmd.controlRunner = inttmux.ExecRunner{}
	return cmd, resources, filepath.Join(state, claudeTurnInterruptAuditName)
}

// sdk is a Client over its own copy of the command's Registry.
func (f claudeRouteFixture) sdk(t *testing.T, resources *fakeResourceStore, socketPath string) (*projmux.Client, string) {
	t.Helper()
	state := t.TempDir()
	reg := resources.registry.Clone()
	if _, err := store.NewStore(store.PathFor(state)).Update(func(r *coremetadata.Registry) error { *r = reg; return nil }); err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{ConfigDir: filepath.Join(f.root, "config"), StateDir: state, HomeDir: f.root, SocketPath: socketPath})
	if err != nil {
		t.Fatal(err)
	}
	return client, filepath.Join(state, claudeTurnInterruptAuditName)
}

func claudeRouteAuditResults(t *testing.T, path string) string {
	t.Helper()
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return ""
	}
	var results []string
	for _, entry := range claudeTurnAudit(t, path) {
		results = append(results, entry.Result)
	}
	return strings.Join(results, ",")
}

func claudeRouteInterrupt(client *projmux.Client) (core.TurnResult, error) {
	return client.InterruptTurn(context.Background(), core.TurnRequest{Ref: "uid:agt-alpha-codex", Via: operatorTestClient})
}

func TestSDKClaudeInterruptRouteEqualsCLI(t *testing.T) {
	const head = "claude turn interrupt unavailable: "
	const route = head + "resolve exact tmux socket: runtime mutation route: "
	for _, test := range []struct{ mode, want, audit string }{
		{"no-server", head + "read live Pane: metadata: list panes: tmux -L projmux list-panes", ""},
		{"probe-failure", route + "probe default logical socket: tmux -L projmux display-message", ""},
		{"not-app-owned", route + "default logical socket is not app-owned", ""},
		{"no-marker", head + "resolve exact tmux socket: ", ""},
		{"socket-changed", route + `canonical -L renamed resolves to "/fake/other", default invocation is "/fake/default"`, ""},
		{"pid-unreadable", route + "default app server generation is unreadable", ""},
		{"success", "", "requested,delivered"},
	} {
		t.Run(test.mode, func(t *testing.T) {
			f := newClaudeRouteFixture(t)
			cmd, resources, cliAudit := f.cli(t)
			client, sdkAudit := f.sdk(t, resources, "")

			f.mode(t, test.mode)
			cliErr := cmd.runTurnInterrupt([]string{"interrupt", "uid:agt-alpha-codex", "--via", operatorTestClient}, io.Discard)
			cliLog := f.log(t)
			if test.want == "" && cliErr != nil || test.want != "" && (cliErr == nil || !strings.HasPrefix(cliErr.Error(), test.want)) {
				t.Fatalf("command control: err=%v want %q", cliErr, test.want)
			}

			f.mode(t, test.mode)
			out, sdkErr := claudeRouteInterrupt(client)
			if test.want == "" {
				if sdkErr != nil || !out.Accepted || out.Delivery != "sent" {
					t.Fatalf("SDK interrupt %+v err=%v", out, sdkErr)
				}
				if !strings.Contains(cliLog, "-L renamed -u send-keys -t %7 Escape|") {
					t.Fatalf("command control: no Esc on the marked socket:\n%s", cliLog)
				}
			} else {
				var refusal *projmux.Refusal
				if !errors.As(sdkErr, &refusal) || refusal.Code != projmux.CodeTurnControlUnavailable || refusal.AgentUID != "agt-alpha-codex" {
					t.Fatalf("SDK refusal %v", sdkErr)
				}
				if sdkErr.Error() != cliErr.Error() {
					t.Fatalf("refusal differs\nSDK: %s\nCLI: %s", sdkErr, cliErr)
				}
			}
			if got := f.log(t); got != cliLog {
				t.Fatalf("tmux calls differ\nSDK:\n%sCLI:\n%s", got, cliLog)
			}
			for name, path := range map[string]string{"CLI": cliAudit, "SDK": sdkAudit} {
				if got := claudeRouteAuditResults(t, path); got != test.audit {
					t.Fatalf("%s audit %q want %q", name, got, test.audit)
				}
			}
		})
	}
}

// An explicit SocketPath is the caller's exact server: no route proof is made
// and only the command error form is shared.
func TestSDKClaudeInterruptSocketPathSkipsRouteProof(t *testing.T) {
	f := newClaudeRouteFixture(t)
	_, resources, _ := f.cli(t)
	socket := filepath.Join(f.root, "explicit.sock")
	client, audit := f.sdk(t, resources, socket)
	f.mode(t, "not-app-owned")
	out, err := claudeRouteInterrupt(client)
	if err != nil || !out.Accepted {
		t.Fatalf("interrupt %+v %v", out, err)
	}
	if log := f.log(t); strings.Contains(log, "show-options") || strings.Contains(log, "-L ") || !strings.Contains(log, "-S "+socket+" -u send-keys") {
		t.Fatalf("explicit socket calls:\n%s", log)
	}
	if got := claudeRouteAuditResults(t, audit); got != "requested,delivered" {
		t.Fatalf("audit %q", got)
	}
	f.mode(t, "no-server")
	_, err = claudeRouteInterrupt(client)
	want := "claude turn interrupt unavailable: read live Pane: metadata: list panes: tmux -S " + socket + " list-panes "
	if err == nil || !strings.HasPrefix(err.Error(), want) || !strings.HasSuffix(err.Error(), ": exit status 1: error connecting to /fake/default (No such file or directory)") {
		t.Fatalf("refusal %v", err)
	}
}

func TestSDKClaudeInterruptCapturesTmuxTmpdir(t *testing.T) {
	f := newClaudeRouteFixture(t)
	_, resources, _ := f.cli(t)
	client, _ := f.sdk(t, resources, "")
	captured := os.Getenv("TMUX_TMPDIR")
	t.Setenv("TMUX_TMPDIR", filepath.Join(f.root, "later"))
	f.mode(t, "success")
	if _, err := claudeRouteInterrupt(client); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(f.log(t), "\n"), "\n")
	for _, line := range lines {
		if !strings.HasSuffix(line, "|"+captured) {
			t.Fatalf("tmux call without the captured TMUX_TMPDIR: %s", line)
		}
	}
	if !strings.Contains(lines[len(lines)-1], "send-keys") {
		t.Fatalf("calls %v", lines)
	}
}
