package agentmessages

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// A claim an explicit resume is ending takes nothing more: a send that meets it
// accepts no record, so none is lost with the claim.
func TestSendDeferredAcceptsNothingForAClaimBeingEnded(t *testing.T) {
	binding := metadata.ProcessBinding{HostInstanceID: "host", ProjectUID: "project", WindowUID: "window", AgentUID: "agent", PaneUID: "pane", Generation: "generation", OperationID: "op"}
	agent := metadata.Agent{Metadata: metadata.ObjectMeta{UID: "agent", Name: "agent"}}
	agent.Spec.Provider = "claude"
	agent.Status.PaneRef, agent.Status.Phase = "pane", metadata.PhaseOffline
	pane := metadata.Pane{Metadata: metadata.ObjectMeta{UID: "pane", OwnerRef: &metadata.OwnerRef{Kind: metadata.KindAgent, UID: "agent"}}}
	pane.Spec.Runtime.Kind = metadata.RuntimeProcess
	pane.Status.ProcessSession = &metadata.ProcessSessionRecord{Provider: "claude", Binding: binding, SessionID: "session", ResumeState: metadata.ProcessResumable}
	registry := metadata.Registry{Agents: []metadata.Agent{agent}, Panes: []metadata.Pane{pane}}
	own, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	s := Service{RegistryPath: filepath.Join(state, "metadata", "registry.json"), Store: store.NewStore(state), Now: time.Now,
		LoadRegistry: func() (metadata.Registry, error) { return registry, nil },
		NewRef:       func(prefix string) string { return prefix + "-new" }}
	claimPath := runtime.DeferredClaimPath(s.RegistryPath, "agent")
	if err = os.MkdirAll(filepath.Dir(claimPath), 0o700); err != nil {
		t.Fatal(err)
	}
	record := runtime.DeferredClaimRecord{Version: 1, Agent: "agent", Binding: binding, Provider: "claude", Session: "session", Process: own, Nonce: "claim", Detached: true, StopRequested: true}
	if err = runtime.WriteDeferredClaim(claimPath, record); err != nil {
		t.Fatal(err)
	}
	source := metadata.Agent{Metadata: metadata.ObjectMeta{UID: "source"}}
	handled, err := s.SendDeferred(context.Background(), registry, source, agent, metadata.AgentRouteRef{AgentUID: "source"}, "message-late", "", "late", time.Minute, nil, nil)
	if handled || err != nil {
		t.Fatalf("send to a claim being ended = %v, %v", handled, err)
	}
	if _, found, err := s.Store.Get("message-late"); err != nil || found {
		t.Fatalf("record accepted for a claim being ended: %v, %v", found, err)
	}
}
