package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// resumeJudgeFixture is one registry with one Offline Claude Agent that holds a
// session ref, the shape a resume can pass.
func resumeJudgeFixture(t *testing.T) (coremetadata.Registry, *coremetadata.Agent) {
	t.Helper()
	counts := map[coremetadata.Kind]int{}
	mutator := coremetadata.Mutator{
		Now: func() time.Time { return time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC) },
		NewUID: func(kind coremetadata.Kind) (string, error) {
			counts[kind]++
			return fmt.Sprintf("%s-%d", kind, counts[kind]), nil
		},
		DirExists: func(string) (bool, error) { return true, nil },
	}
	registry := coremetadata.NewRegistry()
	project, err := mutator.RegisterProject(&registry, coremetadata.RegisterProjectOptions{Root: "/fixture/resume-judge", Name: "resume-judge", OperationID: "register"})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := mutator.CreateAgent(&registry, project.Windows[0].Metadata.UID, coremetadata.CreateAgentOptions{Name: "resumed", Provider: "claude", OperationID: "create"})
	if err != nil {
		t.Fatal(err)
	}
	agent.Status.Phase = coremetadata.PhaseOffline
	agent.Status.PaneRef = ""
	agent.Status.SessionRef = &coremetadata.AgentSessionRef{Provider: "claude", Claude: &coremetadata.ClaudeSessionRef{SessionID: "fixture-session"}}
	return registry, &agent
}

// resumeJudgeOldReplyOnlyMark leaves the annotation that the removed reply-only
// Claude mode wrote. A record may still hold it.
func resumeJudgeOldReplyOnlyMark(_ *coremetadata.Registry, agent *coremetadata.Agent) {
	agent.Metadata.Annotations = map[string]string{"projmux.io/dialogue-reply-only": "on"}
}

func TestJudgeResumeAgentTable(t *testing.T) {
	cases := []struct {
		name string

		mutate func(*coremetadata.Registry, *coremetadata.Agent)

		model string

		effort string

		afterErr bool

		workspaceErr bool

		dropProject bool

		wantStage ResumeAgentStage

		wantText string

		wantUsage bool

		wantAfter int

		wantResolve int
	}{
		{name: "pass", wantStage: ResumeAgentNone, wantAfter: 1, wantResolve: 1},
		{name: "validate phase", mutate: func(_ *coremetadata.Registry, a *coremetadata.Agent) { a.Status.Phase = coremetadata.PhaseRunning }, wantUsage: true, wantStage: ResumeAgentValidate, wantText: "resume only rebinds"},
		{name: "old reply only mark takes a model", mutate: resumeJudgeOldReplyOnlyMark, model: "opus", effort: "high", wantStage: ResumeAgentNone, wantAfter: 1, wantResolve: 1},
		{name: "validate before plan", mutate: resumeJudgeRunningWithoutRef, wantUsage: true, wantStage: ResumeAgentValidate, wantText: "resume only rebinds"},
		{name: "plan no session ref", mutate: func(_ *coremetadata.Registry, a *coremetadata.Agent) { a.Status.SessionRef = nil }, wantStage: ResumeAgentPlan, wantText: "no provider session ref"},
		{name: "plan provider mismatch", mutate: func(_ *coremetadata.Registry, a *coremetadata.Agent) { a.Spec.Provider = "codex" }, wantStage: ResumeAgentPlan, wantText: "mismatched conversation"},
		{name: "plan surviving pane", mutate: resumeJudgeSurvivingPane, wantStage: ResumeAgentPlan, wantText: "still owns managed pane"},
		{name: "plan dangling anchor", mutate: resumeJudgeNoAnchor, wantUsage: true, wantStage: ResumeAgentPlan, wantText: "no anchorPaneRef"},
		{name: "after plan step", afterErr: true, wantStage: ResumeAgentAfterPlan, wantText: "route unavailable", wantAfter: 1},
		{name: "project disappeared", dropProject: true, wantStage: ResumeAgentProject, wantText: "disappeared", wantAfter: 1},
		{name: "workspace", workspaceErr: true, wantStage: ResumeAgentWorkspace, wantText: "workspace refused", wantAfter: 1, wantResolve: 1},
		{name: "order after plan step before project", afterErr: true, dropProject: true, wantStage: ResumeAgentAfterPlan, wantText: "route unavailable", wantAfter: 1},
		{name: "order after plan step before workspace", afterErr: true, workspaceErr: true, wantStage: ResumeAgentAfterPlan, wantText: "route unavailable", wantAfter: 1},
		{name: "order plan before after plan step", mutate: func(_ *coremetadata.Registry, a *coremetadata.Agent) { a.Status.SessionRef = nil }, afterErr: true, workspaceErr: true, wantStage: ResumeAgentPlan, wantText: "no provider session ref"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			registry, agent := resumeJudgeFixture(t)
			if tc.mutate != nil {
				tc.mutate(&registry, agent)
			}
			after, resolve := 0, 0
			in := ResumeAgentJudgment{Model: tc.model, Effort: tc.effort}
			in.Spelling, in.Registry, in.Agent = "agent resume", registry, agent
			in.AfterPlan = func(AgentResumePlan) error {
				after++
				if tc.dropProject {
					registry.Projects[0].Metadata.UID = "project-gone"
				}
				if tc.afterErr {
					return errors.New("route unavailable")
				}
				return nil
			}
			in.ResolveWorkspace = func(string, coremetadata.Registry, coremetadata.Project, string, string, []string) (coremetadata.AgentWorkspace, error) {
				resolve++
				if tc.workspaceErr {
					return coremetadata.AgentWorkspace{}, errors.New("workspace refused")
				}
				return coremetadata.AgentWorkspace{CWD: "/fixture/resolved"}, nil
			}
			_, stage, err := JudgeResumeAgent(in)
			if stage != tc.wantStage {
				t.Fatalf("stage = %q, want %q (err %v)", stage, tc.wantStage, err)
			}
			if (err != nil) != (tc.wantStage != ResumeAgentNone) {
				t.Fatalf("err = %v, want refusal %v", err, tc.wantStage != ResumeAgentNone)
			}
			if tc.wantText != "" && !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("err = %q, want it to contain %q", err, tc.wantText)
			}
			if err != nil && coremetadata.IsUsageError(err) != tc.wantUsage {
				t.Fatalf("usage error = %t, want %t (err %v)", coremetadata.IsUsageError(err), tc.wantUsage, err)
			}
			if after != tc.wantAfter || resolve != tc.wantResolve {
				t.Fatalf("after plan calls = %d, workspace calls = %d; want %d and %d", after, resolve, tc.wantAfter, tc.wantResolve)
			}
		})
	}
}

func resumeJudgeRunningWithoutRef(_ *coremetadata.Registry, agent *coremetadata.Agent) {
	agent.Status.Phase = coremetadata.PhaseRunning
	agent.Status.SessionRef = nil
}

func resumeJudgeSurvivingPane(registry *coremetadata.Registry, agent *coremetadata.Agent) {
	window, _ := registry.Window(agent.Metadata.OwnerUID())
	agent.Status.PaneRef = window.Spec.AnchorPaneRef
}

func resumeJudgeNoAnchor(registry *coremetadata.Registry, agent *coremetadata.Agent) {
	window, _ := registry.Window(agent.Metadata.OwnerUID())
	window.Spec.AnchorPaneRef = ""
}

// TestJudgeResumeAgentMergesTheRequest pins what the passing judgment hands the
// rebind: the resolved workspace and the model and effort overrides. The mark
// of the removed reply-only mode changes neither.
func TestJudgeResumeAgentMergesTheRequest(t *testing.T) {
	cases := []struct {
		name string

		oldMark bool

		model string

		effort string
	}{
		{name: "plain"},
		{name: "overrides", model: "opus", effort: "high"},
		{name: "old reply only mark", oldMark: true},
		{name: "old reply only mark with overrides", oldMark: true, model: "opus", effort: "high"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			registry, agent := resumeJudgeFixture(t)
			if tc.oldMark {
				resumeJudgeOldReplyOnlyMark(&registry, agent)
			}
			var gotProvider, gotCWD string
			in := ResumeAgentJudgment{Model: tc.model, Effort: tc.effort}
			in.Spelling, in.Registry, in.Agent = "agent resume", registry, agent
			in.ResolveWorkspace = func(_ string, _ coremetadata.Registry, owner coremetadata.Project, provider, cwd string, _ []string) (coremetadata.AgentWorkspace, error) {
				gotProvider, gotCWD = provider, cwd
				return coremetadata.AgentWorkspace{CWD: owner.Spec.Root + "/resolved"}, nil
			}
			plan, stage, err := JudgeResumeAgent(in)
			if stage != ResumeAgentNone || err != nil {
				t.Fatalf("judgment = %q, %v; want a pass", stage, err)
			}
			if plan.ModelOverride != tc.model || plan.EffortOverride != tc.effort {
				t.Errorf("overrides = %q/%q, want %q/%q", plan.ModelOverride, plan.EffortOverride, tc.model, tc.effort)
			}
			if plan.Workspace.CWD != "/fixture/resume-judge/resolved" {
				t.Errorf("workspace = %q, want the resolver's", plan.Workspace.CWD)
			}
			if gotProvider != "claude" || gotCWD != agent.Spec.Workspace.CWD {
				t.Errorf("resolver read %q/%q, want the plan's provider and recorded cwd", gotProvider, gotCWD)
			}
		})
	}
}

// TestPrepareAgentResumeCarriesNoOverrides pins that the shared preparation,
// which the persona and relaunch callers use, carries no overrides.
func TestPrepareAgentResumeCarriesNoOverrides(t *testing.T) {
	registry, agent := resumeJudgeFixture(t)
	in := ResumeAgentPreparation{Spelling: "agent resume", Registry: registry, Agent: agent}
	in.ResolveWorkspace = func(string, coremetadata.Registry, coremetadata.Project, string, string, []string) (coremetadata.AgentWorkspace, error) {
		return coremetadata.AgentWorkspace{CWD: "/fixture/resolved"}, nil
	}
	plan, stage, err := PrepareAgentResume(in)
	if stage != ResumeAgentNone || err != nil {
		t.Fatalf("preparation = %q, %v; want a pass", stage, err)
	}
	if plan.ModelOverride != "" || plan.EffortOverride != "" {
		t.Errorf("plan overrides=%q/%q, want none", plan.ModelOverride, plan.EffortOverride)
	}
}
