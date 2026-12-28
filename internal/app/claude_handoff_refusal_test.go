package app

import (
	"slices"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

type journalingClaudeDialogueBroker struct {
	failingClaudeDialogueBroker
	journaled int
	refused   []diagnostics.ClaudeHandoffRouteStage
}

func (b *journalingClaudeDialogueBroker) CurrentJournaled(envelope coremessage.Envelope) error {
	b.journaled++
	if !b.Current(envelope) {
		return processhost.ErrStale
	}
	return nil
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
		expire    bool
		refused   []diagnostics.ClaudeHandoffRouteStage
		journaled int
	}{
		{name: "helper not current", current: func() bool { return false },
			refused: []diagnostics.ClaudeHandoffRouteStage{diagnostics.ClaudeHandoffStageTargetNotCurrent}},
		{name: "provider socket", current: func() bool { return true },
			refused: []diagnostics.ClaudeHandoffRouteStage{diagnostics.ClaudeHandoffStageProviderSocketStale}, journaled: 1},
		{name: "fence", current: func() bool { return true }, fenceFail: true, journaled: 1},
		{name: "deadline", current: func() bool { return true }, expire: true,
			refused: []diagnostics.ClaudeHandoffRouteStage{diagnostics.ClaudeHandoffStageDeadlinePassed}},
	} {
		now := time.Now().UTC()
		hub := qualifiedPushHub(now)
		clock := now
		hub.now = func() time.Time { return clock }
		current := test.current
		if test.expire {
			// The deadline passes between the helper's check and the fence.
			current = func() bool { clock = now.Add(time.Minute); return true }
		}
		setFrameBudgetReplyExecutable(hub)
		broker := &journalingClaudeDialogueBroker{}
		if test.fenceFail {
			proved := true
			broker.current = func() bool { return proved }
			broker.afterHandoff = func() { proved = false }
		}
		poster := &liveClaudeProviderPoster{token: "nonsecret-test-token", socket: "/nonexistent/provider.sock", current: current}
		delivery := hub.submitPush(dialogueEnvelope("message-refusal", now.Add(time.Minute)), broker, poster)
		if delivery.State != agentdelivery.StateFailed || delivery.Reason != "provider-prewrite-refused" || delivery.Ambiguous {
			t.Fatalf("%s: receipt %+v", test.name, delivery)
		}
		if !slices.Equal(broker.refused, test.refused) || broker.journaled != test.journaled {
			t.Fatalf("%s: refused=%v journaled=%d", test.name, broker.refused, broker.journaled)
		}
	}
}
