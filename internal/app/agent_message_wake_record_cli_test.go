package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// assertMessageWakesRecorded requires one line for each of the wakes source
// caused by a message: no requested line, and nothing of the message.
func assertMessageWakesRecorded(t *testing.T, f processCreateCLI, target, source string, wakes int) {
	t.Helper()
	path := filepath.Join(filepath.Dir(filepath.Dir(f.store.Path())), "agent-lifecycle-records.jsonl")
	registry, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, found := registry.Agent(strings.TrimPrefix(target, "uid:"))
	sender, senderFound := registry.Agent(strings.TrimPrefix(source, "uid:"))
	if !found || !senderFound {
		t.Fatal("an Agent is gone")
	}
	var woken []lifecycleCLILine
	for _, line := range readLifecycleCLILines(t, path) {
		if line.Via == "message" {
			woken = append(woken, line)
		}
	}
	if len(woken) != wakes {
		t.Fatalf("message wakes = %+v, want %d", woken, wakes)
	}
	for _, line := range woken {
		if line.Phase != "settled" || line.Operation != "resume" || line.Result != "succeeded" || line.Reason != "" || line.OperationID == "" ||
			line.Agent.UID != agent.Metadata.UID || line.Agent.Name != agent.Metadata.Name ||
			line.Actor.AgentUID != sender.Metadata.UID || line.Actor.PaneUID != sender.Status.PaneRef || line.Actor.Basis != "message-source" ||
			line.After == nil || line.After.Generation == "" || line.After.Generation == line.Before.Generation || line.After.PaneUID != line.Before.PaneUID {
			t.Fatalf("message wake = %+v", line)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("wake up")) {
		t.Fatalf("the records hold the message: %s", raw)
	}
}

// messageWakeActors names the sender of each recorded message wake, in order.
func messageWakeActors(t *testing.T, f processCreateCLI) (actors []string) {
	t.Helper()
	for _, line := range readLifecycleCLILines(t, filepath.Join(filepath.Dir(filepath.Dir(f.store.Path())), "agent-lifecycle-records.jsonl")) {
		if line.Via == "message" {
			actors = append(actors, "uid:"+line.Actor.AgentUID)
		}
	}
	return actors
}

// An Agent that waits for a message names its sender once woken. The resume and
// the stop around the wake keep the lines they had.
func TestMessageWakeRecordsItsSenderCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
			defer cancel()
			args := []string{"--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low"}
			first := startResumeCLIInvocation(t, ctx, f, f.args(append(args, "--", "first dialogue")...))
			awaitDetachedInitialConversation(t, ctx, f, first.ref)
			first.shutdown(t)
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
			source := startResumeCLIInvocation(t, ctx, f, f.args(append(args, "--name", "source", "--", "source task")...))
			awaitDetachedInitialConversation(t, ctx, f, source.ref)
			cleanupDetachedResume(t, f, first.ref)
			detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--wait-for-peer", "--detach")
			detachedResumeCLI(t, ctx, f, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", "wake-sender", "--", "wake up")
			awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
				return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != ""
			})
			path := filepath.Join(filepath.Dir(filepath.Dir(f.store.Path())), "agent-lifecycle-records.jsonl")
			processCLIUntil(t, ctx, func() bool { return len(readLifecycleCLILines(t, path)) >= 3 })
			assertMessageWakesRecorded(t, f, first.ref, source.ref, 1)
			detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref, "--reason", "done")
			lines := readLifecycleCLILines(t, path)
			if len(lines) != 5 {
				t.Fatalf("lines = %+v", lines)
			}
			assertLifecyclePair(t, lines[:2], "resume", first.ref, "succeeded")
			assertLifecyclePair(t, lines[3:], "stop", first.ref, "succeeded")
		})
	}
}

// A message wake names the message it was given, operator input names no Agent,
// and a record that cannot be written costs one line.
func TestRecordMessageWakeActor(t *testing.T) {
	f := newHandoverFixture(t)
	f.woken()
	f.c.store = &resourceStore{}
	path := filepath.Join(filepath.Dir(bindDeletionRecords(t, f.c.store)), "agent-lifecycle-records.jsonl")
	origin, err := coremessage.OperatorOrigin("test-client")
	if err != nil {
		t.Fatal(err)
	}
	f.claim.recordMessageWake(f.first.Envelope, time.Now(), f.result)
	operator := f.first.Envelope
	operator.Origin, operator.Source = origin, coremessage.Route{}
	f.claim.recordMessageWake(operator, time.Now(), f.result)
	lines := readLifecycleCLILines(t, path)
	if len(lines) != 2 {
		t.Fatalf("lines = %+v", lines)
	}
	if got := lines[0]; got.Actor.AgentUID != f.first.Envelope.Source.AgentUID || got.Actor.Basis != "message-source" || got.Before.Generation != f.claim.record.Binding.Generation || got.After.Generation != "woken-generation" {
		t.Fatalf("Agent message = %+v", got)
	}
	if got := lines[1].Actor; got.AgentUID != "" || got.PaneUID != "" || got.Basis != "message-operator" {
		t.Fatalf("operator message = %+v", got)
	}
	var stderr strings.Builder
	f.claim.stderr = &stderr
	f.c.store.stateDir = func() (string, error) { return "", os.ErrPermission }
	f.claim.recordMessageWake(operator, time.Now(), f.result)
	if got := stderr.String(); got != "agent lifecycle not recorded: state-dir-unavailable\n" {
		t.Fatalf("stderr = %q", got)
	}
}

// A wake is recorded once its handover is done, and a handover that stops the
// provider again leaves no line.
func TestMessageWakeIsRecordedOnlyAfterItsHandover(t *testing.T) {
	for _, tc := range []struct {
		provider, step string
		lines          int
	}{
		{aiModeClaude, "", 1},
		{aiModeClaude, "deliver", 1},
		{aiModeClaude, "synchronization", 0},
		{aiModeCodex, "deliver", 0},
		{aiModeCodex, "synchronization", 0},
	} {
		t.Run(tc.provider+"/"+tc.step, func(t *testing.T) {
			t.Parallel()
			f := newHandoverFixture(t, tc.provider)
			f.woken()
			f.c.store = &resourceStore{}
			path := filepath.Join(filepath.Dir(bindDeletionRecords(t, f.c.store)), "agent-lifecycle-records.jsonl")
			if tc.step != "" {
				f.failAt(tc.step, os.ErrPermission)
			}
			if tc.provider != aiModeClaude {
				f.result.Handle = nil
			}
			_, err := f.claim.takeOver(context.Background(), &f.first, f.result)
			if lines := readLifecycleCLILines(t, path); len(lines) != tc.lines || (err == nil) != (tc.lines == 1) {
				t.Fatalf("lines = %+v err = %v", lines, err)
			}
		})
	}
}
