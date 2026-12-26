package runtime

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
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
	if err != nil || !ended || stopper.Termination == nil {
		t.Fatalf("stop of a provider ending for sleep = %v after %d reads, termination %v", err, loads, stopper.Termination)
	}
}

// A resume that meets an Agent between its Wait and its claim judges the claim
// that follows, so it cannot take the generation from under the sleeping owner.
func TestResumeCandidateWaitsForTheClaimOfASleep(t *testing.T) {
	for _, mode := range []string{"claimed", "replaced"} {
		t.Run(mode, func(t *testing.T) {
			sleeping, agent, pane := stopFixture()
			activation := *pane.Status.Activation.Process
			writeStopWait(&sleeping)
			sleeping.Windows = []m.Window{{Metadata: m.ObjectMeta{UID: "window", Name: "window"}}}
			state := t.TempDir()
			path := filepath.Join(state, "metadata", "registry.json")
			if err := WriteProcessRetirement(path, activation, sleeping.Panes[0].Status.LastTermination); err != nil {
				t.Fatal(err)
			}
			own, _, err := localipc.Process(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			replaced, _, _ := stopFixture()
			replaced.Panes[0].Status.ProcessSession.Binding.Generation += "-next"
			unlock, err := messagestore.NewStore(state).LockTargetDispatch(agent.Metadata.UID, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			release := sync.OnceFunc(unlock)
			defer release()
			loads := 0
			_, err = ResolveProcessResumeCandidate(sleeping, ProcessResumeCandidateRequest{
				Agent: selector.Ref{Kind: m.KindAgent, UID: agent.Metadata.UID}, RegistryPath: path,
				ReadIdentity: func(int) (m.ProcessIdentity, int, error) { return activation.HostProcess, 1, nil },
				Reload: func() (m.Registry, error) {
					if loads++; loads < 3 {
						return sleeping.Clone(), nil
					}
					if mode == "replaced" {
						return replaced.Clone(), nil
					}
					claimPath := DeferredClaimPath(path, agent.Metadata.UID)
					if err := os.MkdirAll(filepath.Dir(claimPath), 0o700); err != nil {
						return m.Registry{}, err
					}
					defer release()
					return sleeping.Clone(), WriteDeferredClaim(claimPath, DeferredClaimRecord{Version: 1, Nonce: "claim", Agent: agent.Metadata.UID, Process: own})
				},
			})
			if mode == "replaced" {
				if !errors.Is(err, processhost.ErrStale) {
					t.Fatalf("resume of a replaced generation = %v", err)
				}
				return
			}
			if !errors.Is(err, processhost.ErrResumeRefused) || !strings.Contains(err.Error(), "live claimant") {
				t.Fatalf("resume while going to sleep = %v after %d reads", err, loads)
			}
		})
	}
}

// A claim published after a Stop was accepted still stands: the Stop ends it
// once instead of reporting an Agent stopped that waits to be woken.
func TestStopEndsAClaimPublishedAfterItWasAccepted(t *testing.T) {
	running, agent, pane := stopFixture()
	offline := running.Clone()
	writeStopWait(&offline)
	path := filepath.Join(t.TempDir(), "metadata", "registry.json")
	claimant := exec.Command("sleep", "30")
	if err := claimant.Start(); err != nil {
		t.Fatal(err)
	}
	end := sync.OnceFunc(func() { _ = claimant.Process.Kill(); _ = claimant.Wait() })
	defer end()
	identity, _, err := localipc.Process(claimant.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	claimPath := DeferredClaimPath(path, agent.Metadata.UID)
	accepted, ended := false, 0
	stopper := ProcessAgentStopper{RegistryPath: path,
		ReadIdentity: func(int) (m.ProcessIdentity, int, error) { return m.ProcessIdentity{}, 0, localipc.ErrProcessAbsent },
		CallStop:     func(context.Context, m.Registry, m.Agent) error { accepted = true; return nil },
		Load: func() (m.Registry, error) {
			if !accepted {
				return running.Clone(), nil
			}
			if ended == 0 {
				if err := os.MkdirAll(filepath.Dir(claimPath), 0o700); err != nil {
					return m.Registry{}, err
				}
				record := DeferredClaimRecord{Version: 1, Nonce: "claim", Process: identity, Detached: true, Agent: agent.Metadata.UID, Provider: "codex", Binding: pane.Status.ProcessSession.Binding, Thread: "thread"}
				if err := WriteDeferredClaim(claimPath, record); err != nil {
					return m.Registry{}, err
				}
			}
			return offline.Clone(), nil
		},
		ClaimStopAdmission: func(_ m.Registry, apply func() error) error {
			ended++
			if err := apply(); err != nil {
				return err
			}
			end()
			return os.Remove(claimPath)
		},
	}
	err = stopper.StopExact(context.Background(), running, running.Agents[0].Clone(), running.Panes[0].Clone())
	if err != nil || ended != 1 || !stopper.ClaimReleased {
		t.Fatalf("stop with a late claim = %v, claim stops %d", err, ended)
	}
}

// The sleep question is asked by previews: with no dispatch lock it creates
// none, whether it answers for a resume or for a Running Agent.
func TestSleepInProgressCreatesNoFile(t *testing.T) {
	reg, _, pane := stopFixture()
	activation := *pane.Status.Activation.Process
	writeStopWait(&reg)
	state := t.TempDir()
	path := filepath.Join(state, "metadata", "registry.json")
	if err := WriteProcessRetirement(path, activation, reg.Panes[0].Status.LastTermination); err != nil {
		t.Fatal(err)
	}
	files := func() (out []string) {
		if err := filepath.WalkDir(state, func(name string, _ fs.DirEntry, err error) error {
			out = append(out, name)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	alive := func(int) (m.ProcessIdentity, int, error) { return activation.HostProcess, 1, nil }
	before := files()
	if SleepInProgress(path, reg, reg.Agents[0].Metadata.UID, alive) {
		t.Fatal("no lock file is no sleep")
	}
	if after := files(); !slices.Equal(before, after) {
		t.Fatalf("files %v, then %v", before, after)
	}
}

// A Stop whose call was refused looks for what a sleep left. A claim published
// while it looks, whether or not the owner has unlocked yet, is found.
func TestStopFindsAClaimPublishedWhileItLooksForASleep(t *testing.T) {
	for _, released := range []bool{false, true} {
		reg, agent, pane := stopFixture()
		activation := *pane.Status.Activation.Process
		writeStopWait(&reg)
		state := t.TempDir()
		path := filepath.Join(state, "metadata", "registry.json")
		if err := WriteProcessRetirement(path, activation, reg.Panes[0].Status.LastTermination); err != nil {
			t.Fatal(err)
		}
		own, _, err := localipc.Process(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		uid := agent.Metadata.UID
		claimPath := DeferredClaimPath(path, uid)
		if err := os.MkdirAll(filepath.Dir(claimPath), 0o700); err != nil {
			t.Fatal(err)
		}
		unlock, err := messagestore.NewStore(state).LockTargetDispatch(uid, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		unlock = sync.OnceFunc(unlock)
		// The owner publishes while the Stop asks whether it still runs.
		publish := func(int) (m.ProcessIdentity, int, error) {
			record := DeferredClaimRecord{Version: 1, Nonce: "claim", Process: own, Detached: true, Agent: uid, Provider: "codex", Binding: pane.Status.ProcessSession.Binding, Thread: "thread"}
			if err := WriteDeferredClaim(claimPath, record); err != nil {
				t.Fatal(err)
			}
			if released {
				unlock()
			}
			return activation.HostProcess, 1, nil
		}
		stopper := &ProcessAgentStopper{RegistryPath: path, ReadIdentity: publish,
			Load: func() (m.Registry, error) { return reg.Clone(), nil }}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _, _, found := stopper.leftBySleep(ctx, uid, pane)
		cancel()
		unlock()
		if !found {
			t.Fatalf("released=%v: the Stop missed the claim", released)
		}
	}
}

// The caller of a Stop saw the generation running; it went to sleep before the
// Stop looked at its claim. The sleeping claim of that generation still ends.
func TestStopEndsTheClaimOfAGenerationItSawRunning(t *testing.T) {
	// The sleep is published on the publishOn-th read, and the first loads reads
	// still show Running: {1, 1} is the change just before the waiting lock.
	for _, c := range []struct{ loads, publishOn int }{{0, 1}, {1, 2}, {1, 1}} {
		claimant := exec.Command("sleep", "30")
		if err := claimant.Start(); err != nil {
			t.Fatal(err)
		}
		end := sync.OnceFunc(func() { _ = claimant.Process.Kill(); _ = claimant.Wait() })
		defer end()
		id, _, err := localipc.Process(claimant.Process.Pid)
		if err != nil {
			t.Fatal(err)
		}
		running, _, _ := stopFixture()
		running.Panes[0].Status.ProcessSession.ResumeState = m.ProcessResumeUnknown
		running.Panes[0].Status.Activation.Process.HostProcess = id
		activation := *running.Panes[0].Status.Activation.Process
		session := *running.Panes[0].Status.ProcessSession
		asleep := running.Clone()
		writeStopWait(&asleep)
		asleep.Panes[0].Status.ProcessSession.ResumeState = m.ProcessResumable
		uid := running.Agents[0].Metadata.UID
		path := filepath.Join(t.TempDir(), "metadata", "registry.json")
		claimPath := DeferredClaimPath(path, uid)
		if err := os.MkdirAll(filepath.Dir(claimPath), 0o700); err != nil {
			t.Fatal(err)
		}
		read := 0
		stopper := &ProcessAgentStopper{RegistryPath: path, Load: func() (m.Registry, error) {
			if read++; read == c.publishOn {
				if err := WriteProcessRetirement(path, activation, asleep.Panes[0].Status.LastTermination); err != nil {
					t.Fatal(err)
				}
				record := DeferredClaimRecord{Version: 1, Nonce: "claim", Process: id, Detached: true, Agent: uid, Provider: session.Provider, Binding: session.Binding, Session: session.SessionID, Thread: session.ThreadID}
				if err := WriteDeferredClaim(claimPath, record); err != nil {
					t.Fatal(err)
				}
			}
			if read <= c.loads {
				return running.Clone(), nil
			}
			return asleep.Clone(), nil
		}, CallStop: func(context.Context, m.Registry, m.Agent) error { return processhost.ErrStale },
			ClaimStopAdmission: func(_ m.Registry, apply func() error) error {
				if err := apply(); err != nil {
					return err
				}
				end()
				return os.Remove(claimPath)
			}}
		stopper.Update = func(_ context.Context, change func(*m.Registry) error) (m.Registry, bool, error) {
			err := change(&asleep)
			return asleep.Clone(), err == nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = stopper.StopExplicit(ctx, running, running.Agents[0].Clone(), running.Panes[0].Clone())
		cancel()
		recorded := asleep.Panes[0].Status
		if err != nil || !stopper.ClaimReleased || !recorded.ProcessSession.StopRequested || !m.SameProcessWait(stopper.Termination, recorded.LastTermination) {
			t.Fatalf("case %+v: stop = %v, released %t, requested %t, termination %v", c, err, stopper.ClaimReleased, recorded.ProcessSession.StopRequested, stopper.Termination)
		}
	}
}

// Asking whether a sleep is in progress changes no file or directory mode.
func TestSleepInProgressChangesNoMode(t *testing.T) {
	reg, _, pane := stopFixture()
	activation := *pane.Status.Activation.Process
	writeStopWait(&reg)
	state := t.TempDir()
	path := filepath.Join(state, "metadata", "registry.json")
	if err := WriteProcessRetirement(path, activation, reg.Panes[0].Status.LastTermination); err != nil {
		t.Fatal(err)
	}
	uid := reg.Agents[0].Metadata.UID
	unlock, err := messagestore.NewStore(state).LockTargetDispatch(uid, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(state, "agent-messages")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	alive := func(int) (m.ProcessIdentity, int, error) { return activation.HostProcess, 1, nil }
	for _, held := range []bool{true, false} {
		if !held {
			unlock()
		}
		if got := SleepInProgress(path, reg, uid, alive); got != held {
			t.Fatalf("lock held %t: in progress %t", held, got)
		}
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("lock held %t: directory: %v", held, err)
		}
		if info.Mode().Perm() != 0o500 {
			t.Fatalf("lock held %t: directory mode %v", held, info.Mode())
		}
	}
}

// The claim of a sleep is the one its retired host holds. It does not refuse a
// resume; a claim a person made does, and says what to run.
func TestSleepClaimIsTheRetiredHostsClaim(t *testing.T) {
	reg, agent, pane := stopFixture()
	writeStopWait(&reg)
	reg.Windows = []m.Window{{Metadata: m.ObjectMeta{UID: "window", Name: "window"}}}
	path := filepath.Join(t.TempDir(), "metadata", "registry.json")
	own, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	activation := *pane.Status.Activation.Process
	activation.HostProcess = own
	if err := WriteProcessRetirement(path, activation, reg.Panes[0].Status.LastTermination); err != nil {
		t.Fatal(err)
	}
	claimPath := DeferredClaimPath(path, agent.Metadata.UID)
	if err := os.MkdirAll(filepath.Dir(claimPath), 0o700); err != nil {
		t.Fatal(err)
	}
	record := DeferredClaimRecord{Version: 1, Nonce: "claim", Process: own, Detached: true, Agent: agent.Metadata.UID, Provider: "codex", Binding: pane.Status.ProcessSession.Binding, Thread: "thread"}
	if err := WriteDeferredClaim(claimPath, record); err != nil {
		t.Fatal(err)
	}
	if _, asleep := SleepClaim(path, reg, agent.Metadata.UID); !asleep {
		t.Fatal("the retired host's claim is a sleep")
	}
	// The check of a finished preparation has no such exception: its proof says
	// nobody holds the recipe, so any claim refuses it.
	proof := ProcessResumePreparation{AgentUID: agent.Metadata.UID, PaneUID: pane.Metadata.UID, Conversation: "thread", LaunchDigest: "digest", Binding: pane.Status.ProcessSession.Binding}
	if err := checkRelaunchPreparation(reg, path, true, &proof, agent.Metadata.UID); !errors.Is(err, processhost.ErrStale) {
		t.Fatalf("ownerless proof over a sleeping claim = %v", err)
	}
	if err := os.Rename(claimPath, claimPath+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := checkRelaunchPreparation(reg, path, true, &proof, agent.Metadata.UID); err != nil {
		t.Fatalf("ownerless proof with no claim = %v", err)
	}
	if err := os.Rename(claimPath+".aside", claimPath); err != nil {
		t.Fatal(err)
	}
	// A claimant that hosted no provider of this generation is a person's.
	activation.HostProcess.Start += "-other"
	if err := os.RemoveAll(filepath.Join(filepath.Dir(filepath.Dir(path)), "process-retirements")); err != nil {
		t.Fatal(err)
	}
	if _, asleep := SleepClaim(path, reg, agent.Metadata.UID); asleep {
		t.Fatal("a claim without its host's retirement is no sleep")
	}
	_, err = ResolveProcessResumeCandidate(reg, ProcessResumeCandidateRequest{Agent: selector.Ref{Kind: m.KindAgent, UID: agent.Metadata.UID}, RegistryPath: path})
	if !errors.Is(err, processhost.ErrResumeRefused) || !strings.Contains(err.Error(), "projmux agent stop uid:agent") {
		t.Fatalf("resume of a claimed Agent = %v", err)
	}
}

// A sleeping Agent can be deleted: the owner that retired its provider is the
// claimant, so it still runs. Its provider must have ended, and a claim of any
// other process does not excuse that owner.
func TestClassifyAdmitsTheOwnerOfASleepingClaim(t *testing.T) {
	own, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	parent, _, err := localipc.Process(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	ended := own
	ended.Start += "-ended"
	for _, c := range []struct {
		name     string
		claimant m.ProcessIdentity
		child    m.ProcessIdentity
		admitted bool
	}{
		{"sleeping", own, ended, true},
		{"provider alive", own, own, false},
		{"another claimant", parent, ended, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			reg, agent, pane := stopFixture()
			writeStopWait(&reg)
			reg.Projects = []m.Project{{Metadata: m.ObjectMeta{UID: "project", Name: "project"}}}
			reg.Windows = []m.Window{{Metadata: m.ObjectMeta{UID: "window", Name: "window", OwnerRef: &m.OwnerRef{Kind: m.KindProject, UID: "project"}}}}
			path := filepath.Join(t.TempDir(), "metadata", "registry.json")
			activation := *pane.Status.Activation.Process
			activation.HostProcess, activation.Child = own, c.child
			if err := WriteProcessRetirement(path, activation, reg.Panes[0].Status.LastTermination); err != nil {
				t.Fatal(err)
			}
			claimPath := DeferredClaimPath(path, agent.Metadata.UID)
			if err := os.MkdirAll(filepath.Dir(claimPath), 0o700); err != nil {
				t.Fatal(err)
			}
			record := DeferredClaimRecord{Version: 1, Nonce: "claim", Process: c.claimant, Detached: true, Agent: agent.Metadata.UID, Provider: "codex", Binding: pane.Status.ProcessSession.Binding, Thread: "thread"}
			if err := WriteDeferredClaim(claimPath, record); err != nil {
				t.Fatal(err)
			}
			target, err := NewProcessAgentDeleter(path).Classify(reg, agent.Metadata.UID)
			if !c.admitted {
				var refused *ProcessDeleteError
				if !errors.As(err, &refused) || refused.Token != ProcessDeleteStopUnconfirmed {
					t.Fatalf("classify = %+v, %v", target, err)
				}
				return
			}
			if err != nil || !target.Claim || target.ClaimOwner != own || target.Runtime != processDeleteRuntimeOffline {
				t.Fatalf("classify = %+v, %v", target, err)
			}
		})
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
	if err := WriteDeferredClaim(claimPath, DeferredClaimRecord{Version: 1, Nonce: "claim", Agent: uid, Process: own}); err != nil {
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
