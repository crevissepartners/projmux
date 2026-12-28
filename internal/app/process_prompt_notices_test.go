package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/cli"
	"github.com/crevissepartners/projmux/internal/core/agentguidance"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/projectlinks"
	"github.com/crevissepartners/projmux/internal/core/selector"
)

// A notice names a file of the state directory below it only, and a stderr that
// takes no notice fails no start.
func TestProcessPromptNoticesHideTheStateDirectoryAndNeverFail(t *testing.T) {
	state := t.TempDir()
	digest := strings.Repeat("a", 64)
	_, rulesErr := projectlinks.NewSnapshotStore(state).RecordedSnapshotPath(digest)
	_, guidanceErr := agentguidance.NewStore(t.TempDir(), state).RecordedSnapshotPath(digest)
	if rulesErr == nil || guidanceErr == nil || !strings.Contains(rulesErr.Error(), state) || !strings.Contains(guidanceErr.Error(), state) {
		t.Fatalf("the fixture's failures name no state directory: %v, %v", rulesErr, guidanceErr)
	}
	links := projectLinksLaunch{active: true, unavailable: rulesErr}
	guidance := agentGuidanceLaunch{active: true, unavailable: guidanceErr, migrationNotice: "migrated"}
	notices := processPromptNotices("owned", links, guidance)
	if len(notices) != 2 {
		t.Fatalf("notices = %q", notices)
	}
	for i, want := range []string{
		strings.ReplaceAll(links.notice("owned"), state+"/", ""),
		strings.ReplaceAll(agentGuidanceLaunch{active: true, unavailable: guidanceErr}.notice("owned"), state+"/", ""),
	} {
		if notices[i] != want || strings.Contains(notices[i], state) || !strings.Contains(notices[i], digest) {
			t.Errorf("notice = %q\nwant %q", notices[i], want)
		}
	}
	if got := processPromptNotices("owned", projectLinksLaunch{active: true}, agentGuidanceLaunch{active: true, migrationNotice: "migrated"}); len(got) != 0 {
		t.Errorf("notices of a readable launch = %q", got)
	}
	result := processAgentCreateResult{Notices: notices}
	if err := (&createCommand{}).writeProcessCreateResult(&strings.Builder{}, failingWriter{}, cli.OutputModeDefault, result); err != nil {
		t.Errorf("a notice failed a create: %v", err)
	}
}

// Only a resume whose notices are read goes ahead without what it cannot read.
// The wake of a detached claim, and the check before an idle Agent sleeps, keep
// to the recorded snapshots.
func TestProcessResumeDropsUnreadablePartsOnlyWhenItTells(t *testing.T) {
	f := newAgentGuidanceCreate(t)
	project := linkRulesRegistryProject(t, f.store, f.alpha)
	guidanceText := []byte("RECORDED_GUIDANCE\n")
	writeAgentGuidance(t, f.paths, guidanceText)
	writeLinkRules(t, f.paths, f.alpha, linkRulesAlpha)
	f.create.agents = f.planner
	plan := processAgentCreatePlan{project: project, workspace: coremetadata.AgentWorkspace{CWD: project.Spec.Root}, window: mustFixtureWindow(t, f.store, "win-alpha-review")}
	if err := f.create.prepareProcessCreateLaunch(&plan, aiModeClaude); err != nil {
		t.Fatal(err)
	}
	opts := processAgentCreateOptions{Project: selector.Ref{Kind: coremetadata.KindProject, UID: f.alpha}, Window: selector.Ref{Kind: coremetadata.KindWindow, UID: "win-alpha-review"}, Provider: aiModeClaude, Name: "tells"}
	created, err := f.create.reserveProcessAgent(t.Context(), plan, opts, "operation", "generation")
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := f.store.registry.Agent(created.Binding.Agent)
	pane, _ := f.store.registry.Pane(created.Binding.Pane)
	candidate := processResumeCandidate{Agent: agent.Clone(), Pane: pane.Clone(), Record: *pane.Status.ProcessSession.Clone()}
	command, _, _, _ := newTestAgentResumeCommand(t, f.store, newFakeTmux())
	command.ai = f.planner
	command.resolveWorkspace = func(_ string, _ coremetadata.Registry, _ coremetadata.Project, _ string, cwd string, roots []string) (coremetadata.AgentWorkspace, error) {
		return coremetadata.AgentWorkspace{CWD: cwd, AdditionalWritableRoots: roots}, nil
	}
	resume := func(tells bool) (prompt string, notices []string, err error) {
		t.Helper()
		launched, _, settings, err := command.planProcessResume(candidate, processAgentResumeOptions{tellsCaller: tells})
		for i, arg := range launched.Args {
			if arg == "--append-system-prompt-file" {
				raw, readErr := os.ReadFile(launched.Args[i+1])
				if readErr != nil {
					t.Fatal(readErr)
				}
				prompt = string(raw)
			}
		}
		return prompt, processPromptNotices("tells", settings.unread.links, settings.unread.guidance), err
	}
	whole, notices, err := resume(true)
	if err != nil || len(notices) != 0 || !strings.Contains(whole, "RECORDED_GUIDANCE") {
		t.Fatalf("readable resume = %q, notices %q, err %v", whole, notices, err)
	}
	rulesPath, err := projectlinks.NewDefaultStore(f.paths).Path(f.alpha)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(rulesPath, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	// One unreadable part leaves the other in place.
	if prompt, notices, err := resume(true); err != nil || len(notices) != 1 || !strings.Contains(notices[0], projectLinksReasonUnavailable) || !strings.Contains(prompt, "RECORDED_GUIDANCE") || prompt == whole {
		t.Fatalf("resume without rules = %q, notices %q, err %v", prompt, notices, err)
	}
	if prompt, notices, err := resume(false); err != nil || len(notices) != 0 || prompt != whole {
		t.Fatalf("untold resume = %q, notices %q, err %v; want the recorded prompt", prompt, notices, err)
	}
	// The recorded copy itself is gone.
	writeLinkRules(t, f.paths, f.alpha, linkRulesAlpha)
	if err = os.RemoveAll(filepath.Join(f.paths.StateDir, agentguidance.DirName)); err != nil {
		t.Fatal(err)
	}
	if prompt, notices, err := resume(true); err != nil || len(notices) != 1 || !strings.Contains(notices[0], agentGuidanceReasonUnavailable) || strings.Contains(notices[0], f.paths.StateDir) || strings.Contains(prompt, "RECORDED_GUIDANCE") {
		t.Fatalf("resume without its recorded guidance = %q, notices %q, err %v", prompt, notices, err)
	}
	if _, _, err := resume(false); err == nil {
		t.Fatal("an untold resume lost its recorded guidance without a word")
	}
}
