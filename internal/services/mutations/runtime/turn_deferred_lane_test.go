package runtime

import (
	"errors"
	"os"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
)

// deferredLaneFixture is one registry with one Offline Agent of the given
// provider. With a process Pane it is a resume candidate (the token is empty);
// without one the Agent is not.
func deferredLaneFixture(provider string, candidate bool) (coremetadata.Registry, coremetadata.Agent) {
	const uid = "agent-lane"
	agent := coremetadata.Agent{
		Metadata: coremetadata.ObjectMeta{UID: uid},
		Spec:     coremetadata.AgentSpec{Provider: provider},
		Status:   coremetadata.AgentStatus{Phase: coremetadata.PhaseOffline},
	}
	registry := coremetadata.NewRegistry()
	registry.Agents = append(registry.Agents, agent)
	if candidate {
		registry.Panes = append(registry.Panes, coremetadata.Pane{
			Metadata: coremetadata.ObjectMeta{UID: "pane-lane", OwnerRef: &coremetadata.OwnerRef{Kind: coremetadata.KindAgent, UID: uid}},
			Spec:     coremetadata.PaneSpec{Runtime: coremetadata.PaneRuntimeSpec{Kind: coremetadata.RuntimeProcess}},
			Status: coremetadata.PaneStatus{ProcessSession: &coremetadata.ProcessSessionRecord{
				Provider:    provider,
				Binding:     coremetadata.ProcessBinding{AgentUID: uid, PaneUID: "pane-lane"},
				ResumeState: coremetadata.ProcessResumable,
			}},
		})
	}
	return registry, agent
}

func TestJudgeDeferredFirstInputTable(t *testing.T) {
	live, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	dead := live
	dead.Start = "dead-" + live.Start
	liveClaim := DeferredClaimRecord{Nonce: "nonce", Process: live}
	errRead := errors.New("claim unreadable")

	tests := []struct {
		name      string
		action    string
		provider  string
		candidate bool
		claim     DeferredClaimRecord
		readErr   error
		wantLane  DeferredFirstInputLane
		wantReads int
		wantErr   error
		wantClaim DeferredClaimRecord
	}{
		{name: "steer never reads the claim", action: "steer", provider: "claude", candidate: true, claim: liveClaim, wantLane: DeferredFirstInputOrdinary},
		{name: "deliver never reads the claim", action: "deliver", provider: "claude", candidate: true, claim: liveClaim, wantLane: DeferredFirstInputOrdinary},
		{name: "empty action never reads the claim", action: "", provider: "claude", candidate: true, claim: liveClaim, wantLane: DeferredFirstInputOrdinary},
		{name: "codex live claim takes the deferred lane", action: "start", provider: "codex", candidate: true, claim: liveClaim, wantLane: DeferredFirstInputDeferred, wantReads: 1, wantClaim: liveClaim},
		{name: "another provider never reads the claim", action: "start", provider: "other", candidate: true, claim: liveClaim, wantLane: DeferredFirstInputOrdinary},
		{name: "non candidate start never reads the claim", action: "start", provider: "claude", candidate: false, claim: liveClaim, wantLane: DeferredFirstInputOrdinary},
		{name: "claim read error is returned as read", action: "start", provider: "claude", candidate: true, readErr: errRead, wantLane: DeferredFirstInputOrdinary, wantReads: 1, wantErr: errRead},
		{name: "absent claim is ordinary", action: "start", provider: "claude", candidate: true, wantLane: DeferredFirstInputOrdinary, wantReads: 1},
		{name: "stop requested claim is ordinary", action: "start", provider: "claude", candidate: true, claim: DeferredClaimRecord{Nonce: "nonce", Process: live, StopRequested: true}, wantLane: DeferredFirstInputOrdinary, wantReads: 1, wantClaim: DeferredClaimRecord{Nonce: "nonce", Process: live, StopRequested: true}},
		{name: "dead claimant is ordinary", action: "start", provider: "claude", candidate: true, claim: DeferredClaimRecord{Nonce: "nonce", Process: dead}, wantLane: DeferredFirstInputOrdinary, wantReads: 1, wantClaim: DeferredClaimRecord{Nonce: "nonce", Process: dead}},
		{name: "live claim takes the deferred lane", action: "start", provider: "claude", candidate: true, claim: liveClaim, wantLane: DeferredFirstInputDeferred, wantReads: 1, wantClaim: liveClaim},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			registry, agent := deferredLaneFixture(tc.provider, tc.candidate)
			reads := 0
			verdict, err := JudgeDeferredFirstInput(DeferredFirstInputJudgment{
				Action:   tc.action,
				Registry: registry,
				Agent:    agent,
				ReadClaim: func() (DeferredClaimRecord, error) {
					reads++
					return tc.claim, tc.readErr
				},
			})
			if err != tc.wantErr {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if verdict.Lane != tc.wantLane {
				t.Fatalf("lane = %q, want %q", verdict.Lane, tc.wantLane)
			}
			if reads != tc.wantReads {
				t.Fatalf("claim reads = %d, want %d", reads, tc.wantReads)
			}
			if verdict.Claim != tc.wantClaim {
				t.Fatalf("claim = %+v, want %+v", verdict.Claim, tc.wantClaim)
			}
		})
	}
}

func TestDeferredClaimStartsFirstInput(t *testing.T) {
	live, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if !DeferredClaimStartsFirstInput(DeferredClaimRecord{Nonce: "nonce", Process: live}) {
		t.Fatal("a live claimant without a stop request must start the first input")
	}
	if DeferredClaimStartsFirstInput(DeferredClaimRecord{Nonce: "nonce", Process: live, StopRequested: true}) {
		t.Fatal("a stop request must not start the first input")
	}
	if DeferredClaimStartsFirstInput(DeferredClaimRecord{}) {
		t.Fatal("an absent claim must not start the first input")
	}
}
