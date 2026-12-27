package app

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
)

// leaseTestWatch only stops a test that would otherwise hang; no assertion
// depends on how fast the runner is. leaseTestLongHold outlasts every test.
const (
	leaseTestWatch    = 10 * time.Second
	leaseTestLongHold = 5 * time.Minute
)

// servedLease is one serial accept loop over the helper's own serving step.
type servedLease struct {
	path   string
	holds  *claudeLeaseHolds
	served chan struct{} // one per returned serving step
}

func servedLeaseFixture(t *testing.T, current bool, hold time.Duration) servedLease {
	t.Helper()
	// A short root keeps the address inside Darwin's sun_path.
	dir, err := os.MkdirTemp("/tmp", "pmx-lh-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	f := servedLease{path: filepath.Join(dir, "lease.sock"), holds: &claudeLeaseHolds{timeout: hold}, served: make(chan struct{}, 4*claudeLeaseHoldLimit)}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: f.path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			connection, err := listener.AcceptUnix()
			if err != nil {
				return
			}
			f.holds.serve(connection, func() bool { return current }, time.Now)
			f.served <- struct{}{}
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		<-stopped
		f.holds.end()
	})
	return f
}

// ask dials and reads the readiness byte.
func (f servedLease) ask(t *testing.T) net.Conn {
	t.Helper()
	connection, err := net.Dial("unix", f.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	_ = connection.SetReadDeadline(time.Now().Add(leaseTestWatch))
	var ready [1]byte
	if _, err := io.ReadFull(connection, ready[:]); err != nil || ready[0] != 1 {
		t.Fatalf("readiness byte=%v err=%v", ready, err)
	}
	return connection
}

// assertHeld reports whether a further read waits instead of ending.
func assertHeld(t *testing.T, connection net.Conn) {
	t.Helper()
	_ = connection.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
	var more [1]byte
	if _, err := connection.Read(more[:]); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read after the answer = %v, want the connection held open", err)
	}
}

func assertHelperClosed(t *testing.T, connection net.Conn) {
	t.Helper()
	_ = connection.SetReadDeadline(time.Now().Add(leaseTestWatch))
	if rest, err := io.ReadAll(connection); err != nil || len(rest) != 0 {
		t.Fatalf("rest=%v err=%v, want the close", rest, err)
	}
}

// The asker looks its peer up after the helper has answered. Darwin names no
// peer once it has closed, so the helper must still hold the connection then.
func TestClaudeProcessLeaseHelperHoldsUntilTheAskerHasLooked(t *testing.T) {
	t.Parallel()
	f := servedLeaseFixture(t, true, leaseTestLongHold)
	self, _, err := claudeadapter.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	lookups := 0
	connection, outcome, step := claudeadapter.DialLeaseHelper(f.path, self, func(conn *net.UnixConn) (coremetadata.ProcessIdentity, error) {
		lookups++
		select {
		case <-f.served:
		case <-time.After(leaseTestWatch):
			t.Error("the helper did not finish serving while the asker was connected")
		}
		return claudeadapter.PeerProcess(conn)
	})
	if outcome != claudeProbeReady || lookups != 1 {
		t.Fatalf("outcome=%v step=%q lookups=%d, want the peer named at the first lookup", outcome, step, lookups)
	}
	defer connection.Close()
	var ready [1]byte
	_ = connection.SetReadDeadline(time.Now().Add(leaseTestWatch))
	if _, err := io.ReadFull(connection, ready[:]); err != nil || ready[0] != 1 {
		t.Fatalf("readiness byte=%v err=%v", ready, err)
	}
	assertHeld(t, connection)
}

// An asker that keeps its connection, as one does through its coordination
// check, delays no later answer: the next one arrives while the first is held.
func TestClaudeProcessLeaseHoldDelaysNoOtherAsker(t *testing.T) {
	t.Parallel()
	f := servedLeaseFixture(t, true, leaseTestLongHold)
	first := f.ask(t)
	second := f.ask(t)
	assertHeld(t, first)
	assertHeld(t, second)
}

// Only a bounded number are held: the oldest makes room. The helper's end
// closes the rest without waiting for their holds.
func TestClaudeProcessLeaseHoldsAreLimited(t *testing.T) {
	t.Parallel()
	f := servedLeaseFixture(t, true, leaseTestLongHold)
	oldest := f.ask(t)
	second := f.ask(t)
	for range claudeLeaseHoldLimit - 2 {
		f.ask(t)
	}
	assertHeld(t, oldest)
	newest := f.ask(t)
	assertHelperClosed(t, oldest)
	assertHeld(t, second)
	assertHeld(t, newest)
	for range claudeLeaseHoldLimit + 1 {
		<-f.served
	}
	f.holds.mu.Lock()
	held := len(f.holds.held)
	f.holds.mu.Unlock()
	if held != claudeLeaseHoldLimit {
		t.Fatalf("held = %d, want %d", held, claudeLeaseHoldLimit)
	}

	ended := make(chan struct{})
	go func() {
		defer close(ended)
		f.holds.end()
	}()
	select {
	case <-ended:
	case <-time.After(leaseTestWatch):
		t.Fatal("end waited for a hold")
	}
	assertHelperClosed(t, newest)
}

// An asker that never closes is let go at the time bound.
func TestClaudeProcessLeaseHoldExpires(t *testing.T) {
	t.Parallel()
	f := servedLeaseFixture(t, true, 100*time.Millisecond)
	assertHelperClosed(t, f.ask(t))
}

// A helper that is not current closes without a byte and holds nothing.
func TestClaudeProcessLeaseNotCurrentClosesAtOnce(t *testing.T) {
	t.Parallel()
	f := servedLeaseFixture(t, false, leaseTestLongHold)
	connection, err := net.Dial("unix", f.path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	assertHelperClosed(t, connection)
	<-f.served
	f.holds.mu.Lock()
	defer f.holds.mu.Unlock()
	if len(f.holds.held) != 0 {
		t.Fatalf("held = %d after an unanswered close", len(f.holds.held))
	}
}
