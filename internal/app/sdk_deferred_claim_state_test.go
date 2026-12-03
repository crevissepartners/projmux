package app

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// deferredStateFiles maps every file under root to its content.
func deferredStateFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		files[path] = string(raw)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return files
}

func TestSDKDeferredClaimStateEqualsCLI(t *testing.T) {
	identity, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name     string
		claim    func(*deferredClaimRecord)
		registry func(*coremetadata.Registry, string)
		noClaim  bool
		damaged  bool
		want     core.DeferredClaimState
	}{
		{name: "none", noClaim: true},
		{name: "live", want: core.DeferredClaimState{Present: true, Provider: "claude", Live: true, RegistryMatch: true, Waiting: true}},
		{name: "dead", claim: func(r *deferredClaimRecord) { r.Process.Start += "-other-birth" },
			want: core.DeferredClaimState{Present: true, Provider: "claude", RegistryMatch: true}},
		{name: "stop requested", claim: func(r *deferredClaimRecord) { r.StopRequested = true },
			want: core.DeferredClaimState{Present: true, Provider: "claude", StopRequested: true, Live: true, RegistryMatch: true}},
		{name: "inflight", claim: func(r *deferredClaimRecord) { r.Inflight = "message-selected" },
			want: core.DeferredClaimState{Present: true, Provider: "claude", Inflight: true, Live: true, RegistryMatch: true}},
		{name: "other provider", claim: func(r *deferredClaimRecord) { r.Provider = "codex" },
			want: core.DeferredClaimState{Present: true, Provider: "codex", Live: true, RegistryMatch: true}},
		{name: "other binding", claim: func(r *deferredClaimRecord) { r.Binding.Generation = "replaced" },
			want: core.DeferredClaimState{Present: true, Provider: "claude", Live: true}},
		{name: "tmux Agent without a claim", noClaim: true, registry: tmuxAgentRegistry},
		{name: "tmux Agent with a claim", registry: tmuxAgentRegistry,
			want: core.DeferredClaimState{Present: true, Provider: "claude", Live: true}},
		{name: "damaged", damaged: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			reg := processResumeQueryFixture(t)
			candidate := listResumableProcessAgents(reg, processResumeFilter{})[0]
			uid := candidate.Agent.Metadata.UID
			record := deferredClaimRecord{Version: 1, Agent: uid, Binding: candidate.Record.Binding, Provider: "claude", Session: candidate.Record.SessionID, Thread: candidate.Record.ThreadID, Process: identity, Nonce: "nonce"}
			if test.claim != nil {
				test.claim(&record)
			}
			if test.registry != nil {
				test.registry(&reg, uid)
			}
			state := t.TempDir()
			path := store.PathFor(state)
			raw, err := json.Marshal(reg)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			command := &agentCommand{messagePaths: agentMessagePaths{registryPath: path}}
			claimPath := command.deferredClaimPath(uid)
			if !test.noClaim {
				if err := os.MkdirAll(filepath.Dir(claimPath), 0o700); err != nil {
					t.Fatal(err)
				}
				if test.damaged {
					err = os.WriteFile(claimPath, []byte("{"), 0o600)
				} else {
					err = writeDeferredClaim(claimPath, record)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			client := projectClient(t, state)
			prepared, _, err := client.PrepareRegistrySnapshot(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			cliRecord, cliErr := readDeferredClaim(claimPath)
			before := deferredStateFiles(t, state)

			for name, handle := range map[string]*projmux.PreparedRegistrySnapshot{"read": nil, "prepared": prepared} {
				got, err := client.ReadDeferredClaimState(context.Background(), projmux.DeferredClaimRequest{Ref: "uid:" + uid, Prepared: handle})
				if test.damaged {
					var refusal *projmux.Refusal
					if cliErr == nil || !errors.As(err, &refusal) || refusal.Code != projmux.CodeProcessResumeRefused || err.Error() != cliErr.Error() {
						t.Fatalf("%s: SDK %v, CLI %v", name, err, cliErr)
					}
					continue
				}
				if cliErr != nil || err != nil {
					t.Fatalf("%s: SDK %v, CLI %v", name, err, cliErr)
				}
				want := test.want
				want.AgentUID = uid
				if got != want {
					t.Fatalf("%s: SDK %+v want %+v", name, got, want)
				}
				// Each field is what the command's own reads say.
				present := cliRecord.Nonce != ""
				if got.Present != present || got.Provider != cliRecord.Provider || got.StopRequested != cliRecord.StopRequested || got.Inflight != (cliRecord.Inflight != "") ||
					got.Live != deferredClaimLive(cliRecord) || got.RegistryMatch != (present && deferredClaimMatches(cliRecord, reg, uid)) {
					t.Fatalf("%s: SDK %+v, command record %+v", name, got, cliRecord)
				}
			}
			if after := deferredStateFiles(t, state); !reflect.DeepEqual(before, after) {
				t.Fatalf("SDK effects:\nbefore %q\nafter  %q", before, after)
			}
		})
	}

	t.Run("refusals", func(t *testing.T) {
		client := projectClient(t, t.TempDir())
		foreign, _, err := projectClient(t, t.TempDir()).PrepareRegistrySnapshot(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for name, test := range map[string]struct {
			request projmux.DeferredClaimRequest
			code    projmux.Code
		}{
			"no ref":           {request: projmux.DeferredClaimRequest{}, code: projmux.CodeSelectorInvalid},
			"foreign snapshot": {request: projmux.DeferredClaimRequest{Ref: "uid:agent-missing", Prepared: foreign}, code: projmux.CodePreparedSnapshotInvalid},
			"zero snapshot":    {request: projmux.DeferredClaimRequest{Ref: "uid:agent-missing", Prepared: &projmux.PreparedRegistrySnapshot{}}, code: projmux.CodePreparedSnapshotInvalid},
		} {
			_, err := client.ReadDeferredClaimState(context.Background(), test.request)
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || refusal.Code != test.code {
				t.Errorf("%s: %v", name, err)
			}
		}
		// A missing Agent refuses as every other exact SDK Agent read does.
		_, err = client.ReadDeferredClaimState(context.Background(), projmux.DeferredClaimRequest{Ref: "uid:agent-missing"})
		_, turnErr := client.SteerTurn(context.Background(), core.TurnRequest{Ref: "uid:agent-missing", Text: "text"})
		if err == nil || turnErr == nil || err.Error() != turnErr.Error() {
			t.Fatalf("missing Agent: %v, turn %v", err, turnErr)
		}
	})
}

// tmuxAgentRegistry turns the Agent's process Pane into a tmux Pane.
func tmuxAgentRegistry(reg *coremetadata.Registry, uid string) {
	for i := range reg.Panes {
		if pane := &reg.Panes[i]; pane.Metadata.OwnerUID() == uid {
			pane.Spec.Runtime.Kind = coremetadata.RuntimeTmux
			pane.Status.ProcessSession = nil
		}
	}
}
