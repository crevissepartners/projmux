package projmux

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/crevissepartners/projmux/internal/testutil/liveguard"
)

// Only the runner of an Agent delete adds the captured TMUX_TMPDIR; the other
// captured runners and the Agent launch environment do not carry it.
func TestDeleteAgentTmuxTmpdirStaysWithDelete(t *testing.T) {
	liveguard.RequireActive(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte("#!/bin/sh\nprintf '%s' \"${TMUX_TMPDIR-unset}\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("TMUX_TMPDIR", "/captured")
	c, err := NewClient(Options{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if value, ok := c.agentEnvironment["TMUX_TMPDIR"]; ok {
		t.Fatalf("Agent launch environment carries TMUX_TMPDIR=%q", value)
	}
	for _, tc := range []struct {
		name   string
		runner interface {
			Run(context.Context, string, ...string) ([]byte, error)
		}
		want string
	}{
		{"agent delete", deleteAgentTmuxRunner{frozenTurnRunner{c}}, "/captured"},
		{"frozen", frozenTurnRunner{c}, "unset"},
		{"turn", turnRunner{c}, "unset"},
	} {
		output, err := tc.runner.Run(context.Background(), "tmux", "display-message")
		if err != nil || string(output) != tc.want {
			t.Errorf("%s: TMUX_TMPDIR = %q, %v, want %q", tc.name, output, err, tc.want)
		}
	}
}
