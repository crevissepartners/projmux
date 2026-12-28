package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/agentguidance"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/projectlinks"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// promptNoticeReasons are the reason tokens of every notice about a part of the
// system prompt that a launch could not read.
var promptNoticeReasons = []string{agentGuidanceReasonUnavailable, projectLinksReasonUnavailable, projectGuidanceReasonUnavailable}

const codexNotRefreshedLine = "codex-managed-base-not-refreshed: continuing with the last confirmed managed instructions\n"

// breakPromptFiles makes the agent guidance and the link rules of f's Project
// unreadable, and returns the lines a tmux launch of agent name writes for them.
func breakPromptFiles(t *testing.T, f processCreateCLI, name string) []string {
	t.Helper()
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	guidance, rules := agentguidance.NewDefaultStore(paths), projectlinks.NewDefaultStore(paths)
	rulesPath, err := rules.Path(f.project)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(guidance.Path()); err != nil {
		t.Fatal(err)
	}
	// Neither a directory nor broken JSON depends on the user the test runs as.
	if err = os.MkdirAll(guidance.Path(), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(rulesPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(rulesPath, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	_, rulesErr := rules.Load(f.project)
	_, guidanceErr := guidance.LoadProcess()
	if rulesErr == nil || guidanceErr == nil {
		t.Fatalf("the fixture is readable: rules %v, guidance %v", rulesErr, guidanceErr)
	}
	return []string{mutationruntime.ProjectLinksNotice(name, rulesErr), mutationruntime.AgentGuidanceNotice(name, guidanceErr)}
}

// checkPromptNotices requires each wanted line once on stderr, no other notice
// about a prompt part, and none on stdout.
func checkPromptNotices(t *testing.T, stdout, stderr string, want []string) {
	t.Helper()
	var got []string
	for line := range strings.SplitSeq(stderr, "\n") {
		if slices.ContainsFunc(promptNoticeReasons, func(reason string) bool { return strings.Contains(line, "("+reason+")") }) {
			got = append(got, line)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("notices = %q\nwant %q\nstderr = %q", got, want, stderr)
	}
	for _, reason := range promptNoticeReasons {
		if strings.Contains(stdout, "("+reason+")") {
			t.Errorf("a notice reached stdout: %q", stdout)
		}
	}
}

// A process create goes ahead without the parts of its system prompt that it
// cannot read, and names each one once to its caller.
func TestProcessCreateTellsUnreadablePromptPartsActualCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	for _, detach := range []bool{false, true} {
		name := map[bool]string{false: "foreground", true: "detached"}[detach]
		t.Run(name, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, aiModeClaude)
			want := breakPromptFiles(t, f, "owned")
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			if detach {
				stdout, stderr := detachedResumeCLISplit(t, ctx, f, f.args("--profile", "none", "--detach", "--", "initial")...)
				cleanupDetachedResume(t, f, strings.Fields(stdout)[1])
				checkPromptNotices(t, stdout, stderr, want)
				return
			}
			run := startResumeCLIInvocation(t, ctx, f, f.args("--profile", "none", "--", "initial"))
			awaitDetachedInitialConversation(t, ctx, f, run.ref)
			run.shutdown(t)
			checkPromptNotices(t, "", run.stderr.String(), want)
		})
	}
}

// So do a resume and a relaunch: the provider starts without the parts, the
// Agent keeps the digests it records, and a launch that reads both says nothing.
func TestProcessResumeAndRelaunchTellUnreadablePromptPartsActualCLI(t *testing.T) {
	f := deferredResumeCLIFixture(t, aiModeClaude)
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	writeAgentGuidance(t, paths, []byte("PROMPT_PART_GUIDANCE"))
	writeLinkRules(t, paths, f.project, linkRulesAlpha)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--profile", "none", "--", "initial"))
	ref := first.ref
	cleanupDetachedResume(t, f, ref)
	awaitDetachedRelaunchInitialConversation(t, ctx, f, ref)
	first.shutdown(t)
	checkPromptNotices(t, "", first.stderr.String(), nil)
	digests := func() [2]string {
		t.Helper()
		reg, err := f.store.LoadReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		agent, _ := reg.Agent(strings.TrimPrefix(ref, "uid:"))
		a := agent.Metadata.Annotations
		return [2]string{a[coremetadata.AnnotationAgentGuidanceDigest], a[coremetadata.AnnotationAgentProjectLinkRulesDigest]}
	}
	recorded := digests()
	if recorded[0] == "" || recorded[1] == "" {
		t.Fatalf("create recorded no digests: %q", recorded)
	}
	// prompts reports whether the last provider got a system prompt file.
	prompts := func() bool {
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
		return slices.Contains(argv, "--append-system-prompt-file")
	}
	settled := func() {
		t.Helper()
		awaitDetachedRelaunchInitialConversation(t, ctx, f, ref)
	}
	// Every launch leaves the Agent offline with the same conversation.
	launches := []struct {
		name string
		run  func(t *testing.T) (stdout, stderr string)
	}{
		{"resume foreground", func(t *testing.T) (string, string) {
			run := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", ref, "--detach=false", "--", "again"})
			settled()
			run.shutdown(t)
			return "", run.stderr.String()
		}},
		{"resume detached", func(t *testing.T) (string, string) {
			stdout, stderr := detachedResumeCLISplit(t, ctx, f, "agent", "resume", ref, "--detach", "--", "again")
			settled()
			detachedResumeCLI(t, ctx, f, "agent", "stop", ref)
			return stdout, stderr
		}},
		{"relaunch foreground", func(t *testing.T) (string, string) {
			run, _ := startProcessRelaunchCLI(t, ctx, f, ref, "--yes", "--", "again")
			settled()
			run.shutdown(t)
			return "", run.stderr.String()
		}},
		{"relaunch detached", func(t *testing.T) (string, string) {
			stdout, stderr := detachedResumeCLISplit(t, ctx, f, "agent", "relaunch", ref, "--detach", "--yes", "--", "again")
			settled()
			detachedResumeCLI(t, ctx, f, "agent", "stop", ref)
			return stdout, stderr
		}},
	}
	for _, launch := range launches {
		t.Run("readable/"+launch.name, func(t *testing.T) {
			stdout, stderr := launch.run(t)
			checkPromptNotices(t, stdout, stderr, nil)
			if !prompts() {
				t.Error("the provider started without its system prompt")
			}
		})
	}
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := reg.Agent(strings.TrimPrefix(ref, "uid:"))
	want := breakPromptFiles(t, f, agent.Metadata.Name)
	for _, launch := range launches {
		t.Run("unreadable/"+launch.name, func(t *testing.T) {
			stdout, stderr := launch.run(t)
			checkPromptNotices(t, stdout, stderr, want)
			if prompts() {
				t.Error("the provider got the parts its notice says it lacks")
			}
			if got := digests(); got != recorded {
				t.Errorf("recorded digests = %q, want %q", got, recorded)
			}
		})
	}
	t.Run("unreadable/relaunch waiting for its first input", func(t *testing.T) {
		stdout, stderr := detachedResumeCLISplit(t, ctx, f, "agent", "relaunch", ref, "--detach", "--yes")
		if !strings.Contains(stdout+stderr, "claim=waiting") {
			t.Fatalf("no waiting claim: %q %q", stdout, stderr)
		}
		checkPromptNotices(t, stdout, stderr, want)
	})
}

// noticeRejectingWriter fails on every write that holds a prompt notice.
type noticeRejectingWriter struct{ kept bytes.Buffer }

func (w *noticeRejectingWriter) Write(raw []byte) (int, error) {
	if slices.ContainsFunc(promptNoticeReasons, func(reason string) bool { return bytes.Contains(raw, []byte(reason)) }) {
		return 0, errDetachedOutputFixture
	}
	return w.kept.Write(raw)
}

// A caller that cannot write only the notices keeps the detached Agent.
func TestDetachedProcessStartSurvivesUnwritableNoticesActualCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	f := deferredResumeCLIFixture(t, aiModeClaude)
	breakPromptFiles(t, f, "owned")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	// With no output asked for, the notices are all that reaches stderr.
	full := func(t *testing.T, args ...string) {
		t.Helper()
		device, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
		if err != nil {
			t.Skip("no /dev/full")
		}
		defer device.Close()
		cmd := exec.CommandContext(ctx, f.binary, args...)
		cmd.Stderr = device
		if out, err := cmd.Output(); err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	agents := func(t *testing.T) []coremetadata.Agent {
		t.Helper()
		reg, err := f.store.LoadReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		return reg.Agents
	}
	stop := func(t *testing.T, ref string) {
		t.Helper()
		awaitDetachedRelaunchInitialConversation(t, ctx, f, ref)
		detachedResumeCLI(t, ctx, f, "agent", "stop", ref)
	}
	t.Run("create", func(t *testing.T) {
		full(t, f.args("--profile", "none", "--detach", "-o", "none", "--", "initial")...)
		created := agents(t)
		if len(created) != 1 {
			t.Fatalf("agents = %d, want 1", len(created))
		}
		stop(t, "uid:"+created[0].Metadata.UID)
	})
	if len(agents(t)) == 0 {
		// The create took its Agent back, or there is no such device here.
		stdout, _ := detachedResumeCLISplit(t, ctx, f, f.args("--profile", "none", "--detach", "--", "initial")...)
		stop(t, strings.Fields(stdout)[1])
	}
	ref := "uid:" + agents(t)[0].Metadata.UID
	cleanupDetachedResume(t, f, ref)
	t.Run("resume", func(t *testing.T) {
		full(t, "agent", "resume", ref, "--detach", "-o", "none", "--", "again")
		stop(t, ref)
	})
	for _, prompt := range [][]string{{"--", "again"}, nil} {
		name := map[bool]string{true: "relaunch waiting for its first input", false: "relaunch"}[prompt == nil]
		t.Run(name, func(t *testing.T) {
			reg, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			agent, _ := reg.Agent(strings.TrimPrefix(ref, "uid:"))
			wire := processDetachedRelaunchRequest{Source: agent.Clone(), Args: append([]string{ref, "--detach", "--yes"}, prompt...)}
			if pane, found := reg.Pane(agent.Status.PaneRef); found {
				clone := pane.Clone()
				wire.Pane = &clone
			}
			caller, _, err := localipc.Process(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			var stdout bytes.Buffer
			var stderr noticeRejectingWriter
			_, err = mutationruntime.LaunchDetachedProcessRelaunch(ctx, f.binary, mutationruntime.ProcessDetachedRelaunchEnvelope{Relaunch: &wire, Caller: caller, RegistryPath: f.store.Path()}, f.store.LoadReadOnly, &stdout, &stderr, nil, false)
			if err != nil {
				t.Fatalf("relaunch: %v", err)
			}
			if !strings.Contains(stderr.kept.String(), "foreground=detached") {
				t.Errorf("the rest of stderr is lost: %q", stderr.kept.String())
			}
			if prompt != nil {
				stop(t, ref)
			}
		})
	}
}

// A Codex Agent that moves from tmux to a process says the same line once.
func TestCodexHostMoveTellsUnrefreshedInstructionsActualCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	for _, detach := range []bool{false, true} {
		name := map[bool]string{false: "foreground", true: "detached"}[detach]
		t.Run(name, func(t *testing.T) {
			f, source, _, socket := codexHostMoveCLIFixture(t)
			breakPromptFiles(t, f, source.Metadata.Name)
			ref := "uid:" + source.Metadata.UID
			cleanupDetachedResume(t, f, ref)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			args := []string{"--host", "process", "--socket-path", socket, "--yes"}
			var stdout, stderr string
			if detach {
				stdout, stderr = detachedResumeCLISplit(t, ctx, f, append([]string{"agent", "relaunch", ref, "--detach"}, args...)...)
			} else {
				run, _ := startProcessRelaunchCLI(t, ctx, f, ref, args...)
				awaitProcessResumeRecord(t, ctx, f, ref, func(r *coremetadata.ProcessSessionRecord) bool {
					return r.ThreadID == "process-thread" && r.TurnID == ""
				})
				run.shutdown(t)
				stderr = run.stderr.String()
			}
			if got := strings.Count(stderr, codexNotRefreshedLine); got != 1 {
				t.Errorf("the line appears %d times, want 1: %q", got, stderr)
			}
			checkPromptNotices(t, stdout, stderr, nil)
		})
	}
}

// A Codex resume and relaunch keep the last confirmed managed instructions when
// they cannot read the current ones, and say so once in the words of tmux.
func TestProcessCodexTellsUnrefreshedInstructionsActualCLI(t *testing.T) {
	f := deferredResumeCLIFixture(t, aiModeCodex)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "none", "--", "initial"))
	ref := first.ref
	cleanupDetachedResume(t, f, ref)
	awaitDetachedRelaunchInitialConversation(t, ctx, f, ref)
	first.shutdown(t)
	for _, broken := range []bool{false, true} {
		if broken {
			breakPromptFiles(t, f, "owned")
		}
		for _, verb := range [][]string{{"agent", "resume", ref, "--detach"}, {"agent", "relaunch", ref, "--detach", "--yes"}} {
			stdout, stderr := detachedResumeCLISplit(t, ctx, f, verb...)
			awaitDetachedRelaunchInitialConversation(t, ctx, f, ref)
			detachedResumeCLI(t, ctx, f, "agent", "stop", ref)
			want := 0
			if broken {
				want = 1
			}
			if got := strings.Count(stderr, codexNotRefreshedLine); got != want {
				t.Errorf("%s broken=%t: the line appears %d times, want %d: %q", verb[1], broken, got, want, stderr)
			}
			checkPromptNotices(t, stdout, stderr, nil)
		}
	}
}
