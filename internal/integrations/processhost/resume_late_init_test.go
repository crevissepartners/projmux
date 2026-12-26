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
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The late fixture answers its first input with init only after lateInit, even
// when its input is already closed. The silent one never sends an init.
const (
	lateInitStartup = 2 * time.Second
	lateInit        = lateInitStartup + 700*time.Millisecond
	// largeLineLimit keeps the dropped-line fixture small.
	largeLineLimit = 1024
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
		case "resume-claude-no-init":
			// A frame the host refuses that says itself it is not an init.
			fmt.Println(`{"type":"result","subtype":"success","session_id":"another"}`)
			return
		case "resume-claude-large-untyped":
			// Too long to keep and without a type: it could be anything.
			fmt.Println(`{"pad":"` + strings.Repeat("a", 2*largeLineLimit) + `"}`)
			return
		case "resume-claude-odd-init":
			// An init the host cannot decode whole.
			fmt.Println(`{"type":"system","subtype":"init","session_id":"session","response":"ok"}`)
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
			if err := os.WriteFile(os.Getenv("PROCESSHOST_LEAF_FILE"), []byte(strconv.Itoa(leaf.Process.Pid)), 0o600); err != nil {
				panic(err)
			}
			return
		case "resume-claude-garbled":
			// The unreadable frame stops the provider before its init.
			fmt.Println("{no")
			time.Sleep(200 * time.Millisecond)
		case "resume-claude-unbound-init", "resume-claude-unbound-no-init":
			// A readable frame that no session is bound to yet stops the
			// provider: only the lines after it say whether init followed.
			fmt.Println(`{"type":"control_request","request_id":"r","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{}}}`)
			if mode == "resume-claude-unbound-no-init" {
				return
			}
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

// escapedLeafEnv names the files through which a fixture's escaped child is
// released. The child is gone before the test's temporary directory is, so that
// it cannot miss its release.
func escapedLeafEnv(t *testing.T) []string {
	t.Helper()
	if err := prepareReaper(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	release, leafFile := filepath.Join(dir, "release"), filepath.Join(dir, "leaf")
	t.Cleanup(func() {
		_ = os.WriteFile(release, nil, 0o600)
		raw, err := os.ReadFile(leafFile)
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		leaf, convErr := strconv.Atoi(string(raw))
		if err != nil || convErr != nil {
			t.Error("fixture leaf unreadable", err, convErr)
			return
		}
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			var status syscall.WaitStatus
			_, _ = syscall.Wait4(leaf, &status, syscall.WNOHANG, nil)
			if syscall.Kill(leaf, 0) == syscall.ESRCH {
				return
			}
		}
		t.Error("fixture leaf did not exit after release")
	})
	return []string{"PROCESSHOST_RELEASE_FILE=" + release, "PROCESSHOST_LEAF_FILE=" + leafFile}
}

// An init that arrives after the limit, while the provider is being stopped,
// means Claude has the input: the failure is unknown, not a refusal. A provider
// that ends without one refused it.
func TestResumeClaudeInitWhileStoppingLeavesTheInputUnknown(t *testing.T) {
	for mode, unknown := range map[string]bool{
		"resume-claude-late-init": true, "resume-claude-silent": false,
		// The frame that stopped the provider does not hide a later init, or the
		// init that it is itself. One nobody can read could have been it.
		"resume-claude-garbled": true, "resume-claude-garbled-silent": true,
		"resume-claude-odd-init": true, "resume-claude-no-init": false,
		"resume-claude-large-untyped": true,
		// A pair that differs only in the init after a readable refused frame.
		"resume-claude-unbound-init": true, "resume-claude-unbound-no-init": false,
		// Output left unread could have held the init.
		"resume-claude-held-output": true,
	} {
		t.Run(mode, func(t *testing.T) {
			command := fixtureCommand(mode)
			command.Env = append(command.Env, escapedLeafEnv(t)...)
			host := lateInitHost(t)
			if mode == "resume-claude-large-untyped" {
				host.limits.FrameBytes = largeLineLimit
			}
			p, err := host.ResumeClaude(context.Background(), Launch{Binding: resumedBinding(), Command: command}, lateInitRecord(), "new-turn", "ordinary")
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

// A turn refused before anything reached the pipe leaves no doubt about the
// input, even when the provider's output could not be read to its end.
func TestResumeClaudeRefusedBeforeTheWriteIsNotUnknown(t *testing.T) {
	refused := errors.New("binding is no longer current")
	host := testHost(t, func(tx *Transactions, l *Limits) {
		l.Grace = time.Second
		tx.Current = func(context.Context, Binding) error { return refused }
	})
	command := fixtureCommand("escaped-stdout")
	command.Env = append(command.Env, escapedLeafEnv(t)...)
	_, err := host.ResumeClaude(context.Background(), Launch{Binding: resumedBinding(), Command: command}, lateInitRecord(), "new-turn", "ordinary")
	if !errors.Is(err, refused) || errors.Is(err, ErrResumeInputUnknown) {
		t.Fatalf("unknown=%t: %v", errors.Is(err, ErrResumeInputUnknown), err)
	}
}
