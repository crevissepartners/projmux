package app

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// A wake that fails after the provider was given the text must not read as a
// refusal: a question answer is sent again on a refusal and would arrive twice.
func TestDetachedProcessResumeWakeHandoffOutcomeCLI(t *testing.T) {
	const marker = "wake-handoff-marker"
	for _, tc := range []struct {
		name, provider, script, old, replacement string
		unknown                                  bool
	}{
		// Claude has the input from its init on. An init for another session
		// fails the resume after one.
		{"claude dies before init", "claude", "provider.py", " frame=json.loads(line)", " if '" + marker + "' in line: os._exit(0)\n frame=json.loads(line)", false},
		{"claude fails after init", "claude", "provider.py", " frame=json.loads(line)", " if '" + marker + "' in line:print(json.dumps({'type':'system','subtype':'init','session_id':'foreign-session'}),flush=True);continue\n frame=json.loads(line)", true},
		{"codex dies after reading", "codex", "codex-provider.py", "  turn+=1;", "  if '" + marker + "' in line: os._exit(0)\n  turn+=1;", true},
		{"codex refuses the turn", "codex", "codex-provider.py", "  turn+=1;", "  if '" + marker + "' in line:emit({'id':n['id'],'error':{'code':-32000,'message':'refused'}});continue\n  turn+=1;", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, tc.provider)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", tc.provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "initial"))
			awaitDetachedInitialConversation(t, ctx, f, first.ref)
			first.shutdown(t)
			awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			path := filepath.Join(f.root, tc.script)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(path, []byte(patchFixture(t, string(raw), tc.old, tc.replacement)), 0o600); err != nil {
				t.Fatal(err)
			}
			cleanupDetachedResume(t, f, first.ref)
			detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--wait-for-peer", "--detach")
			detachedResumeCLI(t, ctx, f, "agent", "message", "send", first.ref, "--source", first.ref, "--message-ref", "wake-handoff", "--", marker)
			var receipt struct{ Delivery coremessage.Delivery }
			processCLIUntil(t, ctx, func() bool {
				out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "status", "wake-handoff", "-o", "json").Output()
				return err == nil && json.Unmarshal(out, &receipt) == nil && receipt.Delivery.State.Terminal()
			})
			got := receipt.Delivery
			if got.State != coremessage.StateFailed || got.OutcomeUnknown != tc.unknown || (got.Reason == "provider-handoff-outcome-unknown") != tc.unknown {
				t.Fatalf("delivery = %+v, want failed with unknown=%t", got, tc.unknown)
			}
		})
	}
}
