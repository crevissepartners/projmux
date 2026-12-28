package claude

import (
	"context"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// A route without a valid Claude authority is refused at the first step,
// before any process read or socket check, and naming the step leaves the
// outcome ClassifyRegistrationLease returns unchanged.
func TestClassifyRegistrationLeaseStepNamesAuthority(t *testing.T) {
	t.Parallel()
	route := coremetadata.AgentRouteRef{AgentUID: "agent-abc234", PaneUID: "pane-abc234", Generation: "gen-abc234"}
	outcome, step := ClassifyRegistrationLeaseStep("/unused/state/registry.json", route)
	if outcome != ProbeStale || step != LeaseStepAuthority {
		t.Fatalf("outcome=%v step=%q", outcome, step)
	}
	if got := ClassifyRegistrationLease("/unused/state/registry.json", route); got != outcome {
		t.Fatalf("ClassifyRegistrationLease=%v, want %v", got, outcome)
	}
}

// Only a helper that was late, or whose identity could not be read, is asked
// again. Another peer and a caller's cancel are not.
func TestCoordinationCallOutcomeOfAnUnreadPeer(t *testing.T) {
	t.Parallel()
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		err  error
		want ProbeOutcome
	}{
		{"peer unread", t.Context(), CoordinationCallError{PeerUnread: true}, ProbeUnanswered},
		{"timed out", t.Context(), CoordinationCallError{TimedOut: true}, ProbeUnanswered},
		{"another peer", t.Context(), CoordinationCallError{}, ProbeStale},
		{"peer unread after a cancel", cancelled, CoordinationCallError{PeerUnread: true}, ProbeStale},
	} {
		if got := CoordinationCallOutcome(tc.ctx, tc.err); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
