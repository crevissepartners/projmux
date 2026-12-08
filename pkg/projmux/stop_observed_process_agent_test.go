package projmux

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func requireObservedStopCode(t *testing.T, err error, code Code) {
	t.Helper()
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func TestStopObservedProcessAgentInitialSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  func(*m.Registry, *m.Pane, *m.Agent)
		stale bool
	}{
		{"gone", func(r *m.Registry, p *m.Pane, _ *m.Agent) {
			for i := range r.Panes {
				if r.Panes[i].Metadata.UID == p.Metadata.UID {
					r.Panes = append(r.Panes[:i], r.Panes[i+1:]...)
					return
				}
			}
		}, false},
		{"replaced", func(_ *m.Registry, p *m.Pane, _ *m.Agent) { p.Status.ProcessSession.Binding.Generation = "next" }, false},
		{"session removed", func(_ *m.Registry, p *m.Pane, _ *m.Agent) { p.Status.ProcessSession = nil }, false},
		{"Agent gone with Wait", func(r *m.Registry, _ *m.Pane, _ *m.Agent) { r.Agents = nil }, false},
		{"Agent gone without Wait", func(r *m.Registry, p *m.Pane, _ *m.Agent) { r.Agents = nil; p.Status.LastTermination = nil }, true},
		{"Agent gone with wrong Wait", func(r *m.Registry, p *m.Pane, _ *m.Agent) {
			r.Agents = nil
			p.Status.LastTermination.OperationID = "other"
		}, true},
		{"wrong Pane owner", func(_ *m.Registry, p *m.Pane, _ *m.Agent) { p.Metadata.OwnerRef.UID = "other" }, true},
		{"wrong Agent PaneRef", func(_ *m.Registry, _ *m.Pane, a *m.Agent) { a.Status.PaneRef = "other" }, true},
		{"wrong Agent owner", func(_ *m.Registry, _ *m.Pane, a *m.Agent) { a.Metadata.OwnerRef.UID = "other" }, true},
		{"duplicate Pane UID", func(r *m.Registry, p *m.Pane, _ *m.Agent) { r.Panes = append(r.Panes, p.Clone()) }, true},
		{"ambiguous process Panes", func(r *m.Registry, p *m.Pane, _ *m.Agent) {
			other := p.Clone()
			other.Metadata.UID = "other"
			r.Panes = append(r.Panes, other)
		}, true},
		{"duplicate Agent UID", func(r *m.Registry, _ *m.Pane, a *m.Agent) { r.Agents = append(r.Agents, a.Clone()) }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, reg, uid, puid := sdkStopFixture(t)
			p, _ := reg.Pane(puid)
			a, _ := reg.Agent(uid)
			binding := core.ProcessBinding(p.Status.ProcessSession.Binding)
			tc.edit(&reg, p, a)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			reads := 0
			s := runtime.ProcessAgentStopper{Load: func() (m.Registry, error) {
				reads++
				return reg.Clone(), nil
			}, CallStop: func(context.Context, m.Registry, m.Agent) error {
				t.Fatal("non-match admitted Stop")
				return nil
			}, Update: func(context.Context, func(*m.Registry) error) (m.Registry, bool, error) {
				t.Fatal("non-match wrote intent")
				return m.Registry{}, false, nil
			}}
			err := stopObservedProcessAgent(ctx, binding, s)
			if tc.stale {
				requireObservedStopCode(t, err, CodeStopAgentStale)
				if !errors.Is(err, processhost.ErrStale) {
					t.Fatalf("missing stale cause: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if reads != 1 {
				t.Fatalf("initial observation: got %d reads, want 1", reads)
			}
		})
	}
}

func TestStopObservedProcessAgentBindingAndReadErrors(t *testing.T) {
	_, reg, _, puid := sdkStopFixture(t)
	p, _ := reg.Pane(puid)
	binding := core.ProcessBinding(p.Status.ProcessSession.Binding)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pathErr := errors.New("explicit path unavailable")
	if err := (&Client{pathsErr: pathErr}).StopObservedProcessAgent(ctx, binding); !errors.Is(err, pathErr) {
		t.Fatalf("lost path failure: %v", err)
	}
	for _, clear := range []func(*core.ProcessBinding){
		func(b *core.ProcessBinding) { b.HostInstanceID = "" },
		func(b *core.ProcessBinding) { b.ProjectUID = "" },
		func(b *core.ProcessBinding) { b.WindowUID = "" },
		func(b *core.ProcessBinding) { b.AgentUID = "" },
		func(b *core.ProcessBinding) { b.PaneUID = "" },
		func(b *core.ProcessBinding) { b.Generation = "" },
		func(b *core.ProcessBinding) { b.OperationID = "" },
	} {
		incomplete := binding
		clear(&incomplete)
		err := stopObservedProcessAgent(ctx, incomplete, runtime.ProcessAgentStopper{})
		requireObservedStopCode(t, err, CodeStopAgentStale)
	}
	for _, mode := range []string{"malformed", "directory", "invalid graph"} {
		t.Run(mode, func(t *testing.T) {
			var raw []byte
			switch mode {
			case "malformed":
				raw = []byte("{")
			case "invalid graph":
				raw = snapshotRaw(t)
			}
			c, root := snapshotClient(t, raw)
			path := store.PathFor(c.paths.StateDir)
			if mode == "directory" {
				if err := os.Mkdir(path, 0755); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshotTree(t, root)
			_, loadErr := resources.Load(c.paths)
			err := c.StopObservedProcessAgent(ctx, binding)
			if mode == "invalid graph" {
				if _, strictErr := store.NewStore(path).LoadReadOnly(); strictErr == nil || loadErr != nil || err != nil {
					t.Fatalf("degraded absence: strict=%v load=%v stop=%v", strictErr, loadErr, err)
				}
			} else {
				requireObservedStopCode(t, err, CodeRegistryUnavailable)
				var readFailure *resources.Failure
				if loadErr == nil || !errors.As(err, &readFailure) || err.Error() != loadErr.Error() {
					t.Fatalf("lost Registry read cause: %v / %v", err, loadErr)
				}
				if mode == "directory" {
					var ioErr *os.PathError
					if !errors.As(err, &ioErr) {
						t.Fatalf("lost path error: %v", err)
					}
				}
			}
			if after := snapshotTree(t, root); !reflect.DeepEqual(before, after) {
				t.Fatal("initial error or absence changed filesystem")
			}
		})
	}
}

func TestStopObservedProcessAgentBarrier(t *testing.T) {
	for _, mode := range []string{"retired", "replaced", "owner-changed", "duplicate-agent", "read-error", "canceled", "canceled-at-barrier"} {
		t.Run(mode, func(t *testing.T) {
			c, reg, uid, puid := sdkStopFixture(t)
			p, _ := reg.Pane(puid)
			a, _ := reg.Agent(uid)
			binding := core.ProcessBinding(p.Status.ProcessSession.Binding)
			path := store.PathFor(c.paths.StateDir)
			if mode == "owner-changed" || mode == "duplicate-agent" {
				activation, err := runtime.ReadProcessRetirement(path, p.Status.ProcessSession.Binding, p.Status.LastTermination)
				if err != nil {
					t.Fatal(err)
				}
				p.Status.Activation = m.PaneActivation{
					Kind: m.RuntimeProcess, Process: &activation, AgentUID: uid, Generation: binding.Generation, OperationID: binding.OperationID,
				}
				p.Status.LastTermination, a.Status.LastTermination = nil, nil
				a.Status.Phase = m.PhaseRunning
			}
			cause := errors.New("read barrier Registry")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "canceled" {
				cancel()
			}
			reads := 0
			s := runtime.ProcessAgentStopper{RegistryPath: path, Load: func() (m.Registry, error) {
				reads++
				next := reg.Clone()
				if reads == 2 {
					switch mode {
					case "replaced":
						current, _ := next.Pane(puid)
						current.Status.ProcessSession.Binding.Generation = "replacement"
					case "owner-changed":
						current, _ := next.Agent(uid)
						current.Metadata.OwnerRef.UID = "another-window"
					case "duplicate-agent":
						current, _ := next.Agent(uid)
						next.Agents = append(next.Agents, current.Clone())
					case "read-error":
						cancel()
						return m.Registry{}, &resources.Failure{Code: string(CodeRegistryUnavailable), Cause: cause}
					case "canceled-at-barrier":
						cancel()
					}
				}
				return next, nil
			}, CallStop: func(context.Context, m.Registry, m.Agent) error {
				t.Fatal("unexpected Stop IPC")
				return nil
			}, Update: func(context.Context, func(*m.Registry) error) (m.Registry, bool, error) {
				t.Fatal("unexpected StopRequested")
				return m.Registry{}, false, nil
			}, ReadIdentity: func(int) (m.ProcessIdentity, int, error) {
				return m.ProcessIdentity{}, 0, localipc.ErrProcessAbsent
			}}
			err := stopObservedProcessAgent(ctx, binding, s)
			switch mode {
			case "retired":
				if err != nil {
					t.Fatal(err)
				}
				observedReads := reads
				reads = 0
				if err = s.StopExplicit(ctx, reg, a.Clone(), p.Clone()); err != nil || reads != 2 || observedReads != reads+1 {
					t.Fatalf("observed reads=%d, direct barrier reads=%d, err=%v", observedReads, reads, err)
				}
				if err = c.StopObservedProcessAgent(ctx, binding); err != nil {
					t.Fatalf("public retired stop: %v", err)
				}
			case "replaced", "owner-changed", "duplicate-agent":
				requireObservedStopCode(t, err, CodeStopAgentStale)
				if reads != 2 || !errors.Is(err, processhost.ErrStale) {
					t.Fatalf("barrier stale cause %v, count %d", err, reads)
				}
			case "read-error":
				requireObservedStopCode(t, err, CodeRegistryUnavailable)
				if reads != 2 || !errors.Is(err, cause) {
					t.Fatalf("read cause %v, count %d", err, reads)
				}
			default:
				wantReads := 1
				if mode == "canceled-at-barrier" {
					wantReads = 2
				}
				if reads != wantReads || !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation %v, count %d", err, reads)
				}
			}
		})
	}
}

func TestStopObservedProcessAgentSDKEntry(t *testing.T) {
	entry, ok := reflect.TypeFor[*Client]().MethodByName("StopObservedProcessAgent")
	want := reflect.TypeFor[func(*Client, context.Context, core.ProcessBinding) error]()
	if !ok || entry.Type != want {
		t.Fatalf("missing SDK entry with signature %s", want)
	}
}

func TestStopObservedProcessAgentRetirementAndIntent(t *testing.T) {
	for _, mode := range []string{"direct-executor", "cancel-after-admission", "deadline", "activated-claim"} {
		t.Run(mode, func(t *testing.T) {
			_, reg, uid, puid := sdkStopFixture(t)
			path := store.PathFor(t.TempDir())
			p, _ := reg.Pane(puid)
			a, _ := reg.Agent(uid)
			b := p.Status.ProcessSession.Binding
			activation := m.ProcessActivation{
				Binding:     b,
				HostProcess: m.ProcessIdentity{PID: 2000000000, OwnerUID: uint32(os.Getuid()), Start: "fixture-host"},
				Child:       m.ProcessIdentity{PID: 2000000001, OwnerUID: uint32(os.Getuid()), Start: "fixture-child"},
			}
			p.Status.Activation = m.PaneActivation{Kind: m.RuntimeProcess, Process: &activation, AgentUID: uid, Generation: b.Generation, OperationID: b.OperationID}
			p.Status.LastTermination, a.Status.LastTermination = nil, nil
			a.Status.Phase = m.PhaseRunning
			claimPath := runtime.DeferredClaimPath(path, uid)
			if mode == "activated-claim" {
				writeObservedStopClaim(t, claimPath, p, activation.HostProcess)
			}
			budget := 5 * time.Second
			if mode == "deadline" {
				budget = time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), budget)
			defer cancel()
			deadline, _ := ctx.Deadline()
			reads, stops, updates, hostChecks, childChecks := 0, 0, 0, 0, 0
			var receipt *m.TerminationEvidence
			s := runtime.ProcessAgentStopper{
				RegistryPath: path,
				Load:         func() (m.Registry, error) { reads++; return reg.Clone(), nil },
				ClaimStopAdmission: func(m.Registry, func() error) error {
					t.Fatal("active generation took claim-only branch")
					return nil
				},
				CallStop: func(admitted context.Context, snapshot m.Registry, target m.Agent) error {
					stops++
					initial, ok := snapshot.Pane(puid)
					if !ok || initial.Status.ProcessSession.Binding != b || target.Metadata.UID != uid || p.Status.ProcessSession.StopRequested {
						t.Fatal("Stop admitted wrong binding or wrote premature intent")
					}
					got, ok := admitted.Deadline()
					if !ok || got.Before(deadline.Add(-25*time.Millisecond)) || got.After(deadline.Add(25*time.Millisecond)) {
						t.Fatalf("lost earlier deadline: %v / %v", got, deadline)
					}
					if mode == "cancel-after-admission" {
						cancel()
						if admitted.Err() != nil {
							t.Fatalf("admitted context canceled: %v", admitted.Err())
						}
					}
					// Stand-in for the supervisor: publish receipt only after
					// Wait on an inert fixture executable, never a provider.
					child := exec.Command("true")
					if err := child.Run(); err != nil {
						t.Fatal(err)
					}
					exit := child.ProcessState.ExitCode()
					receipt = &m.TerminationEvidence{Source: m.TerminationSourceSupervisor, Classification: m.TerminationNormal, ObservedAt: time.Now(), ExitCode: &exit, AgentUID: uid, PaneUID: puid, Generation: b.Generation, OperationID: b.OperationID}
					p.Status.LastTermination, a.Status.LastTermination = receipt, receipt
					p.Status.Activation = m.PaneActivation{}
					a.Status.Phase = m.PhaseOffline
					return nil
				},
				ReadIdentity: func(pid int) (m.ProcessIdentity, int, error) {
					if witness, err := runtime.ReadProcessRetirement(path, b, receipt); err != nil || witness != activation || p.Status.ProcessSession.StopRequested {
						t.Fatalf("identity checked without durable Wait or with premature intent: %+v / %v", witness, err)
					}
					if pid == activation.HostProcess.PID {
						hostChecks++
						if hostChecks == 1 || mode == "deadline" {
							return activation.HostProcess, 0, nil
						}
					} else if pid == activation.Child.PID {
						childChecks++
					} else {
						t.Fatalf("unexpected PID %d", pid)
					}
					return m.ProcessIdentity{}, 0, localipc.ErrProcessAbsent
				},
				Update: func(ctx context.Context, apply func(*m.Registry) error) (m.Registry, bool, error) {
					updates++
					if hostChecks != 2 || childChecks != 1 || ctx.Err() != nil || p.Status.ProcessSession.StopRequested {
						t.Fatal("intent attempted before both retirement checks")
					}
					err := apply(&reg)
					return reg, err == nil, err
				},
			}
			var err error
			if mode == "direct-executor" {
				err = s.StopExplicit(ctx, reg.Clone(), a.Clone(), p.Clone())
			} else {
				err = stopObservedProcessAgent(ctx, core.ProcessBinding(b), s)
			}
			if stops != 1 || !m.SameProcessWait(p.Status.LastTermination, receipt) {
				t.Fatalf("lost Stop/Wait: stops=%d, err=%v", stops, err)
			}
			if mode == "deadline" {
				requireObservedStopCode(t, err, CodeStopAgentWaitUnconfirmed)
				if !errors.Is(err, context.DeadlineExceeded) || hostChecks == 0 || childChecks != 0 || updates != 0 || p.Status.ProcessSession.StopRequested {
					t.Fatalf("deadline reported retired or recorded intent: %v", err)
				}
				return
			}
			wantReads := 4 // Initial observation, admission barrier, two Wait polls.
			if mode == "direct-executor" {
				wantReads-- // Existing executor starts at the barrier.
			}
			if mode == "activated-claim" {
				wantReads++
				claim, readErr := runtime.ReadDeferredClaim(claimPath)
				if readErr != nil || claim.Nonce != "claim" || claim.StopRequested {
					t.Fatalf("active Stop mutated claimant: %+v / %v", claim, readErr)
				}
			}
			if err != nil || reads != wantReads || updates != 1 || !p.Status.ProcessSession.StopRequested {
				t.Fatalf("err=%v, reads=%d (want %d), updates=%d, intent=%v", err, reads, wantReads, updates, p.Status.ProcessSession.StopRequested)
			}
		})
	}
}

func writeObservedStopClaim(t *testing.T, path string, p *m.Pane, identity m.ProcessIdentity) {
	t.Helper()
	unlock, err := runtime.LockDeferredClaim(path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	session := p.Status.ProcessSession
	err = runtime.WriteDeferredClaim(path, runtime.DeferredClaimRecord{
		Version: 1, Agent: session.Binding.AgentUID, Binding: session.Binding, Provider: session.Provider,
		Thread: session.ThreadID, Session: session.SessionID, Process: identity, Nonce: "claim", Detached: true,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStopObservedProcessAgentClaimRelease(t *testing.T) {
	_, reg, uid, puid := sdkStopFixture(t)
	p, _ := reg.Pane(puid)
	a, _ := reg.Agent(uid)
	p.Status.LastTermination, a.Status.LastTermination = nil, nil
	path := store.PathFor(t.TempDir())
	claimPath := runtime.DeferredClaimPath(path, uid)
	claimant := exec.Command("sleep", "10")
	if err := claimant.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = claimant.Process.Kill(); _ = claimant.Wait() })
	identity, _, err := localipc.Process(claimant.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	writeObservedStopClaim(t, claimPath, p, identity)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	released, updated := false, false
	reads := 0
	s := runtime.ProcessAgentStopper{
		RegistryPath: path,
		Load:         func() (m.Registry, error) { reads++; return reg.Clone(), nil },
		CallStop: func(context.Context, m.Registry, m.Agent) error {
			t.Fatal("claim-only release called provider")
			return nil
		},
		ClaimStopAdmission: func(_ m.Registry, apply func() error) error {
			if err := apply(); err != nil {
				return err
			}
			claim, err := runtime.ReadDeferredClaim(claimPath)
			if err != nil || !claim.StopRequested || p.Status.ProcessSession.StopRequested {
				t.Fatalf("claim admission ordering: %+v / %v", claim, err)
			}
			cancel()
			if err := claimant.Process.Kill(); err != nil {
				return err
			}
			if err := claimant.Wait(); err == nil {
				t.Fatal("expected fixture claimant to be signaled")
			}
			if err := os.Remove(claimPath); err != nil {
				return err
			}
			released = true
			return nil
		},
		Update: func(ctx context.Context, apply func(*m.Registry) error) (m.Registry, bool, error) {
			if !released || updated || ctx.Err() != nil || p.Status.ProcessSession.StopRequested {
				t.Fatal("intent attempted before claim release")
			}
			updated = true
			err := apply(&reg)
			return reg, err == nil, err
		},
	}
	err = stopObservedProcessAgent(ctx, core.ProcessBinding(p.Status.ProcessSession.Binding), s)
	// Initial read, barrier, read under the claim guard, then release recheck.
	if err != nil || reads != 4 || !released || !updated || !p.Status.ProcessSession.StopRequested || p.Status.LastTermination != nil || a.Status.LastTermination != nil {
		t.Fatalf("claim-only release=%v, updated=%v, reads=%d, err=%v", released, updated, reads, err)
	}
}
