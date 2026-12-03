package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/core/resourcegraph"
	inttmux "github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/pkg/projmux"
)

// socketPathTmux is a shell tmux that answers a socket path read for the mode
// named in its mode file. It logs every argv with the TMUX_TMPDIR it received,
// and never starts or contacts a tmux server.
const socketPathTmux = `#!/bin/sh
dir=${0%/*}
mode=$(cat "$dir/mode")
printf '%s|%s\n' "$*" "${TMUX_TMPDIR-}" >>"$dir/log"
case "$mode" in
running) printf '%s\n' "/fake/$2" ;;
empty) printf '\n' ;;
*)
	printf '%s\n' "no server running on /fake/$2" >&2
	exit 1
	;;
esac
`

// newSocketPathFixture reuses the route fixture's mode and log files with the
// socket path tmux.
func newSocketPathFixture(t *testing.T) claudeRouteFixture {
	t.Helper()
	f := newClaudeRouteFixture(t)
	if err := os.WriteFile(filepath.Join(f.tools, "tmux"), []byte(socketPathTmux), 0o700); err != nil {
		t.Fatal(err)
	}
	return f
}

func socketPathClient(t *testing.T, f claudeRouteFixture, socketPath string) *projmux.Client {
	t.Helper()
	client, err := projmux.NewClient(projmux.Options{ConfigDir: filepath.Join(f.root, "config"), StateDir: filepath.Join(f.root, "state"), HomeDir: f.root, SocketPath: socketPath})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestSDKRuntimeSocketPathEqualsCLI(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct{ mode, name, socket, want string }{
		{mode: "running", socket: "projmux", want: "/fake/projmux"},
		{mode: "running", name: "other", socket: "other", want: "/fake/other"},
		{mode: "no-server", socket: "projmux"},
		{mode: "empty", socket: "projmux"},
	} {
		t.Run(test.mode+"/"+test.socket, func(t *testing.T) {
			f := newSocketPathFixture(t)
			client := socketPathClient(t, f, "")
			transport := resourcegraph.Transport{Kind: resourcegraph.TransportSocketName, Value: test.socket}

			f.mode(t, test.mode)
			cliPath, cliOK := newRuntimeDiagnosticsReader(inttmux.ExecRunner{}).socketPath(ctx, transport)
			cliLog := f.log(t)
			if cliPath != test.want || cliOK != (test.want != "") {
				t.Fatalf("command control: %q %t", cliPath, cliOK)
			}

			f.mode(t, test.mode)
			got, err := client.ReadRuntimeSocketPath(ctx, projmux.RuntimeSocketPathRequest{SocketName: test.name})
			if log := f.log(t); log != cliLog {
				t.Errorf("tmux calls differ\nSDK:\n%sCLI:\n%s", log, cliLog)
			}
			if test.want != "" {
				if err != nil || got != cliPath {
					t.Fatalf("SDK %q err=%v, CLI %q", got, err, cliPath)
				}
				return
			}
			var refusal *projmux.Refusal
			if got != "" || !errors.As(err, &refusal) || refusal.Code != projmux.CodeRuntimeServerUnavailable {
				t.Fatalf("SDK %q refusal %v", got, err)
			}
			head := "tmux -L " + test.socket + " display-message -p #{socket_path}: "
			if test.mode == "empty" {
				if err.Error() != head+"empty socket path" {
					t.Fatalf("refusal %q", err)
				}
				return
			}
			f.mode(t, test.mode)
			_, commandErr := inttmux.ExecRunner{}.Run(ctx, "tmux", "-L", test.socket, "display-message", "-p", "#{socket_path}")
			if commandErr == nil || !strings.HasPrefix(commandErr.Error(), head) || err.Error() != commandErr.Error() || errors.Unwrap(err) == nil {
				t.Fatalf("refusal differs\nSDK: %s\nCLI: %v", err, commandErr)
			}
		})
	}

	// A socket path transport is its own answer, and a named socket replaces it.
	t.Run("socket path option", func(t *testing.T) {
		f := newSocketPathFixture(t)
		socket := filepath.Join(f.root, "explicit.sock")
		client := socketPathClient(t, f, socket)
		f.mode(t, "no-server")
		cliPath, cliOK := newRuntimeDiagnosticsReader(inttmux.ExecRunner{}).socketPath(ctx, resourcegraph.Transport{Kind: resourcegraph.TransportSocketPath, Value: socket})
		got, err := client.ReadRuntimeSocketPath(ctx, projmux.RuntimeSocketPathRequest{})
		if err != nil || !cliOK || got != cliPath || got != socket || f.log(t) != "" {
			t.Fatalf("SDK %q err=%v, CLI %q %t, calls %q", got, err, cliPath, cliOK, f.log(t))
		}
		f.mode(t, "running")
		got, err = client.ReadRuntimeSocketPath(ctx, projmux.RuntimeSocketPathRequest{SocketName: "projmux"})
		if err != nil || got != "/fake/projmux" {
			t.Fatalf("named socket: %q err=%v", got, err)
		}
	})

	t.Run("canceled", func(t *testing.T) {
		f := newSocketPathFixture(t)
		client := socketPathClient(t, f, "")
		f.mode(t, "running")
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := client.ReadRuntimeSocketPath(canceled, projmux.RuntimeSocketPathRequest{}); err != context.Canceled {
			t.Fatalf("canceled: %v", err)
		}
	})
}

func TestSDKRuntimeSocketPathCapturesTmuxTmpdir(t *testing.T) {
	f := newSocketPathFixture(t)
	client := socketPathClient(t, f, "")
	captured := os.Getenv("TMUX_TMPDIR")
	t.Setenv("TMUX_TMPDIR", filepath.Join(f.root, "later"))
	f.mode(t, "running")
	if _, err := client.ReadRuntimeSocketPath(context.Background(), projmux.RuntimeSocketPathRequest{}); err != nil {
		t.Fatal(err)
	}
	if got, want := f.log(t), "-L projmux -u display-message -p #{socket_path}|"+captured+"\n"; got != want {
		t.Fatalf("calls %q want %q", got, want)
	}
}
