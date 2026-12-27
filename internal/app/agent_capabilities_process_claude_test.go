package app

import (
	"bytes"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/services/agentcatalog"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// TestAgentCapabilitiesProcessClaudeFollowsItsLiveHost reads one real process
// Claude host twice: while it answers and after it is gone. The Registry given
// to both reads is the same one, so only the live host changes the answer. The
// CLI and the SDK probes must agree, because both answer the same question.
func TestAgentCapabilitiesProcessClaudeFollowsItsLiveHost(t *testing.T) {
	f := newProcessClaudeFixture(t, processClaudeLeaseReadyProvider)
	f.proof(t, func() bool { return processClaudeLeaseHookWaitComplete(f.root) })
	registry, err := f.store.LoadDegradedReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, ok := registry.Agent(f.binding.Agent)
	if !ok {
		t.Fatal("fixture Agent missing")
	}
	probes := map[string]agentcatalog.Probes{"cli": capabilityProbes(), "sdk": agentcatalog.DefaultProbes()}
	check := func(t *testing.T, want bool) {
		t.Helper()
		for name, probe := range probes {
			projection := probe.Project(registry, *agent, aiprovider.Claude, f.path)
			coordination := projection.Runtime.Coordination
			if coordination == nil || coordination.Eligible != want {
				t.Errorf("%s coordination = %#v, want eligible=%t", name, coordination, want)
				continue
			}
			if want != (coordination.Recovery == "") {
				t.Errorf("%s recovery with eligible=%t: %q", name, want, coordination.Recovery)
			}
			assertNoReplyOnlyRestart(t, coordination.Recovery)
			messages := 0
			for _, entry := range projection.Capabilities {
				if entry.Action != "message.send" && entry.Action != "message.status" {
					continue
				}
				messages++
				if entry.Available == nil || *entry.Available != want {
					t.Errorf("%s %s = %#v, want available=%t", name, entry.Action, entry, want)
				}
			}
			if messages != 2 {
				t.Errorf("%s projected %d message actions", name, messages)
			}
		}
	}
	check(t, true)
	if t.Failed() {
		return
	}
	if err := f.handle.Stop(f.binding); err != nil {
		t.Fatal(err)
	}
	check(t, false)
}

// assertNoReplyOnlyRestart holds every recovery to the decision that the
// reply-only mode is not something to restart a session for.
func assertNoReplyOnlyRestart(t *testing.T, recovery string) {
	t.Helper()
	for _, refused := range []string{"--dialogue-reply-only", "let the existing Claude session exit"} {
		if strings.Contains(recovery, refused) {
			t.Errorf("recovery names %q: %q", refused, recovery)
		}
	}
}

// TestAgentCapabilitiesStoppedClaudeNamesResumeAndNoReplyOnlyRestart covers the
// route reasons that are not a missing registration.
func TestAgentCapabilitiesStoppedClaudeNamesResumeAndNoReplyOnlyRestart(t *testing.T) {
	registry, agent := claudeShapeFixture(t, true, true, false)
	stored, _ := registry.Agent(agent.Metadata.UID)
	stored.Status.Phase = coremetadata.PhaseOffline
	stored.Status.SessionRef = &coremetadata.AgentSessionRef{Provider: aiModeClaude, Claude: &coremetadata.ClaudeSessionRef{SessionID: "claude-session"}}
	projection := projectClaudeCoordinationEligibilityAt(registry, *stored, "/nonexistent/registry.json")
	if projection.Eligible || !strings.Contains(projection.Recovery, "projmux agent resume uid:"+agent.Metadata.UID+" continues") {
		t.Fatalf("stopped Agent projection = %#v", projection)
	}
	assertNoReplyOnlyRestart(t, projection.Recovery)

	stored.Status.Phase = coremetadata.PhaseRunning
	pane, _ := registry.Pane(stored.Status.PaneRef)
	pane.Status.Activation.RuntimeID = ""
	projection = projectClaudeCoordinationEligibilityAt(registry, *stored, "/nonexistent/registry.json")
	if projection.Eligible || projection.Recovery == "" || strings.Contains(projection.Recovery, "agent resume") {
		t.Fatalf("Running Agent with an incomplete tmux activation = %#v", projection)
	}
	assertNoReplyOnlyRestart(t, projection.Recovery)
}

// TestAgentCapabilitiesLostProcessClaudeNamesCommandsItsRecordAdmits follows
// one lost process Claude through its own advice: mark-offline runs exactly
// when it is named, and the resume it names afterwards carries the prompt that
// process Claude requires. SessionRef stays empty throughout, because the
// conversation of a process Agent is in its Pane's process session.
func TestAgentCapabilitiesLostProcessClaudeNamesCommandsItsRecordAdmits(t *testing.T) {
	for _, recorded := range []bool{true, false} {
		store, b, _ := hostLostStore(t, aiModeClaude)
		if !recorded {
			if _, _, err := store.UpdateConvergent(func(reg *coremetadata.Registry) error {
				pane, _ := reg.Pane(b.Pane)
				pane.Status.ProcessSession.SessionID = ""
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		recovery := func() string {
			registry, err := store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			agent, _ := registry.Agent(b.Agent)
			if agent.Status.SessionRef != nil {
				t.Fatal("fixture recorded a SessionRef")
			}
			projection := projectClaudeCoordinationEligibilityAt(registry, *agent, store.Path())
			if projection.Eligible {
				t.Fatalf("lost host is eligible: %#v", projection)
			}
			assertNoReplyOnlyRestart(t, projection.Recovery)
			return projection.Recovery
		}
		resume := "projmux agent resume uid:" + b.Agent + " -- <prompt>"
		lost := recovery()
		if named := strings.Contains(lost, "agent mark-offline") && strings.Contains(lost, resume); named != recorded || recorded == strings.Contains(lost, "replacement Agent") {
			t.Fatalf("recorded=%t lost recovery: %q", recorded, lost)
		}
		var stdout, stderr bytes.Buffer
		err := markOfflineCommand(store, localipc.Process).Run([]string{"mark-offline", "uid:" + b.Agent}, &stdout, &stderr)
		if (err == nil) != recorded {
			t.Fatalf("recorded=%t mark-offline: %v", recorded, err)
		}
		if !recorded {
			// The owner sweep makes it Offline without a conversation.
			if _, _, err := store.UpdateConvergent(func(reg *coremetadata.Registry) error {
				pane, _ := reg.Pane(b.Pane)
				return (coremetadata.Mutator{}).RetireLostProcessHost(reg, *pane.Status.Activation.Process)
			}); err != nil {
				t.Fatal(err)
			}
		}
		stopped := recovery()
		if strings.Contains(stopped, resume) != recorded || strings.Contains(stopped, "replacement Agent") == recorded {
			t.Fatalf("recorded=%t stopped recovery: %q", recorded, stopped)
		}
	}
}

// TestAgentCapabilitiesDeletedProcessPaneKeepsProcessResume covers a process
// Claude whose Pane row was deleted: resume restores that row and still needs a
// prompt, so the advice must not fall back to the tmux spelling.
func TestAgentCapabilitiesDeletedProcessPaneKeepsProcessResume(t *testing.T) {
	_, store := retiredPanelessRegistry(t)
	registry, err := store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := registry.Agent("agent-01")
	agent.Spec.Provider = aiModeClaude
	agent.Status.SessionRef = &coremetadata.AgentSessionRef{Provider: aiModeClaude, ObservedAt: agent.Status.LastTermination.ObservedAt, Claude: &coremetadata.ClaudeSessionRef{SessionID: "session"}}
	if _, state := (&agentCommand{messagePaths: agentMessagePaths{registryPath: store.Path()}}).deletedProcessPane(registry, "agent-01"); state != mutationruntime.DeletedProcessPaneRestorable {
		t.Fatalf("fixture: state = %v", state)
	}
	recovery := projectClaudeCoordinationEligibilityAt(registry, *agent, store.Path()).Recovery
	if !strings.Contains(recovery, "projmux agent resume uid:agent-01 -- <prompt>") {
		t.Fatalf("restorable process Pane recovery: %q", recovery)
	}

	// With only the deletion record left, resume refuses to start it in tmux.
	agent.Status.LastTermination = nil
	if agent.Metadata.Annotations[coremetadata.AnnotationAgentProcessPane] == "" {
		t.Fatal("fixture: no deletion record")
	}
	recovery = projectClaudeCoordinationEligibilityAt(registry, *agent, store.Path()).Recovery
	if !strings.Contains(recovery, "projmux agent resume uid:agent-01 --dry-run") {
		t.Fatalf("unproven process Pane recovery: %q", recovery)
	}
}
