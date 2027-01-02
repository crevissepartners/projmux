package app

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// A turn record written between the caller's read and the owner's does not make
// a confirmed relaunch of a busy Agent stale.
func TestSDKConfirmedRelaunchOutlivesTurnRecord(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	f := processResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--profile", "none", "--model", "stub-model", "--effort", "low", "--", "question"))
	defer first.shutdown(t)
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *m.ProcessSessionRecord) bool { return r.TurnID != "" && len(r.Pending) > 0 })
	cleanupDetachedResume(t, f, first.ref)
	gated, during := heldRelaunchOwner(t, ctx, f)
	c, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: f.root + "/config/projmux", StateDir: f.root + "/state/projmux", ProjmuxExecutable: gated})
	if err != nil {
		t.Fatal(err)
	}
	var result core.RelaunchAgentResult
	elapsed, err := during(func(reg *m.Registry) error {
		pane, ok := reg.Pane(old.Binding.PaneUID)
		if !ok {
			return errors.New("pane missing")
		}
		pane.Status.ProcessSession.TurnID, pane.Status.ProcessSession.Pending = "later-turn", nil
		return nil
	}, func() (err error) {
		result, err = c.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: first.ref, Detach: true, Confirm: true, Prompt: "continue"})
		return err
	})
	t.Logf("confirmed relaunch answered in %s: %v", elapsed, err)
	if err != nil {
		t.Fatal(err)
	}
	if result.Binding.PaneUID != old.Binding.PaneUID || result.Binding.Generation == old.Binding.Generation {
		t.Fatalf("relaunch did not start a new generation: %+v", result.Binding)
	}
}

// A relaunch refused for another reason while a turn is recorded has stopped
// nothing, so its refusal neither waits for the record to return to what the
// caller read nor calls the cleanup unconfirmed.
func TestSDKRefusedRelaunchOutlivesTurnRecord(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	f := processResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--profile", "none", "--model", "stub-model", "--effort", "low", "--", "question"))
	defer first.shutdown(t)
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *m.ProcessSessionRecord) bool { return r.TurnID != "" && len(r.Pending) > 0 })
	gated, during := heldRelaunchOwner(t, ctx, f)
	c, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: f.root + "/config/projmux", StateDir: f.root + "/state/projmux", ProjmuxExecutable: gated})
	if err != nil {
		t.Fatal(err)
	}
	missing := "missing-profile"
	elapsed, err := during(func(reg *m.Registry) error {
		pane, ok := reg.Pane(old.Binding.PaneUID)
		if !ok {
			return errors.New("pane missing")
		}
		pane.Status.ProcessSession.TurnID, pane.Status.ProcessSession.Pending = "later-turn", nil
		return nil
	}, func() error {
		_, err := c.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: first.ref, Detach: true, Confirm: true, Profile: &missing, Prompt: "continue"})
		return err
	})
	t.Logf("refused relaunch answered in %s: %v", elapsed, err)
	requireSDKCode(t, err, projmux.CodeRelaunchExecutionFailed, old.Binding.AgentUID)
	if !strings.Contains(err.Error(), missing) {
		t.Fatalf("refused for another reason than the profile: %v", err)
	}
	requirePromptRelaunchRefusal(t, elapsed, err)
	after := awaitProcessResumeRecord(t, ctx, f, first.ref, func(*m.ProcessSessionRecord) bool { return true })
	if after.Binding != old.Binding || after.TurnID != "later-turn" {
		t.Fatalf("refused relaunch changed the running Agent: %+v", after)
	}
}

func requirePromptRelaunchRefusal(t *testing.T, elapsed time.Duration, err error) {
	t.Helper()
	if elapsed > mutationruntime.ProcessAgentStopTimeout/2 || strings.Contains(err.Error(), "cleanup-unconfirmed") {
		t.Errorf("refusal waited %s for a turn record alone: %v", elapsed, err)
	}
}

// A turn can be recorded before the Agent's interaction says it is busy. A
// relaunch without confirmation that overlaps such a record stays refused and
// stops nothing.
func TestSDKUnconfirmedRelaunchStaysStaleOnTurnRecord(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	f := deferredResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--profile", "none", "--model", "stub-model", "--effort", "low", "--", "initial"))
	defer first.shutdown(t)
	awaitDetachedRelaunchInitialConversation(t, ctx, f, first.ref)
	uid := strings.TrimPrefix(first.ref, "uid:")
	// The fixture provider has no hooks, so the test records the idle Agent.
	if _, err := f.store.Update(func(reg *m.Registry) error {
		agent, ok := reg.Agent(uid)
		if !ok {
			return errors.New("agent missing")
		}
		agent.Status.Interaction = m.AgentInteraction{Kind: m.InteractionResponseComplete, ObservedAt: time.Now().UTC(), Source: string(m.InteractionSourceProviderHook)}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	read := func() (*m.Agent, *m.Pane) {
		t.Helper()
		reg, err := f.store.LoadReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		agent, _ := reg.Agent(uid)
		pane, _ := reg.Pane(agent.Status.PaneRef)
		return agent, pane
	}
	_, before := read()
	gated, during := heldRelaunchOwner(t, ctx, f)
	c, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: f.root + "/config/projmux", StateDir: f.root + "/state/projmux", ProjmuxExecutable: gated})
	if err != nil {
		t.Fatal(err)
	}
	elapsed, err := during(func(reg *m.Registry) error {
		pane, ok := reg.Pane(before.Metadata.UID)
		if !ok {
			return errors.New("pane missing")
		}
		pane.Status.ProcessSession.TurnID = "later-turn"
		return nil
	}, func() error {
		_, err := c.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: first.ref, Detach: true, Prompt: "unconfirmed"})
		return err
	})
	requireSDKCode(t, err, projmux.CodeRelaunchSourceStale, uid)
	requirePromptRelaunchRefusal(t, elapsed, err)
	agent, after := read()
	if kind := agent.EffectiveInteraction(time.Now()).Kind; kind != m.InteractionResponseComplete {
		t.Fatalf("interaction became %s, so the turn record alone was not tested", kind)
	}
	if !reflect.DeepEqual(before.Status.Activation, after.Status.Activation) || after.Status.LastTermination != nil {
		t.Fatal("unconfirmed relaunch stopped the running Agent")
	}
}
