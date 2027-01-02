package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

func TestProcessCodexLaunchAndSettingsHaveDedicatedOwnership(t *testing.T) {
	home := t.TempDir()
	binary := filepath.Join(home, "codex")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 99\n"), 0700); err != nil {
		t.Fatal(err)
	}
	command := &aiCommand{homeDir: func() (string, error) { return home, nil }, readCommand: func(context.Context, string, ...string) ([]byte, error) { return []byte(binary), nil }}
	workspace := coremetadata.AgentWorkspace{CWD: home, AdditionalWritableRoots: []string{home + "/extra"}}
	launch, err := command.PlanProcessCodexCommand(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if launch.Path != binary || launch.Dir != home || !reflect.DeepEqual(launch.Args, []string{"app-server", "--listen", "stdio://"}) {
		t.Fatalf("dedicated launch: %+v", launch)
	}
	policy := codexappserver.ThreadPolicy{Sandbox: "read-only", ApprovalPolicy: "on-request"}
	plan := processAgentCreatePlan{workspace: workspace, flags: resourceCreateFlags{model: "stub-model", effort: "low", profileLaunch: profileLaunch{codexPolicy: policy}}}
	settings := processCodexCreateConfig(plan, "agent-owned")
	if settings.Settings.Model != "stub-model" || settings.Settings.Effort != "low" || settings.Settings.Policy != policy || settings.Settings.ManagedInstructions == nil || settings.DeveloperInstructions != "" || !reflect.DeepEqual(settings.Roots, workspace.AdditionalWritableRoots) {
		t.Fatalf("settings lost: %+v", settings)
	}
	if !nativeCodexFreshCreateRequired(aiModeCodex, processCreateFlags(processAgentCreateOptions{})) {
		t.Fatal("promptless process lost native profile policy")
	}
}

func TestProcessClaudeLaunchKeepsResolvedPolicyAndWorkspace(t *testing.T) {
	home := t.TempDir()
	binary := filepath.Join(home, "claude")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 99\n"), 0700); err != nil {
		t.Fatal(err)
	}
	command := &aiCommand{homeDir: func() (string, error) { return home, nil }, readCommand: func(context.Context, string, ...string) ([]byte, error) { return []byte(binary), nil }}
	t.Setenv("PATH", "")
	workspace := coremetadata.AgentWorkspace{CWD: home, AdditionalWritableRoots: []string{filepath.Join(home, "extra")}}
	opts := processClaudeLaunchOptions{Model: "model-one", Effort: "high", InstructionsFile: filepath.Join(home, "instructions"), SettingsFile: filepath.Join(home, "settings.json")}
	launch, err := command.PlanProcessClaudeCommand(workspace, opts)
	if err != nil {
		t.Fatal(err)
	}
	policy := append(claudeLaunchOptionArgs(opts.Model, opts.Effort, opts.InstructionsFile), claudeSettingsArgs(opts.SettingsFile)...)
	roots, err := providerLaunchArgs(aiModeClaude, workspace, nil)
	if err != nil {
		t.Fatal(err)
	}
	policy = append(policy, "--permission-mode", "auto")
	policy = append(policy, roots...)
	if launch.Path != binary || launch.Dir != home || !reflect.DeepEqual(launch.Args[:len(policy)], policy) {
		t.Fatalf("resolved launch changed: %+v, policy=%q", launch, policy)
	}
	if !reflect.DeepEqual(launch.Args[len(policy):], []string{"--print", "--verbose", "--input-format", "stream-json", "--output-format", "stream-json", "--include-partial-messages", "--permission-prompt-tool", "stdio"}) {
		t.Fatalf("stream transport changed: %q", launch.Args)
	}
	for _, value := range launch.Env {
		if strings.HasPrefix(value, "PATH=") && strings.TrimPrefix(value, "PATH=") != filepath.Dir(binary)+string(os.PathListSeparator) {
			t.Fatalf("provider directory missing from PATH: %q", value)
		}
	}
}

func TestProcessCreateRequestRejectsAmbiguousTypedScope(t *testing.T) {
	for _, ref := range []selector.Ref{
		{Kind: coremetadata.KindPane, UID: "pane-one"},
		{Kind: coremetadata.KindProject, UID: "proj-one", Name: "one"},
		{Kind: coremetadata.KindProject, Name: "uid:proj-one"},
		{Kind: coremetadata.KindProject, Name: " "},
	} {
		if _, err := newProcessAgentCreateRequest(processAgentCreateOptions{Project: ref, Provider: aiModeClaude}); err == nil {
			t.Fatalf("accepted invalid typed scope: %+v", ref)
		}
	}
}

func TestProcessCreateRequestCopiesCallerOwnedLaunchValues(t *testing.T) {
	opts := processAgentCreateOptions{
		Project:  selector.Ref{Kind: coremetadata.KindProject, UID: "proj-one"},
		Provider: aiModeClaude, Creator: "agent-creator",
		Payload: []string{"task"}, AddDirs: []string{"/extra"}, Labels: map[string]string{"role": "worker"},
	}
	request, err := newProcessAgentCreateRequest(opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.Payload[0], opts.AddDirs[0], opts.Labels["role"] = "changed", "/changed", "changed"
	got := request.options
	if got.Payload[0] != "task" || got.AddDirs[0] != "/extra" || got.Labels["role"] != "worker" || got.Creator != "agent-creator" {
		t.Fatalf("request retained mutable caller state: %+v", got)
	}
}

func TestProcessCreateRequestRequiresScopeAndUnambiguousInstructions(t *testing.T) {
	for _, opts := range []processAgentCreateOptions{
		{Provider: aiModeClaude},
		{Window: selector.Ref{Kind: coremetadata.KindWindow, UID: "win-one"}, Instructions: "one", Persona: "two"},
	} {
		if _, err := newProcessAgentCreateRequest(opts); err == nil {
			t.Fatalf("accepted invalid request: %+v", opts)
		}
	}
}

func TestProcessCreateReservationHasNoTmuxOrLiveChildClaim(t *testing.T) {
	store := newFakeResourceStore(t)
	tmux := newFakeTmux()
	command, _ := newTestAgentCreateCommand(t, store, tmux)
	opts := processAgentCreateOptions{Project: selector.Ref{Kind: coremetadata.KindProject, Name: "alpha"}, Window: selector.Ref{Kind: coremetadata.KindWindow, Name: "review"}, Provider: aiModeClaude, Name: "process-reserved"}
	project, window, err := resolveProcessCreateScope(store.registry, opts)
	if err != nil {
		t.Fatal(err)
	}
	plan := processAgentCreatePlan{project: project, window: window, workspace: coremetadata.AgentWorkspace{CWD: project.Spec.Root}}
	result, err := command.reserveProcessAgent(context.Background(), plan, opts, "op-process-owned", "gen-process-owned")
	if err != nil {
		t.Fatal(err)
	}
	pane, ok := store.registry.Pane(result.Binding.Pane)
	agent, _ := store.registry.Agent(result.Binding.Agent)
	if !ok || pane.Spec.Runtime.EffectiveKind() != coremetadata.RuntimeProcess || !pane.Status.Activation.IsZero() || pane.Status.ProcessSession == nil || pane.Status.ProcessSession.Binding != metadataProcessBinding(result.Binding) || agent.Status.Phase != coremetadata.PhasePending {
		t.Fatal("reservation invented child/session authority")
	}
	if len(tmux.calls) != 0 {
		t.Fatalf("process reservation called tmux: %v", tmux.calls)
	}
	changed := plan
	changed.project.Spec.Root = "/different"
	before := store.registry.Clone()
	if _, err := command.reserveProcessAgent(context.Background(), changed, opts, "op-foreign", "gen-foreign"); err == nil || !reflect.DeepEqual(store.registry, before) {
		t.Fatal("changed preparation scope committed")
	}
}

func TestProcessSnapshotUnchangedTicksDoNotOpenTransactions(t *testing.T) {
	transactions, answers := 0, 0
	syncSnapshot := processSnapshotSynchronizer(func(processhost.Snapshot) error { transactions++; return nil }, func(processhost.Snapshot) error { answers++; return nil })
	snapshot := processhost.Snapshot{State: "ready", Sequence: 1}
	if err := syncSnapshot(snapshot); err != nil {
		t.Fatal(err)
	}
	transactions = 0
	for range 20 {
		if err := syncSnapshot(snapshot); err != nil {
			t.Fatal(err)
		}
	}
	if transactions != 0 || answers != 20 {
		t.Fatalf("unchanged ticks: transactions=%d answers=%d", transactions, answers)
	}
	snapshot.Sequence++
	if err := syncSnapshot(snapshot); err != nil || transactions != 1 {
		t.Fatalf("changed snapshot: %v transactions=%d", err, transactions)
	}
}

// Streaming output advances Sequence and diagnostics without changing a
// recorded field. Only a recorded change opens a Registry transaction; a
// missing Registry makes every attempted transaction fail visibly here.
func TestProcessSnapshotRecordsOnlyRecordedFieldChanges(t *testing.T) {
	result := processAgentCreateResult{Provider: aiModeClaude, Binding: processhost.Binding{Agent: "agent-a", Pane: "pane-a", Generation: "gen-1", Operation: "op-1"}, registryPath: filepath.Join(t.TempDir(), "missing", "registry.json")}
	snapshot := processhost.Snapshot{State: "ready", Session: "session", Connection: "connection", Sequence: 1}
	if err := result.recordProcessSnapshot(snapshot); err == nil {
		t.Fatal("first ready snapshot did not attempt its transaction")
	}
	if err := result.recordProcessSnapshot(snapshot); err == nil {
		t.Fatal("a failed transaction was remembered as recorded")
	}
	recorded := processRecordedFields(snapshot)
	result.recorded = &recorded
	for range 5 {
		snapshot.Sequence++
		snapshot.Diagnostic = fmt.Sprintf("line %d", snapshot.Sequence)
		if err := result.recordProcessSnapshot(snapshot); err != nil {
			t.Fatalf("streaming update opened a transaction: %v", err)
		}
	}
	for _, change := range []func(*processhost.Snapshot){
		func(s *processhost.Snapshot) { s.Turn = "turn" },
		func(s *processhost.Snapshot) {
			s.Pending = []processhost.Request{{ID: "request", Kind: "question", Connection: "connection", Session: "session", Turn: "turn"}}
		},
		func(s *processhost.Snapshot) { s.Connection = "reconnected" },
		func(s *processhost.Snapshot) { s.Session = "resumed" },
	} {
		changed := snapshot
		change(&changed)
		if err := result.recordProcessSnapshot(changed); err == nil {
			t.Fatalf("recorded change %+v did not attempt its transaction", processRecordedFields(changed))
		}
	}
	if !reflect.DeepEqual(*result.recorded, recorded) {
		t.Fatal("a failed transaction replaced the last recorded fields")
	}
	idle := snapshot
	idle.State = "starting"
	if err := result.recordProcessSnapshot(idle); err != nil {
		t.Fatalf("non-ready snapshot opened a transaction: %v", err)
	}
}

func TestProcessCreatorFlagIsParsedOnce(t *testing.T) {
	for _, value := range []string{"uid:agent-live", "", "agent-bare", "named"} {
		flags, err := parseResourceCreateFlags(canonicalCreateAgent, []string{"--host", "process", "--creator", value}, nil, resourceCreateShape{host: true, provider: true, split: true})
		if value != "uid:agent-live" {
			want := fmt.Sprintf("--creator must be an exact Agent reference uid:<agent>; got %q", value)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("%q: %v", value, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		request, err := newProcessAgentCreateRequest(processAgentCreateOptions{Project: selector.Ref{Kind: coremetadata.KindProject, UID: "proj-one"}, Creator: flags.creator})
		if err != nil || request.options.Creator != "agent-live" {
			t.Fatalf("parsed UID was reparsed: %+v %v", request, err)
		}
	}
}

func TestProcessCreateTypedCreatorRejectsArgvSyntax(t *testing.T) {
	for _, value := range []string{"uid:agent-live", " agent-live", "agent/live", "agent\tother", "agent\nother"} {
		_, err := newProcessAgentCreateRequest(processAgentCreateOptions{Project: selector.Ref{Kind: coremetadata.KindProject, UID: "proj-one"}, Creator: value})
		if err == nil || !strings.Contains(err.Error(), "process-creator-uid-invalid") {
			t.Fatalf("accepted non-normalized creator %q: %v", value, err)
		}
	}
	for _, value := range []string{"", "agent-live"} {
		request, err := newProcessAgentCreateRequest(processAgentCreateOptions{Project: selector.Ref{Kind: coremetadata.KindProject, UID: "proj-one"}, Creator: value})
		if err != nil || request.options.Creator != value {
			t.Fatalf("bare UID changed %q: %+v %v", value, request, err)
		}
	}
}

func TestProcessAntigravityLaunch(t *testing.T) {
	home := t.TempDir()
	binary := filepath.Join(home, "agy")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 99\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	ai := &aiCommand{homeDir: func() (string, error) { return home, nil }, lookupEnv: func(key string) string {
		if key == "PATH" {
			return home
		}
		return ""
	}}
	ai.processCreateContext = &mutationruntime.ProcessCreateContext{Paths: config.Paths{ConfigDir: home + "/config", StateDir: home + "/state"}}
	c := &createCommand{agents: ai}
	plan := processAgentCreatePlan{workspace: coremetadata.AgentWorkspace{CWD: home}, flags: resourceCreateFlags{provider: aiModeAntigravity, model: "gemini-3", effort: "high", personaLaunch: personaLaunch{content: "persona-only"}}}
	prepare := func() error { return c.prepareProcessCreateLaunch(&plan, aiModeAntigravity) }
	if err := prepare(); err != nil {
		t.Fatal(err)
	}
	if plan.command.Path != binary || plan.command.Dir != home || !reflect.DeepEqual(plan.command.Args, []string{"acp"}) {
		t.Fatal("expected dedicated agy acp launch")
	}
	plan.workspace.AdditionalWritableRoots = []string{home + "/extra"}
	if prepare() == nil {
		t.Fatal("ignored writable root")
	}
	plan.workspace.AdditionalWritableRoots = nil
	plan.flags.model = "--unsafe"
	if prepare() == nil {
		t.Fatal("invalid model accepted")
	}
	plan.flags.model = "gemini-3"
	plan.flags.effort = "invalid"
	if prepare() == nil {
		t.Fatal("invalid effort accepted")
	}
	plan.flags.effort = "high"
	ai.processCreateContext.Paths.ConfigDir = binary
	if err := prepare(); err == nil || !strings.Contains(err.Error(), "create agent") || !strings.Contains(err.Error(), "nothing was created") {
		t.Fatalf("unreadable guidance: %v", err)
	}
}

func TestProcessAntigravityInstructions(t *testing.T) {
	flags := resourceCreateFlags{model: "gemini-3", effort: "high", personaLaunch: personaLaunch{content: "persona-only"}}
	if got := acpConfig(aiModeAntigravity, flags, "agent-test"); got.Instructions != "persona-only" || got.Model != flags.model || got.Effort != flags.effort {
		t.Fatal(got)
	}
	flags.agentGuidance = agentGuidanceLaunch{active: true, digest: "a", text: []byte("process-help")}
	flags.projectLinks = projectLinksLaunch{active: true, digest: "b", text: []byte("link-rules"), project: projectGuidanceLaunch{active: true, digest: "c", text: []byte("project-help")}}
	rest := acpConfig(aiModeAntigravity, flags, "agent-test").Instructions
	for _, part := range []string{"process-help", "--creator uid:agent-test", "--source uid:agent-test", "persona-only", "project-help", "link-rules"} {
		_, suffix, ok := strings.Cut(rest, part)
		if !ok {
			t.Fatalf("missing or out of order: %s", part)
		}
		rest = suffix
	}
}

func TestProcessAntigravityProfile(t *testing.T) {
	f := newProfileFixture(t)
	if _, err := f.personas.Write("review", []byte("review now\n")); err != nil {
		t.Fatal(err)
	}
	f.writeProfile(t, "acp", `provider = "antigravity"
instructions = "review"
model = "gemini-3"
effort = "high"
`)
	resolve := func(flags *resourceCreateFlags) error {
		return f.create.resolveCreateProfile(canonicalCreateAgent, aiModeAntigravity, flags)
	}
	t.Run("process", func(t *testing.T) {
		flags := processCreateFlags(processAgentCreateOptions{Provider: aiModeAntigravity, Profile: "acp"})
		if err := resolve(&flags); err != nil {
			t.Fatal(err)
		}
		if flags.model != "gemini-3" || flags.effort != "high" || flags.persona != "review" || flags.personaOption != "profile" || !flags.profileLaunch.filledModel || !flags.profileLaunch.filledEffort || len(flags.profileLaunch.notApplied) != 0 {
			t.Fatalf("model=%q effort=%q skipped=%v", flags.model, flags.effort, flags.profileLaunch.notApplied)
		}
	})
	t.Run("flags", func(t *testing.T) {
		flags := processCreateFlags(processAgentCreateOptions{Provider: aiModeAntigravity, Profile: "acp", Model: "other", Effort: "low", Instructions: "mine"})
		if err := resolve(&flags); err != nil {
			t.Fatal(err)
		}
		if flags.model != "other" || flags.effort != "low" || flags.persona != "mine" || flags.profileLaunch.filledModel || flags.profileLaunch.filledEffort || len(flags.profileLaunch.notApplied) != 3 {
			t.Fatal("explicit options lost")
		}
		for _, skip := range flags.profileLaunch.notApplied {
			if skip.Reason != "overridden-by-flag" {
				t.Fatal(skip)
			}
		}
	})
	for _, host := range []string{"tmux", ""} {
		flags := resourceCreateFlags{host: host, profile: "acp"}
		if err := resolve(&flags); err != nil {
			t.Fatal(err)
		}
		if flags.model != "" || flags.effort != "" || len(flags.profileLaunch.notApplied) != 2 {
			t.Fatalf("unexpected options for host %q", host)
		}
	}
	f.writeProfile(t, "guarded", `[permissions]
deny = ["Edit"]
`)
	flags := resourceCreateFlags{host: "process", profile: "guarded"}
	if err := resolve(&flags); err == nil || !strings.Contains(err.Error(), "profile-permissions-unsupported-provider") {
		t.Fatalf("permissions: %v", err)
	}
}
