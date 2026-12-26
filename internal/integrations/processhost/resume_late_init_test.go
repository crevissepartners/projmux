package processhost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

// The late fixture answers its first input with init only after lateInit, even
// when its input is already closed. The silent one never sends an init.
const (
	lateInitStartup = 2 * time.Second
	lateInit        = lateInitStartup + 700*time.Millisecond
)

func lateInitClaudeFixture(mode string) {
	scanner := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var n struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(scanner.Bytes(), &n)
		if n.Type != "user" {
			continue
		}
		if mode == "resume-claude-silent" {
			time.Sleep(time.Minute)
			return
		}
		time.Sleep(lateInit)
		_ = out.Encode(map[string]any{"type": "system", "subtype": "init", "session_id": "session"})
		_ = out.Encode(map[string]any{"type": "result", "subtype": "success", "session_id": "session"})
	}
}

func lateInitHost(t *testing.T) *Host {
	t.Helper()
	return testHost(t, func(_ *Transactions, l *Limits) { l.Startup, l.Grace = lateInitStartup, 2*time.Second })
}

func lateInitRecord() SessionRecord {
	return SessionRecord{Provider: "claude", Binding: binding(), Connection: "old", Session: "session"}
}

// An init that arrives after the limit, while the provider is being stopped,
// means Claude has the input: the failure is unknown, not a refusal. A provider
// that ends without one refused it.
func TestResumeClaudeInitWhileStoppingLeavesTheInputUnknown(t *testing.T) {
	for mode, unknown := range map[string]bool{"resume-claude-late-init": true, "resume-claude-silent": false} {
		t.Run(mode, func(t *testing.T) {
			p, err := lateInitHost(t).ResumeClaude(context.Background(), Launch{Binding: resumedBinding(), Command: fixtureCommand(mode)}, lateInitRecord(), "new-turn", "ordinary")
			if !errors.Is(err, ErrResumeRefused) || errors.Is(err, ErrResumeInputUnknown) != unknown {
				t.Fatalf("unknown=%t: %v", errors.Is(err, ErrResumeInputUnknown), err)
			}
			if p == nil {
				t.Fatal("no handle")
			}
			if s, _ := p.Observe(p.launch.Binding); s.Exit == nil {
				t.Fatalf("provider survived: %+v", s)
			}
		})
	}
}
