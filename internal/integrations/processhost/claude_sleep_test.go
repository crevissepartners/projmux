package processhost

import (
	"context"
	"errors"
	"testing"
	"time"
)

func (f *idleFixture) stopIfIdle(held int) bool {
	f.t.Helper()
	_, stopping, err := f.p.StopIfIdle(binding(), held, 30*time.Minute)
	if err != nil {
		f.t.Fatal(err)
	}
	return stopping
}

func (f *idleFixture) authority() Authority {
	return Authority{Binding: binding(), Connection: "connection", Session: idleSession}
}

func TestClaudeStopIfIdleKeepsABusyOrRecentProvider(t *testing.T) {
	f := newIdleFixture(t)
	f.result()
	f.now = f.now.Add(30*time.Minute - time.Second)
	if f.stopIfIdle(0) {
		t.Fatal("stopped before the set time")
	}
	f.now = f.now.Add(time.Second)
	for name, held := range map[string]int{"held message": 1, "unreadable store": -1} {
		if f.stopIfIdle(held) {
			t.Fatalf("stopped with %s", name)
		}
	}
	f.line(`{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{}}}`)
	if f.stopIfIdle(0) {
		t.Fatal("stopped with a pending request")
	}
	if f.p.state != "ready" || f.p.sleeping {
		t.Fatalf("a refused stop changed the provider: state=%s sleeping=%v", f.p.state, f.p.sleeping)
	}
}

func TestClaudeStopIfIdleClosesAdmissionWithoutAWrite(t *testing.T) {
	f := newIdleFixture(t)
	f.result()
	f.now = f.now.Add(30 * time.Minute)
	if !f.stopIfIdle(0) {
		t.Fatal("a quiet provider past the set time was kept")
	}
	if f.p.state != "stopping" || !f.p.ownerStopped {
		t.Fatalf("state=%s ownerStopped=%v", f.p.state, f.p.ownerStopped)
	}
	// A Stop arriving now is still admitted, to be remembered by the owner.
	f.p.host.tx.Current = func(context.Context, Binding) error { return nil }
	if err := f.p.ValidateOwnership(context.Background(), binding()); err != nil {
		t.Fatalf("stop ownership while going to sleep = %v", err)
	}
	// The fixture has no stdin: any write would panic.
	_, err := f.p.UserInput(context.Background(), f.authority(), "op", "text")
	if !errors.Is(err, ErrClaudeGoingToSleep) || !errors.Is(err, ErrBusy) {
		t.Fatalf("input while going to sleep = %v", err)
	}
	stale := f.authority()
	stale.Connection = "other"
	if _, err := f.p.UserInput(context.Background(), stale, "op", "text"); !errors.Is(err, ErrStale) {
		t.Fatalf("stale authority = %v", err)
	}
	if f.stopIfIdle(0) {
		t.Fatal("a stopping provider was put to sleep twice")
	}
	// The owner's last synchronization of controls follows the Wait and takes
	// a closed authority in its stride.
	f.p.state = "exited"
	if err := f.p.ValidateAuthority(context.Background(), f.authority()); !errors.Is(err, ErrClosed) {
		t.Fatalf("authority of the ended provider = %v", err)
	}
}

func TestSnapshotForcedStopNeedsTheOwnersStopAndAKilledWait(t *testing.T) {
	forced := Snapshot{ownerStopped: true, State: "exited", Exit: &Exit{Code: -1, Signal: "KILL"}}
	if !forced.ForcedStop() {
		t.Fatal("a killed stop was not reported")
	}
	for name, change := range map[string]func(*Snapshot){
		"died by itself": func(s *Snapshot) { s.ownerStopped = false },
		"failed":         func(s *Snapshot) { s.Failure = "protocol" },
		"unknown end":    func(s *Snapshot) { s.State = "unknown" },
		"no wait":        func(s *Snapshot) { s.Exit = nil },
		"terminated":     func(s *Snapshot) { s.Exit = &Exit{Code: -1, Signal: "TERM"} },
		"exit status":    func(s *Snapshot) { s.Exit = &Exit{Code: 7} },
	} {
		s := forced
		change(&s)
		if s.ForcedStop() {
			t.Fatalf("%s: reported as a killed stop", name)
		}
	}
}

func TestClaudeStopIfIdleRefusesAnotherBinding(t *testing.T) {
	f := newIdleFixture(t)
	if _, stopping, err := f.p.StopIfIdle(Binding{}, 0, time.Minute); stopping || !errors.Is(err, ErrStale) {
		t.Fatalf("stopping=%v err=%v", stopping, err)
	}
}
