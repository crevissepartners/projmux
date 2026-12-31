package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// A process Antigravity Agent exchanges messages with a process Codex and a
// process Claude Agent through the built CLI. The ACP server records the
// payload of every prompt that carries a peer message, by the payload.
func TestAntigravityMessagesCLI(t *testing.T) {
	codex := newProcessCodexCreateCLI(t)
	prepareProcessCodexPeerCLI(t, codex.processCreateCLI)
	f := codex.processCreateCLI
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	trace := filepath.Join(f.root, "acp-messages.jsonl")
	script := patchFixture(t, agyOwnerFixture, "  if text=='hold':continue", fmt.Sprintf(`  at=text.find('{"authority":')
  frame=json.loads(text[at:]) if at>=0 else {}
  if frame:open(%q,'a').write(json.dumps(frame)+'\n')
  if frame.get('payload')=='join':
   first=n['id']
   continue
  if frame.get('payload')=='joined':emit(id=first,result={'stopReason':'end_turn'})
  if frame.get('payload')=='permit':
   emit(method='session/request_permission',id='p',params=dict(sessionId=sid,toolCall=dict(toolCallId='edit',title='Demo'),options=[dict(optionId='yes',name='Once',kind='allow_once')]))
   answer=json.loads(next(sys.stdin))
   assert answer['id']=='p' and answer['result']['outcome']['optionId']=='yes',answer`, trace))
	if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	agy := startResumeCLIInvocation(t, ctx, f, f.args("--name", "agy", "--provider", aiModeAntigravity, "--profile", "none", "--", "do task"))
	peers := map[string]*processResumeCLIInvocation{
		aiModeClaude: startResumeCLIInvocation(t, ctx, f, f.args("--name", "claude", "--", "ordinary")),
		aiModeCodex:  startResumeCLIInvocation(t, ctx, f, codex.args("--name", "codex")),
	}
	run := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, f.binary, append([]string{"agent"}, args...)...).CombinedOutput()
		return string(out), err
	}
	send := func(target, source, payload string, extra ...string) (ref, state, reason string) {
		t.Helper()
		var out string
		var err error
		args := append([]string{"message", "send", target, "--source", source}, extra...)
		// A Claude source is not ready until its helper has registered.
		processCLIUntil(t, ctx, func() bool {
			out, err = run(append(args, "--", payload)...)
			return err == nil || !strings.Contains(out, "is not eligible") && !strings.Contains(out, "unconfirmed")
		})
		if err != nil {
			t.Fatal(payload, out, err)
		}
		fields := strings.Split(strings.TrimSpace(out), "\t")
		return fields[0], fields[1], strings.Join(fields[2:], "\t")
	}
	delivered := func(ref string) (reason string) {
		t.Helper()
		processCLIUntil(t, ctx, func() bool {
			out, err := run("message", "status", ref, "-o", "json")
			var receipt struct {
				Delivery struct{ State, Reason string }
			}
			if err != nil || json.Unmarshal([]byte(out), &receipt) != nil {
				t.Fatal(out, err)
			}
			reason = receipt.Delivery.Reason
			switch receipt.Delivery.State {
			case "accepted", "held":
				return false
			case "delivered":
				return true
			}
			t.Fatal(out)
			return false
		})
		return reason
	}
	received := func(payload string) map[string]any {
		t.Helper()
		var got map[string]any
		processCLIUntil(t, ctx, func() bool {
			raw, _ := os.ReadFile(trace)
			for line := range strings.Lines(string(raw)) {
				var frame map[string]any
				if json.Unmarshal([]byte(line), &frame) == nil && strings.Contains(fmt.Sprint(frame["payload"]), payload) {
					got = frame
					return true
				}
			}
			return false
		})
		return got
	}

	for provider, peer := range peers {
		ref, state, _ := send(agy.ref, peer.ref, "from "+provider)
		if state != "delivered" {
			t.Fatal(provider, state)
		}
		frame := received("from " + provider)
		source, _ := frame["source"].(map[string]any)
		if frame["authority"] != "untrusted-coordination-only" || frame["messageRef"] != ref || source["agentUID"] != strings.TrimPrefix(peer.ref, "uid:") {
			t.Fatal(frame)
		}
		reply, _, _ := send(peer.ref, agy.ref, "back to "+provider, "--reply-to", ref)
		delivered(reply)
		seen := f.trace
		if provider == aiModeClaude {
			seen = filepath.Join(f.root, "messages.jsonl")
		}
		processCLIUntil(t, ctx, func() bool {
			raw, _ := os.ReadFile(seen)
			return strings.Contains(string(raw), "back to "+provider)
		})
	}

	// Another message joins a running turn, including one kept open only by an
	// earlier joined prompt.
	ref, _, _ := send(agy.ref, peers[aiModeCodex].ref, "join")
	if reason := delivered(ref); reason != "host-turn-accepted" {
		t.Fatal(reason)
	}
	ref, _, _ = send(agy.ref, peers[aiModeCodex].ref, "joined")
	if reason := delivered(ref); reason != "host-turn-steered" {
		t.Fatal(reason)
	}

	// No prompt can be written while agy waits for a permission: the messages
	// wait in order and are delivered once it is answered.
	send(agy.ref, peers[aiModeCodex].ref, "permit")
	received("permit")
	permission := ""
	processCLIUntil(t, ctx, func() bool {
		out, _ := run("approval", "list", agy.ref)
		permission = regexp.MustCompile(`permission-[0-9a-f]+`).FindString(out)
		return permission != ""
	})
	var held []string
	for _, payload := range []string{"held one", "held two"} {
		ref, state, detail := send(agy.ref, peers[aiModeCodex].ref, payload)
		if state != "held" || !strings.Contains(detail, claudeHoldReasonTurnActive) {
			t.Fatal(payload, state, detail)
		}
		held = append(held, ref)
	}
	if out, err := run("approval", "answer", agy.ref, permission, "--allow"); err != nil {
		t.Fatal(out, err)
	}
	for _, ref := range held {
		delivered(ref)
	}
	received("held two")
	raw, err := os.ReadFile(trace)
	if err != nil || strings.Count(string(raw), `"held one"`) != 1 || strings.Count(string(raw), `"held two"`) != 1 ||
		strings.Index(string(raw), `"held one"`) > strings.Index(string(raw), `"held two"`) {
		t.Fatal(string(raw), err)
	}

	// The result of an asynchronous question arrives as the Agent's own message.
	// The owner of an earlier build holds the two older locks and could never
	// deliver it, so nothing may be asked behind one.
	questions := `[{"question":"Go?","header":"Go","options":[{"label":"Yes","description":"y"},{"label":"No","description":"n"}],"multiSelect":false}]`
	ask := func() (string, error) { return run("question", "ask", agy.ref, "--questions", questions) }
	store, err := defaultAgentQuestionStore()
	if err != nil {
		t.Fatal(err)
	}
	var older []func()
	for _, lock := range []func() (func(), bool, error){store.CLIAsyncStore().LockOwner, store.CLIAsyncStore().LockCompatibleOwner} {
		release, owned, err := lock()
		if err != nil || !owned {
			t.Fatal(owned, err)
		}
		older = append(older, release)
	}
	if out, err := ask(); err == nil || !strings.Contains(out, "earlier projmux") {
		t.Fatal(out, err)
	}
	if left, err := store.CLIAsyncStore().List(""); err != nil || len(left) != 0 {
		t.Fatal(left, err)
	}
	for _, release := range older {
		release()
	}
	out, err := ask()
	if err != nil {
		t.Fatal(out, err)
	}
	question := strings.TrimSpace(out)
	if out, err := run("question", "answer", agy.ref, question, "--index", "1=1"); err != nil {
		t.Fatal(out, err)
	}
	if frame := received(question); !strings.Contains(fmt.Sprint(frame["payload"]), "projmux-question-result") {
		t.Fatal(frame)
	}

	agy.shutdown(t)
	if out, err := run("message", "send", agy.ref, "--source", peers[aiModeCodex].ref, "--", "late"); err == nil || !strings.Contains(out, "process Antigravity authority is unavailable") {
		t.Fatal(out, err)
	}
	for _, peer := range peers {
		peer.shutdown(t)
	}
}
