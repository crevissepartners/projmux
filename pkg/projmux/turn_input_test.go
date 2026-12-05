package projmux

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckTurnInputRefusals(t *testing.T) {
	prepared, _ := relaunchHostFixture(t)
	var nilHandle *PreparedRegistrySnapshot
	for _, tc := range []struct {
		name   string
		handle *PreparedRegistrySnapshot
		agent  string
		action string
		code   Code
	}{
		{"nil-handle", nilHandle, "agent-rh-proc1", "start", CodePreparedSnapshotInvalid},
		{"zero-handle", &PreparedRegistrySnapshot{}, "agent-rh-proc1", "start", CodePreparedSnapshotInvalid},
		{"unknown-agent", prepared, "agent-does-not-exist", "start", CodeResourceNotFound},
		{"unknown-action", prepared, "agent-rh-proc1", "interrupt", CodeTurnInvalidInput},
		{"tmux-agent", prepared, "agent-rh-tmux", "start", CodeTurnStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var refusal *Refusal
			if err := tc.handle.CheckTurnInput(tc.agent, tc.action, "text"); !errors.As(err, &refusal) || refusal.Code != tc.code {
				t.Fatalf("CheckTurnInput = %v, want code %q", err, tc.code)
			}
		})
	}
}

func TestCheckNewAgentTurnInput(t *testing.T) {
	// Size only: a blank text is not refused for being blank.
	for _, text := range []string{"hello", "", " \n"} {
		if err := CheckNewAgentTurnInput(text); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
	}
	var refusal *Refusal
	if err := CheckNewAgentTurnInput(strings.Repeat("a", 64<<10)); !errors.As(err, &refusal) || refusal.Code != CodeTurnInputTooLarge {
		t.Fatalf("CheckNewAgentTurnInput = %v", err)
	}
	// The size limit applies to a blank text too.
	if err := CheckNewAgentTurnInput(strings.Repeat(" ", 64<<10)); !errors.As(err, &refusal) || refusal.Code != CodeTurnInputTooLarge {
		t.Fatalf("oversized blank CheckNewAgentTurnInput = %v", err)
	}
	// Escaped text counts at its encoded size.
	if err := CheckNewAgentTurnInput(strings.Repeat("<", 16<<10)); !errors.As(err, &refusal) || refusal.Code != CodeTurnInputTooLarge {
		t.Fatalf("escaped CheckNewAgentTurnInput = %v", err)
	}
	if err := CheckNewAgentTurnInput(strings.Repeat("a", 16<<10)); err != nil {
		t.Fatal(err)
	}
}
