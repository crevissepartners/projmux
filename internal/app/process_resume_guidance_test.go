package app

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/agentguidance"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/projectlinks"
	"github.com/crevissepartners/projmux/internal/core/selector"
)

// TestProcessResumePassesCurrentGuidanceAndLinkRules: a process Claude resume
// passes and records the guidance and link rules as they are now, and keeps the
// recorded copy of a part it cannot read.
func TestProcessResumePassesCurrentGuidanceAndLinkRules(t *testing.T) {
	f := newAgentGuidanceCreate(t)
	project := linkRulesRegistryProject(t, f.store, f.alpha)
	guidanceStore := agentguidance.NewDefaultStore(f.paths)
	linksStore := projectlinks.NewDefaultStore(f.paths)
	guidance := func() []byte {
		t.Helper()
		current, err := guidanceStore.LoadProcess()
		if err != nil {
			t.Fatal(err)
		}
		return current.Text
	}
	rules := func(r projectlinks.Rules) []byte { return projectlinks.Render(r, projectlinks.ProjectOf(project)) }
	unreadable := func(path string) {
		t.Helper()
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	rulesPath, err := linksStore.Path(f.alpha)
	if err != nil {
		t.Fatal(err)
	}

	writeAgentGuidance(t, f.paths, []byte("Old guidance\n"))
	writeLinkRules(t, f.paths, f.alpha, linkRulesAlpha)
	oldGuidance, oldRules := guidance(), rules(linkRulesAlpha)
	f.create.agents = f.planner
	plan := processAgentCreatePlan{project: project, workspace: coremetadata.AgentWorkspace{CWD: project.Spec.Root}}
	if err := f.create.prepareProcessCreateLaunch(&plan, aiModeClaude); err != nil {
		t.Fatal(err)
	}
	assertPromptContent(t, plan.command.Args, joinSystemPrompt(oldGuidance, oldRules))
	opts := processAgentCreateOptions{Project: selector.Ref{Kind: coremetadata.KindProject, UID: f.alpha}, Window: selector.Ref{Kind: coremetadata.KindWindow, UID: "win-alpha-review"}, Provider: aiModeClaude, Name: "guidance-process"}
	plan.window = mustFixtureWindow(t, f.store, "win-alpha-review")
	created, err := f.create.reserveProcessAgent(t.Context(), plan, opts, "operation", "generation")
	if err != nil {
		t.Fatal(err)
	}
	command, _, _, _ := newTestAgentResumeCommand(t, f.store, newFakeTmux())
	command.ai = f.planner
	command.resolveWorkspace = func(_ string, _ coremetadata.Registry, _ coremetadata.Project, _ string, cwd string, roots []string) (coremetadata.AgentWorkspace, error) {
		return coremetadata.AgentWorkspace{CWD: cwd, AdditionalWritableRoots: roots}, nil
	}
	// resume plans one resume of the recorded Agent, records it, and returns its
	// arguments and the annotations before and after.
	resume := func(t *testing.T) ([]string, agentSettingsLaunch, map[string]string, map[string]string) {
		t.Helper()
		agent, _ := f.store.registry.Agent(created.Binding.Agent)
		pane, _ := f.store.registry.Pane(created.Binding.Pane)
		before := maps.Clone(agent.Metadata.Annotations)
		launched, _, settings, err := command.planProcessResume(processResumeCandidate{Agent: agent.Clone(), Pane: pane.Clone(), Record: *pane.Status.ProcessSession.Clone()}, processAgentResumeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if err := settings.record(&f.store.registry, coremetadata.Mutator{}, agent.Metadata.UID); err != nil {
			t.Fatal(err)
		}
		agent, _ = f.store.registry.Agent(created.Binding.Agent)
		return launched.Args, settings, before, maps.Clone(agent.Metadata.Annotations)
	}
	reported := func(t *testing.T, settings agentSettingsLaunch, annotations map[string]string, guidance, links string) {
		t.Helper()
		application := processAgentSettingsApplication(aiModeClaude, settings, plan.command, annotations)
		for setting, want := range map[string]string{"agent-guidance": guidance, "link-rules": links} {
			if e := lifecycleEntry(t, application, setting); e.Status != want {
				t.Fatalf("%s reported %q, want %q", setting, e.Status, want)
			}
		}
	}

	t.Run("unchanged", func(t *testing.T) {
		args, settings, before, after := resume(t)
		assertPromptContent(t, args, joinSystemPrompt(oldGuidance, oldRules))
		if slices.Contains(args, "--system-prompt-snapshot") || !maps.Equal(before, after) {
			t.Fatalf("unchanged parts changed the launch: %q %v", args, after)
		}
		reported(t, settings, before, "delivered", "delivered")
	})

	writeAgentGuidance(t, f.paths, []byte("New guidance\n"))
	writeLinkRules(t, f.paths, f.alpha, linkRulesBeta)
	newGuidance, newRules := guidance(), rules(linkRulesBeta)
	t.Run("changed", func(t *testing.T) {
		args, settings, before, after := resume(t)
		assertPromptContent(t, args, joinSystemPrompt(newGuidance, newRules))
		if i := slices.Index(args, "--system-prompt-snapshot"); i < 0 || args[i+1] != "off" {
			t.Fatalf("changed parts did not turn the snapshot off: %q", args)
		}
		if after[coremetadata.AnnotationAgentGuidanceDigest] != agentguidance.Digest(newGuidance) ||
			after[coremetadata.AnnotationAgentProjectLinkRulesDigest] != projectlinks.Digest(newRules) ||
			after[coremetadata.AnnotationAgentSystemPromptSnapshot] != coremetadata.SystemPromptSnapshotOff {
			t.Fatalf("recorded %v", after)
		}
		reported(t, settings, before, "delivered", "delivered")
	})

	writeAgentGuidance(t, f.paths, []byte("Newest guidance\n"))
	newestGuidance := guidance()
	unreadable(rulesPath)
	t.Run("unreadable rules keep their recorded copy", func(t *testing.T) {
		args, settings, before, after := resume(t)
		assertPromptContent(t, args, joinSystemPrompt(newestGuidance, newRules))
		if after[coremetadata.AnnotationAgentProjectLinkRulesDigest] != projectlinks.Digest(newRules) || after[coremetadata.AnnotationAgentGuidanceDigest] != agentguidance.Digest(newestGuidance) {
			t.Fatalf("recorded %v", after)
		}
		reported(t, settings, before, "delivered", "preserved")
	})

	unreadable(guidanceStore.Path())
	t.Run("unreadable guidance keeps its recorded copy", func(t *testing.T) {
		args, settings, before, after := resume(t)
		assertPromptContent(t, args, joinSystemPrompt(newestGuidance, newRules))
		if !maps.Equal(before, after) {
			t.Fatalf("a failed read changed the record: %v", after)
		}
		reported(t, settings, before, "preserved", "preserved")
	})

	if err := os.RemoveAll(rulesPath); err != nil {
		t.Fatal(err)
	}
	t.Run("removed rules", func(t *testing.T) {
		args, _, _, after := resume(t)
		assertPromptContent(t, args, newestGuidance)
		if _, ok := after[coremetadata.AnnotationAgentProjectLinkRulesDigest]; ok {
			t.Fatalf("removed rules stayed recorded: %v", after)
		}
	})
}

func TestProcessResumeCurrentGuidanceAndLinkRulesActualCLI(t *testing.T) {
	f := processResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeClaude, "--profile", "none", "--", "first task"))
	awaitProcessConversationConfirmed(t, ctx, f, first.ref)
	first.shutdown(t)
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })

	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	writeAgentGuidance(t, paths, []byte("CHANGED-GUIDANCE\n"))
	writeLinkRules(t, paths, old.Binding.ProjectUID, linkRulesBeta)
	second := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", first.ref, "--", "second task"})
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
		return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != ""
	})
	awaitProcessConversationConfirmed(t, ctx, f, first.ref)
	second.shutdown(t)

	current, err := agentguidance.NewDefaultStore(paths).LoadProcess()
	if err != nil {
		t.Fatal(err)
	}
	reg := mustRegistry(t, f)
	project, ok := reg.Project(old.Binding.ProjectUID)
	if !ok {
		t.Fatal("missing Project")
	}
	raw, err := os.ReadFile(filepath.Join(f.root, "argv.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var argv []string
	for line := range bytes.SplitSeq(bytes.TrimSpace(raw), []byte("\n")) {
		if err := json.Unmarshal(line, &argv); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Contains(argv, "--resume") {
		t.Fatalf("last provider start was not a resume: %q", argv)
	}
	rendered := projectlinks.Render(linkRulesBeta, projectlinks.ProjectOf(*project))
	assertPromptContent(t, argv, joinSystemPrompt(current.Text, rendered))
	agent, _ := reg.Agent(old.Binding.AgentUID)
	if agent.Metadata.Annotations[coremetadata.AnnotationAgentGuidanceDigest] != agentguidance.Digest(current.Text) ||
		agent.Metadata.Annotations[coremetadata.AnnotationAgentProjectLinkRulesDigest] != projectlinks.Digest(rendered) {
		t.Fatalf("recorded %v", agent.Metadata.Annotations)
	}
}
