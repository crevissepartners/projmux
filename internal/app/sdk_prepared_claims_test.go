package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func preparedClaimOwner(t *testing.T) metadata.ProcessIdentity {
	t.Helper()
	self, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	return self
}

func writePreparedClaim(t *testing.T, f resumeDryRunFixture, record deferredClaimRecord) string {
	t.Helper()
	path := f.command.deferredClaimPath(f.uid)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeDeferredClaim(path, record); err != nil {
		t.Fatal(err)
	}
	return path
}

// Preview and the two observations available to callers (claim and exact
// Pane) must agree with the legacy resume path under the same evidence.
func TestPreparedResumeObservesClaimAndExactOwner(t *testing.T) {
	self := preparedClaimOwner(t)
	dead := self
	dead.Start += "-gone"
	for _, owner := range []struct {
		name string
		id   metadata.ProcessIdentity
	}{
		{name: "retired"},
		{name: "live owner", id: self},
		{name: "dead owner", id: dead},
	} {
		t.Run(owner.name, func(t *testing.T) {
			f := newResumeDryRunFixture(t, func(_ *metadata.Registry, agent *metadata.Agent, pane *metadata.Pane) {
				if owner.id == (metadata.ProcessIdentity{}) {
					return
				}
				b := pane.Status.ProcessSession.Binding
				pane.Status.ProcessSession.ResumeState = metadata.ProcessResumeUnknown
				pane.Status.Activation = metadata.PaneActivation{Kind: metadata.RuntimeProcess, Generation: b.Generation, AgentUID: b.AgentUID, OperationID: b.OperationID,
					Process: &metadata.ProcessActivation{Binding: b, HostProcess: owner.id, Child: owner.id}}
				agent.Status.Phase = metadata.PhaseRunning
			})
			ctx := t.Context()
			prepared, revision, err := f.client.PrepareRegistrySnapshot(ctx, nil)
			if err != nil || revision.Identity == nil {
				t.Fatalf("prepare: %+v %v", revision, err)
			}
			rows := prepared.Snapshot()
			reg, err := f.command.loadRegistry()
			if err != nil {
				t.Fatal(err)
			}
			ref := "uid:" + f.uid
			previewReq := core.PreviewResumeRequest{Refs: []string{ref}}
			claimReq := projmux.DeferredClaimRequest{Ref: ref, Prepared: prepared}
			type observation struct {
				preview              core.AgentResumePreview
				liveClaim, liveOwner bool
			}
			observe := func(present, active bool) observation {
				t.Helper()
				before := deferredStateFiles(t, f.state)
				claim, err := f.client.ReadDeferredClaimState(ctx, claimReq)
				legacyClaimErr := f.command.checkDeferredClaim(f.uid, nil)
				if err != nil || claim.AgentUID != f.uid || claim.Present != present || claim.Live != active ||
					claim.Live != (legacyClaimErr != nil && strings.HasPrefix(legacyClaimErr.Error(), processResumeOwned+":")) {
					t.Fatalf("claim %+v %v; legacy gate %v", claim, err, legacyClaimErr)
				}
				pane, ambiguous, ok := prepared.ProcessAgentPane(f.uid)
				legacyPane, legacyAmbiguous := mutationruntime.ProcessAgentPane(reg, f.uid)
				if legacyPane == nil || !ok || ambiguous || legacyAmbiguous || pane.Metadata.UID != legacyPane.Metadata.UID || pane.Metadata.UID != f.binding.PaneUID {
					t.Fatalf("prepared pane %q (%v, %v), legacy %+v ambiguous=%v", pane.Metadata.UID, ok, ambiguous, legacyPane, legacyAmbiguous)
				}
				activation, legacyActivation := pane.Status.Activation, legacyPane.Status.Activation
				if owner.id == (metadata.ProcessIdentity{}) {
					if !activation.IsZero() || !legacyActivation.IsZero() {
						t.Fatalf("retired Pane has an activation: SDK %+v, legacy %+v", activation, legacyActivation)
					}
				} else if activation.Process == nil || legacyActivation.Process == nil ||
					activation.Process.HostProcess != core.ProcessIdentity(owner.id) || legacyActivation.Process.HostProcess != owner.id {
					t.Fatalf("prepared and legacy Panes must name owner %+v: SDK %+v, legacy %+v", owner.id, activation.Process, legacyActivation.Process)
				}
				var liveOwner, legacyLive bool
				if p := pane.Status.Activation.Process; p != nil {
					id, _, err := localipc.Process(p.HostProcess.PID)
					liveOwner = err == nil && core.ProcessIdentity(id) == p.HostProcess
				}
				if p := legacyPane.Status.Activation.Process; p != nil {
					id, _, err := localipc.Process(p.HostProcess.PID)
					legacyLive = err == nil && id == p.HostProcess
				}
				if liveOwner != legacyLive || liveOwner != (owner.id == self) {
					t.Fatalf("live owner = %v, legacy = %v, recorded = %+v", liveOwner, legacyLive, owner.id)
				}
				items, err := f.client.PreviewResumeFromPrepared(ctx, prepared, previewReq)
				legacy, _ := f.previews(t, "")
				if err != nil || len(items) != 1 || items[0].Ref != ref || items[0].Err != nil || items[0].Preview != legacy {
					t.Fatalf("prepared %+v %v, CLI %+v", items, err, legacy)
				}
				preview := items[0].Preview
				if (active || liveOwner) && (preview.Resumable || preview.Code != processResumeOwned) {
					t.Fatalf("live ownership did not refuse: %+v", preview)
				}
				if !active && owner.id == (metadata.ProcessIdentity{}) &&
					(!preview.Resumable || preview.Binding != core.ProcessBinding(f.binding) || preview.ConversationID != "session" || !preview.PromptRequired) {
					t.Fatalf("retired candidate lost its exact resume descriptor: %+v", preview)
				}
				again, reuse, err := f.client.PrepareRegistrySnapshot(ctx, prepared)
				if err != nil || again != prepared || !reuse.Reused || reuse.Identity == nil || *reuse.Identity != *revision.Identity ||
					!reflect.DeepEqual(again.Snapshot(), rows) {
					t.Fatalf("claim observation changed the prepared Registry revision: %+v %v", reuse, err)
				}
				if after := deferredStateFiles(t, f.state); !reflect.DeepEqual(before, after) {
					t.Fatal("prepared observation changed state files")
				}
				return observation{preview: preview, liveClaim: claim.Live, liveOwner: liveOwner}
			}
			missing := observe(false, false)
			record := deferredClaimRecord{Version: 1, Agent: f.uid, Binding: f.binding, Provider: aiModeClaude, Session: "session", Process: dead, Nonce: "claim"}
			path := writePreparedClaim(t, f, record)
			if stale := observe(true, false); stale != missing {
				t.Fatalf("a dead claimant changed the resume answer: %+v != %+v", stale, missing)
			}
			record.Process = self
			writePreparedClaim(t, f, record)
			claimed := observe(true, true)
			if claimed == missing || claimed.preview.Code != processResumeOwned {
				t.Fatalf("live claim did not change the freshness input: unclaimed %+v, claimed %+v", missing, claimed)
			}
			if owner.id == (metadata.ProcessIdentity{}) && claimed.preview == missing.preview {
				t.Fatal("live claim did not change the retired candidate's preview")
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if released := observe(false, false); released != missing {
				t.Fatalf("removing the claim did not restore the answer: %+v != %+v", released, missing)
			}
		})
	}
}

func TestPreparedStopPreflightClassifiesDeferredClaimEvidence(t *testing.T) {
	self := preparedClaimOwner(t)
	f := newResumeDryRunFixture(t, nil)
	ctx := t.Context()
	prepared, revision, err := f.client.PrepareRegistrySnapshot(ctx, nil)
	if err != nil || revision.Identity == nil {
		t.Fatalf("prepare: %+v %v", revision, err)
	}
	rows := prepared.Snapshot()
	ref := "uid:" + f.uid
	exact := deferredClaimRecord{Version: 1, Agent: f.uid, Binding: f.binding, Provider: aiModeClaude, Session: "session", Process: self, Nonce: "claim", Detached: true}
	deleter := newProcessAgentDeleter()
	deleter.store = &resourceStore{load: f.command.loadRegistry, stateDir: func() (string, error) { return f.state, nil }}
	// The second call differs only in the claim file's generation. Neither
	// the prepared handle nor the Agent reference is replaced.
	for _, tc := range []struct {
		name  string
		stale bool
	}{
		{name: "exact detached claim"},
		{name: "stale generation", stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := exact
			if tc.stale {
				record.Binding.Generation += "-stale"
			}
			writePreparedClaim(t, f, record)
			before := deferredStateFiles(t, f.state)
			cli, cliErr := deleteProcessAgent(ctx, processAgentDeleteRequest{deleter: deleter,
				options: processAgentDeleteOptions{Agent: selector.Ref{Kind: metadata.KindAgent, UID: f.uid}, DryRun: true}})
			got, err := f.client.PreflightStopAgentFromPrepared(ctx, prepared, ref)
			if after := deferredStateFiles(t, f.state); !reflect.DeepEqual(before, after) {
				t.Fatal("preflight changed state files")
			}
			again, reuse, reuseErr := f.client.PrepareRegistrySnapshot(ctx, prepared)
			if reuseErr != nil || again != prepared || !reuse.Reused || reuse.Identity == nil || *reuse.Identity != *revision.Identity ||
				!reflect.DeepEqual(again.Snapshot(), rows) {
				t.Fatalf("claim generation changed the prepared Registry revision: %+v %v", reuse, reuseErr)
			}
			if tc.stale {
				var legacy *processDeleteError
				var refusal *projmux.Refusal
				var observed *projmux.StopPreflightError
				if !errors.As(cliErr, &legacy) || !errors.As(err, &refusal) || !errors.As(err, &observed) ||
					refusal.Code != "process-delete-refused" || string(refusal.Code) != legacy.Token ||
					observed.Runtime != legacy.Runtime || err.Error() != cliErr.Error() || got != (core.ProcessStopPreflight{}) {
					t.Fatalf("stale evidence: SDK %+v %v, CLI %+v %v", got, err, cli, cliErr)
				}
				return
			}
			if err != nil || cliErr != nil || !cli.target.claim || cli.target.claimNonce != record.Nonce || cli.target.claimOwner != self {
				t.Fatalf("exact claim: SDK %+v %v, CLI %+v %v", got, err, cli, cliErr)
			}
			want := core.ProcessStopPreflight{AgentUID: cli.Agent, PaneUID: cli.Pane, WindowUID: cli.target.Window,
				Binding: core.ProcessBinding(cli.target.binding), Runtime: cli.Runtime, Evidence: cli.Evidence}
			if got != want || got.AgentUID != f.uid || got.PaneUID != f.binding.PaneUID || got.Binding != core.ProcessBinding(f.binding) {
				t.Fatalf("SDK %+v, CLI %+v", got, want)
			}
		})
	}
}
