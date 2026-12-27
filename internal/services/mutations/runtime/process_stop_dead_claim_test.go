package runtime

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/mutations"
)

// sleepingClaimStore is an Offline Agent whose claim names claimant.
func sleepingClaimStore(t *testing.T, claimant m.ProcessIdentity, change func(*DeferredClaimRecord)) (*store.Store, m.Registry, m.Agent, m.Pane, string) {
	t.Helper()
	storage, _, agent, pane := stopRequestedStore(t)
	activation := *pane.Status.Activation.Process
	retireRequestedFixture(t, storage, pane)
	reg, err := storage.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	a, _ := reg.Agent(agent.Metadata.UID)
	p, _ := reg.Pane(pane.Metadata.UID)
	if err = WriteProcessRetirement(storage.Path(), activation, p.Status.LastTermination); err != nil {
		t.Fatal(err)
	}
	path := DeferredClaimPath(storage.Path(), agent.Metadata.UID)
	unlock, err := LockDeferredClaim(path)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	record := DeferredClaimRecord{Version: 1, Agent: a.Metadata.UID, Binding: p.Status.ProcessSession.Binding, Provider: "codex", Thread: "thread", Process: claimant, Nonce: "claim", Detached: true, Visible: true}
	if change != nil {
		change(&record)
	}
	if err = WriteDeferredClaim(path, record); err != nil {
		t.Fatal(err)
	}
	return storage, reg, a.Clone(), p.Clone(), path
}

// endedProcess is the kernel identity of a process that has already ended.
func endedProcess(t *testing.T) m.ProcessIdentity {
	t.Helper()
	process := exec.Command("sleep", "30")
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	identity, _, err := localipc.Process(process.Process.Pid)
	_ = process.Process.Kill()
	_ = process.Wait()
	if err != nil {
		t.Fatal(err)
	}
	return identity
}

func TestStopAndDeleteWithTheClaimOfADeadProcess(t *testing.T) {
	if !localipc.SeesAllProcesses() {
		t.Skip("an ended process proves nothing in a nested PID namespace")
	}
	for _, tc := range []struct {
		name   string
		change func(*DeferredClaimRecord)
		// kept reports a claim file that a Stop leaves for the next claim.
		kept bool
	}{
		{name: "waiting"},
		{name: "message selected", change: func(r *DeferredClaimRecord) { r.Inflight = "message" }, kept: true},
		{name: "stop requested", change: func(r *DeferredClaimRecord) { r.StopRequested = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storage, reg, agent, pane, path := sleepingClaimStore(t, endedProcess(t), tc.change)
			wait := pane.Status.LastTermination.Clone()
			s := ProcessAgentStopper{RegistryPath: storage.Path(), Load: storage.LoadReadOnly}
			if err := s.StopExplicit(context.Background(), reg, agent, pane); err != nil || !s.ClaimReleased || s.StopRequestUnrecorded != nil {
				t.Fatalf("stop: %v released=%v unrecorded=%v", err, s.ClaimReleased, s.StopRequestUnrecorded)
			}
			if claim, err := ReadDeferredClaim(path); err != nil || (claim.Nonce != "") != tc.kept {
				t.Fatalf("claim after stop: %+v %v", claim, err)
			}
			if later, err := storage.LoadReadOnly(); err != nil {
				t.Fatal(err)
			} else if p, _ := later.Pane(pane.Metadata.UID); !p.Status.ProcessSession.StopRequested || !reflect.DeepEqual(p.Status.LastTermination, wait) {
				t.Fatalf("stop recorded %+v", p.Status)
			}
		})
		t.Run(tc.name+"/delete", func(t *testing.T) {
			storage, reg, agent, _, path := sleepingClaimStore(t, endedProcess(t), tc.change)
			deleteClaimedAgent(t, storage, reg, agent.Metadata.UID)
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("claim file after delete: %v", err)
			}
		})
	}
	// A claim written before claimants recorded their visibility.
	t.Run("older version", func(t *testing.T) {
		claimant := endedProcess(t)
		storage, reg, agent, pane, path := sleepingClaimStore(t, claimant, func(r *DeferredClaimRecord) { r.Visible = false })
		owner := m.ProcessActivation{Binding: pane.Status.ProcessSession.Binding, HostProcess: claimant, Child: endedProcess(t)}
		if err := RecordVisibleProcessOwner(storage.Path(), owner); err != nil {
			t.Fatal(err)
		}
		s := ProcessAgentStopper{RegistryPath: storage.Path(), Load: storage.LoadReadOnly}
		if err := s.StopExplicit(context.Background(), reg, agent, pane); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("claim file after stop: %v", err)
		}
		deleteClaimedAgent(t, storage, reg, agent.Metadata.UID)
	})
	// The claim of an earlier generation stays behind when its dead claimant's
	// Agent was resumed with a prompt instead.
	t.Run("earlier generation/delete", func(t *testing.T) {
		storage, reg, agent, _, path := sleepingClaimStore(t, endedProcess(t), func(r *DeferredClaimRecord) { r.Binding.Generation = "earlier" })
		deleteClaimedAgent(t, storage, reg, agent.Metadata.UID)
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("claim file after delete: %v", err)
		}
	})
}

func deleteClaimedAgent(t *testing.T, storage *store.Store, reg m.Registry, uid string) {
	t.Helper()
	deleter := NewProcessAgentDeleter(storage.Path())
	agent, _ := reg.Agent(uid)
	plan := DeletePlan(mutations.BuildDeletePlan(reg, m.KindAgent, selector.Resolution{Kind: m.KindAgent, Matches: []selector.Match{{Kind: m.KindAgent, UID: uid, Name: agent.Metadata.Name}}}))
	targets, err := deleter.ClassifyPlan(reg, plan)
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := deleter.Execute(context.Background(), plan, targets, nil)
	if err != nil || len(outcome.Notices) != 0 {
		t.Fatalf("delete: %v notices=%v", err, outcome.Notices)
	}
	if later, err := storage.LoadReadOnly(); err != nil {
		t.Fatal(err)
	} else if _, found := later.Agent(uid); found {
		t.Fatal("the Agent is still registered")
	}
}

// A claim whose process still runs keeps its protection.
func TestDeleteRefusesTheMismatchedClaimOfALiveProcess(t *testing.T) {
	self, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	storage, reg, agent, _, path := sleepingClaimStore(t, self, func(r *DeferredClaimRecord) { r.Binding.Generation = "earlier" })
	if _, err = NewProcessAgentDeleter(storage.Path()).Classify(reg, agent.Metadata.UID); err == nil || !strings.Contains(err.Error(), "evidence changed") {
		t.Fatalf("classify = %v", err)
	}
	if claim, err := ReadDeferredClaim(path); err != nil || claim.Process != self {
		t.Fatalf("claim = %+v %v", claim, err)
	}
}

// A claimant that cannot be confirmed is not one that is proven gone.
func TestStopAndDeleteKeepTheClaimOfAnUnprovenProcess(t *testing.T) {
	self, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	otherBoot := self
	otherBoot.Start = "linux:00000000-0000-0000-0000-000000000000:" + startWithoutBoot(self)
	for _, tc := range []struct {
		name     string
		claimant m.ProcessIdentity
		change   func(*DeferredClaimRecord)
	}{
		{name: "live under another boot ID", claimant: otherBoot},
		{name: "live under another boot ID in the foreground", claimant: otherBoot, change: func(r *DeferredClaimRecord) { r.Detached = false }},
		{name: "not known to be visible", claimant: endedProcess(t), change: func(r *DeferredClaimRecord) { r.Visible = false }},
		{name: "not known to be visible in the foreground", claimant: endedProcess(t), change: func(r *DeferredClaimRecord) { r.Visible, r.Detached = false, false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.claimant == otherBoot && !strings.HasPrefix(self.Start, "linux:") {
				t.Skip("only a Linux identity holds a boot ID")
			}
			storage, reg, agent, pane, path := sleepingClaimStore(t, tc.claimant, tc.change)
			before, err := ReadDeferredClaim(path)
			if err != nil {
				t.Fatal(err)
			}
			s := ProcessAgentStopper{RegistryPath: storage.Path(), Load: storage.LoadReadOnly}
			if err := s.StopExplicit(context.Background(), reg, agent, pane); before.Detached && err == nil {
				t.Fatal("an unproven claimant counted as released")
			}
			deleter := NewProcessAgentDeleter(storage.Path())
			// Refused at preflight, or by the Stop of the claim it still names.
			if target, err := deleter.Classify(reg, agent.Metadata.UID); err == nil && !target.Claim {
				t.Fatal("delete ignored the claim of an unproven claimant")
			}
			if err := deleter.removeDeletedClaim(agent.Metadata.UID); err != nil {
				t.Fatal(err)
			}
			if claim, err := ReadDeferredClaim(path); err != nil || claim != before {
				t.Fatalf("claim = %+v %v", claim, err)
			}
		})
	}
}

// A Wait first seen after the caller's own deadline is not a success in time.
func TestStopRefusesAWaitSeenAfterTheCallersDeadline(t *testing.T) {
	storage, reg, agent, pane := stopRequestedStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	stopping := false
	s := ProcessAgentStopper{RegistryPath: storage.Path(),
		ReadIdentity: func(int) (m.ProcessIdentity, int, error) { return m.ProcessIdentity{}, 0, localipc.ErrProcessAbsent },
		CallStop:     func(context.Context, m.Registry, m.Agent) error { stopping = true; return nil }}
	s.Load = func() (m.Registry, error) {
		if stopping {
			stopping = false
			<-ctx.Done()
			retireRequestedFixture(t, storage, pane)
		}
		return storage.LoadReadOnly()
	}
	if err := s.StopExplicit(ctx, reg, agent, pane); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stop = %v", err)
	}
}

// The provider has ended, and its owner waits for a held Registry lock longer
// than a Stop may take before it can record that.
func TestStopWaitsForTheOwnerToRecordAnEndedProvider(t *testing.T) {
	for _, records := range []bool{true, false} {
		t.Run(map[bool]string{true: "owner records", false: "owner ends without a record"}[records], func(t *testing.T) {
			storage, reg, agent, pane := stopRequestedStore(t)
			owner, ended := pane.Status.Activation.Process.HostProcess, make(chan struct{})
			s := ProcessAgentStopper{RegistryPath: storage.Path(), Load: storage.LoadReadOnly,
				ReadIdentity: func(pid int) (m.ProcessIdentity, int, error) {
					select {
					case <-ended:
					default:
						if pid == owner.PID {
							return owner, 0, nil
						}
					}
					return m.ProcessIdentity{}, 0, localipc.ErrProcessAbsent
				}}
			s.CallStop = func(ctx context.Context, _ m.Registry, _ m.Agent) error {
				go func() {
					defer close(ended)
					<-ctx.Done()
					time.Sleep(100 * time.Millisecond)
					if records {
						retireRequestedFixture(t, storage, pane)
					}
				}()
				return nil
			}
			defer func() { <-ended }()
			start := time.Now()
			err := s.stopWithin(context.Background(), 200*time.Millisecond, reg, agent, pane, true)
			if (err == nil) != records || s.StopRequestUnrecorded != nil {
				t.Fatalf("stop: %v unrecorded=%v", err, s.StopRequestUnrecorded)
			}
			if !records && time.Since(start) > ProcessStopRecordTimeout/3 {
				t.Fatalf("waited %s for an owner that is gone", time.Since(start))
			}
		})
	}
}

func TestEndUnregisteredSleepers(t *testing.T) {
	for _, tc := range []struct {
		name  string
		trap  string
		claim func(*DeferredClaimRecord)
		ended bool
		// slow outlasts the deadline of the caller.
		slow bool
		// unproven cannot be confirmed to run or to have ended.
		unproven bool
	}{
		{name: "asleep", trap: `rm -f "$1"; exit 0`, ended: true},
		{name: "ends without closing its claim", trap: `exit 1`, ended: true},
		{name: "outlasts the deadline of the caller", trap: `sleep 5; exit 0`, slow: true},
		{name: "live under another boot ID", trap: `rm -f "$1"; exit 0`, unproven: true, claim: func(r *DeferredClaimRecord) {
			r.Process.Start = "linux:00000000-0000-0000-0000-000000000000:" + startWithoutBoot(r.Process)
		}},
		{name: "foreground claim", trap: `rm -f "$1"; exit 0`, claim: func(r *DeferredClaimRecord) { r.Detached = false }},
		{name: "claim of another generation", trap: `rm -f "$1"; exit 0`, claim: func(r *DeferredClaimRecord) { r.Binding.Generation = "other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.trap == `exit 1` && !localipc.SeesAllProcesses() {
				t.Skip("an ended process proves nothing in a nested PID namespace")
			}
			storage, reg, agent, _, path := sleepingClaimStore(t, endedProcess(t), nil)
			guard := exec.Command("sh", "-c", `trap '`+tc.trap+`' TERM; echo up; while :; do sleep 0.05; done`, "sh", path)
			up, err := guard.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = guard.Start(); err != nil {
				t.Fatal(err)
			}
			_, readErr := up.Read(make([]byte, 3))
			identity, _, err := localipc.Process(guard.Process.Pid)
			ended := make(chan struct{})
			go func() { defer close(ended); _ = guard.Wait() }()
			t.Cleanup(func() { _ = guard.Process.Kill(); <-ended })
			if err = errors.Join(readErr, err); err != nil {
				t.Fatal(err)
			}
			record, err := ReadDeferredClaim(path)
			if err != nil {
				t.Fatal(err)
			}
			record.Process = identity
			if tc.claim != nil {
				tc.claim(&record)
			}
			if err = WriteDeferredClaim(path, record); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.Background(), context.CancelFunc(func() {})
			if tc.slow {
				ctx, cancel = context.WithTimeout(ctx, 100*time.Millisecond)
			}
			defer cancel()
			started := time.Now()
			err = EndUnregisteredSleepers(ctx, storage.Path(), reg, []string{agent.Metadata.UID, "unknown"})
			if tc.slow {
				if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "not confirmed ended") || time.Since(started) > ProcessAgentStopTimeout/4 {
					t.Fatalf("after %s: %v", time.Since(started), err)
				}
				return
			}
			if (err != nil) != tc.unproven || (err != nil && !strings.Contains(err.Error(), "not confirmed ended")) {
				t.Fatal(err)
			}
			if gone := ProcessIdentityAbsent(identity, localipc.Process); gone != tc.ended {
				t.Fatalf("guard ended = %v", gone)
			}
			if claim, err := ReadDeferredClaim(path); err != nil || (claim.Nonce == "") != tc.ended {
				t.Fatalf("claim = %+v %v", claim, err)
			}
		})
	}
}
