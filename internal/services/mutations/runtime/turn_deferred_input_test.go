package runtime

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
)

// The first input is recorded against the provider's conversation: a Claude
// session or a Codex thread.
func TestDeferredInputRecordsTheProviderConversation(t *testing.T) {
	live, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name            string
		provider        string
		session, thread string
		wantKey         string
	}{
		{name: "claude records the session", provider: "claude", session: "session", wantKey: "session"},
		{name: "codex records the thread", provider: "codex", thread: "thread", wantKey: "thread"},
		{name: "claude without a session records nothing", provider: "claude"},
		{name: "codex without a thread records nothing", provider: "codex"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			registry, agent := deferredLaneFixture(tc.provider, true)
			session := registry.Panes[0].Status.ProcessSession
			session.SessionID, session.ThreadID = tc.session, tc.thread
			uid := agent.Metadata.UID
			claim := DeferredClaimRecord{Version: 1, Agent: uid, Binding: session.Binding, Provider: tc.provider, Session: tc.session, Thread: tc.thread, Process: live, Nonce: "nonce"}
			path := filepath.Join(t.TempDir(), "state", "registry", "registry.json")
			unlock, err := LockDeferredClaim(DeferredClaimPath(path, uid))
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()

			_, err = DeferredUserAdmission{
				RegistryPath: path,
				Load:         func() (coremetadata.Registry, error) { return registry, nil },
				Now:          time.Now,
				NewOperation: func() (string, error) { return "operation", nil },
				HeldPeer:     func(DeferredClaimRecord) error { return nil },
			}.Accept(uid, "hello", claim)
			if tc.wantKey == "" {
				if err != ErrDeferredInputTarget {
					t.Fatalf("accept = %v, want %v", err, ErrDeferredInputTarget)
				}
				if _, statErr := os.Stat(DeferredStatePath(path, "deferred-inputs", uid)); !os.IsNotExist(statErr) {
					t.Fatalf("a refused input was recorded: %v", statErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			input, err := ReadDeferredInput(path, uid)
			if err != nil {
				t.Fatalf("read the recorded input: %v", err)
			}
			if input == nil || input.Session != tc.wantKey || input.Text != "hello" {
				t.Fatalf("recorded input = %+v, want conversation %q", input, tc.wantKey)
			}
			recipe := input.Recipe
			if !input.Matches(claim, recipe) {
				t.Fatal("the input does not match the claim it was recorded for")
			}
			other := claim
			if tc.provider == "codex" {
				other.Thread = "another-thread"
			} else {
				other.Session = "another-session"
			}
			if input.Matches(other, recipe) {
				t.Fatal("the input matches another conversation")
			}
		})
	}
}
