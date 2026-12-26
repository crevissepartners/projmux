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
// would hold. Its Project root does not exist.
type sleepingAgentFixture struct {
	state, path, claimPath string
	agent, project         string
	claim                  deferredClaimRecord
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
	f := sleepingAgentFixture{state: state, path: store.PathFor(state), agent: uid, project: reg.Projects[0].Metadata.UID,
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

func (f sleepingAgentFixture) damageClaim(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(f.claimPath, []byte("{"), 0o600); err != nil {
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

// pruneProjects runs `prune project` with a clock an hour past the MissingRoot
// observation it makes. onClock runs at each selection pass.
func (f sleepingAgentFixture) pruneProjects(onClock func(), args ...string) (string, error) {
	command := &pruneProjectCommand{store: f.resourceStore(), actor: newPruneDeletionActor(), now: func() time.Time {
		if onClock != nil {
			onClock()
		}
		return time.Now().Add(time.Hour)
	}}
	var stdout, stderr bytes.Buffer
	err := command.Run(append([]string{"--missing", "--older-than", "1m"}, args...), &stdout, &stderr)
	return stdout.String(), err
}

func fixedResourceClock() time.Time { return resourceFixtureClock }

// This passed before sleeping Agents were told apart: `prune agent` counts
// every process Pane as live, so it never selects an Agent that holds one.
func TestPruneAgentDoesNotSelectASleepingAgent(t *testing.T) {
	t.Parallel()
	f := newSleepingAgentFixture(t)
	f.writeClaim(t, nil)
	command := &pruneAgentCommand{store: f.resourceStore(), now: fixedResourceClock, actor: newPruneDeletionActor(),
		observe: func(context.Context) resourcegraph.Inventory { return pruneAgentLiveInventory() }}
	var stdout, stderr bytes.Buffer
	if err := command.Run([]string{"--older-than", "1h", "--no-session-ref", "--yes"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "no Agent matches") || !f.agentExists(t) {
		t.Fatalf("a sleeping Agent was selected:\n%s", stdout.String())
	}
	reg, err := store.NewStore(f.path).LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if agent, _ := reg.Agent(f.agent); agent.Status.Phase != coremetadata.PhaseOffline {
		t.Fatalf("fixture Agent phase %q", agent.Status.Phase)
	}
}

func TestPruneProjectKeepsProjectsOfSleepingAgents(t *testing.T) {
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
				f.damageClaim(t)
			case !test.noClaim:
				f.writeClaim(t, test.claim)
			}
			for _, args := range [][]string{nil, {"--yes"}} {
				out, err := f.pruneProjects(nil, args...)
				if err != nil {
					t.Fatalf("%v: %v", args, err)
				}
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

// A claim taken after the listing refuses the whole run: the re-selection under
// the lock reads it again.
func TestPruneProjectRereadsTheClaimBeforeDeleting(t *testing.T) {
	t.Parallel()
	f := newSleepingAgentFixture(t)
	passes := 0
	out, err := f.pruneProjects(func() {
		if passes++; passes == 2 {
			f.writeClaim(t, nil)
		}
	}, "--yes")
	if passes != 2 || err == nil || !strings.Contains(err.Error(), "(agent=sleeping); nothing was deleted") {
		t.Fatalf("passes=%d err=%v:\n%s", passes, err, out)
	}
	if !f.agentExists(t) {
		t.Fatal("an Agent claimed after the listing was deleted")
	}
}

// change writes one Registry edit under the fixture's state root.
func (f sleepingAgentFixture) change(t *testing.T, edit func(*coremetadata.Agent, *coremetadata.Pane)) {
	t.Helper()
	if _, err := store.NewStore(f.path).Update(func(reg *coremetadata.Registry) error {
		agent, _ := reg.Agent(f.agent)
		pane, _ := reg.Pane(f.claim.Binding.PaneUID)
		edit(agent, pane)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A process Agent that is waking or working keeps its Project by phase alone,
// and the listing says so: a record left Running by a lost host is then deleted
// by name. A tmux Agent is judged as before.
func TestPruneProjectKeepsProjectsOfActiveProcessAgents(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		phase   coremetadata.AgentPhase
		claim   func(*deferredClaimRecord)
		noClaim bool
		damaged bool
		tmux    bool
		line    string
	}{
		// The resume reservation: Pending, a new binding, the input still held.
		{name: "reserved", phase: coremetadata.PhasePending, claim: func(r *deferredClaimRecord) {
			r.Inflight, r.Binding.Generation = "message-selected", "reserved-before"
		}, line: "agent=pending"},
		{name: "delivered", phase: coremetadata.PhaseRunning, line: "agent=running"},
		{name: "no claim", phase: coremetadata.PhaseRunning, noClaim: true, line: "agent=running"},
		{name: "damaged claim", phase: coremetadata.PhaseRunning, damaged: true, line: "agent=running"},
		{name: "tmux", phase: coremetadata.PhaseRunning, noClaim: true, tmux: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			f := newSleepingAgentFixture(t)
			switch {
			case test.damaged:
				f.damageClaim(t)
			case !test.noClaim:
				f.writeClaim(t, test.claim)
			}
			f.change(t, func(agent *coremetadata.Agent, pane *coremetadata.Pane) {
				agent.Status.Phase = test.phase
				if test.tmux {
					pane.Spec.Runtime.Kind, pane.Status.ProcessSession = coremetadata.RuntimeTmux, nil
				}
			})
			for _, args := range [][]string{nil, {"--yes"}} {
				out, err := f.pruneProjects(nil, args...)
				if err != nil {
					t.Fatalf("%v: %v", args, err)
				}
				listed := strings.Contains(out, "delete 1 project") || strings.Contains(out, "deleted 1 project")
				kept := strings.Contains(out, "  kept project/") && strings.Contains(out, "uid="+f.project+" "+test.line+"\n")
				if listed != test.tmux || (!test.tmux && !kept) {
					t.Fatalf("%v:\n%s", args, out)
				}
			}
			if f.agentExists(t) == test.tmux {
				t.Fatalf("Agent exists=%t after --yes", !test.tmux)
			}
		})
	}
}

// An Agent woken after the listing refuses the whole run and names why.
func TestPruneProjectRereadsThePhaseBeforeDeleting(t *testing.T) {
	t.Parallel()
	f := newSleepingAgentFixture(t)
	passes := 0
	out, err := f.pruneProjects(func() {
		if passes++; passes == 1 {
			f.change(t, func(agent *coremetadata.Agent, _ *coremetadata.Pane) { agent.Status.Phase = coremetadata.PhaseRunning })
		}
	}, "--yes")
	if passes != 2 || err == nil || !strings.Contains(err.Error(), "(agent=running); nothing was deleted") {
		t.Fatalf("passes=%d err=%v:\n%s", passes, err, out)
	}
	if !f.agentExists(t) {
		t.Fatal("an Agent woken after the listing was deleted")
	}
}
