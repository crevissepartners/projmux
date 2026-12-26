package app

import (
	"reflect"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

func TestProcessIdleRows(t *testing.T) {
	agent := coremetadata.Agent{Metadata: coremetadata.ObjectMeta{UID: "agent-a"}, Spec: coremetadata.AgentSpec{Provider: aiModeClaude}, Status: coremetadata.AgentStatus{PaneRef: "pane-a"}}
	pane := coremetadata.Pane{Metadata: coremetadata.ObjectMeta{UID: "pane-a"}, Spec: coremetadata.PaneSpec{Runtime: coremetadata.PaneRuntimeSpec{Kind: coremetadata.RuntimeProcess}}}
	pane.Status.Activation.Process = &coremetadata.ProcessActivation{}
	registry := coremetadata.Registry{Agents: []coremetadata.Agent{agent}, Panes: []coremetadata.Pane{pane}}
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	for _, test := range []struct {
		name     string
		report   processhost.IdleReport
		answered bool
		want     [][2]string
	}{
		{"blocked", processhost.IdleReport{Blockers: []processhost.SleepBlocker{{Kind: processhost.BlockerBackground, Count: 2}, {Kind: processhost.BlockerWakeup, Count: 1}}}, true,
			[][2]string{{"SleepBlockers", "background=2, wakeup=1"}}},
		{"idle", processhost.IdleReport{IdleSince: since}, true,
			[][2]string{{"SleepBlockers", "none"}, {"IdleSince", describeTimestamp(since)}}},
		{"no answer", processhost.IdleReport{}, false,
			[][2]string{{"SleepBlockers", "unknown (the owner did not report)"}}},
	} {
		c := &describeCommand{processIdle: func(coremetadata.Registry, coremetadata.Pane) (processhost.IdleReport, bool) {
			return test.report, test.answered
		}}
		if got := c.processIdleRows(registry, "agent-a"); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: rows = %v, want %v", test.name, got, test.want)
		}
	}

	// The owner answers, reason included, before the asking command gives up.
	if owner := codexIdleStoreWait + codexIdleReadLimit; owner >= processIdleReadLimit {
		t.Errorf("owner may take %v of the %v the asking command waits", owner, processIdleReadLimit)
	}

	// A Codex Agent is asked too, and says why a report is unknown.
	codex := registry.Clone()
	codex.Agents[0].Spec.Provider = aiModeCodex
	c := &describeCommand{processIdle: func(coremetadata.Registry, coremetadata.Pane) (processhost.IdleReport, bool) {
		return processhost.IdleReport{Blockers: []processhost.SleepBlocker{{Kind: processhost.BlockerUnknown, Count: 1}}, Reason: processhost.IdleReasonGoal}, true
	}}
	want := [][2]string{{"SleepBlockers", "unknown=1 (the goal could not be read)"}}
	if rows := c.processIdleRows(codex, "agent-a"); !reflect.DeepEqual(rows, want) {
		t.Fatal(rows)
	}
}
