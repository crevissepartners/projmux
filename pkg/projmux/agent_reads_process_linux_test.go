package projmux

import (
	"context"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// processReadsHost answers the host observation of every running Agent of an
// agentReadsFixture and counts the requests.
type processReadsHost struct {
	requests atomic.Int64
	// pending is the Pending count of the next answers.
	pending atomic.Int64
	// refuse, when set, runs on each request, which then gets no answer.
	refuse atomic.Pointer[func()]
}

// serveProcessReadsHosts replaces the fixture socket of every running Agent
// with one that answers the host observation, and returns their refs.
func (f *agentReadsFixture) serveProcessReadsHosts(t *testing.T) (*processReadsHost, []string) {
	t.Helper()
	host, refs := &processReadsHost{}, []string{}
	for i, ref := range f.refs {
		if agentReadsKind(i) != "running" {
			continue
		}
		agent, _ := f.registry.Agent(ref[len("uid:"):])
		pane, _ := f.registry.Pane(agent.Status.PaneRef)
		activation := *pane.Status.Activation.Process
		socket := runtimeservice.ProcessHostSocket(agent.Spec.Provider, f.path, pane.Metadata.UID, activation.Binding.Generation)
		if err := os.Remove(socket); err != nil {
			t.Fatal(err)
		}
		host.serve(t, socket, agent.Spec.Provider, activation)
		refs = append(refs, ref)
	}
	return host, refs
}

func (h *processReadsHost) serve(t *testing.T, socket, provider string, activation m.ProcessActivation) {
	t.Helper()
	listener, err := localipc.Listen(socket)
	if err != nil {
		t.Fatal(err)
	}
	var served sync.WaitGroup
	served.Go(func() {
		for {
			conn, err := listener.Unix.AcceptUnix()
			if err != nil {
				return
			}
			h.answer(conn, provider, activation)
			_ = conn.Close()
		}
	})
	t.Cleanup(func() {
		_ = listener.Close()
		served.Wait()
	})
}

func (h *processReadsHost) answer(conn *net.UnixConn, provider string, activation m.ProcessActivation) {
	var request struct{ Observe *processhost.Binding }
	if localipc.ReadJSON(conn, &request) != nil || request.Observe == nil {
		return
	}
	h.requests.Add(1)
	if refuse := h.refuse.Load(); refuse != nil {
		(*refuse)()
		return
	}
	view := runtimeservice.ProcessHostObservation{
		Binding: *request.Observe, Host: activation.HostProcess, Child: activation.Child, Provider: provider,
		State: "ready", Protocol: runtimeservice.ProcessHostProtocol, Pending: int(h.pending.Load()),
	}
	_ = localipc.WriteJSON(conn, struct {
		Accepted    bool
		Observation runtimeservice.ProcessHostObservation
	}{true, view})
}

// Every process host read opens the Registry itself: seven running Agents asked
// three times open it 21 times.
func TestSingleProcessReadsOpenTheRegistryPerRead(t *testing.T) {
	f := newAgentReadsFixture(t)
	host, refs := f.serveProcessReadsHosts(t)
	ctx := context.Background()
	opens := countRegistryOpens(t, f.path, func() {
		for range 3 {
			for _, ref := range refs {
				snapshot, err := f.c.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: ref})
				if err != nil || snapshot.State != "ready" {
					t.Errorf("%s: %+v %v", ref, snapshot, err)
				}
			}
		}
	})
	if len(refs) != 7 || opens != 21 || host.requests.Load() != 21 {
		t.Fatalf("%d hosts, %d opens, %d host requests, want 7, 21 and 21", len(refs), opens, host.requests.Load())
	}
}
