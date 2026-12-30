package processhost

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// A provider may produce a burst of stdout before it reads stdin again.
// Put an oversized method-not-found reply ahead of even small control writes.
func duplexFixture(in *bufio.Scanner, out *json.Encoder, mode string, id int) {
	update := func(text string) {
		_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": agyID, "update": map[string]string{"sessionUpdate": "agent_message_chunk", "text": text}}})
	}
	_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "fixture/unknown", "id": strings.Repeat("x", 256<<10)})
	// Wait for the first byte of the oversized reply: the ACP writer is now occupied.
	var prefix [1]byte
	if n, err := os.Stdin.Read(prefix[:]); n != 1 || err != nil || prefix[0] != '{' {
		os.Exit(74)
	}
	if mode != "duplex-text" {
		emitTestPermission(out, 71)
	}
	update("start")
	for {
		if _, err := os.Stat("go"); err == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	for range 8 {
		update(strings.Repeat("y", 64<<10))
	}
	var unknown struct{ Error struct{ Code int } }
	if !in.Scan() || json.Unmarshal(append(prefix[:], in.Bytes()...), &unknown) != nil || unknown.Error.Code != -32601 {
		os.Exit(70)
	}
	end := func(n int) {
		_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": n, "result": map[string]string{"stopReason": "end_turn"}})
	}
	if mode == "duplex-text" {
		for range 2 {
			var steer struct {
				Method string
				ID     int
				Params struct{ Prompt []struct{ Text string } }
			}
			if !in.Scan() || json.Unmarshal(in.Bytes(), &steer) != nil || steer.Method != "session/prompt" || len(steer.Params.Prompt) != 1 || len(steer.Params.Prompt[0].Text) != 50<<10 {
				os.Exit(71)
			}
			end(steer.ID)
		}
	} else {
		want := "selected"
		if mode == "duplex-interrupt" {
			var cancel struct{ Method string }
			if !in.Scan() || json.Unmarshal(in.Bytes(), &cancel) != nil || cancel.Method != "session/cancel" {
				os.Exit(72)
			}
			want = "cancelled"
		}
		var response struct {
			ID     int
			Result struct {
				Outcome struct{ Outcome, OptionID string }
			}
		}
		if !in.Scan() || json.Unmarshal(in.Bytes(), &response) != nil || response.ID != 71 || response.Result.Outcome.Outcome != want || want == "selected" && response.Result.Outcome.OptionID != "deny" {
			os.Exit(73)
		}
	}
	end(id)
}

func TestAntigravityDuplexWrites(t *testing.T) {
	for _, mode := range []string{"duplex-text", "duplex-interrupt", "duplex-answer"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			launch := agyLaunch(t, "new")
			b := launch.Binding
			h, err := testHost(t, func(_ *Transactions, l *Limits) { l.Write = 2 * time.Second }).StartAntigravity(ctx, launch, AntigravityConfig{Permissions: true})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = h.Stop(b); _, _ = h.Wait(ctx, b) }()
			auth := Authority{Binding: b, Connection: b.Operation, Session: agyID}
			if err := h.Turn(ctx, auth, "start", mode); err != nil {
				t.Fatal(err)
			}
			sent := false
			for {
				ch, err := h.Changed(b)
				if err != nil {
					t.Fatal(err)
				}
				events, s, err := h.Events(b, 0)
				if err != nil || s.State != "ready" {
					t.Fatal(s.State, s.Failure, err)
				}
				updates := 0
				var decisions []string
				for _, event := range events {
					switch event.Kind {
					case "provider-event":
						updates++
					case "control-answered", "control-expired", "steer-result":
						decisions = append(decisions, event.Kind)
					}
				}
				if s.Turn == "" {
					want := map[string]string{"duplex-text": "steer-result steer-result", "duplex-interrupt": "control-expired", "duplex-answer": "control-answered"}[mode]
					if !sent || updates != 9 || strings.Join(decisions, " ") != want || events[len(events)-1].Kind != "turn-result" {
						t.Fatal(sent, updates, decisions)
					}
					return
				}
				if !sent && updates > 0 {
					sent = true
					if err := os.WriteFile(launch.Command.Dir+"/go", nil, 0600); err != nil {
						t.Fatal(err)
					}
					switch mode {
					case "duplex-text":
						for _, op := range []string{"first", "second"} {
							if _, err := h.Deliver(ctx, auth, op, "start", strings.Repeat("x", 50<<10), true); err != nil {
								t.Fatal(err)
							}
						}
					case "duplex-interrupt":
						err = h.Interrupt(ctx, auth, "start")
					case "duplex-answer":
						if len(s.Pending) != 1 {
							t.Fatal("missing permission")
						}
						err = h.RespondPermission(ctx, auth, s.Pending[0], Response{Deny: "no"})
					}
					if err != nil {
						t.Fatal(err)
					}
					continue
				}
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-ch:
				}
			}
		})
	}
}
