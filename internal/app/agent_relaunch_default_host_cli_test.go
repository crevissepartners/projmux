package app

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// With config agent-host=process, a relaunch without lifetime options returns
// and leaves the Agent running under its own owner. --detach=false, and the
// tmux default, keep the caller as the owner.
func TestRelaunchFollowsDefaultHostCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "initial"))
			defer first.shutdown(t)
			awaitDetachedRelaunchInitialConversation(t, ctx, f, first.ref)
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" })
			cleanupDetachedResume(t, f, first.ref)
			next := func() coremetadata.ProcessSessionRecord {
				t.Helper()
				record := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
					return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != ""
				})
				if record.Binding.AgentUID != old.Binding.AgentUID || record.Binding.PaneUID != old.Binding.PaneUID || processRelaunchConversation(&record) != processRelaunchConversation(&old) {
					t.Fatal("identity or conversation replaced")
				}
				return record
			}
			phase := func() coremetadata.AgentPhase {
				t.Helper()
				reg := mustRegistry(t, f)
				agent, _ := reg.Agent(strings.TrimPrefix(first.ref, "uid:"))
				return agent.Status.Phase
			}
			ownerMode := func() string {
				t.Helper()
				reg := mustRegistry(t, f)
				pane, _ := reg.Pane(old.Binding.PaneUID)
				view, ok := observeProcessHostOwner(reg, f.store.Path(), pane.Clone())
				if !ok {
					t.Fatal("no live owner")
				}
				return view.OwnerMode
			}

			detachedResumeCLI(t, ctx, f, "config", "agent-host", "--default", "process")
			// Nothing to change: the running provider is left alone.
			for _, flags := range [][]string{{"--dry-run"}, nil, {"--yes"}} {
				out := detachedResumeCLI(t, ctx, f, append([]string{"agent", "relaunch", first.ref}, flags...)...)
				current := awaitProcessResumeRecord(t, ctx, f, first.ref, func(*coremetadata.ProcessSessionRecord) bool { return true })
				if !bytes.Contains(out, []byte("unchanged")) || current.Binding != old.Binding || phase() != coremetadata.PhaseRunning {
					t.Fatalf("%v: unchanged relaunch replaced the provider: phase=%s %s", flags, phase(), out)
				}
			}
			// The command returns on its own; the Agent stays Running.
			out := detachedResumeCLI(t, ctx, f, "agent", "relaunch", first.ref, "--yes", "--", "continue")
			if !bytes.Contains(out, []byte("foreground=detached")) || bytes.Contains(out, []byte("foreground=owned")) {
				t.Fatal(string(out))
			}
			old = next()
			if phase() != coremetadata.PhaseRunning || ownerMode() != processHostOwnerDetached {
				t.Fatalf("phase=%s owner=%s", phase(), ownerMode())
			}

			foreground := func(flags ...string) {
				t.Helper()
				run, _ := startProcessRelaunchCLI(t, ctx, f, first.ref, append(flags, "--yes", "--", "continue")...)
				old = next()
				if ownerMode() == processHostOwnerDetached {
					t.Fatal("foreground relaunch was detached")
				}
				// The caller owns the Agent: closing stdin ends it.
				run.shutdown(t)
				if phase() == coremetadata.PhaseRunning {
					t.Fatal("foreground Agent outlived its caller")
				}
			}
			foreground("--detach=false")
			detachedResumeCLI(t, ctx, f, "config", "agent-host", "--default", "tmux")
			foreground()
		})
	}
}
