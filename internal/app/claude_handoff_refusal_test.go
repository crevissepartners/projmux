package app

import (
	"slices"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	"github.com/crevissepartners/projmux/internal/diagnostics"
)

type journalingClaudeDialogueBroker struct {
	failingClaudeDialogueBroker
	journaled int
	refused   []diagnostics.ClaudeHandoffRouteStage
}

func (b *journalingClaudeDialogueBroker) CurrentJournaled(envelope coremessage.Envelope) bool {
	b.journaled++
	return b.Current(envelope)
}

func (b *journalingClaudeDialogueBroker) RecordTargetRefusal(_ coremessage.Envelope, stage diagnostics.ClaudeHandoffRouteStage) {
	b.refused = append(b.refused, stage)
}

// A refusal before the provider write keeps its receipt and names the check
// that refused: a failed fence through the journaling proof, and a check of
// the target helper's own through its stage.
func TestClaudeProcessLeasePrewriteRefusalNamesItsCheck(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		current   func() bool
		fenceFail bool
		refused   []diagnostics.ClaudeHandoffRouteStage
		journaled int
	}{
		{name: "helper not current", current: func() bool { return false },
			refused: []diagnostics.ClaudeHandoffRouteStage{diagnostics.ClaudeHandoffStageTargetNotCurrent}},
		{name: "provider socket", current: func() bool { return true },
			refused: []diagnostics.ClaudeHandoffRouteStage{diagnostics.ClaudeHandoffStageProviderSocketStale}, journaled: 1},
		{name: "fence", current: func() bool { return true }, fenceFail: true, journaled: 1},
	} {
		now := time.Now().UTC()
		hub := qualifiedPushHub(now)
		setFrameBudgetReplyExecutable(hub)
		broker := &journalingClaudeDialogueBroker{}
		if test.fenceFail {
			current := true
			broker.current = func() bool { return current }
			broker.afterHandoff = func() { current = false }
		}
		poster := &liveClaudeProviderPoster{token: "nonsecret-test-token", socket: "/nonexistent/provider.sock", current: test.current}
		delivery := hub.submitPush(dialogueEnvelope("message-refusal", now.Add(time.Minute)), broker, poster)
		if delivery.State != agentdelivery.StateFailed || delivery.Reason != "provider-prewrite-refused" || delivery.Ambiguous {
			t.Fatalf("%s: receipt %+v", test.name, delivery)
		}
		if !slices.Equal(broker.refused, test.refused) || broker.journaled != test.journaled {
			t.Fatalf("%s: refused=%v journaled=%d", test.name, broker.refused, broker.journaled)
		}
	}
}
