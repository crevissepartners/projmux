package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/cli"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

func TestLifecycleReasonRules(t *testing.T) {
	long := strings.Repeat("a", reasonMaxBytes)
	for value, want := range map[string]string{
		"pause for review": "pause for review",
		"  trimmed \n":     "trimmed",
		long:               long,
		" " + long + " ":   long,
		"검토를 기다린다":         "검토를 기다린다",
	} {
		if got, err := parseReason(value); err != nil || got != want {
			t.Fatalf("parseReason(%q) = %q, %v; want %q", value, got, err, want)
		}
	}
	for _, value := range []string{"", "  \n\t", long + "a", strings.Repeat("가", 67), "two\nlines", "a\tb", "a\x00b", "a\u0085b", "a\u2028b", "a\xffb"} {
		if got, err := parseReason(value); err == nil {
			t.Fatalf("parseReason(%q) = %q, want a refusal", value, got)
		}
	}
}

// A value that breaks the rules is a usage error before anything is read,
// changed, or recorded, on every route that takes --reason, dry run included.
func TestLifecycleReasonRefusedBeforeAnyChange(t *testing.T) {
	bad := strings.Repeat("a", reasonMaxBytes+1)
	f := newRelaunchFixture(t)
	path := filepath.Join(filepath.Dir(bindDeletionRecords(t, f.command.store)), "agent-lifecycle-records.jsonl")
	before := f.store.snapshot()
	for _, args := range [][]string{
		{"stop", "uid:" + personaAttachAgent, "--reason", bad},
		{"stop", "uid:" + personaAttachAgent, "--reason", ""},
		{"resume", "uid:" + personaAttachAgent, "--reason", bad},
		{"resume", "uid:" + personaAttachAgent, "--dry-run", "--reason", "a\nb"},
		{"relaunch", "uid:" + personaAttachAgent, "--effort", "max", "--reason", bad},
		{"relaunch", "uid:" + personaAttachAgent, "--dry-run", "--reason", "a\x01b"},
	} {
		if stdout, _, err := runRoute(t, f.command, args...); err == nil || !IsUsageError(err) || stdout != "" {
			t.Fatalf("%q: stdout=%q err=%v", args, stdout, err)
		}
	}
	if lines := readLifecycleCLILines(t, path); len(lines) != 0 || f.store.snapshot() != before {
		t.Fatalf("a refused reason changed something: %+v", lines)
	}

	cmd, store, _, deletions := newDeletionActorDeleteCommand(t)
	for _, args := range [][]string{
		{"agent", "uid:agt-alpha-claude", "--yes", "--reason", bad},
		{"agent", "uid:agt-alpha-claude", "--dry-run", "--reason", "a\nb"},
		// Only `delete agent` takes the flag.
		{"pane", "uid:pan-alpha-claude", "--yes", "--reason", "why"},
	} {
		if _, _, err := runRoute(t, cmd, args...); err == nil || !IsUsageError(err) {
			t.Fatalf("%q: err=%v", args, err)
		}
	}
	if _, ok := store.registry.Agent("agt-alpha-claude"); !ok || len(readDeletionRecords(t, deletions)) != 0 {
		t.Fatal("a refused reason deleted something")
	}
}

// The reason is recorded as written on both lines; without one the key is not
// written and the output is the same.
func TestLifecycleReasonRecordedOnRelaunch(t *testing.T) {
	outputs := map[string]string{}
	for _, reason := range []string{"", "pick up the new model"} {
		f := newRelaunchFixture(t)
		path := filepath.Join(filepath.Dir(bindDeletionRecords(t, f.command.store)), "agent-lifecycle-records.jsonl")
		args := []string{"relaunch", "uid:" + personaAttachAgent, "--effort", "max"}
		if reason != "" {
			args = append(args, "--reason", "  "+reason+" ")
		}
		stdout, stderr, err := runRoute(t, f.command, args...)
		if err != nil || stderr != "" {
			t.Fatalf("relaunch: stdout=%q stderr=%q err=%v", stdout, stderr, err)
		}
		outputs[reason] = stdout
		assertLifecyclePair(t, readLifecycleCLILines(t, path), "relaunch", "uid:"+personaAttachAgent, "succeeded")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if reason != "" {
			want = 2
		}
		if strings.Count(string(raw), `"reason"`) != want || strings.Count(string(raw), `"reason":"`+reason+`"`) != want {
			t.Fatalf("reason %q: records = %s", reason, raw)
		}
	}
	if outputs[""] != outputs["pick up the new model"] {
		t.Fatalf("a reason changed the output: %q", outputs)
	}
}

func TestLifecycleReasonRecordedOnAgentDelete(t *testing.T) {
	for _, reason := range []string{"", "task finished"} {
		cmd, _, _, path := newDeletionActorDeleteCommand(t)
		args := []string{"agent", "uid:agt-alpha-claude", "--yes"}
		if reason != "" {
			args = append(args, "--reason", reason)
		}
		if stdout, stderr, err := runRoute(t, cmd, args...); err != nil || stderr != "" {
			t.Fatalf("delete agent: err=%v stderr=%q stdout=%q", err, stderr, stdout)
		}
		if record := onlyDeletionRecord(t, path); record.Reason != reason {
			t.Fatalf("reason = %q, want %q", record.Reason, reason)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"reason"`) != (reason != "") {
			t.Fatalf("record = %s", raw)
		}
	}
}

// `stop project` records each headless Agent it stops as its own pair, all with
// one judgment of the caller and the reason stop-project.
func TestProjectStopRecordsEachHeadlessAgent(t *testing.T) {
	for _, surface := range []struct {
		name, failure string
		live          bool
		results       map[string]string
	}{
		{name: "headless only", results: map[string]string{"agt-alpha-review": "succeeded", "agt-process-two": "succeeded"}},
		{name: "live session", live: true, results: map[string]string{"agt-alpha-review": "succeeded", "agt-process-two": "succeeded"}},
		{name: "partial", failure: "reject", results: map[string]string{"agt-alpha-review": "failed", "agt-process-two": "succeeded"}},
	} {
		t.Run(surface.name, func(t *testing.T) {
			f := newProjectStopRouteFixture(t)
			dir := t.TempDir()
			store := f.backing.store()
			store.stateDir = func() (string, error) { return dir, nil }
			f.switcher.managedStopStore = store
			f.switcher.stopProcessAgents = stopProcessFixture(t, surface.failure)
			judged := 0
			// No ambient Pane: the caller is judged by its processes.
			cmd := &projectLifecycleCommand{verb: projectLifecycleStop, store: store, switcher: f.switcher, lookupEnv: func(string) string { return "" }, stderr: io.Discard,
				actorSources: lifecycleActorSources{ancestors: func() ([]int, error) { return []int{90001}, nil },
					identities: func() ([]coremetadata.ProcessIdentity, error) { judged++; return nil, nil }}}
			registry, err := store.load()
			if err != nil {
				t.Fatal(err)
			}
			project, _ := registry.Project(runtimeFixtureProject)
			if !surface.live {
				_, err = cmd.execute(context.Background(), canonicalStopProject, *project, project.Spec.Root, f.session, false, nil)
			} else {
				var out, errOut bytes.Buffer
				err = cmd.Run([]string{"project", "uid:" + runtimeFixtureProject}, &out, &errOut)
			}
			if (err != nil) != (surface.failure != "") {
				t.Fatalf("stop project: %v", err)
			}
			lines := readLifecycleCLILines(t, filepath.Join(dir, "agent-lifecycle-records.jsonl"))
			if len(lines) != 2*len(surface.results) {
				t.Fatalf("lines = %+v", lines)
			}
			byAgent := map[string][]lifecycleCLILine{}
			for _, line := range lines {
				if line.Actor != lines[0].Actor {
					t.Fatalf("actors differ: %+v", lines)
				}
				byAgent[line.Agent.UID] = append(byAgent[line.Agent.UID], line)
			}
			// Every requested line is written before any stop is dispatched.
			for i := range len(surface.results) {
				if lines[i].Phase != "requested" {
					t.Fatalf("order = %+v", lines)
				}
			}
			for uid, result := range surface.results {
				assertLifecyclePair(t, byAgent[uid], "stop", "uid:"+uid, result)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "agent-lifecycle-records.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(raw), `"reason":"stop-project"`) != len(lines) {
				t.Fatalf("records = %s", raw)
			}
			if judged != 1 {
				t.Fatalf("the caller was judged %d times", judged)
			}
		})
	}
}

// The lines name what the stop chose when it read the Registry, not what was
// running when the command began.
func TestProjectStopRecordsTheStopsOwnTargets(t *testing.T) {
	f := newProjectStopRouteFixture(t)
	dir := t.TempDir()
	store := f.backing.store()
	store.stateDir = func() (string, error) { return dir, nil }
	f.switcher.managedStopStore = store
	stop := stopProcessFixture(t, "")
	f.switcher.stopProcessAgents = func(ctx context.Context, store *resourceStore, uid string) ([]cli.ReceiptResource, error) {
		// One Agent stops running between the command and the stop.
		changed := *store
		changed.load = func() (coremetadata.Registry, error) {
			registry, err := store.load()
			if err != nil {
				return registry, err
			}
			registry = registry.Clone()
			if agent, ok := registry.Agent("agt-process-two"); ok {
				agent.Status.Phase = coremetadata.PhaseOffline
			}
			return registry, nil
		}
		return stop(ctx, &changed, uid)
	}
	cmd := &projectLifecycleCommand{verb: projectLifecycleStop, store: store, switcher: f.switcher, lookupEnv: f.switcher.lookupEnv, stderr: io.Discard,
		actorSources: lifecycleActorSources{ancestors: func() ([]int, error) { return []int{90001}, nil },
			identities: func() ([]coremetadata.ProcessIdentity, error) { return nil, nil }}}
	registry, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	project, _ := registry.Project(runtimeFixtureProject)
	if _, err := cmd.execute(context.Background(), canonicalStopProject, *project, project.Spec.Root, f.session, false, nil); err != nil {
		t.Fatalf("stop project: %v", err)
	}
	lines := readLifecycleCLILines(t, filepath.Join(dir, "agent-lifecycle-records.jsonl"))
	if len(lines) != 2 {
		t.Fatalf("lines = %+v", lines)
	}
	assertLifecyclePair(t, lines, "stop", "uid:agt-alpha-review", "succeeded")
}

// The stop an owner makes by itself is one settled line with no actor, written
// once and only after the dispatch lock is free.
func TestIdleSleepStopRecordedOnce(t *testing.T) {
	for _, writable := range []bool{true, false} {
		f := newIdleSleepFixture(t)
		f.set(5 * 60 * 1e9)
		dir := t.TempDir()
		if !writable {
			dir = filepath.Join(dir, "file")
			if err := os.WriteFile(dir, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		f.sleeper.agents.store = &resourceStore{stateDir: func() (string, error) {
			// The record is written only once no sender waits for it.
			if f.locked(f.binding.Agent) {
				t.Error("recorded under the dispatch lock")
			}
			return dir, nil
		}}
		w := f.sleeper.watch(context.Background(), f.handle, f.binding)
		<-f.waiting
		f.handle.stop <- true
		f.round <- f.now
		<-f.handle.calls
		if !w.join() {
			t.Fatal("not stopped")
		}
		var stderr bytes.Buffer
		// A stop whose end of the provider was never recorded is not a
		// success to record.
		(&processAsleep{sleeper: f.sleeper, binding: f.binding, stderr: &stderr}).release()
		if _, err := os.Stat(filepath.Join(dir, "agent-lifecycle-records.jsonl")); err == nil || stderr.Len() != 0 {
			t.Fatalf("recorded an unconfirmed stop: %q", stderr.String())
		}
		asleep := &processAsleep{sleeper: f.sleeper, stoppedAt: w.stoppedAt, unlock: w.unlock, binding: f.binding, stderr: &stderr, waitRecorded: true}
		// A Stop or the end of the owner that wins over the claim still leaves
		// the stop recorded.
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if next, err := asleep.sleep(ctx); next != nil || err != nil {
			t.Fatalf("sleep = %v, %v", next, err)
		}
		asleep.release()
		if f.locked(f.binding.Agent) {
			t.Fatal("kept the dispatch lock")
		}
		if !writable {
			if got := stderr.String(); strings.Count(got, "\n") != 1 || !strings.HasPrefix(got, "agent lifecycle not recorded: ") {
				t.Fatalf("stderr = %q", got)
			}
			continue
		}
		lines := readLifecycleCLILines(t, filepath.Join(dir, "agent-lifecycle-records.jsonl"))
		if len(lines) != 1 || stderr.Len() != 0 {
			t.Fatalf("lines = %+v stderr = %q", lines, stderr.String())
		}
		line := lines[0]
		if line.Phase != "settled" || line.Operation != "stop" || line.Via != "automatic" || line.Result != "succeeded" || line.OperationID == "" ||
			line.Agent.UID != f.binding.Agent || line.Agent.Name == "" || line.Actor != (DeletionActor{}) || line.After == nil ||
			line.Before.PaneUID != f.binding.Pane || line.Before.Generation != f.binding.Generation {
			t.Fatalf("line = %+v", line)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "agent-lifecycle-records.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		var keys map[string]any
		if err := json.Unmarshal(bytes.TrimSpace(raw), &keys); err != nil || keys["reason"] != "idle-sleep" {
			t.Fatalf("record = %s err = %v", raw, err)
		}
	}
}

// idleOwnedHandle is an owned provider that stops when its idle watch asks.
type idleOwnedHandle struct {
	*triggerOwnedHandle
	asked func()
}

func (h *idleOwnedHandle) IdleReport(processhost.Binding, int) (processhost.IdleReport, error) {
	return processhost.IdleReport{IdleSince: time.Now().Add(-time.Hour)}, nil
}

func (h *idleOwnedHandle) StopIfIdle(b processhost.Binding, _ int, _ time.Duration) (processhost.IdleReport, bool, error) {
	h.asked()
	return processhost.IdleReport{}, true, h.Stop(b)
}

// One sleep of an owned generation, from the idle watch through the owned Wait,
// leaves one automatic line for that generation. A generation whose Wait was
// not recorded leaves none.
func TestIdleSleepOfAnOwnedGenerationRecordsItsStop(t *testing.T) {
	for _, recorded := range []bool{true, false} {
		t.Run(fmt.Sprintf("wait recorded %t", recorded), func(t *testing.T) {
			f := newIdleSleepFixture(t)
			f.set(5 * time.Minute)
			store, b := sessionBindingFixture(t, aiModeClaude)
			if _, _, err := store.UpdateConvergent(func(reg *coremetadata.Registry) error {
				agent, _ := reg.Agent(b.Agent)
				agent.Status.SessionRef = &coremetadata.AgentSessionRef{Provider: aiModeClaude, ObservedAt: f.now,
					Claude: &coremetadata.ClaudeSessionRef{SessionID: "session", TranscriptPath: f.transcript}}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			f.sleeper.agents.loadRegistry = store.LoadReadOnly
			f.sleeper.agents.store = &resourceStore{stateDir: func() (string, error) { return dir, nil }}
			handle := &idleOwnedHandle{triggerOwnedHandle: &triggerOwnedHandle{
				ready:   processhost.Snapshot{Binding: b, Provider: aiModeClaude, State: "ready", Session: "session", Connection: b.Operation},
				stopped: make(chan struct{}), observed: make(chan struct{})}, asked: func() {}}
			if !recorded {
				// The Registry gives the Pane to another generation, so the
				// Wait of this one is refused.
				handle.asked = func() {
					if _, _, err := store.UpdateConvergent(func(reg *coremetadata.Registry) error {
						pane, _ := reg.Pane(b.Pane)
						pane.Status.ProcessSession.Binding.Generation = "generation-after"
						return nil
					}); err != nil {
						t.Error(err)
					}
				}
			}
			owner := &processAgentCreateResult{Binding: b, Handle: handle, Provider: aiModeClaude, registryPath: store.Path()}
			wait, _ := ownedWaitForGenerationTest(t, owner)
			ctx, end := context.WithTimeout(f.sleeper.withContext(processOwnerLifetime{}.withContext(context.Background())), 30*time.Second)
			defer end()
			// The first round is due at once. A watch that did not stop there
			// waits for the end of ctx.
			first := make(chan time.Time, 1)
			first <- f.now
			f.sleeper.after = func(time.Duration) <-chan time.Time { return first }
			asleep, err := wait.runGeneration(ctx, end, nil, io.Discard)
			if owner.waitRecorded != recorded || (asleep != nil) != recorded || (err == nil) != recorded {
				t.Fatalf("waitRecorded = %t asleep = %t err = %v", owner.waitRecorded, asleep != nil, err)
			}
			if asleep != nil {
				asleep.release()
			}
			lines := readLifecycleCLILines(t, filepath.Join(dir, "agent-lifecycle-records.jsonl"))
			if !recorded {
				if len(lines) != 0 {
					t.Fatalf("recorded an unconfirmed stop: %+v", lines)
				}
				return
			}
			if len(lines) != 1 {
				t.Fatalf("lines = %+v", lines)
			}
			if line := lines[0]; line.Phase != "settled" || line.Operation != "stop" || line.Via != "automatic" || line.Result != "succeeded" ||
				line.Agent.UID != b.Agent || line.Before.PaneUID != b.Pane || line.Before.Generation != b.Generation {
				t.Fatalf("line = %+v", line)
			}
		})
	}
}
