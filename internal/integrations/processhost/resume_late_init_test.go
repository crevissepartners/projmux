package processhost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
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
		switch mode {
		case "resume-claude-silent":
			time.Sleep(time.Minute)
			return
		case "resume-claude-garbled-silent":
			fmt.Println("{no")
			return
		case "resume-claude-held-output":
			// An escaped child keeps stdout open, so the host cannot read it
			// to its end.
			leaf := exec.Command(os.Args[0], "processhost-escaped-leaf", os.Getenv("PROCESSHOST_RELEASE_FILE"))
			leaf.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			leaf.Stdout = os.Stdout
			if err := leaf.Start(); err != nil {
				panic(err)
			}
			return
		case "resume-claude-garbled":
			// The unreadable frame stops the provider before its init.
			fmt.Println("{no")
			time.Sleep(200 * time.Millisecond)
		default:
			time.Sleep(lateInit)
		}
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
	for mode, unknown := range map[string]bool{
		"resume-claude-late-init": true, "resume-claude-silent": false,
		// The frame that stopped the provider does not hide a later init.
		"resume-claude-garbled": true, "resume-claude-garbled-silent": false,
		// Output left unread could have held the init.
		"resume-claude-held-output": true,
	} {
		t.Run(mode, func(t *testing.T) {
			command := fixtureCommand(mode)
			release := filepath.Join(t.TempDir(), "release")
			command.Env = append(command.Env, "PROCESSHOST_RELEASE_FILE="+release)
			defer func() { _ = os.WriteFile(release, nil, 0o600) }()
			p, err := lateInitHost(t).ResumeClaude(context.Background(), Launch{Binding: resumedBinding(), Command: command}, lateInitRecord(), "new-turn", "ordinary")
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
