package processhost

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
)

func grokLaunch(t *testing.T, mode string) Launch {
	t.Helper()
	launch := agyLaunch(t, mode)
	dir := launch.Command.Dir
	cmd := GrokCommand(os.Args[0], dir, []string{"HOME=" + dir, "TMUX_PANE=%9", "XAI_API_KEY=key", "GROK_HOME=/g", "GROK_TELEMETRY_ENABLED=false", "GROK_CLAUDE_HOOKS_ENABLED=true"})
	if !slices.Equal(cmd.Env, []string{"HOME=" + dir, "GROK_HOME=/g", "GROK_TELEMETRY_ENABLED=false", "GROK_CLAUDE_HOOKS_ENABLED=false"}) || !slices.Equal(cmd.Args, []string{"agent", "--no-leader", "stdio"}) {
		t.Fatalf("command = %q env = %q", cmd.Args, cmd.Env)
	}
	launch.Command.Args = cmd.Args
	return launch
}

func TestGrokHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	host := testHost(t, nil)
	cfg := AntigravityConfig{Provider: "grok"}
	if _, err := host.StartAntigravity(ctx, agyLaunch(t, "image"), cfg); err == nil {
		t.Fatal("grok accepted the agy command")
	}
	launch := grokLaunch(t, "image")
	if _, err := host.StartAntigravity(ctx, launch, AntigravityConfig{Provider: "other"}); err == nil {
		t.Fatal("accepted an unknown provider")
	}
	b := launch.Binding
	// The fixture offers images in this mode; a Grok host still refuses them.
	h, err := host.StartAntigravity(ctx, launch, cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, s, err := h.Events(b, 0)
	if err != nil || s.Provider != "grok" || h.SupportsImages() {
		t.Fatalf("%+v images=%t %v", s, h.SupportsImages(), err)
	}
	a := Authority{Binding: b, Session: agyID, Connection: b.Operation}
	if _, err := h.ImageTurn(ctx, a, "image", "", "look", [][]byte{[]byte("GIF89a")}, UserTurnStart); !errors.Is(err, antigravity.ErrImagesUnsupported) {
		t.Fatal(err)
	}
	if err := h.Stop(b); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Wait(ctx, b); err != nil {
		t.Fatal(err)
	}
	record := RecordSession("grok", s)
	if record.Availability() != "resumable" {
		t.Fatal(record.Availability())
	}
	if _, err := host.ResumeAntigravity(ctx, agyLaunch(t, "load"), AntigravityConfig{}, record); !errors.Is(err, ErrResumeRefused) {
		t.Fatal("agy resumed a grok conversation", err)
	}
}

// Grok writes a subagent's updates under that subagent's own session.
func TestGrokIgnoresSubagentUpdate(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	launch := grokLaunch(t, "new")
	b := launch.Binding
	h, err := testHost(t, nil).StartAntigravity(ctx, launch, AntigravityConfig{Provider: "grok"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Stop(b); _, _ = h.Wait(ctx, b) }()
	a := Authority{Binding: b, Session: agyID, Connection: b.Operation}
	if err := h.Turn(ctx, a, "first", "subagent"); err != nil {
		t.Fatal(err)
	}
	for {
		events, s, err := h.Events(b, 0)
		if err != nil || s.State != "ready" {
			t.Fatal(s, err)
		}
		if slices.ContainsFunc(events, func(e Event) bool { return e.Kind == "provider-event" }) {
			t.Fatal("subagent output reached the reader")
		}
		if events[len(events)-1].Kind == "turn-result" {
			break
		}
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := h.Turn(ctx, a, "held", "append"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Deliver(ctx, a, "steer", "held", "append", true); !errors.Is(err, ErrStale) {
		t.Fatal("grok accepted input to a running turn", err)
	}
}
