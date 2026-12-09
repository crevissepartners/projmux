package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestProcessResumeWrapperKeepsRefusalTokenAndCause(t *testing.T) {
	reg, _ := hostLostFixture(t)
	invalid := reg.Clone()
	invalid.Panes = append(invalid.Panes, invalid.Panes[0])
	binding := processhost.Binding{Agent: "agent-exact", Pane: "pane-exact", Generation: "current"}
	for _, tc := range []struct {
		token string
		cause error
	}{
		{"process-resume-not-resumable", runtime.ProcessResumeRefusal(reg, binding.Agent, false)},
		{"process-resume-owned", runtime.ProcessResumeRefusal(reg, binding.Agent, true)},
		{"process-resume-refused", runtime.ProcessResumeRefusal(invalid, binding.Agent, false)},
		{"process-resume-attention-binding-mismatch", &codexResumeAttentionConflict{recorded: binding, attention: processhost.Binding{Generation: "other"}}},
	} {
		t.Run(tc.token, func(t *testing.T) {
			if !errors.Is(tc.cause, processhost.ErrResumeRefused) || !strings.HasPrefix(tc.cause.Error(), tc.token+": ") {
				t.Fatalf("CORE cause: %v", tc.cause)
			}
			got := processResumeFailure(binding, tc.cause)
			const prefix = "agent resume: recorded conversation preserved for agent uid:agent-exact pane uid:pane-exact"
			want := prefix + "; after this owned generation is retired, retry: projmux agent resume uid:agent-exact -- <prompt>: " + tc.cause.Error()
			var original, unwrapped *codexResumeAttentionConflict
			if errors.As(tc.cause, &original) {
				want = prefix + ": " + tc.cause.Error()
				if !errors.As(got, &unwrapped) || original != unwrapped {
					t.Fatalf("attention conflict lost exact typed cause: %v", got)
				}
			}
			if !errors.Is(got, tc.cause) || !errors.Is(got, processhost.ErrResumeRefused) || got.Error() != want {
				t.Fatalf("wrapped refusal: %v, want %q", got, want)
			}
		})
	}
}

const (
	turnWireSession = "thread-\"한<"
	turnWireActive  = "active-🧪"
)

func newProcessTurnWireFixture(t *testing.T, provider string) (turnClaimFixture, metadata.ProcessBinding, *net.UnixListener) {
	t.Helper()
	f := newTurnClaimFixture(t, provider, false)
	f.born(t)
	var binding metadata.ProcessBinding
	if _, err := f.store.Update(func(reg *metadata.Registry) error {
		pane, _ := reg.Pane(f.pane)
		record := pane.Status.ProcessSession
		record.TurnID = turnWireActive
		if provider == "codex" {
			record.ThreadID = turnWireSession
		} else {
			record.SessionID = turnWireSession
		}
		binding = record.Binding
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	l, closeLease, err := listenProcessHost(processHostSocket(provider, f.store.Path(), f.pane, binding.Generation))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := closeLease(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return f, binding, l.Unix
}

var turnWireOperation = regexp.MustCompile(`^op-[0-9a-f]{16}$`)

// Write the expected JSON directly, rather than using the production envelope
// or encoder. The fixture's binding identifiers are JSON-safe; session and
// prompt escapes below are purposefully spelled as bytes on the wire.
func expectedProcessTurnWire(b metadata.ProcessBinding, action, op, escapedText string) []byte {
	return []byte(fmt.Sprintf(`{"Foreground":{"Authority":{"Binding":{"Host":"%s","Project":"%s","Window":"%s","Agent":"%s","Pane":"%s","Generation":"%s","Operation":"%s"},"Connection":"%s","Session":"thread-\"한\u003c"},"Action":"%s","Operation":"%s","Prompt":"%s","Turn":"active-🧪"}}`+"\n",
		b.HostInstanceID, b.ProjectUID, b.WindowUID, b.AgentUID, b.PaneUID, b.Generation, b.OperationID, b.OperationID, action, op, escapedText))
}

func TestSDKProcessTurnInputAtExactWireBoundary(t *testing.T) {
	// This limit includes the newline. Pin the protocol budget independently
	// of the production constant and the CheckTurnInput result.
	const wireLimit = 65536
	if localipc.MaxFrameBytes != wireLimit {
		t.Fatalf("bounded protocol changed: %d bytes", localipc.MaxFrameBytes)
	}
	const seed = "한🧪\"\\\n<\u2028\x01"
	const wireSeed = `한🧪\"\\\n\u003c\u2028\u0001`
	for _, provider := range []string{"codex", "claude"} {
		t.Run(provider, func(t *testing.T) {
			f, binding, l := newProcessTurnWireFixture(t, provider)
			handle, _, err := f.sdk.PrepareRegistrySnapshot(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			type inputAction struct {
				name, wire string
				call       func(context.Context, core.TurnRequest) (core.TurnResult, error)
			}
			actions := []inputAction{{"start", "turn", f.sdk.StartTurn}}
			if provider == "codex" {
				actions = append(actions, inputAction{"steer", "user-steer", f.sdk.SteerTurn},
					inputAction{"deliver", "user-deliver", f.sdk.DeliverTurn})
			}
			for _, action := range actions {
				t.Run(action.name, func(t *testing.T) {
					const sampleOp = "op-0000000000000000"
					padding := wireLimit - len(expectedProcessTurnWire(binding, action.wire, sampleOp, wireSeed))
					suffix := strings.Repeat("a", padding)
					req := core.TurnRequest{Ref: "uid:" + f.uid, Text: seed + suffix}
					if err := handle.CheckTurnInput(f.uid, action.name, req.Text); err != nil {
						t.Fatalf("exact frame preflight: %v", err)
					}
					// Acknowledge start; for typed delivery return a receipt for
					// the exact on-wire operation, not a guessed operation.
					done := make(chan turnWireRead, 1)
					go func() {
						read := readTurnWire(l)
						if read.err == nil {
							var frame struct{ Foreground struct{ Operation string } }
							read.err = localipc.ReadJSON(bytes.NewReader(read.raw), &frame)
							if read.err == nil {
								response := `{"Accepted":true}`
								if action.name != "start" {
									response = fmt.Sprintf(`{"Accepted":true,"UserDelivery":{"Mode":"steer","TurnID":"active-🧪","Operation":%q}}`, frame.Foreground.Operation)
								}
								_, read.err = io.WriteString(read.conn, response)
							}
						}
						if read.conn != nil {
							_ = read.conn.Close()
						}
						done <- read
					}()
					got, err := action.call(context.Background(), req)
					read := <-done
					want := expectedProcessTurnWire(binding, action.wire, got.Operation, wireSeed+suffix)
					if err != nil || !got.Accepted || got.OutcomeUnknown || !turnWireOperation.MatchString(got.Operation) {
						t.Fatalf("exact frame receipt: %+v %v", got, err)
					}
					if read.err != nil || len(read.raw) != wireLimit || !bytes.Equal(read.raw, want) {
						t.Fatalf("exact frame: %d bytes, expected %d; byte equality=%t; receiver error=%v", len(read.raw), wireLimit, bytes.Equal(read.raw, want), read.err)
					}
					assertNoTurnWireConnection(t, l)

					req.Text += "a" // one additional byte on the wire
					var refusal *projmux.Refusal
					if err := handle.CheckTurnInput(f.uid, action.name, req.Text); !errors.As(err, &refusal) || refusal.Code != "turn-input-too-large" {
						t.Fatalf("exact+1 preflight: %v", err)
					}
					tooLarge := serveTurnWire(l, "")
					if got, err := action.call(context.Background(), req); err == nil || !strings.Contains(err.Error(), "bounded frame encode failed") || got.Accepted {
						t.Fatalf("exact+1 send: %+v %v", got, err)
					}
					if read := <-tooLarge; read.err != nil || len(read.raw) != 0 {
						t.Fatalf("exact+1 wrote %d bytes: %v", len(read.raw), read.err)
					}
					assertNoTurnWireConnection(t, l)
				})
			}
		})
	}
}

func TestSDKProcessDeliveryRejectsMissingAndStaleWireReceipts(t *testing.T) {
	f, binding, l := newProcessTurnWireFixture(t, "codex")
	for _, reply := range []struct{ name, receipt string }{
		{"missing", `{"Accepted":true}`},
		{"other-operation", `{"Accepted":true,"UserDelivery":{"Mode":"steer","TurnID":"active-🧪","Operation":"op-other"}}`},
	} {
		t.Run(reply.name, func(t *testing.T) {
			done := serveTurnWire(l, reply.receipt)
			got, err := f.sdk.DeliverTurn(context.Background(), core.TurnRequest{Ref: "uid:" + f.uid, Text: "exact input"})
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || refusal.Code != "stale-binding" || !errors.Is(err, processhost.ErrStale) ||
				!got.OutcomeUnknown || got.TurnID != "" || !turnWireOperation.MatchString(got.Operation) {
				t.Fatalf("invalid delivery receipt: %+v %v", got, err)
			}
			read := <-done
			if read.err != nil || !bytes.Equal(read.raw, expectedProcessTurnWire(binding, "user-deliver", got.Operation, "exact input")) {
				t.Fatalf("delivery wire %q: %v", read.raw, read.err)
			}
			assertNoTurnWireConnection(t, l)
		})
	}
}
