package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/cli"
	"github.com/crevissepartners/projmux/internal/config"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/notify"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/aisessions"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	localstate "github.com/crevissepartners/projmux/internal/state"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func detachedResumeCLI(t *testing.T, ctx context.Context, f processCreateCLI, args ...string) []byte {
	t.Helper()
	out, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v %s", args, err, out)
	}
	return out
}

// detachedResumeCLISplit keeps stdout, which JSON output parses from, apart
// from the stderr notices.
func detachedResumeCLISplit(t *testing.T, ctx context.Context, f processCreateCLI, args ...string) (string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, f.binary, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%v: %v %s %s", args, err, stdout.String(), stderr.String())
	}
	return stdout.String(), stderr.String()
}

func cleanupDetachedResume(t *testing.T, f processCreateCLI, ref string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		_, _ = exec.CommandContext(ctx, f.binary, "agent", "stop", ref).CombinedOutput()
	})
}

// Ownership output precedes asynchronous snapshot persistence. Resume tests
// retire a confirmed conversation, rather than race EOF against initial init.
func awaitDetachedInitialConversation(t *testing.T, ctx context.Context, f processCreateCLI, ref string) {
	t.Helper()
	awaitProcessResumeRecord(t, ctx, f, ref, func(r *coremetadata.ProcessSessionRecord) bool {
		return r.ConnectionID != "" && (r.SessionID != "" || r.ThreadID != "") && r.TurnID == ""
	})
	awaitProcessConversationConfirmed(t, ctx, f, ref)
}

// The polling context releases init only after the waiter rejects the reserved
// conversation. This makes early acceptance fail without a scheduling window or
// a sleep-based assertion that the waiter has not returned yet.
type detachedInitGateContext struct {
	context.Context
	release func()
}

func (c detachedInitGateContext) Done() <-chan struct{} {
	c.release()
	return c.Context.Done()
}

func TestDetachedInitialConversationWaitsForConfirmationActualCLI(t *testing.T) {
	f := deferredResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	gate := filepath.Join(f.root, "hold-initial-init")
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(gate)
	path := filepath.Join(f.root, "provider.py")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	script := patchFixture(t, string(raw),
		"  emit({'type':'system','subtype':'init','session_id':'process-session'})\n  if prompt",
		"  while os.path.exists(os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],'hold-initial-init')): __import__('time').sleep(.01)\n  emit({'type':'system','subtype':'init','session_id':'process-session'})\n  if prompt")
	if err = os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeClaude, "--profile", "none", "--", "first task"))
	reserved := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
		return r.ConnectionID != "" && r.SessionID != "" && r.TurnID == ""
	})
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, ok := reg.Agent(reserved.Binding.AgentUID)
	if !ok || agent.Status.SessionRef != nil {
		t.Fatal("fixture must hold init after SessionStart reservation, before confirmation")
	}
	released := false
	awaitDetachedInitialConversation(t, detachedInitGateContext{Context: ctx, release: func() {
		if !released {
			if err := os.Remove(gate); err != nil {
				t.Fatal(err)
			}
			released = true
		}
	}}, f, first.ref)
	if !released {
		t.Fatal("initial conversation waiter accepted SessionStart reservation before provider confirmation")
	}
	reg, err = f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, _ = reg.Agent(reserved.Binding.AgentUID)
	if agent.Status.SessionRef == nil || agent.Status.SessionRef.ConversationID() != reserved.SessionID {
		t.Fatal("waiter returned without confirmed conversation", agent.Status.SessionRef)
	}
	first.shutdown(t)
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
		return r.ResumeState == coremetadata.ProcessResumable && r.SessionID == reserved.SessionID
	})
	resumed := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", first.ref, "--", "continue same dialogue"})
	awaitDetachedInitialConversation(t, ctx, f, resumed.ref)
	current := awaitProcessResumeRecord(t, ctx, f, resumed.ref, func(r *coremetadata.ProcessSessionRecord) bool {
		return r.ConnectionID != reserved.ConnectionID && r.SessionID == reserved.SessionID
	})
	if current.Binding.AgentUID != reserved.Binding.AgentUID {
		t.Fatal("resume replaced Agent identity")
	}
	resumed.shutdown(t)
}

func TestDetachedProcessResumeSameConversationCLI(t *testing.T) {
	if os.Getenv("PMX_TEST_CLI") == "" {
		t.Skip("set PMX_TEST_CLI to a copied product binary")
	}
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first dialogue"))
			awaitDetachedInitialConversation(t, ctx, f, first.ref)
			first.shutdown(t)
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			cleanupDetachedResume(t, f, first.ref)
			for _, mode := range []string{"default", "uid", "receipt", "none"} {
				args := []string{"agent", "resume", first.ref, "--detach"}
				if mode != "default" {
					args = append(args, "-o", mode)
				}
				if provider == "claude" {
					args = append(args, "--", "continue dialogue")
				}
				out := detachedResumeCLI(t, ctx, f, args...)
				if mode == "none" && len(out) != 0 {
					t.Fatalf("none output: %s", out)
				}
				if mode != "none" && !bytes.Contains(out, []byte("foreground=detached")) {
					t.Fatalf("ownership: %s", out)
				}
				next := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
					return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != ""
				})
				if next.Binding.AgentUID != old.Binding.AgentUID || next.Binding.PaneUID != old.Binding.PaneUID || next.SessionID != old.SessionID || next.ThreadID != old.ThreadID {
					t.Fatal("conversation replaced")
				}
				reg, err := f.store.LoadReadOnly()
				if err != nil {
					t.Fatal(err)
				}
				pane, _ := reg.Pane(next.Binding.PaneUID)
				view, ok := observeProcessHostOwner(reg, f.store.Path(), pane.Clone())
				if !ok || view.OwnerMode != processHostOwnerDetached {
					t.Fatalf("owner: %+v", view)
				}
				duplicate, err := exec.CommandContext(ctx, f.binary, "agent", "resume", first.ref, "--detach", "--", "competing").CombinedOutput()
				if err == nil || !bytes.Contains(duplicate, []byte("process-resume-owned")) {
					t.Fatalf("competing: %v %s", err, duplicate)
				}
				detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
				retired := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
				reg, err = f.store.LoadReadOnly()
				if err != nil {
					t.Fatal(err)
				}
				a, _ := reg.Agent(next.Binding.AgentUID)
				p, _ := reg.Pane(next.Binding.PaneUID)
				if a.Status.Phase != coremetadata.PhaseOffline || !coremetadata.MatchesProcessWait(next.Binding, p.Status.LastTermination) || !coremetadata.SameProcessWait(p.Status.LastTermination, a.Status.LastTermination) {
					t.Fatal("stop lacks actual Wait")
				}
				old = retired
			}
			// Detached generations still return to legacy EOF-owned resume.
			legacy := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", first.ref, "--", "legacy foreground"})
			legacy.shutdown(t)
		})
	}
}

// The idle sleep tests mostly wait for the idle time to pass, about 65s for
// Claude and 10s for Codex on any machine. The macOS step runs them beside the
// other detached tests, not after them.
func TestDetachedProcessIdleSleepClaudeCLI(t *testing.T) { testDetachedClaudeIdleSleepCycles(t, false) }
func TestDetachedProcessIdleSleepCodexCLI(t *testing.T)  { testDetachedCodexIdleSleepCycles(t, false) }

// A detached Codex owner puts its idle provider to sleep and a peer message
// wakes it, twice. Each message is given to the provider once.
// A sleeping Agent whose wake fails sleeps again with its messages. The idle
// sleep tests above run the first step of this too; the macOS step, which has
// little time left, runs only those.
func TestIdleSleepFailedWakeActualCLI(t *testing.T) {
	t.Run("claude", func(t *testing.T) { testDetachedClaudeIdleSleepCycles(t, true) })
	t.Run("codex", func(t *testing.T) { testDetachedCodexIdleSleepCycles(t, true) })
}

// With failedWakes it runs every step of a failed wake and nothing else.
func testDetachedCodexIdleSleepCycles(t *testing.T, failedWakes bool) {
	product := os.Getenv("PMX_TEST_CLAUDE_REGRESSION_CLI")
	if product == "" {
		if os.Getenv("PMX_TEST_CLI") != "" {
			t.Fatal("missing tagged regression CLI; refusing ordinary CLI fallback")
		}
		t.Skip("set PMX_TEST_CLAUDE_REGRESSION_CLI to the tagged copied CLI")
	}
	t.Setenv("PMX_TEST_CLI", product)
	f := deferredResumeCLIFixture(t, aiModeCodex)
	script := filepath.Join(f.root, "codex-provider.py")
	raw, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	// The app-server names the conversation's rollout and writes it with a turn,
	// and answers the reads an idle check makes.
	patched := patchFixture(t, string(raw), "reply({'thread':{'id':'process-thread'},", "reply({'thread':{'id':'process-thread','path':os.path.join(os.environ['HOME'],'rollout.jsonl')},")
	// A file in HOME makes the provider die before it answers anything.
	patched = patchFixture(t, patched, "turn=0\n", "turn=0\nif os.path.exists(os.path.join(os.environ['HOME'],'crash-at-start')) and 'app-server' in sys.argv: __import__('time').sleep(0.5); os._exit(7)\n")
	patched = patchFixture(t, patched, " elif method=='turn/start':\n", ` elif method=='thread/loaded/list':reply({'data':['process-thread'],'nextCursor':None})
 elif method=='thread/backgroundTerminals/list':reply({'data':[]})
 elif method=='turn/start':
  open(os.path.join(os.environ['HOME'],'rollout.jsonl'),'a').write('{}\n')
`)
	if err = os.WriteFile(script, []byte(patched), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	args := []string{"--provider", aiModeCodex, "--profile", "none", "--model", "stub-model", "--effort", "low"}
	first := startResumeCLIInvocation(t, ctx, f, f.args(append(args, "--", "first task")...))
	awaitProcessConversationConfirmed(t, ctx, f, first.ref)
	first.shutdown(t)
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	source := startResumeCLIInvocation(t, ctx, f, f.args(append(args, "--name", "source", "--", "source task")...))
	awaitProcessResumeRecord(t, ctx, f, source.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" })
	cleanupDetachedResume(t, f, first.ref)
	ownerLog := filepath.Join(f.root, "owner-errors.log")
	t.Setenv("PMX_TEST_AGENT_IDLE_SLEEP", "1s")
	t.Setenv("PMX_TEST_OWNER_LOG", ownerLog)
	defer func() {
		if t.Failed() {
			raw, err := os.ReadFile(ownerLog)
			t.Logf("owner errors (read: %v):\n%s", err, raw)
		}
	}()
	detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--detach", "--", "continue dialogue")

	store := messagestore.NewNonblockingStore(filepath.Dir(filepath.Dir(f.store.Path())))
	claimPath := (&agentCommand{messagePaths: agentMessagePaths{registryPath: f.store.Path()}}).deferredClaimPath(old.Binding.AgentUID)
	retired := old.Binding.Generation
	until := func(wait string, condition func() bool) {
		t.Helper()
		defer logLongIdleSleepWait(t, wait, time.Now())
		deadline := time.Now().Add(idleSleepWaitLimit)
		for !condition() {
			if ctx.Err() != nil || time.Now().After(deadline) {
				t.Fatalf("%s: did not happen in time", wait)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	asleep := func(wait string) {
		t.Helper()
		until(wait+": asleep", func() bool {
			claim, err := mutationruntime.ReadDeferredClaim(claimPath)
			if err != nil || !mutationruntime.DeferredClaimLive(claim) || claim.Binding.Generation == retired {
				return false
			}
			retired = claim.Binding.Generation
			return true
		})
	}
	// A provider that dies while it starts a wake tells a person, and the Agent
	// sleeps again with its messages.
	crash := filepath.Join(f.root, "crash-at-start")
	failing := failedWake{t: t, ctx: ctx, f: f, ref: first.ref, source: source.ref, claimPath: claimPath, store: store, until: until,
		crash: func(set bool) {
			t.Helper()
			err := os.Remove(crash)
			if set {
				err = os.WriteFile(crash, nil, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
		},
		carried: func(text string) (found []string) {
			t.Helper()
			raw, err := os.ReadFile(f.trace)
			if err != nil {
				t.Fatal(err)
			}
			for line := range bytes.SplitSeq(raw, []byte("\n")) {
				var frame struct {
					Method string `json:"method"`
					Params struct {
						Input []struct {
							Text string `json:"text"`
						} `json:"input"`
					} `json:"params"`
				}
				if json.Unmarshal(line, &frame) == nil && frame.Method == "turn/start" && len(frame.Params.Input) == 1 && strings.Contains(frame.Params.Input[0].Text, text) {
					found = append(found, frame.Params.Input[0].Text)
				}
			}
			return found
		},
		notices: func() (count int) {
			t.Helper()
			entries, err := notify.NewStore(filepath.Join(filepath.Dir(filepath.Dir(f.store.Path())), notify.NotifyFileName)).List()
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if strings.HasSuffix(entry.ID, ":wake") {
					count++
				}
			}
			return count
		}}
	asleep("first turn")
	if failedWakes {
		failing.sleepsAgain(true)
		failing.senderStaysAwake(source)
		return
	}
	for _, ref := range []string{"wake-one", "wake-two"} {
		out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", ref, "--", ref+" text").CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte("target-awaiting-resume")) {
			t.Fatalf("%s send: %v %s", ref, err, out)
		}
		until(ref+" delivered", func() bool {
			record, found, err := store.Get(ref)
			if err != nil || !found {
				return false
			}
			if record.Delivery.State.Terminal() && record.Delivery.State != coremessage.StateDelivered {
				t.Fatalf("%s message: %+v", ref, record.Delivery)
			}
			return record.Delivery.State == coremessage.StateDelivered
		})
		asleep(ref)
	}
	wire, err := os.ReadFile(f.trace)
	if err != nil {
		t.Fatal(err)
	}
	given := map[string]int{}
	for line := range bytes.SplitSeq(bytes.TrimSpace(wire), []byte("\n")) {
		var frame struct {
			Method string `json:"method"`
			Params struct {
				Input []struct {
					Text string `json:"text"`
				} `json:"input"`
			} `json:"params"`
		}
		if err := json.Unmarshal(line, &frame); err != nil {
			t.Fatal(err)
		}
		if frame.Method == "turn/start" && len(frame.Params.Input) == 1 {
			for _, ref := range []string{"wake-one", "wake-two"} {
				if strings.Contains(frame.Params.Input[0].Text, ref+" text") {
					given[ref]++
				}
			}
		}
	}
	if given["wake-one"] != 1 || given["wake-two"] != 1 {
		t.Fatalf("given %v", given)
	}

	failing.sleepsAgain(false)
	retired = ""
	asleep("after failed wakes")
	// Resume and relaunch end the claim the sleep made, and the Agent sleeps
	// again.
	for _, verb := range []string{"resume", "relaunch"} {
		detachedResumeCLI(t, ctx, f, "agent", verb, first.ref, "--detach", "--", "continue dialogue")
		asleep("after " + verb + " of a sleeping Agent")
	}
	// A sleeping Agent is stopped like any waiting one, then woken and deleted.
	detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
	until("the claim ended by a stop", func() bool {
		claim, err := mutationruntime.ReadDeferredClaim(claimPath)
		return err == nil && !mutationruntime.DeferredClaimLive(claim)
	})
	detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--detach", "--", "continue dialogue")
	asleep("after a resume of a stopped Agent")
	detachedResumeCLI(t, ctx, f, "delete", "agent", first.ref, "--yes")
	if _, err = os.Stat(claimPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("claim remains after a delete: %v", err)
	}
	requireNoOwnerErrorOutcome(t, f.store.Path())
}

// A detached Claude owner puts its idle provider to sleep, wakes it for a peer
// message and watches the woken generation again. The idle time comes from the
// tagged regression CLI; the product setting starts at one minute.
func testDetachedClaudeIdleSleepCycles(t *testing.T, failedWakes bool) {
	product := os.Getenv("PMX_TEST_CLAUDE_REGRESSION_CLI")
	if product == "" {
		if os.Getenv("PMX_TEST_CLI") != "" {
			t.Fatal("missing tagged regression CLI; refusing ordinary CLI fallback")
		}
		t.Skip("set PMX_TEST_CLAUDE_REGRESSION_CLI to the tagged copied CLI")
	}
	t.Setenv("PMX_TEST_CLI", product)
	f := deferredResumeCLIFixture(t, aiModeClaude)
	// A Claude init names its model and permission mode; without them the
	// owner cannot tell that nothing keeps the provider.
	script := filepath.Join(f.root, "provider.py")
	raw, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	// A file in the fixture root makes the provider, once its input has ended,
	// outlive the stop until it is killed, or die by itself.
	// Another makes it die before it says anything at all.
	patched := `import os,time
if os.path.exists(os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],'crash-at-start')): time.sleep(0.5); os._exit(7)
` + patchFixtureAll(t, string(raw), "'subtype':'init',", "'subtype':'init','model':'stub-model','permissionMode':'default',") + `
at=lambda name: os.path.exists(os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],name))
if at('hang-at-eof'):
  import signal,time; signal.signal(signal.SIGTERM,signal.SIG_IGN)
  open(os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],'at-eof'),'w').close(); time.sleep(60)
if at('crash-at-eof'): os._exit(7)
`
	// Everything the provider is given, over either way, goes into one file in
	// the order it arrived.
	entered := filepath.Join(f.root, "entered.jsonl")
	patched = patchFixtureAll(t, patched, "def messages():\n", fmt.Sprintf("def entered(frame):\n with write_lock: open(%q,'a').write(json.dumps(frame)+'\\n')\ndef messages():\n", entered))
	patched = patchFixtureAll(t, patched, " frame=json.loads(line)\n", " frame=json.loads(line)\n if frame['type']=='user': entered(frame)\n")
	// A socket message is recorded as soon as it is read, before the frames
	// that answer it.
	patched = patchFixtureAll(t, patched, "assert f.readline()==b''\n", "assert f.readline()==b''\n  entered(m)\n")
	// A message of a socket delivery ends as a turn of its own here: the
	// fixture's native question and its missing result would keep the provider.
	patched = patchFixtureAll(t, patched, "'message_echo':m});c.close()", "'message_echo':m});c.close();emit({'type':'result','subtype':'success','session_id':'process-session'});continue")
	if err = os.WriteFile(script, []byte(patched), 0600); err != nil {
		t.Fatal(err)
	}
	// Shorter than the package limit of the macOS step, and early enough to
	// print and clean up before the limit of the whole run.
	limit := time.Now().Add(120 * time.Second)
	if deadline, ok := t.Deadline(); ok && deadline.Add(-idleSleepWaitLimit).Before(limit) {
		limit = deadline.Add(-idleSleepWaitLimit)
	}
	ctx, cancel := context.WithDeadline(context.Background(), limit)
	defer cancel()
	// A detached owner discards its stderr: the tagged CLI keeps the error it
	// ends with here.
	ownerLog := filepath.Join(f.root, "owner-errors.log")
	// A locked store refuses at once, so that no read outlasts its wait.
	store := messagestore.NewNonblockingStore(filepath.Dir(filepath.Dir(f.store.Path())))
	step := "first dialogue"
	var firstRef, sourceRef string
	var sent []string
	// Whatever fails, a wait or a refused send, the test says what projmux
	// knew. Deferred after cancel, so it runs before the context ends a
	// foreground Agent and before any cleanup stops one.
	defer func() {
		if !t.Failed() {
			return
		}
		t.Logf("last step: %s", step)
		raw, err := os.ReadFile(ownerLog)
		t.Logf("owner errors (read: %v):\n%s", err, raw)
		report, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		commands := [][]string{{"diagnostics", "log", "--tail", "100000"}}
		for _, ref := range []string{firstRef, sourceRef} {
			if ref != "" {
				commands = append(commands, []string{"describe", "agent", ref})
			}
		}
		for _, args := range commands {
			out, err := exec.CommandContext(report, f.binary, args...).CombinedOutput()
			t.Logf("%s (%v):\n%s", strings.Join(args, " "), err, out)
		}
		for _, ref := range sent {
			record, found, err := store.Get(ref)
			t.Logf("message %s (found %t, %v): %+v", ref, found, err, record.Delivery)
		}
	}()
	// bounded is the limit of one wait of a shared helper.
	bounded := func() context.Context {
		wait, stop := context.WithTimeout(ctx, idleSleepWaitLimit)
		t.Cleanup(stop)
		return wait
	}
	args := []string{"--provider", aiModeClaude, "--profile", "none", "--model", "stub-model", "--effort", "low"}
	first := startResumeCLIInvocation(t, ctx, f, f.args(append(args, "--", "first dialogue")...))
	firstRef = first.ref
	awaitDetachedInitialConversation(t, bounded(), f, first.ref)
	first.shutdown(t)
	old := awaitProcessResumeRecord(t, bounded(), f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := reg.Agent(old.Binding.AgentUID)
	transcript := claudeAgentTranscriptPath(*agent)
	if transcript == "" {
		t.Fatal("confirmed conversation names no transcript")
	}
	if err = os.MkdirAll(filepath.Dir(transcript), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(transcript, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	step = "the sender starts"
	source := startResumeCLIInvocation(t, ctx, f, f.args(append(args, "--name", "source", "--", "source task")...))
	sourceRef = source.ref
	awaitProcessResumeRecord(t, bounded(), f, source.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" })
	cleanupDetachedResume(t, f, first.ref)
	t.Setenv("PMX_TEST_AGENT_IDLE_SLEEP", "2s")
	t.Setenv("PMX_TEST_OWNER_LOG", ownerLog)
	// pending stops the test when the wait that is running has run out.
	pending := func(deadline time.Time) {
		t.Helper()
		if ctx.Err() != nil {
			t.Fatalf("%s: the time of the test ran out (%v)", step, ctx.Err())
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: did not happen in time", step)
		}
	}
	// until waits for one named condition.
	until := func(wait string, condition func() bool) {
		t.Helper()
		step = wait
		defer logLongIdleSleepWait(t, wait, time.Now())
		deadline := time.Now().Add(idleSleepWaitLimit)
		for !condition() {
			pending(deadline)
			time.Sleep(10 * time.Millisecond)
		}
	}
	detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--detach", "--", "continue dialogue")

	claimPath := (&agentCommand{messagePaths: agentMessagePaths{registryPath: f.store.Path()}}).deferredClaimPath(old.Binding.AgentUID)
	var owner coremetadata.ProcessIdentity
	retired := old.Binding.Generation
	// asleep waits for the next waiting claim.
	asleep := func(wait string) {
		t.Helper()
		step = wait + ": asleep"
		defer logLongIdleSleepWait(t, step, time.Now())
		deadline := time.Now().Add(20 * time.Second)
		for {
			claim, err := mutationruntime.ReadDeferredClaim(claimPath)
			if err == nil && mutationruntime.DeferredClaimLive(claim) && claim.Binding.Generation != retired {
				if owner == (coremetadata.ProcessIdentity{}) {
					owner = claim.Process
				} else if owner != claim.Process {
					t.Fatalf("%s: another owner sleeps: %+v, first %+v", wait, claim.Process, owner)
				}
				retired = claim.Binding.Generation
				return
			}
			pending(deadline)
			time.Sleep(20 * time.Millisecond)
		}
	}
	// wake sends one message to the sleeping Agent and waits for its delivery.
	wake := func(ref string) {
		t.Helper()
		step = ref + " send"
		sent = append(sent, ref)
		out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", ref, "--", "wake up").CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte("target-awaiting-resume")) {
			t.Fatalf("%s send: %v %s", ref, err, out)
		}
		until(ref+" delivered", func() bool {
			record, found, err := store.Get(ref)
			if err != nil || !found {
				return false
			}
			if record.Delivery.State.Terminal() && record.Delivery.State != coremessage.StateDelivered {
				t.Fatalf("%s message: %+v", ref, record.Delivery)
			}
			return record.Delivery.State == coremessage.StateDelivered
		})
	}
	sleepLog := func() []byte {
		t.Helper()
		call, stop := context.WithTimeout(ctx, idleSleepWaitLimit)
		defer stop()
		out, err := exec.CommandContext(call, f.binary, "diagnostics", "log", "--component", "agent", "--tail", "100000").CombinedOutput()
		if err != nil {
			t.Fatalf("diagnostics: %v %s", err, out)
		}
		return out
	}
	flag := func(name string, set bool) {
		t.Helper()
		path := filepath.Join(f.root, name)
		var err error
		if set {
			err = os.WriteFile(path, nil, 0600)
		} else {
			err = os.Remove(path)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	cycles := 3
	if failedWakes {
		cycles = 0
	}
	for cycle := 1; cycle <= cycles; cycle++ {
		asleep(fmt.Sprintf("cycle %d", cycle))
		wake(fmt.Sprintf("sleep-%d", cycle))
	}
	// The woken generation is watched again.
	asleep(fmt.Sprintf("after cycle %d", cycles))
	// carried is what the provider was given that holds text, in order.
	carried := func(text string) (found []string) {
		t.Helper()
		raw, err := os.ReadFile(entered)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		for line := range bytes.SplitSeq(raw, []byte("\n")) {
			var frame struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			}
			// A line still being written is read on the next round.
			if json.Unmarshal(line, &frame) == nil && strings.Contains(frame.Message.Content, text) {
				found = append(found, frame.Message.Content)
			}
		}
		return found
	}
	// A provider that dies while it starts a wake tells a person, and the Agent
	// sleeps again with its messages.
	wakeNotices := func() (count int) {
		t.Helper()
		entries, err := notify.NewStore(filepath.Join(filepath.Dir(filepath.Dir(f.store.Path())), notify.NotifyFileName)).List()
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasSuffix(entry.ID, ":wake") {
				count++
			}
		}
		return count
	}
	failing := failedWake{t: t, ctx: ctx, f: f, ref: first.ref, source: source.ref, claimPath: claimPath, store: store, until: until,
		crash: func(set bool) { flag("crash-at-start", set) }, carried: carried, notices: wakeNotices}
	if failedWakes {
		step = "failed wakes"
		failing.sleepsAgain(true)
		step = "the sender stays awake"
		failing.senderStaysAwake(source)
		return
	}
	// sameConversation checks that the latest provider resumed the conversation
	// that went to sleep. An enabled /goal is part of that conversation.
	sameConversation := func(after string) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(f.root, "argv.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
		var argv []string
		if err = json.Unmarshal(lines[len(lines)-1], &argv); err != nil {
			t.Fatal(err)
		}
		if at := slices.Index(argv, "--resume"); at < 0 || at+1 >= len(argv) || argv[at+1] != old.SessionID {
			t.Fatalf("%s: the provider did not resume %s: %v", after, old.SessionID, argv)
		}
	}
	// A person's input wakes a sleeping Agent and enters its conversation once.
	const human = "human input while asleep"
	step = "a person's input while asleep"
	out, err := exec.CommandContext(ctx, f.binary, "agent", "turn", "start", first.ref, "--", human).CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("runtime=process")) {
		t.Fatalf("turn start of a sleeping Agent: %v %s", err, out)
	}
	until("the person's input reached the provider", func() bool { return len(carried(human)) > 0 })
	sameConversation("after a person's input")
	asleep("after a person's input")
	if got := carried(human); len(got) != 1 || got[0] != human {
		t.Fatalf("person's input: %q", got)
	}
	// An Agent with an asynchronous question open sleeps, and the answer wakes it.
	wake("ask-wake")
	step = "ask an asynchronous question"
	out, err = exec.CommandContext(ctx, f.binary, "agent", "question", "ask", first.ref, "--questions", `[{"question":"Continue?","options":[{"label":"yes"}]}]`, "-o", "json").CombinedOutput()
	if err != nil {
		t.Fatalf("ask: %v %s", err, out)
	}
	var asked agentquestion.Record
	if err = json.Unmarshal(out, &asked); err != nil || asked.Delivery != "async-message" {
		t.Fatalf("ask: %s %v", out, err)
	}
	if claim, err := mutationruntime.ReadDeferredClaim(claimPath); err == nil && mutationruntime.DeferredClaimLive(claim) && claim.Binding.Generation != retired {
		t.Fatal("asleep before the question was asked")
	}
	asleep("with a question open")
	questions := agentquestion.NewStore(filepath.Dir(filepath.Dir(f.store.Path()))).CLIAsyncStore()
	if record, found, err := questions.Get(asked.ID); err != nil || !found || record.State != agentquestion.StateWaiting {
		t.Fatalf("question of a sleeping Agent: %+v %t %v", record, found, err)
	}
	step = "answer the question of a sleeping Agent"
	out, err = exec.CommandContext(ctx, f.binary, "agent", "question", "answer", first.ref, asked.ID, "--index", "1=1").CombinedOutput()
	if err != nil {
		t.Fatalf("answer: %v %s", err, out)
	}
	const result = "projmux-question-result"
	until("the answer reached the provider", func() bool { return len(carried(result)) > 0 })
	sameConversation("after an answer")
	asleep("after the answer")
	var message struct {
		Payload string `json:"payload"`
	}
	var answer struct {
		QuestionID string            `json:"questionId"`
		Status     string            `json:"status"`
		Answers    map[string]string `json:"answers"`
	}
	answered := carried(result)
	if len(answered) != 1 || json.Unmarshal([]byte(answered[0]), &message) != nil || json.Unmarshal([]byte(message.Payload), &answer) != nil ||
		answer.QuestionID != asked.ID || answer.Status != "answered" || answer.Answers["1"] != "yes" {
		t.Fatalf("answer of the question: %q", answered)
	}
	if record, found, err := questions.Get(asked.ID); err != nil || !found || record.State != agentquestion.StateAnswered {
		t.Fatalf("answered question: %+v %t %v", record, found, err)
	}
	// Three messages that arrive while it sleeps enter once each, in the order
	// they were accepted, which here is not the order of their references.
	three := []string{"three-c", "three-b", "three-a"}
	func() {
		// Paused, the owner takes none of them before all three are held. Only
		// a process this test stopped is told to go on.
		paused := 0
		resumeOwner := func() {
			if paused > 0 {
				_ = syscall.Kill(paused, syscall.SIGCONT)
				paused = 0
			}
		}
		defer resumeOwner()
		until("the sleeping owner paused", func() bool {
			unlock, err := lockDeferredClaim(claimPath)
			if err != nil {
				return false
			}
			defer unlock()
			// A claim that is gone reads as empty, and PID 0 is this test's own
			// process group.
			claim, err := mutationruntime.ReadDeferredClaim(claimPath)
			if err != nil || claim.Process.PID <= 0 || claim.Process != owner || claim.Binding.Generation != retired || !mutationruntime.DeferredClaimLive(claim) {
				t.Fatalf("no sleeping owner to pause: %+v %v", claim, err)
			}
			if err = syscall.Kill(claim.Process.PID, syscall.SIGSTOP); err != nil {
				t.Fatal(err)
			}
			paused = claim.Process.PID
			until("the sleeping owner stopped", func() bool {
				out, err := exec.CommandContext(ctx, "/bin/ps", "-o", "state=", "-p", fmt.Sprint(paused)).Output()
				return err == nil && bytes.HasPrefix(bytes.TrimSpace(out), []byte("T"))
			})
			// An owner paused while it held the message store would stop every
			// sender: let it go on and pause it again.
			if _, _, err = store.Get(three[0]); err != nil {
				resumeOwner()
				return false
			}
			return true
		})
		for _, ref := range three {
			step = ref + " send"
			sent = append(sent, ref)
			out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", ref, "--", "one of three").CombinedOutput()
			if err != nil || !bytes.Contains(out, []byte("target-awaiting-resume")) {
				t.Fatalf("%s send: %v %s", ref, err, out)
			}
		}
	}()
	for _, ref := range three {
		until(ref+" delivered", func() bool {
			record, found, err := store.Get(ref)
			return err == nil && found && record.Delivery.State == coremessage.StateDelivered
		})
		until(ref+" reached the provider", func() bool { return len(carried(ref)) > 0 })
	}
	sameConversation("after three messages")
	asleep("after three messages")
	received := carried("three-")
	if len(received) != len(three) {
		t.Fatalf("three messages entered %d times: %q", len(received), received)
	}
	for i, ref := range three {
		if !strings.Contains(received[i], ref) {
			t.Fatalf("order of three messages, %s at %d: %q", ref, i, received)
		}
	}
	// A stop that only a kill finishes still leaves a waiting claim.
	flag("hang-at-eof", true)
	wake("sleep-hang")
	asleep("killed after the stop")
	flag("hang-at-eof", false)
	if log := sleepLog(); bytes.Count(log, []byte("forced-stop")) != 1 || bytes.Contains(log, []byte("sleep.failed")) {
		t.Fatalf("forced sleep diagnostics:\n%s", log)
	}
	// A provider that dies by itself after the stop leaves none.
	flag("crash-at-eof", true)
	wake("sleep-crash")
	until("sleep.failed after a crash", func() bool { return bytes.Contains(sleepLog(), []byte("sleep.failed")) })
	until("the owner error of a failed sleep", func() bool {
		raw, err := os.ReadFile(ownerLog)
		return err == nil && bytes.Contains(raw, []byte("could not go to sleep"))
	})
	if claim, err := mutationruntime.ReadDeferredClaim(claimPath); err == nil && mutationruntime.DeferredClaimLive(claim) {
		t.Fatalf("claim after a crash: %+v", claim)
	}
	flag("crash-at-eof", false)
	// A sleeping Agent is stopped like any waiting one.
	detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--detach", "--", "continue dialogue")
	owner, retired = coremetadata.ProcessIdentity{}, ""
	asleep("after resume")
	failing.sleepsAgain(false)
	retired = ""
	asleep("after failed wakes")
	// An explicit resume or relaunch ends the claim the sleep made.
	for _, verb := range []string{"resume", "relaunch"} {
		detachedResumeCLI(t, ctx, f, "agent", verb, first.ref, "--detach", "--", "continue dialogue")
		owner, retired = coremetadata.ProcessIdentity{}, ""
		asleep("after " + verb + " of a sleeping Agent")
	}
	// A relaunch without a prompt leaves its own claim, which a later
	// relaunch does not end.
	detachedResumeCLI(t, ctx, f, "agent", "relaunch", first.ref, "--detach")
	until("the claim of a relaunch", func() bool {
		claim, err := mutationruntime.ReadDeferredClaim(claimPath)
		return err == nil && mutationruntime.DeferredClaimLive(claim) && claim.Process != owner
	})
	refused, err := exec.CommandContext(ctx, f.binary, "agent", "relaunch", first.ref, "--detach", "--", "again").CombinedOutput()
	if err == nil || !bytes.Contains(refused, []byte("agent stop")) {
		t.Fatalf("relaunch of a relaunched waiting Agent: %v %s", err, refused)
	}
	detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
	until("the claim ended by a stop", func() bool {
		claim, err := mutationruntime.ReadDeferredClaim(claimPath)
		return err == nil && !mutationruntime.DeferredClaimLive(claim)
	})

	// While the provider still runs through its stop for sleep.
	marker := filepath.Join(f.root, "at-eof")
	// hanging returns once the provider that trigger runs has begun a stop for
	// sleep that only a kill finishes.
	hanging := func(trigger func()) {
		t.Helper()
		_ = os.Remove(marker)
		flag("hang-at-eof", true)
		trigger()
		until("a stop for sleep began", func() bool { _, err := os.Stat(marker); return err == nil })
		flag("hang-at-eof", false)
	}
	resume := func() {
		detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--detach", "--", "continue dialogue")
	}
	noClaim := func(after string) {
		t.Helper()
		// The owner ends with the generation; a claim it published would stand.
		time.Sleep(500 * time.Millisecond)
		claim, err := mutationruntime.ReadDeferredClaim(claimPath)
		if err == nil && mutationruntime.DeferredClaimLive(claim) {
			t.Fatalf("claim after %s: %+v", after, claim)
		}
	}
	hanging(resume)
	out, err = exec.CommandContext(ctx, f.binary, "agent", "turn", "interrupt", first.ref, "--via", "cli-test").CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("going-to-sleep")) {
		t.Errorf("interrupt while going to sleep: %v %s", err, out)
	}
	out, err = exec.CommandContext(ctx, f.binary, "agent", "question", "list", first.ref).CombinedOutput()
	if err != nil {
		t.Errorf("question list while going to sleep: %v %s", err, out)
	}
	// The Agent's own notice from outside its provider waits for the claim.
	step = "own-notice send"
	sent = append(sent, "own-notice")
	out, err = exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", first.ref, "--message-ref", "own-notice", "--", "watch ended").CombinedOutput()
	if err != nil {
		t.Fatalf("own notice while going to sleep: %v %s", err, out)
	}
	until("own-notice delivered", func() bool {
		record, found, err := store.Get("own-notice")
		return err == nil && found && record.Delivery.State == coremessage.StateDelivered
	})
	hanging(func() {})
	detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
	noClaim("a stop during the stop for sleep")
	hanging(resume)
	detachedResumeCLI(t, ctx, f, "delete", "agent", first.ref, "--yes")
	noClaim("a delete during the stop for sleep")
	// Only the provider that crashed above failed to sleep.
	if log := sleepLog(); bytes.Count(log, []byte("sleep.failed")) != 1 {
		t.Fatalf("sleep failures:\n%s", log)
	}
	// No later wake gave any of them to the provider again.
	for text, want := range map[string]int{human: 1, result: 1, "three-": len(three)} {
		if got := carried(text); len(got) != want {
			t.Fatalf("%q entered %d times, want %d: %q", text, len(got), want, got)
		}
	}

	// A sleeping Agent is deleted: the delete ends the claim and its owner.
	// The sender is the Agent left to do it with.
	step = "the sender goes to sleep"
	awaitDetachedInitialConversation(t, bounded(), f, source.ref)
	source.shutdown(t)
	left := awaitProcessResumeRecord(t, bounded(), f, source.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	if reg, err = f.store.LoadReadOnly(); err != nil {
		t.Fatal(err)
	}
	agent, _ = reg.Agent(left.Binding.AgentUID)
	if err = os.WriteFile(claudeAgentTranscriptPath(*agent), []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cleanupDetachedResume(t, f, source.ref)
	detachedResumeCLI(t, ctx, f, "agent", "resume", source.ref, "--detach", "--", "continue dialogue")
	claimPath = (&agentCommand{messagePaths: agentMessagePaths{registryPath: f.store.Path()}}).deferredClaimPath(left.Binding.AgentUID)
	owner, retired = coremetadata.ProcessIdentity{}, left.Binding.Generation
	asleep("the sender")
	sleeping, err := mutationruntime.ReadDeferredClaim(claimPath)
	if err != nil {
		t.Fatal(err)
	}
	// A preview ends nothing.
	detachedResumeCLI(t, ctx, f, "delete", "agent", source.ref, "--dry-run")
	if claim, err := mutationruntime.ReadDeferredClaim(claimPath); err != nil || claim != sleeping || !mutationruntime.DeferredClaimLive(claim) {
		t.Fatalf("claim after a delete preview: %+v %v, was %+v", claim, err, sleeping)
	}
	detachedResumeCLI(t, ctx, f, "delete", "agent", source.ref, "--yes")
	if _, err = os.Stat(claimPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("claim remains after a delete: %v", err)
	}
	if !processIdentityAbsent(sleeping.Process, localipc.Process) {
		t.Fatal("the sleeping owner outlived the delete")
	}
	if reg, err = f.store.LoadReadOnly(); err != nil {
		t.Fatal(err)
	}
	if _, found := reg.Agent(left.Binding.AgentUID); found {
		t.Fatal("the sleeping Agent was not deleted")
	}
}

// failedWake drives a sleeping Agent whose provider dies while it starts.
type failedWake struct {
	t                      *testing.T
	ctx                    context.Context
	f                      processCreateCLI
	ref, source, claimPath string
	store                  *messagestore.Store
	until                  func(string, func() bool)
	crash                  func(bool)
	carried                func(string) []string
	notices                func() int
}

func (w failedWake) cli(args ...string) ([]byte, error) {
	return exec.CommandContext(w.ctx, w.f.binary, args...).CombinedOutput()
}

func (w failedWake) send(ref string, flags ...string) {
	w.t.Helper()
	args := append([]string{"agent", "message", "send", w.ref, "--source", w.source, "--message-ref", ref}, flags...)
	out, err := w.cli(append(args, "--", "kept")...)
	if err != nil || !bytes.Contains(out, []byte("target-awaiting-resume")) {
		w.t.Fatalf("%s send: %v %s", ref, err, out)
	}
}

func (w failedWake) claim() deferredClaimRecord {
	w.t.Helper()
	claim, err := mutationruntime.ReadDeferredClaim(w.claimPath)
	if err != nil {
		w.t.Fatal(err)
	}
	return claim
}

func (w failedWake) state(ref string) coremessage.Delivery {
	w.t.Helper()
	var delivery coremessage.Delivery
	w.until(ref+" read", func() bool {
		record, found, err := w.store.Get(ref)
		delivery = record.Delivery
		return err == nil && found
	})
	return delivery
}

// sleptAgain waits for the claim that follows a failed wake of before, then
// requires that nothing wakes the Agent by itself.
func (w failedWake) sleptAgain(after string, before deferredClaimRecord, held ...string) {
	w.t.Helper()
	var claim deferredClaimRecord
	w.until(after+": asleep again", func() bool {
		claim = w.claim()
		return mutationruntime.DeferredClaimLive(claim) && claim.Nonce != before.Nonce
	})
	if claim.Process != before.Process || claim.Binding.Generation == before.Binding.Generation {
		w.t.Fatalf("%s: %+v follows %+v", after, claim, before)
	}
	// Three rounds of the waiting claim.
	time.Sleep(1500 * time.Millisecond)
	if now := w.claim(); now != claim {
		w.t.Fatalf("%s: a wake was repeated: %+v, was %+v", after, now, claim)
	}
	for _, ref := range held {
		if got := w.state(ref); got.State != coremessage.StateHeld || got.Reason != deferredHoldReason {
			w.t.Fatalf("%s: %s is %+v", after, ref, got)
		}
	}
}

// sleepsAgain requires that a failed wake keeps the Agent asleep with its
// messages, and that the next message or a person's input delivers each once
// and in order. It leaves the Agent asleep. Without full it
// ends after one failed wake and the message that follows.
func (w failedWake) sleepsAgain(full bool) {
	w.t.Helper()
	delivered := func(refs ...string) {
		w.t.Helper()
		for _, ref := range refs {
			w.until(ref+" delivered", func() bool {
				got := w.state(ref)
				if got.State.Terminal() && got.State != coremessage.StateDelivered {
					w.t.Fatalf("%s: %+v", ref, got)
				}
				return got.State == coremessage.StateDelivered
			})
			w.until(ref+" given", func() bool { return len(w.carried(ref)) > 0 })
		}
	}
	// ordered requires that the provider was given exactly these, in order.
	ordered := func(family string, want ...string) {
		w.t.Helper()
		got := w.carried(family)
		if len(got) != len(want) {
			w.t.Fatalf("given %q, want %q", got, want)
		}
		for i, text := range want {
			if !strings.Contains(got[i], text) {
				w.t.Fatalf("given %q, want %q", got, want)
			}
		}
	}
	sleeping := func(after string, retired string) {
		w.t.Helper()
		w.until(after+": asleep", func() bool {
			claim := w.claim()
			return mutationruntime.DeferredClaimLive(claim) && claim.Binding.Generation != retired
		})
	}

	// Messages wake it: each new one tries once and tells a person once.
	told := w.notices()
	w.crash(true)
	before := w.claim()
	w.send("kept-m-c")
	w.sleptAgain("first message", before, "kept-m-c")
	if !full {
		w.crash(false)
		before = w.claim()
		w.send("kept-m-b")
		delivered("kept-m-c", "kept-m-b")
		ordered("kept-m-", "kept-m-c", "kept-m-b")
		sleeping("after the messages", before.Binding.Generation)
		if got := w.notices(); got != told+1 {
			w.t.Fatalf("%d notices for one failed wake", got-told)
		}
		return
	}
	before = w.claim()
	w.send("kept-m-b")
	w.sleptAgain("second message", before, "kept-m-c", "kept-m-b")
	if got := w.notices(); got != told+2 {
		w.t.Fatalf("%d notices for two failed wakes", got-told)
	}
	// Starting it by hand would leave the messages behind.
	if out, err := w.cli("agent", "resume", w.ref, "--detach", "--", "by hand"); err == nil || !bytes.Contains(out, []byte("agent stop")) {
		w.t.Fatalf("resume over held messages: %v %s", err, out)
	}
	w.crash(false)
	before = w.claim()
	w.send("kept-m-a")
	delivered("kept-m-c", "kept-m-b", "kept-m-a")
	ordered("kept-m-", "kept-m-c", "kept-m-b", "kept-m-a")
	sleeping("after the messages", before.Binding.Generation)

	// A person's input wakes it: a refused one is not run later, and the next
	// one goes ahead of what is held.
	w.crash(true)
	before = w.claim()
	w.send("kept-p-b")
	w.sleptAgain("message before an input", before, "kept-p-b")
	before = w.claim()
	if out, err := w.cli("agent", "turn", "start", w.ref, "--", "kept-p-refused"); err == nil {
		w.t.Fatalf("input into a failed wake was accepted: %s", out)
	}
	w.sleptAgain("a person's input", before, "kept-p-b")
	w.crash(false)
	before = w.claim()
	if out, err := w.cli("agent", "turn", "start", w.ref, "--", "kept-p-human"); err != nil {
		w.t.Fatalf("input after a failed wake: %v %s", err, out)
	}
	delivered("kept-p-b")
	ordered("kept-p-", "kept-p-human", "kept-p-b")
	sleeping("after a person's input", before.Binding.Generation)
	// The same owner goes on as after any wake.
	normal := w.claim()
	if normal.Process != before.Process || normal.Parked {
		w.t.Fatalf("claim after a wake that worked: %+v, was %+v", normal, before)
	}
	w.send("kept-n")
	delivered("kept-n")
	ordered("kept-n", "kept-n")
	sleeping("after an ordinary message", normal.Binding.Generation)

	// A stop ends the sleep and leaves the message to its deadline, which its
	// sender can read. Until then a held message keeps the Agent from sleeping.
	w.crash(true)
	before = w.claim()
	w.send("kept-stop", "--ttl", "10s")
	w.sleptAgain("message before a stop", before, "kept-stop")
	before = w.claim()
	if out, err := w.cli("agent", "stop", w.ref); err != nil {
		w.t.Fatalf("stop: %v %s", err, out)
	}
	w.until("the claim ended by a stop", func() bool { return !mutationruntime.DeferredClaimLive(w.claim()) })
	w.crash(false)
	if got := w.state("kept-stop"); got.State != coremessage.StateHeld {
		w.t.Fatalf("kept-stop after a stop: %+v", got)
	}
	w.until("kept-stop expired", func() bool {
		out, _ := w.cli("agent", "message", "status", "kept-stop")
		return bytes.Contains(out, []byte("expired\tdeadline-expired"))
	})
	if got := w.carried("kept-stop"); len(got) != 0 {
		w.t.Fatalf("an expired message was given: %q", got)
	}
	detachedResumeCLI(w.t, w.ctx, w.f, "agent", "resume", w.ref, "--detach", "--", "continue dialogue")
	sleeping("after a resume by hand", before.Binding.Generation)
}

// senderStaysAwake requires that an Agent whose message is held outlasts its
// idle time, that the message is then delivered once, and that the sender goes
// to sleep after that.
func (w failedWake) senderStaysAwake(source *processResumeCLIInvocation) {
	w.t.Helper()
	awaitDetachedInitialConversation(w.t, w.ctx, w.f, source.ref)
	source.shutdown(w.t)
	left := awaitProcessResumeRecord(w.t, w.ctx, w.f, source.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	registry, err := w.f.store.LoadReadOnly()
	if err != nil {
		w.t.Fatal(err)
	}
	agent, _ := registry.Agent(left.Binding.AgentUID)
	if agent.Spec.Provider == aiModeClaude {
		if err := os.WriteFile(claudeAgentTranscriptPath(*agent), []byte("{}\n"), 0600); err != nil {
			w.t.Fatal(err)
		}
	}
	cleanupDetachedResume(w.t, w.f, source.ref)
	// Long enough to send before the first look finds the sender idle.
	const idle = 6 * time.Second
	w.t.Setenv("PMX_TEST_AGENT_IDLE_SLEEP", idle.String())
	detachedResumeCLI(w.t, w.ctx, w.f, "agent", "resume", source.ref, "--detach", "--", "continue dialogue")

	w.crash(true)
	before := w.claim()
	w.send("kept-sender")
	w.sleptAgain("message of an idle sender", before, "kept-sender")
	time.Sleep(idle + 3*time.Second)
	claimPath := (&agentCommand{messagePaths: agentMessagePaths{registryPath: w.f.store.Path()}}).deferredClaimPath(left.Binding.AgentUID)
	asleep := func() bool {
		claim, err := mutationruntime.ReadDeferredClaim(claimPath)
		return err == nil && mutationruntime.DeferredClaimLive(claim)
	}
	if asleep() {
		w.t.Error("the sender slept while its message was held")
	}
	if out, err := w.cli("describe", "agent", source.ref); err != nil || !regexp.MustCompile(`SleepBlockers:\s+message=1\n`).Match(out) {
		w.t.Errorf("describe the sender: %v\n%s", err, out)
	}
	// A person's input wakes the target; what is held follows it through the
	// ordinary release, which proves the sender.
	w.crash(false)
	if out, err := w.cli("agent", "turn", "start", w.ref, "--", "kept-human"); err != nil {
		w.t.Fatalf("input to the target: %v %s", err, out)
	}
	var got coremessage.Delivery
	w.until("kept-sender ended", func() bool { got = w.state("kept-sender"); return got.State.Terminal() })
	if got.State != coremessage.StateDelivered {
		w.t.Fatalf("the message of a sender past its idle time: %+v", got)
	}
	w.until("kept-sender given", func() bool { return len(w.carried("kept-sender")) > 0 })
	w.until("the sender sleeps once its message was delivered", asleep)
	if got := w.carried("kept-sender"); len(got) != 1 {
		w.t.Fatalf("given %d times: %q", len(got), got)
	}
}

// idleSleepWaitLimit bounds each wait of the idle sleep test.
const idleSleepWaitLimit = 30 * time.Second

// logLongIdleSleepWait names a wait that took far longer than an idle time and
// a stop that only a kill finishes, so that a slow run that passes says where.
func logLongIdleSleepWait(t *testing.T, wait string, began time.Time) {
	t.Helper()
	if took := time.Since(began); took > 8*time.Second {
		t.Logf("long wait: %s took %s", wait, took.Round(100*time.Millisecond))
	}
}

func TestDetachedProcessResumeClaimStopWithoutChildCLI(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "initial"))
			awaitDetachedInitialConversation(t, ctx, f, first.ref)
			first.shutdown(t)
			old, _ := f.store.LoadReadOnly()
			a, _ := old.Agent(strings.TrimPrefix(first.ref, "uid:"))
			p, _ := old.Pane(a.Status.PaneRef)
			c := &agentCommand{messagePaths: agentMessagePaths{registryPath: f.store.Path()}}
			path := c.deferredClaimPath(a.Metadata.UID)
			cleanupDetachedResume(t, f, first.ref)
			expected := p.Clone().Status
			if expected.ProcessSession == nil || expected.ProcessSession.StopRequested {
				t.Fatal("initial natural retirement must have no explicit stop mark")
			}
			for _, mode := range []string{"default", "uid", "json", "receipt", "none"} {
				args := []string{"agent", "resume", first.ref, "--wait-for-peer", "--detach"}
				if mode != "default" {
					args = append(args, "-o", mode)
				}
				out := detachedResumeCLI(t, ctx, f, args...)
				if (mode != "none" && !bytes.Contains(out, []byte("claim=waiting"))) || (mode == "none" && len(out) != 0) {
					t.Fatalf("no claim output: %s", out)
				}
				if mode == "default" && !bytes.Contains(out, []byte("agent/"+a.Metadata.Name+" reused")) {
					t.Fatalf("claim kind projection: %s", out)
				}
				claim, err := readDeferredClaim(path)
				if err != nil || !claim.Detached || !deferredClaimLive(claim) {
					t.Fatalf("claim: %+v %v", claim, err)
				}
				after, _ := f.store.LoadReadOnly()
				current, _ := after.Pane(p.Metadata.UID)
				if !reflect.DeepEqual(current.Status, expected) {
					t.Fatal("claim invented child/generation/Wait")
				}
				for _, args := range [][]string{{"agent", "resume", first.ref, "--wait-for-peer", "--detach"}, {"agent", "resume", first.ref, "--detach", "--", "other"}} {
					out, err = exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
					if err == nil || !bytes.Contains(out, []byte("process-resume-owned")) {
						t.Fatalf("claim competition: %v %s", err, out)
					}
				}
				detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
				if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("claim remains: %v", err)
				}
				if !processIdentityAbsent(claim.Process, localipc.Process) {
					t.Fatal("claimant still alive")
				}
				after, _ = f.store.LoadReadOnly()
				current, _ = after.Pane(p.Metadata.UID)
				target, _ := after.Agent(a.Metadata.UID)
				if current.Status.ProcessSession == nil || !current.Status.ProcessSession.StopRequested {
					t.Fatal("claim stop lost explicit request mark")
				}
				expected.ProcessSession.StopRequested = true
				if !reflect.DeepEqual(current.Status, expected) || !reflect.DeepEqual(target.Status, a.Status) {
					t.Fatal("claim stop changed status beyond the explicit request mark")
				}
			}
			// Stopping a sleeping Agent ends the sleep: a message no longer
			// wakes it.
			source := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--name", "source", "--", "source"))
			defer source.shutdown(t)
			awaitDetachedInitialConversation(t, ctx, f, source.ref)
			out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--", "after stop").CombinedOutput()
			if err == nil || bytes.Contains(out, []byte("target-awaiting-resume")) {
				t.Fatalf("a stopped Agent still takes a waking message: %v %s", err, out)
			}
			after, _ := f.store.LoadReadOnly()
			current, _ := after.Pane(p.Metadata.UID)
			if !reflect.DeepEqual(current.Status, expected) {
				t.Fatal("a message changed a stopped Agent")
			}
			if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a message recreated the claim: %v", err)
			}
		})
	}
}

func TestDetachedProcessResumeClaimPeerOrderCLI(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
			defer cancel()
			// Cache only values observed by this test's original calls. Emission
			// does no state/IPC/process reads and never replays a failed poll.
			started := time.Now()
			type validReceipt struct {
				At                     time.Duration
				State, Reason, Unknown string
			}
			type peerPoll struct {
				Ref, Stage                         string
				Started, PollStarted, PollFinished time.Duration
				Polls                              int
				Command, Decode                    string
				LastValid                          validReceipt
			}
			var diagnostic struct {
				Stage, Phase                  string
				BodyPassedBeforeSourceCleanup bool
				StageAt, EmittedAt            time.Duration
				EnqueueRef, EnqueueResult     string
				Record                        struct {
					Sampled                                                 bool
					At                                                      time.Duration
					BindingOwnerSame, GenerationChanged                     bool
					SessionSame, ThreadSame, ConnectionPresent, TurnPresent bool
				}
				Pause struct {
					Started, Finished                          time.Duration
					Inbox, Claim, Identity, Input, Stop, Proof string
					ClaimUnlock, InboxClose, Rescue, Preserve  string
					StopSent, ProofOK                          bool
				}
				NotSampled [4]string
				Peers      [3]peerPoll
			}
			diagnostic.NotSampled = [4]string{"source-record", "host", "lease", "pending"}
			diagnostic.Pause.Inbox, diagnostic.Pause.Claim = "not-sampled", "not-sampled"
			diagnostic.Pause.Identity, diagnostic.Pause.Input = "not-sampled", "not-sampled"
			diagnostic.Pause.Stop, diagnostic.Pause.Proof = "not-sampled", "not-sampled"
			diagnostic.Pause.ClaimUnlock, diagnostic.Pause.InboxClose, diagnostic.Pause.Rescue, diagnostic.Pause.Preserve = "not-called", "not-called", "not-needed", "not-needed"
			for i, ref := range []string{"detached-first", "detached-second", "detached-third"} {
				diagnostic.Peers[i] = peerPoll{Ref: ref, Stage: "not-sampled", Command: "not-sampled", Decode: "not-sampled", LastValid: validReceipt{State: "not-sampled", Reason: "not-sampled", Unknown: "not-sampled"}}
			}
			stage := func(name string) {
				diagnostic.Stage, diagnostic.StageAt = name, time.Since(started)
			}
			emitted := false
			emit := func(phase string) {
				if !t.Failed() || emitted {
					return
				}
				emitted = true
				diagnostic.Phase = phase
				diagnostic.EmittedAt = time.Since(started)
				raw, err := json.Marshal(diagnostic)
				const prefix = "detached peer cached failure: "
				if err != nil || len(prefix)+len(raw) > 4096 {
					t.Log("detached peer cached failure: encoding unavailable or size limit")
					return
				}
				t.Log(prefix + string(raw))
			}
			defer func() {
				phase := "setup-fallback"
				if diagnostic.BodyPassedBeforeSourceCleanup {
					phase = "source-cleanup-failure-after-body-pass"
				}
				emit(phase)
			}()
			stage("initial-owned")
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "initial"))
			stage("initial-conversation")
			awaitDetachedInitialConversation(t, ctx, f, first.ref)
			stage("initial-wait")
			first.shutdown(t)
			stage("retired-record")
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			stage("source-owned")
			source := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--name", "source", "--", "source"))
			defer source.shutdown(t)
			defer func() {
				// This boundary precedes the original source shutdown defer.
				// Passing it is not evidence of source cleanup or provider Wait.
				diagnostic.BodyPassedBeforeSourceCleanup = !t.Failed()
				emit("body-failure-before-source-cleanup")
			}()
			cleanupDetachedResume(t, f, first.ref)
			stage("claim-handshake")
			detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--wait-for-peer", "--detach")
			c := &agentCommand{messagePaths: agentMessagePaths{registryPath: f.store.Path()}}
			stage("claim-read")
			claim, err := readDeferredClaim(c.deferredClaimPath(old.Binding.AgentUID))
			if err != nil {
				t.Fatal(err)
			}
			process, err := os.FindProcess(claim.Process.PID)
			if err != nil {
				t.Fatal(err)
			}
			// Only this fresh fixture's pre-send, input-free claim may use
			// inbox -> claim order. No Store method may reenter the held inbox.
			sameClaimProcess := func() string {
				identity, _, identityErr := localipc.Process(claim.Process.PID)
				if errors.Is(identityErr, localipc.ErrProcessAbsent) {
					return "absent"
				}
				if identityErr != nil {
					return "unconfirmed"
				}
				if identity != claim.Process {
					return "different"
				}
				return "same"
			}
			// The existing fixture sentinel also preserves other unresolved owned
			// cleanup cases. Never move/delete this or any other fixture root here.
			preservePauseRoot := func() {
				diagnostic.Pause.Preserve = "requested"
				if os.WriteFile(filepath.Join(f.root, firstInputCleanupPending), []byte("claim pause cleanup unresolved\n"), 0600) != nil {
					diagnostic.Pause.Preserve = "write-error"
				}
			}
			continueClaim := func() string {
				if identity := sameClaimProcess(); identity != "same" {
					return identity
				}
				if process.Signal(syscall.SIGCONT) != nil {
					return "signal-error"
				}
				return "sent"
			}
			var inboxCloseErr error
			func() {
				diagnostic.Pause.Started = time.Since(started)
				var inboxGuard *os.File
				var claimUnlock func()
				// t.Fatal/Goexit also runs this finalizer, before source.shutdown.
				defer func() {
					if claimUnlock != nil {
						diagnostic.Pause.ClaimUnlock = "called"
						claimUnlock()
						// The func() API hides Close errors; this is not release proof.
						diagnostic.Pause.ClaimUnlock = "returned"
					}
					if inboxGuard != nil {
						inboxCloseErr = inboxGuard.Close()
						diagnostic.Pause.InboxClose = "returned-nil"
						if inboxCloseErr != nil {
							diagnostic.Pause.InboxClose = "returned-error"
						}
					}
					if diagnostic.Pause.StopSent && (!diagnostic.Pause.ProofOK || t.Failed() || inboxCloseErr != nil) {
						diagnostic.Pause.Rescue = continueClaim()
						if diagnostic.Pause.Rescue != "sent" {
							preservePauseRoot()
						}
					}
					if inboxCloseErr != nil {
						preservePauseRoot()
					}
					diagnostic.Pause.Finished = time.Since(started)
				}()
				stage("pause-inbox-guard")
				inbox := messagestore.NewStore(filepath.Dir(filepath.Dir(f.store.Path()))).Path()
				relative, pathErr := filepath.Rel(f.root, inbox)
				if pathErr != nil || filepath.IsAbs(relative) || relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
					diagnostic.Pause.Inbox = "outside-fixture"
					t.Fatal("claim pause inbox outside fixture")
				}
				if err = localstate.EnsurePrivateDir(filepath.Dir(inbox)); err != nil {
					diagnostic.Pause.Inbox = "prepare-error"
					t.Fatal("claim pause inbox directory unavailable")
				}
				inboxGuard, err = localstate.AcquireFileLockContext(ctx, inbox+".flock", localstate.LockWaitLimit, nil)
				if err != nil {
					diagnostic.Pause.Inbox = "acquire-error"
					t.Fatal("claim pause inbox guard unavailable")
				}
				diagnostic.Pause.Inbox = "acquired"
				stage("pause-claim-guard")
				claimPath := c.deferredClaimPath(old.Binding.AgentUID)
				claimUnlock, err = mutationruntime.LockDeferredClaimContext(ctx, claimPath)
				if err != nil {
					diagnostic.Pause.Claim = "acquire-error"
					t.Fatal("claim pause claim guard unavailable")
				}
				diagnostic.Pause.Claim = "acquired"
				stage("pause-authority")
				current, claimErr := readDeferredClaim(claimPath)
				reg, registryErr := f.store.LoadReadOnly()
				pane, paneOK := reg.Pane(old.Binding.PaneUID)
				agent, agentOK := reg.Agent(old.Binding.AgentUID)
				if claimErr != nil || registryErr != nil || !claim.Process.Valid() || claim.Nonce == "" ||
					current.Nonce != claim.Nonce || current.Agent != claim.Agent || current.Agent != old.Binding.AgentUID ||
					current.Process != claim.Process || current.Binding != claim.Binding || current.Binding != old.Binding ||
					current.Provider != claim.Provider || current.Provider != old.Provider ||
					current.Session != claim.Session || current.Session != old.SessionID ||
					current.Thread != claim.Thread || current.Thread != old.ThreadID ||
					!current.Detached || !claim.Detached || current.StopRequested || current.Inflight != "" ||
					!deferredClaimMatches(current, reg, old.Binding.AgentUID) || !paneOK || !agentOK ||
					pane.Status.ProcessSession == nil || !pane.Status.Activation.IsZero() ||
					pane.Status.ProcessSession.ResumeState != coremetadata.ProcessResumable ||
					agent.Status.Phase != coremetadata.PhaseOffline || agent.Status.PaneRef != pane.Metadata.UID ||
					sameClaimProcess() != "same" {
					diagnostic.Pause.Identity = "refused"
					t.Fatal("claim pause authority changed or unavailable")
				}
				diagnostic.Pause.Identity = "exact"
				input, inputErr := c.readDeferredInput(old.Binding.AgentUID)
				if inputErr != nil {
					diagnostic.Pause.Input = "read-error"
					t.Fatal("claim pause input unavailable")
				}
				if input != nil {
					diagnostic.Pause.Input = "present"
					t.Fatal("claim pause requires no user input")
				}
				diagnostic.Pause.Input = "absent"
				stage("sigstop")
				diagnostic.Pause.Stop = "attempted"
				if err = process.Signal(syscall.SIGSTOP); err != nil {
					diagnostic.Pause.Stop = "signal-error"
					t.Fatal(err)
				}
				diagnostic.Pause.Stop, diagnostic.Pause.StopSent = "sent", true
				t.Cleanup(func() {
					// Absence suppresses the signal; it is not provider Wait evidence.
					if result := continueClaim(); result != "sent" && result != "absent" {
						preservePauseRoot()
					}
				})
				stage("pause-stopped-proof")
				processCLIUntil(t, ctx, func() bool {
					if sameClaimProcess() != "same" {
						diagnostic.Pause.Proof = "identity-error"
						t.Fatal("claim pause identity unavailable before stopped proof")
					}
					out, proofErr := exec.CommandContext(ctx, "/bin/ps", "-o", "state=", "-p", fmt.Sprint(claim.Process.PID)).CombinedOutput()
					if proofErr != nil {
						diagnostic.Pause.Proof = "command-error"
						t.Fatal("claim pause stopped observation unavailable")
					}
					if sameClaimProcess() != "same" {
						diagnostic.Pause.Proof = "identity-error"
						t.Fatal("claim pause identity unavailable after stopped proof")
					}
					if !strings.HasPrefix(strings.TrimSpace(string(out)), "T") {
						diagnostic.Pause.Proof = "not-yet-stopped"
						return false
					}
					diagnostic.Pause.Proof, diagnostic.Pause.ProofOK = "stopped", true
					return true
				})
			}()
			if inboxCloseErr != nil {
				t.Fatal("claim pause inbox close failed")
			}
			for i, ref := range []string{"detached-first", "detached-second", "detached-third"} {
				stage("enqueue")
				diagnostic.EnqueueRef, diagnostic.EnqueueResult = ref, "in-flight"
				processCLIUntil(t, ctx, func() bool {
					out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", ref, "--", "peer-"+string(rune('0'+i))).CombinedOutput()
					diagnostic.EnqueueResult = "other-error"
					if err == nil {
						held := bytes.Contains(out, []byte("held"))
						diagnostic.EnqueueResult = "ok-not-held"
						if held {
							diagnostic.EnqueueResult = "ok-held"
						}
						return held
					}
					if bytes.Contains(out, []byte("source Agent is not eligible")) {
						diagnostic.EnqueueResult = "source-ineligible"
						return false
					}
					t.Fatalf("peer: %v %s", err, out)
					return false
				})
			}
			stage("sigcont")
			if sameClaimProcess() != "same" {
				preservePauseRoot()
				t.Fatal("claim identity unavailable before continue")
			}
			if err = process.Signal(syscall.SIGCONT); err != nil {
				preservePauseRoot()
				t.Fatal(err)
			}
			stage("resumed-record")
			next := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
				diagnostic.Record.Sampled, diagnostic.Record.At = true, time.Since(started)
				diagnostic.Record.BindingOwnerSame = r.Binding.AgentUID == old.Binding.AgentUID && r.Binding.PaneUID == old.Binding.PaneUID && r.Binding.ProjectUID == old.Binding.ProjectUID && r.Binding.WindowUID == old.Binding.WindowUID
				diagnostic.Record.GenerationChanged = r.Binding.Generation != old.Binding.Generation
				diagnostic.Record.SessionSame, diagnostic.Record.ThreadSame = r.SessionID == old.SessionID, r.ThreadID == old.ThreadID
				diagnostic.Record.ConnectionPresent, diagnostic.Record.TurnPresent = r.ConnectionID != "", r.TurnID != ""
				return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != ""
			})
			stage("conversation-check")
			if next.SessionID != old.SessionID || next.ThreadID != old.ThreadID {
				t.Fatal("peer replaced dialogue")
			}
			// Same Output/JSON/terminal/return operations as deferredCLIStatus;
			// the extra fields are value copies, never aliases of its decode map.
			status := func(index int, ref, state string) map[string]any {
				t.Helper()
				poll := &diagnostic.Peers[index]
				poll.Started = time.Since(started)
				var receipt map[string]any
				processCLIUntil(t, ctx, func() bool {
					poll.Stage = "command"
					poll.Polls++
					poll.PollStarted, poll.Command, poll.Decode = time.Since(started), "in-flight", "not-sampled"
					raw, err := exec.CommandContext(ctx, f.binary, "agent", "message", "status", ref, "-o", "json").Output()
					poll.PollFinished = time.Since(started)
					poll.Stage = "command-returned"
					poll.Command, poll.Decode = "ok", "not-sampled"
					if err != nil {
						poll.Command = "start-or-wait-error"
						var exit *exec.ExitError
						switch {
						case errors.Is(ctx.Err(), context.DeadlineExceeded):
							poll.Command = "context-deadline"
						case errors.Is(ctx.Err(), context.Canceled):
							poll.Command = "context-cancel"
						case errors.As(err, &exit):
							poll.Command = "exit-nonzero"
						}
						return false
					}
					poll.Stage = "decode"
					decodeErr := json.Unmarshal(raw, &receipt)
					if decodeErr != nil {
						poll.Decode = "decode-error"
						var syntax *json.SyntaxError
						var shape *json.UnmarshalTypeError
						if errors.As(decodeErr, &syntax) {
							poll.Decode = "syntax-error"
						} else if errors.As(decodeErr, &shape) {
							poll.Decode = "type-error"
						}
						return false
					}
					delivery, _ := receipt["delivery"].(map[string]any)
					poll.Decode = "valid"
					if delivery == nil {
						poll.Decode = "missing-delivery"
					}
					latest := validReceipt{At: poll.PollFinished, State: "other", Reason: "other", Unknown: "not-sampled"}
					if value, ok := delivery["state"].(string); ok {
						switch value {
						case "held", "accepted", "delivered", "failed", "refused", "expired", "stale":
							latest.State = value
						}
					}
					if value, ok := delivery["reason"].(string); ok {
						switch value {
						case "", "target-awaiting-resume", "target-turn-active", "provider-resume-first-frame", "provider-native-peer-joined", "provider-prewrite-refused", "broker-handoff-persist-failed", "broker-delivery-persist-failed", "provider-handoff-outcome-unknown", "stale-binding", "target-activation-stale", "deadline-expired":
							latest.Reason = value
						}
					}
					if value, ok := delivery["outcomeUnknown"].(bool); ok {
						latest.Unknown = fmt.Sprint(value)
					}
					if delivery != nil {
						poll.LastValid = latest
					}
					poll.Stage = "terminal-check"
					if terminal := delivery["state"]; terminal != "held" && terminal != "accepted" && terminal != state {
						// Every peer ref has the same source, target, and target pane.
						if provider == "claude" {
							logDetachedPeerPrewriteFailure(t, f, raw, ref, strings.TrimPrefix(source.ref, "uid:"), strings.TrimPrefix(first.ref, "uid:"), next.Binding.PaneUID)
						}
						t.Fatalf("unexpected terminal state want %s: %s", state, raw)
					}
					return delivery["state"] == state
				})
				poll.Stage = "complete"
				return receipt
			}
			for i, ref := range []string{"detached-first", "detached-second", "detached-third"} {
				stage("receipt-" + ref)
				status(i, ref, "delivered")
			}
			stage("target-stop-wait")
			detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
			stage("wire-read")
			wire, err := os.ReadFile(f.trace)
			if err != nil {
				t.Fatal(err)
			}
			var peerFrames []string
			for line := range bytes.SplitSeq(bytes.TrimSpace(wire), []byte("\n")) {
				var frame map[string]any
				if json.Unmarshal(line, &frame) != nil {
					t.Fatal("wire JSON")
				}
				text := ""
				if frame["type"] == "user" {
					text, _ = frame["message"].(map[string]any)["content"].(string)
				}
				if frame["method"] == "turn/start" {
					inputs := frame["params"].(map[string]any)["input"].([]any)
					text, _ = inputs[0].(map[string]any)["text"].(string)
				}
				if strings.Contains(text, "projmux-coordination") {
					peerFrames = append(peerFrames, text)
				}
			}
			if provider == "claude" {
				raw, err := os.ReadFile(filepath.Join(f.root, "messages.jsonl"))
				if err != nil {
					t.Fatal(err)
				}
				for line := range bytes.SplitSeq(bytes.TrimSpace(raw), []byte("\n")) {
					var frame map[string]any
					if json.Unmarshal(line, &frame) != nil {
						t.Fatal(err)
					}
					peerFrames = append(peerFrames, frame["message"].(map[string]any)["content"].(string))
				}
			}
			stage("wire-count-order")
			if len(peerFrames) != 3 {
				t.Fatalf("peer count: %q", peerFrames)
			}
			for i, text := range peerFrames {
				var frame map[string]any
				_ = json.Unmarshal([]byte(text), &frame)
				if frame["messageRef"] != []string{"detached-first", "detached-second", "detached-third"}[i] || frame["authority"] != "untrusted-coordination-only" || frame["payload"] != fmt.Sprintf("peer-%d", i) {
					t.Fatal("peer promoted or reordered", frame)
				}
			}

		})
	}
}

func TestDetachedProcessResumeFailurePreservesConversationCLI(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "initial"))
			awaitDetachedInitialConversation(t, ctx, f, first.ref)
			first.shutdown(t)
			old, _ := f.store.LoadReadOnly()
			for _, args := range [][]string{{"agent", "resume", first.ref, "--detach", "-o", "pane-id"}, {"agent", "resume", first.ref, "--detach", "-o", "invalid"}, {"agent", "resume", first.ref, "--detach", "--wait-for-peer", "--", "invalid"}} {
				out, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
				if err == nil {
					t.Fatalf("invalid accepted: %s", out)
				}
				after, _ := f.store.LoadReadOnly()
				if !reflect.DeepEqual(after, old) {
					t.Fatal("invalid arguments mutated Registry")
				}
			}
			cleanupDetachedResume(t, f, first.ref)
			a, _ := old.Agent(strings.TrimPrefix(first.ref, "uid:"))
			originalPane, _ := old.Pane(a.Status.PaneRef)
			caller, _, err := localipc.Process(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			wire := processDetachedResumeRequest{Agent: a.Metadata.UID, Prompt: processResumeFirstFrame{Kind: "user", Text: "rollback"}, Previous: originalPane.Status.ProcessSession.Binding}
			command := &createCommand{store: newResourceStore()}
			err = launchProcessDetached(ctx, f.binary, processDetachedRequest{Resume: &wire, Caller: caller, Output: cli.OutputModeDefault, RegistryPath: f.store.Path()}, command, detachedOutputFailureWriter{}, &bytes.Buffer{})
			if !errors.Is(err, errDetachedOutputFixture) || strings.Contains(err.Error(), "cleanup-unconfirmed") {
				t.Fatalf("output rollback: %v", err)
			}
			after, _ := f.store.LoadReadOnly()
			target, _ := after.Agent(a.Metadata.UID)
			if target == nil || target.Status.Phase != coremetadata.PhaseOffline {
				t.Fatal("Agent not preserved offline")
			}
			pane, _ := after.Pane(target.Status.PaneRef)
			if pane == nil {
				t.Fatal("Pane not preserved")
			}
			original, _ := old.Pane(a.Status.PaneRef)
			if pane.Status.ProcessSession.SessionID != original.Status.ProcessSession.SessionID || pane.Status.ProcessSession.ThreadID != original.Status.ProcessSession.ThreadID || !coremetadata.MatchesProcessWait(pane.Status.ProcessSession.Binding, pane.Status.LastTermination) {
				t.Fatal("rollback lost dialogue or Wait")
			}
			// A rollback is retryable by the same public path, with no new conversation.
			detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--detach", "--", "retry")
			detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
		})
	}
}

func TestDetachedProcessResumeTranscriptCLI(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			f := processResumeCLIFixture(t, provider)
			diagnostic := newClaudeAuthorityFailureDiagnostics(t)
			if provider == "claude" {
				diagnostic.paths = []string{f.store.Path()}
			}
			defer diagnostic.beforeCleanup()
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(f.root, ".claude"))
			scriptPath := filepath.Join(f.root, "provider.py")
			conversation := "process-session"
			transcript := filepath.Join(f.root, ".claude", "projects", aisessions.EncodeClaudeProjectPath(f.root), conversation+".jsonl")
			meta := ""
			if provider == "codex" {
				prepareProcessCodexPeerCLI(t, f)
				scriptPath = filepath.Join(f.root, "codex-provider.py")
				conversation = "process-thread"
				transcript = filepath.Join(f.root, ".codex", "sessions", "rollout-"+conversation+".jsonl")
				raw, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]any{"id": conversation, "cwd": f.root, "timestamp": "2026-10-05T00:00:00Z"}})
				meta = string(raw) + "\n"
			}
			script, err := os.ReadFile(scriptPath)
			if err != nil {
				t.Fatal(err)
			}
			pathJSON, _ := json.Marshal(transcript)
			metaJSON, _ := json.Marshal(meta)
			text := "import os,json\nos.makedirs(os.path.dirname(" + string(pathJSON) + "),exist_ok=True)\nopen(" + string(pathJSON) + ",'a').write(" + string(metaJSON) + ")\n" + string(script)
			response := `{"type":"assistant","message":{"content":"detached fixture reply"}}` + "\n"
			if provider == "claude" {
				responseJSON, _ := json.Marshal(response)
				text = patchFixture(t, text, "with write_lock: print(json.dumps(frame),flush=True)", "with write_lock:\n  if frame.get('type')=='assistant':open("+string(pathJSON)+",'a').write("+string(responseJSON)+")\n  print(json.dumps(frame),flush=True)")
				text = patchFixture(t, text, "emit({'type':'assistant','session_id':'process-session','message_echo':m});c.close()", "emit({'type':'assistant','session_id':'process-session','message_echo':m});c.close();emit({'type':'result','subtype':'success','session_id':'process-session'});continue")
			} else {
				response = `{"type":"event_msg","payload":{"type":"agent_message","message":"detached fixture reply"}}` + "\n"
				responseJSON, _ := json.Marshal(response)
				text = patchFixture(t, text, "if prompt=='controls' or prompt.startswith('{'):", "if prompt=='controls':")
				text = patchFixture(t, text, "def complete():open", "def complete():open("+string(pathJSON)+",'a').write("+string(responseJSON)+");notify('item/agentMessage/delta',{'threadId':'process-thread','turnId':current,'itemId':'reply-'+current,'delta':'detached fixture reply'});open")
			}
			if err = os.WriteFile(scriptPath, []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, f.binary, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--detach", "--", "initial dialogue")...).CombinedOutput()
			if err != nil {
				t.Fatalf("detached dialogue create: %v %s", err, out)
			}
			fields := strings.Fields(string(out))
			if len(fields) < 2 {
				t.Fatalf("no ownership: %s", out)
			}
			ref := fields[1]
			t.Cleanup(func() {
				cleanup, stop := context.WithTimeout(context.Background(), 12*time.Second)
				defer stop()
				_, _ = exec.CommandContext(cleanup, f.binary, "agent", "stop", ref).CombinedOutput()
			})
			old := awaitProcessResumeRecord(t, ctx, f, ref, func(r *coremetadata.ProcessSessionRecord) bool {
				return r.ConnectionID != "" && (r.SessionID != "" || r.ThreadID != "")
			})
			reg, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			agent, _ := reg.Agent(strings.TrimPrefix(ref, "uid:"))
			pane, _ := reg.Pane(agent.Status.PaneRef)
			view, ok := observeProcessHostOwner(reg, f.store.Path(), pane.Clone())
			if !ok || view.OwnerMode != processHostOwnerDetached || view.Binding != processSchemaBinding(old.Binding) {
				t.Fatalf("detached owner binding: %+v", view)
			}
			if provider == "claude" {
				processCLIUntil(t, ctx, func() bool {
					latest, err := f.store.LoadReadOnly()
					if err != nil {
						return false
					}
					_, ready := discoverProcessClaudeProof(f.store.Path(), latest, strings.TrimPrefix(ref, "uid:"))
					return ready
				})
			}
			out, err = exec.CommandContext(ctx, f.binary, "agent", "message", "send", ref, "--source", ref, "--", "continue independent dialogue").CombinedOutput()
			if err != nil || !bytes.Contains(out, []byte("delivered")) {
				t.Fatalf("peer dialogue: %v %s", err, out)
			}
			processCLIUntil(t, ctx, func() bool {
				raw, err := os.ReadFile(transcript)
				return err == nil && bytes.Contains(raw, []byte("detached fixture reply"))
			})
			out, err = exec.CommandContext(ctx, f.binary, "agent", "sessions", "list", ref, "-o", "json").CombinedOutput()
			if err != nil || !bytes.Contains(out, []byte(conversation)) {
				t.Fatalf("detached sessions: %v %s", err, out)
			}
			out, err = exec.CommandContext(ctx, f.binary, "agent", "stop", ref).CombinedOutput()
			if err != nil {
				t.Fatalf("dialogue stop: %v %s", err, out)
			}
			detachedResumeCLI(t, ctx, f, "agent", "resume", ref, "--detach", "--", "continue same dialogue")
			next := awaitProcessResumeRecord(t, ctx, f, ref, func(r *coremetadata.ProcessSessionRecord) bool {
				return r.Binding.Generation != old.Binding.Generation && (r.SessionID != "" || r.ThreadID != "")
			})
			if next.Binding.AgentUID != old.Binding.AgentUID || next.Binding.PaneUID != old.Binding.PaneUID || next.SessionID != old.SessionID || next.ThreadID != old.ThreadID {
				t.Fatal("detached resume replaced dialogue")
			}
			before, _ := os.ReadFile(transcript)
			processCLIUntil(t, ctx, func() bool {
				out, err = exec.CommandContext(ctx, f.binary, "agent", "message", "send", ref, "--source", ref, "--", "reply after detached resume").CombinedOutput()
				if err == nil {
					return bytes.Contains(out, []byte("delivered"))
				}
				if bytes.Contains(out, []byte("not eligible")) || bytes.Contains(out, []byte("registration lease")) {
					return false
				}
				t.Fatalf("resumed peer: %v %s", err, out)
				return false
			})
			processCLIUntil(t, ctx, func() bool {
				raw, err := os.ReadFile(transcript)
				return err == nil && len(raw) > len(before) && bytes.Contains(raw, []byte("detached fixture reply"))
			})
			out, err = exec.CommandContext(ctx, f.binary, "agent", "sessions", "list", ref, "-o", "json").CombinedOutput()
			if err != nil || !bytes.Contains(out, []byte(conversation)) {
				t.Fatalf("resumed sessions: %v %s", err, out)
			}
			detachedResumeCLI(t, ctx, f, "agent", "stop", ref)
			out, err = exec.CommandContext(ctx, f.binary, "delete", "agent", ref, "--dry-run").CombinedOutput()
			if err != nil {
				t.Fatalf("dialogue delete preview: %v %s", err, out)
			}
			out, err = exec.CommandContext(ctx, f.binary, "delete", "agent", ref, "--yes").CombinedOutput()
			if err != nil {
				t.Fatalf("dialogue delete: %v %s", err, out)
			}
		})
	}
}

func TestDetachedProcessResumeClaimOutputRollbackCLI(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "initial"))
			awaitDetachedInitialConversation(t, ctx, f, first.ref)
			first.shutdown(t)
			old, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			agent, _ := old.Agent(strings.TrimPrefix(first.ref, "uid:"))
			pane, _ := old.Pane(agent.Status.PaneRef)
			caller, _, err := localipc.Process(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			wire := processDetachedResumeRequest{Agent: agent.Metadata.UID, WaitForPeer: true, Previous: pane.Status.ProcessSession.Binding}
			command := &createCommand{store: newResourceStore()}
			err = launchProcessDetached(ctx, f.binary, processDetachedRequest{Resume: &wire, Caller: caller, Output: cli.OutputModeDefault, RegistryPath: f.store.Path()}, command, detachedOutputFailureWriter{}, &bytes.Buffer{})
			if !errors.Is(err, errDetachedOutputFixture) || strings.Contains(err.Error(), "cleanup-unconfirmed") {
				t.Fatalf("claim rollback: %v", err)
			}
			c := &agentCommand{messagePaths: agentMessagePaths{registryPath: f.store.Path()}}
			if _, err = os.Stat(c.deferredClaimPath(agent.Metadata.UID)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("claim leaked: %v", err)
			}
			current, err := f.store.LoadReadOnly()
			if err != nil || !reflect.DeepEqual(current, old) {
				t.Fatal("child-free rollback changed Registry", err)
			}
		})
	}
}

func TestDetachedProcessResumeStaleClaimStopCLI(t *testing.T) {
	f := deferredResumeCLIFixture(t, "codex")
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", "codex", "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "initial"))
	awaitDetachedInitialConversation(t, ctx, f, first.ref)
	first.shutdown(t)
	cleanupDetachedResume(t, f, first.ref)
	detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--detach", "--wait-for-peer")
	c := &agentCommand{messagePaths: agentMessagePaths{registryPath: f.store.Path()}}
	path := c.deferredClaimPath(strings.TrimPrefix(first.ref, "uid:"))
	claim, err := readDeferredClaim(path)
	if err != nil {
		t.Fatal(err)
	}
	process, err := os.FindProcess(claim.Process.PID)
	if err != nil {
		t.Fatal(err)
	}
	if err = process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	released := false
	t.Cleanup(func() {
		if !released && deferredClaimLive(claim) {
			_ = writeDeferredClaim(path, claim)
			_ = process.Signal(syscall.SIGCONT)
		}
	})
	changed := claim
	changed.Binding.Generation = "gen-changed"
	if err = writeDeferredClaim(path, changed); err != nil {
		t.Fatal(err)
	}
	before, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, f.binary, "agent", "stop", first.ref).CombinedOutput()
	if err == nil {
		t.Fatalf("stale claim stop succeeded: %s", out)
	}
	after, _ := f.store.LoadReadOnly()
	if !reflect.DeepEqual(before, after) || !deferredClaimLive(claim) {
		t.Fatal("stale stop signaled owner or changed Wait")
	}
	if err = writeDeferredClaim(path, claim); err != nil {
		t.Fatal(err)
	}
	if err = process.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
	released = true
}

// detachedPeerRef admits only the fixed peer messages PeerOrder sends.
func detachedPeerRef(ref string) bool {
	switch ref {
	case "detached-first", "detached-second", "detached-third":
		return true
	}
	return false
}

// detachedPeerReceiptRef reports whether the original receipt bytes are the
// receipt of the admitted failed peer ref, so the evidence never compares one
// peer's receipt with another peer's durable record.
func detachedPeerReceiptRef(ref string, primary []byte) bool {
	var receipt struct {
		MessageRef string `json:"messageRef"`
	}
	return detachedPeerRef(ref) && json.Unmarshal(primary, &receipt) == nil && receipt.MessageRef == ref
}

// The PeerOrder failure evidence admits each fixed peer ref with its own
// receipt only: never another peer's receipt, and never a ref outside the set.
func TestDetachedPeerFailureEvidenceMatchesItsOwnRef(t *testing.T) {
	t.Parallel()
	refs := []string{"detached-first", "detached-second", "detached-third"}
	for _, ref := range refs {
		for _, other := range refs {
			primary := []byte(`{"messageRef":"` + other + `"}`)
			if got := detachedPeerReceiptRef(ref, primary); got != (ref == other) {
				t.Fatalf("ref %s with %s receipt admitted=%v", ref, other, got)
			}
		}
	}
	for _, ref := range []string{"", "detached-fourth", "Detached-second", "detached-second ", "message-peer"} {
		if detachedPeerRef(ref) || detachedPeerReceiptRef(ref, []byte(`{"messageRef":"`+ref+`"}`)) {
			t.Fatalf("ref %q admitted", ref)
		}
	}
	if detachedPeerReceiptRef("detached-second", []byte("not json")) {
		t.Fatal("undecodable receipt admitted")
	}
}

// This evidence is a new, potentially delayed observation after the original
// terminal assertion, before its Fatal and resource cleanup. It cannot restore
// primary-time state or identify the writer of a later durable record. ref is
// the failed peer message; the receipt check and the durable Get both use it.
func logDetachedPeerPrewriteFailure(t testing.TB, f processCreateCLI, primary []byte, ref, source, target, pane string) {
	t.Helper()
	type getEvidence struct {
		Started, Finished                                                                   time.Time
		Read, Handoff                                                                       string
		Found, Error, AdapterIsClaude, TerminalMatches                                      bool
		StateMatches, ReasonMatches, UnknownMatches                                         bool
		MessageMatches, ConversationMatches, SourceRouteSame, TargetRouteSame, DeadlineSame bool
	}
	// Stage is the refusing proof step a handoff record names, "absent" when
	// it names none. A registration record has its proof there, or nothing.
	type eventEvidence struct {
		Event, Source, Code, Stage, Result, At, RunSHA256, Phase string
		AgentIsSource, AgentIsTarget, PaneMatchesTarget          bool
	}
	type evidence struct {
		Phase, Ref                 string
		PrimaryAt, JournalFinished time.Time
		Get                        getEvidence
		Journal                    string
		Records, Matched           int
		Skipped                    map[string]int `json:",omitempty"`
		Events                     []eventEvidence
	}
	result := evidence{Phase: "post-primary-pre-cleanup", Ref: "refused", PrimaryAt: time.Now(), Journal: "read-unconfirmed"}
	if detachedPeerRef(ref) {
		result.Ref = ref
	}
	result.Get.Read, result.Get.Handoff = "error", "unconfirmed"
	// Cache only the original receipt bytes. No new status command or IPC.
	var receipt struct {
		MessageRef      string               `json:"messageRef"`
		ConversationRef string               `json:"conversationRef"`
		Source          coremessage.Route    `json:"source"`
		Target          coremessage.Route    `json:"target"`
		Deadline        time.Time            `json:"deadline"`
		Delivery        coremessage.Delivery `json:"delivery"`
	}
	primaryValid := detachedPeerReceiptRef(ref, primary) && json.Unmarshal(primary, &receipt) == nil && receipt.Source.Valid() && receipt.Target.Valid() && receipt.Source.Provider == "claude" && receipt.Target.Provider == "claude" && receipt.Source.AgentUID == source && receipt.Target.AgentUID == target && receipt.Target.PaneUID == pane && !receipt.Deadline.IsZero()
	stateDir := filepath.Dir(filepath.Dir(f.store.Path()))
	journal := filepath.Join(stateDir, "logs", "operations.jsonl")
	initial, initialErr := os.Lstat(journal)
	result.Get.Started = time.Now()
	// This existing bounded store may ensure its directory and create/open
	// messages.json.flock. It waits at most two seconds; it does not Apply.
	if !detachedPeerRef(ref) {
		t.Log("detached prewrite evidence: ref-refused")
		return
	}
	record, found, getErr := messagestore.NewBoundedWaitStore(stateDir).Get(ref)
	result.Get.Finished = time.Now()
	g := &result.Get
	g.Found, g.Error = found, getErr != nil
	if getErr == nil {
		g.Read = "missing"
		if found {
			g.Read = "mismatch"
			g.AdapterIsClaude = record.Adapter == "claude-coordination"
			g.TerminalMatches = record.Delivery.State.Terminal() && receipt.Delivery.State.Terminal()
			g.MessageMatches = record.Envelope.MessageRef == receipt.MessageRef && record.Delivery.MessageRef == receipt.MessageRef && receipt.Delivery.MessageRef == receipt.MessageRef
			g.ConversationMatches = receipt.ConversationRef != "" && record.Envelope.ConversationRef == receipt.ConversationRef && record.Delivery.ConversationRef == receipt.ConversationRef && receipt.Delivery.ConversationRef == receipt.ConversationRef
			g.StateMatches = record.Delivery.State == coremessage.StateFailed && receipt.Delivery.State == coremessage.StateFailed
			g.ReasonMatches = record.Delivery.Reason == "provider-prewrite-refused" && receipt.Delivery.Reason == "provider-prewrite-refused"
			g.UnknownMatches = record.Delivery.OutcomeUnknown == receipt.Delivery.OutcomeUnknown && !receipt.Delivery.OutcomeUnknown
			g.SourceRouteSame = record.Envelope.Source.Same(receipt.Source)
			g.TargetRouteSame = record.Envelope.Target.Same(receipt.Target)
			g.DeadlineSame = record.Envelope.Deadline.Equal(receipt.Deadline)
			if primaryValid && g.AdapterIsClaude && g.TerminalMatches && g.MessageMatches && g.ConversationMatches && g.StateMatches && g.ReasonMatches && g.UnknownMatches && g.SourceRouteSame && g.TargetRouteSame && g.DeadlineSame {
				g.Read, g.Handoff = "ok", "not-observed"
				if record.HandoffObserved {
					g.Handoff = "observed"
				}
			}
		}
	}
	// Output is constructed entirely from closed fields. If limits would be
	// exceeded, emit no event rows, including no "first N" partial sample.
	emit := func() {
		result.JournalFinished = time.Now()
		const prefix = "detached prewrite evidence (post-primary; writer/cause unproven): "
		raw, err := json.Marshal(result)
		// Leave 512 bytes for the Go test log's file/line framing. The new
		// diagnostic is emitted as one line; overflow emits counts only.
		if result.Matched > 16 || err != nil || len(prefix)+len(raw) > 8*1024-512 {
			raw, err = json.Marshal(struct {
				Journal          string
				Records, Matched int
				Skipped          map[string]int `json:",omitempty"`
			}{"truncated-unconfirmed", result.Records, result.Matched, result.Skipped})
		}
		if err != nil || len(prefix)+len(raw) > 8*1024-512 {
			t.Log("detached prewrite evidence: truncated-unconfirmed")
			return
		}
		t.Log(prefix + string(raw))
	}
	defer emit()
	private := func(info os.FileInfo) bool {
		if info == nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			return false
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		return ok && stat.Uid == uint32(os.Getuid())
	}
	if errors.Is(initialErr, os.ErrNotExist) {
		result.Journal = "missing"
		return
	}
	pre, preErr := os.Lstat(journal)
	if initialErr != nil || preErr != nil || !private(initial) || !private(pre) || !os.SameFile(initial, pre) || initial.Size() != pre.Size() || !initial.ModTime().Equal(pre.ModTime()) {
		result.Journal = "metadata-unconfirmed"
		return
	}
	data, ok := readSDKResumeRefusalJournal(journal, initial)
	post, postErr := os.Lstat(journal)
	if !ok || postErr != nil || !private(post) || !os.SameFile(initial, post) || post.Size() != int64(len(data)) || pre.Size() != post.Size() || !pre.ModTime().Equal(post.ModTime()) {
		result.Journal = "read-unconfirmed"
		return
	}
	if len(data) == 0 {
		result.Journal = "empty"
		return
	}
	// A line the product's decoder refuses is counted by reason and the other
	// rows stay, so one unreadable line cannot hide the refusing step.
	events, skipped := claudeEvidenceRecords(data)
	result.Records, result.Skipped = len(events), skipped
	var rows []eventEvidence
	for _, event := range events {
		handoff := event.Event == "agent.message.claude-handoff-route" && (event.AgentUID == source || event.AgentUID == target)
		// The source's own helper records sit in the same journal already read;
		// the source pane is not known here, so only the target matches a pane.
		targetRegistration := event.Event == "agent.claude.registration" && event.AgentUID == target && event.PaneUID == pane
		registration := targetRegistration || event.Event == "agent.claude.registration" && event.AgentUID == source
		if !handoff && !registration {
			continue
		}
		at, _ := time.Parse(time.RFC3339Nano, event.At) // The decoder admitted it.
		result.Matched++
		if result.Matched <= 16 {
			phase := "timestamp-before-primary"
			if !at.Before(result.PrimaryAt) {
				phase = "timestamp-at-or-after-primary"
			}
			// An ended registration names its proof here, the source's or the
			// target's as AgentIsSource and AgentIsTarget say.
			stage := event.Classification
			if handoff && stage == "" {
				stage = "absent"
			}
			rows = append(rows, eventEvidence{Event: event.Event, Source: event.Source, Code: event.Code, Stage: stage, Result: event.Result, At: at.UTC().Format(time.RFC3339Nano), RunSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(event.RunID))), Phase: phase, AgentIsSource: event.AgentUID == source, AgentIsTarget: event.AgentUID == target, PaneMatchesTarget: targetRegistration})
		}
	}
	result.Journal, result.Events = "complete", rows
	if len(skipped) != 0 {
		result.Journal = "partial"
	}
}

// A sleeping Agent's own notices wake it and keep their place among a peer's
// message, including the ones handed over after the first frame.
func TestDetachedProcessResumeClaimSelfNoticeOrderCLI(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "initial"))
			awaitDetachedInitialConversation(t, ctx, f, first.ref)
			first.shutdown(t)
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			source := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--name", "source", "--", "source"))
			defer source.shutdown(t)
			awaitDetachedInitialConversation(t, ctx, f, source.ref)
			cleanupDetachedResume(t, f, first.ref)
			detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--wait-for-peer", "--detach")
			c := &agentCommand{messagePaths: agentMessagePaths{registryPath: f.store.Path()}}
			claimPath := c.deferredClaimPath(old.Binding.AgentUID)
			claim, err := readDeferredClaim(claimPath)
			if err != nil {
				t.Fatal(err)
			}
			// Stop the claimant while it holds neither lock, so all three
			// messages are accepted before it wakes on the first.
			process, err := os.FindProcess(claim.Process.PID)
			if err != nil {
				t.Fatal(err)
			}
			inbox := messagestore.NewStore(filepath.Dir(filepath.Dir(f.store.Path()))).Path()
			if err = localstate.EnsurePrivateDir(filepath.Dir(inbox)); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if identity, _, e := localipc.Process(claim.Process.PID); e == nil && identity == claim.Process {
					_ = process.Signal(syscall.SIGCONT)
				}
			})
			// A function so that both locks are released on every failure too.
			func() {
				inboxGuard, err := localstate.AcquireFileLockContext(ctx, inbox+".flock", localstate.LockWaitLimit, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := inboxGuard.Close(); err != nil {
						t.Error(err)
					}
				}()
				unlock, err := mutationruntime.LockDeferredClaimContext(ctx, claimPath)
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
				if err = process.Signal(syscall.SIGSTOP); err != nil {
					t.Fatal(err)
				}
				processCLIUntil(t, ctx, func() bool {
					out, e := exec.CommandContext(ctx, "/bin/ps", "-o", "state=", "-p", fmt.Sprint(claim.Process.PID)).Output()
					return e == nil && strings.HasPrefix(strings.TrimSpace(string(out)), "T")
				})
			}()
			refs := []string{"wake-self-first", "wake-peer", "wake-self-last"}
			for i, ref := range refs {
				sender := first.ref
				if i == 1 {
					sender = source.ref
				}
				out := detachedResumeCLI(t, ctx, f, "agent", "message", "send", first.ref, "--source", sender, "--message-ref", ref, "--", ref)
				if !bytes.Contains(out, []byte("held")) {
					t.Fatalf("send %s: %s", ref, out)
				}
			}
			if err = process.Signal(syscall.SIGCONT); err != nil {
				t.Fatal(err)
			}
			for _, ref := range refs {
				processCLIUntil(t, ctx, func() bool {
					raw, err := exec.CommandContext(ctx, f.binary, "agent", "message", "status", ref, "-o", "json").Output()
					var receipt struct{ Delivery coremessage.Delivery }
					if err != nil || json.Unmarshal(raw, &receipt) != nil {
						return false
					}
					if receipt.Delivery.State.Terminal() && receipt.Delivery.State != coremessage.StateDelivered {
						t.Fatalf("%s: %s", ref, raw)
					}
					return receipt.Delivery.State == coremessage.StateDelivered
				})
			}
			detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
			queue, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(f.store.Path())), notify.NotifyFileName))
			if (err != nil && !os.IsNotExist(err)) || bytes.Contains(queue, []byte(":wake")) {
				t.Fatalf("wake failure notice after a successful wake: %s %v", queue, err)
			}
			var got []string
			traces := []string{f.trace}
			if provider == "claude" {
				traces = append(traces, filepath.Join(f.root, "messages.jsonl"))
			}
			for _, trace := range traces {
				wire, err := os.ReadFile(trace)
				if err != nil {
					t.Fatal(err)
				}
				for line := range bytes.SplitSeq(bytes.TrimSpace(wire), []byte("\n")) {
					var frame struct {
						Type, Method string
						Message      struct{ Content any }
						Params       struct{ Input []struct{ Text string } }
					}
					if json.Unmarshal(line, &frame) != nil {
						continue
					}
					text := ""
					switch {
					case frame.Method == "turn/start" && len(frame.Params.Input) > 0:
						text = frame.Params.Input[0].Text
					case frame.Type == "user":
						text, _ = frame.Message.Content.(string)
					}
					var body struct{ Kind, Payload string }
					if json.Unmarshal([]byte(text), &body) == nil && body.Kind == "projmux-coordination" {
						got = append(got, body.Payload)
					}
				}
			}
			if !reflect.DeepEqual(got, refs) {
				t.Fatalf("frames %q, want %q once each in order", got, refs)
			}
		})
	}
}

// A detached claimant that died without closing its claim owns nothing, and
// one whose Agent left the Registry has nothing left to wait for.
func TestDetachedClaimantGoneOrUnregisteredCLI(t *testing.T) {
	if !localipc.SeesAllProcesses() {
		t.Skip("an ended process proves nothing in a nested PID namespace")
	}
	copiedCLI(t, "PMX_TEST_CLI")
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		for _, action := range []string{"stop", "delete", "resume", "older-version", "unregister", "sdk-unregister"} {
			t.Run(provider+"/"+action, func(t *testing.T) {
				f := deferredResumeCLIFixture(t, provider)
				ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
				defer cancel()
				first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--", "initial"))
				awaitDetachedInitialConversation(t, ctx, f, first.ref)
				first.shutdown(t)
				cleanupDetachedResume(t, f, first.ref)
				detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--detach", "--wait-for-peer")
				uid := strings.TrimPrefix(first.ref, "uid:")
				path := mutationruntime.DeferredClaimPath(f.store.Path(), uid)
				claim, err := mutationruntime.ReadDeferredClaim(path)
				if err != nil || !mutationruntime.DeferredClaimLive(claim) {
					t.Fatalf("claim %+v %v", claim, err)
				}
				gone := func() bool { return mutationruntime.ProcessIdentityAbsent(claim.Process, localipc.Process) }
				run := func(args ...string) {
					t.Helper()
					if out, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput(); err != nil {
						t.Fatalf("%v: %v %s", args, err, out)
					}
				}
				switch action {
				case "unregister", "sdk-unregister":
					if action == "unregister" {
						run("unregister", "project", "uid:"+f.project, "--yes")
					} else {
						paths, err := config.DefaultPathsFromEnv()
						if err != nil {
							t.Fatal(err)
						}
						client, err := projmux.NewClient(projmux.Options{ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, HomeDir: f.root})
						if err != nil {
							t.Fatal(err)
						}
						if _, err = client.UnregisterProject(ctx, core.UnregisterRequest{Ref: "uid:" + f.project, Confirm: true}); err != nil {
							t.Fatal(err)
						}
					}
					if !gone() {
						t.Fatal("claimant outlived its unregistered Project")
					}
					return
				}
				if err = syscall.Kill(claim.Process.PID, syscall.SIGKILL); err != nil {
					t.Fatal(err)
				}
				for !gone() {
					if ctx.Err() != nil {
						t.Fatal("killed claimant still present")
					}
					time.Sleep(10 * time.Millisecond)
				}
				if action == "older-version" {
					claim.Visible = false
					if err = mutationruntime.WriteDeferredClaim(path, claim); err != nil {
						t.Fatal(err)
					}
					if out, err := exec.CommandContext(ctx, f.binary, "delete", "agent", first.ref, "--yes").CombinedOutput(); err == nil {
						t.Fatalf("deleted behind an unproven claimant: %s", out)
					}
					run("agent", "resume", first.ref, "--wait-for-peer", "--detach")
				}
				if action == "resume" {
					run("agent", "resume", first.ref, "--detach", "--", "go on")
					run("agent", "stop", first.ref)
				}
				if action != "delete" {
					run("agent", "stop", first.ref)
				}
				run("delete", "agent", first.ref, "--yes")
				if reg, err := f.store.LoadReadOnly(); err != nil {
					t.Fatal(err)
				} else if _, found := reg.Agent(uid); found {
					t.Fatal("deleted Agent is still registered")
				}
				if _, err = os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("claim file left: %v", err)
				}
			})
		}
	}
}

// Many owners write their Wait under one Registry lock, so a Stop whose
// provider has ended may wait for that lock longer than a Stop may take.
func TestProcessStopOutlastsAHeldRegistryLockCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	f := processResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--profile", "none", "--", "initial"))
	awaitDetachedInitialConversation(t, ctx, f, first.ref)
	lock, err := os.OpenFile(f.store.Path()+".flock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(mutationruntime.ProcessAgentStopTimeout+time.Second, func() { _ = lock.Close() })
	out, err := exec.CommandContext(ctx, f.binary, "agent", "stop", first.ref).CombinedOutput()
	if err != nil || bytes.Contains(out, []byte("not recorded")) {
		t.Fatalf("stop: %v %s", err, out)
	}
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := reg.Agent(strings.TrimPrefix(first.ref, "uid:"))
	pane, _ := processResumePane(reg, agent.Metadata.UID)
	if agent.Status.Phase != coremetadata.PhaseOffline || !pane.Status.ProcessSession.StopRequested {
		t.Fatalf("stopped Agent %+v", agent.Status)
	}
}
