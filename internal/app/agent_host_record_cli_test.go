package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	metadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// retiredHeadlessAgent creates a headless Agent, ends its owner with a
// recorded Wait and deletes its Pane row, the state that used to be read as a
// tmux Agent.
func retiredHeadlessAgent(t *testing.T, ctx context.Context, f processCreateCLI, provider string) (string, coremetadata.ProcessSessionRecord) {
	t.Helper()
	if os.Getenv("PMX_TEST_CLI") == "" {
		t.Skip("run through make test-process-host-cli")
	}
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first dialogue"))
	awaitDetachedInitialConversation(t, ctx, f, first.ref)
	first.shutdown(t)
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	cleanupDetachedResume(t, f, first.ref)
	detachedResumeCLI(t, ctx, f, "delete", "pane", "uid:"+old.Binding.PaneUID, "--yes")
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Pane(old.Binding.PaneUID); ok {
		t.Fatal("fixture: the headless Pane row was not deleted")
	}
	return first.ref, old
}

func registryBytes(t *testing.T, f processCreateCLI) []byte {
	t.Helper()
	raw, err := os.ReadFile(f.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertResumedHeadless(t *testing.T, ctx context.Context, f processCreateCLI, ref string, old coremetadata.ProcessSessionRecord) {
	t.Helper()
	next := awaitProcessResumeRecord(t, ctx, f, ref, func(r *coremetadata.ProcessSessionRecord) bool {
		return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != ""
	})
	if next.Binding.AgentUID != old.Binding.AgentUID || next.Binding.PaneUID != old.Binding.PaneUID || next.SessionID != old.SessionID || next.ThreadID != old.ThreadID {
		t.Fatalf("restored conversation replaced: %+v, want %+v", next, old)
	}
	reg, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	pane, ok := reg.Pane(next.Binding.PaneUID)
	if !ok || pane.Spec.Runtime.EffectiveKind() != coremetadata.RuntimeProcess || len(reg.PanesOf(next.Binding.AgentUID)) != 1 {
		t.Fatalf("Agent does not hold exactly one process Pane: %+v", reg.PanesOf(next.Binding.AgentUID))
	}
}

func TestDeletedProcessPaneResumesHeadlessActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		for _, form := range []string{"resume-detach", "resume-foreground", "resume-wait-for-peer", "relaunch-detach"} {
			t.Run(provider+"/"+form, func(t *testing.T) {
				f := deferredResumeCLIFixture(t, provider)
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				ref, old := retiredHeadlessAgent(t, ctx, f, provider)

				// Reads and previews leave the Registry byte for byte as it is.
				before := registryBytes(t, f)
				preview, _ := detachedResumeCLISplit(t, ctx, f, "agent", "resume", ref, "--dry-run", "-o", "json")
				if !strings.Contains(preview, `"resumable": true`) && !strings.Contains(preview, `"resumable":true`) {
					t.Fatalf("resume preview: %s", preview)
				}
				detachedResumeCLI(t, ctx, f, "agent", "relaunch", ref, "--dry-run")
				detachedResumeCLI(t, ctx, f, "describe", "agent", ref)
				detachedResumeCLI(t, ctx, f, "get", "agents", "-o", "json", "--all-projects")
				if !bytes.Equal(before, registryBytes(t, f)) {
					t.Fatal("a read or a preview wrote the Registry")
				}

				args := []string{"agent", "resume", ref}
				var prompt []string
				if provider == aiModeClaude {
					prompt = []string{"--", "continue dialogue"}
				}
				switch form {
				case "resume-detach":
					detachedResumeCLI(t, ctx, f, append(append(args, "--detach"), prompt...)...)
					assertResumedHeadless(t, ctx, f, ref, old)
				case "resume-foreground":
					second := startResumeCLIInvocation(t, ctx, f, append(args, prompt...))
					assertResumedHeadless(t, ctx, f, ref, old)
					second.shutdown(t)
				case "resume-wait-for-peer":
					detachedResumeCLI(t, ctx, f, append(args, "--wait-for-peer", "--detach")...)
					reg, err := f.store.LoadReadOnly()
					if err != nil {
						t.Fatal(err)
					}
					pane, ok := reg.Pane(old.Binding.PaneUID)
					if !ok || pane.Spec.Runtime.EffectiveKind() != coremetadata.RuntimeProcess {
						t.Fatal("waiting claim holds no process Pane")
					}
				case "relaunch-detach":
					relaunch := []string{"agent", "relaunch", ref, "--detach"}
					detachedResumeCLI(t, ctx, f, append(relaunch, prompt...)...)
					if provider == aiModeClaude {
						assertResumedHeadless(t, ctx, f, ref, old)
					} else {
						// A promptless Codex relaunch reattaches its thread.
						reg, err := f.store.LoadReadOnly()
						if err != nil {
							t.Fatal(err)
						}
						pane, ok := reg.Pane(old.Binding.PaneUID)
						if !ok || pane.Spec.Runtime.EffectiveKind() != coremetadata.RuntimeProcess {
							t.Fatal("relaunch left no process Pane")
						}
					}
				}
			})
		}
	}
}

func processRetirementDirectory(registryPath string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(registryPath)), "process-retirements")
}

// Without the retirement witness nothing proves the deleted headless Pane, and
// the deletion record alone never lets the Agent start in tmux.
func TestDeletedProcessPaneWithoutWitnessRefusesActualCLI(t *testing.T) {
	f := deferredResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	ref, old := retiredHeadlessAgent(t, ctx, f, aiModeClaude)
	if err := os.RemoveAll(processRetirementDirectory(f.store.Path())); err != nil {
		t.Fatal(err)
	}
	before := registryBytes(t, f)
	for _, args := range [][]string{
		{"agent", "resume", ref, "--", "continue"},
		{"agent", "resume", ref, "--detach", "--", "continue"},
		{"agent", "resume", ref, "--wait-for-peer", "--detach"},
		{"agent", "relaunch", ref},
		{"agent", "relaunch", ref, "--detach"},
		{"agent", "relaunch", ref, "--dry-run"},
	} {
		out, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
		if err == nil || !bytes.Contains(out, []byte("process-resume-not-resumable")) {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	if !bytes.Equal(before, registryBytes(t, f)) {
		t.Fatal("a refusal wrote the Registry for", old.Binding.PaneUID)
	}
	// The command the refusal names is one that plans.
	out, err := exec.CommandContext(ctx, f.binary, "agent", "relaunch", ref, "--host", "tmux", "--dry-run").CombinedOutput()
	if err != nil || !bytes.Equal(before, registryBytes(t, f)) {
		t.Fatalf("the named tmux move does not plan: %v %s", err, out)
	}
}

// What a resume or relaunch refuses from its arguments and plan is refused
// before the deleted Pane row is written back.
func TestDeletedProcessPaneArgumentRefusalsWriteNothingActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := deferredResumeCLIFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			ref, _ := retiredHeadlessAgent(t, ctx, f, provider)
			before := registryBytes(t, f)
			for _, args := range [][]string{
				{"agent", "resume", ref, "--detach", "--effort", "bogus", "--", "continue"},
				{"agent", "resume", ref, "--detach", "--model", " ", "--", "continue"},
				{"agent", "relaunch", ref, "--detach", "--effort", "bogus"},
				{"agent", "relaunch", ref, "--detach", "--model", " "},
				{"agent", "relaunch", ref, "--detach", "--socket", "projmux"},
				{"agent", "relaunch", ref, "--detach", "--profile", "no-such-profile"},
			} {
				if out, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput(); err == nil {
					t.Fatalf("%v was accepted: %s", args, out)
				}
				if !bytes.Equal(before, registryBytes(t, f)) {
					t.Fatalf("%v wrote the Registry before refusing", args)
				}
			}
		})
	}
}

// The SDK resumes and relaunches an Agent whose process Pane row was deleted on
// the process host, under the same Pane uid, as it does with the row present.
func TestSDKDeletedProcessPaneResumesAndRelaunchesHeadlessActualCLI(t *testing.T) {
	if os.Getenv("PMX_TEST_CLI") == "" {
		t.Skip("run through make test-process-host-cli")
	}
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		for _, form := range []string{"ResumeAgent", "RelaunchAgent"} {
			t.Run(provider+"/"+form, func(t *testing.T) {
				f := deferredResumeCLIFixture(t, provider)
				paths := config.Paths{ConfigDir: filepath.Join(f.root, "sdk", "settings"), StateDir: filepath.Join(f.root, "sdk", "records")}
				seed, err := f.store.LoadReadOnly()
				if err != nil {
					t.Fatal(err)
				}
				storage := metadata.NewStore(metadata.PathFor(paths.StateDir))
				if _, err = storage.Update(func(r *coremetadata.Registry) error { *r = seed.Clone(); return nil }); err != nil {
					t.Fatal(err)
				}
				client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				created, err := client.CreateAgent(ctx, core.CreateAgentRequest{Project: "uid:" + f.project, Window: "uid:" + f.window, Provider: provider, Profile: "none", Model: "stub-model", Effort: "low", Host: "process", Detach: true, Payload: []string{"first dialogue"}})
				if err != nil {
					t.Fatal(err)
				}
				agentUID, paneUID := created.Agent.Metadata.UID, created.Binding.PaneUID
				ref := "uid:" + agentUID
				t.Cleanup(func() {
					clean, done := context.WithTimeout(context.Background(), 15*time.Second)
					defer done()
					if _, err := client.StopAgent(clean, core.StopAgentRequest{Ref: ref}); err != nil {
						_ = os.WriteFile(filepath.Join(f.root, firstInputCleanupPending), []byte("SDK deleted-Pane cleanup unconfirmed"), 0600)
						t.Error(err)
					}
				})
				// Stop only a conversation the provider has confirmed.
				for {
					reg, err := storage.LoadReadOnly()
					if err != nil {
						t.Fatal(err)
					}
					agent, _ := reg.Agent(agentUID)
					pane, _ := reg.Pane(paneUID)
					if s := pane.Status.ProcessSession; agent.Status.SessionRef != nil && s != nil && s.ConnectionID != "" && s.TurnID == "" {
						break
					}
					select {
					case <-ctx.Done():
						t.Fatal("initial conversation was not confirmed")
					case <-time.After(10 * time.Millisecond):
					}
				}
				if _, err := client.StopAgent(ctx, core.StopAgentRequest{Ref: ref, Binding: created.Binding}); err != nil {
					t.Fatal(err)
				}
				if _, err := storage.Update(func(r *coremetadata.Registry) error { return metadata.DefaultMutator().DeletePane(r, paneUID) }); err != nil {
					t.Fatal(err)
				}
				prompt := ""
				if provider == aiModeClaude {
					prompt = "continue"
					// A refusal the arguments decide leaves the Registry untouched.
					before, err := os.ReadFile(storage.Path())
					if err != nil {
						t.Fatal(err)
					}
					_, refused := client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: ref, Detach: true})
					after, err := os.ReadFile(storage.Path())
					if refused == nil || err != nil || !bytes.Equal(before, after) {
						t.Fatalf("promptless resume = %v, %v", refused, err)
					}
				}
				before, err := os.ReadFile(storage.Path())
				if err != nil {
					t.Fatal(err)
				}
				missing := "no-such-profile"
				for _, refuse := range []func() error{
					func() error {
						_, err := client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: ref, Detach: true, Prompt: prompt, Effort: "bogus"})
						return err
					},
					func() error {
						_, err := client.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: ref, Detach: true, Prompt: prompt, Effort: "bogus"})
						return err
					},
					func() error {
						_, err := client.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: ref, Detach: true, Prompt: prompt, Profile: &missing})
						return err
					},
				} {
					refused := refuse()
					after, err := os.ReadFile(storage.Path())
					if refused == nil || err != nil || !bytes.Equal(before, after) {
						t.Fatalf("refused request wrote the Registry or passed: %v, %v", refused, err)
					}
					// A refused preview leaves no owner to wait out.
					if strings.Contains(refused.Error(), "cleanup-unconfirmed") {
						t.Fatalf("refusal reports an unconfirmed cleanup: %v", refused)
					}
				}
				if form == "ResumeAgent" {
					_, err = client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: ref, Detach: true, Prompt: prompt})
				} else {
					_, err = client.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: ref, Detach: true, Prompt: prompt})
				}
				if err != nil {
					t.Fatal(err)
				}
				reg, err := storage.LoadReadOnly()
				if err != nil {
					t.Fatal(err)
				}
				panes := reg.PanesOf(agentUID)
				if len(panes) != 1 || panes[0].Metadata.UID != paneUID || panes[0].Spec.Runtime.EffectiveKind() != coremetadata.RuntimeProcess ||
					panes[0].Status.ProcessSession.Binding.Generation == created.Binding.Generation {
					t.Fatalf("panes after %s = %+v", form, panes)
				}
			})
		}
	}
}
