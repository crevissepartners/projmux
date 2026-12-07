package processhost

import (
	"bytes"
	"context"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
)

// The frames follow the shapes the providers emit: a Claude system status
// frame and a Codex contextCompaction item.
const (
	claudeCompacting      = `{"type":"system","subtype":"status","status":"compacting","session_id":"session","uuid":"u1"}`
	claudeCompacted       = `{"type":"system","subtype":"status","status":null,"compact_result":"success","session_id":"session","uuid":"u2"}`
	claudeCompactFailed   = `{"type":"system","subtype":"status","status":null,"compact_result":"failed","compact_error":"fixture","session_id":"session","uuid":"u3"}`
	claudeStatusIdle      = `{"type":"system","subtype":"status","status":null,"session_id":"session","uuid":"u4"}`
	claudeCompactBoundary = `{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"auto","pre_tokens":1},"session_id":"session","uuid":"u5"}`
	claudeStatusUnrelated = `{"type":"system","subtype":"status","permissionMode":"default","session_id":"session","uuid":"u6"}`
	claudeCompactResult   = `{"type":"result","subtype":"success","session_id":"session"}`
)

// countingHost counts the transactions that write the Registry.
func countingHost(t *testing.T, writes *atomic.Int64) *Host {
	t.Helper()
	return testHost(t, func(tx *Transactions, _ *Limits) {
		tx.Reserve = func(context.Context, Binding) error { writes.Add(1); return nil }
		tx.Commit = func(context.Context, Binding, string) error { writes.Add(1); return nil }
	})
}

func compactionOf(t *testing.T, p *Handle) *Compaction {
	t.Helper()
	s, err := p.Observe(binding())
	if err != nil {
		t.Fatal(err)
	}
	return s.Compaction
}

// requireProviderEvent checks that the provider's frame still leaves unchanged.
func requireProviderEvent(t *testing.T, p *Handle, payload []byte) {
	t.Helper()
	found := eventsOf(p, "provider-event")
	if len(found) == 0 || !bytes.Equal(found[len(found)-1].Raw, payload) {
		t.Fatalf("provider event lost for %s: %+v", payload, found)
	}
}

func claudeHolding(t *testing.T, writes *atomic.Int64) *Handle {
	t.Helper()
	p := start(t, countingHost(t, writes), "normal")
	turn(t, p, "first", "hold")
	observeUntil(t, p, func(s Snapshot) bool { return s.State == "ready" })
	return p
}

func feedClaude(t *testing.T, p *Handle, frame string) {
	t.Helper()
	if err := p.consume([]byte(frame)); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeCompactionFollowsStatusFrames(t *testing.T) {
	for _, tc := range []struct{ name, end string }{
		{"status null with result", claudeCompacted},
		{"status null with error", claudeCompactFailed},
		{"status null alone", claudeStatusIdle},
		{"boundary", claudeCompactBoundary},
		{"turn result", claudeCompactResult},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int64
			p := claudeHolding(t, &writes)
			if got := compactionOf(t, p); got != nil {
				t.Fatalf("compaction before any status: %+v", got)
			}
			bound := writes.Load()
			before := time.Now().UTC()
			feedClaude(t, p, claudeCompacting)
			requireProviderEvent(t, p, []byte(claudeCompacting))
			started := compactionOf(t, p)
			if started == nil || started.StartedAt.Before(before.Truncate(0)) || started.StartedAt.After(time.Now()) || started.StartedAt.Location() != time.UTC {
				t.Fatalf("start: %+v", started)
			}
			// A repeated status and a status frame without a status keep it.
			feedClaude(t, p, claudeCompacting)
			feedClaude(t, p, claudeStatusUnrelated)
			if got := compactionOf(t, p); got == nil || !got.StartedAt.Equal(started.StartedAt) {
				t.Fatalf("start moved: %+v, want %+v", got, started)
			}
			feedClaude(t, p, tc.end)
			if got := compactionOf(t, p); got != nil {
				t.Fatalf("compaction left: %+v", got)
			}
			if tc.end != claudeCompactResult {
				requireProviderEvent(t, p, []byte(tc.end))
			}
			if writes.Load() != bound {
				t.Fatalf("compaction wrote the Registry: %d, want %d", writes.Load(), bound)
			}
		})
	}
}

func TestClaudeCompactionEndsWithTheProvider(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(*testing.T, *Handle, Snapshot)
	}{
		{"provider exit", func(t *testing.T, _ *Handle, s Snapshot) {
			if err := syscall.Kill(s.PID, syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
		}},
		{"owner stop", func(t *testing.T, p *Handle, _ Snapshot) {
			if err := p.Stop(binding()); err != nil {
				t.Fatal(err)
			}
			if got := compactionOf(t, p); got != nil {
				t.Fatalf("compaction while stopping: %+v", got)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int64
			p := claudeHolding(t, &writes)
			bound := writes.Load()
			feedClaude(t, p, claudeCompacting)
			s, err := p.Observe(binding())
			if err != nil || s.Compaction == nil {
				t.Fatalf("start: %+v %v", s, err)
			}
			tc.end(t, p, s)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			final, err := p.Wait(ctx, binding())
			if err != nil || final.Exit == nil || final.Compaction != nil {
				t.Fatalf("final: %+v %v", final, err)
			}
			if writes.Load() != bound {
				t.Fatalf("compaction wrote the Registry: %d, want %d", writes.Load(), bound)
			}
		})
	}
}

func compactionItem(method, turn, id, kind string) codexappserver.Notification {
	params := `{"threadId":"thread","turnId":"` + turn + `","item":{"id":"` + id + `","type":"` + kind + `"},"startedAtMs":1}`
	return codexappserver.Notification{Method: method, Params: []byte(params)}
}

func codexHolding(t *testing.T, writes *atomic.Int64) (*CodexHandle, string) {
	t.Helper()
	c, _, _ := codexStart(t, countingHost(t, writes), "codex-normal")
	if err := c.Turn(context.Background(), codexAuthority(c), "first", "hold"); err != nil {
		t.Fatal(err)
	}
	// The turn/started notification can be read after the turn/start reply set
	// the turn. Wait for it so a later injected notification cannot overtake it.
	s := observeUntil(t, c.handle, func(s Snapshot) bool {
		return s.Turn != "" && slices.ContainsFunc(eventsOf(c.handle, "provider-event"), func(e Event) bool {
			return bytes.Contains(e.Raw, []byte(`"turn":{"id":"`+s.Turn+`"}`))
		})
	})
	return c, s.Turn
}

func turnNotification(method, turn string) codexappserver.Notification {
	return codexappserver.Notification{Method: method, Params: []byte(`{"threadId":"thread","turn":{"id":"` + turn + `"}}`)}
}

// The turn/started of the running turn is not a new turn, even read late.
func TestCodexCompactionSurvivesItsTurnStarted(t *testing.T) {
	var writes atomic.Int64
	c, turnID := codexHolding(t, &writes)
	feedCodex(t, c, compactionItem("item/started", turnID, "compaction-1", "contextCompaction"))
	started := compactionOf(t, c.handle)
	feedCodex(t, c, turnNotification("turn/started", turnID))
	if got := compactionOf(t, c.handle); started == nil || got == nil || !got.StartedAt.Equal(started.StartedAt) {
		t.Fatalf("running turn ended its compaction: %+v, want %+v", got, started)
	}
}

func feedCodex(t *testing.T, c *CodexHandle, n codexappserver.Notification) {
	t.Helper()
	if err := c.handle.adapter.(*codexAdapter).consume(n); err != nil {
		t.Fatal(err)
	}
}

func TestCodexCompactionFollowsItsItem(t *testing.T) {
	var writes atomic.Int64
	c, turnID := codexHolding(t, &writes)
	p := c.handle
	bound := writes.Load()

	feedCodex(t, c, compactionItem("item/started", turnID, "other", "agentMessage"))
	if got := compactionOf(t, p); got != nil {
		t.Fatalf("another item started a compaction: %+v", got)
	}
	begin := compactionItem("item/started", turnID, "compaction-1", "contextCompaction")
	feedCodex(t, c, begin)
	requireProviderEvent(t, p, begin.Params)
	started := compactionOf(t, p)
	if started == nil || started.StartedAt.IsZero() || started.StartedAt.Location() != time.UTC {
		t.Fatalf("start: %+v", started)
	}
	feedCodex(t, c, compactionItem("item/completed", turnID, "other", "agentMessage"))
	feedCodex(t, c, begin)
	if got := compactionOf(t, p); got == nil || !got.StartedAt.Equal(started.StartedAt) {
		t.Fatalf("another completion or a replay changed it: %+v, want %+v", got, started)
	}
	end := compactionItem("item/completed", turnID, "compaction-1", "contextCompaction")
	feedCodex(t, c, end)
	requireProviderEvent(t, p, end.Params)
	if got := compactionOf(t, p); got != nil {
		t.Fatalf("compaction left: %+v", got)
	}
	if writes.Load() != bound {
		t.Fatalf("compaction wrote the Registry: %d, want %d", writes.Load(), bound)
	}
}

func TestCodexCompactionEndsWithTurnAndProvider(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(*testing.T, *CodexHandle, string)
	}{
		{"turn completed", func(t *testing.T, c *CodexHandle, turn string) {
			feedCodex(t, c, turnNotification("turn/completed", turn))
		}},
		{"next turn started", func(t *testing.T, c *CodexHandle, turn string) {
			// An item that names no turn can outlive the completed one.
			feedCodex(t, c, turnNotification("turn/completed", turn))
			feedCodex(t, c, compactionItem("item/started", "", "compaction-2", "contextCompaction"))
			if compactionOf(t, c.handle) == nil {
				t.Fatal("compaction did not start")
			}
			feedCodex(t, c, turnNotification("turn/started", "next"))
		}},
		{"provider exit", func(t *testing.T, c *CodexHandle, _ string) {
			s, err := c.Observe(binding())
			if err != nil {
				t.Fatal(err)
			}
			if err = syscall.Kill(s.PID, syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err = c.Wait(ctx, binding()); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int64
			c, turnID := codexHolding(t, &writes)
			bound := writes.Load()
			feedCodex(t, c, compactionItem("item/started", turnID, "compaction-1", "contextCompaction"))
			if compactionOf(t, c.handle) == nil {
				t.Fatal("compaction did not start")
			}
			tc.end(t, c, turnID)
			if got := compactionOf(t, c.handle); got != nil {
				t.Fatalf("compaction left: %+v", got)
			}
			if writes.Load() != bound {
				t.Fatalf("compaction wrote the Registry: %d, want %d", writes.Load(), bound)
			}
		})
	}
}
