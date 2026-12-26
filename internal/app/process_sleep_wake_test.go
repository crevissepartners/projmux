package app

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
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
	if woke, err := command.endSleepClaim(context.Background(), "agent", nil); woke || err != nil {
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
	// Its own group, so the cleanup takes the shell's sleep with it.
	claimant.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	up, err := claimant.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = claimant.Start(); err != nil {
		t.Fatal(err)
	}
	// The Wait starts after the ready line or, when that never comes, in the
	// cleanup, so a failed read cannot leave the cleanup waiting.
	ended := make(chan struct{})
	var wait sync.Once
	reap := func() {
		wait.Do(func() { go func() { defer close(ended); _ = claimant.Wait() }() })
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-claimant.Process.Pid, syscall.SIGKILL)
		reap()
		<-ended
	})
	if _, err = up.Read(make([]byte, 3)); err != nil {
		t.Fatal(err)
	}
	reap()
	identity, _, err := localipc.Process(claimant.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	binding := coremetadata.ProcessBinding{HostInstanceID: "host", ProjectUID: "project", WindowUID: "window", AgentUID: "agent", PaneUID: "pane", Generation: "generation", OperationID: "op"}
	code := 0
	ending := &coremetadata.TerminationEvidence{Source: coremetadata.TerminationSourceSupervisor, Classification: coremetadata.TerminationNormal, ObservedAt: time.Now(), AgentUID: "agent", PaneUID: "pane", Generation: "generation", OperationID: "op", ExitCode: &code}
	agent := coremetadata.Agent{Metadata: coremetadata.ObjectMeta{UID: "agent", Name: "agent", OwnerRef: &coremetadata.OwnerRef{Kind: coremetadata.KindWindow, UID: "window"}}}
	agent.Spec.Provider = "claude"
	agent.Status.PaneRef, agent.Status.Phase, agent.Status.LastTermination = "pane", coremetadata.PhaseOffline, ending
	pane := coremetadata.Pane{Metadata: coremetadata.ObjectMeta{UID: "pane", Name: "pane", OwnerRef: &coremetadata.OwnerRef{Kind: coremetadata.KindAgent, UID: "agent"}}}
	pane.Spec.Runtime.Kind = coremetadata.RuntimeProcess
	pane.Status.ProcessSession = &coremetadata.ProcessSessionRecord{Provider: "claude", Binding: binding, SessionID: "session", ConnectionID: "op", ResumeState: coremetadata.ProcessResumable}
	pane.Status.LastTermination = ending
	registry := coremetadata.Registry{Agents: []coremetadata.Agent{agent}, Panes: []coremetadata.Pane{pane}}
	child := identity
	child.Start += "-provider"
	if err = mutationruntime.WriteProcessRetirement(path, coremetadata.ProcessActivation{Binding: binding, HostProcess: identity, Child: child}, ending); err != nil {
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
	woke, err := command.endSleepClaim(context.Background(), "agent", nil)
	if woke || !errors.Is(err, processhost.ErrBusy) {
		t.Fatalf("end of a claim with a message not held yet = %v, %v", woke, err)
	}
	if _, _, err = store.Apply("message-held", coremessage.Event{Kind: coremessage.EventHold, ObservedAt: now, Reason: deferredHoldReason, MessageRef: "message-held", ConversationRef: "conversation-held", Target: held.Envelope.Target}); err != nil {
		t.Fatal(err)
	}
	woke, err = command.endSleepClaim(context.Background(), "agent", nil)
	if woke || !errors.Is(err, processhost.ErrBusy) {
		t.Fatalf("end of a claim with a held message = %v, %v", woke, err)
	}
	// Moving the Agent to tmux ends the claim the same way, so it waits too.
	err = command.rebindRetiredProcessToTmux(context.Background(), agentResumePlan{agentUID: "agent"}, io.Discard, io.Discard)
	if !errors.Is(err, processhost.ErrBusy) {
		t.Fatalf("move to tmux of a waking Agent = %v", err)
	}
	if kept, readErr := readDeferredClaim(claimPath); readErr != nil || kept != record {
		t.Fatalf("claim = %+v, %v", kept, readErr)
	}
	if _, _, err = store.Apply("message-held", coremessage.Event{Kind: coremessage.EventFail, ObservedAt: now, Reason: "fixture", MessageRef: "message-held", ConversationRef: "conversation-held", Target: held.Envelope.Target}); err != nil {
		t.Fatal(err)
	}
	// A command planned against an older generation, or against other settings,
	// leaves the claim as it is: the next message still wakes the Agent.
	planned := processResumeCandidate{Agent: agent.Clone(), Pane: pane.Clone(), Record: *pane.Status.ProcessSession.Clone()}
	older, reconfigured := planned, planned
	older.Record.Binding.Generation = "earlier"
	reconfigured.Agent = agent.Clone()
	reconfigured.Agent.Metadata.Annotations = map[string]string{"changed": "since"}
	for name, stale := range map[string]processResumeCandidate{"older generation": older, "other settings": reconfigured} {
		if woke, err = command.endSleepClaim(context.Background(), "agent", &stale); woke || !errors.Is(err, processhost.ErrStale) {
			t.Fatalf("%s ended the claim = %v, %v", name, woke, err)
		}
		if kept, readErr := readDeferredClaim(claimPath); readErr != nil || kept != record {
			t.Fatalf("%s: claim = %+v, %v", name, kept, readErr)
		}
	}
	// A move cancelled while it waits for the claim guard stops nothing.
	unlock, err := lockDeferredClaim(claimPath)
	if err != nil {
		t.Fatal(err)
	}
	moving, cancel := context.WithCancel(context.Background())
	moved := make(chan error, 1)
	go func() {
		moved <- command.rebindRetiredProcessToTmux(moving, agentResumePlan{agentUID: "agent"}, io.Discard, io.Discard)
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	time.Sleep(100 * time.Millisecond)
	unlock()
	if err = <-moved; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled move = %v", err)
	}
	if kept, readErr := readDeferredClaim(claimPath); readErr != nil || kept != record {
		t.Fatalf("cancelled move: claim = %+v, %v", kept, readErr)
	}
	if woke, err = command.endSleepClaim(context.Background(), "agent", &planned); !woke || err != nil {
		t.Fatalf("end of a sleeping claim = %v, %v", woke, err)
	}
	<-ended
	// Nothing is left to end.
	if woke, err = command.endSleepClaim(context.Background(), "agent", &planned); woke || err != nil {
		t.Fatalf("second end = %v, %v", woke, err)
	}
}
