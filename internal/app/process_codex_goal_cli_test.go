package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
)

// processGoalWire lists the fixture provider's goal writes and operator inputs
// in wire order. A get is listed too, so "no goal request" is observable.
func processGoalWire(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for line := range bytes.SplitSeq(raw, []byte("\n")) {
		var message struct {
			Method string
			Params struct {
				Objective, Status, Origin string
				Input                     []struct{ Text string }
			}
		}
		if json.Unmarshal(line, &message) != nil {
			continue
		}
		switch p := message.Params; message.Method {
		case "turn/start", "turn/steer":
			seen = append(seen, "input "+p.Input[0].Text)
		case "thread/goal/get":
			seen = append(seen, "get")
		case "thread/goal/set":
			seen = append(seen, strings.TrimSpace("set "+p.Status+" "+p.Origin+" "+p.Objective))
		}
	}
	return seen
}

// A provider that never answers goal requests must not cost the next input its
// result: the second one waits in the owner's queue while its caller's deadline
// is already running.
func TestProcessCodexGoalQueuedInputsOnSilentGoalsActualCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	f := deferredResumeCLIFixture(t, aiModeCodex)
	provider := filepath.Join(f.root, "codex-provider.py")
	raw, err := os.ReadFile(provider)
	if err != nil {
		t.Fatal(err)
	}
	script := patchFixture(t, string(raw), "elif method.startswith('thread/goal/'):", "elif method.startswith('thread/goal/'):\n  continue")
	if err = os.WriteFile(provider, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", "codex", "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "hello"))
	awaitDetachedInitialConversation(t, ctx, f, first.ref)
	cleanupDetachedResume(t, f, first.ref)

	send := func(text string) <-chan error {
		done := make(chan error, 1)
		go func() {
			out, err := exec.CommandContext(ctx, f.binary, "agent", "turn", "start", first.ref, "--", "/goal "+text).CombinedOutput()
			if err != nil {
				err = fmt.Errorf("%w: %s", err, out)
			}
			done <- err
		}()
		return done
	}
	one := send("first")
	// input hello, input /goal first, and its unanswered set.
	processCLIUntil(t, ctx, func() bool { return len(processGoalWire(t, f.trace)) >= 3 })
	two := send("second")
	if err := <-one; err != nil {
		t.Fatalf("first input: %v", err)
	}
	if err := <-two; err != nil {
		t.Fatalf("second input: %v", err)
	}

	log := diagnostics.NewStore(filepath.Join(filepath.Dir(filepath.Dir(f.store.Path())), diagnostics.LogDirName, diagnostics.LogFileName))
	processCLIUntil(t, ctx, func() bool {
		events, err := log.Read()
		if err != nil {
			t.Fatal(err)
		}
		unanswered := 0
		for _, event := range events {
			if event.Event == "agent.goal" && event.Code == "goal.register.no-reply" {
				unanswered++
			}
		}
		return unanswered == 2
	})
	var inputs []string
	for _, row := range processGoalWire(t, f.trace) {
		if strings.HasPrefix(row, "input ") {
			inputs = append(inputs, row)
		}
	}
	if want := []string{"input hello", "input /goal first", "input /goal second"}; !slices.Equal(inputs, want) {
		t.Fatalf("inputs: %q, want %q", inputs, want)
	}
	first.shutdown(t)
}

func TestProcessCodexGoalActualCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	f := deferredResumeCLIFixture(t, aiModeCodex)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", "codex", "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "/goal keep going"))
	awaitDetachedInitialConversation(t, ctx, f, first.ref)
	cleanupDetachedResume(t, f, first.ref)
	ref := first.ref

	seen := 0
	// step runs one command and compares the goal wire it added.
	step := func(want []string, args ...string) {
		t.Helper()
		if len(args) > 0 {
			detachedResumeCLI(t, ctx, f, args...)
		}
		var got []string
		processCLIUntil(t, ctx, func() bool {
			got = processGoalWire(t, f.trace)[seen:]
			return len(got) >= len(want)
		})
		awaitProcessResumeRecord(t, ctx, f, ref, func(r *coremetadata.ProcessSessionRecord) bool {
			// A held turn stays open and an interrupt names it from this record;
			// every other turn has completed.
			return (r.TurnID != "") == slices.Contains(args, "hold")
		})
		got = processGoalWire(t, f.trace)[seen:]
		if !slices.Equal(got, want) {
			t.Fatalf("%q goal wire: %q, want %q", args, got, want)
		}
		seen += len(got)
	}
	resumed := func(want []string, args ...string) {
		t.Helper()
		before, err := f.store.LoadReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		agent, _ := before.Agent(strings.TrimPrefix(ref, "uid:"))
		pane, _ := before.Pane(agent.Status.PaneRef)
		generation := pane.Status.ProcessSession.Binding.Generation
		detachedResumeCLI(t, ctx, f, args...)
		awaitProcessResumeRecord(t, ctx, f, ref, func(r *coremetadata.ProcessSessionRecord) bool {
			return r.Binding.Generation != generation && r.ConnectionID != ""
		})
		step(want)
	}

	step([]string{"input /goal keep going", "set active user keep going"})
	step([]string{"get", "set paused automatic"}, "agent", "stop", ref)
	first.shutdown(t)
	// Opening it again neither asks the model nor turns the goal back on.
	resumed(nil, "agent", "resume", ref, "--detach")
	step([]string{"input /goal again", "set active user again"}, "agent", "turn", "start", ref, "--", "/goal again")
	step([]string{"input /goal delivered", "set active user delivered"}, "agent", "turn", "deliver", ref, "--", "/goal delivered")
	// A relaunch keeps the goal: no goal request at all.
	resumed(nil, "agent", "relaunch", ref, "--detach", "--yes")
	step([]string{"input hold"}, "agent", "turn", "start", ref, "--", "hold")
	step([]string{"get", "set paused automatic"}, "agent", "turn", "interrupt", ref)
	// A paused goal is left alone by a stop.
	step([]string{"get"}, "agent", "stop", ref)
	resumed([]string{"input /goal resumed", "set active user resumed"}, "agent", "resume", ref, "--detach", "--", "/goal resumed")
	// A delete stops the provider without touching its goal.
	detachedResumeCLI(t, ctx, f, "delete", "agent", ref, "--yes")
	if got := processGoalWire(t, f.trace)[seen:]; len(got) != 0 {
		t.Fatalf("delete goal wire: %q", got)
	}

	events, err := diagnostics.NewStore(filepath.Join(filepath.Dir(filepath.Dir(f.store.Path())), diagnostics.LogDirName, diagnostics.LogFileName)).Read()
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Event == "agent.goal" {
			t.Fatalf("unexpected goal notice: %+v", event)
		}
	}
}
