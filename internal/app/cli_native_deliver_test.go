package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agentcontrol"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestCLINativeDeliverRefusalBoundaries(t *testing.T) {
	for _, tc := range []struct{ name, message string }{
		{"lifecycle-retry", "fresh exact turn state retry window did not pass; turn write refused"},
		{"stale-binding", "fixture binding is stale"},
		{"stale-turn", "no exact active turn is available to steer"},
		{"timeout", "fixture native control timeout"},
		{"protocol-error", "turn/steer returned a different identity"},
		{"turn-in-progress", "fixture turn is busy"},
		{"delivery-unconfirmed", "fixture receipt is uncertain"},
		{"lost-receipt", "exact Agent native control unavailable: read native Codex control response: EOF"},
		{"missing-binding", "live Pane identity no longer matches the activation"},
		{"selector-race", "matched no agents, want exactly one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, _, listener := newNativeTurnWireFixture(t)
			paths, err := cmd.controlPaths()
			if err != nil {
				t.Fatal(err)
			}
			registryPath := intmetadata.PathFor(paths.StateDir)
			diskBefore, err := os.ReadFile(registryPath)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "missing-binding" {
				cmd.controlBinding.(*staticAgentControlBinding).observed = false
			}
			if tc.name == "selector-race" {
				// An exact Agent seen in an earlier snapshot disappears before
				// the command resolves the very same ref.
				reg, err := cmd.loadRegistry()
				if err != nil {
					t.Fatal(err)
				}
				if _, found := reg.Agent("agt-alpha-codex"); !found {
					t.Fatal("race fixture did not start with the exact Agent")
				}
				if err := cmd.store.mutator().DeleteAgent(&reg, "agt-alpha-codex"); err != nil {
					t.Fatal(err)
				}
				cmd.loadRegistry = func() (metadata.Registry, error) { return reg.Clone(), nil }
			}
			memoryBefore, err := cmd.store.snapshot()
			if err != nil {
				t.Fatal(err)
			}
			var frame <-chan turnWireRead
			if tc.name != "missing-binding" && tc.name != "selector-race" {
				reply := ""
				if tc.name != "lost-receipt" {
					raw, err := json.Marshal(agentcontrol.Response{Code: tc.name, Message: tc.message})
					if err != nil {
						t.Fatal(err)
					}
					reply = string(raw)
				}
				frame = serveTurnWire(listener, reply)
			}

			out, stderr, err := runRoute(t, cmd, "turn", "deliver", nativeTurnRef, "--", nativeTurnText)
			if err == nil || out != "" || stderr != "" {
				t.Fatalf("refused deliver stdout=%q stderr=%q err=%v", out, stderr, err)
			}
			var binding *agentcontrol.BindingError
			var refusal *agentcontrol.Refusal
			switch tc.name {
			case "selector-race":
				if !IsUsageError(err) || !strings.Contains(err.Error(), tc.message) || errors.As(err, &binding) || errors.As(err, &refusal) {
					t.Fatalf("want a selector usage error, not a control refusal: %T %v", err, err)
				}
			case "missing-binding":
				if !errors.As(err, &binding) || binding.Reason != tc.message || err.Error() != "exact Agent native control unavailable: "+tc.message+nativeTurnRecovery {
					t.Fatalf("want the missing-binding refusal and recovery: %T %v", err, err)
				}
			case "lost-receipt":
				if !errors.Is(err, io.EOF) || err.Error() != tc.message+nativeTurnRecovery {
					t.Fatalf("want the lost-receipt cause and recovery: %T %v", err, err)
				}
			default:
				if !errors.As(err, &refusal) || refusal.Code != tc.name || refusal.Message != tc.message ||
					err.Error() != tc.message+" ("+tc.name+")"+nativeTurnRecovery {
					t.Fatalf("want native %q refusal and recovery: %T %v", tc.name, err, err)
				}
			}
			if frame != nil {
				assertNativeTurnWire(t, <-frame, "deliver", nativeTurnText)
			}
			assertNoTurnWireConnection(t, listener)
			memoryAfter, err := cmd.store.snapshot()
			if err != nil || !reflect.DeepEqual(memoryBefore, memoryAfter) {
				t.Fatalf("refusal changed the command Registry: %v", err)
			}
			diskAfter, err := os.ReadFile(registryPath)
			if err != nil || !bytes.Equal(diskBefore, diskAfter) {
				t.Fatalf("refusal changed the on-disk Registry: %v", err)
			}
		})
	}
}

func TestCLINativeDeliverSuccessMatchesSDK(t *testing.T) {
	for _, mode := range []string{"start", "steer"} {
		t.Run(mode, func(t *testing.T) {
			cmd, sdk, listener := newNativeTurnWireFixture(t)
			reply := `{"ok":true,"threadId":"thread-1","turnId":"turn-result"}`
			want := "Send new turn thread=\"thread-1\" turn=\"turn-result\" mode=start\n"
			acceptance, delivery := "", ""
			if mode == "steer" {
				reply = `{"ok":true,"threadId":"thread-1","turnId":"turn-result","acceptance":"provider","delivery":"unconfirmed"}`
				acceptance, delivery = "provider", "unconfirmed"
				want = "Steer current turn thread=\"thread-1\" turn=\"turn-result\" mode=steer acceptance=provider delivery=unconfirmed\n"
			}

			first := serveTurnWire(listener, reply)
			out, stderr, err := runRoute(t, cmd, "turn", "deliver", nativeTurnRef, "--", nativeTurnText)
			if err != nil || stderr != "" || out != want {
				t.Fatalf("CLI deliver stdout=%q stderr=%q err=%v; want %q", out, stderr, err, want)
			}
			cliFrame := <-first
			assertNativeTurnWire(t, cliFrame, "deliver", nativeTurnText)
			assertNoTurnWireConnection(t, listener)

			second := serveTurnWire(listener, reply)
			got, err := sdk.DeliverTurn(context.Background(), core.TurnRequest{Ref: nativeTurnRef, Text: nativeTurnText})
			if err != nil || !got.Accepted || got.OutcomeUnknown || got.Mode != mode || got.ThreadID != "thread-1" ||
				got.TurnID != "turn-result" || got.Acceptance != acceptance || got.Delivery != delivery {
				t.Fatalf("SDK deliver result=%+v err=%v", got, err)
			}
			sdkFrame := <-second
			assertNativeTurnWire(t, sdkFrame, "deliver", nativeTurnText)
			assertNoTurnWireConnection(t, listener)
			if !bytes.Equal(cliFrame.raw, sdkFrame.raw) {
				t.Fatalf("CLI frame %q differs from SDK %q", cliFrame.raw, sdkFrame.raw)
			}
			if mode == "start" {
				paths, err := cmd.controlPaths()
				if err != nil {
					t.Fatal(err)
				}
				for name, load := range map[string]func() (metadata.Registry, error){
					"CLI": cmd.store.snapshot,
					"SDK": intmetadata.NewStore(intmetadata.PathFor(paths.StateDir)).LoadReadOnly,
				} {
					reg, err := load()
					if err != nil {
						t.Fatal(err)
					}
					a, ok := reg.Agent("agt-alpha-codex")
					if !ok || a.Status.SessionRef == nil || a.Status.SessionRef.Codex == nil || !a.Status.SessionRef.Codex.HasStartedTurn {
						t.Fatalf("%s lost started-turn evidence", name)
					}
				}
			}
		})
	}
}
