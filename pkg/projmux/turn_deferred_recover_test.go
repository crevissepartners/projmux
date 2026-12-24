package projmux

import (
	"context"
	"errors"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// A first input whose record write failed after publishing it keeps an
// accepted or unknown outcome, and otherwise reports the write failure rather
// than a cancellation the caller never made.
func TestRecoverDeferredWriteReportsTheWriteFailure(t *testing.T) {
	failure := errors.New("directory sync failed")
	for _, tc := range []struct {
		name    string
		edit    func(*runtime.DeferredUserInput)
		code    Code
		unknown bool
	}{
		{name: "not taken", code: CodeTurnDeferredNotDelivered},
		{name: "ended by the claimant", edit: func(in *runtime.DeferredUserInput) { in.Settle(false, false, "", "owner-ended") }, code: CodeTurnDeferredNotDelivered},
		{name: "already taken", edit: func(in *runtime.DeferredUserInput) { in.Phase = "inflight" }, code: CodeTurnTransportUncertain, unknown: true},
		{name: "already accepted", edit: func(in *runtime.DeferredUserInput) { in.Settle(true, false, "turn-resume", "") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{}
			c.paths.StateDir = t.TempDir()
			registryPath := store.PathFor(c.paths.StateDir)
			input := &runtime.DeferredUserInput{
				Version: 1, Operation: "operation", Nonce: "nonce", Session: "session", Phase: "pending", Text: "input",
				Binding:  metadata.ProcessBinding{AgentUID: "agent-recover"},
				Process:  metadata.ProcessIdentity{PID: 1, Start: "start"},
				Deadline: time.Now().Add(time.Minute),
			}
			stored := *input
			if tc.edit != nil {
				tc.edit(&stored)
			}
			if err := runtime.WriteDeferredInput(registryPath, &stored); err != nil {
				t.Fatal(err)
			}
			result, err := c.recoverDeferredWrite(context.Background(), core.TurnResult{AgentUID: "agent-recover"}, input, failure)
			if tc.code == "" {
				if err != nil || !result.Accepted || result.OutcomeUnknown {
					t.Fatalf("accepted %+v %v", result, err)
				}
				return
			}
			var refusal *Refusal
			if !errors.As(err, &refusal) || refusal.Code != tc.code || result.Accepted || result.OutcomeUnknown != tc.unknown {
				t.Fatalf("outcome %+v %v", result, err)
			}
			if errors.Is(err, failure) == tc.unknown || errors.Is(err, context.Canceled) {
				t.Fatalf("cause %v", err)
			}
		})
	}
}
