package processhost

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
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

// codexCompacting starts a turn whose fixture answer puts a compaction on the
// wire, and waits until the host has read it.
func codexCompacting(t *testing.T, mode, prompt string) *CodexHandle {
	t.Helper()
	c, _, _ := codexStart(t, testHost(t, nil), mode)
	if err := c.Turn(context.Background(), codexAuthority(c), "first", prompt); err != nil {
		t.Fatal(err)
	}
	observeUntil(t, c.handle, func(s Snapshot) bool { return s.Compaction != nil && (s.Turn == "") == (prompt == "compact-idle") })
	return c
}

func deliverPeer(c *CodexHandle, operation, envelope string) (UserTurnDelivery, error) {
	return c.DeliverPeerContext(context.Background(), codexAuthority(c), operation, envelope, func(context.Context) error { return nil })
}

func TestCodexCompactionEndsWhenTheHostStartsATurn(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start func(*CodexHandle) error
	}{
		{"user turn", func(c *CodexHandle) error {
			return c.Turn(context.Background(), codexAuthority(c), "next", "hold")
		}},
		{"peer turn", func(c *CodexHandle) error {
			d, err := deliverPeer(c, "next", "hold")
			if err == nil && d.Mode != UserTurnStart {
				return fmt.Errorf("peer delivery mode %q", d.Mode)
			}
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := codexCompacting(t, "codex-peer-normal", "compact-idle")
			if err := tc.start(c); err != nil {
				t.Fatal(err)
			}
			if got := compactionOf(t, c.handle); got != nil {
				t.Fatalf("compaction left after a new turn: %+v", got)
			}
		})
	}
}

func TestCodexCompactionSurvivesInputThatStartsNoTurn(t *testing.T) {
	for _, tc := range []struct {
		name, prompt string
		send         func(*testing.T, *CodexHandle)
	}{
		{"steer", "compact-hold", func(t *testing.T, c *CodexHandle) {
			d, err := c.DeliverUserTurn(context.Background(), codexAuthority(c), "steer", "continue")
			if err != nil || d.Mode != UserTurnSteer {
				t.Fatalf("steer: %+v %v", d, err)
			}
		}},
		{"peer inject", "compact-hold", func(t *testing.T, c *CodexHandle) {
			d, err := deliverPeer(c, "inject", "context")
			if err != nil || d.Mode != PeerHistoryInject {
				t.Fatalf("inject: %+v %v", d, err)
			}
		}},
		{"refused user turn", "compact-idle", func(t *testing.T, c *CodexHandle) {
			if err := c.Turn(context.Background(), codexAuthority(c), "next", "refuse"); err == nil {
				t.Fatal("turn was not refused")
			}
		}},
		{"refused peer turn", "compact-idle", func(t *testing.T, c *CodexHandle) {
			if _, err := deliverPeer(c, "next", "refuse"); err == nil {
				t.Fatal("peer turn was not refused")
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := codexCompacting(t, "codex-peer-normal", tc.prompt)
			started := compactionOf(t, c.handle)
			tc.send(t, c)
			if got := compactionOf(t, c.handle); got == nil || !got.StartedAt.Equal(started.StartedAt) {
				t.Fatalf("input that started no turn changed it: %+v, want %+v", got, started)
			}
		})
	}
}

// The provider can put a compaction and the turn's start on the wire before it
// answers the request, so both are replayed after the host installed the turn.
func TestCodexCompactionReplayedBehindATurnStart(t *testing.T) {
	for _, path := range []string{"user turn", "peer turn"} {
		for _, tc := range []struct {
			prompt string
			kept   bool
		}{{"compact-first", false}, {"compact-first-owned", true}} {
			t.Run(path+"/"+tc.prompt, func(t *testing.T) {
				c, _, _ := codexStart(t, testHost(t, nil), "codex-peer-normal")
				var err error
				if path == "user turn" {
					err = c.Turn(context.Background(), codexAuthority(c), "first", tc.prompt)
				} else {
					_, err = deliverPeer(c, "first", tc.prompt)
				}
				if err != nil {
					t.Fatal(err)
				}
				read := func(part string) bool {
					return slices.ContainsFunc(eventsOf(c.handle, "provider-event"), func(e Event) bool { return bytes.Contains(e.Raw, []byte(part)) })
				}
				observeUntil(t, c.handle, func(s Snapshot) bool { return s.Turn != "" && read(`"early"`) && read(`"turn":{`) })
				if got := compactionOf(t, c.handle); (got != nil) != tc.kept {
					t.Fatalf("compaction: %+v, want kept=%t", got, tc.kept)
				}
			})
		}
	}
}

// feedClaudeLine passes one line through the bounded reader, as stdout does.
func feedClaudeLine(t *testing.T, p *Handle, frame string) {
	t.Helper()
	lines := &claudeLines{reader: bufio.NewReaderSize(strings.NewReader(frame+"\n"), 4096), limit: p.host.limits.FrameBytes}
	_, dropped, err := lines.next()
	if err != nil || dropped == nil {
		t.Fatalf("line was not over the limit: %v", err)
	}
	if err := p.consumeDropped(*dropped); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeCompactionReadsAnOversizeStatus(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		ends         bool
	}{
		{"explicit null", `"status":null,`, true},
		{"no status", "", false},
		{"null then replaced", `"status":null,"status":"compacting",`, false},
		{"null then an object", `"status":null,"status":{},`, false},
		{"replaced then null", `"status":"compacting","status":null,`, true},
		{"nested null", `"response":{"status":null},`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int64
			p := claudeHolding(t, &writes)
			feedClaude(t, p, claudeCompacting)
			large := strings.Repeat("A", p.host.limits.FrameBytes)
			feedClaudeLine(t, p, `{"type":"system","subtype":"status",`+tc.status+`"session_id":"session","compact_error":"`+large+`"}`)
			if got := compactionOf(t, p); (got == nil) != tc.ends {
				t.Fatalf("compaction: %+v, want ended=%t", got, tc.ends)
			}
			// The retained event is the same as before: a null status is not added.
			found := eventsOf(p, "provider-event")
			if last := found[len(found)-1].Raw; bytes.Contains(last, []byte(`"status":null`)) {
				t.Fatalf("dropped event gained a field: %s", last)
			}
		})
	}
}

func TestClaudeCompactionReadsAnEscapedStatus(t *testing.T) {
	var writes atomic.Int64
	p := claudeHolding(t, &writes)
	feedClaude(t, p, `{"type":"system","subtype":"status","status":"compact\u0069ng","session_id":"session"}`)
	if compactionOf(t, p) == nil {
		t.Fatal("escaped status did not start a compaction")
	}
}

// A skimmed line keeps no more than the fields it reads, however many distinct
// null members it names.
func TestClaudeLinesSkimRetainsNothingPerNullMember(t *testing.T) {
	var line strings.Builder
	line.WriteString(`{"status":null`)
	for i := range 10000 {
		fmt.Fprintf(&line, `,"member%d":null`, i)
	}
	line.WriteString("}\n")
	skim, ok := skimFrame(&lineSource{reader: bufio.NewReader(strings.NewReader(line.String()))})
	if !ok || !*skim.nullStatus {
		t.Fatalf("skim: ok=%t", ok)
	}
	state := reflect.ValueOf(skim)
	for i := range state.NumField() {
		if field := state.Field(i); field.Kind() == reflect.Map && field.Len() > len(skimPaths) {
			t.Fatalf("%s holds %d entries", state.Type().Field(i).Name, field.Len())
		}
	}
}
