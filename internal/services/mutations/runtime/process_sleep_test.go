package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// A Window or Project delete waits for the sleeping Agents it holds, although
// its plan names only the root.
func TestAgentsUnderReachesEveryDeleteRoot(t *testing.T) {
	reg, agent, pane := stopFixture()
	reg.Windows = []m.Window{{Metadata: m.ObjectMeta{UID: "window", OwnerRef: &m.OwnerRef{Kind: m.KindProject, UID: "project"}}}}
	for _, uid := range []string{agent.Metadata.UID, pane.Metadata.UID, "window", "project"} {
		if got := agentsUnder(reg, []string{uid}); !slices.Equal(got, []string{agent.Metadata.UID}) {
			t.Fatalf("delete of %s reaches %v", uid, got)
		}
	}
	if got := agentsUnder(reg, []string{"another-window"}); len(got) != 0 {
		t.Fatalf("unrelated delete reaches %v", got)
	}
}

// A Stop that waits for a sleep still ends only the generation it was given: a
// replacement found after the wait is refused before any Stop request.
func TestStopAwaitingASleepRefusesAReplacedGeneration(t *testing.T) {
	sleeping, agent, pane := stopFixture()
	activation := *pane.Status.Activation.Process
	writeStopWait(&sleeping)
	state := t.TempDir()
	path := filepath.Join(state, "metadata", "registry.json")
	if err := WriteProcessRetirement(path, activation, sleeping.Panes[0].Status.LastTermination); err != nil {
		t.Fatal(err)
	}
	replaced, _, _ := stopFixture()
	replaced.Panes[0].Status.ProcessSession.Binding.Generation += "-next"
	unlock, err := messagestore.NewStore(state).LockTargetDispatch(agent.Metadata.UID, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	loads, stops := 0, 0
	stopper := ProcessAgentStopper{RegistryPath: path,
		ReadIdentity: func(int) (m.ProcessIdentity, int, error) { return activation.HostProcess, 1, nil },
		Load: func() (m.Registry, error) {
			if loads++; loads == 1 {
				return sleeping.Clone(), nil
			}
			return replaced.Clone(), nil
		},
		CallStop: func(context.Context, m.Registry, m.Agent) error {
			stops++
			return errors.New("stop requested")
		},
	}
	err = stopper.StopExact(context.Background(), sleeping, sleeping.Agents[0].Clone(), sleeping.Panes[0].Clone())
	if !errors.Is(err, processhost.ErrStale) || stops != 0 {
		t.Fatalf("stop of a replaced generation = %v, stop requests %d", err, stops)
	}
}

// A provider that ended its sleep stop before its Wait was recorded refuses the
// Stop. The Stop waits for that Wait and then ends the claim.
func TestStopWaitsForTheWaitOfASleepingProvider(t *testing.T) {
	running, agent, pane := stopFixture()
	activation := *pane.Status.Activation.Process
	offline := running.Clone()
	writeStopWait(&offline)
	state := t.TempDir()
	path := filepath.Join(state, "metadata", "registry.json")
	if err := WriteProcessRetirement(path, activation, offline.Panes[0].Status.LastTermination); err != nil {
		t.Fatal(err)
	}
	unlock, err := messagestore.NewStore(state).LockTargetDispatch(agent.Metadata.UID, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(unlock)
	defer release()
	// The Wait is recorded some reads after the refusal, then the sleep ends
	// and its owner with it.
	loads, ended := 0, false
	stopper := ProcessAgentStopper{RegistryPath: path,
		ReadIdentity: func(int) (m.ProcessIdentity, int, error) {
			if ended {
				return m.ProcessIdentity{}, 0, localipc.ErrProcessAbsent
			}
			return activation.HostProcess, 1, nil
		},
		Load: func() (m.Registry, error) {
			if loads++; loads < 4 {
				return running.Clone(), nil
			}
			if loads > 5 {
				ended = true
				release()
			}
			return offline.Clone(), nil
		},
		CallStop: func(context.Context, m.Registry, m.Agent) error { return processhost.ErrStale },
	}
	err = stopper.StopExact(context.Background(), running, running.Agents[0].Clone(), running.Panes[0].Clone())
	if err != nil || !ended {
		t.Fatalf("stop of a provider ending for sleep = %v after %d reads", err, loads)
	}
}

// A sleep is in progress only while the recorded Wait's owner still runs and
// the dispatch lock is held: neither a send nor a long-lived owner alone is one.
func TestSleepInProgressNeedsTheOwnerAndTheDispatchLock(t *testing.T) {
	reg, _, pane := stopFixture()
	activation := *pane.Status.Activation.Process
	writeStopWait(&reg)
	state := t.TempDir()
	path := filepath.Join(state, "metadata", "registry.json")
	if err := WriteProcessRetirement(path, activation, reg.Panes[0].Status.LastTermination); err != nil {
		t.Fatal(err)
	}
	alive := func(int) (m.ProcessIdentity, int, error) { return activation.HostProcess, 1, nil }
	gone := func(int) (m.ProcessIdentity, int, error) { return m.ProcessIdentity{}, 0, localipc.ErrProcessAbsent }
	uid := reg.Agents[0].Metadata.UID
	if SleepInProgress(path, reg, uid, alive) {
		t.Fatal("a free dispatch lock is no sleep")
	}
	unlock, err := messagestore.NewStore(state).LockTargetDispatch(uid, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !SleepInProgress(path, reg, uid, alive) {
		t.Fatal("owner alive behind its Wait with the lock held")
	}
	if SleepInProgress(path, reg, uid, gone) {
		t.Fatal("an ended owner is no sleep")
	}
	running, _, _ := stopFixture()
	if SleepInProgress(path, running, uid, alive) {
		t.Fatal("a Running Agent is not between its stop and its claim")
	}
	// A sender stalled on the dispatch lock of an Agent already asleep delays no
	// stop or delete: its claim stands.
	own, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	claimPath := DeferredClaimPath(path, uid)
	if err := os.MkdirAll(filepath.Dir(claimPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := WriteDeferredClaim(claimPath, DeferredClaimRecord{Nonce: "claim", Process: own}); err != nil {
		t.Fatal(err)
	}
	if SleepInProgress(path, reg, uid, alive) {
		t.Fatal("a sleeping Agent with a live claim is still going to sleep")
	}
	if err := os.Remove(claimPath); err != nil {
		t.Fatal(err)
	}
	unlock()

	// A first input then names the reason and writes nothing.
	claude := reg.Clone()
	claude.Agents[0].Spec.Provider = "claude"
	claude.Panes[0].Status.ProcessSession.ResumeState = m.ProcessResumable
	_, err = JudgeDeferredFirstInput(DeferredFirstInputJudgment{Action: "start", Registry: claude, Agent: claude.Agents[0],
		ReadClaim: func() (DeferredClaimRecord, error) { return DeferredClaimRecord{}, nil },
		Sleeping:  func() bool { return true }})
	if !errors.Is(err, ErrGoingToSleep) || !errors.Is(err, processhost.ErrBusy) {
		t.Fatalf("first input while going to sleep = %v", err)
	}
}
