package app

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
)

// serveClaudeHelperSocket serves one of an ended helper's sockets in its
// place, from the process the authority names.
func serveClaudeHelperSocket(t *testing.T, path string, release <-chan struct{}, answer func(*net.UnixConn, <-chan struct{})) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	// The ended helper removed the lease directory; so does this stand-in.
	t.Cleanup(func() { _ = os.Remove(filepath.Dir(path)) })
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	var served sync.WaitGroup
	served.Go(func() {
		for {
			conn, err := listener.AcceptUnix()
			if err != nil {
				return
			}
			served.Go(func() {
				defer conn.Close()
				answer(conn, release)
			})
		}
	})
	t.Cleanup(func() {
		_ = listener.Close()
		served.Wait()
	})
}

// replaceClaudeHelper serves a lease that is always ready and a coordination
// socket that answers "ready" to everything but the silenced operation, which
// it reads and then either holds unanswered or closes.
func replaceClaudeHelper(t *testing.T, lease, coordination, silenced string, closes bool) {
	t.Helper()
	release := make(chan struct{})
	serveClaudeHelperSocket(t, lease, release, func(conn *net.UnixConn, _ <-chan struct{}) {
		_, _ = conn.Write([]byte{1})
		// Keep the connection until the probe is done with it.
		_, _ = io.Copy(io.Discard, conn)
	})
	serveClaudeHelperSocket(t, coordination, release, func(conn *net.UnixConn, release <-chan struct{}) {
		var request struct {
			Operation string `json:"operation"`
		}
		if localipc.ReadJSON(conn, &request) != nil {
			return
		}
		if request.Operation != silenced {
			_ = localipc.WriteJSON(conn, claudeadapter.CoordinationResponse[json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage, json.RawMessage]{
				Version: claudeadapter.CoordinationVersion, Kind: "ready"})
			return
		}
		if !closes {
			<-release
		}
	})
	// Runs before the listeners wait for their connections.
	t.Cleanup(func() { close(release) })
}

// A helper that accepts and does not answer is slow, however the client's
// timeout is noticed; one that closes without answering is stale.
func TestClaudeSilentHelperIsUnansweredAndAClosingOneStale(t *testing.T) {
	for _, operation := range []string{"probe", "eligibility"} {
		for _, closes := range []bool{false, true} {
			name := operation + "/silent"
			want := claudeProbeUnanswered
			if closes {
				name, want = operation+"/closes", claudeProbeStale
			}
			t.Run(name, func(t *testing.T) {
				f := newClaudeEndpointTestFixture(t)
				cancel, done := f.start(t)
				route, reason := f.route(t)
				if reason != "" {
					t.Fatal(reason)
				}
				requireClaudeLeaseServes(t, f.bootstrap.RegistryPath, route, "live fixture lease not ready")
				target, ok := claudeadapter.TargetForRoute(route)
				if !ok {
					t.Fatal("no coordination target")
				}
				cancel()
				<-done
				authority, ok := route.Authority().(coremetadata.ClaudeAuthorityRef)
				if !ok {
					t.Fatal("no Claude authority")
				}
				replaceClaudeHelper(t, claudeadapter.LeaseSocket(f.bootstrap.RegistryPath, route.PaneUID, route.Generation, authority.RegistrationGeneration),
					claudeadapter.CoordinationSocket(f.bootstrap.RegistryPath, target), operation, closes)
				classify := classifyClaudeRegistrationLease
				if operation == "eligibility" {
					classify = classifyClaudeCoordinationEligibility
				}
				// Which of the two timers fires first is a race, so ask often.
				var asked sync.WaitGroup
				for range 8 {
					asked.Go(func() {
						for range 4 {
							if got := classify(f.bootstrap.RegistryPath, route); got != want {
								t.Errorf("outcome = %d, want %d", got, want)
								return
							}
						}
					})
				}
				asked.Wait()
			})
		}
	}
}
