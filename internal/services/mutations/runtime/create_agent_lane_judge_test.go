package runtime

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// laneProfileMerge is what a resolved profile merges into the settings: a
// launch that is active, and whatever the case sets besides it.
func laneProfileMerge(model, instructions string) func(*AgentSettingsFlags) error {
	return func(s *AgentSettingsFlags) error {
		s.ProfileLaunch = ProfileLaunch{Name: "p"}
		s.Model = model
		s.Instructions = instructions
		return nil
	}
}

func laneProfileInactive(s *AgentSettingsFlags) error {
	s.Model = "not a model!"
	return nil
}

func laneProfileError(*AgentSettingsFlags) error {
	return errors.New("profile read failed")
}

func laneAfterError() error {
	return errors.New("launcher unavailable")
}

func TestJudgeCreateAgentLanesTable(t *testing.T) {
	cases := []struct {
		name string

		provider string

		settings AgentSettingsFlags

		cwd string

		addDirs []string

		afterErr bool

		resolve func(*AgentSettingsFlags) error

		wantStage CreateAgentLaneStage

		wantText string

		wantSteps []string
	}{
		{name: "pass claude", provider: "claude", resolve: laneProfileMerge("opus", ""), wantStage: CreateAgentLaneNone, wantSteps: []string{"after", "resolve"}},
		{name: "pass codex with options", provider: "codex", settings: AgentSettingsFlags{Model: "gpt", Effort: "high"}, wantStage: CreateAgentLaneNone, wantSteps: []string{"after"}},
		{name: "interactive only on claude", provider: "claude", settings: AgentSettingsFlags{InteractiveOnly: true}, wantStage: CreateAgentLaneInteractiveOnly, wantText: "applies only to --provider codex; claude has no native thread binding to opt out of"},
		{name: "interactive only on antigravity", provider: "antigravity", settings: AgentSettingsFlags{InteractiveOnly: true}, wantStage: CreateAgentLaneInteractiveOnly, wantText: "antigravity has no native thread binding"},
		{name: "interactive only passes on codex", provider: "codex", settings: AgentSettingsFlags{InteractiveOnly: true}, wantStage: CreateAgentLaneNone, wantSteps: []string{"after"}},
		{name: "launch options on antigravity", provider: "antigravity", settings: AgentSettingsFlags{Model: "opus"}, wantStage: CreateAgentLaneLaunchOptions, wantText: "apply only to --provider claude or codex"},
		{name: "launch options bad model", provider: "claude", settings: AgentSettingsFlags{Model: "not a model!"}, wantStage: CreateAgentLaneLaunchOptions, wantText: "is not a model name"},
		{name: "launch options bad effort", provider: "codex", settings: AgentSettingsFlags{Effort: "huge"}, wantStage: CreateAgentLaneLaunchOptions, wantText: "must be one of"},
		{name: "launch options with reply only", provider: "claude", settings: AgentSettingsFlags{Model: "opus", DialogueReplyOnly: true}, wantStage: CreateAgentLaneLaunchOptions, wantText: "cannot be combined with --dialogue-reply-only"},
		{name: "persona on antigravity", provider: "antigravity", settings: AgentSettingsFlags{Instructions: "reviewer"}, wantStage: CreateAgentLanePersona, wantText: "applies only to --provider claude and --provider codex"},
		{name: "persona with reply only", provider: "claude", settings: AgentSettingsFlags{Instructions: "reviewer", DialogueReplyOnly: true}, wantStage: CreateAgentLanePersona, wantText: "cannot be combined with --dialogue-reply-only"},
		{name: "profile with reply only", provider: "claude", settings: AgentSettingsFlags{Profile: "p", DialogueReplyOnly: true}, wantStage: CreateAgentLaneProfile, wantText: "cannot be combined with --dialogue-reply-only"},
		{name: "reply only on codex", provider: "codex", settings: AgentSettingsFlags{DialogueReplyOnly: true}, wantStage: CreateAgentLaneDialogue, wantText: "requires a Claude Agent/provider"},
		{name: "reply only with payload", provider: "claude", settings: AgentSettingsFlags{DialogueReplyOnly: true, Payload: []string{"hello"}}, wantStage: CreateAgentLaneDialogue, wantText: "accepts no initial payload"},
		{name: "relative cwd", provider: "claude", cwd: "relative/dir", wantStage: CreateAgentLaneWorkspace, wantText: "--cwd"},
		{name: "relative add dir", provider: "codex", addDirs: []string{"relative"}, wantStage: CreateAgentLaneWorkspace, wantText: "--add-dir"},
		{name: "add dir on antigravity", provider: "antigravity", addDirs: []string{"/tmp/extra"}, wantStage: CreateAgentLaneWorkspace, wantText: "does not support additional writable roots"},
		{name: "after workspace step", provider: "claude", afterErr: true, wantStage: CreateAgentLaneAfterWorkspace, wantText: "launcher unavailable", wantSteps: []string{"after"}},
		{name: "profile read error", provider: "claude", resolve: laneProfileError, wantStage: CreateAgentLaneResolveProfile, wantText: "profile read failed", wantSteps: []string{"after", "resolve"}},
		{name: "recheck launch options", provider: "antigravity", resolve: laneProfileMerge("opus", ""), wantStage: CreateAgentLaneRecheckLaunch, wantText: "apply only to --provider claude or codex", wantSteps: []string{"after", "resolve"}},
		{name: "recheck persona", provider: "antigravity", resolve: laneProfileMerge("", "reviewer"), wantStage: CreateAgentLaneRecheckPersona, wantText: "applies only to --provider claude and --provider codex", wantSteps: []string{"after", "resolve"}},
		{name: "inactive profile launch is not rechecked", provider: "antigravity", resolve: laneProfileInactive, wantStage: CreateAgentLaneNone, wantSteps: []string{"after", "resolve"}},
		{name: "no resolver skips the profile", provider: "claude", wantStage: CreateAgentLaneNone, wantSteps: []string{"after"}},
		{name: "order interactive only before launch options", provider: "antigravity", settings: AgentSettingsFlags{InteractiveOnly: true, Model: "opus", Instructions: "reviewer", Profile: "p", DialogueReplyOnly: true}, cwd: "relative", wantStage: CreateAgentLaneInteractiveOnly},
		{name: "order launch options before persona", provider: "antigravity", settings: AgentSettingsFlags{Model: "opus", Instructions: "reviewer", Profile: "p", DialogueReplyOnly: true}, cwd: "relative", wantStage: CreateAgentLaneLaunchOptions},
		{name: "order persona before profile lane", provider: "claude", settings: AgentSettingsFlags{Instructions: "reviewer", Profile: "p", DialogueReplyOnly: true, Payload: []string{"x"}}, cwd: "relative", wantStage: CreateAgentLanePersona},
		{name: "order profile lane before dialogue", provider: "codex", settings: AgentSettingsFlags{Profile: "p", DialogueReplyOnly: true}, cwd: "relative", wantStage: CreateAgentLaneProfile},
		{name: "order dialogue before workspace", provider: "claude", settings: AgentSettingsFlags{DialogueReplyOnly: true, Payload: []string{"x"}}, cwd: "relative", wantStage: CreateAgentLaneDialogue},
		{name: "order workspace before after step", provider: "claude", cwd: "relative", afterErr: true, resolve: laneProfileError, wantStage: CreateAgentLaneWorkspace},
		{name: "order after step before profile", provider: "claude", afterErr: true, resolve: laneProfileError, wantStage: CreateAgentLaneAfterWorkspace, wantSteps: []string{"after"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var steps []string
			settings := tc.settings
			lanes := CreateAgentLanes{Spelling: "create agent", Provider: tc.provider, Settings: &settings, Cwd: tc.cwd, AddDirs: tc.addDirs}
			lanes.AfterWorkspace = func() error {
				steps = append(steps, "after")
				if tc.afterErr {
					return laneAfterError()
				}
				return nil
			}
			if tc.resolve != nil {
				lanes.ResolveProfile = func(s *AgentSettingsFlags) error {
					steps = append(steps, "resolve")
					return tc.resolve(s)
				}
			}
			stage, err := JudgeCreateAgentLanes(lanes)
			if stage != tc.wantStage {
				t.Fatalf("stage = %q, want %q (err %v)", stage, tc.wantStage, err)
			}
			if (err != nil) != (tc.wantStage != CreateAgentLaneNone) {
				t.Fatalf("err = %v, want refusal %v", err, tc.wantStage != CreateAgentLaneNone)
			}
			if tc.wantText != "" && !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("err = %q, want it to contain %q", err, tc.wantText)
			}
			if !slices.Equal(steps, tc.wantSteps) {
				t.Fatalf("steps = %v, want %v", steps, tc.wantSteps)
			}
		})
	}
}

// TestJudgeCreateAgentLanesKeepsTheMergedSettings pins that the rechecks read
// what the profile merged in and that the caller sees that merge.
func TestJudgeCreateAgentLanesKeepsTheMergedSettings(t *testing.T) {
	settings := AgentSettingsFlags{Profile: "p"}
	stage, err := JudgeCreateAgentLanes(CreateAgentLanes{
		Spelling:       "create agent",
		Provider:       "claude",
		Settings:       &settings,
		ResolveProfile: laneProfileMerge("opus", "reviewer"),
	})
	if stage != CreateAgentLaneNone || err != nil {
		t.Fatalf("judgment = %q, %v; want a pass", stage, err)
	}
	if settings.Model != "opus" || settings.Instructions != "reviewer" || !settings.ProfileLaunch.Active() {
		t.Fatalf("settings = %+v, want the merged profile", settings)
	}
}

// TestJudgeCreateAgentLanesReadsNothingAfterTheFirstRefusal pins that a
// refusal stops the judgment before the caller's steps, which read the
// launcher and the profile files.
func TestJudgeCreateAgentLanesReadsNothingAfterTheFirstRefusal(t *testing.T) {
	called := false
	settings := AgentSettingsFlags{Model: "opus"}
	stage, err := JudgeCreateAgentLanes(CreateAgentLanes{
		Spelling: "create agent",
		Provider: "antigravity",
		Settings: &settings,
		AfterWorkspace: func() error {
			called = true
			return nil
		},
		ResolveProfile: func(*AgentSettingsFlags) error {
			called = true
			return nil
		},
	})
	if stage != CreateAgentLaneLaunchOptions || err == nil {
		t.Fatalf("judgment = %q, %v; want a launch option refusal", stage, err)
	}
	if called {
		t.Fatal("a caller step ran after the first refusal")
	}
}

// TestCreateAgentLaneOptionPrefix pins that a field-spelling prefix reaches the
// interactive-only refusal. The SDK create passes no prefix, so this is the
// spelling seam only.
func TestCreateAgentLaneOptionPrefix(t *testing.T) {
	settings := AgentSettingsFlags{InteractiveOnly: true}
	_, err := JudgeCreateAgentLanes(CreateAgentLanes{
		Fields:   AgentInputFields{Prefix: "CreateAgentRequest"},
		Spelling: "create agent",
		Provider: "claude",
		Settings: &settings,
	})
	if err == nil || !strings.Contains(err.Error(), "CreateAgentRequest.InteractiveOnly applies only to CreateAgentRequest.Provider codex") {
		t.Fatalf("err = %v, want the prefixed field names", err)
	}
}
