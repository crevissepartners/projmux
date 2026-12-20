package app

import (
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/pkg/projmux"
)

// A Claude start for a resume candidate reads the deferred claim. A damaged
// claim is a read error: the CLI returns it as read, and the SDK turns the same
// error into a control-unavailable refusal that keeps it as the cause. The
// parity table compares the two messages with each other only; this table pins
// each surface on its own.
func TestSDKTurnDamagedClaimErrorsAreExact(t *testing.T) {
	const want = "process-resume-refused: recorded provider session resume refused: damaged deferred claim"
	for _, detached := range []bool{false, true} {
		name := "connected-pane"
		if detached {
			name = "detached-pane"
		}
		t.Run(name, func(t *testing.T) {
			f := newTurnClaimFixture(t, "claude", detached)
			claim := f.claim(t, "damaged")
			before := f.files(t)

			result, sdkErr := f.call("claude", "start")
			var refusal *projmux.Refusal
			if !errors.As(sdkErr, &refusal) || result.Accepted || result.OutcomeUnknown {
				t.Fatalf("SDK %+v %v", result, sdkErr)
			}
			if refusal.Code != projmux.CodeTurnControlUnavailable {
				t.Fatalf("SDK code %s", refusal.Code)
			}
			if refusal.Error() != want || !errors.Is(sdkErr, processhost.ErrResumeRefused) {
				t.Fatalf("SDK cause %q %v", refusal.Error(), sdkErr)
			}
			if after := f.files(t); !reflect.DeepEqual(before, after) {
				t.Fatalf("SDK effects:\nbefore %q\nafter  %q", before, after)
			}
			if _, err := os.Stat(claim + ".lock"); !os.IsNotExist(err) {
				t.Fatal("SDK took the claim guard", err)
			}

			cliErr := f.cli("claude", "start")
			if cliErr == nil || cliErr.Error() != want || !errors.Is(cliErr, processhost.ErrResumeRefused) {
				t.Fatalf("CLI %v", cliErr)
			}
			if IsUsageError(cliErr) {
				t.Fatalf("CLI classified %v as usage", cliErr)
			}
		})
	}
}
