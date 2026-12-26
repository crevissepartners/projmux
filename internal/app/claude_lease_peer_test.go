package app

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
)

// leaseHelperFixture answers on a real socket with the production readiness
// answer, as this test process. Each value of closed is one connection the
// helper has finished with and closed.
func leaseHelperFixture(t *testing.T) (string, coremetadata.ProcessIdentity, <-chan struct{}) {
	t.Helper()
	// A short root keeps the address inside Darwin's sun_path.
	dir, err := os.MkdirTemp("/tmp", "pmx-lp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "lease.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	closed, done := make(chan struct{}, 16), make(chan struct{})
	go func() {
		defer close(done)
		for {
			connection, err := listener.AcceptUnix()
			if err != nil {
				return
			}
			answerClaudeLeaseReadiness(connection, func() bool { return true }, time.Now)
			closed <- struct{}{}
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		<-done
	})
	self, _, err := claudeadapter.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	return path, self, closed
}

func assertLeaseReadinessByte(t *testing.T, connection net.Conn) {
	t.Helper()
	defer connection.Close()
	_ = connection.SetReadDeadline(time.Now().Add(5 * time.Second))
	var ready [1]byte
	if _, err := io.ReadFull(connection, ready[:]); err != nil || ready[0] != 1 {
		t.Fatalf("readiness byte=%v err=%v", ready, err)
	}
}

// The helper answers and closes at once, so it can close before the asker has
// looked its peer up. Darwin then has no peer to name. That live helper is not
// a different process.
func TestClaudeProcessLeaseHelperClosingFirstKeepsItsPeer(t *testing.T) {
	t.Parallel()
	path, self, closed := leaseHelperFixture(t)
	var first error
	lookups := 0
	connection, outcome, step := claudeadapter.DialLeaseHelper(path, self, func(conn *net.UnixConn) (coremetadata.ProcessIdentity, error) {
		lookups++
		if lookups == 1 {
			select {
			case <-closed:
			case <-time.After(5 * time.Second):
				t.Error("helper did not close")
			}
		}
		peer, err := claudeadapter.PeerProcess(conn)
		if lookups == 1 {
			first = err
		}
		return peer, err
	})
	if outcome != claudeProbeReady {
		t.Fatalf("outcome=%v step=%q lookups=%d first=%v", outcome, step, lookups, first)
	}
	assertLeaseReadinessByte(t, connection)
	// The premise on a real socket: only Darwin loses the peer at its close.
	if runtime.GOOS == "darwin" {
		if !errors.Is(first, localipc.ErrPeerClosed) || lookups != 2 {
			t.Fatalf("first lookup error=%v lookups=%d, want the closed peer and one redial", first, lookups)
		}
	} else if first != nil || lookups != 1 {
		t.Fatalf("first lookup error=%v lookups=%d", first, lookups)
	}
}

// The same ordering on every platform: the first lookup reports a closed peer.
func TestClaudeProcessLeaseClosedPeerIsDialedAgainWithinABound(t *testing.T) {
	t.Parallel()
	path, self, _ := leaseHelperFixture(t)
	lookups := 0
	connection, outcome, step := claudeadapter.DialLeaseHelper(path, self, func(conn *net.UnixConn) (coremetadata.ProcessIdentity, error) {
		lookups++
		if lookups == 1 {
			return coremetadata.ProcessIdentity{}, localipc.ErrPeerClosed
		}
		return self, nil
	})
	if outcome != claudeProbeReady || lookups != 2 {
		t.Fatalf("outcome=%v step=%q lookups=%d", outcome, step, lookups)
	}
	assertLeaseReadinessByte(t, connection)

	// A peer that is never named stays refused after a fixed number of dials.
	lookups = 0
	connection, outcome, step = claudeadapter.DialLeaseHelper(path, self, func(*net.UnixConn) (coremetadata.ProcessIdentity, error) {
		lookups++
		return coremetadata.ProcessIdentity{}, localipc.ErrPeerClosed
	})
	if connection != nil || outcome != claudeProbeStale || step != claudeadapter.LeaseStepPeerClosed || lookups != 3 {
		t.Fatalf("outcome=%v step=%q lookups=%d", outcome, step, lookups)
	}
}

// Another process answering is refused at the first lookup, with no redial.
func TestClaudeProcessLeaseOtherPeerIsRefused(t *testing.T) {
	t.Parallel()
	path, self, _ := leaseHelperFixture(t)
	other := self
	other.PID++
	for name, lookup := range map[string]func(*net.UnixConn) (coremetadata.ProcessIdentity, error){
		"other process": claudeadapter.PeerProcess,
		"lookup failed": func(*net.UnixConn) (coremetadata.ProcessIdentity, error) {
			return self, errors.New("helper peer unavailable")
		},
	} {
		lookups := 0
		connection, outcome, step := claudeadapter.DialLeaseHelper(path, other, func(conn *net.UnixConn) (coremetadata.ProcessIdentity, error) {
			lookups++
			return lookup(conn)
		})
		if connection != nil || outcome != claudeProbeStale || step != claudeadapter.LeaseStepPeer || lookups != 1 {
			t.Fatalf("%s: outcome=%v step=%q lookups=%d", name, outcome, step, lookups)
		}
	}
}
