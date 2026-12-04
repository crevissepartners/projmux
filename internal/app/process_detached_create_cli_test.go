package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/crevissepartners/projmux/internal/cli"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/aisessions"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/testutil/liveguard"
)

// CombinedOutput must finish without waiting for detached owner stdio. Each
// provider is a protocol fixture in the existing private, liveguard domain.
func TestDetachedProcessCreateCLIAndExactStop(t *testing.T) {
	testDetachedProcessCreateCLIAndExactStop(t, "explicit")
}

func TestDefaultHostDetachedCreateCLIAndExactStop(t *testing.T) {
	for _, route := range []string{"agent", "shortcut", "agent-detach", "shortcut-detach", "agent-window", "window"} {
		t.Run(route, func(t *testing.T) { testDetachedProcessCreateCLIAndExactStop(t, route) })
	}
}

func testDetachedProcessCreateCLIAndExactStop(t *testing.T, route string) {
	if os.Getenv("PMX_TEST_CLI") == "" {
		t.Skip("set PMX_TEST_CLI to a copied product binary")
	}
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			var f processCreateCLI
			var args []string
			if provider == "codex" {
				codex := newProcessCodexCreateCLI(t)
				f = codex.processCreateCLI
				args = codex.args()
			} else {
				f = newProcessCreateCLI(t)
				args = f.args()
			}
			if route == "explicit" {
				args = append(args, "--detach")
			} else {
				path := filepath.Join(f.root, "config", "projmux", "agent-default-host")
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("process\n"), 0600); err != nil {
					t.Fatal(err)
				}
				// Remove the explicit host, then select every supported public adapter.
				args = append(args[:2], args[4:]...)
				if strings.HasPrefix(route, "shortcut") {
					args[1] = provider
					for i := 2; i < len(args); i++ {
						if args[i] == "--provider" {
							args = append(args[:i], args[i+2:]...)
							break
						}
					}
				}
				if route == "agent-window" || route == "window" {
					for i := 2; i < len(args); i++ {
						if args[i] == "--window" {
							args = append(args[:i], args[i+2:]...)
							break
						}
					}
					if route == "agent-window" {
						args = append(args, "--create-window", "--window", "new-virtual")
					} else {
						args[1] = "window"
						for i := 2; i < len(args); {
							if args[i] == "--model" || args[i] == "--effort" {
								args = append(args[:i], args[i+2:]...)
							} else {
								i++
							}
						}
					}
				}
			}
			if strings.HasSuffix(route, "-detach") {
				args = append(args, "--detach=true")
			}
			args = append(args, "--", "initial task")
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			output, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
			if err != nil {
				t.Fatalf("detached create: %v %s", err, output)
			}
			if !bytes.Contains(output, []byte("foreground=detached")) {
				t.Fatalf("ownership: %s", output)
			}
			var ref string
			for word := range strings.FieldsSeq(string(output)) {
				if strings.HasPrefix(word, "uid:agent-") {
					ref = word
					break
				}
			}
			if ref == "" {
				t.Fatalf("no Agent ref: %s", output)
			}
			t.Cleanup(func() {
				cleanup, stop := context.WithTimeout(context.Background(), 12*time.Second)
				defer stop()
				_, _ = exec.CommandContext(cleanup, f.binary, "agent", "stop", ref).CombinedOutput()
			})
			reg, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			agent, _ := reg.Agent(strings.TrimPrefix(ref, "uid:"))
			if agent == nil {
				t.Fatal("Agent missing")
			}
			pane, _ := reg.Pane(agent.Status.PaneRef)
			binding := pane.Status.ProcessSession.Binding
			// Two independent CLI reads after the creator has exited retain one binding.
			for range 2 {
				output, err = exec.CommandContext(ctx, f.binary, "describe", "agent", ref).CombinedOutput()
				if err != nil {
					t.Fatalf("describe: %v %s", err, output)
				}
				reg, err = f.store.LoadReadOnly()
				if err != nil {
					t.Fatal(err)
				}
				current, _ := reg.Pane(pane.Metadata.UID)
				if current.Status.ProcessSession.Binding != binding || current.Status.Activation.Process == nil {
					t.Fatal("caller exit retired or replaced owner")
				}
			}
			output, err = exec.CommandContext(ctx, f.binary, "agent", "stop", ref).CombinedOutput()
			if err != nil {
				t.Fatalf("exact stop: %v %s", err, output)
			}
			reg, err = f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			stopped, _ := reg.Agent(agent.Metadata.UID)
			retired, _ := reg.Pane(pane.Metadata.UID)
			if stopped.Status.Phase != coremetadata.PhaseOffline || !coremetadata.MatchesProcessWait(binding, retired.Status.LastTermination) {
				t.Fatal("stop returned without exact Wait and Offline")
			}
			evidence := *retired.Status.LastTermination
			output, err = exec.CommandContext(ctx, f.binary, "agent", "stop", ref).CombinedOutput()
			if err != nil {
				t.Fatalf("idempotent stop: %v %s", err, output)
			}
			reg, err = f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			retired, _ = reg.Pane(pane.Metadata.UID)
			if !reflect.DeepEqual(*retired.Status.LastTermination, evidence) {
				t.Fatal("already stopped target wrote another Wait")
			}
		})
	}
}

// The parent is a real process-hosted provider fixture, not just a shell whose
// PID changed. Its whole provider process group exits before we use the child.
func TestDetachedProcessChildSurvivesParentProviderGroupCLI(t *testing.T) {
	testProcessChildSurvivesParentProviderGroupCLI(t, false)
}

func TestDefaultHostProcessChildSurvivesParentProviderGroupCLI(t *testing.T) {
	testProcessChildSurvivesParentProviderGroupCLI(t, true)
}

// The regression uses the same scenario body and assertions as the original four.
func TestDetachedClaudeChildSurvivesHostReadDeadlineCLI(t *testing.T) {
	product := os.Getenv("PMX_TEST_CLAUDE_REGRESSION_CLI")
	if product == "" {
		if os.Getenv("PMX_TEST_CLI") != "" {
			t.Fatal("missing tagged regression CLI; refusing ordinary CLI fallback")
		}
		t.Skip("set PMX_TEST_CLAUDE_REGRESSION_CLI to the tagged copied CLI")
	}
	t.Setenv("PMX_TEST_CLI", product)
	liveguard.MarkTest(t)
	t.Run("claude/terminated", func(t *testing.T) {
		testProcessChildSurvivesParentProviderScenarioCLI(t, false, "claude", syscall.SIGTERM, true)
	})
}

func testProcessChildSurvivesParentProviderGroupCLI(t *testing.T, inferred bool) {
	for _, scenario := range []struct {
		provider string
		signal   syscall.Signal
	}{{"claude", syscall.SIGTERM}, {"codex", syscall.SIGTERM}, {"claude", syscall.SIGHUP}, {"codex", syscall.SIGHUP}} {
		provider := scenario.provider
		t.Run(provider+"/"+scenario.signal.String(), func(t *testing.T) {
			testProcessChildSurvivesParentProviderScenarioCLI(t, inferred, provider, scenario.signal, false)
		})
	}
}

func testProcessChildSurvivesParentProviderScenarioCLI(t *testing.T, inferred bool, provider string, signal syscall.Signal, regression bool) {
	var f processCreateCLI
	if provider == "codex" {
		f = newProcessCodexCreateCLI(t).processCreateCLI
		prepareProcessCodexPeerCLI(t, f)
	} else {
		f = newProcessCreateCLI(t)
	}
	var control string
	var regressionProof claudeProcessProof
	if regression {
		control = filepath.Join(f.root, "regression")
		if err := os.Mkdir(control, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PMX_TEST_CLAUDE_REGRESSION_CONTROL", control)
		// The provider allowlist deliberately drops PMX_ variables. The fixture's
		// private wrapper exports this one test control, just like its copied CLI.
		wrapper := filepath.Join(f.root, "claude")
		raw, err := os.ReadFile(wrapper)
		if err != nil {
			t.Fatal(err)
		}
		raw = bytes.Replace(raw, []byte("#!/bin/sh\n"), fmt.Appendf(nil, "#!/bin/sh\nexport PMX_TEST_CLAUDE_REGRESSION_CONTROL=%q\n", control), 1)
		if err := os.WriteFile(wrapper, raw, 0700); err != nil {
			t.Fatal(err)
		}
	}
	diagnostic := newClaudeAuthorityFailureDiagnostics(t)
	if provider == "claude" {
		diagnostic.paths = []string{f.store.Path()}
	}
	defer diagnostic.beforeCleanup()
	script := filepath.Join(f.root, "provider.py")
	raw, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "'provider.sock'", "'provider-'+json.loads(os.environ['PMX_INTERNAL_CLAUDE_PROCESS_BINDING'])['Agent'][-8:]+'.sock'", 1)
	branch := "elif prompt=='nested-detached':\n   result=subprocess.run([os.environ['PMX_TEST_PROCESS_BINARY'],'create','agent','--host','process','--detach','--project','uid:" + f.project + "','--window','uid:" + f.window + "','--provider','" + provider + "','--profile','none','--name','detached-child','--model','stub-model','--effort','low','--','child initial task'],input='',text=True,capture_output=True)\n   result_path=os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],'detached-result')\n   with open(result_path+'.tmp','w') as result_file:result_file.write(str(result.returncode)+'\\n'+result.stdout+result.stderr)\n   os.replace(result_path+'.tmp',result_path)\n  elif prompt=='register-again':"
	if inferred {
		path := filepath.Join(f.root, "config", "projmux", "agent-default-host")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("process"), 0600); err != nil {
			t.Fatal(err)
		}
		branch = strings.Replace(branch, "'--host','process','--detach',", "", 1)
	}
	if err = os.WriteFile(script, []byte(strings.Replace(text, "elif prompt=='register-again':", branch, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	parent := exec.CommandContext(ctx, f.binary, f.args("--", "nested-detached")...)
	input, err := parent.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var parentErrors bytes.Buffer
	parent.Stderr = &parentErrors
	if err = parent.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		input.Close()
		if !waited {
			parent.Process.Kill()
			parent.Wait()
		}
	}()
	defer diagnostic.beforeCleanup()
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil {
		t.Fatalf("parent startup: %v %s", err, parentErrors.String())
	}
	parentRef := strings.Fields(line)[1]
	processCLIUntil(t, ctx, func() bool {
		raw, err := os.ReadFile(filepath.Join(f.root, "detached-result"))
		if err != nil {
			return false
		}
		if !bytes.HasPrefix(raw, []byte("0\n")) {
			t.Fatalf("nested detached create: %s", raw)
		}
		return true
	})
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	var child *coremetadata.Agent
	for i := range reg.Agents {
		if reg.Agents[i].Metadata.Name == "detached-child" {
			copy := reg.Agents[i].Clone()
			child = &copy
			break
		}
	}
	if child == nil {
		t.Fatal("detached child missing")
	}
	ref := "uid:" + child.Metadata.UID
	failureEvidence := !inferred && !regression && provider == "claude" && signal == syscall.SIGHUP
	var primaryAt, cleanupAt time.Time
	var journalBefore os.FileInfo
	var evidencePane string
	journal := filepath.Join(filepath.Dir(filepath.Dir(f.store.Path())), "logs", "operations.jsonl")
	if failureEvidence {
		defer func() { cleanupAt = time.Now() }()
		// This callback runs after the existing child-stop cleanup, before
		// fixture removal; resulting events explicitly include cleanup time.
		t.Cleanup(func() {
			if !primaryAt.IsZero() {
				logClaudeFailureRegistration(t, journal, journalBefore, child.Metadata.UID, evidencePane, primaryAt, cleanupAt)
			}
		})
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 12*time.Second)
		defer stop()
		out, err := exec.CommandContext(cleanup, f.binary, "agent", "stop", ref).CombinedOutput()
		if regression {
			t.Logf("regression cleanup child stop: err=%v output=%s", err, out)
		}
	})
	parentAgent, _ := reg.Agent(strings.TrimPrefix(parentRef, "uid:"))
	parentPane, _ := reg.Pane(parentAgent.Status.PaneRef)
	parentActivation := *parentPane.Status.Activation.Process
	childPane, _ := reg.Pane(child.Status.PaneRef)
	childBinding := childPane.Status.ProcessSession.Binding
	if child.Metadata.Annotations[coremetadata.AnnotationCreatorAgent] != parentAgent.Metadata.UID || child.Metadata.Annotations[coremetadata.AnnotationCreatorBasis] != coremetadata.CreatorBasisProcessChain {
		t.Fatalf("caller creator lineage lost: %v", child.Metadata.Annotations)
	}
	// Prove source readiness before ending the parent group. The assertion
	// after group death still requires the same child's real control.
	if provider == "claude" {
		processCLIUntil(t, ctx, func() bool {
			current, err := f.store.LoadReadOnly()
			if err != nil {
				return false
			}
			proof, ready := discoverProcessClaudeProof(f.store.Path(), current, child.Metadata.UID)
			if regression && ready {
				regressionProof = proof
			}
			return ready
		})
	}
	if failureEvidence {
		journalBefore, _ = os.Lstat(journal)
		evidencePane = childPane.Metadata.UID
	}
	readyAt := time.Now()
	// Only this fixture-created provider's own group is targeted.
	if err = syscall.Kill(-parentActivation.Child.PID, signal); err != nil {
		t.Fatal(err)
	}
	parentWaitErr := parent.Wait()
	if regression {
		t.Logf("regression original parent Wait: %v", parentWaitErr)
	}
	waited = true
	parentWaitAt := time.Now()
	_ = input.Close()
	processCLIUntil(t, ctx, func() bool { return processActivationAbsent(parentActivation, localipc.Process) })
	if err = syscall.Kill(-parentActivation.Child.PID, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("parent provider group still present: %v", err)
	}
	if regression {
		exerciseClaudeHostReadDeadlineCLI(t, ctx, f, regressionProof, control)
	}
	sendStarted := time.Now()
	out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", ref, "--source", ref, "--", "independent child response").CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("delivered")) {
		if failureEvidence {
			primaryAt = time.Now()
			logClaudeFailureBuffer(t, "primary-combined-output-complete", out)
			exit := 0
			var exitError *exec.ExitError
			if err != nil {
				exit = -1
			}
			if errors.As(err, &exitError) {
				exit = exitError.ExitCode()
			}
			t.Logf("child lease evidence ready-before-signal=%s parent-wait-at=%s send-start=%s primary-at=%s command-exit=%d parent-cli-wait-complete=true actor-pid=unproven", readyAt.UTC().Format(time.RFC3339Nano), parentWaitAt.UTC().Format(time.RFC3339Nano), sendStarted.UTC().Format(time.RFC3339Nano), primaryAt.UTC().Format(time.RFC3339Nano), exit)
		}
		t.Fatalf("coordination after parent group exit: %v %s", err, out)
	}
	reg, err = f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	current, _ := reg.Pane(childPane.Metadata.UID)
	if current.Status.ProcessSession.Binding != childBinding || current.Status.Activation.Process == nil {
		t.Fatal("parent group exit replaced or retired detached child")
	}
	out, err = exec.CommandContext(ctx, f.binary, "agent", "stop", ref).CombinedOutput()
	if err != nil {
		t.Fatalf("child stop: %v %s", err, out)
	}
}

func TestDetachedProcessCreateWindowCLI(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			var f processCreateCLI
			var args []string
			if provider == "codex" {
				codex := newProcessCodexCreateCLI(t)
				f = codex.processCreateCLI
				args = codex.args()
			} else {
				f = newProcessCreateCLI(t)
				args = f.args()
			}
			for i := range args {
				if args[i] == "--window" {
					args[i+1] = "detached-window"
				}
			}
			args = append(args, "--create-window", "--detach", "--", "window initial task")
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
			if err != nil {
				t.Fatalf("create-window: %v %s", err, out)
			}
			reg, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			var ref string
			for _, agent := range reg.Agents {
				window, ok := reg.Window(agent.Metadata.OwnerUID())
				if ok && window.Metadata.Name == "detached-window" {
					ref = "uid:" + agent.Metadata.UID
					break
				}
			}
			if ref == "" {
				t.Fatal("Agent not in exact newly created Window")
			}
			t.Cleanup(func() {
				cleanup, stop := context.WithTimeout(context.Background(), 12*time.Second)
				defer stop()
				_, _ = exec.CommandContext(cleanup, f.binary, "agent", "stop", ref).CombinedOutput()
			})
			out, err = exec.CommandContext(ctx, f.binary, "agent", "stop", ref).CombinedOutput()
			if err != nil {
				t.Fatalf("stop created-window target: %v %s", err, out)
			}
			out, err = exec.CommandContext(ctx, f.binary, "delete", "agent", ref, "--dry-run").CombinedOutput()
			if err != nil {
				t.Fatalf("dry-run delete: %v %s", err, out)
			}
			out, err = exec.CommandContext(ctx, f.binary, "delete", "agent", ref, "--yes").CombinedOutput()
			if err != nil {
				t.Fatalf("delete: %v %s", err, out)
			}
		})
	}
}

func TestDetachedProcessHookFailureRollsBackOnlyNewAgentCLI(t *testing.T) {
	f := newProcessCreateCLI(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	// Give simultaneous Claude providers independent fixture endpoints.
	script := filepath.Join(f.root, "provider.py")
	raw, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "'provider.sock'", "'provider-'+json.loads(os.environ['PMX_INTERNAL_CLAUDE_PROCESS_BINDING'])['Agent'][-8:]+'.sock'", 1)
	if err = os.WriteFile(script, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, f.binary, f.args("--detach")...).CombinedOutput()
	if err != nil {
		t.Fatalf("sibling: %v %s", err, out)
	}
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Agents) != 1 {
		t.Fatal("sibling missing")
	}
	sibling := reg.Agents[0].Clone()
	pane, _ := reg.Pane(sibling.Status.PaneRef)
	binding := pane.Status.ProcessSession.Binding
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 12*time.Second)
		defer stop()
		_, _ = exec.CommandContext(cleanup, f.binary, "agent", "stop", "uid:"+sibling.Metadata.UID).CombinedOutput()
	})
	f.config(t, "[hooks.post-create]\nruntime = \"process\"\nrun = \"exit 7\"\n")
	args := f.args("--detach")
	for i := range args {
		if args[i] == "--name" {
			args[i+1] = "failed-startup"
		}
	}
	out, err = exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("process-post-create-hook-failed")) || !bytes.Contains(out, []byte("remaining: none")) {
		t.Fatalf("failed hook: %v %s", err, out)
	}
	reg, err = f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	current, _ := reg.Pane(pane.Metadata.UID)
	if len(reg.Agents) != 1 || current.Status.ProcessSession.Binding != binding || current.Status.Activation.Process == nil {
		t.Fatal("failed startup changed sibling")
	}
}

func TestDetachedProcessCallerCancellationRollsBackCLI(t *testing.T) {
	f := newProcessCreateCLI(t)
	marker := filepath.Join(f.root, "hook-started")
	f.config(t, "[hooks.post-create]\nruntime = \"process\"\nrun = "+fmt.Sprintf("%q", "touch "+marker+"; sleep 20")+"\n")
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, f.binary, f.args("--detach")...)
	var out bytes.Buffer
	command.Stdout = &out
	command.Stderr = &out
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			command.Process.Kill()
			command.Wait()
		}
	}()
	processCLIUntil(t, ctx, func() bool { _, err := os.Stat(marker); return err == nil })
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Agents) != 1 {
		t.Fatal("startup Agent not reserved")
	}
	pane, _ := reg.Pane(reg.Agents[0].Status.PaneRef)
	activation := *pane.Status.Activation.Process
	if err = command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	err = command.Wait()
	waited = true
	if err == nil || bytes.Contains(out.Bytes(), []byte("foreground=detached")) {
		t.Fatalf("cancelled startup reported success: %v %s", err, out.String())
	}
	processCLIUntil(t, ctx, func() bool {
		reg, err := f.store.LoadReadOnly()
		return err == nil && len(reg.Agents) == 0 && processActivationAbsent(activation, localipc.Process)
	})
}

var errDetachedOutputFixture = errors.New("fixture output unavailable")

type detachedOutputFailureWriter struct{}

func (detachedOutputFailureWriter) Write([]byte) (int, error) { return 0, errDetachedOutputFixture }

func TestDetachedProcessOutputFailureWaitsForRollbackCLI(t *testing.T) {
	f := newProcessCreateCLI(t)
	identity, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	request := processDetachedRequest{Options: processAgentCreateOptions{Project: selector.Ref{Kind: coremetadata.KindProject, UID: f.project}, Window: selector.Ref{Kind: coremetadata.KindWindow, UID: f.window}, Provider: "claude", Name: "failed-output"}, Caller: identity, Output: cli.OutputModeDefault, RegistryPath: f.store.Path()}
	command := &createCommand{store: newResourceStore()}
	err = launchProcessDetached(ctx, f.binary, request, command, detachedOutputFailureWriter{}, &bytes.Buffer{})
	if !errors.Is(err, errDetachedOutputFixture) || strings.Contains(err.Error(), "cleanup-unconfirmed") {
		t.Fatalf("output failure cleanup: %v", err)
	}
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Agents) != 0 {
		t.Fatal("output failure returned before its exact rollback")
	}
}

func TestDetachedProcessOwnerEarlyDeathReportsExactUnknownCLI(t *testing.T) {
	f := newProcessCreateCLI(t)
	f.config(t, "[hooks.post-create]\nruntime = \"process\"\nrun = \"kill -KILL $PPID\"\n")
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, f.binary, f.args("--detach")...).CombinedOutput()
	if err == nil || bytes.Contains(out, []byte("foreground=detached")) {
		t.Fatalf("dead owner startup success: %v %s", err, out)
	}
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Agents) != 1 {
		t.Fatalf("unknown owner lost exact resource: %+v %s", reg.Agents, out)
	}
	agent := reg.Agents[0]
	pane, _ := reg.Pane(agent.Status.PaneRef)
	if !bytes.Contains(out, []byte("remaining agent uid:"+agent.Metadata.UID)) || !bytes.Contains(out, []byte("pane uid:"+pane.Metadata.UID)) {
		t.Fatalf("unknown startup omitted exact recovery refs: %s", out)
	}
	if coremetadata.MatchesProcessWait(pane.Status.ProcessSession.Binding, pane.Status.LastTermination) {
		t.Fatal("dead owner fabricated Wait")
	}
	stoppedOut, stopErr := exec.CommandContext(ctx, f.binary, "agent", "stop", "uid:"+agent.Metadata.UID).CombinedOutput()
	if stopErr == nil {
		t.Fatalf("unknown owner stop manufactured success: %s", stoppedOut)
	}
	latest, readErr := f.store.LoadReadOnly()
	if readErr != nil {
		t.Fatal(readErr)
	}
	still, _ := latest.Pane(pane.Metadata.UID)
	if still.Status.ProcessSession.Binding != pane.Status.ProcessSession.Binding || coremetadata.MatchesProcessWait(still.Status.ProcessSession.Binding, still.Status.LastTermination) {
		t.Fatal("unknown stop altered generation or manufactured Wait")
	}

	if pane.Status.Activation.Process != nil {
		activation := *pane.Status.Activation.Process
		processCLIUntil(t, ctx, func() bool { return processActivationAbsent(activation, localipc.Process) })
	}
	out, err = exec.CommandContext(ctx, f.binary, "delete", "agent", "uid:"+agent.Metadata.UID, "--dry-run").CombinedOutput()
	if err != nil {
		t.Fatalf("unknown cleanup preview: %v %s", err, out)
	}
	out, err = exec.CommandContext(ctx, f.binary, "delete", "agent", "uid:"+agent.Metadata.UID, "--yes").CombinedOutput()
	if err != nil {
		t.Fatalf("unknown cleanup: %v %s", err, out)
	}
}

func TestDetachedProcessConversationResumeAndTranscriptCLI(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			f := processResumeCLIFixture(t, provider)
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
			text := "import os,json\nos.makedirs(os.path.dirname(" + string(pathJSON) + "),exist_ok=True)\nopen(" + string(pathJSON) + ",'w').write(" + string(metaJSON) + ")\n" + string(script)
			response := `{"type":"assistant","message":{"content":"detached fixture reply"}}` + "\n"
			if provider == "claude" {
				responseJSON, _ := json.Marshal(response)
				text = strings.Replace(text, "with write_lock: print(json.dumps(frame),flush=True)", "with write_lock:\n  if frame.get('type')=='assistant':open("+string(pathJSON)+",'a').write("+string(responseJSON)+")\n  print(json.dumps(frame),flush=True)", 1)
				text = strings.Replace(text, "emit({'type':'assistant','session_id':'process-session','message_echo':m});c.close()", "emit({'type':'assistant','session_id':'process-session','message_echo':m});c.close();emit({'type':'result','subtype':'success','session_id':'process-session'});continue", 1)
			} else {
				response = `{"type":"event_msg","payload":{"type":"agent_message","message":"detached fixture reply"}}` + "\n"
				responseJSON, _ := json.Marshal(response)
				text = strings.Replace(text, "if prompt=='controls' or prompt.startswith('{'):", "if prompt=='controls':", 1)
				text = strings.Replace(text, "def complete():open", "def complete():open("+string(pathJSON)+",'a').write("+string(responseJSON)+");notify('item/agentMessage/delta',{'threadId':'process-thread','turnId':current,'itemId':'reply-'+current,'delta':'detached fixture reply'});open", 1)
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
			resumed := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", ref, "--", "continue same dialogue"})
			next := awaitProcessResumeRecord(t, ctx, f, ref, func(r *coremetadata.ProcessSessionRecord) bool {
				return r.Binding.Generation != old.Binding.Generation && (r.SessionID != "" || r.ThreadID != "")
			})
			if next.Binding.AgentUID != old.Binding.AgentUID || next.Binding.PaneUID != old.Binding.PaneUID || next.SessionID != old.SessionID || next.ThreadID != old.ThreadID {
				t.Fatal("foreground resume replaced detached dialogue")
			}
			resumed.shutdown(t)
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

func TestDefaultHostProcessRefusalsBeforeEffectsCLI(t *testing.T) {
	cases := []struct {
		name   string
		route  []string
		flags  []string
		prompt bool
	}{
		{"unsupported-shortcut", []string{"antigravity"}, nil, true},
		{"unsupported-agent", []string{"agent", "--provider", "antigravity"}, nil, true},
		{"unsupported-window", []string{"window", "--provider", "antigravity"}, nil, true},
		{"pane-anchor", []string{"claude"}, []string{"--pane", "uid:pane-anchor"}, true},
		{"placement", []string{"claude"}, []string{"--placement", "right"}, true},
		{"fanout", []string{"claude"}, []string{"--all-windows"}, true},
		{"pane-id", []string{"claude"}, []string{"-o", "pane-id"}, true},
		{"interactive", []string{"codex"}, []string{"--interactive-only"}, true},
		{"window-detach", []string{"window", "--provider", "claude"}, []string{"--detach"}, true},
		{"shortcut-provider-override", []string{"claude"}, []string{"--provider", "codex"}, true},
		{"invalid-host", []string{"claude"}, []string{"--host", "invalid"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newProcessCreateCLI(t)
			path := filepath.Join(f.root, "config", "projmux", "agent-default-host")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("process"), 0600); err != nil {
				t.Fatal(err)
			}
			before, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			// A tmux spy proves refusal cannot silently materialize a fallback.
			marker := filepath.Join(f.root, "tmux-called")
			if err := os.WriteFile(filepath.Join(f.root, "tmux"), []byte("#!/bin/sh\ntouch "+marker+"\nexit 99\n"), 0700); err != nil {
				t.Fatal(err)
			}
			args := append([]string{"create"}, tc.route...)
			args = append(args, "--project", "uid:"+f.project)
			args = append(args, tc.flags...)
			if tc.prompt {
				args = append(args, "--", "initial task")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, f.binary, args...)
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err == nil || ctx.Err() != nil {
				t.Fatalf("expected bounded refusal: %v %s", err, stderr.String())
			}
			after, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			if stdout.Len() != 0 || stderr.Len() == 0 || !reflect.DeepEqual(before, after) {
				t.Fatalf("refusal effects stdout=%q stderr=%q registryEqual=%v", stdout.String(), stderr.String(), reflect.DeepEqual(before, after))
			}
			if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("tmux fallback: %v", err)
			}
		})
	}
}

// The source correction in the public contract preserves promptless behavior:
// inferred lifetime must expose exactly the same result as explicit detachment.
func TestPromptlessClaudeDefaultHostMatchesExplicitDetachedCLI(t *testing.T) {
	for _, mode := range []string{"", "receipt"} {
		t.Run(mode, func(t *testing.T) {
			var baseline string
			for _, inferred := range []bool{false, true} {
				t.Run(fmt.Sprint(inferred), func(t *testing.T) {
					f := newProcessCreateCLI(t)
					args := f.args()
					if inferred {
						path := filepath.Join(f.root, "config", "projmux", "agent-default-host")
						if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(path, []byte("process"), 0600); err != nil {
							t.Fatal(err)
						}
						args = append(args[:2], args[4:]...)
					} else {
						args = append(args, "--detach")
					}
					if mode != "" {
						args = append(args, "-o", mode)
					}
					ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
					defer cancel()
					cmd := exec.CommandContext(ctx, f.binary, args...)
					var stdout, stderr bytes.Buffer
					cmd.Stdout = &stdout
					cmd.Stderr = &stderr
					if err := cmd.Run(); err != nil {
						t.Fatalf("promptless create: %v %s", err, stderr.String())
					}
					reg, err := f.store.LoadReadOnly()
					if err != nil {
						t.Fatal(err)
					}
					if len(reg.Agents) != 1 {
						t.Fatalf("resource result: %+v", reg.Agents)
					}
					agent := reg.Agents[0]
					pane, ok := reg.Pane(agent.Status.PaneRef)
					if !ok {
						t.Fatal("missing pane")
					}
					ref := "uid:" + agent.Metadata.UID
					t.Cleanup(func() {
						cleanup, stop := context.WithTimeout(context.Background(), 12*time.Second)
						defer stop()
						_, _ = exec.CommandContext(cleanup, f.binary, "agent", "stop", ref).CombinedOutput()
					})
					// IDs and timestamps vary between independent creations; the observable
					// stdout grammar, receipt fields, owner links and resource specs do not.
					normalized := strings.NewReplacer(agent.Metadata.UID, "AGENT", pane.Metadata.UID, "PANE", f.project, "PROJECT", f.window, "WINDOW").Replace(stdout.String())
					if mode == "receipt" {
						var receipt map[string]any
						if err := json.Unmarshal([]byte(normalized), &receipt); err != nil {
							t.Fatal(err)
						}
						raw, _ := json.Marshal(receipt)
						normalized = string(raw)
					}
					shape := fmt.Sprintf("%s/%s/%s/%s/%s/%s/%s", agent.Metadata.Name, agent.Metadata.OwnerRef.Kind, pane.Metadata.Name, pane.Metadata.OwnerRef.Kind, pane.Spec.Runtime.Kind, pane.Spec.Role, agent.Spec.Provider)
					got := normalized + "\n" + shape
					if !inferred {
						baseline = got
					} else if got != baseline {
						t.Fatalf("promptless parity\ngot %s\nwant %s", got, baseline)
					}
					if pane.Metadata.OwnerUID() != agent.Metadata.UID || pane.Status.ProcessSession.Binding.AgentUID != agent.Metadata.UID {
						t.Fatal("resource binding diverged")
					}
					out, err := exec.CommandContext(ctx, f.binary, "agent", "stop", ref).CombinedOutput()
					if err != nil {
						t.Fatalf("stop: %v %s", err, out)
					}
				})
			}
		})
	}
}

// Receipt types are local to the test so the ordinary test binary can drive
// the tagged CLI without compiling any product-side gate into normal builds.
type claudeDeadlineSelection struct {
	Digest          string
	BinarySHA256    string
	Host            coremetadata.ProcessIdentity
	Provider        coremetadata.ProcessIdentity
	Helper          coremetadata.ProcessIdentity
	AuthoritySHA256 string
}

func claudeDeadlineHash(value any) string {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func exerciseClaudeHostReadDeadlineCLI(t *testing.T, ctx context.Context, f processCreateCLI, proof claudeProcessProof, control string) {
	t.Helper()
	raw, err := os.ReadFile(f.binary)
	if err != nil {
		t.Fatal(err)
	}
	binarySum := sha256.Sum256(raw)
	binarySHA := hex.EncodeToString(binarySum[:])
	digest := claudeDeadlineHash([4]any{proof.Binding, proof.Process, proof.HostProcess, proof.Session})
	write := func(name string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(filepath.Join(control, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = file.Write(raw)
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("control write: %v %v", err, closeErr)
		}
	}
	read := func(name string, value any) bool {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(control, name))
		if os.IsNotExist(err) {
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		// O_EXCL receipts can be observed between create and write; retry empties.
		if len(raw) == 0 {
			return false
		}
		if err := json.Unmarshal(raw, value); err != nil {
			t.Fatalf("invalid %s: %v", name, err)
		}
		return true
	}
	write("arm.json", struct {
		Digest, BinarySHA256 string
		Until                time.Time
	}{digest, binarySHA, time.Now().Add(25 * time.Second)})
	var selected claudeDeadlineSelection
	processCLIUntil(t, ctx, func() bool { return read("selected.json", &selected) })
	if selected.Digest != digest || selected.BinarySHA256 != binarySHA || selected.Host != proof.HostProcess || selected.Provider != proof.Process || selected.Helper.PID == 0 || selected.AuthoritySHA256 == "" {
		t.Fatal("host selection does not match the exact child proof and tagged executable")
	}
	var native struct {
		Selection   claudeDeadlineSelection
		ObserverPID int
		Kind        string
	}
	processCLIUntil(t, ctx, func() bool { return read("native.json", &native) })
	if native.Selection != selected || native.ObserverPID != selected.Helper.PID || native.Kind != "deadline" {
		t.Fatal("native deadline helper identity mismatch")
	}
	write("release.json", selected)
	var released claudeDeadlineSelection
	processCLIUntil(t, ctx, func() bool { return read("released.json", &released) })
	if released != selected {
		t.Fatal("host release identity mismatch")
	}
	var boundary claudeDeadlineSelection
	kind := ""
	processCLIUntil(t, ctx, func() bool {
		var cleared, retained claudeDeadlineSelection
		hasClear := read("cleared.json", &cleared)
		hasRetain := read("retained.json", &retained)
		if hasClear && hasRetain {
			t.Fatal("both clear and retain decisions for one deadline")
		}
		if hasClear {
			kind, boundary = "cleared.json", cleared
		}
		if hasRetain {
			kind, boundary = "retained.json", retained
		}
		return hasClear || hasRetain
	})
	if boundary != selected {
		t.Fatal("post-ready decision identity mismatch")
	}
	var client struct {
		Digest, BinarySHA256 string
		PID                  int
	}
	processCLIUntil(t, ctx, func() bool { return read("client-done.json", &client) })
	if client.Digest != digest || client.BinarySHA256 != binarySHA || client.PID != selected.Helper.PID {
		t.Fatal("ReadJSON observer does not match selected helper")
	}
	// Re-read both decisions after the original reader and held host have
	// completed. A later exact childStop clear belongs to teardown, not this boundary.
	var clear, retain claudeDeadlineSelection
	if read("cleared.json", &clear) && read("retained.json", &retain) {
		t.Fatal("non-exclusive completed deadline decision")
	}
	if _, err := os.Stat(filepath.Join(control, "ambiguous.json")); !os.IsNotExist(err) {
		t.Fatal("ambiguous host response reader")
	}
	selectedJSON, _ := json.Marshal(selected)
	t.Logf("regression exact identities: %s", selectedJSON)
	t.Logf("same tagged CLI cmd/owner/provider/helper; native 5s deadline; decision=%s host=%d provider=%d helper=%d sha256=%s", kind, selected.Host.PID, selected.Provider.PID, selected.Helper.PID, binarySHA)
}

// The ordinary binary must still reject an unobserved host without starting
// a registration writer. This endpoint sends no response; the real unchanged
// five-second read deadline supplies the error (no injected timeout result).
func TestClaudeHostReadDeadlineRemainsNotReadyAndStartsNoWriter(t *testing.T) {
	self, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	// Each subtest waits out the same native deadline on its own endpoint, so
	// they wait together.
	for _, action := range []string{"observe", "ready", "register", "route"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			// Keep this Unix endpoint within the platform bound even when the unit
			// shard supplies a deeply nested private TMPDIR. Do not change TMPDIR.
			root, err := os.MkdirTemp("/tmp", "pc-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(root)
			listener, err := localipc.Listen(filepath.Join(root, "host.sock"))
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			proof := claudeProcessProof{Socket: listener.Path, HostSocket: listener.Identity(), HostProcess: self, Process: self, Session: "fixture"}
			accepted, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
			go func() {
				defer close(finished)
				conn, err := listener.Unix.AcceptUnix()
				if err != nil {
					return
				}
				defer conn.Close()
				var request claudeProcessCheck
				if localipc.ReadJSON(conn, &request) != nil {
					return
				}
				close(accepted)
				<-release
			}()
			defer func() {
				close(release)
				listener.Unix.SetDeadline(time.Now())
				<-finished
			}()
			switch action {
			case "observe":
				if state := observeClaudeProcessHost(proof, false); state != claudeProcessHostReadDeadlineUnknown {
					t.Fatalf("outcome=%v", state)
				}
			case "ready":
				if checkClaudeProcessHost(proof, false) {
					t.Fatal("unknown host reported ready")
				}
			case "register":
				writes := 0
				reason := registerClaudeEndpoint(claudeEndpointBootstrap{ProcessProof: &proof}, func(claudeEndpointBootstrap) error { writes++; return nil })
				if reason == "" || writes != 0 {
					t.Fatalf("unknown host admitted writer: reason=%v writes=%d", reason, writes)
				}
			case "route":
				route, reason := claudeRegistrationRoute(claudeEndpointBootstrap{ProcessProof: &proof})
				if reason == "" || route != nil {
					t.Fatal("unknown host gained route")
				}
			}
			select {
			case <-accepted:
			default:
				t.Fatal("native deadline did not follow a complete original request")
			}
		})
	}
}

func TestClaudeHostReadDeadlineOutcomeIsClosed(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want claudeProcessHostCheckOutcome
	}{
		{nil, claudeProcessHostCurrent},
		{localipc.ErrFrameReadDeadline, claudeProcessHostReadDeadlineUnknown},
		{fmt.Errorf("wrapped: %w", localipc.ErrFrameReadDeadline), claudeProcessHostReadDeadlineUnknown},
		{os.ErrDeadlineExceeded, claudeProcessHostRejected},
		{context.DeadlineExceeded, claudeProcessHostRejected},
		{localipc.ErrFrameMalformed, claudeProcessHostRejected},
		{localipc.ErrFrameTooLarge, claudeProcessHostRejected},
		{localipc.ErrSocketReplaced, claudeProcessHostRejected},
		{errors.New("other error"), claudeProcessHostRejected},
	} {
		if got := classifyClaudeProcessHostCheck(tc.err); got != tc.want {
			t.Fatalf("error=%v got=%v want=%v", tc.err, got, tc.want)
		}
	}
}
