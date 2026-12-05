package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// One prepared handle answers for several process Agents what `agent resume
// --dry-run` and ResumeAgent DryRun answer for each, without reading the
// Registry file again.
func TestPreviewResumeFromPreparedEqualsDryRun(t *testing.T) {
	var second string
	f := newResumeDryRunFixture(t, func(reg *coremetadata.Registry, agent *coremetadata.Agent, pane *coremetadata.Pane) {
		project := pane.Status.ProcessSession.Binding.ProjectUID
		mutator := coremetadata.Mutator{DirExists: func(string) (bool, error) { return true, nil }}
		_, other, otherPane, err := mutator.CreateProcessWindow(reg, project, coremetadata.BootstrapWindow{Name: "second-window"},
			coremetadata.CreateAgentOptions{Name: "second-agent", Provider: aiModeCodex, OperationID: "second-create"},
			coremetadata.ProcessBinding{HostInstanceID: "second-host", Generation: "second-generation", OperationID: "second-op"})
		if err != nil {
			t.Fatal(err)
		}
		second = other.Metadata.UID
		p, _ := reg.Pane(otherPane.Metadata.UID)
		a, _ := reg.Agent(second)
		p.Status.ProcessSession.ThreadID, p.Status.ProcessSession.ConnectionID = "second-thread", p.Status.ProcessSession.Binding.OperationID
		p.Status.ProcessSession.ResumeState = coremetadata.ProcessResumable
		p.Status.Activation = coremetadata.PaneActivation{}
		a.Status.Phase = coremetadata.PhaseOffline
	})
	ctx := context.Background()
	prepared, _, err := f.client.PrepareRegistrySnapshot(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	uids := []string{f.uid, second}
	var refs []string
	var cli []core.AgentResumePreview
	for _, uid := range uids {
		one := f
		one.uid = uid
		fromCLI, fromSDK := one.previews(t, "")
		if fromCLI != fromSDK || !fromCLI.Resumable {
			t.Fatalf("CLI %+v\nSDK %+v", fromCLI, fromSDK)
		}
		refs, cli = append(refs, "uid:"+uid), append(cli, fromCLI)
	}
	if err := os.WriteFile(store.PathFor(f.state), []byte("not a registry"), 0o600); err != nil {
		t.Fatal(err)
	}
	items, err := f.client.PreviewResumeFromPrepared(ctx, prepared, core.PreviewResumeRequest{Refs: refs})
	if err != nil || len(items) != len(refs) {
		t.Fatalf("items %+v %v", items, err)
	}
	for i, item := range items {
		if item.Err != nil || item.Ref != refs[i] || item.Preview != cli[i] {
			t.Fatalf("item %+v\nCLI  %+v", item, cli[i])
		}
	}
	required, err := f.client.PreviewResumeFromPrepared(ctx, prepared, core.PreviewResumeRequest{Refs: refs[:1], HostLost: core.ResumeHostLostRequire})
	if err != nil || len(required) != 1 || required[0].Preview.Resumable || required[0].Preview.Code != processResumeNotResumable {
		t.Fatalf("require: %+v %v", required, err)
	}

	// A claim taken after the handle was prepared is still seen.
	identity, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	claim := f.command.deferredClaimPath(f.uid)
	if err := os.MkdirAll(filepath.Dir(claim), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeDeferredClaim(claim, deferredClaimRecord{Version: 1, Agent: f.uid, Binding: f.binding, Provider: aiModeClaude, Session: "session", Process: identity, Nonce: "nonce"}); err != nil {
		t.Fatal(err)
	}
	items, err = f.client.PreviewResumeFromPrepared(ctx, prepared, core.PreviewResumeRequest{Refs: refs[:1]})
	if err != nil || len(items) != 1 || items[0].Err != nil || items[0].Preview.Code != processResumeOwned {
		t.Fatalf("claimed: %+v %v", items, err)
	}
}

// The stop preflight is the classification `projmux delete agent` makes of a
// process Agent: same target, same observation, same refusal token and text.
func TestPreflightStopAgentFromPreparedEqualsDeleteClassification(t *testing.T) {
	self, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	gone := self
	gone.Start += "-gone"
	activate := func(host, child coremetadata.ProcessIdentity) func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane) {
		return func(_ *coremetadata.Registry, agent *coremetadata.Agent, pane *coremetadata.Pane) {
			b := pane.Status.ProcessSession.Binding
			pane.Status.ProcessSession.ResumeState = coremetadata.ProcessResumeUnknown
			pane.Status.Activation = coremetadata.PaneActivation{Kind: coremetadata.RuntimeProcess, Generation: b.Generation, AgentUID: b.AgentUID, OperationID: b.OperationID,
				Process: &coremetadata.ProcessActivation{Binding: b, HostProcess: host, Child: child}}
			agent.Status.Phase = coremetadata.PhaseRunning
		}
	}
	for _, tc := range []struct {
		name    string
		change  func(*coremetadata.Registry, *coremetadata.Agent, *coremetadata.Pane)
		witness bool
		runtime string
		code    projmux.Code
	}{
		{name: "retired"},
		{name: "running owner", change: activate(self, self), runtime: "running"},
		{name: "owner and child gone", change: activate(gone, gone), runtime: "unknown"},
		{name: "child outlived its owner", change: activate(gone, self), runtime: "unknown", code: "process-delete-refused"},
		{name: "wait not proven", witness: true, runtime: "offline", code: "process-delete-stop-unconfirmed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var receipt *coremetadata.TerminationEvidence
			change := tc.change
			if tc.witness {
				change = func(_ *coremetadata.Registry, agent *coremetadata.Agent, pane *coremetadata.Pane) {
					b := pane.Status.ProcessSession.Binding
					exit := 0
					receipt = &coremetadata.TerminationEvidence{Source: coremetadata.TerminationSourceSupervisor, Classification: coremetadata.TerminationNormal, ObservedAt: time.Now().UTC(),
						AgentUID: b.AgentUID, PaneUID: b.PaneUID, Generation: b.Generation, OperationID: b.OperationID, ExitCode: &exit}
					pane.Status.LastTermination, agent.Status.LastTermination = receipt, receipt
				}
			}
			f := newResumeDryRunFixture(t, change)
			path := store.PathFor(f.state)
			if tc.witness {
				if err := mutationruntime.WriteProcessRetirement(path, coremetadata.ProcessActivation{Binding: f.binding, HostProcess: self, Child: self}, receipt); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			prepared, _, err := f.client.PrepareRegistrySnapshot(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			deleter := newProcessAgentDeleter()
			deleter.store = &resourceStore{
				load:     func() (coremetadata.Registry, error) { return store.NewStore(path).LoadDegradedReadOnly() },
				stateDir: func() (string, error) { return f.state, nil },
			}
			cli, cliErr := deleteProcessAgent(ctx, processAgentDeleteRequest{deleter: deleter,
				options: processAgentDeleteOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: f.uid}, DryRun: true}})
			if err := os.WriteFile(path, []byte("not a registry"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := deferredStateFiles(t, f.state)
			got, err := f.client.PreflightStopAgentFromPrepared(ctx, prepared, "uid:"+f.uid)
			if after := deferredStateFiles(t, f.state); !reflect.DeepEqual(before, after) {
				t.Fatalf("preflight effects:\nbefore %q\nafter  %q", before, after)
			}
			if tc.code != "" {
				var refusal *projmux.Refusal
				var observed *projmux.StopPreflightError
				var fromCLI *processDeleteError
				if !errors.As(cliErr, &fromCLI) || !errors.As(err, &refusal) || !errors.As(err, &observed) {
					t.Fatalf("CLI %v, SDK %v", cliErr, err)
				}
				if refusal.Code != tc.code || string(refusal.Code) != fromCLI.Token || err.Error() != cliErr.Error() || observed.Runtime != fromCLI.Runtime || observed.Runtime != tc.runtime || got != (core.ProcessStopPreflight{}) {
					t.Fatalf("SDK %q %q %q %+v\nCLI %q %q %q", refusal.Code, observed.Runtime, err, got, fromCLI.Token, fromCLI.Runtime, cliErr)
				}
				return
			}
			if cliErr != nil || err != nil {
				t.Fatalf("CLI %v, SDK %v", cliErr, err)
			}
			if tc.runtime != "" && got.Runtime != tc.runtime {
				t.Fatalf("runtime %q, want %q", got.Runtime, tc.runtime)
			}
			var binding core.ProcessBinding
			if err := copyResumeBinding(cli.target.binding, &binding); err != nil {
				t.Fatal(err)
			}
			want := core.ProcessStopPreflight{AgentUID: cli.Agent, PaneUID: cli.Pane, WindowUID: cli.target.Window, Binding: binding, Runtime: cli.Runtime, Evidence: cli.Evidence}
			if got != want || got.AgentUID != f.uid || got.PaneUID == "" || got.Binding == (core.ProcessBinding{}) {
				t.Fatalf("SDK %+v\nCLI %+v", got, want)
			}
		})
	}
}
