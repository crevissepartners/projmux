package app

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

// The reply-only Claude mode is gone. Its option is an unknown flag wherever it
// was accepted, its qualification command is an unknown command, and nothing is
// written before either refusal.
func TestRemovedReplyOnlyModeIsRefusedAsUnknown(t *testing.T) {
	for _, args := range [][]string{
		{"create", "agent", "--provider", "claude", "--dialogue-reply-only"},
		{"create", "claude", "--dialogue-reply-only"},
		{"create", "codex", "--dialogue-reply-only"},
		{"agent", "resume", "uid:agt-beta-codex", "--dialogue-reply-only"},
	} {
		t.Run(strings.Join(args[:2], " ")+" "+args[2], func(t *testing.T) {
			store := newFakeResourceStore(t)
			tmux := newFakeTmux()
			before := store.snapshot()
			var err error
			var stdout, stderr string
			if args[0] == "create" {
				command, _ := newTestAgentCreateCommand(t, store, tmux)
				stdout, stderr, err = runRoute(t, command, args[1:]...)
			} else {
				command, _, _, _ := newTestAgentResumeCommand(t, store, tmux)
				stdout, stderr, err = runRoute(t, command, args[1:]...)
			}
			if err == nil || !IsUsageError(err) || !strings.Contains(err.Error()+stderr, "flag provided but not defined: -dialogue-reply-only") {
				t.Fatalf("%q = %v (stderr %q), want an undefined-flag refusal", args, err, stderr)
			}
			if stdout != "" || store.writes != 0 || store.snapshot() != before || len(tmux.calls) != 0 {
				t.Fatalf("%q acted: stdout=%q writes=%d tmux=%v", args, stdout, store.writes, tmux.calls)
			}
		})
	}
	t.Run("agent message qualify", func(t *testing.T) {
		command, _, _, _ := newTestAgentResumeCommand(t, newFakeResourceStore(t), newFakeTmux())
		var stdout, stderr bytes.Buffer
		err := command.Run([]string{"message", "qualify", "uid:agt-beta-codex", "-o", "json"}, &stdout, &stderr)
		if err == nil || !IsUsageError(err) || err.Error() != "agent message requires send or status" || stdout.Len() != 0 {
			t.Fatalf("qualify = %v stdout=%q, want an unknown-command refusal", err, stdout.String())
		}
	})
}

// A record that still holds the removed mode's annotation resumes as an
// ordinary Agent: the same launch as an unmarked one, and it takes a model.
func TestAgentResumeIgnoresTheOldReplyOnlyMark(t *testing.T) {
	const oldMark = "projmux.io/dialogue-reply-only"
	planner := agentLaunchArgvTestCommand(t)
	for _, flags := range [][]string{nil, {"--model", "opus", "--effort", "max"}} {
		_, plain := resumeClaudeAgentWithFlags(t, planner, map[string]string{}, flags...)
		store, marked := resumeClaudeAgentWithFlags(t, planner, map[string]string{oldMark: "on"}, flags...)
		if !slices.Equal(marked, plain) {
			t.Fatalf("resume %v of an old record launches %q, want %q", flags, marked, plain)
		}
		if agent, _ := store.registry.Agent("agt-beta-codex"); agent.Metadata.Annotations[oldMark] != "on" {
			t.Fatalf("resume %v dropped the old annotation: %v", flags, agent.Metadata.Annotations)
		}
	}
}
