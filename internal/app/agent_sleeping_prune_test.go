package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/resourcegraph"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// sleepingAgentFixture is one Offline process Agent with no recorded session
// ref, saved under a private state root, plus the claim a live waiter of it
// would hold.
type sleepingAgentFixture struct {
	state, path, claimPath string
	agent, project         string
	claim                  deferredClaimRecord
	registry               coremetadata.Registry
}

func newSleepingAgentFixture(t *testing.T) sleepingAgentFixture {
	t.Helper()
	identity, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	reg := processResumeQueryFixture(t)
	candidate := listResumableProcessAgents(reg, processResumeFilter{})[0]
	uid := candidate.Agent.Metadata.UID
	agent, _ := reg.Agent(uid)
	agent.Status.SessionRef = nil
	agent.Status.LastTransitionAt = resourceFixtureClock.Add(-1000 * time.Hour)
	state := t.TempDir()
	f := sleepingAgentFixture{state: state, path: store.PathFor(state), agent: uid, project: reg.Projects[0].Metadata.UID, registry: reg,
		claim: deferredClaimRecord{Version: 1, Agent: uid, Binding: candidate.Record.Binding, Provider: "claude", Session: candidate.Record.SessionID, Thread: candidate.Record.ThreadID, Process: identity, Nonce: "nonce"}}
	raw, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	f.claimPath = (&agentCommand{messagePaths: agentMessagePaths{registryPath: f.path}}).deferredClaimPath(uid)
	if err := os.MkdirAll(filepath.Dir(f.claimPath), 0o700); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f sleepingAgentFixture) writeClaim(t *testing.T, change func(*deferredClaimRecord)) {
	t.Helper()
	record := f.claim
	if change != nil {
		change(&record)
	}
	if err := writeDeferredClaim(f.claimPath, record); err != nil {
		t.Fatal(err)
	}
}

func (f sleepingAgentFixture) resourceStore() *resourceStore {
	db := store.NewStore(f.path)
	return &resourceStore{load: db.LoadReadOnly, update: db.Update, mutator: store.DefaultMutator, stateDir: func() (string, error) { return f.state, nil }}
}

func (f sleepingAgentFixture) agentExists(t *testing.T) bool {
	t.Helper()
	reg, err := store.NewStore(f.path).LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	_, ok := reg.Agent(f.agent)
	return ok
}

func (f sleepingAgentFixture) pruneAgents(t *testing.T, now func() time.Time, args ...string) (string, error) {
	t.Helper()
	command := &pruneAgentCommand{store: f.resourceStore(), now: now, actor: newPruneDeletionActor(),
		observe: func(context.Context) resourcegraph.Inventory { return pruneAgentLiveInventory() }}
	var stdout, stderr bytes.Buffer
	err := command.Run(append([]string{"--older-than", "1h", "--no-session-ref"}, args...), &stdout, &stderr)
	return stdout.String(), err
}

func fixedResourceClock() time.Time { return resourceFixtureClock }

func TestPruneAgentKeepsAgentsAWaitingClaimHolds(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		claim   func(*deferredClaimRecord)
		noClaim bool
		damaged bool
		pruned  bool
		line    string
	}{
		{name: "no claim", noClaim: true, pruned: true},
		{name: "sleeping"},
		{name: "waking", claim: func(r *deferredClaimRecord) { r.Inflight = "message-selected" }},
		{name: "dead claimant", claim: func(r *deferredClaimRecord) { r.Process.Start += "-other-birth" }, pruned: true},
		{name: "stop requested", claim: func(r *deferredClaimRecord) { r.StopRequested = true }, pruned: true},
		{name: "other binding", claim: func(r *deferredClaimRecord) { r.Binding.Generation = "replaced" }, pruned: true},
		{name: "other provider", claim: func(r *deferredClaimRecord) { r.Provider = "codex" }, pruned: true},
		{name: "damaged", damaged: true, line: "claim=unreadable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			f := newSleepingAgentFixture(t)
			switch {
			case test.damaged:
				if err := os.WriteFile(f.claimPath, []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			case !test.noClaim:
				f.writeClaim(t, test.claim)
			}
			for _, args := range [][]string{nil, {"--yes"}} {
				out, err := f.pruneAgents(t, fixedResourceClock, args...)
				if err != nil {
					t.Fatalf("%v: %v", args, err)
				}
				listed := strings.Contains(out, "delete 1 agent") || strings.Contains(out, "deleted 1 agent")
				if listed != test.pruned || !strings.Contains(out, test.line) {
					t.Fatalf("%v: pruned=%t:\n%s", args, test.pruned, out)
				}
			}
			if f.agentExists(t) == test.pruned {
				t.Fatalf("Agent exists=%t after --yes, pruned=%t", !test.pruned, test.pruned)
			}
		})
	}
}

// A claim taken after the listing refuses the whole run: the re-selection under
// the lock reads it again.
func TestPruneAgentRereadsTheClaimBeforeDeleting(t *testing.T) {
	t.Parallel()
	f := newSleepingAgentFixture(t)
	passes := 0
	out, err := f.pruneAgents(t, func() time.Time {
		if passes++; passes == 2 {
			f.writeClaim(t, nil)
		}
		return resourceFixtureClock
	}, "--yes")
	if passes != 2 || err == nil || !strings.Contains(err.Error(), "nothing was deleted") {
		t.Fatalf("passes=%d err=%v:\n%s", passes, err, out)
	}
	if !f.agentExists(t) {
		t.Fatal("an Agent claimed after the listing was deleted")
	}
}

func TestPruneProjectKeepsProjectsOfSleepingAgents(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		claim   bool
		damaged bool
		pruned  bool
		line    string
	}{
		{name: "no claim", pruned: true},
		{name: "sleeping", claim: true},
		{name: "damaged", damaged: true, line: "claim=unreadable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			f := newSleepingAgentFixture(t)
			if test.claim {
				f.writeClaim(t, nil)
			}
			if test.damaged {
				if err := os.WriteFile(f.claimPath, []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			command := &pruneProjectCommand{store: f.resourceStore(), actor: newPruneDeletionActor(),
				now: func() time.Time { return time.Now().Add(time.Hour) }}
			for _, args := range [][]string{nil, {"--yes"}} {
				var stdout, stderr bytes.Buffer
				if err := command.Run(append([]string{"--missing", "--older-than", "1m"}, args...), &stdout, &stderr); err != nil {
					t.Fatalf("%v: %v", args, err)
				}
				out := stdout.String()
				listed := strings.Contains(out, "delete 1 project") || strings.Contains(out, "deleted 1 project")
				if listed != test.pruned || !strings.Contains(out, test.line) {
					t.Fatalf("%v: pruned=%t:\n%s", args, test.pruned, out)
				}
			}
			if f.agentExists(t) == test.pruned {
				t.Fatalf("Agent exists=%t after --yes, pruned=%t", !test.pruned, test.pruned)
			}
		})
	}
}
