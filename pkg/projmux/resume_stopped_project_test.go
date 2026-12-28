package projmux

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/aisessions"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// A stopped Project has no tmux session. ResumeAgent and a resume intent each
// start it again: the first rebinds the same Agent to its conversation, the
// second continues a conversation in a new Agent, and neither needs the
// Project started first.
func TestResumeIntoStoppedProject(t *testing.T) {
	f := newWindowIntentFixture(t)
	ctx := context.Background()
	f.useResumeCatalog(nil)
	project := "uid:" + f.project
	resumeIntent := func(name, conversation string) core.WindowCreateIntent {
		t.Helper()
		f.writeClaudeResumeSession(t, conversation, f.workspace, time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC))
		return f.intent(&core.WindowIntentAgent{Name: name, Resume: &core.ResumeSelection{Provider: "claude", Conversation: conversation, Source: aisessions.SourceClaudeTranscript, Cwd: f.workspace}})
	}
	sessions := func() []string { return strings.Fields(f.run("list-sessions", "-F", "#{session_name}")) }
	stop := func() {
		t.Helper()
		if result, err := f.c.StopProject(ctx, core.StopProjectRequest{Ref: project}); err != nil || !result.Stopped {
			t.Fatalf("stop Project: %+v %v", result, err)
		}
		if got := sessions(); len(got) != 1 || got[0] != "control" {
			t.Fatalf("sessions after the stop: %q", got)
		}
		var refusal *Refusal
		if _, err := f.c.StopProject(ctx, core.StopProjectRequest{Ref: project}); !errors.As(err, &refusal) || refusal.Code != CodeProjectNotLive {
			t.Fatalf("the Project is not stopped: %v", err)
		}
	}
	requireLive := func(agentUID, paneID, conversation string) {
		t.Helper()
		if got := sessions(); len(got) != 2 {
			t.Fatalf("sessions after the resume: %q", got)
		}
		reg := f.registry(t)
		agent, ok := reg.Agent(agentUID)
		if !ok || agent.Status.Phase != metadata.PhaseRunning || agent.Status.SessionRef == nil || agent.Status.SessionRef.Claude == nil || agent.Status.SessionRef.Claude.SessionID != conversation {
			t.Fatalf("resumed Agent %+v", agent)
		}
		if got := f.run("display-message", "-p", "-t", paneID, "#{pane_id} #{pane_current_path}"); got != paneID+" "+f.workspace {
			t.Fatalf("resumed Pane %q", got)
		}
	}

	const first, second = "11111111-2222-4333-8444-000000000070", "11111111-2222-4333-8444-000000000071"
	created, err := f.c.CreateWindowFromIntent(ctx, resumeIntent("first", first))
	if err != nil {
		t.Fatal(err)
	}
	agentUID := created.Agent.Metadata.UID
	stop()
	reg := f.registry(t)
	if agent, ok := reg.Agent(agentUID); !ok || agent.Status.Phase == metadata.PhaseRunning {
		t.Fatalf("Agent of the stopped Project %+v", agent)
	}
	resumed, err := f.c.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:" + agentUID})
	if err != nil {
		t.Fatalf("ResumeAgent in a stopped Project: %v", err)
	}
	if resumed.Agent.Metadata.UID != agentUID || resumed.Agent.Metadata.Name != "first" {
		t.Fatalf("ResumeAgent answered %+v", resumed.Agent.Metadata)
	}
	requireLive(agentUID, resumed.PaneID, first)

	stop()
	continued, err := f.c.CreateWindowFromIntent(ctx, resumeIntent("second", second))
	if err != nil {
		t.Fatalf("resume intent in a stopped Project: %v", err)
	}
	requireAgentOnlyWindow(t, f.registry(t), continued)
	if continued.Agent.Metadata.UID == agentUID || continued.Agent.Metadata.Name != "second" {
		t.Fatalf("resume intent answered %+v", continued.Agent.Metadata)
	}
	requireLive(continued.Agent.Metadata.UID, continued.PaneID, second)
}
