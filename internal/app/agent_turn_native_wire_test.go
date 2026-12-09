package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agentcontrol"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const (
	nativeTurnRef      = "uid:agt-alpha-codex"
	nativeTurnText     = " --dry-run=false\n  정확한 🧪 \"<& bytes  "
	nativeTurnRecovery = "; Open Codex: `projmux focus pane uid:pan-alpha-codex --project uid:prj-alpha --window uid:win-alpha-main`"
)

func newNativeTurnWireFixture(t *testing.T) (*agentCommand, *projmux.Client, *net.UnixListener) {
	t.Helper()
	cmd, memory, _ := exactControlCLICommand(t)
	// AF_UNIX paths have a short limit, including the hashed endpoint suffix.
	root, err := os.MkdirTemp("/tmp", "turn-wire-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	paths := config.Paths{ConfigDir: filepath.Join(root, "cfg"), StateDir: filepath.Join(root, "state")}
	storage := intmetadata.NewStore(intmetadata.PathFor(paths.StateDir))
	if _, err = storage.Update(func(reg *metadata.Registry) error {
		*reg = memory.registry.Clone()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	cmd.controlPaths = func() (config.Paths, error) { return paths, nil }
	socket := filepath.Join(root, "tmux.sock")
	// The SDK uses the real binding reader with a synthetic, read-only tmux
	// executable. Unexpected socket/command combinations cannot reach tmux.
	script := fmt.Sprintf(`#!/bin/sh
[ "$1" = -S ] && [ "$2" = '%s' ] || exit 90
shift 2
[ "$1" != -u ] || shift
case "$1" in
list-panes) printf 'pan-alpha-codex\037%%%%7\n';;
display-message) printf '%%%%7\037pan-alpha-codex\037thread-1\037provider-control-plane\037epoch-1\037\n';;
*) exit 91;;
esac
`, socket)
	if err := os.WriteFile(filepath.Join(root, "tmux"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	t.Setenv("HOME", root)
	t.Setenv("CODEX_HOME", filepath.Join(root, "codex"))
	client, err := projmux.NewClient(projmux.Options{HomeDir: root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, SocketPath: socket})
	if err != nil {
		t.Fatal(err)
	}
	controlSocket, err := agentcontrol.SocketPath(paths.StateDir, phase6CLIEndpoint(), agentcontrol.Identity(phase6CLIIdentity()))
	if err != nil {
		t.Fatal(err)
	}
	return cmd, client, listenTurnWire(t, controlSocket)
}

func listenTurnWire(t *testing.T, path string) *net.UnixListener {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = l.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

type turnWireRead struct {
	conn *net.UnixConn
	raw  []byte
	err  error
}

// The client half-closes after one frame. Capture the raw bytes including
// the terminator; a decoder alone would hide a second frame on this connection.
func readTurnWire(l *net.UnixListener) turnWireRead {
	return readTurnWireWithin(l, 4*time.Second)
}

const turnWireNoDialWindow = 15 * time.Millisecond

func readTurnWireWithin(l *net.UnixListener, admitWithin time.Duration) turnWireRead {
	if err := l.SetDeadline(time.Now().Add(admitWithin)); err != nil {
		return turnWireRead{err: err}
	}
	conn, err := l.AcceptUnix()
	if err != nil {
		return turnWireRead{err: err}
	}
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	raw, err := io.ReadAll(io.LimitReader(conn, 65537))
	return turnWireRead{conn: conn, raw: raw, err: err}
}

func serveTurnWire(l *net.UnixListener, receipt string) <-chan turnWireRead {
	return serveTurnWireResponse(l, func([]byte) (string, error) { return receipt, nil })
}

func serveTurnWireResponse(l *net.UnixListener, reply func([]byte) (string, error)) <-chan turnWireRead {
	done := make(chan turnWireRead, 1)
	go func() {
		read := readTurnWire(l)
		if read.conn != nil {
			if read.err == nil {
				var receipt string
				receipt, read.err = reply(read.raw)
				if read.err == nil && receipt != "" {
					_, read.err = io.WriteString(read.conn, receipt)
				}
			}
			_ = read.conn.Close()
		}
		done <- read
	}()
	return done
}

func assertNoTurnWireConnection(t *testing.T, l *net.UnixListener) {
	t.Helper()
	if err := l.SetDeadline(time.Now().Add(turnWireNoDialWindow)); err != nil {
		t.Fatal(err)
	}
	conn, err := l.AcceptUnix()
	if err == nil {
		_ = conn.Close()
		t.Fatal("unexpected transport connection")
	}
	var timeout net.Error
	if !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("checking for an extra connection: %v", err)
	}
}

func assertNativeTurnWire(t *testing.T, read turnWireRead, action, text string) {
	t.Helper()
	if read.err != nil {
		t.Fatal(read.err)
	}
	var got agentcontrol.Request
	if err := json.Unmarshal(read.raw, &got); err != nil {
		t.Fatal(err)
	}
	want := agentcontrol.Request{
		Operation: "turn-" + action, Text: text, Epoch: "epoch-1",
		Identity: agentcontrol.Identity{AgentUID: "agt-alpha-codex", PaneUID: "pan-alpha-codex", RuntimeID: "%7", Generation: "generation-1", ThreadID: "thread-1"},
	}
	if got != want {
		t.Fatalf("native request = %+v, want %+v", got, want)
	}
}

func TestNativeTurnSDKAndCLISendIdenticalSingleFrames(t *testing.T) {
	type outcome struct {
		name, receipt, code string
		unknown             bool
	}
	for _, action := range []struct {
		name, text, turn, accepted, stdout string
		call                               func(*projmux.Client, context.Context, core.TurnRequest) (core.TurnResult, error)
	}{
		{"start", nativeTurnText, "turn-2", `{"ok":true,"threadId":"thread-1","turnId":"turn-2"}`, "Send new turn thread=\"thread-1\" turn=\"turn-2\"\n", (*projmux.Client).StartTurn},
		{"steer", nativeTurnText, "turn-1", `{"ok":true,"threadId":"thread-1","turnId":"turn-1","acceptance":"provider","delivery":"unconfirmed"}`, "Steer current turn thread=\"thread-1\" turn=\"turn-1\" acceptance=provider delivery=unconfirmed\n", (*projmux.Client).SteerTurn},
		{"interrupt", "", "turn-1", `{"ok":true,"threadId":"thread-1","turnId":"turn-1"}`, "Interrupt current turn thread=\"thread-1\" turn=\"turn-1\"\n", (*projmux.Client).InterruptTurn},
	} {
		outcomes := []outcome{
			{name: "accepted", receipt: action.accepted},
			{name: "lost", code: "turn-transport-uncertain", unknown: true},
		}
		for _, code := range []string{"turn-in-progress", "stale-binding", "stale-turn", "lifecycle-retry", "timeout", "protocol-error"} {
			outcomes = append(outcomes, outcome{code, fmt.Sprintf(`{"code":%q,"message":"fixture refusal"}`, code), code,
				code == "stale-turn" || code == "timeout" || code == "protocol-error"})
		}
		for _, reply := range outcomes {
			t.Run(action.name+"/"+reply.name, func(t *testing.T) {
				cmd, sdk, l := newNativeTurnWireFixture(t)
				first := serveTurnWire(l, reply.receipt)
				args := []string{"turn", action.name, nativeTurnRef}
				if action.name != "interrupt" {
					args = append(args, "--", action.text)
				}
				stdout, stderr, cliErr := runRoute(t, cmd, args...)
				if stderr != "" {
					t.Fatalf("unexpected CLI stderr: %q", stderr)
				}
				cliRead := <-first
				assertNativeTurnWire(t, cliRead, action.name, action.text)
				assertNoTurnWireConnection(t, l)

				second := serveTurnWire(l, reply.receipt)
				result, sdkErr := action.call(sdk, context.Background(), core.TurnRequest{Ref: nativeTurnRef, Text: action.text})
				sdkRead := <-second
				assertNativeTurnWire(t, sdkRead, action.name, action.text)
				assertNoTurnWireConnection(t, l)
				if !bytes.Equal(cliRead.raw, sdkRead.raw) {
					t.Fatalf("CLI request %q differs from SDK %q", cliRead.raw, sdkRead.raw)
				}
				if result.AgentUID != "agt-alpha-codex" || result.PaneUID != "pan-alpha-codex" || result.ThreadID != "thread-1" || result.Generation != "generation-1" ||
					result.Mode != action.name || result.Accepted != (reply.code == "") || result.OutcomeUnknown != reply.unknown {
					t.Fatalf("SDK result %+v, err %v", result, sdkErr)
				}
				if reply.code == "" {
					if cliErr != nil || sdkErr != nil || stdout != action.stdout || result.TurnID != action.turn ||
						(action.name == "steer" && (result.Acceptance != "provider" || result.Delivery != "unconfirmed")) {
						t.Fatalf("accepted CLI %q %v; SDK %+v %v", stdout, cliErr, result, sdkErr)
					}
					return
				}
				wantMessage := "fixture refusal (" + reply.code + ")" + nativeTurnRecovery
				if reply.name == "lost" {
					wantMessage = "exact Agent native control unavailable: read native Codex control response: EOF" + nativeTurnRecovery
				}
				var refusal *projmux.Refusal
				if cliErr == nil || cliErr.Error() != wantMessage || stdout != "" || result.TurnID != "" ||
					!errors.As(sdkErr, &refusal) || string(refusal.Code) != reply.code || refusal.Error() != wantMessage {
					t.Fatalf("refused CLI %q %v; SDK %+v %v", stdout, cliErr, result, sdkErr)
				}
			})
		}
	}
}

func TestNativeSDKDeliverAdmissionAndSingleAttempt(t *testing.T) {
	const success = `{"ok":true,"threadId":"thread-1","turnId":"turn-result","acceptance":"provider","delivery":"unconfirmed"}`
	_, sdk, l := newNativeTurnWireFixture(t)
	req := core.TurnRequest{Ref: nativeTurnRef, Text: nativeTurnText}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := sdk.DeliverTurn(ctx, req); !errors.Is(err, context.Canceled) || got.Accepted || got.OutcomeUnknown {
		t.Fatalf("pre-admission cancel: %+v %v", got, err)
	}
	assertNoTurnWireConnection(t, l)
	stale := req
	stale.Generation = "replaced-generation"
	var refusal *projmux.Refusal
	if got, err := sdk.DeliverTurn(context.Background(), stale); !errors.As(err, &refusal) || refusal.Code != "stale-binding" || got.Accepted || got.OutcomeUnknown {
		t.Fatalf("pre-admission generation refusal: %+v %v", got, err)
	}
	assertNoTurnWireConnection(t, l)

	for _, reply := range []struct{ name, receipt, code string }{
		{"null", "null", ""},
		{"refused", `{"code":"turn-in-progress","message":"fixture busy"}`, "turn-in-progress"},
		{"success", success, ""},
	} {
		t.Run(reply.name, func(t *testing.T) {
			done := serveTurnWire(l, reply.receipt)
			got, err := sdk.DeliverTurn(context.Background(), req)
			assertNativeTurnWire(t, <-done, "deliver", req.Text)
			assertNoTurnWireConnection(t, l)
			if got.AgentUID != "agt-alpha-codex" || got.PaneUID != "pan-alpha-codex" || got.Generation != "generation-1" || got.ThreadID != "thread-1" {
				t.Fatalf("delivery identity %+v", got)
			}
			if reply.name == "success" {
				if err != nil || !got.Accepted || got.OutcomeUnknown || got.Mode != "steer" || got.TurnID != "turn-result" || got.Acceptance != "provider" || got.Delivery != "unconfirmed" {
					t.Fatalf("successful delivery: %+v %v", got, err)
				}
				return
			}
			if reply.name == "null" {
				// Null is not an explicit refusal. Only the failure and the
				// one observed attempt are contractual here.
				if err == nil || got.Accepted {
					t.Fatalf("null receipt accepted: %+v %v", got, err)
				}
				return
			}
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || string(refusal.Code) != reply.code || got.Accepted || got.OutcomeUnknown || got.TurnID != "" {
				t.Fatalf("unaccepted delivery: %+v %v", got, err)
			}
		})
	}

	t.Run("cancel with receipt pending", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		type result struct {
			turn core.TurnResult
			err  error
		}
		done := make(chan result, 1)
		go func() {
			turn, err := sdk.DeliverTurn(ctx, req)
			done <- result{turn, err}
		}()
		read := readTurnWire(l)
		if read.conn != nil {
			defer read.conn.Close()
		}
		assertNativeTurnWire(t, read, "deliver", req.Text)
		select {
		case early := <-done:
			t.Fatalf("delivery completed before cancellation or receipt: %+v", early)
		default:
		}
		cancel()
		select {
		case got := <-done:
			var refusal *projmux.Refusal
			if !errors.As(got.err, &refusal) || refusal.Code != "turn-transport-uncertain" || got.turn.Accepted || !got.turn.OutcomeUnknown {
				t.Fatalf("canceled admitted delivery: %+v", got)
			}
		case <-time.After(4 * time.Second):
			t.Fatal("cancellation did not release the pending native read")
		}
		assertNoTurnWireConnection(t, l)
		// The late owner result may neither revive the canceled caller nor
		// create a second delivery on a fresh connection.
		if _, err := io.WriteString(read.conn, success); err == nil {
			t.Fatal("canceled client still accepts a late receipt")
		}
		assertNoTurnWireConnection(t, l)
	})
}
