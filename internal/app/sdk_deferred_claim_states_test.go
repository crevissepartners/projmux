package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
)

// A batch read returns, for a live claim and for refs that select nothing, what
// the single read returns, against the command's own claim record.
func TestSDKDeferredClaimStatesEqualsSingleReads(t *testing.T) {
	identity, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	reg := processResumeQueryFixture(t)
	candidate := listResumableProcessAgents(reg, processResumeFilter{})[0]
	uid := candidate.Agent.Metadata.UID
	record := deferredClaimRecord{Version: 1, Agent: uid, Binding: candidate.Record.Binding, Provider: "claude", Session: candidate.Record.SessionID, Thread: candidate.Record.ThreadID, Process: identity, Nonce: "nonce"}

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
	if err := os.MkdirAll(filepath.Dir(claimPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeDeferredClaim(claimPath, record); err != nil {
		t.Fatal(err)
	}
	client := projectClient(t, state)
	before := deferredStateFiles(t, state)

	refs := []string{"uid:" + uid, "uid:agent-missing", "uid:" + uid}
	got, err := client.ReadDeferredClaimStates(context.Background(), projmux.DeferredClaimsRequest{Refs: refs})
	if err != nil || len(got) != len(refs) {
		t.Fatalf("batch: %v %v", got, err)
	}
	for i, ref := range refs {
		want, wantErr := client.ReadDeferredClaimState(context.Background(), projmux.DeferredClaimRequest{Ref: ref})
		if got[i].Ref != ref || got[i].State != want || (got[i].Err == nil) != (wantErr == nil) || (wantErr != nil && got[i].Err.Error() != wantErr.Error()) {
			t.Fatalf("%s: batch %+v, single %+v %v", ref, got[i], want, wantErr)
		}
	}
	if !got[0].State.Waiting || !got[0].State.Live || got[1].Err == nil || errors.Is(got[1].Err, os.ErrNotExist) {
		t.Fatalf("live claim and missing Agent not covered: %+v", got)
	}
	if after := deferredStateFiles(t, state); len(after) != len(before) {
		t.Fatalf("batch read changed files: %d -> %d", len(before), len(after))
	}
}
