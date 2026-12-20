package app

import (
	"context"
	"errors"
	"flag"
	"io"
	"path/filepath"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// TestResumeAgentPlanRefusalSDKCLIClassification pins that one Offline tmux
// Agent without a session ref is refused by the shared resume judgment for the
// CLI as a plain error and for the SDK as CodeResumePlanInvalid.
func TestResumeAgentPlanRefusalSDKCLIClassification(t *testing.T) {
	home := sdkAgentHome(t)
	state := filepath.Join(t.TempDir(), "projmux")
	config := filepath.Join(t.TempDir(), "projmux")
	root := t.TempDir()
	client, err := projmux.NewClient(projmux.Options{StateDir: state, ConfigDir: config, HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.CreateProject(context.Background(), core.CreateProjectRequest{Root: root, Name: "sample"}); err != nil {
		t.Fatal(err)
	}
	window := projectRegistry(t, state).Windows[0].Metadata.UID
	uid := seedSDKResumeAgent(t, state, window, "claude", root, metadata.PhaseOffline)
	_, err = store.NewStore(store.PathFor(state)).Update(func(reg *metadata.Registry) error {
		agent, _ := reg.Agent(uid)
		agent.Status.SessionRef = nil
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	registry := projectRegistry(t, state)
	agent, _ := registry.Agent(uid)
	command := &agentCommand{resolveWorkspace: resolveAgentWorkspaceFor}
	cliErr := command.resumeResolvedAgent(flag.NewFlagSet("resume", flag.ContinueOnError), resourceQueryFlags{}, registry, agent, "", "", false, nil, io.Discard, io.Discard)
	if cliErr == nil || metadata.IsUsageError(cliErr) || !strings.Contains(cliErr.Error(), "no provider session ref") {
		t.Fatalf("CLI error = %v, want a plain no-session-ref refusal", cliErr)
	}
	_, sdkErr := client.ResumeAgent(context.Background(), core.ResumeAgentRequest{Ref: "uid:" + uid})
	var refusal *projmux.Refusal
	if !errors.As(sdkErr, &refusal) || refusal.Code != projmux.CodeResumePlanInvalid || !strings.Contains(sdkErr.Error(), "no provider session ref") {
		t.Fatalf("SDK error = %v, want %s", sdkErr, projmux.CodeResumePlanInvalid)
	}
}
