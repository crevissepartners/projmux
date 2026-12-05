package app

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// The SDK's turn input size judgement draws the same line as the send itself,
// for the SDK and for `agent turn start`, JSON escaping included.
func TestSDKTurnInputSizeEqualsProcessSend(t *testing.T) {
	f := newProcessCodexFixture(t, func(root, binary string, env []string) processhost.Command {
		return processhost.Command{Path: "python3", Args: []string{"-u", "-c", processCodexProviderFixture}, Dir: root, Env: env}
	})
	paths := config.Paths{ConfigDir: filepath.Join(f.root, "config", "projmux"), StateDir: filepath.Join(f.root, "state", "projmux")}
	sdk, err := projmux.NewClient(projmux.Options{ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, HomeDir: f.root, ProjmuxExecutable: f.binary, SocketPath: filepath.Join(f.root, "unused.sock")})
	if err != nil {
		t.Fatal(err)
	}
	cmd := &agentCommand{loadRegistry: f.store.LoadReadOnly, controlPaths: func() (config.Paths, error) { return paths, nil }}
	agent := f.endpoint.binding.Agent
	ref := "uid:" + agent
	prepared, _, err := sdk.PrepareRegistrySnapshot(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// longest returns the most repetitions of unit the judgement admits.
	longest := func(action, unit string) int {
		low, high := 0, 128<<10
		for low < high {
			mid := (low + high + 1) / 2
			if prepared.CheckTurnInput(agent, action, strings.Repeat(unit, mid)) == nil {
				low = mid
			} else {
				high = mid - 1
			}
		}
		return low
	}
	const sendRefusal = "bounded frame encode failed"
	wireBefore := len(f.pollWire(t))
	// Plain text, a six-byte escape and a two-byte escape. A text of only
	// whitespace is refused before its size, so no unit is whitespace.
	for _, unit := range []string{"a", "<", `"`} {
		for _, action := range []string{"start", "steer", "deliver"} {
			over := strings.Repeat(unit, longest(action, unit)+1)
			var refusal *projmux.Refusal
			if err := prepared.CheckTurnInput(agent, action, over); !errors.As(err, &refusal) || refusal.Code != projmux.CodeTurnInputTooLarge {
				t.Fatalf("%s %q judgement: %v", action, unit, err)
			}
			request := core.TurnRequest{Ref: ref, Text: over}
			send := map[string]func(context.Context, core.TurnRequest) (core.TurnResult, error){"start": sdk.StartTurn, "steer": sdk.SteerTurn, "deliver": sdk.DeliverTurn}[action]
			if _, err := send(context.Background(), request); err == nil || !strings.Contains(err.Error(), sendRefusal) {
				t.Fatalf("%s %q SDK send: %v", action, unit, err)
			}
		}
		var out bytes.Buffer
		over := strings.Repeat(unit, longest("start", unit)+1)
		if err := cmd.runTurnInput([]string{"start", ref, "--", over}, &out); err == nil || !strings.Contains(err.Error(), sendRefusal) {
			t.Fatalf("%q CLI send: %v", unit, err)
		}
	}
	// The judgement is of size only: it admits a blank text, which a send
	// refuses for being blank.
	for _, blank := range []string{"", " \n"} {
		if err := prepared.CheckTurnInput(agent, "start", blank); err != nil {
			t.Fatalf("blank %q judgement: %v", blank, err)
		}
		var refusal *projmux.Refusal
		if _, err := sdk.StartTurn(context.Background(), core.TurnRequest{Ref: ref, Text: blank}); !errors.As(err, &refusal) || refusal.Code != projmux.CodeTurnInvalidInput {
			t.Fatalf("blank %q send: %v", blank, err)
		}
	}
	if len(f.pollWire(t)) != wireBefore {
		t.Fatal("a refused input reached the provider")
	}
	if a, escaped := longest("start", "a"), longest("start", "<"); a <= 0 || escaped <= 0 || escaped > a/5 {
		t.Fatalf("escaped limit %d, plain limit %d", escaped, a)
	}
	result, err := sdk.StartTurn(context.Background(), core.TurnRequest{Ref: ref, Text: strings.Repeat("a", longest("start", "a"))})
	if err != nil || !result.Accepted {
		t.Fatalf("the longest admitted input was not accepted: %+v %v", result, err)
	}
}
