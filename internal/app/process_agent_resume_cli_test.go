package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"io"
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

	"github.com/crevissepartners/projmux/internal/config"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

type processResumeCLIInvocation struct {
	cmd     *exec.Cmd
	input   io.WriteCloser
	stderr  *bytes.Buffer
	ref     string
	done    bool
	cleanup claudeReadinessCleanup
}

func startResumeCLIInvocation(t *testing.T, ctx context.Context, f processCreateCLI, args []string) *processResumeCLIInvocation {
	t.Helper()
	run := &processResumeCLIInvocation{cmd: exec.CommandContext(ctx, f.binary, args...), stderr: &bytes.Buffer{}}
	run.cmd.Stderr = run.stderr
	var err error
	run.input, err = run.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := run.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = run.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		run.cleanup.before(t, f, run.ref, run.cmd)
		started := time.Now()
		closeErr := run.input.Close()
		run.cleanup.Close = append(run.cleanup.Close, claudeReadinessCallResult(started, closeErr))
		if !run.done {
			started = time.Now()
			killErr := run.cmd.Process.Kill()
			run.cleanup.Kill = append(run.cleanup.Kill, claudeReadinessCallResult(started, killErr))
			started = time.Now()
			waitErr := run.cmd.Wait()
			run.cleanup.CLIWait = append(run.cleanup.CLIWait, claudeReadinessCallResult(started, waitErr))
		}
		run.cleanup.after(t, f, run.ref)
	})
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil {
		t.Fatalf("ownership: %v %s", err, run.stderr.String())
	}
	fields := strings.Fields(line)
	if len(fields) != 6 || !strings.Contains(line, "runtime=process foreground=owned") {
		t.Fatalf("ownership %q", line)
	}
	run.ref = fields[1]
	return run
}
func (r *processResumeCLIInvocation) shutdown(t *testing.T) {
	t.Helper()
	started := time.Now()
	closeErr := r.input.Close()
	r.cleanup.Close = append(r.cleanup.Close, claudeReadinessCallResult(started, closeErr))
	started = time.Now()
	err := r.cmd.Wait()
	r.cleanup.CLIWait = append(r.cleanup.CLIWait, claudeReadinessCallResult(started, err))
	r.done = true
	if err != nil {
		t.Fatalf("owner Wait: %v %s", err, r.stderr.String())
	}
}
func awaitProcessResumeRecord(t *testing.T, ctx context.Context, f processCreateCLI, ref string, accept func(*coremetadata.ProcessSessionRecord) bool) coremetadata.ProcessSessionRecord {
	t.Helper()
	d := newClaudeReadinessTrace()
	for {
		d.Iteration++
		reg, err := f.store.LoadReadOnly()
		if !d.check("registry-read-ok", err == nil) {
			d.failure(t, f, ref)
			t.Fatal(err)
		}
		pane, _ := processResumePane(reg, strings.TrimPrefix(ref, "uid:"))
		if d.check("pane-present", pane != nil) && d.check("session-record-present", pane.Status.ProcessSession != nil) {
			d.record(pane.Status.ProcessSession)
			if d.check("opaque-accept-callback", accept(pane.Status.ProcessSession)) {
				return *pane.Status.ProcessSession.Clone()
			}
		}
		select {
		case <-ctx.Done():
			d.failure(t, f, ref)
			t.Fatal("process session predicate timed out")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// awaitProcessConversationConfirmed waits until the provider stream confirmed
// the conversation. A Claude SessionStart reservation alone does not survive
// owner Wait, so an owner stopped before this is not a resume candidate.
func awaitProcessConversationConfirmed(t *testing.T, ctx context.Context, f processCreateCLI, ref string) {
	t.Helper()
	processCLIUntil(t, ctx, func() bool {
		reg, err := f.store.LoadReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		agent, ok := reg.Agent(strings.TrimPrefix(ref, "uid:"))
		return ok && agent.Status.SessionRef != nil && agent.Status.SessionRef.ConversationID() != ""
	})
}
func assertProcessCLIForeground(t *testing.T, f processCreateCLI, record coremetadata.ProcessSessionRecord) {
	t.Helper()
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	pane, ok := reg.Pane(record.Binding.PaneUID)
	if !ok || pane.Status.Activation.Process == nil {
		t.Fatal("no live CLI owner")
	}
	view, ok := observeProcessHostOwner(reg, f.store.Path(), *pane)
	if !ok || view.OwnerMode != processHostOwnerForeground {
		t.Fatalf("public CLI owner observation: ok=%v, view=%+v", ok, view)
	}
}

func processResumeCLIFixture(t *testing.T, provider string) processCreateCLI {
	t.Helper()
	copiedCLI(t, "PMX_TEST_CLI")
	var f processCreateCLI
	if provider == aiModeCodex {
		f = newProcessCodexCreateCLI(t).processCreateCLI
	} else {
		f = newProcessCreateCLI(t)
	}
	if provider == aiModeClaude {
		path := filepath.Join(f.root, "provider.py")
		script, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		source := patchFixture(t, string(script), "s=socket.socket(socket.AF_UNIX);s.bind(path)", "if os.path.exists(path):os.unlink(path)\ns=socket.socket(socket.AF_UNIX);s.bind(path)")
		source = patchFixture(t, source, "path=os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],'provider.sock')", "open(os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],'argv.jsonl'),'a').write(json.dumps(sys.argv)+'\\n')\npath=os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],'provider.sock')")
		if err = os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(f.root, "claude"), []byte("#!/bin/sh\n"+processFixtureExports(f.root)+"exec python3 -u "+fmt.Sprintf("%q", path)+" \"$@\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if provider == aiModeCodex {
		raw, err := os.ReadFile(filepath.Join(f.root, "codex-provider.py"))
		if err != nil {
			t.Fatal(err)
		}
		script := patchFixture(t, string(raw), "elif method=='thread/start':", "elif method in ('thread/start','thread/resume'):")
		script = "import sys\nif '--version' in sys.argv: print('codex-cli 0.160.0');sys.exit(0)\n" + script
		path := filepath.Join(f.root, "codex-provider.py")
		if err := os.WriteFile(path, []byte(script), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.root, "codex"), []byte("#!/bin/sh\nexec python3 -u "+fmt.Sprintf("%q", path)+" \"$@\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func TestCodexResumeAttentionConflictRefusesBeforeProviderActualCLI(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(fmt.Sprintf("conflict=%t", conflict), func(t *testing.T) {
			f := processResumeCLIFixture(t, aiModeCodex)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
			awaitProcessConversationConfirmed(t, ctx, f, first.ref)
			first.shutdown(t)
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			attention := newProcessAttentionStore(filepath.Dir(filepath.Dir(f.store.Path())))
			if !conflict {
				second := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", first.ref})
				current := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.Binding.Generation != old.Binding.Generation })
				if current.ThreadID != old.ThreadID || second.ref != first.ref {
					t.Fatal("matching attention lost the recorded conversation")
				}
				second.shutdown(t)
				return
			}
			if err := attention.update(func(records map[string]processAttentionRecord) error {
				r := records[old.Binding.PaneUID]
				r.Binding.Generation = "gen-conflicting-attention"
				r.Binding.Operation = "op-conflicting-attention"
				records[old.Binding.PaneUID] = r
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			// Even a provider version probe would create this marker. The
			// conflict must refuse before launch preparation, not just RPC.
			marker := filepath.Join(f.root, "unexpected-provider")
			if err := os.WriteFile(filepath.Join(f.root, "codex"), []byte("#!/bin/sh\n: > "+fmt.Sprintf("%q", marker)+"\nexit 99\n"), 0700); err != nil {
				t.Fatal(err)
			}
			preserved := map[string][]byte{}
			for _, path := range []string{f.store.Path(), attention.path, filepath.Join(f.root, "wire.jsonl")} {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				preserved[path] = raw
			}
			for _, args := range [][]string{
				{"resume", first.ref, "--model", "different-model", "--", "must not send this turn"},
				{"resume", first.ref, "--model", "different-model", "--", "must not send this turn"},
				{"relaunch", first.ref, "--model", "different-model", "--effort", "high", "--yes"},
			} {
				out, err := exec.CommandContext(ctx, f.binary, append([]string{"agent"}, args...)...).CombinedOutput()
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 1 {
					t.Fatalf("conflict exit: %v %s", err, out)
				}
				for _, want := range []string{processResumeAttentionMismatch, "recordedGeneration=" + old.Binding.Generation, "attentionGeneration=gen-conflicting-attention", "recorded conversation preserved", "projmux describe agent " + first.ref} {
					if !bytes.Contains(out, []byte(want)) {
						t.Fatalf("missing %q: %s", want, out)
					}
				}
				if bytes.Contains(out, []byte("after this owned generation is retired")) || bytes.Contains(out, []byte("foreground=owned")) {
					t.Fatalf("incorrect retry or startup guidance: %s", out)
				}
				for path, before := range preserved {
					after, err := os.ReadFile(path)
					if err != nil || !bytes.Equal(before, after) {
						t.Fatalf("conflict changed %s: %v", filepath.Base(path), err)
					}
				}
				if _, err := os.Stat(marker); !os.IsNotExist(err) {
					t.Fatal("conflict invoked provider", err)
				}
			}
		})
	}
}

// The previous generation ended with an actual Wait each time, so what its
// attention record says cannot change whether the conversation resumes.
func TestProcessResumeIgnoresTheRecordOfAnEndedRunActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := processResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			store := newProcessAttentionStore(filepath.Dir(filepath.Dir(f.store.Path())))
			run := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--", "first task"))
			ref := run.ref
			awaitProcessConversationConfirmed(t, ctx, f, ref)
			run.shutdown(t)
			ended := func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable }
			first := awaitProcessResumeRecord(t, ctx, f, ref, ended)
			pane := first.Binding.PaneUID
			firstRow := attentionRecord(t, store, pane)
			if firstRow.Binding != processSchemaBinding(first.Binding) {
				t.Fatalf("first run wrote no record: %+v", firstRow)
			}
			unproven := firstRow
			unproven.Binding.Generation, unproven.Binding.Operation = "gen-unproven", "op-unproven"
			for _, spoil := range []struct {
				name string
				edit func() error
				// kept is a record that must outlive the resume.
				kept *processAttentionRecord
			}{
				{name: "own", edit: func() error { return nil }},
				{name: "absent", edit: func() error { return os.Remove(store.path) }},
				{name: "damaged", edit: func() error { return os.WriteFile(store.path, []byte(`{"broken":`), 0600) }},
				{name: "two generations behind", edit: func() error {
					return store.write(map[string]processAttentionRecord{pane: firstRow})
				}},
				{name: "no proof", kept: &unproven, edit: func() error {
					return store.write(map[string]processAttentionRecord{pane: unproven})
				}},
			} {
				if spoil.kept != nil && provider == aiModeCodex {
					continue // Codex refuses: TestCodexResumeAttentionConflictRefusesBeforeProviderActualCLI.
				}
				t.Run(spoil.name, func(t *testing.T) {
					before := awaitProcessResumeRecord(t, ctx, f, ref, ended)
					if err := spoil.edit(); err != nil {
						t.Fatal(err)
					}
					run := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", ref, "--", "next task"})
					current := awaitProcessResumeRecord(t, ctx, f, ref, func(r *coremetadata.ProcessSessionRecord) bool {
						return r.Binding.Generation != before.Binding.Generation && r.ConnectionID != ""
					})
					if run.ref != ref || current.SessionID != first.SessionID || current.ThreadID != first.ThreadID {
						t.Fatalf("resume left the conversation: %+v", current)
					}
					run.shutdown(t)
					records, err := store.read()
					if err != nil {
						t.Fatal(err)
					}
					if row := records[pane]; row.Binding != processSchemaBinding(current.Binding) || row.Provider != provider {
						t.Fatalf("the new run has no record: %+v", row)
					}
					want := 1
					if spoil.kept != nil {
						want = 2
						if _, r, ok := findProcessAttention(records, spoil.kept.Binding); !ok || !r.sameMeaning(*spoil.kept) {
							t.Fatalf("the unproven run lost its record: %+v", records)
						}
					}
					if len(records) != want {
						t.Fatalf("records=%+v, want %d", records, want)
					}
				})
			}
		})
	}
}

func TestProcessResumeActualCLIRoundTrip(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := processResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			prompt := "question"
			if provider == aiModeCodex {
				prompt = "controls"
			}
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", prompt))
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.TurnID != "" && len(r.Pending) > 0 })
			assertProcessCLIForeground(t, f, old)
			out, err := exec.CommandContext(ctx, f.binary, "agent", "resume", first.ref, "--", "refused live task").CombinedOutput()
			if err == nil || !bytes.Contains(out, []byte("process-resume-owned")) {
				t.Fatalf("live owner: %v %s", err, out)
			}
			first.shutdown(t)
			awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			for _, query := range [][]string{{"describe", "pane", "uid:" + old.Binding.PaneUID}, {"get", "panes", "--pane", "uid:" + old.Binding.PaneUID, "-o", "json"}} {
				output, err := exec.CommandContext(ctx, f.binary, query...).CombinedOutput()
				if err != nil || (!bytes.Contains(output, []byte("ResumeState")) && !bytes.Contains(output, []byte("resumeState"))) || !bytes.Contains(output, []byte("resumable")) {
					t.Fatalf("resume availability projection: %v %s", err, output)
				}
			}
			second := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", first.ref, "--", "new explicit task"})
			if second.ref != first.ref {
				t.Fatal("resume minted another Agent UID")
			}
			current := awaitProcessResumeRecord(t, ctx, f, second.ref, func(r *coremetadata.ProcessSessionRecord) bool {
				return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != "" && r.TurnID == ""
			})
			assertProcessCLIForeground(t, f, current)
			if current.Binding.PaneUID != old.Binding.PaneUID || current.Binding.OperationID == old.Binding.OperationID || current.History == nil || current.History.Binding != old.Binding || current.History.InterruptedTurnID != old.TurnID || len(current.History.Expired) != len(old.Pending) {
				t.Fatalf("resume history/current identities: %+v", current)
			}
			reg, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			if _, _, ok := reg.CurrentProcessActivation(old.Binding); ok {
				t.Fatal("old generation retained authority")
			}
			pane, _ := reg.Pane(current.Binding.PaneUID)
			socket := processClaudeHostSocket(f.store.Path(), current.Binding.PaneUID, current.Binding.Generation)
			var request any
			foreground := &processForegroundRequest{Authority: processhost.Authority{Binding: processSchemaBinding(old.Binding), Connection: old.ConnectionID, Session: old.SessionID}, Action: "turn", Operation: "old-generation-must-not-write", Prompt: "must not write"}
			if provider == aiModeCodex {
				foreground.Authority.Session = old.ThreadID
				socket = claudeadapter.ActivationLeaseDir(f.store.Path(), current.Binding.PaneUID, current.Binding.Generation) + "/codex-host.sock"
				request = codexProcessExchange{Foreground: foreground}
			} else {
				request = claudeProcessCheck{Foreground: foreground}
			}
			identity, err := localipc.InspectOwnedSocket(socket)
			if err != nil {
				t.Fatal(err)
			}
			stale, err := callProcessForeground(ctx, socket, identity, pane.Status.Activation.Process.HostProcess, request)
			if err == nil && stale.Accepted {
				t.Fatal("old generation wrote to new host")
			}
			out, err = exec.CommandContext(ctx, f.binary, "agent", "turn", "start", second.ref, "--", "next user task").CombinedOutput()
			if err != nil {
				t.Fatalf("next turn: %v %s", err, out)
			}
			second.shutdown(t)
			wire, err := os.ReadFile(f.trace)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(wire, []byte("new explicit task")) || !bytes.Contains(wire, []byte("next user task")) || bytes.Contains(wire, []byte("must not write")) {
				t.Fatalf("turn wire: %s", wire)
			}
			if provider == aiModeClaude {
				argv, err := os.ReadFile(filepath.Join(f.root, "argv.jsonl"))
				if err != nil {
					t.Fatal(err)
				}
				var calls [][]string
				for line := range bytes.SplitSeq(bytes.TrimSpace(argv), []byte("\n")) {
					var call []string
					if err = json.Unmarshal(line, &call); err != nil {
						t.Fatal(err)
					}
					calls = append(calls, call)
				}
				if len(calls) != 2 {
					t.Fatalf("Claude startup count: %s", argv)
				}
				// Creation and resume share the headless auto policy.
				if permissionModes(calls[0]) != "auto" || permissionModes(calls[1]) != "auto" {
					t.Fatalf("permission mode: create %q resume %q", calls[0], calls[1])
				}
				found := false
				for index, arg := range calls[1] {
					if arg == "--resume" && index+1 < len(calls[1]) && calls[1][index+1] == old.SessionID {
						found = true
					}
				}
				if !found {
					t.Fatalf("Claude did not resume recorded session: %s", argv)
				}
			}
			if provider == aiModeCodex && strings.Count(string(wire), "thread/start") != 1 {
				t.Fatal("resume created a replacement thread")
			}
		})
	}
}

func TestProcessResumeOwnerKillIsNotResumableActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := processResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			run := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
			record := awaitProcessResumeRecord(t, ctx, f, run.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" })
			reg, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			pane, _ := reg.Pane(record.Binding.PaneUID)
			child := pane.Status.Activation.Process.Child
			// Freeze the fixture supervisor so this specifically observes the
			// owner-only death window, even under a slow test runner. Both-gone
			// recovery has its own test below.
			_, supervisorPID, err := localipc.Process(child.PID)
			if err != nil {
				t.Fatal(err)
			}
			supervisor, _, err := localipc.Process(supervisorPID)
			if err != nil {
				t.Fatal(err)
			}
			if err := syscall.Kill(child.PID, syscall.SIGSTOP); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Kill(supervisorPID, syscall.SIGSTOP); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if current, _, err := localipc.Process(child.PID); err == nil && current == child {
					_ = syscall.Kill(child.PID, syscall.SIGCONT)
				}
				if current, _, err := localipc.Process(supervisorPID); err == nil && current == supervisor {
					_ = syscall.Kill(supervisorPID, syscall.SIGCONT)
				}
			})
			t.Cleanup(func() {
				if identity, _, err := localipc.Process(child.PID); err == nil && identity == child {
					_ = syscall.Kill(child.PID, syscall.SIGKILL)
				}
			})
			if err = run.cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = run.cmd.Wait()
			run.done = true
			if current, _, err := localipc.Process(child.PID); err != nil || current != child {
				t.Fatal("provider must remain alive in owner-only fixture", err)
			}
			out, err := exec.CommandContext(ctx, f.binary, "agent", "resume", run.ref, "--", "must refuse").CombinedOutput()
			if err == nil || !bytes.Contains(out, []byte("process-resume-not-resumable")) {
				t.Fatalf("KILL resume: %v %s", err, out)
			}
			if err := syscall.Kill(child.PID, syscall.SIGCONT); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Kill(supervisorPID, syscall.SIGCONT); err != nil {
				t.Fatal(err)
			}
			for {
				identity, _, err := localipc.Process(child.PID)
				if err != nil || identity != child {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("owned child survived owner death")
				case <-time.After(10 * time.Millisecond):
				}
			}
		})
	}
}

func TestProcessResumeMissingFrameAndAmbiguousPaneActualCLI(t *testing.T) {
	f := processResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	run := startResumeCLIInvocation(t, ctx, f, f.args("--", "first task"))
	awaitProcessResumeRecord(t, ctx, f, run.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.SessionID != "" })
	run.shutdown(t)
	before, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, f.binary, "agent", "resume", run.ref).CombinedOutput()
	if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 2 || !bytes.Contains(out, []byte("requires -- <prompt>")) {
		t.Fatalf("Claude absent first frame: %v %s", err, out)
	}
	after, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if before.UpdatedAt != after.UpdatedAt {
		t.Fatal("missing first frame mutated registry")
	}
	_, _, err = f.store.UpdateConvergent(func(reg *coremetadata.Registry) error {
		pane, _ := processResumePane(*reg, strings.TrimPrefix(run.ref, "uid:"))
		duplicate := pane.Clone()
		duplicate.Metadata.UID += "-other"
		duplicate.Metadata.Name += "-other"
		duplicate.Status.ProcessSession.Binding.PaneUID = duplicate.Metadata.UID
		reg.Panes = append(reg.Panes, duplicate)
		for _, reservation := range reg.NameReservations {
			if reservation.Kind == coremetadata.KindPane && reservation.UID == pane.Metadata.UID {
				reservation.UID, reservation.Name = duplicate.Metadata.UID, duplicate.Metadata.Name
				reg.NameReservations = append(reg.NameReservations, reservation)
				break
			}
		}
		return reg.Validate()
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err = exec.CommandContext(ctx, f.binary, "agent", "resume", run.ref, "--", "must refuse").CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("process-resume-refused")) {
		t.Fatalf("ambiguous Pane: %v %s", err, out)
	}
}

func TestProcessResumeOutputModesAndCodexEmptyReattachActualCLI(t *testing.T) {
	f := processResumeCLIFixture(t, aiModeCodex)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ThreadID != "" })
	first.shutdown(t)
	for _, mode := range []string{"uid", "json", "receipt", "none"} {
		args := []string{"agent", "resume", first.ref, "-o", mode}
		// Empty input is an explicit Codex reattachment; later user turns use the
		// public turn command rather than a synthetic resume prompt.
		cmd := exec.CommandContext(ctx, f.binary, args...)
		input, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		output, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := false
		t.Cleanup(func() {
			_ = input.Close()
			if !done {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}
		})
		defer func() {
			if t.Failed() {
				t.Logf("resume mode %s stderr: %s", mode, stderr.String())
			}
		}()
		current := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.Binding.Generation != old.Binding.Generation })
		switch mode {
		case "uid":
			line, err := bufio.NewReader(output).ReadString('\n')
			if err != nil || strings.TrimSpace(line) != strings.TrimPrefix(first.ref, "uid:") {
				t.Fatalf("UID projection %q %v", line, err)
			}
		case "json", "receipt":
			var result map[string]any
			if err = json.NewDecoder(output).Decode(&result); err != nil {
				t.Fatal(err)
			}
			if mode == "receipt" {
				if result["operation"] != "agent.resume" {
					t.Fatalf("resume receipt %v", result)
				}
			} else if result["kind"] != resourceListKind(coremetadata.KindAgent, false) {
				t.Fatalf("JSON projection %v", result)
			}
		}
		_ = input.Close()
		rest, readErr := io.ReadAll(output)
		err = cmd.Wait()
		done = true
		if err != nil || readErr != nil {
			t.Fatalf("mode %s Wait: %v %v %s", mode, err, readErr, stderr.String())
		}
		assertProcessOwnerStop(t, f.store.Path(), stderr.String(), diagnostics.OwnerStopStdinEOF, cmd.Process.Pid)
		projectionStderr := processOwnerStderrProjection(t, stderr.String(), diagnostics.OwnerStopStdinEOF)
		if mode == "none" && (len(rest) > 0 || projectionStderr != "") {
			t.Fatalf("none displayed stdout=%s stderr=%s", rest, stderr.String())
		}
		if mode != "none" && !strings.Contains(stderr.String(), "runtime=process foreground=owned") {
			t.Fatalf("mode %s missing ownership stderr: %s", mode, stderr.String())
		}
		old = current
	}
	wire, err := os.ReadFile(f.trace)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(wire), `"method":"thread/start"`) > 1 || strings.Count(string(wire), "thread/start") != 1 || strings.Count(string(wire), "turn/start") != 1 {
		t.Fatalf("empty reattach created a thread or synthetic task: %s", wire)
	}
}

func TestProcessResumePreSpawnFailureCanRetryActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := processResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			prompt := "question"
			if provider == aiModeCodex {
				prompt = "controls"
			}
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", prompt))
			awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.TurnID != "" && len(r.Pending) > 0 })
			first.shutdown(t)
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			command := New().agent
			const generation = "test-unspawned-resume"
			command.rebind.create.newGeneration = func() (string, error) { return generation, nil }
			lease := claudeadapter.ActivationLeaseDir(f.store.Path(), old.Binding.PaneUID, generation)
			file, err := os.OpenFile(lease, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				t.Fatal(err)
			}
			_ = file.Close()
			t.Cleanup(func() { _ = os.Remove(lease) })
			request, err := newProcessAgentResumeRequest(processAgentResumeOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: old.Binding.AgentUID}, Prompt: processResumeFirstFrame{Kind: "user", Text: "retry task"}})
			if err != nil {
				t.Fatal(err)
			}
			result, err := command.resumeProcessAgent(ctx, request)
			if err == nil || result.Handle != nil {
				t.Fatal("occupied lease did not refuse before spawn", err)
			}
			failure := result.fail(err)
			if strings.Contains(failure.Error(), "delete") || !strings.Contains(failure.Error(), "conversation preserved") || !strings.Contains(failure.Error(), "retry: projmux agent resume") {
				t.Fatal("resume failure lost conversation guidance", failure)
			}
			reg, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			pane, _ := reg.Pane(old.Binding.PaneUID)
			agent, _ := reg.Agent(old.Binding.AgentUID)
			if !reflect.DeepEqual(pane.Status.ProcessSession, &old) || agent.Status.Phase != coremetadata.PhaseOffline {
				t.Fatal("failed startup did not restore resumable record")
			}
			if err := os.Remove(lease); err != nil {
				t.Fatal(err)
			}
			retry := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", first.ref, "--", "retry task"})
			if retry.ref != first.ref {
				t.Fatal("retry replaced Agent identity")
			}
			retry.shutdown(t)
		})
	}
}

func TestProcessResumeSupervisorSpawnFailureCanRetryActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := processResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "task"))
			// This retry/claim setup requires an initialized conversation before EOF.
			awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
				return r.ConnectionID != "" && (r.SessionID != "" || r.ThreadID != "")
			})
			awaitProcessConversationConfirmed(t, ctx, f, first.ref)
			first.shutdown(t)
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			stat, err := os.Stat(executable)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(executable, stat.Mode().Perm()) })
			// The isolated go-test executable is the supervisor chosen by the API.
			// Keep the separately copied public CLI executable available for retry.
			if err := os.Chmod(executable, stat.Mode().Perm()&^0111); err != nil {
				t.Fatal(err)
			}
			request, err := newProcessAgentResumeRequest(processAgentResumeOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: old.Binding.AgentUID}, Prompt: processResumeFirstFrame{Kind: "user", Text: "retry task"}})
			if err != nil {
				t.Fatal(err)
			}
			result, startErr := New().agent.resumeProcessAgent(ctx, request)
			if err := os.Chmod(executable, stat.Mode().Perm()); err != nil {
				t.Fatal(err)
			}
			if startErr == nil || result.Handle == nil || !result.hasNoChild() {
				t.Fatal("supervisor spawn failure did not return an unspawned handle", startErr)
			}
			failure := result.fail(startErr)
			if strings.Contains(failure.Error(), "delete") || strings.Contains(failure.Error(), "Wait evidence is unavailable") {
				t.Fatal("unspawned failure invented cleanup or Wait guidance", failure)
			}
			reg, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			pane, _ := reg.Pane(old.Binding.PaneUID)
			agent, _ := reg.Agent(old.Binding.AgentUID)
			if !reflect.DeepEqual(pane.Status.ProcessSession, &old) || agent.Status.Phase != coremetadata.PhaseOffline {
				t.Fatal("unspawned handle did not restore resumable conversation")
			}
			retry := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", first.ref, "--", "retry task"})
			if retry.ref != first.ref {
				t.Fatal("retry replaced Agent identity")
			}
			retry.shutdown(t)
		})
	}
}

// deferredResumeCLIFixture completes peer turns in the protocol fixture so
// the ordinary provider adapter can admit the next held envelope in order.
func deferredResumeCLIFixture(t *testing.T, provider string) processCreateCLI {
	t.Helper()
	f := processResumeCLIFixture(t, provider)
	if err := os.WriteFile(filepath.Join(f.root, "tmux"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if provider == aiModeCodex {
		prepareProcessCodexPeerCLI(t, f)
		path := filepath.Join(f.root, "codex-provider.py")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, []byte(patchFixture(t, string(raw), "prompt=='controls' or prompt.startswith('{')", "prompt=='controls'")), 0600); err != nil {
			t.Fatal(err)
		}
	} else {
		path := filepath.Join(f.root, "provider.py")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		script := patchFixture(t, string(raw), "  inp={'questions'", "  emit({'type':'result','subtype':'success','session_id':'process-session'})\n  continue\n  inp={'questions'")
		script = patchFixture(t, script, "'provider.sock'", "'provider-%s.sock'%os.getpid()")
		if err = os.WriteFile(path, []byte(script), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

type deferredCLIClaim struct {
	cmd     *exec.Cmd
	input   io.WriteCloser
	output  *bufio.Reader
	stderr  bytes.Buffer
	done    bool
	cleanup claudeReadinessCleanup
}

func startDeferredCLIClaim(t *testing.T, ctx context.Context, f processCreateCLI, ref string) *deferredCLIClaim {
	t.Helper()
	run := &deferredCLIClaim{cmd: exec.CommandContext(ctx, f.binary, "agent", "resume", ref, "--wait-for-peer")}
	run.cmd.Stderr = &run.stderr
	var err error
	run.input, err = run.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := run.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	run.output = bufio.NewReader(out)
	if err = run.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		run.cleanup.before(t, f, ref, run.cmd)
		started := time.Now()
		closeErr := run.input.Close()
		run.cleanup.Close = append(run.cleanup.Close, claudeReadinessCallResult(started, closeErr))
		if !run.done {
			started = time.Now()
			killErr := run.cmd.Process.Kill()
			run.cleanup.Kill = append(run.cleanup.Kill, claudeReadinessCallResult(started, killErr))
			started = time.Now()
			waitErr := run.cmd.Wait()
			run.cleanup.CLIWait = append(run.cleanup.CLIWait, claudeReadinessCallResult(started, waitErr))
		}
		run.cleanup.after(t, f, ref)
	})
	line, err := run.output.ReadString('\n')
	if err != nil || !strings.Contains(line, "runtime=process foreground=claimed") || len(strings.Fields(line)) != 6 {
		t.Fatalf("claim output %q %v %s", line, err, run.stderr.String())
	}
	return run
}

func (run *deferredCLIClaim) finish(t *testing.T) {
	t.Helper()
	started := time.Now()
	closeErr := run.input.Close()
	run.cleanup.Close = append(run.cleanup.Close, claudeReadinessCallResult(started, closeErr))
	started = time.Now()
	err := run.cmd.Wait()
	run.cleanup.CLIWait = append(run.cleanup.CLIWait, claudeReadinessCallResult(started, err))
	if err != nil {
		t.Fatalf("claim Wait: %v %s", err, run.stderr.String())
	}
	run.done = true
}

func deferredCLIStatus(t *testing.T, ctx context.Context, f processCreateCLI, ref, state string) map[string]any {
	t.Helper()
	var receipt map[string]any
	processCLIUntil(t, ctx, func() bool {
		raw, err := exec.CommandContext(ctx, f.binary, "agent", "message", "status", ref, "-o", "json").Output()
		if err != nil {
			return false
		}
		if json.Unmarshal(raw, &receipt) != nil {
			return false
		}
		delivery, _ := receipt["delivery"].(map[string]any)
		if terminal := delivery["state"]; terminal != "held" && terminal != "accepted" && terminal != state {
			t.Fatalf("unexpected terminal state want %s: %s", state, raw)
		}
		return delivery["state"] == state
	})
	return receipt
}

func TestDeferredPeerWakeAndKilledClaimantActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		for _, killed := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/killed=%t", provider, killed), func(t *testing.T) {
				f := deferredResumeCLIFixture(t, provider)
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
				// This retry/claim setup requires an initialized conversation before EOF.
				awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
					return r.ConnectionID != "" && (r.SessionID != "" || r.ThreadID != "")
				})
				awaitProcessConversationConfirmed(t, ctx, f, first.ref)
				first.shutdown(t)
				old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
				args := f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--name", "source", "--", "source task")
				source := startResumeCLIInvocation(t, ctx, f, args)
				awaitProcessResumeRecord(t, ctx, f, source.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" })
				send := func(ref, text string) ([]byte, error) {
					return exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", ref, "--", text).CombinedOutput()
				}
				before, beforeErr := send("no-claim", "without claimant")
				route := newClaudeReadinessTrace()
				route.Iteration = 1
				for route.check("source-ineligible", bytes.Contains(before, []byte("source Agent is not eligible"))) {
					route.result("source-command", beforeErr)
					select {
					case <-ctx.Done():
						if provider == aiModeClaude {
							route.failure(t, f, source.ref)
						}
						t.Fatal("source route never ready")
					case <-time.After(10 * time.Millisecond):
					}
					before, beforeErr = send("no-claim", "without claimant")
					route.Iteration++
				}
				if beforeErr == nil {
					t.Fatalf("unclaimed accepted: %s", before)
				}
				claim := startDeferredCLIClaim(t, ctx, f, first.ref)
				for _, args := range [][]string{{"agent", "resume", first.ref, "--wait-for-peer"}, {"agent", "resume", first.ref, "--", "other user"}} {
					out, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
					if err == nil || !bytes.Contains(out, []byte("process-resume-owned")) {
						t.Fatalf("claim exclusion: %v %s", err, out)
					}
				}
				// SIGSTOP keeps the exact claimant alive while messages accumulate; SIGKILL
				// then proves takeover without Close, before any frame has been dispatched.
				deferredPauseClaimant(t, ctx, f, first.ref, claim)
				refs := []string{"deferred-first", "deferred-second", "deferred-third"}
				state := filepath.Dir(filepath.Dir(f.store.Path()))
				store := messagestore.NewStore(state)
				var firstRecord messagestore.Record
				for i, ref := range refs {
					out, err := send(ref, fmt.Sprintf("peer-%d", i))
					if err != nil || !bytes.Contains(out, []byte("held\ttarget-awaiting-resume")) {
						t.Fatalf("held send %v %s", err, out)
					}
					receipt := deferredCLIStatus(t, ctx, f, ref, "held")
					if receipt["target"].(map[string]any)["activationGeneration"] != old.Binding.Generation {
						t.Fatal("held route not retired generation")
					}
					if i == 0 {
						var found bool
						firstRecord, found, err = store.Get(ref)
						if err != nil || !found {
							t.Fatal("first record", err)
						}
					}
				}
				expected, err := deferredPeerText(firstRecord)
				if err != nil {
					t.Fatal(err)
				}
				if killed {
					err = claim.cmd.Process.Kill()
				} else {
					err = claim.cmd.Process.Signal(syscall.SIGTERM)
					if err == nil {
						err = claim.cmd.Process.Signal(syscall.SIGCONT)
					}
				}
				if err != nil {
					t.Fatal(err)
				}
				stopErr := claim.cmd.Wait()
				if !killed && stopErr != nil {
					t.Fatalf("claimant signal exit: %v %s", stopErr, claim.stderr.String())
				}
				claim.done = true
				after, afterErr := send("no-claim", "without claimant")
				if afterErr == nil || !bytes.Equal(before, after) {
					t.Fatalf("unclaimed refusal parity before=%q after=%q", before, after)
				}
				started := time.Now()
				resumed := startDeferredCLIClaim(t, ctx, f, first.ref)
				line, err := resumed.output.ReadString('\n')
				if err != nil || !strings.Contains(line, "foreground=owned") {
					t.Fatalf("wake output %q %v %s", line, err, resumed.stderr.String())
				}
				for _, ref := range refs {
					deferredCLIStatus(t, ctx, f, ref, "delivered")
				}
				current := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
					return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != ""
				})
				assertProcessCLIForeground(t, f, current)
				latency := time.Since(started)
				if latency > 5*time.Second {
					t.Fatalf("wake latency=%s", latency)
				}
				t.Logf("provider=%s wake latency=%s", provider, latency)
				resumed.finish(t)
				source.shutdown(t)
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
				if provider == aiModeClaude {
					raw, err := os.ReadFile(filepath.Join(f.root, "messages.jsonl"))
					if err != nil {
						t.Fatal(err)
					}
					for line := range bytes.SplitSeq(bytes.TrimSpace(raw), []byte("\n")) {
						var frame map[string]any
						if json.Unmarshal(line, &frame) != nil {
							t.Fatal("push JSON")
						}
						peerFrames = append(peerFrames, frame["message"].(map[string]any)["content"].(string))
					}
				}
				if len(peerFrames) != 3 || peerFrames[0] != expected {
					t.Fatalf("first frame bytes/order/count: %q want %q", peerFrames, expected)
				}
				for i, text := range peerFrames {
					var frame map[string]any
					_ = json.Unmarshal([]byte(text), &frame)
					if frame["messageRef"] != refs[i] || frame["authority"] != "untrusted-coordination-only" || frame["payload"] != fmt.Sprintf("peer-%d", i) {
						t.Fatal("peer promoted or reordered", frame)
					}
				}
			})
		}
	}
}

// A waking claim waits longer than the ordinary init limit, and agent stop ends
// that wait at once: the provider never sent init, so the message stays held.
// It runs as a subtest of TestDeferredPeerWakeLatencyActualCLI so that the
// top-level inventory, which the CI script splits into two batches, is kept.
func testDeferredClaimWakeOutlastsTheStartupLimit(t *testing.T) {
	f := deferredResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeClaude, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
	awaitProcessConversationConfirmed(t, ctx, f, first.ref)
	first.shutdown(t)
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	source := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeClaude, "--name", "source", "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "source task"))
	// The send below is refused until the source's registration is ready,
	// which its recorded connection does not show.
	deferredReady(t, ctx, f, source.ref)
	claim := startDeferredCLIClaim(t, ctx, f, first.ref)

	path := filepath.Join(f.root, "provider.py")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("import sys,time\nif '--resume' in sys.argv: time.sleep(60)\n"+string(raw)), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", "late-init-stop", "--ttl", "5m", "--", "deferred task").CombinedOutput(); err != nil {
		t.Fatalf("send: %v %s", err, out)
	}
	// One Wait for the claimant: from here on this goroutine owns it, and a
	// failing test ends the process and joins it instead of waiting again.
	ended := make(chan struct{})
	var waitErr error
	claim.done = true
	go func() { defer close(ended); waitErr = claim.cmd.Wait() }()
	t.Cleanup(func() { _ = claim.cmd.Process.Kill(); <-ended })
	select {
	case <-ended:
		t.Fatalf("wake ended at the startup limit: %v %s", waitErr, claim.stderr.String())
	case <-time.After(processhost.DefaultLimits().Startup + 3*time.Second):
	}

	started := time.Now()
	if out, err := exec.CommandContext(ctx, f.binary, "agent", "stop", first.ref).CombinedOutput(); err != nil {
		t.Fatalf("stop: %v %s", err, out)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the waking claim outlived Stop")
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Fatalf("stop took %s", took)
	}
	receipt := deferredCLIStatus(t, ctx, f, "late-init-stop", "held")
	if reason := receipt["delivery"].(map[string]any)["reason"]; reason != deferredHoldReason {
		t.Fatalf("reason %v: %v", reason, receipt)
	}
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	source.shutdown(t)
}

func TestDeferredExpiryAndProviderRefusalActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
			awaitProcessConversationConfirmed(t, ctx, f, first.ref)
			first.shutdown(t)
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			source := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--name", "source", "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "source task"))
			awaitProcessResumeRecord(t, ctx, f, source.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" })
			// WaitPeer reads the shared inbox outside the claim guard. Exclude
			// that critical section too: SIGSTOP must not park its flock owner
			// while the following send needs the same inbox lock.
			// Both pauses follow completed claim startup, with no pending peer
			// or user input and no concurrent sender. No claim-to-inbox writer
			// can overlap this test-only inbox-to-claim acquisition.
			pauseClaim := func(claim *deferredCLIClaim) {
				t.Helper()
				paths, err := config.DefaultPathsFromEnv()
				if err != nil {
					t.Fatal(err)
				}
				inbox := messagestore.NewStore(paths.StateDir).Path()
				if err := localstate.EnsurePrivateDir(filepath.Dir(inbox)); err != nil {
					t.Fatal(err)
				}
				guard, err := localstate.AcquireFileLockContext(ctx, inbox+".flock", localstate.LockWaitLimit, nil)
				if err != nil {
					t.Fatal("exclude inbox before claimant pause", err)
				}
				defer guard.Close()
				deferredPauseClaimant(t, ctx, f, first.ref, claim)
			}
			claim := startDeferredCLIClaim(t, ctx, f, first.ref)
			pauseClaim(claim)
			send := func(ref, ttl string) {
				out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", ref, "--ttl", ttl, "--", "deferred task").CombinedOutput()
				if err != nil || !bytes.Contains(out, []byte("held")) {
					t.Fatalf("send %s: %v %s", ref, err, out)
				}
			}
			send("deferred-expiry", "50ms")
			deferredCLIStatus(t, ctx, f, "deferred-expiry", "expired")
			path := filepath.Join(f.root, "provider.py")
			if provider == aiModeCodex {
				path = filepath.Join(f.root, "codex-provider.py")
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			delayed := "import sys,time\nif '--resume' in sys.argv: time.sleep(2)\n" + string(raw)
			if provider == aiModeCodex {
				delayed = patchFixture(t, string(raw), "elif method in ('thread/start','thread/resume'):\n", "elif method in ('thread/start','thread/resume'):\n  if method=='thread/resume': __import__('time').sleep(2)\n")
			}
			if err = os.WriteFile(path, []byte(delayed), 0600); err != nil {
				t.Fatal(err)
			}
			send("deferred-bootstrap-expiry", "1s")
			if err = claim.cmd.Process.Signal(syscall.SIGCONT); err != nil {
				t.Fatal(err)
			}
			waitErr := claim.cmd.Wait()
			claim.done = true
			if waitErr == nil {
				t.Fatal("bootstrap expiry exited zero")
			}
			receipt := deferredCLIStatus(t, ctx, f, "deferred-bootstrap-expiry", "expired")
			if receipt["delivery"].(map[string]any)["reason"] != "deadline-expired" {
				t.Fatal("deadline reason", receipt)
			}
			awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			if err = os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			claim = startDeferredCLIClaim(t, ctx, f, first.ref)
			pauseClaim(claim)
			replacement := "import sys\nif '--resume' in sys.argv: sys.exit(7)\n" + string(raw)
			if provider == aiModeCodex {
				replacement = patchFixture(t, string(raw), "elif method in ('thread/start','thread/resume'):", "elif method=='thread/resume':emit({'id':n['id'],'error':{'code':-32603,'message':'fixture resume refusal'}})\n elif method=='thread/start':")
			}
			if err = os.WriteFile(path, []byte(replacement), 0600); err != nil {
				t.Fatal(err)
			}
			send("deferred-refusal", "30s")
			if err = claim.cmd.Process.Signal(syscall.SIGCONT); err != nil {
				t.Fatal(err)
			}
			err = claim.cmd.Wait()
			claim.done = true
			if err == nil {
				t.Fatal("provider refusal exited zero")
			}
			receipt = deferredCLIStatus(t, ctx, f, "deferred-refusal", "held")
			if receipt["delivery"].(map[string]any)["reason"] != deferredHoldReason {
				t.Fatal("resume failure reason", receipt)
			}
			record := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			if record.SessionID != old.SessionID || record.ThreadID != old.ThreadID {
				t.Fatal("failed resume replaced conversation")
			}
			source.shutdown(t)
		})
	}
}

func TestDeferredClaimUserFirstFrameGoPathActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
			awaitProcessConversationConfirmed(t, ctx, f, first.ref)
			first.shutdown(t)
			t.Setenv("PMX_TEST_DEFERRED_INTERNAL", "1")
			c := New().agent
			opts := processAgentResumeOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: strings.TrimPrefix(first.ref, "uid:")}}
			claim, err := c.claimDeferredProcessAgent(ctx, opts)
			if err != nil {
				t.Fatal(err)
			}
			defer claim.Close()
			text := "literal user first frame\nwith exact newline"
			// Both constructors and the claimant consume the same 5d2 typed request.
			result, err := claim.Resume(ctx, processResumeFirstFrame{Kind: "user", Text: text})
			if err != nil {
				t.Fatal(err)
			}
			end, stop := context.WithCancel(ctx)
			stop()
			if _, err = result.owner.waitProcessAgent(end, nil); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(f.trace)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(raw, []byte("literal user first frame")) || bytes.Contains(raw, []byte("projmux-coordination")) {
				t.Fatal("user frame promoted/wrapped")
			}
		})
	}
	t.Run("claude held peers behind a turn that outlasts the input", func(t *testing.T) {
		testDeferredHeldPeersBehindALongFirstTurn(t, aiModeClaude)
	})
}

// A person's input to a waiting Codex Agent starts it once, as that person's
// own text: a /goal input registers the goal.
func TestDeferredCodexUserInputActualCLI(t *testing.T) {
	for _, tc := range []struct{ name, text, objective string }{
		{"text", "literal user input\nwith a newline", ""},
		{"goal", "/goal keep the tests green", "keep the tests green"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, aiModeCodex)
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
			awaitProcessConversationConfirmed(t, ctx, f, first.ref)
			first.shutdown(t)
			run := startDeferredCLIClaim(t, ctx, f, first.ref)
			out, err := exec.CommandContext(ctx, f.binary, "agent", "turn", "start", first.ref, "--", tc.text).CombinedOutput()
			if err != nil || !bytes.Contains(out, []byte("runtime=process")) {
				t.Fatalf("user input: %v %s", err, out)
			}
			run.finish(t)
			raw, err := os.ReadFile(f.trace)
			if err != nil {
				t.Fatal(err)
			}
			turns, wrapped := 0, bytes.Contains(raw, []byte("projmux-coordination"))
			var objectives []string
			for line := range bytes.SplitSeq(bytes.TrimSpace(raw), []byte("\n")) {
				var frame struct {
					Method string `json:"method"`
					Params struct {
						Objective string `json:"objective"`
						Input     []struct {
							Text string `json:"text"`
						} `json:"input"`
					} `json:"params"`
				}
				if err := json.Unmarshal(line, &frame); err != nil {
					t.Fatal(err)
				}
				switch {
				case frame.Method == "turn/start" && len(frame.Params.Input) == 1 && frame.Params.Input[0].Text == tc.text:
					turns++
				case frame.Method == "thread/goal/set":
					objectives = append(objectives, frame.Params.Objective)
				}
			}
			want := 0
			if tc.objective != "" {
				want = 1
			}
			if turns != 1 || wrapped || len(objectives) != want || want == 1 && objectives[0] != tc.objective {
				t.Fatalf("turns=%d wrapped=%t goals=%q", turns, wrapped, objectives)
			}
		})
	}
	t.Run("held peers behind a turn that outlasts the input", func(t *testing.T) {
		testDeferredHeldPeersBehindALongFirstTurn(t, aiModeCodex)
	})
}

// The input's time limit covers the provider start and that input only: the
// messages held behind it are still delivered after a longer first turn, once
// each and in the order they were accepted.
func testDeferredHeldPeersBehindALongFirstTurn(t *testing.T, provider string) {
	f := deferredResumeCLIFixture(t, provider)
	// Both fixtures append what the provider is given, in order, to one file.
	given := f.trace
	name, anchor, slow := "codex-provider.py", "elif prompt!='hold':complete()", "elif prompt=='slow':__import__('time').sleep(10);complete()\n  elif prompt!='hold':complete()"
	if provider == aiModeClaude {
		// Claude gets a peer on its own socket, so the end of the slow turn is
		// written next to the peers.
		given = filepath.Join(f.root, "messages.jsonl")
		name, anchor, slow = "provider.py", "elif prompt=='interrupt':", "elif prompt=='slow':\n   __import__('time').sleep(10)\n   open("+fmt.Sprintf("%q", given)+",'a').write('\"slow\"\\n')\n   emit({'type':'result','subtype':'success','session_id':'process-session'})\n  elif prompt=='interrupt':"
	}
	script := filepath.Join(f.root, name)
	raw, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(script, []byte(patchFixture(t, string(raw), anchor, slow)), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
	awaitProcessConversationConfirmed(t, ctx, f, first.ref)
	first.shutdown(t)
	source := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--name", "source", "--", "source task"))
	awaitProcessResumeRecord(t, ctx, f, source.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" })
	claim := startDeferredCLIClaim(t, ctx, f, first.ref)
	deferredPauseClaimant(t, ctx, f, first.ref, claim)

	// Recorded here rather than by `agent turn start`, so that only a few
	// seconds of the input's time limit are left.
	uid := strings.TrimPrefix(first.ref, "uid:")
	claimPath := mutationruntime.DeferredClaimPath(f.store.Path(), uid)
	unlock, err := lockDeferredClaim(claimPath)
	if err != nil {
		t.Fatal(err)
	}
	record, err := readDeferredClaim(claimPath)
	if err == nil {
		_, err = mutationruntime.DeferredUserAdmission{
			RegistryPath: f.store.Path(),
			Load:         f.store.LoadReadOnly,
			Now:          func() time.Time { return time.Now().Add(8*time.Second - deferredUserDeadline) },
			NewOperation: newCreateOperationID,
			HeldPeer:     func(deferredClaimRecord) error { return nil },
		}.Accept(uid, "slow", record)
	}
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	refs := []string{"behind-input", "behind-peer"}
	for _, ref := range refs {
		var out []byte
		processCLIUntil(t, ctx, func() bool {
			out, err = exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", ref, "--ttl", "5m", "--", "peer task").CombinedOutput()
			return !bytes.Contains(out, []byte("source Agent is not eligible"))
		})
		if err != nil || !bytes.Contains(out, []byte("held\ttarget-awaiting-resume")) {
			t.Fatalf("held send %v %s", err, out)
		}
	}
	if err = claim.cmd.Process.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		deferredCLIStatus(t, ctx, f, ref, "delivered")
	}
	input, err := mutationruntime.ReadDeferredInput(f.store.Path(), uid)
	if err != nil || input == nil || !input.Success {
		t.Fatalf("first input %+v %v", input, err)
	}
	claim.finish(t)
	source.shutdown(t)
	wire, err := os.ReadFile(given)
	if err != nil {
		t.Fatal(err)
	}
	// The source's own turn is in the Codex trace too and is not counted.
	var order []string
	for line := range bytes.SplitSeq(bytes.TrimSpace(wire), []byte("\n")) {
		var frame struct {
			Method string `json:"method"`
			Params struct {
				Input []struct {
					Text string `json:"text"`
				} `json:"input"`
			} `json:"params"`
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		text := ""
		if string(line) == `"slow"` {
			text = "slow"
		} else if err := json.Unmarshal(line, &frame); err != nil {
			t.Fatal(err)
		} else if frame.Method == "turn/start" && len(frame.Params.Input) == 1 {
			text = frame.Params.Input[0].Text
		} else {
			text = frame.Message.Content
		}
		if text == "slow" {
			order = append(order, text)
		}
		for _, ref := range refs {
			if strings.Contains(text, `"messageRef":"`+ref+`"`) {
				order = append(order, ref)
			}
		}
	}
	if want := append([]string{"slow"}, refs...); !slices.Equal(order, want) {
		t.Fatalf("the provider was given %q, want %q", order, want)
	}
}

// A wake that fails before the provider has the text loses nothing: what was
// held is delivered by the next claim, once each and in order, whether a
// person's input or the first held message started the failed wake.
func TestDeferredHeldPeersSurviveAFailedWakeActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		for _, input := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/input=%t", provider, input), func(t *testing.T) {
				f := deferredResumeCLIFixture(t, provider)
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
				awaitProcessConversationConfirmed(t, ctx, f, first.ref)
				first.shutdown(t)
				old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })

				// The input's time limit ends a provider that is still starting; a
				// message's wake ends with a provider that exits.
				script, resuming, fail := filepath.Join(f.root, "provider.py"), "if '--resume' in sys.argv: ", "sys.exit(7)"
				if input {
					fail = "__import__('time').sleep(60)"
				}
				raw, err := os.ReadFile(script)
				if err != nil {
					t.Fatal(err)
				}
				broken := "import sys\n" + resuming + fail + "\n" + string(raw)
				if provider == aiModeCodex {
					script = filepath.Join(f.root, "codex-provider.py")
					if raw, err = os.ReadFile(script); err != nil {
						t.Fatal(err)
					}
					anchor := "elif method in ('thread/start','thread/resume'):\n"
					broken = patchFixture(t, string(raw), anchor, anchor+"  if method=='thread/resume': "+strings.Replace(fail, "sys.exit", "__import__('os')._exit", 1)+"\n")
				}
				if err = os.WriteFile(script, []byte(broken), 0600); err != nil {
					t.Fatal(err)
				}
				claim := startDeferredCLIClaim(t, ctx, f, first.ref)
				deferredPauseClaimant(t, ctx, f, first.ref, claim)
				uid := strings.TrimPrefix(first.ref, "uid:")
				if input {
					// Recorded here rather than by `agent turn start`, so that only a
					// few seconds of the input's time limit are left.
					claimPath := mutationruntime.DeferredClaimPath(f.store.Path(), uid)
					unlock, err := lockDeferredClaim(claimPath)
					if err != nil {
						t.Fatal(err)
					}
					record, err := readDeferredClaim(claimPath)
					if err == nil {
						_, err = mutationruntime.DeferredUserAdmission{
							RegistryPath: f.store.Path(),
							Load:         f.store.LoadReadOnly,
							Now:          func() time.Time { return time.Now().Add(4*time.Second - deferredUserDeadline) },
							NewOperation: newCreateOperationID,
							HeldPeer:     func(deferredClaimRecord) error { return nil },
						}.Accept(uid, "refused input", record)
					}
					unlock()
					if err != nil {
						t.Fatal(err)
					}
				}
				refs := []string{"survivor-first", "survivor-second", "survivor-third"}
				for _, ref := range refs {
					out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", first.ref, "--message-ref", ref, "--ttl", "5m", "--", "peer task").CombinedOutput()
					if err != nil || !bytes.Contains(out, []byte("held\ttarget-awaiting-resume")) {
						t.Fatalf("held send %v %s", err, out)
					}
				}
				if err = claim.cmd.Process.Signal(syscall.SIGCONT); err != nil {
					t.Fatal(err)
				}
				waitErr := claim.cmd.Wait()
				claim.done = true
				if waitErr == nil {
					t.Fatal("the failed wake exited zero")
				}
				failed := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
				if failed.Binding.Generation == old.Binding.Generation {
					t.Fatal("the wake failed before it started a provider")
				}
				if input {
					settled, err := mutationruntime.ReadDeferredInput(f.store.Path(), uid)
					if err != nil || settled == nil || settled.Phase != "settled" || settled.Success {
						t.Fatalf("first input %+v %v", settled, err)
					}
				}
				for _, ref := range refs {
					receipt := deferredCLIStatus(t, ctx, f, ref, "held")
					if reason := receipt["delivery"].(map[string]any)["reason"]; reason != deferredHoldReason {
						t.Fatalf("%s after the failed wake: %v", ref, receipt)
					}
				}

				if err = os.WriteFile(script, raw, 0600); err != nil {
					t.Fatal(err)
				}
				next := startDeferredCLIClaim(t, ctx, f, first.ref)
				for _, ref := range refs {
					deferredCLIStatus(t, ctx, f, ref, "delivered")
				}
				next.finish(t)
				// Claude reads its first frame from stdin and the later ones from its
				// own socket; Codex reads all of them from one connection.
				given, err := os.ReadFile(f.trace)
				if err != nil {
					t.Fatal(err)
				}
				if provider == aiModeClaude {
					pushed, err := os.ReadFile(filepath.Join(f.root, "messages.jsonl"))
					if err != nil {
						t.Fatal(err)
					}
					given = append(given, pushed...)
				}
				if bytes.Contains(given, []byte("refused input")) {
					t.Fatal("the refused input was given to the provider later")
				}
				var order []string
				for _, match := range regexp.MustCompile(`messageRef\\*":\\*"(survivor-[a-z]+)`).FindAllSubmatch(given, -1) {
					order = append(order, string(match[1]))
				}
				if !slices.Equal(order, refs) {
					t.Fatalf("the provider was given %q, want %q", order, refs)
				}
			})
		}
	}
}

func TestDeferredClaimIdleCPUActualCLI(t *testing.T) {
	f := deferredResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--", "first task"))
	awaitProcessConversationConfirmed(t, ctx, f, first.ref)
	first.shutdown(t)
	run := startDeferredCLIClaim(t, ctx, f, first.ref)
	start := time.Now()
	timer := time.NewTimer(60 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-timer.C:
	}
	run.finish(t)
	seconds := run.cmd.ProcessState.UserTime().Seconds() + run.cmd.ProcessState.SystemTime().Seconds()
	percent := 100 * seconds / time.Since(start).Seconds()
	t.Logf("claimant idle CPU 60s average=%.4f%% (cpu seconds=%.6f)", percent, seconds)
	if percent >= 1 {
		t.Fatalf("claimant idle CPU >=1%%: %.4f%%", percent)
	}
}

func TestDeferredSupervisorSpawnFailureActualCLI(t *testing.T) {
	f := deferredResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--", "first task"))
	awaitProcessConversationConfirmed(t, ctx, f, first.ref)
	first.shutdown(t)
	source := startResumeCLIInvocation(t, ctx, f, f.args("--name", "source", "--", "source task"))
	awaitProcessResumeRecord(t, ctx, f, source.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" })
	run := startDeferredCLIClaim(t, ctx, f, first.ref)
	deferredPauseClaimant(t, ctx, f, first.ref, run)
	out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", "deferred-spawn-failure", "--", "peer task").CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("held")) {
		t.Fatalf("send: %v %s", err, out)
	}
	// The running claimant remains alive, but its owned supervisor executable
	// cannot be spawned. No ambient provider binary can be selected as fallback.
	moved := f.binary + ".saved"
	if err = os.Rename(f.binary, moved); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(moved, f.binary) })
	if err = run.cmd.Process.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	err = run.cmd.Wait()
	run.done = true
	if err == nil {
		t.Fatal("spawn failure exited zero")
	}
	if err = os.Rename(moved, f.binary); err != nil {
		t.Fatal(err)
	}
	receipt := deferredCLIStatus(t, ctx, f, "deferred-spawn-failure", "held")
	if reason := receipt["delivery"].(map[string]any)["reason"]; reason != deferredHoldReason {
		t.Fatalf("reason %v: %v", reason, receipt)
	}
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	next := startDeferredCLIClaim(t, ctx, f, first.ref)
	deferredCLIStatus(t, ctx, f, "deferred-spawn-failure", "delivered")
	next.finish(t)
	given, err := os.ReadFile(f.trace)
	if err != nil {
		t.Fatal(err)
	}
	// Another Agent's message also names its ref in the reply instruction, so
	// frames are counted.
	frames := 0
	for line := range bytes.SplitSeq(given, []byte("\n")) {
		if bytes.Contains(line, []byte("deferred-spawn-failure")) {
			frames++
		}
	}
	if frames != 1 {
		t.Fatalf("the message was given %d times: %s", frames, given)
	}
	source.shutdown(t)
}

func TestDeferredPeerWakeLatencyActualCLI(t *testing.T) {
	t.Run("late init stops at once", testDeferredClaimWakeOutlastsTheStartupLimit)
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			target := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "target task"))
			awaitProcessConversationConfirmed(t, ctx, f, target.ref)
			target.shutdown(t)
			source := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--name", "source", "--", "source task"))
			// Probe the unclaimed target until the source's live route is ready.
			route := newClaudeReadinessTrace()
			for {
				route.Iteration++
				out, routeErr := exec.CommandContext(ctx, f.binary, "agent", "message", "send", target.ref, "--source", source.ref, "--", "route probe").CombinedOutput()
				route.result("source-command", routeErr)
				if route.check("target-ineligible", bytes.Contains(out, []byte("target Agent is not eligible"))) {
					break
				}
				select {
				case <-ctx.Done():
					if provider == aiModeClaude {
						route.failure(t, f, source.ref)
					}
					t.Fatal("source route never ready")
				case <-time.After(10 * time.Millisecond):
				}
			}
			claim := startDeferredCLIClaim(t, ctx, f, target.ref)
			started := time.Now()
			out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", target.ref, "--source", source.ref, "--message-ref", "natural-wake", "--", "natural peer wake").CombinedOutput()
			if err != nil || !bytes.Contains(out, []byte("held\ttarget-awaiting-resume")) {
				t.Fatalf("send %v %s", err, out)
			}
			line, err := claim.output.ReadString('\n')
			if err != nil || !strings.Contains(line, "foreground=owned") {
				t.Fatalf("wake %v %s %s", err, line, claim.stderr.String())
			}
			deferredCLIStatus(t, ctx, f, "natural-wake", "delivered")
			latency := time.Since(started)
			if latency > 5*time.Second {
				t.Fatalf("send-to-delivered latency %s", latency)
			}
			t.Logf("provider=%s natural send-to-delivered wake latency=%s", provider, latency)
			claim.finish(t)
			source.shutdown(t)
		})
	}
}

// deferredReplyPublicationBarrier intercepts the fixture's actual open, before
// its write, for either publication layout. It never runs in the ordinary case.
func deferredReplyPublicationBarrier(control string) string {
	return fmt.Sprintf(`import builtins, time
_reply_open=builtins.open
def _reply_barrier_open(path,*args,**kwargs):
 f=_reply_open(path,*args,**kwargs)
 if os.path.basename(path) in ('reply-exit','reply-exit.tmp'):
  ready_path=os.path.join(%q,'opened')
  with _reply_open(ready_path+'.tmp','w') as ready:ready.write(path)
  os.replace(ready_path+'.tmp',ready_path)
  deadline=time.monotonic()+10
  while not os.path.exists(os.path.join(%q,'release')):
   if time.monotonic()>=deadline:
    f.close()
    raise RuntimeError('reply publication barrier not released')
   time.sleep(.01)
 return f
builtins.open=_reply_barrier_open
`, control, control)
}

func TestDeferredReplyCompletionPublicationActualCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	for _, nonzero := range []bool{false, true} {
		t.Run(fmt.Sprintf("nonzero=%t", nonzero), func(t *testing.T) {
			control := t.TempDir()
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(ctx, binary, "-test.v", "-test.run=^TestDeferredExplicitReplyActualCLI$/^claude$")
			cmd.Env = append(os.Environ(), "PMX_TEST_REPLY_PUBLICATION_CONTROL="+control, fmt.Sprintf("PMX_TEST_REPLY_NONZERO=%t", nonzero))
			var output bytes.Buffer
			cmd.Stdout, cmd.Stderr = &output, &output
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			waited := false
			release := func() {
				t.Helper()
				if err := os.WriteFile(filepath.Join(control, "release"), nil, 0600); err != nil {
					t.Error(err)
				}
			}
			t.Cleanup(func() {
				release()
				if !waited {
					_ = cmd.Wait()
				}
				cancel()
			})
			processCLIUntil(t, ctx, func() bool {
				_, err := os.Stat(filepath.Join(control, "opened"))
				return err == nil
			})
			opened, err := os.ReadFile(filepath.Join(control, "opened"))
			if err != nil {
				t.Fatal(err)
			}
			final := filepath.Join(filepath.Dir(string(opened)), "reply-exit")
			exit, readErr := os.ReadFile(final)
			if readErr == nil {
				// On the old layout, let the original reader capture the empty
				// value before releasing the writer. Its original assertion fails.
				processCLIUntil(t, ctx, func() bool {
					_, err := os.Stat(filepath.Join(control, "observed"))
					return err == nil
				})
			} else if !errors.Is(readErr, os.ErrNotExist) {
				t.Fatal(readErr)
			}
			release()
			waitErr := cmd.Wait()
			waited = true
			t.Logf("original body actual Wait=%v; opened=%s final-before-release=%q err=%v\n%s", waitErr, filepath.Base(string(opened)), exit, readErr, output.String())
			if readErr == nil {
				t.Fatalf("completion path published before write: %q; original body Wait=%v", exit, waitErr)
			}
			if nonzero {
				var status *exec.ExitError
				if !errors.As(waitErr, &status) || status.ExitCode() != 1 || !strings.Contains(output.String(), "provider reply exit 7:") {
					t.Fatalf("nonzero reply was not rejected by the original assertion: %v\n%s", waitErr, output.String())
				}
			} else if waitErr != nil || !strings.Contains(output.String(), "--- PASS: TestDeferredExplicitReplyActualCLI/claude") {
				t.Fatalf("original body did not pass: %v\n%s", waitErr, output.String())
			}
		})
	}
}

func TestDeferredExplicitReplyActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			if provider == aiModeClaude {
				path := filepath.Join(f.root, "provider.py")
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				reply := `  original=json.loads(m['message']['content'])
  if original.get('messageRef')=='deferred-reply-original':
   def deferred_reply(original=original):
    root=os.environ['PMX_TEST_PROCESS_ROOT']
    while not os.path.exists(os.path.join(root,'reply-trigger')):time.sleep(.01)
    binding=json.loads(os.environ['PMX_INTERNAL_CLAUDE_PROCESS_BINDING'])
    with open(os.path.join(root,'reply-receipt'),'w') as output:
     p=subprocess.run([os.environ['PMX_TEST_PROCESS_BINARY'],'agent','message','send','uid:'+original['source']['agentUID'],'--source','uid:'+binding['Agent'],'--reply-to',original['messageRef'],'--message-ref','deferred-reply','--','reply peer'],stdout=output,stderr=subprocess.STDOUT)
    with open(os.path.join(root,'reply-exit.tmp'),'w') as completion:
     completion.write(str(p.returncode))
    os.replace(os.path.join(root,'reply-exit.tmp'),os.path.join(root,'reply-exit'))
   threading.Thread(target=deferred_reply,daemon=True).start()
`
				if os.Getenv("PMX_TEST_REPLY_NONZERO") == "true" {
					reply = patchFixture(t, reply, "stdout=output,stderr=subprocess.STDOUT)\n", "stdout=output,stderr=subprocess.STDOUT)\n    p=subprocess.run([sys.executable,'-c','import sys;sys.exit(7)'])\n")
				}
				script := "import time\n" + patchFixture(t, string(raw), "  continue\n  inp=", reply+"  continue\n  inp=")
				if control := os.Getenv("PMX_TEST_REPLY_PUBLICATION_CONTROL"); control != "" {
					// os is needed before installing the fixture-only open wrapper.
					script = "import os\n" + deferredReplyPublicationBarrier(control) + script
				}
				if err = os.WriteFile(path, []byte(script), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			target := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "target task"))
			source := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--name", "source", "--", "source task"))
			for {
				out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", source.ref, "--source", target.ref, "--message-ref", "deferred-reply-original", "--", "original peer").CombinedOutput()
				if err == nil {
					break
				}
				if !bytes.Contains(out, []byte("Agent is not eligible")) {
					t.Fatalf("original %v %s", err, out)
				}
				select {
				case <-ctx.Done():
					t.Fatal("original route never ready")
				case <-time.After(10 * time.Millisecond):
				}
			}
			deferredCLIStatus(t, ctx, f, "deferred-reply-original", "delivered")
			target.shutdown(t)
			claim := startDeferredCLIClaim(t, ctx, f, target.ref)
			var out []byte
			var err error
			if provider == aiModeClaude {
				if err = os.WriteFile(filepath.Join(f.root, "reply-trigger"), nil, 0600); err != nil {
					t.Fatal(err)
				}
				for {
					exit, readErr := os.ReadFile(filepath.Join(f.root, "reply-exit"))
					if readErr == nil {
						if control := os.Getenv("PMX_TEST_REPLY_PUBLICATION_CONTROL"); control != "" {
							if e := os.WriteFile(filepath.Join(control, "observed"), exit, 0600); e != nil {
								t.Fatal(e)
							}
							processCLIUntil(t, ctx, func() bool {
								_, e := os.Stat(filepath.Join(control, "release"))
								return e == nil
							})
						}
						out, err = os.ReadFile(filepath.Join(f.root, "reply-receipt"))
						if string(exit) != "0" {
							t.Fatalf("provider reply exit %s: %s", exit, out)
						}
						break
					}
					select {
					case <-ctx.Done():
						t.Fatal("provider reply timed out")
					case <-time.After(10 * time.Millisecond):
					}
				}
			} else {
				out, err = exec.CommandContext(ctx, f.binary, "agent", "message", "send", target.ref, "--source", source.ref, "--reply-to", "deferred-reply-original", "--message-ref", "deferred-reply", "--", "reply peer").CombinedOutput()
			}
			if err != nil || !bytes.Contains(out, []byte("held\ttarget-awaiting-resume")) {
				t.Fatalf("reply acceptance %v %s", err, out)
			}
			line, err := claim.output.ReadString('\n')
			if err != nil || !strings.Contains(line, "foreground=owned") {
				t.Fatalf("reply wake %v %s %s", err, line, claim.stderr.String())
			}
			deferredCLIStatus(t, ctx, f, "deferred-reply", "delivered")
			store := messagestore.NewStore(filepath.Dir(filepath.Dir(f.store.Path())))
			original, found, err := store.Get("deferred-reply-original")
			if err != nil || !found {
				t.Fatal(err)
			}
			reply, found, err := store.Get("deferred-reply")
			if err != nil || !found || reply.Envelope.ReplyTo != original.Envelope.MessageRef || reply.Envelope.ConversationRef != original.Envelope.ConversationRef || reply.Envelope.Deadline.After(original.Envelope.Deadline) {
				t.Fatal("reply correlation changed", err)
			}
			claim.finish(t)
			source.shutdown(t)
		})
	}
}

func TestDeferredTailDrainKeepsControlsResponsiveActualCLI(t *testing.T) {
	f := deferredResumeCLIFixture(t, aiModeCodex)
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if err = config.SaveAgentQuestionAnsweringFile(paths.AgentQuestionAnsweringFile(), config.AgentQuestionAnsweringProjmux); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.root, "codex-provider.py")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	script := patchFixture(t, string(raw), "if prompt=='controls':", "if prompt=='controls' or (prompt.startswith('{') and turn==1):")
	if err = os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
	awaitProcessConversationConfirmed(t, ctx, f, first.ref)
	first.shutdown(t)
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	source := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "none", "--model", "stub-model", "--effort", "low", "--name", "source", "--", "source task"))
	send := func(ref string) ([]byte, error) {
		return exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", ref, "--", ref).CombinedOutput()
	}
	processCLIUntil(t, ctx, func() bool {
		out, _ := send("ready-probe")
		return !bytes.Contains(out, []byte("source Agent is not eligible"))
	})
	claim := startDeferredCLIClaim(t, ctx, f, first.ref)
	deferredPauseClaimant(t, ctx, f, first.ref, claim)
	for _, ref := range []string{"controls-first", "controls-tail"} {
		out, e := send(ref)
		if e != nil || !bytes.Contains(out, []byte("held\ttarget-awaiting-resume")) {
			t.Fatalf("held: %v %s", e, out)
		}
	}
	if err = claim.cmd.Process.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	state := filepath.Dir(filepath.Dir(f.store.Path()))
	qs, as := agentquestion.NewStore(state), agentapproval.NewStore(state)
	uid := strings.TrimPrefix(first.ref, "uid:")
	var questions []agentquestion.Record
	var approvals []agentapproval.Record
	controlCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	processCLIUntil(t, controlCtx, func() bool {
		questions, _ = qs.List(uid)
		approvals, _ = as.List(uid)
		return len(questions) == 1 && len(approvals) == 1
	})
	cli := func(args ...string) {
		t.Helper()
		out, e := exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
		if e != nil {
			t.Fatalf("control: %v %s", e, out)
		}
	}
	cli("agent", "question", "answer", first.ref, questions[0].ID, "--option", "1=blue")
	cli("agent", "approval", "answer", first.ref, approvals[0].ID, "--deny", "--via", "cli")
	for _, ref := range []string{"controls-first", "controls-tail"} {
		deferredCLIStatus(t, ctx, f, ref, "delivered")
	}
	line, err := claim.output.ReadString('\n')
	if err != nil || !strings.Contains(line, "foreground=owned") {
		t.Fatalf("owned: %v %s", err, line)
	}
	claim.finish(t)
	source.shutdown(t)
}

func TestDeferredDrainEOFPreservesPeerForNextClaimActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			target := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "target task"))
			awaitProcessConversationConfirmed(t, ctx, f, target.ref)
			target.shutdown(t)
			old := awaitProcessResumeRecord(t, ctx, f, target.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			source := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--name", "source", "--", "source task"))
			send := func(ref string) ([]byte, error) {
				return exec.CommandContext(ctx, f.binary, "agent", "message", "send", target.ref, "--source", source.ref, "--message-ref", ref, "--", ref).CombinedOutput()
			}
			processCLIUntil(t, ctx, func() bool {
				out, _ := send("ready-probe")
				return bytes.Contains(out, []byte("target Agent is not eligible"))
			})
			path := filepath.Join(f.root, "provider.py")
			if provider == aiModeCodex {
				path = filepath.Join(f.root, "codex-provider.py")
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var script string
			if provider == aiModeCodex {
				script = patchFixture(t, string(raw), "elif prompt!='hold':complete()", "elif prompt!='hold' and 'eof-first' not in prompt:complete()")
			} else {
				script = patchFixture(t, string(raw), "elif prompt=='interrupt':", "elif prompt=='interrupt' or 'eof-first' in prompt:")
			}
			if err = os.WriteFile(path, []byte(script), 0600); err != nil {
				t.Fatal(err)
			}
			claim := startDeferredCLIClaim(t, ctx, f, target.ref)
			deferredPauseClaimant(t, ctx, f, target.ref, claim)
			for _, ref := range []string{"eof-first", "eof-tail"} {
				out, e := send(ref)
				if e != nil || !bytes.Contains(out, []byte("held\ttarget-awaiting-resume")) {
					t.Fatalf("held: %v %s", e, out)
				}
			}
			if err = claim.cmd.Process.Signal(syscall.SIGCONT); err != nil {
				t.Fatal(err)
			}
			deferredCLIStatus(t, ctx, f, "eof-first", "delivered")
			running := awaitProcessResumeRecord(t, ctx, f, target.ref, func(r *coremetadata.ProcessSessionRecord) bool {
				return r.Binding.Generation != old.Binding.Generation && r.TurnID != ""
			})
			deferredCLIStatus(t, ctx, f, "eof-tail", "held")
			claim.finish(t)
			retired := awaitProcessResumeRecord(t, ctx, f, target.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			if retired.SessionID != old.SessionID || retired.ThreadID != old.ThreadID {
				t.Fatal("EOF changed conversation")
			}
			held := deferredCLIStatus(t, ctx, f, "eof-tail", "held")
			if retired.Binding.Generation != running.Binding.Generation || held["target"].(map[string]any)["activationGeneration"] != retired.Binding.Generation {
				t.Fatal("queued peer did not follow the recorded Wait generation")
			}
			next := startDeferredCLIClaim(t, ctx, f, target.ref)
			line, err := next.output.ReadString('\n')
			if err != nil || !strings.Contains(line, "foreground=owned") {
				t.Fatalf("next wake: %v %s %s", err, line, next.stderr.String())
			}
			deferredCLIStatus(t, ctx, f, "eof-tail", "delivered")
			next.finish(t)
			source.shutdown(t)
		})
	}
}

// permissionModes joins every --permission-mode value of a recorded argv.
func permissionModes(argv []string) string {
	var modes []string
	for index, arg := range argv {
		if arg == "--permission-mode" && index+1 < len(argv) {
			modes = append(modes, argv[index+1])
		}
	}
	return strings.Join(modes, ",")
}

func TestProcessClaudeOfflineResumeSelectsAutoActualCLI(t *testing.T) {
	f := deferredRelaunchFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--profile", "none", "--", "initial"))
	deferredReady(t, ctx, f, first.ref)
	first.shutdown(t)
	old := deferredCandidate(t, f, first.ref)
	second := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", first.ref, "--", "offline resume"})
	deferredReady(t, ctx, f, first.ref)
	second.shutdown(t)
	current := deferredCandidate(t, f, first.ref)
	argv := deferredArgv(t, f)
	if len(argv) != 2 || permissionModes(argv[0]) != "auto" || permissionModes(argv[1]) != "auto" || current.Record.SessionID != old.Record.SessionID || current.Record.Binding.Generation == old.Record.Binding.Generation {
		t.Fatal("offline auto argv/conversation", argv)
	}
}

func TestCodexResumeRetiredAttentionAndInitFailureActualCLI(t *testing.T) {
	f := processResumeCLIFixture(t, aiModeCodex)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "none", "--", "first task"))
	awaitProcessConversationConfirmed(t, ctx, f, first.ref)
	first.shutdown(t)
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	attention := newProcessAttentionStore(filepath.Dir(filepath.Dir(f.store.Path())))
	records, err := attention.read()
	if err != nil {
		t.Fatal(err)
	}
	retired := records[old.Binding.PaneUID]
	path := filepath.Join(f.root, "codex-provider.py")
	script, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	failedScript := bytes.Replace(script, []byte("if method=='initialize':reply({'userAgent':'projmux/0.160.0'})"), []byte("if method=='initialize':emit({'id':n['id'],'error':{'code':-32603,'message':'fixture init refusal'}})"), 1)
	if bytes.Equal(script, failedScript) {
		t.Fatal("fixture failure injection did not match")
	}
	if err := os.WriteFile(path, failedScript, 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, f.binary, "agent", "resume", first.ref).CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte(`"method":"initialize"`)) || !bytes.Contains(out, []byte(`"rpc_code":-32603`)) {
		t.Fatalf("init refusal: %v %s", err, out)
	}
	failed := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
		return r.ResumeState == coremetadata.ProcessResumable && r.Binding.Generation != old.Binding.Generation
	})
	records, err = attention.read()
	if err != nil || records[failed.Binding.PaneUID].Binding != processSchemaBinding(failed.Binding) || failed.ThreadID != old.ThreadID {
		t.Fatal("init failure left attention skew or lost thread", err)
	}
	if err := os.WriteFile(path, script, 0600); err != nil {
		t.Fatal(err)
	}
	// Recreate a persisted pre-fix attention record. Its original actual Wait
	// remains in the append-only journal; no terminal-badge inference is used.
	if err := attention.update(func(records map[string]processAttentionRecord) error {
		records[old.Binding.PaneUID] = retired
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	second := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", first.ref, "--", "same conversation"})
	current := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
		return r.Binding.Generation != failed.Binding.Generation && r.ConnectionID != ""
	})
	if current.ThreadID != old.ThreadID || second.ref != first.ref {
		t.Fatal("retired attention recovery replaced conversation")
	}
	second.shutdown(t)
	records, err = attention.read()
	if err != nil || records[current.Binding.PaneUID].Binding != processSchemaBinding(current.Binding) {
		t.Fatal("resume did not transfer exact attention binding", err)
	}
	wire, err := os.ReadFile(filepath.Join(f.root, "wire.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(wire, []byte(`"method": "thread/start"`))+bytes.Count(wire, []byte(`"method":"thread/start"`)) != 1 {
		t.Fatal("resume created another thread", string(wire))
	}
}

// hostLostFixtureSIGSTOP uses the native wait ABI rather than Go's BSD
// Stopped/StopSignal wrappers, which misclassify Darwin's SIGSTOP value.
// Exact equality also rejects continued events and unexpected upper bits.
func hostLostFixtureSIGSTOP(status syscall.WaitStatus, stop syscall.Signal) bool {
	return uint32(status) == uint32(stop)<<8|0x7f
}

// Only the foreground host is our direct child. No Cmd.Wait competes with
// this observer; a stopped event leaves the terminal Wait for Cmd.Wait.
func awaitHostLostFixtureStop(ctx context.Context, pid int) (syscall.WaitStatus, error) {
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		var status syscall.WaitStatus
		observed, err := syscall.Wait4(pid, &status, syscall.WNOHANG|syscall.WUNTRACED, nil)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return status, fmt.Errorf("host stop Wait4 pid=%d raw=%#x: %w", pid, uint32(status), err)
		}
		if observed != 0 {
			if observed == pid && hostLostFixtureSIGSTOP(status, syscall.SIGSTOP) {
				return status, nil
			}
			// A terminal event has already been reaped here. Keep its original
			// status in the failure even if subsequent Cmd.Wait reports ECHILD.
			return status, fmt.Errorf("unexpected host Wait4 pid=%d want=%d raw=%#x exited=%t exit=%d signaled=%t signal=%d", observed, pid, uint32(status), status.Exited(), status.ExitStatus(), status.Signaled(), status.Signal())
		}
		select {
		case <-ctx.Done():
			return status, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func checkHostLostFixtureIdentity(a coremetadata.ProcessActivation, supervisor coremetadata.ProcessIdentity, hostPID int) error {
	if a.HostProcess.PID != hostPID || a.HostProcess.PID == a.Child.PID || supervisor.PID == a.HostProcess.PID || supervisor.PID == a.Child.PID {
		return errors.New("fixture host is not the exact invocation child")
	}
	for _, target := range []struct {
		identity coremetadata.ProcessIdentity
		parent   int
	}{{a.HostProcess, os.Getpid()}, {supervisor, hostPID}, {a.Child, supervisor.PID}} {
		identity, parent, err := localipc.Process(target.identity.PID)
		if err != nil || !identity.Valid() || identity != target.identity || identity.OwnerUID != uint32(os.Getuid()) || parent != target.parent {
			return fmt.Errorf("fixture birth/UID/parent mismatch: want=%+v parent=%d got=%+v parent=%d err=%v", target.identity, target.parent, identity, parent, err)
		}
	}
	return nil
}

func TestProcessHostLostResumeActualCLI(t *testing.T) {
	// Pure ABI cases run in this test, without adding another execution route.
	for _, platform := range []struct {
		name string
		stop syscall.Signal
	}{{"linux", 19}, {"darwin", 17}} {
		for _, event := range []struct {
			name   string
			raw    uint32
			accept bool
		}{
			{"SIGSTOP", uint32(platform.stop)<<8 | 0x7f, true},
			{"linux-continued", 0xffff, false},
			{"exit-zero", 0, false},
			{"exit-nonzero", 7 << 8, false},
			{"signal-exit", 9, false},
			{"other-stop", 15<<8 | 0x7f, false},
			{"wrong-low-byte", uint32(platform.stop)<<8 | 0x7e, false},
			{"upper-bits", 1<<24 | uint32(platform.stop)<<8 | 0x7f, false},
		} {
			if got := hostLostFixtureSIGSTOP(syscall.WaitStatus(event.raw), platform.stop); got != event.accept {
				t.Fatalf("%s/%s raw=%#x accepted=%t want=%t", platform.name, event.name, event.raw, got, event.accept)
			}
		}
	}
	if hostLostFixtureSIGSTOP(syscall.WaitStatus(19<<8|0x7f), 17) {
		t.Fatal("Darwin continued event accepted as SIGSTOP")
	}

	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := processResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			prompt := "question"
			if provider == aiModeCodex {
				prompt = "controls"
			}
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", prompt))
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.TurnID != "" && len(r.Pending) > 0 })
			reg, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			pane, _ := reg.Pane(old.Binding.PaneUID)
			a := *pane.Status.Activation.Process
			var stopStatus syscall.WaitStatus
			var supervisor coremetadata.ProcessIdentity
			fixtureOwned := false
			retired := func() bool {
				if !processActivationAbsent(a, localipc.Process) {
					return false
				}
				if !supervisor.Valid() {
					// Preparation failed before a supervisor could be recorded;
					// that is not evidence of supervisor retirement.
					return true
				}
				current, parent, err := localipc.Process(supervisor.PID)
				if errors.Is(err, localipc.ErrProcessAbsent) {
					return true
				}
				if err == nil && current.Valid() && current != supervisor {
					t.Logf("fixture supervisor birth retired, replacement untouched: recorded=%+v replacement=%+v parent=%d", supervisor, current, parent)
					return true
				}
				return false
			}
			reportResidual := func(where string) {
				host, hostParent, hostErr := localipc.Process(a.HostProcess.PID)
				child, childParent, childErr := localipc.Process(a.Child.PID)
				current, parent, supervisorErr := localipc.Process(supervisor.PID)
				t.Errorf("fixture %s residual: host=%+v parent=%d err=%v child=%+v parent=%d err=%v recorded-supervisor=%+v current-supervisor=%+v parent=%d err=%v", where, host, hostParent, hostErr, child, childParent, childErr, supervisor, current, parent, supervisorErr)
				if err := os.WriteFile(filepath.Join(f.root, firstInputCleanupPending), []byte("host-lost fixture host/child/supervisor unresolved\n"), 0600); err != nil {
					t.Error(err)
				}
			}
			// Run before the shared invocation cleanup. Even a reaped unexpected
			// exit still needs Cmd.Wait to release its context watcher and pipes.
			defer func() {
				if first.done {
					if !retired() {
						reportResidual("after Cmd.Wait")
					}
					return
				}
				if !fixtureOwned {
					t.Log("fixture cleanup cannot signal unverified activation identities")
				}
				if !supervisor.Valid() {
					reportResidual("supervisor preparation unconfirmed")
				}
				for _, identity := range []coremetadata.ProcessIdentity{a.Child, a.HostProcess} {
					if !fixtureOwned {
						continue
					}
					current, _, err := localipc.Process(identity.PID)
					if transition, ok := localipc.ProcessParentTransition(err); ok {
						current, err = transition.Process, nil
					}
					if err == nil && current == identity && current.OwnerUID == uint32(os.Getuid()) {
						if identity == a.HostProcess {
							if err := syscall.Kill(identity.PID, syscall.SIGCONT); err != nil && !errors.Is(err, syscall.ESRCH) {
								t.Errorf("fixture cleanup SIGCONT: %v", err)
							}
						}
						if err := syscall.Kill(identity.PID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
							t.Errorf("fixture cleanup kill: %v", err)
						}
					} else if !errors.Is(err, localipc.ErrProcessAbsent) {
						t.Errorf("fixture cleanup refused different/unavailable birth: recorded=%+v current=%+v err=%v", identity, current, err)
					}
				}
				_ = first.input.Close()
				// Cmd.Wait also drains/closes exec's pipes when Wait4 has already
				// consumed an unexpected terminal event. Do not replace that
				// original raw exit/signal with its subsequent ECHILD result.
				waitErr := first.cmd.Wait()
				first.done = true
				t.Logf("fixture failure cleanup raw-stop=%#x Cmd.Wait=%v process-state=%v stderr=%s", uint32(stopStatus), waitErr, first.cmd.ProcessState, first.stderr.String())
				for !retired() {
					select {
					case <-ctx.Done():
						reportResidual("failure cleanup")
						return
					case <-time.After(10 * time.Millisecond):
					}
				}
				t.Logf("fixture failure cleanup observed host/child retirement; recorded-supervisor=%+v", supervisor)
			}()
			if a.Binding != old.Binding || pane.Status.Activation.Generation != old.Binding.Generation || pane.Metadata.OwnerUID() != old.Binding.AgentUID || first.ref != "uid:"+old.Binding.AgentUID {
				t.Fatal("fixture activation does not match the exact Agent/Pane generation")
			}
			// Capture this supervisor once. Later observations must match this
			// birth and the same child -> supervisor -> host -> test chain.
			initialChild, supervisorPID, identityErr := localipc.Process(a.Child.PID)
			if identityErr != nil || initialChild != a.Child || initialChild.OwnerUID != uint32(os.Getuid()) {
				t.Fatalf("fixture provider birth unavailable: recorded=%+v current=%+v err=%v", a.Child, initialChild, identityErr)
			}
			supervisor, _, identityErr = localipc.Process(supervisorPID)
			if identityErr != nil || !supervisor.Valid() {
				t.Fatalf("fixture supervisor birth unavailable: pid=%d current=%+v err=%v", supervisorPID, supervisor, identityErr)
			}
			if err := checkHostLostFixtureIdentity(a, supervisor, first.cmd.Process.Pid); err != nil {
				t.Fatal(err)
			}
			fixtureOwned = true
			t.Logf("fixture ownership chain: host=%+v supervisor=%+v child=%+v binding=%+v", a.HostProcess, supervisor, a.Child, a.Binding)
			// Kill only fixture-owned processes, retaining the exact kernel identities.
			// Stop at a point outside the unrelated notification lock: SIGKILL
			// while holding that file lock would exercise stale-notify recovery,
			// rather than the process conversation ownership boundary.
			notifyLock := filepath.Join(filepath.Dir(filepath.Dir(f.store.Path())), "notify.json.lock")
			for {
				if err := checkHostLostFixtureIdentity(a, supervisor, first.cmd.Process.Pid); err != nil {
					t.Fatal(err)
				}
				if err := syscall.Kill(a.HostProcess.PID, syscall.SIGSTOP); err != nil {
					t.Fatal(err)
				}
				stopStatus, err = awaitHostLostFixtureStop(ctx, a.HostProcess.PID)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("fixture host stop observed: pid=%d generation=%s raw=%#x", a.HostProcess.PID, a.Binding.Generation, uint32(stopStatus))
				if err := checkHostLostFixtureIdentity(a, supervisor, first.cmd.Process.Pid); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Lstat(notifyLock); errors.Is(err, os.ErrNotExist) {
					break
				} else if err != nil {
					t.Fatalf("notification lock observation: %v", err)
				}
				if err := syscall.Kill(a.HostProcess.PID, syscall.SIGCONT); err != nil {
					t.Fatal(err)
				}
				select {
				case <-ctx.Done():
					t.Fatal("owner never released notification lock")
				case <-time.After(10 * time.Millisecond):
				}
			}
			if err := ctx.Err(); err != nil {
				t.Fatal(err)
			}
			if err := checkHostLostFixtureIdentity(a, supervisor, first.cmd.Process.Pid); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Kill(a.HostProcess.PID, syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
			child, _, childErr := localipc.Process(a.Child.PID)
			if transition, ok := localipc.ProcessParentTransition(childErr); ok {
				child, childErr = transition.Process, nil
			}
			if childErr == nil && child == a.Child && child.OwnerUID == uint32(os.Getuid()) {
				if err := syscall.Kill(a.Child.PID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
					t.Fatal(err)
				}
			} else if !errors.Is(childErr, localipc.ErrProcessAbsent) {
				t.Fatalf("fixture child birth changed before kill: got=%+v err=%v", child, childErr)
			}
			_ = first.input.Close()
			waitErr := first.cmd.Wait()
			first.done = true
			t.Logf("fixture fault terminal Wait: raw-stop=%#x Cmd.Wait=%v process-state=%v", uint32(stopStatus), waitErr, first.cmd.ProcessState)
			if first.cmd.ProcessState == nil {
				t.Fatal("fixture host terminal Wait was not recorded", waitErr)
			}
			terminal, ok := first.cmd.ProcessState.Sys().(syscall.WaitStatus)
			if !ok || !terminal.Signaled() || terminal.Signal() != syscall.SIGKILL {
				t.Fatalf("fixture fault lost terminal SIGKILL status: raw=%#x err=%v", uint32(terminal), waitErr)
			}
			for !retired() {
				select {
				case <-ctx.Done():
					t.Fatal("fixture host/child/supervisor births did not disappear")
				case <-time.After(10 * time.Millisecond):
				}
			}
			t.Logf("fixture host/child/supervisor retirement confirmed after actual Wait: host=%+v child=%+v supervisor=%+v", a.HostProcess, a.Child, supervisor)
			before, err := os.ReadFile(f.store.Path())
			if err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"get", "agents", "-o", "json"}, {"describe", "agent", first.ref}} {
				if out, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput(); err != nil {
					t.Fatalf("read: %v %s", err, out)
				}
			}
			after, _ := os.ReadFile(f.store.Path())
			if !bytes.Equal(before, after) {
				t.Fatal("read-only query converged")
			}
			second := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", first.ref, "--", "new explicit task"})
			current := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
				return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != ""
			})
			if current.Binding.PaneUID != old.Binding.PaneUID || second.ref != first.ref || current.SessionID != old.SessionID || current.ThreadID != old.ThreadID || current.History == nil || current.History.Binding != old.Binding || current.History.InterruptedTurnID != old.TurnID || len(current.History.Expired) != len(old.Pending) {
				t.Fatalf("conversation/history changed: %+v", current)
			}
			reg, err = f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			pane, _ = reg.Pane(current.Binding.PaneUID)
			receipt := pane.Status.LastTermination
			if receipt == nil || receipt.Source != coremetadata.TerminationSourceReconcile || receipt.Classification != coremetadata.TerminationUnknown || receipt.ExitCode != nil || receipt.Signal != "" {
				t.Fatalf("invented Wait: %+v", receipt)
			}
			second.shutdown(t)
			if !strings.Contains(second.stderr.String(), "last turn may have been truncated") {
				t.Fatal("missing warning", second.stderr.String())
			}
		})
	}
}

func TestProcessCodexResumeGoalFirstFramesActualCLI(t *testing.T) {
	for _, kind := range []string{"user", "peer"} {
		t.Run(kind, func(t *testing.T) {
			f := processResumeCLIFixture(t, aiModeCodex)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
			awaitProcessConversationConfirmed(t, ctx, f, first.ref)
			first.shutdown(t)
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			path := filepath.Join(f.root, "codex-provider.py")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			script := patchFixture(t, string(raw), " elif method in ('thread/start','thread/resume'):", ` elif method=='thread/resume':
  current='goal-resumed'
  notify('turn/started',{'threadId':'process-thread','turn':{'id':current}})
  reply({'thread':{'id':'process-thread'},'model':'stub-model','reasoningEffort':'low','sandbox':{'type':'readOnly'},'approvalPolicy':'on-request'})
 elif method in ('thread/start','thread/resume'):`)
			script = patchFixture(t, script, " elif method=='turn/interrupt':", " elif method=='turn/steer':reply({'turnId':current})\n elif method=='turn/interrupt':")
			if err = os.WriteFile(path, []byte(script), 0600); err != nil {
				t.Fatal(err)
			}
			text := "explicit resume task"
			if kind == "user" {
				second := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", first.ref, "--", text})
				current := awaitProcessResumeRecord(t, ctx, f, second.ref, func(r *coremetadata.ProcessSessionRecord) bool {
					return r.Binding.Generation != old.Binding.Generation && r.TurnID == "goal-resumed"
				})
				if current.ThreadID != old.ThreadID {
					t.Fatal("conversation changed")
				}
				assertProcessCLIForeground(t, f, current)
				second.shutdown(t)
			} else {
				text, err = providerCoordinationContent(dialogueEnvelope("goal-first-peer", time.Now().Add(time.Minute)))
				if err != nil {
					t.Fatal(err)
				}
				t.Setenv("PMX_TEST_DEFERRED_INTERNAL", "1")
				c := New().agent
				request, err := newProcessAgentResumeRequest(processAgentResumeOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: strings.TrimPrefix(first.ref, "uid:")}, Prompt: processResumeFirstFrame{Kind: kind, Text: text}})
				if err != nil {
					t.Fatal(err)
				}
				result, err := c.resumeProcessAgent(ctx, request)
				defer func() { _ = result.fail(nil) }()
				if err != nil {
					t.Fatal(err)
				}
				snapshot, err := result.Handle.Observe(result.Binding)
				if err != nil || snapshot.Turn != "goal-resumed" || snapshot.Session != old.ThreadID || snapshot.State != "ready" || snapshot.Exit != nil {
					t.Fatalf("peer goal owner: %+v %v", snapshot, err)
				}
			}
			raw, err = os.ReadFile(f.trace)
			if err != nil {
				t.Fatal(err)
			}
			starts, steers := 0, 0
			for line := range bytes.SplitSeq(bytes.TrimSpace(raw), []byte("\n")) {
				var frame struct {
					Method string `json:"method"`
					Params struct {
						ExpectedTurnID string `json:"expectedTurnId"`
						Input          []struct {
							Text string `json:"text"`
						} `json:"input"`
					} `json:"params"`
				}
				if err = json.Unmarshal(line, &frame); err != nil {
					t.Fatal(err)
				}
				if frame.Method == "turn/start" {
					starts++
				}
				if frame.Method == "turn/steer" {
					steers++
					if frame.Params.ExpectedTurnID != "goal-resumed" || len(frame.Params.Input) != 1 || frame.Params.Input[0].Text != text {
						t.Fatalf("first frame rewritten or misrouted: %s", line)
					}
				}
			}
			if starts != 1 || steers != 1 {
				t.Fatalf("turn/start=%d turn/steer=%d", starts, steers)
			}
		})
	}
}

// The commands a refused send names, run exactly as written, deliver again. The
// helper is lost both ways: killed, and ended on its own proof.
func TestDetachedClaudeRefusalCommandsRestoreDeliveryCLI(t *testing.T) {
	if os.Getenv("PMX_TEST_CLI") == "" {
		t.Skip("set PMX_TEST_CLI to a copied product binary")
	}
	f := deferredResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	args := []string{"--provider", aiModeClaude, "--profile", "none", "--model", "stub-model", "--effort", "low"}
	first := startResumeCLIInvocation(t, ctx, f, f.args(append(args, "--", "first dialogue")...))
	awaitDetachedInitialConversation(t, ctx, f, first.ref)
	first.shutdown(t)
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	source := startResumeCLIInvocation(t, ctx, f, f.args(append(args, "--name", "source", "--", "source task")...))
	// A send is refused until the source's registration is ready.
	deferredReady(t, ctx, f, source.ref)
	cleanupDetachedResume(t, f, first.ref)
	detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--detach", "--", "continue dialogue")

	uid := strings.TrimPrefix(first.ref, "uid:")
	// registered waits for a registration other than previous and returns it.
	registered := func(previous string) (claudeProcessProof, coremetadata.ClaudeAuthorityRef) {
		t.Helper()
		var proof claudeProcessProof
		var authority coremetadata.ClaudeAuthorityRef
		processCLIUntil(t, ctx, func() bool {
			reg, err := f.store.LoadReadOnly()
			if err != nil {
				return false
			}
			found, ok := discoverProcessClaudeProof(f.store.Path(), reg, uid)
			if !ok {
				return false
			}
			registration, err := lookupClaudeProcessRegistration(found)
			if err != nil || registration.Authority.RegistrationGeneration == previous {
				return false
			}
			proof, authority = found, registration.Authority
			return true
		})
		return proof, authority
	}
	store := messagestore.NewStore(filepath.Dir(filepath.Dir(f.store.Path())))
	send := func(ref string) ([]byte, error) {
		return exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", ref, "--", "hello").CombinedOutput()
	}
	delivers := func(ref string) {
		t.Helper()
		if out, err := send(ref); err != nil {
			t.Fatalf("%s send: %v %s", ref, err, out)
		}
		processCLIUntil(t, ctx, func() bool {
			record, found, err := store.Get(ref)
			return err == nil && found && record.Delivery.State == coremessage.StateDelivered
		})
	}
	previous := ""
	command := regexp.MustCompile("`projmux ([^`]+)`")
	for _, way := range []string{"killed", "ended"} {
		proof, authority := registered(previous)
		delivers("before-" + way)
		reg, err := f.store.LoadReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		agent, _ := reg.Agent(uid)
		pane, _ := reg.Pane(agent.Status.PaneRef)
		lease := claudeadapter.LeaseSocket(f.store.Path(), pane.Metadata.UID, proof.Binding.Generation, authority.RegistrationGeneration)
		refusal := recoveryStaleRefusal
		if way == "killed" {
			killRecoveryHelper(t, authority.LeaseProcess)
		} else {
			refusal = recoveryAuthorityRefusal
			if err := os.Remove(lease); err != nil {
				t.Fatal(err)
			}
			processCLIUntil(t, ctx, func() bool {
				_, err := lookupClaudeProcessRegistration(proof)
				return claudeRegistrationEvidence(err) != ""
			})
		}
		out, err := send("refused-" + way)
		if err == nil || !bytes.Contains(out, []byte(refusal+recoveryCommands(uid))) {
			t.Fatalf("%s refusal: %v %s", way, err, out)
		}
		named := command.FindAllStringSubmatch(string(out), -1)
		if len(named) != 2 {
			t.Fatalf("%s commands: %q", way, named)
		}
		for _, match := range named {
			words := strings.Fields(match[1])
			for i := range words {
				if words[i] == "<prompt>" {
					words[i] = "continue dialogue"
				}
			}
			detachedResumeCLI(t, ctx, f, words...)
		}
		_, next := registered(authority.RegistrationGeneration)
		if next.LeaseProcess == authority.LeaseProcess {
			t.Fatalf("%s: the old helper serves again", way)
		}
		if current, _, err := localipc.Process(authority.LeaseProcess.PID); err == nil && current == authority.LeaseProcess {
			processCLIUntil(t, ctx, func() bool {
				current, _, err := localipc.Process(authority.LeaseProcess.PID)
				return err != nil || current != authority.LeaseProcess
			})
		}
		if _, err := os.Lstat(lease); way == "ended" && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: the old lease came back: %v", way, err)
		}
		delivers("after-" + way)
		// A killed helper leaves its own entries behind.
		_ = os.Remove(lease)
		_ = os.Remove(lease + ".json")
		previous = authority.RegistrationGeneration
	}
	detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
}
