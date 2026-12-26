package app

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// Without a claim there is nothing to end, and nothing else is read: a resume
// of an Agent that never slept needs no more of its command than before.
func TestEndSleepClaimReadsNothingWithoutAClaim(t *testing.T) {
	path := intmetadata.PathFor(t.TempDir())
	command := &agentCommand{messagePaths: agentMessagePaths{registryPath: path},
		loadRegistry: func() (coremetadata.Registry, error) {
			t.Fatal("the Registry was read with no claim")
			return coremetadata.Registry{}, nil
		}}
	if woke, err := command.endSleepClaim(context.Background(), "agent"); woke || err != nil {
		t.Fatalf("end with no claim = %v, %v", woke, err)
	}
}

// An explicit resume or relaunch ends the claim a sleep made, but not while the
// claim has a message to wake for: that message would stay behind.
func TestEndSleepClaimLeavesAClaimThatHasAMessage(t *testing.T) {
	state := t.TempDir()
	path := intmetadata.PathFor(state)
	claimPath := mutationruntime.DeferredClaimPath(path, "agent")
	// The claimant removes its claim on SIGTERM, as a sleeping owner does.
	claimant := exec.Command("sh", "-c", `trap 'rm -f "$1"; exit 0' TERM; echo up; sleep 30 & wait`, "sh", claimPath)
	up, err := claimant.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = claimant.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	t.Cleanup(func() { _ = claimant.Process.Kill(); <-ended })
	if _, err = up.Read(make([]byte, 3)); err != nil {
		t.Fatal(err)
	}
	go func() { defer close(ended); _ = claimant.Wait() }()
	identity, _, err := localipc.Process(claimant.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	binding := coremetadata.ProcessBinding{HostInstanceID: "host", ProjectUID: "project", WindowUID: "window", AgentUID: "agent", PaneUID: "pane", Generation: "generation", OperationID: "op"}
	code := 0
	wait := &coremetadata.TerminationEvidence{Source: coremetadata.TerminationSourceSupervisor, Classification: coremetadata.TerminationNormal, ObservedAt: time.Now(), AgentUID: "agent", PaneUID: "pane", Generation: "generation", OperationID: "op", ExitCode: &code}
	agent := coremetadata.Agent{Metadata: coremetadata.ObjectMeta{UID: "agent", Name: "agent", OwnerRef: &coremetadata.OwnerRef{Kind: coremetadata.KindWindow, UID: "window"}}}
	agent.Spec.Provider = "claude"
	agent.Status.PaneRef, agent.Status.Phase, agent.Status.LastTermination = "pane", coremetadata.PhaseOffline, wait
	pane := coremetadata.Pane{Metadata: coremetadata.ObjectMeta{UID: "pane", Name: "pane", OwnerRef: &coremetadata.OwnerRef{Kind: coremetadata.KindAgent, UID: "agent"}}}
	pane.Spec.Runtime.Kind = coremetadata.RuntimeProcess
	pane.Status.ProcessSession = &coremetadata.ProcessSessionRecord{Provider: "claude", Binding: binding, SessionID: "session", ConnectionID: "op", ResumeState: coremetadata.ProcessResumable}
	pane.Status.LastTermination = wait
	registry := coremetadata.Registry{Agents: []coremetadata.Agent{agent}, Panes: []coremetadata.Pane{pane}}
	child := identity
	child.Start += "-provider"
	if err = mutationruntime.WriteProcessRetirement(path, coremetadata.ProcessActivation{Binding: binding, HostProcess: identity, Child: child}, wait); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(claimPath), 0o700); err != nil {
		t.Fatal(err)
	}
	record := mutationruntime.DeferredClaimRecord{Version: 1, Agent: "agent", Binding: binding, Provider: "claude", Session: "session", Process: identity, Nonce: "claim", Detached: true}
	if err = mutationruntime.WriteDeferredClaim(claimPath, record); err != nil {
		t.Fatal(err)
	}
	store := messagestore.NewStore(state)
	now := time.Now().UTC()
	envelope := coremessage.Envelope{Version: coremessage.Version, MessageRef: "message-held", ConversationRef: "conversation-held", Authority: coremessage.PeerAuthority(), Payload: "wake", AcceptedAt: now, Deadline: now.Add(time.Minute),
		Source: coremessage.Route{AgentUID: "source", PaneUID: "pane-source", ActivationGeneration: "gen-source", Provider: "claude", Incarnation: "route-source"},
		Target: coremessage.Route{AgentUID: "agent", PaneUID: "pane", ActivationGeneration: "generation", Provider: "claude", Incarnation: "route-target"}}
	held, _, err := store.PutAccepted(envelope, "claude-coordination")
	if err != nil {
		t.Fatal(err)
	}
	command := &agentCommand{messageStore: store, messagePaths: agentMessagePaths{registryPath: path},
		loadRegistry: func() (coremetadata.Registry, error) { return registry.Clone(), nil }}
	// The owner publishes its claim before it holds what was accepted meanwhile.
	woke, err := command.endSleepClaim(context.Background(), "agent")
	if woke || !errors.Is(err, processhost.ErrBusy) {
		t.Fatalf("end of a claim with a message not held yet = %v, %v", woke, err)
	}
	if _, _, err = store.Apply("message-held", coremessage.Event{Kind: coremessage.EventHold, ObservedAt: now, Reason: deferredHoldReason, MessageRef: "message-held", ConversationRef: "conversation-held", Target: held.Envelope.Target}); err != nil {
		t.Fatal(err)
	}
	woke, err = command.endSleepClaim(context.Background(), "agent")
	if woke || !errors.Is(err, processhost.ErrBusy) {
		t.Fatalf("end of a claim with a held message = %v, %v", woke, err)
	}
	// Moving the Agent to tmux ends the claim the same way, so it waits too.
	err = command.rebindRetiredProcessToTmux(agentResumePlan{agentUID: "agent"}, io.Discard, io.Discard)
	if !errors.Is(err, processhost.ErrBusy) {
		t.Fatalf("move to tmux of a waking Agent = %v", err)
	}
	if kept, readErr := readDeferredClaim(claimPath); readErr != nil || kept != record {
		t.Fatalf("claim = %+v, %v", kept, readErr)
	}
	if _, _, err = store.Apply("message-held", coremessage.Event{Kind: coremessage.EventFail, ObservedAt: now, Reason: "fixture", MessageRef: "message-held", ConversationRef: "conversation-held", Target: held.Envelope.Target}); err != nil {
		t.Fatal(err)
	}
	if woke, err = command.endSleepClaim(context.Background(), "agent"); !woke || err != nil {
		t.Fatalf("end of a sleeping claim = %v, %v", woke, err)
	}
	<-ended
	// Nothing is left to end.
	if woke, err = command.endSleepClaim(context.Background(), "agent"); woke || err != nil {
		t.Fatalf("second end = %v, %v", woke, err)
	}
}
