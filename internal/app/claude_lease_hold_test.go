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

// servedLease is one serial accept loop over the helper's own serving step.
type servedLease struct {
	path   string
	holds  *claudeLeaseHolds
	served chan struct{} // one per returned serving step
}

func servedLeaseFixture(t *testing.T, current bool) servedLease {
	t.Helper()
	// A short root keeps the address inside Darwin's sun_path.
	dir, err := os.MkdirTemp("/tmp", "pmx-lh-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	f := servedLease{path: filepath.Join(dir, "lease.sock"), holds: &claudeLeaseHolds{}, served: make(chan struct{}, 4*claudeLeaseHoldLimit)}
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

// ask dials and reads the readiness byte within the client's own bound.
func (f servedLease) ask(t *testing.T) net.Conn {
	t.Helper()
	connection, err := net.Dial("unix", f.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	_ = connection.SetReadDeadline(time.Now().Add(claudeadapter.LeaseReadinessReadTimeout))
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

func assertClosedWithin(t *testing.T, connection net.Conn, bound time.Duration) {
	t.Helper()
	_ = connection.SetReadDeadline(time.Now().Add(bound))
	if rest, err := io.ReadAll(connection); err != nil || len(rest) != 0 {
		t.Fatalf("rest=%v err=%v, want the close", rest, err)
	}
}

// The asker looks its peer up after the helper has answered. Darwin names no
// peer once it has closed, so the helper must still hold the connection then.
func TestClaudeProcessLeaseHelperHoldsUntilTheAskerHasLooked(t *testing.T) {
	t.Parallel()
	f := servedLeaseFixture(t, true)
	self, _, err := claudeadapter.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	lookups := 0
	connection, outcome, step := claudeadapter.DialLeaseHelper(f.path, self, func(conn *net.UnixConn) (coremetadata.ProcessIdentity, error) {
		lookups++
		select {
		case <-f.served:
		case <-time.After(5 * time.Second):
			t.Error("the helper did not finish serving while the asker was connected")
		}
		return claudeadapter.PeerProcess(conn)
	})
	if outcome != claudeProbeReady || lookups != 1 {
		t.Fatalf("outcome=%v step=%q lookups=%d, want the peer named at the first lookup", outcome, step, lookups)
	}
	defer connection.Close()
	var ready [1]byte
	_ = connection.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(connection, ready[:]); err != nil || ready[0] != 1 {
		t.Fatalf("readiness byte=%v err=%v", ready, err)
	}
	assertHeld(t, connection)
}

// Askers that keep their connection, as one does through its coordination
// check, delay no later answer and are all held at once.
func TestClaudeProcessLeaseHoldDelaysNoOtherAsker(t *testing.T) {
	t.Parallel()
	f := servedLeaseFixture(t, true)
	first := f.ask(t)
	second := f.ask(t)
	assertHeld(t, first)
	assertHeld(t, second)
}

// An asker that never closes is held for a bounded time, and only a bounded
// number are held: the oldest makes room. The helper's end closes the rest.
func TestClaudeProcessLeaseHoldEnds(t *testing.T) {
	t.Parallel()
	f := servedLeaseFixture(t, true)
	oldest := f.ask(t)
	for range claudeLeaseHoldLimit - 1 {
		f.ask(t)
	}
	assertHeld(t, oldest)
	newest := f.ask(t)
	assertClosedWithin(t, oldest, time.Second)
	assertHeld(t, newest)
	for range claudeLeaseHoldLimit + 1 {
		<-f.served
	}
	f.holds.mu.Lock()
	held := len(f.holds.held)
	f.holds.mu.Unlock()
	if held > claudeLeaseHoldLimit {
		t.Fatalf("held = %d, want at most %d", held, claudeLeaseHoldLimit)
	}
	assertClosedWithin(t, newest, claudeLeaseHoldTimeout+5*time.Second)

	last := f.ask(t)
	<-f.served
	ending := time.Now()
	f.holds.end()
	if took := time.Since(ending); took >= claudeLeaseHoldTimeout {
		t.Fatalf("end waited %s for a hold", took)
	}
	assertClosedWithin(t, last, time.Second)
}

// A helper that is not current closes without a byte and holds nothing.
func TestClaudeProcessLeaseNotCurrentClosesAtOnce(t *testing.T) {
	t.Parallel()
	f := servedLeaseFixture(t, false)
	connection, err := net.Dial("unix", f.path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	assertClosedWithin(t, connection, time.Second)
	<-f.served
	f.holds.mu.Lock()
	defer f.holds.mu.Unlock()
	if len(f.holds.held) != 0 {
		t.Fatalf("held = %d after an unanswered close", len(f.holds.held))
	}
}
