package runtime

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/core/agentsettings"
	m "github.com/crevissepartners/projmux/internal/core/metadata"
)

// relaunchRouteFixture is one Registry holding every Agent shape the route
// judgment tells apart.
type relaunchRouteFixture struct {
	reg m.Registry
	// tmuxClaude and tmuxCodex have no Pane of the process kind.
	tmuxClaude, tmuxCodex m.Agent
	// procClaude and procCodex have exactly one process Pane.
	procClaude, procCodex, procAgy m.Agent
	// procOther has exactly one process Pane and a provider that is neither
	// Claude nor Codex.
	procOther m.Agent
	// ambiguous has two process Panes.
	ambiguous m.Agent
	// mixed has a tmux Pane and one process Pane.
	mixed m.Agent
}

func newRelaunchRouteFixture() relaunchRouteFixture {
	f := relaunchRouteFixture{reg: m.NewRegistry()}
	agent := func(uid, provider string, kinds ...m.RuntimeKind) m.Agent {
		a := m.Agent{Metadata: m.ObjectMeta{UID: uid, Name: uid}, Spec: m.AgentSpec{Provider: provider}}
		for i, kind := range kinds {
			pane := m.Pane{Metadata: m.ObjectMeta{UID: uid + "-pane-" + string(rune('a'+i)), OwnerRef: &m.OwnerRef{Kind: m.KindAgent, UID: uid}}}
			pane.Spec.Runtime.Kind = kind
			f.reg.Panes = append(f.reg.Panes, pane)
		}
		return a
	}
	f.tmuxClaude = agent("tmux-claude", "claude", m.RuntimeTmux)
	f.tmuxCodex = agent("tmux-codex", "codex", m.RuntimeTmux)
	f.procClaude = agent("proc-claude", "claude", m.RuntimeProcess)
	f.procCodex = agent("proc-codex", "codex", m.RuntimeProcess)
	f.procAgy = agent("proc-agy", "antigravity", m.RuntimeProcess)
	f.procOther = agent("proc-other", "other", m.RuntimeProcess)
	f.ambiguous = agent("ambiguous", "claude", m.RuntimeProcess, m.RuntimeProcess)
	f.mixed = agent("mixed", "claude", m.RuntimeTmux, m.RuntimeProcess)
	return f
}

// TestJudgeRelaunchRouteTable pins the route and refusal of one relaunch for
// each surface. The CLI and the SDK read the process source differently (the
// CLI wants exactly one process Pane of a supported Agent, the SDK any
// process Pane), and the table keeps both readings.
func TestJudgeRelaunchRouteTable(t *testing.T) {
	f := newRelaunchRouteFixture()
	hookErr := errors.New("hook failure")
	type want struct {
		route         RelaunchRoute
		refusal       RelaunchRouteRefusal
		processSource bool
		pending       bool
		err           error
	}
	type pending struct {
		on  bool
		err error
	}
	cases := []struct {
		name    string
		surface RelaunchSurface
		agent   m.Agent
		edit    func(*RelaunchRouteRequest)
		pending pending
		// admitHandled and admitErr drive the CLI Admit hook.
		admitHandled bool
		admitErr     error
		want         want
		// wantPendingAsked and wantAdmitAsked are how often a hook ran.
		wantPendingAsked, wantAdmitAsked int
	}{
		// CLI.
		{name: "cli-tmux-claude", surface: RelaunchSurfaceCLI, agent: f.tmuxClaude, want: want{route: RelaunchRouteTmux}, wantAdmitAsked: 1},
		{name: "cli-tmux-codex-no-journal", surface: RelaunchSurfaceCLI, agent: f.tmuxCodex, want: want{route: RelaunchRouteTmux}, wantPendingAsked: 1, wantAdmitAsked: 1},
		{name: "cli-tmux-host-tmux", surface: RelaunchSurfaceCLI, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.Host = "tmux" }, want: want{route: RelaunchRouteTmux}, wantAdmitAsked: 1},
		{name: "cli-tmux-host-process", surface: RelaunchSurfaceCLI, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.Host = "process" }, want: want{route: RelaunchRouteHostChange}},
		{name: "cli-tmux-detach-without-process-destination", surface: RelaunchSurfaceCLI, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.Detach = true }, want: want{refusal: RelaunchRefusalDetachNeedsProcess}},
		{name: "cli-tmux-detach-host-tmux", surface: RelaunchSurfaceCLI, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.Detach, r.Host = true, "tmux" }, want: want{refusal: RelaunchRefusalDetachNeedsProcess}},
		{name: "cli-tmux-detach-host-process", surface: RelaunchSurfaceCLI, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.Detach, r.Host = true, "process" }, want: want{route: RelaunchRouteHostChange}},
		{name: "cli-tmux-prompt", surface: RelaunchSurfaceCLI, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.PromptGiven = true }, want: want{refusal: RelaunchRefusalPromptNeedsProcess}, wantAdmitAsked: 1},
		{name: "cli-tmux-admitted", surface: RelaunchSurfaceCLI, agent: f.tmuxClaude, admitHandled: true, want: want{route: RelaunchRouteHandled}, wantAdmitAsked: 1},
		{name: "cli-tmux-admitted-before-prompt-refusal", surface: RelaunchSurfaceCLI, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.PromptGiven = true }, admitHandled: true, want: want{route: RelaunchRouteHandled}, wantAdmitAsked: 1},
		{name: "cli-tmux-admission-error", surface: RelaunchSurfaceCLI, agent: f.tmuxClaude, admitHandled: true, admitErr: hookErr, want: want{route: RelaunchRouteHandled, err: hookErr}, wantAdmitAsked: 1},
		{name: "cli-codex-journal-pending", surface: RelaunchSurfaceCLI, agent: f.tmuxCodex, pending: pending{on: true}, want: want{route: RelaunchRouteCodexHostTransfer, pending: true}, wantPendingAsked: 1},
		{name: "cli-codex-journal-beats-host-change", surface: RelaunchSurfaceCLI, agent: f.tmuxCodex, edit: func(r *RelaunchRouteRequest) { r.Host = "process" }, pending: pending{on: true}, want: want{route: RelaunchRouteCodexHostTransfer, pending: true}, wantPendingAsked: 1},
		{name: "cli-codex-journal-read-error", surface: RelaunchSurfaceCLI, agent: f.tmuxCodex, pending: pending{err: hookErr}, want: want{err: hookErr}, wantPendingAsked: 1},
		{name: "cli-detach-refusal-before-journal", surface: RelaunchSurfaceCLI, agent: f.tmuxCodex, edit: func(r *RelaunchRouteRequest) { r.Detach = true }, pending: pending{on: true}, want: want{refusal: RelaunchRefusalDetachNeedsProcess}},
		{name: "cli-journal-not-asked-for-claude", surface: RelaunchSurfaceCLI, agent: f.tmuxClaude, pending: pending{on: true}, want: want{route: RelaunchRouteTmux}, wantAdmitAsked: 1},
		{name: "cli-process-claude", surface: RelaunchSurfaceCLI, agent: f.procClaude, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "cli-process-antigravity", surface: RelaunchSurfaceCLI, agent: f.procAgy, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "cli-process-codex", surface: RelaunchSurfaceCLI, agent: f.procCodex, want: want{route: RelaunchRouteProcess, processSource: true}, wantPendingAsked: 1},
		{name: "cli-process-detach", surface: RelaunchSurfaceCLI, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.Detach = true }, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "cli-process-prompt-is-the-process-routes", surface: RelaunchSurfaceCLI, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.PromptGiven = true }, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "cli-process-host-tmux", surface: RelaunchSurfaceCLI, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.Host = "tmux" }, want: want{route: RelaunchRouteHostChange}},
		{name: "cli-process-host-process", surface: RelaunchSurfaceCLI, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.Host = "process" }, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "cli-process-detach-host-tmux", surface: RelaunchSurfaceCLI, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.Detach, r.Host = true, "tmux" }, want: want{refusal: RelaunchRefusalDetachNeedsProcess}},
		{name: "cli-process-codex-journal-pending", surface: RelaunchSurfaceCLI, agent: f.procCodex, pending: pending{on: true}, want: want{route: RelaunchRouteCodexHostTransfer, pending: true}, wantPendingAsked: 1},
		{name: "cli-process-other-provider-falls-to-tmux", surface: RelaunchSurfaceCLI, agent: f.procOther, want: want{route: RelaunchRouteTmux}, wantAdmitAsked: 1},
		{name: "cli-process-other-provider-admitted", surface: RelaunchSurfaceCLI, agent: f.procOther, admitHandled: true, want: want{route: RelaunchRouteHandled}, wantAdmitAsked: 1},
		{name: "cli-ambiguous-process-panes-fall-to-tmux", surface: RelaunchSurfaceCLI, agent: f.ambiguous, want: want{route: RelaunchRouteTmux}, wantAdmitAsked: 1},
		{name: "cli-mixed-panes-is-one-process-pane", surface: RelaunchSurfaceCLI, agent: f.mixed, want: want{route: RelaunchRouteProcess, processSource: true}},
		// SDK.
		{name: "sdk-tmux-claude", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, want: want{route: RelaunchRouteTmux}},
		{name: "sdk-tmux-codex-no-journal", surface: RelaunchSurfaceSDK, agent: f.tmuxCodex, want: want{route: RelaunchRouteTmux}, wantPendingAsked: 1},
		{name: "sdk-tmux-host-tmux", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.Host = "tmux" }, want: want{route: RelaunchRouteTmux}},
		{name: "sdk-tmux-host-process", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.Host = "process" }, want: want{route: RelaunchRouteProcess}},
		{name: "sdk-tmux-detach", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.Detach = true }, want: want{refusal: RelaunchRefusalProcessInputs}},
		{name: "sdk-tmux-prompt", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.PromptGiven, r.PromptHasText = true, true }, want: want{refusal: RelaunchRefusalProcessInputs}},
		{name: "sdk-tmux-blank-prompt-is-still-a-process-input", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.PromptGiven = true }, want: want{refusal: RelaunchRefusalProcessInputs}},
		{name: "sdk-tmux-binding", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.BindingGiven = true }, want: want{refusal: RelaunchRefusalProcessInputs}},
		{name: "sdk-tmux-never-asks-admission", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, admitHandled: true, want: want{route: RelaunchRouteTmux}},
		{name: "sdk-codex-journal-pending", surface: RelaunchSurfaceSDK, agent: f.tmuxCodex, pending: pending{on: true}, want: want{route: RelaunchRouteProcess, pending: true}, wantPendingAsked: 1},
		{name: "sdk-journal-not-asked-for-claude", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, pending: pending{on: true}, want: want{route: RelaunchRouteTmux}},
		{name: "sdk-process-claude", surface: RelaunchSurfaceSDK, agent: f.procClaude, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "sdk-process-detach-and-prompt", surface: RelaunchSurfaceSDK, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.Detach, r.PromptGiven, r.PromptHasText = true, true, true }, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "sdk-process-host-tmux", surface: RelaunchSurfaceSDK, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.Host = "tmux" }, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "sdk-process-other-provider", surface: RelaunchSurfaceSDK, agent: f.procOther, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "sdk-ambiguous-process-panes", surface: RelaunchSurfaceSDK, agent: f.ambiguous, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "sdk-mixed-panes", surface: RelaunchSurfaceSDK, agent: f.mixed, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "sdk-host-lost-on-process-source", surface: RelaunchSurfaceSDK, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.AllowHostLost = true }, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "sdk-host-lost-host-process", surface: RelaunchSurfaceSDK, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.AllowHostLost, r.Host = true, "process" }, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "sdk-host-lost-host-tmux", surface: RelaunchSurfaceSDK, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.AllowHostLost, r.Host = true, "tmux" }, want: want{refusal: RelaunchRefusalHostLostScope, processSource: true}},
		{name: "sdk-host-lost-without-process-source", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.AllowHostLost = true }, want: want{refusal: RelaunchRefusalHostLostScope}},
		{name: "sdk-host-lost-with-journal", surface: RelaunchSurfaceSDK, agent: f.procCodex, edit: func(r *RelaunchRouteRequest) { r.AllowHostLost = true }, pending: pending{on: true}, want: want{refusal: RelaunchRefusalHostLostScope, processSource: true, pending: true}, wantPendingAsked: 1},
		{name: "sdk-prepare-same-host-claude", surface: RelaunchSurfaceSDK, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.Prepare, r.Detach = true, true }, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "sdk-prepare-blank-prompt", surface: RelaunchSurfaceSDK, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.Prepare, r.Detach, r.PromptGiven = true, true, true }, want: want{route: RelaunchRouteProcess, processSource: true}},
		{name: "sdk-prepare-prompt-text", surface: RelaunchSurfaceSDK, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) {
			r.Prepare, r.Detach, r.PromptGiven, r.PromptHasText = true, true, true, true
		}, want: want{refusal: RelaunchRefusalPrepareScope, processSource: true}},
		{name: "sdk-prepare-without-detach", surface: RelaunchSurfaceSDK, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.Prepare = true }, want: want{refusal: RelaunchRefusalPrepareScope, processSource: true}},
		{name: "sdk-prepare-codex", surface: RelaunchSurfaceSDK, agent: f.procCodex, edit: func(r *RelaunchRouteRequest) { r.Prepare, r.Detach = true, true }, want: want{refusal: RelaunchRefusalPrepareScope, processSource: true}, wantPendingAsked: 1},
		{name: "sdk-prepare-host-tmux", surface: RelaunchSurfaceSDK, agent: f.procClaude, edit: func(r *RelaunchRouteRequest) { r.Prepare, r.Detach, r.Host = true, true, "tmux" }, want: want{refusal: RelaunchRefusalPrepareScope, processSource: true}},
		{name: "sdk-prepare-without-process-source", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.Prepare, r.Detach = true, true }, want: want{refusal: RelaunchRefusalPrepareScope}},
		{name: "sdk-host-lost-is-judged-before-prepare", surface: RelaunchSurfaceSDK, agent: f.tmuxClaude, edit: func(r *RelaunchRouteRequest) { r.AllowHostLost, r.Prepare = true, true }, want: want{refusal: RelaunchRefusalHostLostScope}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var pendingAsked, admitAsked int
			req := RelaunchRouteRequest{
				Surface: tc.surface, Registry: f.reg, Target: tc.agent,
				PendingCodexTransfer: func() (bool, error) { pendingAsked++; return tc.pending.on, tc.pending.err },
				Admit:                func() (bool, error) { admitAsked++; return tc.admitHandled, tc.admitErr },
			}
			if tc.edit != nil {
				tc.edit(&req)
			}
			verdict, err := JudgeRelaunchRoute(req)
			if !errors.Is(err, tc.want.err) || (tc.want.err == nil && err != nil) {
				t.Fatalf("error = %v, want %v", err, tc.want.err)
			}
			got := want{route: verdict.Route, refusal: verdict.Refusal, processSource: verdict.ProcessSource, pending: verdict.PendingTransfer, err: err}
			if tc.want.err != nil && verdict.Route == "" {
				got.route = ""
			}
			if got != tc.want {
				t.Fatalf("verdict = %+v, want %+v", got, tc.want)
			}
			if pendingAsked != tc.wantPendingAsked || admitAsked != tc.wantAdmitAsked {
				t.Fatalf("hooks asked: pending=%d admit=%d, want pending=%d admit=%d", pendingAsked, admitAsked, tc.wantPendingAsked, tc.wantAdmitAsked)
			}
		})
	}
}

// TestJudgeRelaunchRouteSurfacesAgreeOnTheSharedShapes pins that the two
// surfaces take the same destination for the shapes they read alike, so the
// differences the table above lists are the whole of them.
func TestJudgeRelaunchRouteSurfacesAgreeOnTheSharedShapes(t *testing.T) {
	f := newRelaunchRouteFixture()
	processBound := func(route RelaunchRoute) bool {
		return route == RelaunchRouteProcess || route == RelaunchRouteHostChange || route == RelaunchRouteCodexHostTransfer
	}
	for _, tc := range []struct {
		name  string
		agent m.Agent
		host  string
		// sameDestination is whether both surfaces send it to a process route
		// or both to tmux; the shapes that differ are listed in the table.
		processBound bool
	}{
		{"tmux-claude", f.tmuxClaude, "", false},
		{"tmux-claude-host-tmux", f.tmuxClaude, "tmux", false},
		{"tmux-claude-host-process", f.tmuxClaude, "process", true},
		{"process-claude", f.procClaude, "", true},
		{"process-codex", f.procCodex, "", true},
		{"process-claude-host-tmux", f.procClaude, "tmux", true},
		{"process-claude-host-process", f.procClaude, "process", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, surface := range []RelaunchSurface{RelaunchSurfaceCLI, RelaunchSurfaceSDK} {
				verdict, err := JudgeRelaunchRoute(RelaunchRouteRequest{Surface: surface, Registry: f.reg, Target: tc.agent, Host: tc.host})
				if err != nil || verdict.Refusal != RelaunchRouteNoRefusal || processBound(verdict.Route) != tc.processBound {
					t.Fatalf("surface %d: %+v, %v; want process-bound=%t", surface, verdict, err, tc.processBound)
				}
			}
		})
	}
}

// TestRelaunchDetachNeedsProcess pins the one detach rule the CLI route
// judgment and the SDK adapter's process admission share.
func TestRelaunchDetachNeedsProcess(t *testing.T) {
	f := newRelaunchRouteFixture()
	for _, tc := range []struct {
		name   string
		agent  m.Agent
		host   string
		detach bool
		want   bool
	}{
		{"no-detach", f.tmuxClaude, "", false, false},
		{"tmux-source", f.tmuxClaude, "", true, true},
		{"tmux-source-to-process", f.tmuxClaude, "process", true, false},
		{"process-source", f.procClaude, "", true, false},
		{"process-source-to-tmux", f.procClaude, "tmux", true, true},
		{"ambiguous-source", f.ambiguous, "", true, true},
	} {
		if got := RelaunchDetachNeedsProcess(f.reg, tc.agent.Metadata.UID, tc.host, tc.detach); got != tc.want {
			t.Errorf("%s: %t, want %t", tc.name, got, tc.want)
		}
	}
}

type tmuxRelaunchFixture struct {
	reg   m.Registry
	agent m.Agent
	calls []string
}

func newTmuxRelaunchFixture(provider string, phase m.AgentPhase) *tmuxRelaunchFixture {
	f := &tmuxRelaunchFixture{reg: m.NewRegistry()}
	f.agent = m.Agent{
		Metadata: m.ObjectMeta{UID: "agent-uid", Name: "worker"},
		Spec:     m.AgentSpec{Provider: provider},
		Status:   m.AgentStatus{Phase: phase},
	}
	switch provider {
	case "claude":
		f.agent.Status.SessionRef = &m.AgentSessionRef{Provider: "claude", Claude: &m.ClaudeSessionRef{SessionID: "conversation"}}
	case "codex":
		f.agent.Status.SessionRef = &m.AgentSessionRef{Provider: "codex", Codex: &m.CodexSessionRef{ThreadID: "thread"}}
	}
	if phase == m.PhaseRunning {
		f.agent.Status.PaneRef = "pane-uid"
		f.reg.Panes = append(f.reg.Panes, m.Pane{Metadata: m.ObjectMeta{UID: "pane-uid", Name: "named-pane", OwnerRef: &m.OwnerRef{Kind: m.KindAgent, UID: "agent-uid"}}, Spec: m.PaneSpec{Role: m.PaneRoleAgent}})
	}
	return f
}

func (f *tmuxRelaunchFixture) request(settings AgentSettingsRequest, dryRun bool) TmuxRelaunchRequest {
	refuse := func(reason, detail string) error {
		f.calls = append(f.calls, "refuse:"+reason)
		return errors.New(reason + ": " + detail)
	}
	return TmuxRelaunchRequest{
		Registry: f.reg, Target: f.agent, Interaction: m.InteractionIdle,
		ProviderUnsupported: "provider-unsupported",
		Settings:            settings, DryRun: dryRun,
		Tokens: AgentRestartTokens{Busy: "busy", SelfTarget: "self", NoConversation: "no-conversation", Phase: func(p m.AgentPhase) string { return "is " + string(p) }},
		Refuse: refuse,
		Planning: AgentRestartPlanning{
			Predict: func(pane string) (AgentResumePlan, error) {
				f.calls = append(f.calls, "predict:"+pane)
				return AgentResumePlan{ProjectUID: "project"}, nil
			},
			ResolveSettings: func(AgentResumePlan, AgentSettingsRequest) (AgentSettingsLaunch, error) {
				f.calls = append(f.calls, "settings")
				return AgentSettingsLaunch{}, nil
			},
			PreflightCodex: func(AgentResumePlan, AgentSettingsLaunch) error { f.calls = append(f.calls, "codex"); return nil },
			SelfTarget:     func() error { f.calls = append(f.calls, "self"); return nil },
		},
	}
}

// TestJudgeTmuxRelaunchGates pins the order of the gates before a stop and the
// refusal each one makes.
func TestJudgeTmuxRelaunchGates(t *testing.T) {
	type edit func(*tmuxRelaunchFixture, *TmuxRelaunchRequest)
	cases := []struct {
		name     string
		provider string
		phase    m.AgentPhase
		edit     edit
		// wantErr is a substring of the refusal; wantCalls what ran, in order.
		wantErr   string
		wantCalls []string
		// launchOptions is a refusal that is a TmuxRelaunchLaunchOptionsError.
		launchOptions bool
	}{
		{name: "provider-unsupported", provider: "other", phase: m.PhaseOffline, wantErr: "provider-unsupported: is a \"other\" Agent", wantCalls: []string{"refuse:provider-unsupported"}},
		{name: "provider-unsupported-before-launch-options", provider: "other", phase: m.PhaseOffline, edit: func(_ *tmuxRelaunchFixture, r *TmuxRelaunchRequest) { r.Settings.Effort = "bogus" }, wantErr: "provider-unsupported", wantCalls: []string{"refuse:provider-unsupported"}},
		{name: "provider-from-session-ref", provider: "", phase: m.PhaseOffline, edit: func(f *tmuxRelaunchFixture, r *TmuxRelaunchRequest) {
			f.agent.Status.SessionRef = &m.AgentSessionRef{Provider: "claude", Claude: &m.ClaudeSessionRef{SessionID: "s"}}
			r.Target = f.agent
		}, wantCalls: []string{"predict:", "settings"}},
		{name: "launch-option-effort", provider: "claude", phase: m.PhaseOffline, edit: func(_ *tmuxRelaunchFixture, r *TmuxRelaunchRequest) { r.Settings.Effort = "bogus" }, wantErr: "effort", launchOptions: true},
		{name: "launch-option-model", provider: "codex", phase: m.PhaseOffline, edit: func(_ *tmuxRelaunchFixture, r *TmuxRelaunchRequest) { r.Settings.Model = "bad model" }, wantErr: "is not a model name", launchOptions: true},
		{name: "launch-option-prefix", provider: "claude", phase: m.PhaseOffline, edit: func(_ *tmuxRelaunchFixture, r *TmuxRelaunchRequest) {
			r.Settings.Effort, r.Fields = "bogus", AgentInputFields{Prefix: "RelaunchAgentRequest"}
		}, wantErr: "RelaunchAgentRequest", launchOptions: true},
		{name: "no-conversation", provider: "claude", phase: m.PhaseOffline, edit: func(f *tmuxRelaunchFixture, r *TmuxRelaunchRequest) {
			f.agent.Status.SessionRef = nil
			r.Target = f.agent
		}, wantErr: "no-conversation: has no provider conversation", wantCalls: []string{"refuse:no-conversation"}},
		{name: "phase-refused", provider: "claude", phase: m.PhasePending, wantErr: "no-conversation: is Pending", wantCalls: []string{"refuse:no-conversation"}},
		{name: "running-without-pane-row", provider: "claude", phase: m.PhaseRunning, edit: func(f *tmuxRelaunchFixture, r *TmuxRelaunchRequest) { r.Registry = m.NewRegistry() }, wantErr: "managed pane \"pane-uid\" is not in the registry", wantCalls: []string{"refuse:no-conversation"}},
		{name: "prediction-refused", provider: "claude", phase: m.PhaseOffline, edit: func(f *tmuxRelaunchFixture, r *TmuxRelaunchRequest) {
			r.Planning.Predict = func(string) (AgentResumePlan, error) {
				f.calls = append(f.calls, "predict")
				return AgentResumePlan{}, errors.New("no recipe")
			}
		}, wantErr: "no-conversation: cannot be resumed: no recipe", wantCalls: []string{"predict", "refuse:no-conversation"}},
		{name: "settings-refused", provider: "claude", phase: m.PhaseOffline, edit: func(f *tmuxRelaunchFixture, r *TmuxRelaunchRequest) {
			r.Planning.ResolveSettings = func(AgentResumePlan, AgentSettingsRequest) (AgentSettingsLaunch, error) {
				return AgentSettingsLaunch{}, errors.New("no settings")
			}
		}, wantErr: "no-conversation: cannot be resumed: no settings", wantCalls: []string{"predict:", "refuse:no-conversation"}},
		{name: "codex-preflight-before-self-target", provider: "codex", phase: m.PhaseRunning, edit: func(f *tmuxRelaunchFixture, r *TmuxRelaunchRequest) {
			r.Planning.PreflightCodex = func(AgentResumePlan, AgentSettingsLaunch) error {
				f.calls = append(f.calls, "codex")
				return errors.New("preflight")
			}
		}, wantErr: "preflight", wantCalls: []string{"predict:pane-uid", "settings", "codex"}},
		{name: "self-target-last", provider: "claude", phase: m.PhaseRunning, edit: func(f *tmuxRelaunchFixture, r *TmuxRelaunchRequest) {
			r.Planning.SelfTarget = func() error { f.calls = append(f.calls, "self"); return errors.New("self target") }
		}, wantErr: "self target", wantCalls: []string{"predict:pane-uid", "settings", "self"}},
		{name: "offline-claude-skips-self-target", provider: "claude", phase: m.PhaseOffline, wantCalls: []string{"predict:", "settings"}},
		{name: "running-codex", provider: "codex", phase: m.PhaseRunning, wantCalls: []string{"predict:pane-uid", "settings", "codex", "self"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newTmuxRelaunchFixture(tc.provider, tc.phase)
			req := f.request(AgentSettingsRequest{}, false)
			if tc.edit != nil {
				tc.edit(f, &req)
			}
			_, err := JudgeTmuxRelaunch(req)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("error = %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
			var options *TmuxRelaunchLaunchOptionsError
			if errors.As(err, &options) != tc.launchOptions {
				t.Fatalf("launch options error = %t, want %t (%v)", !tc.launchOptions, tc.launchOptions, err)
			}
			if !reflect.DeepEqual(f.calls, tc.wantCalls) {
				t.Fatalf("calls = %v, want %v", f.calls, tc.wantCalls)
			}
		})
	}
}

// TestJudgeTmuxRelaunchDisposition pins the plan, the disposition and the
// confirmation a judgment that passed every gate reports.
func TestJudgeTmuxRelaunchDisposition(t *testing.T) {
	for _, tc := range []struct {
		name        string
		phase       m.AgentPhase
		interaction m.AgentInteractionKind
		settings    AgentSettingsRequest
		reasons     []string
		dryRun      bool
		want        string
		confirm     bool
		wantPaneUID string
		wantName    string
	}{
		{name: "running-unchanged", phase: m.PhaseRunning, interaction: m.InteractionIdle, want: "unchanged", wantPaneUID: "pane-uid", wantName: "named-pane"},
		{name: "running-unchanged-dry-run", phase: m.PhaseRunning, interaction: m.InteractionIdle, dryRun: true, want: "unchanged", wantPaneUID: "pane-uid", wantName: "named-pane"},
		{name: "running-model-always-restarts", phase: m.PhaseRunning, interaction: m.InteractionIdle, settings: AgentSettingsRequest{Model: "same"}, want: "restarted", wantPaneUID: "pane-uid", wantName: "named-pane"},
		{name: "running-model-dry-run", phase: m.PhaseRunning, interaction: m.InteractionIdle, settings: AgentSettingsRequest{Model: "same"}, dryRun: true, want: "would-restart", wantPaneUID: "pane-uid", wantName: "named-pane"},
		{name: "running-reason-restarts", phase: m.PhaseRunning, interaction: m.InteractionResponseComplete, reasons: []string{agentsettings.ReasonModelChanged}, want: "restarted", wantPaneUID: "pane-uid", wantName: "named-pane"},
		{name: "running-busy-needs-confirmation", phase: m.PhaseRunning, interaction: m.InteractionUnknown, settings: AgentSettingsRequest{Model: "same"}, dryRun: true, want: "would-restart", confirm: true, wantPaneUID: "pane-uid", wantName: "named-pane"},
		{name: "offline-resumes", phase: m.PhaseOffline, interaction: m.InteractionUnknown, want: "resumed"},
		{name: "offline-dry-run", phase: m.PhaseOffline, interaction: m.InteractionUnknown, dryRun: true, want: "would-resume"},
		{name: "failed-resumes", phase: m.PhaseFailed, interaction: m.InteractionIdle, want: "resumed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTmuxRelaunchFixture("claude", tc.phase)
			req := f.request(tc.settings, tc.dryRun)
			req.Interaction = tc.interaction
			req.Planning.ResolveSettings = func(AgentResumePlan, AgentSettingsRequest) (AgentSettingsLaunch, error) {
				var launch AgentSettingsLaunch
				launch.Resolution.Reasons = tc.reasons
				return launch, nil
			}
			judgment, err := JudgeTmuxRelaunch(req)
			if err != nil {
				t.Fatal(err)
			}
			if judgment.Disposition != tc.want || judgment.ConfirmationRequired != tc.confirm {
				t.Fatalf("disposition = %q confirm = %t, want %q %t", judgment.Disposition, judgment.ConfirmationRequired, tc.want, tc.confirm)
			}
			plan := judgment.Plan
			if plan.Running != (tc.phase == m.PhaseRunning) || plan.PaneUID != tc.wantPaneUID || plan.PaneName != tc.wantName || plan.Provider != "claude" || plan.Interaction != tc.interaction || plan.Resume.ProjectUID != "project" {
				t.Fatalf("plan = %+v", plan)
			}
		})
	}
}
