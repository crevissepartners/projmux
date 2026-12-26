package app

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// lifecycleCLILine is the on-disk shape, spelled out here so that the test
// reads the file the way a consumer does.
type lifecycleCLILine struct {
	SchemaVersion int    `json:"schemaVersion"`
	At            string `json:"at"`
	Phase         string `json:"phase"`
	Operation     string `json:"operation"`
	OperationID   string `json:"operationID"`
	Via           string `json:"via"`
	Actor         struct {
		AgentUID string `json:"agentUID"`
		PaneUID  string `json:"paneUID"`
		Basis    string `json:"basis"`
	} `json:"actor"`
	Agent struct {
		UID  string `json:"uid"`
		Name string `json:"name"`
	} `json:"agent"`
	Before struct {
		PaneUID    string `json:"paneUID"`
		Generation string `json:"generation"`
	} `json:"before"`
	After *struct {
		PaneUID    string `json:"paneUID"`
		Generation string `json:"generation"`
	} `json:"after"`
	Result string `json:"result"`
	Reason string `json:"reason"`
}

func readLifecycleCLILines(t *testing.T, path string) []lifecycleCLILine {
	t.Helper()
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var lines []lifecycleCLILine
	for text := range strings.SplitSeq(string(raw), "\n") {
		if text == "" {
			continue
		}
		var line lifecycleCLILine
		if err := json.Unmarshal([]byte(text), &line); err != nil {
			t.Fatalf("lifecycle record %q: %v", text, err)
		}
		lines = append(lines, line)
	}
	return lines
}

// assertLifecyclePair checks the two lines one command owes.
func assertLifecyclePair(t *testing.T, lines []lifecycleCLILine, operation, target, result string) (lifecycleCLILine, lifecycleCLILine) {
	t.Helper()
	if len(lines) != 2 {
		t.Fatalf("%s: lifecycle records = %d lines, want 2: %+v", operation, len(lines), lines)
	}
	requested, settled := lines[0], lines[1]
	for _, line := range lines {
		if line.SchemaVersion != 1 || line.At == "" || !strings.HasSuffix(line.At, "Z") || line.Operation != operation || line.Via != "cli" || line.OperationID == "" || "uid:"+line.Agent.UID != target || line.Agent.Name == "" {
			t.Fatalf("%s: lifecycle record header: %+v", operation, line)
		}
	}
	if requested.Phase != "requested" || requested.After != nil || requested.Result != "" || settled.Phase != "settled" || settled.After == nil || settled.Result != result {
		t.Fatalf("%s: lifecycle phases: %+v / %+v", operation, requested, settled)
	}
	if requested.OperationID != settled.OperationID || requested.Actor != settled.Actor || requested.Before != settled.Before {
		t.Fatalf("%s: lifecycle pair does not match: %+v / %+v", operation, requested, settled)
	}
	return requested, settled
}

// A headless Agent's own commands name it as the actor; a shell that is no
// Agent's says only that no Agent ancestor was found.
func TestAgentLifecycleActorActualCLI(t *testing.T) {
	// Named here so the fixture inventory lists this file as a consumer.
	copiedCLI(t, "PMX_TEST_CLI")
	f := deferredResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	state := filepath.Join(f.root, "state", "projmux")
	records := filepath.Join(state, "agent-lifecycle-records.jsonl")

	// The provider runs the listed commands from inside its own process tree.
	script := filepath.Join(f.root, "provider.py")
	raw, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	branch := "elif prompt=='run-commands':\n" +
		"   root=os.environ['PMX_TEST_PROCESS_ROOT']\n" +
		"   for number,argv in enumerate(json.load(open(os.path.join(root,'commands.json')))):\n" +
		"    done=subprocess.run([os.environ['PMX_TEST_PROCESS_BINARY']]+argv,input='',text=True,capture_output=True,timeout=30)\n" +
		"    path=os.path.join(root,'command-%d'%number)\n" +
		"    with open(path+'.tmp','w') as out: out.write(str(done.returncode)+'\\n'+done.stdout+done.stderr)\n" +
		"    os.replace(path+'.tmp',path)\n" +
		"  elif prompt=='register-again':"
	patched := patchFixture(t, string(raw), "elif prompt=='register-again':", branch)
	patched = patchFixture(t, patched, "def emit(frame):", "if os.path.exists(os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],'fail-start')): sys.exit(7)\ndef emit(frame):")
	if err = os.WriteFile(script, []byte(patched), 0600); err != nil {
		t.Fatal(err)
	}

	createArgs := func(name string, extra ...string) []string {
		args := []string{"create", "agent", "--host", "process", "--project", "uid:" + f.project, "--window", "uid:" + f.window, "--provider", aiModeClaude, "--profile", "none", "--name", name}
		return append(args, extra...)
	}
	detachedTarget := func(name string) string {
		t.Helper()
		out := detachedResumeCLI(t, ctx, f, createArgs(name, "--detach", "--", "first task")...)
		reg, err := f.store.LoadReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		for _, agent := range reg.Agents {
			if agent.Metadata.Name == name {
				ref := "uid:" + agent.Metadata.UID
				awaitDetachedInitialConversation(t, ctx, f, ref)
				cleanupDetachedResume(t, f, ref)
				return ref
			}
		}
		t.Fatalf("no Agent %q: %s", name, out)
		return ""
	}

	// 1, 5, 7: a headless Agent stops, resumes, relaunches and deletes another.
	target := detachedTarget("target")
	commands := [][]string{
		{"agent", "stop", target, "--reason", "pause for review"},
		{"agent", "resume", target, "--detach", "--reason", "back to work", "--", "again"},
		{"agent", "relaunch", target, "--detach", "--yes", "--effort", "high", "--reason=pick up the effort", "--", "more"},
		{"delete", "agent", target, "--yes", "--reason", "task finished"},
	}
	encoded, err := json.Marshal(commands)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(f.root, "commands.json"), encoded, 0600); err != nil {
		t.Fatal(err)
	}
	caller := startResumeCLIInvocation(t, ctx, f, createArgs("caller", "--", "run-commands"))
	for number := range commands {
		var out []byte
		processCLIUntil(t, ctx, func() bool {
			out, err = os.ReadFile(filepath.Join(f.root, "command-"+string(rune('0'+number))))
			return err == nil
		})
		if !strings.HasPrefix(string(out), "0\n") {
			t.Fatalf("command %v: %s", commands[number], out)
		}
	}
	callerUID := strings.TrimPrefix(caller.ref, "uid:")
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	callerAgent, ok := reg.Agent(callerUID)
	if !ok {
		t.Fatal("caller Agent absent")
	}
	callerPane := callerAgent.Status.PaneRef

	var deletions []string
	for _, record := range readDeletionRecords(t, filepath.Join(state, deletionRecordsFile)) {
		if record.Operation == "delete-agent" {
			deletions = append(deletions, record.Operation)
			if record.Actor != (DeletionActor{AgentUID: callerUID, PaneUID: callerPane, Basis: "process-chain"}) || record.Reason != "task finished" {
				t.Fatalf("deletion actor = %+v reason = %q, want caller %s", record.Actor, record.Reason, callerUID)
			}
		}
	}
	if len(deletions) != 1 {
		t.Fatalf("delete-agent records = %d, want 1", len(deletions))
	}
	lines := readLifecycleCLILines(t, records)
	if len(lines) != 6 {
		t.Fatalf("lifecycle records = %d lines, want 6: %+v", len(lines), lines)
	}
	for _, line := range lines {
		if line.Actor.AgentUID != callerUID || line.Actor.PaneUID != callerPane || line.Actor.Basis != "process-chain" {
			t.Fatalf("actor = %+v, want caller %s pane %s", line.Actor, callerUID, callerPane)
		}
	}
	for i, want := range []string{"pause for review", "pause for review", "back to work", "back to work", "pick up the effort", "pick up the effort"} {
		if lines[i].Reason != want {
			t.Fatalf("reason of line %d = %q, want %q: %+v", i, lines[i].Reason, want, lines)
		}
	}
	_, stopped := assertLifecyclePair(t, lines[0:2], "stop", target, "succeeded")
	if stopped.Before.Generation == "" || stopped.After.Generation != stopped.Before.Generation {
		t.Fatalf("stop generations: %+v", stopped)
	}
	_, resumed := assertLifecyclePair(t, lines[2:4], "resume", target, "succeeded")
	_, relaunched := assertLifecyclePair(t, lines[4:6], "relaunch", target, "succeeded")
	if resumed.Before.Generation != stopped.After.Generation || resumed.After.Generation == resumed.Before.Generation ||
		relaunched.Before.Generation != resumed.After.Generation || relaunched.After.Generation == relaunched.Before.Generation {
		t.Fatalf("generations: stop %+v resume %+v relaunch %+v", stopped, resumed, relaunched)
	}
	caller.shutdown(t)

	// 3: a shell that descends from no Agent.
	second := detachedTarget("second")
	seen := len(readLifecycleCLILines(t, records))
	detachedResumeCLI(t, ctx, f, "agent", "relaunch", second, "--dry-run")
	if got := readLifecycleCLILines(t, records); len(got) != seen {
		t.Fatalf("a dry run was recorded: %+v", got[seen:])
	}
	detachedResumeCLI(t, ctx, f, "agent", "stop", second)
	_, shell := assertLifecyclePair(t, readLifecycleCLILines(t, records)[seen:], "stop", second, "succeeded")
	if shell.Actor.AgentUID != "" || shell.Actor.PaneUID != "" || shell.Actor.Basis != "no-agent-ancestor" {
		t.Fatalf("shell actor = %+v", shell.Actor)
	}

	// A foreground resume settles when it has started, not when the Agent ends.
	seen = len(readLifecycleCLILines(t, records))
	foreground := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", second, "--", "foreground turn"})
	processCLIUntil(t, ctx, func() bool { return len(readLifecycleCLILines(t, records)) == seen+2 })
	assertLifecyclePair(t, readLifecycleCLILines(t, records)[seen:], "resume", second, "succeeded")
	awaitDetachedInitialConversation(t, ctx, f, second)
	foreground.shutdown(t)
	if got := readLifecycleCLILines(t, records); len(got) != seen+2 {
		t.Fatalf("the end of a foreground owner was recorded: %+v", got[seen:])
	}

	// 4: the relaunch stops the Agent and the restart fails.
	detachedResumeCLI(t, ctx, f, "agent", "resume", second, "--detach", "--", "running again")
	awaitDetachedInitialConversation(t, ctx, f, second)
	seen = len(readLifecycleCLILines(t, records))
	reg, err = f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	pane, _ := processResumePane(reg, strings.TrimPrefix(second, "uid:"))
	running := pane.Status.ProcessSession.Binding.Generation
	failStart := filepath.Join(f.root, "fail-start")
	if err = os.WriteFile(failStart, nil, 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, f.binary, "agent", "relaunch", second, "--detach", "--yes", "--effort", "low", "--", "doomed").CombinedOutput()
	if err == nil {
		t.Fatalf("relaunch over a failing provider succeeded: %s", out)
	}
	if err = os.Remove(failStart); err != nil {
		t.Fatal(err)
	}
	failed, _ := assertLifecyclePair(t, readLifecycleCLILines(t, records)[seen:], "relaunch", second, "failed")
	if failed.Before.Generation != running {
		t.Fatalf("before generation = %q, want the stopped %q", failed.Before.Generation, running)
	}

	// 6: a record that cannot be written costs one stderr line and nothing else.
	// A new Agent: this criterion does not depend on the failed restart above.
	third := detachedTarget("third")
	if err = os.Remove(records); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(records, 0700); err != nil {
		t.Fatal(err)
	}
	stdout, stderr := detachedResumeCLISplit(t, ctx, f, "agent", "stop", third)
	reg, err = f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	pane, _ = processResumePane(reg, strings.TrimPrefix(third, "uid:"))
	if want := "stopped agent " + third + " pane uid:" + pane.Metadata.UID + "\n"; stdout != want || stderr != "agent lifecycle not recorded: append-failed\n" {
		t.Fatalf("stdout = %q want %q, stderr = %q", stdout, want, stderr)
	}
}

// A command on a headless Agent whose Pane row was deleted is recorded even
// when it is refused before the row is written back, and `before` is what the
// Registry held when the command was read.
func TestAgentLifecycleDeletedPaneActualCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	f := deferredResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	ref, _ := retiredHeadlessAgent(t, ctx, f, aiModeClaude)
	records := filepath.Join(f.root, "state", "projmux", "agent-lifecycle-records.jsonl")
	for number, refused := range []struct {
		operation string
		args      []string
	}{
		{"resume", []string{"agent", "resume", ref, "--detach", "--effort", "bogus", "--", "continue"}},
		{"relaunch", []string{"agent", "relaunch", ref, "--detach", "--profile", "no-such-profile"}},
	} {
		if out, err := exec.CommandContext(ctx, f.binary, refused.args...).CombinedOutput(); err == nil {
			t.Fatalf("%v succeeded: %s", refused.args, out)
		}
		lines := readLifecycleCLILines(t, records)
		if len(lines) != 2*(number+1) {
			t.Fatalf("%v: lifecycle records = %+v", refused.args, lines)
		}
		requested, _ := assertLifecyclePair(t, lines[2*number:], refused.operation, ref, "failed")
		if requested.Before.PaneUID != "" || requested.Before.Generation != "" {
			t.Fatalf("%v: before = %+v, want the deleted row's absence", refused.args, requested.Before)
		}
	}
	seen := len(readLifecycleCLILines(t, records))
	detachedResumeCLI(t, ctx, f, "agent", "resume", ref, "--detach", "--", "continue")
	requested, settled := assertLifecyclePair(t, readLifecycleCLILines(t, records)[seen:], "resume", ref, "succeeded")
	if requested.Before.PaneUID != "" || requested.Before.Generation != "" || settled.After.PaneUID == "" || settled.After.Generation == "" {
		t.Fatalf("restored resume: before %+v after %+v", requested.Before, settled.After)
	}
}
