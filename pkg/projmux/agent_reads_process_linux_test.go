package projmux

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/resources"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// processReadsHost answers the host observation of every running Agent of an
// agentReadsFixture and counts the requests.
type processReadsHost struct {
	requests atomic.Int64
	// pending is the Pending count of the next answers.
	pending  atomic.Int64
	// refuse, when set, runs on each request, which then gets no answer.
	refuse   atomic.Pointer[func()]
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

// One shared reader opens the Registry once for every process read of seven
// running Agents over three cycles, and asks each host every time.
func TestAgentReadsProcessOpensRegistryOnce(t *testing.T) {
	f := newAgentReadsFixture(t)
	host, refs := f.serveProcessReadsHosts(t)
	r, ctx := f.c.NewAgentReads(), context.Background()
	opens := countRegistryOpens(t, f.path, func() {
		for cycle := range 3 {
			host.pending.Store(int64(cycle + 1))
			for _, ref := range refs {
				snapshot, err := r.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: ref})
				if err != nil || snapshot.State != "ready" || snapshot.Pending != cycle+1 {
					t.Errorf("cycle %d %s: %+v %v", cycle, ref, snapshot, err)
				}
			}
		}
	})
	if opens != 1 || host.requests.Load() != 21 {
		t.Fatalf("%d opens, %d host requests, want 1 and 21", opens, host.requests.Load())
	}

	// The Registry file is unchanged, yet a host that is gone shows at once.
	agent, _ := f.registry.Agent(refs[0][len("uid:"):])
	pane, _ := f.registry.Pane(agent.Status.PaneRef)
	if err := os.Remove(runtimeservice.ProcessHostSocket(agent.Spec.Provider, f.path, pane.Metadata.UID, pane.Status.Activation.Generation)); err != nil {
		t.Fatal(err)
	}
	var err error
	opens = countRegistryOpens(t, f.path, func() {
		_, err = r.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: refs[0]})
	})
	requireOwnerGone(t, err, ProcessOwnerSocketGone)
	if opens != 0 {
		t.Fatalf("a dead host: %d opens, want 0", opens)
	}
}

// processReadOutcome is everything a caller can see of one process read.
func processReadOutcome(t *testing.T, snapshot core.AgentProcessSnapshot, err error) string {
	t.Helper()
	out := agentReadOutcome(t, snapshot, err)
	var refusal *Refusal
	if errors.As(err, &refusal) {
		out += "|" + refusal.Reason + "|" + refusal.Field + "|" + refusal.AgentUID
	}
	return out
}

// Every value, refusal code, Reason and text of the shared reader is the one of
// Client.ReadAgentProcess.
func TestAgentReadsProcessMatchesSingleReads(t *testing.T) {
	type world struct {
		client *Client
		req    core.AgentProcessRequest
		// marker is in the outcome, so that no case is empty.
		marker string
	}
	generation := func(state agentProcessFixtureState, marker string) func(*testing.T) world {
		return func(t *testing.T) world {
			f := agentProcessRegistryFixture(t, state)
			return world{f.client, core.AgentProcessRequest{Agent: "uid:" + f.agent}, marker}
		}
	}
	// socket is a current generation whose host process lives, with the given
	// thing at its socket path.
	socket := func(marker string, expected core.AgentProcessSocket, put func(*testing.T, string)) func(*testing.T) world {
		return func(t *testing.T) world {
			f := agentProcessRegistryFixture(t, fixtureCurrentLiveHost)
			put(t, runtimeservice.ProcessHostSocket("codex", store.PathFor(f.state), f.public.Pane, f.public.Generation))
			return world{f.client, core.AgentProcessRequest{Agent: "uid:" + f.agent, Binding: f.public, OwnerSocket: expected}, marker}
		}
	}
	stale := func(t *testing.T, path string) {
		t.Helper()
		listenStaleSocket(t, path)
	}
	running := func(marker string, change func(*testing.T, *agentReadsFixture, *core.AgentProcessRequest)) func(*testing.T) world {
		return func(t *testing.T) world {
			f := newAgentReadsFixture(t)
			_, refs := f.serveProcessReadsHosts(t)
			req := core.AgentProcessRequest{Agent: refs[0]}
			change(t, f, &req)
			return world{f.c, req, marker}
		}
	}
	ref := func(agent string) func(*testing.T, *agentReadsFixture, *core.AgentProcessRequest) {
		return func(_ *testing.T, _ *agentReadsFixture, req *core.AgentProcessRequest) { req.Agent = agent }
	}
	worlds := map[string]func(*testing.T) world{}
	worlds["ready host"] = running(`"state":"ready"`, func(*testing.T, *agentReadsFixture, *core.AgentProcessRequest) {})
	worlds["ended generation"] = generation(fixtureCurrentExited, `"state":"exited"`)
	worlds["retired with a Wait"] = generation(fixtureRetiredExited, `"state":"exited"`)
	worlds["retired bare"] = generation(fixtureRetiredBare, string(CodeProcessClosed))
	worlds["host lost"] = generation(fixtureHostLost, string(CodeProcessClosed))
	worlds["owner identity gone"] = generation(fixtureCurrent, ProcessOwnerIdentityGone)
	worlds["other binding"] = running(string(CodeProcessStale), func(_ *testing.T, _ *agentReadsFixture, req *core.AgentProcessRequest) {
		req.Binding = core.AgentProcessBinding{Host: "host", Pane: "pane-00", Generation: "old"}
	})
	worlds["socket gone"] = socket(ProcessOwnerSocketGone, core.AgentProcessSocket{}, func(*testing.T, string) {})
	worlds["socket is a file"] = socket(ProcessOwnerSocketReplaced, core.AgentProcessSocket{}, func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	})
	worlds["socket refuses"] = socket(string(CodeProcessOwnerUnreachable), core.AgentProcessSocket{}, stale)
	worlds["socket with other id"] = socket(ProcessOwnerSocketReplaced, core.AgentProcessSocket{Device: 1, Inode: 1}, stale)
	worlds["ready host with other id"] = running(ProcessOwnerSocketReplaced, func(_ *testing.T, _ *agentReadsFixture, req *core.AgentProcessRequest) {
		req.OwnerSocket = core.AgentProcessSocket{Device: 1, Inode: 1}
	})
	worlds["no answer"] = func(t *testing.T) world {
		f := newAgentReadsFixture(t)
		host, refs := f.serveProcessReadsHosts(t)
		refuse := func() {}
		host.refuse.Store(&refuse)
		return world{f.c, core.AgentProcessRequest{Agent: refs[0]}, string(CodeProcessOwnerUnreachable)}
	}
	worlds["tmux Agent"] = running("tmux Agents are unsupported", ref("uid:agent-02"))
	worlds["no such uid"] = running("no Agent uid:agent-missing", ref("uid:agent-missing"))
	worlds["bad selector"] = running("must be one exact", ref("agent-00"))
	worlds["broken Registry"] = running(string(CodeRegistryUnavailable), func(t *testing.T, f *agentReadsFixture, _ *core.AgentProcessRequest) {
		f.writeBytes(t, []byte("{ not a registry"))
	})
	for name, build := range worlds {
		t.Run(name, func(t *testing.T) {
			w, ctx := build(t), context.Background()
			snapshot, err := w.client.ReadAgentProcess(ctx, w.req)
			want := processReadOutcome(t, snapshot, err)
			if !strings.Contains(want, w.marker) {
				t.Fatalf("single read lacks %q: %s", w.marker, want)
			}
			r := w.client.NewAgentReads()
			for _, read := range []string{"first", "held"} {
				snapshot, err = r.ReadAgentProcess(ctx, w.req)
				if got := processReadOutcome(t, snapshot, err); got != want {
					t.Errorf("%s read:\n shared %s\n single %s", read, got, want)
				}
			}
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := r.ReadAgentProcess(cancelled, w.req); !errors.Is(err, context.Canceled) {
				t.Errorf("cancelled read: %v", err)
			}
		})
	}
}

// processReadsChange is one change of the Registry under agent-00.
type processReadsChange func(*m.Registry, *m.Agent, *m.Pane)

// changedProcessRegistry is the fixture Registry with change applied, encoded.
func (f *agentReadsFixture) changedProcessRegistry(t *testing.T, change processReadsChange) []byte {
	t.Helper()
	registry := f.registry.Clone()
	agent, _ := registry.Agent("agent-00")
	pane, _ := registry.Pane("pane-00")
	change(&registry, agent, pane)
	data, err := json.Marshal(registry)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A change between two cycles of one held reader, or between a host read that
// failed and the look at the Registry that follows it, is judged as
// Client.ReadAgentProcess judges it.
func TestAgentReadsProcessJudgesRegistryChanges(t *testing.T) {
	f := newAgentReadsFixture(t)
	host, _ := f.serveProcessReadsHosts(t)
	ctx := context.Background()
	original, _ := f.registry.Pane("pane-00")
	binding := original.Status.Activation.Process.Binding
	req := core.AgentProcessRequest{Agent: "uid:agent-00", Binding: core.AgentProcessBinding{Host: binding.HostInstanceID, Pane: binding.PaneUID, Generation: binding.Generation}}
	renamed := func(r *m.Registry, _ *m.Agent, _ *m.Pane) {
		other, _ := r.Agent("agent-01")
		other.Metadata.Name = "renamed"
	}
	ended := func(_ *m.Registry, _ *m.Agent, p *m.Pane) {
		code := 3
		p.Status.LastTermination = &m.TerminationEvidence{Source: m.TerminationSourceSupervisor, Classification: m.ClassifyProcessExit(code, ""), ObservedAt: time.Unix(1700000000, 0).UTC(), AgentUID: binding.AgentUID, PaneUID: binding.PaneUID, Generation: binding.Generation, OperationID: binding.OperationID, ExitCode: &code}
	}
	replaced := func(_ *m.Registry, _ *m.Agent, p *m.Pane) {
		p.Status.Activation.Process.Binding.Generation = "gen-next"
	}
	retired := func(_ *m.Registry, a *m.Agent, p *m.Pane) {
		a.Status.Phase, p.Status.Activation = m.PhaseOffline, m.PaneActivation{}
	}
	deleted := func(r *m.Registry, _ *m.Agent, _ *m.Pane) {
		r.Agents = slices.DeleteFunc(r.Agents, func(v m.Agent) bool { return v.Metadata.UID == "agent-00" })
	}
	unchanged := func(*m.Registry, *m.Agent, *m.Pane) {}

	// One reader is held across the cycles.
	r := f.c.NewAgentReads()
	for i, step := range []struct {
		change processReadsChange
		marker string
	}{
		{unchanged, `"state":"ready"`},
		{renamed, `"state":"ready"`},
		{ended, `"state":"exited"`},
		{replaced, string(CodeProcessStale)},
		{retired, string(CodeProcessClosed)},
		{deleted, "no Agent uid:agent-00"},
		{unchanged, `"state":"ready"`},
	} {
		f.writeBytes(t, f.changedProcessRegistry(t, step.change))
		snapshot, err := f.c.ReadAgentProcess(ctx, req)
		want := processReadOutcome(t, snapshot, err)
		var got string
		opens := countRegistryOpens(t, f.path, func() {
			snapshot, err = r.ReadAgentProcess(ctx, req)
			got = processReadOutcome(t, snapshot, err)
		})
		if got != want || !strings.Contains(got, step.marker) || opens != 1 {
			t.Errorf("cycle %d: %d opens\n shared %s\n single %s", i, opens, got, want)
		}
	}

	// The host takes the request, the Registry changes and no answer follows.
	for name, step := range map[string]struct {
		change processReadsChange
		marker string
	}{
		"unrelated": {renamed, string(CodeProcessOwnerUnreachable)},
		"ended":     {ended, `"state":"exited"`},
		"replaced":  {replaced, string(CodeProcessStale)},
		"retired":   {retired, string(CodeProcessClosed)},
		"deleted":   {deleted, "no Agent uid:agent-00"},
	} {
		next := f.changedProcessRegistry(t, step.change)
		change := func() {
			if err := os.WriteFile(f.path+".next", next, 0o600); err != nil {
				t.Error(err)
			}
			if err := os.Rename(f.path+".next", f.path); err != nil {
				t.Error(err)
			}
		}
		run := func(read func(context.Context, core.AgentProcessRequest) (core.AgentProcessSnapshot, error)) (string, int) {
			host.refuse.Store(&change)
			defer host.refuse.Store(nil)
			var got string
			before := host.requests.Load()
			opens := countRegistryOpens(t, f.path, func() {
				snapshot, err := read(ctx, req)
				got = processReadOutcome(t, snapshot, err)
			})
			if asked := host.requests.Load() - before; asked != 1 {
				t.Errorf("%s: %d host requests, want 1", name, asked)
			}
			return got, opens
		}
		f.write(t, f.registry)
		want, singleOpens := run(f.c.ReadAgentProcess)
		f.write(t, f.registry)
		r := f.c.NewAgentReads()
		if _, err := r.ReadAgentProcess(ctx, req); err != nil {
			t.Fatal(err)
		}
		got, opens := run(r.ReadAgentProcess)
		if got != want || !strings.Contains(got, step.marker) {
			t.Errorf("%s:\n shared %s\n single %s", name, got, want)
		}
		// The held Registry serves the first look; only the change is read.
		if singleOpens != 2 || opens != 1 {
			t.Errorf("%s: %d single opens and %d shared, want 2 and 1", name, singleOpens, opens)
		}
	}
}

// Concurrent process reads, of running and of ended generations, leave the
// held Registry as the file reads.
func TestAgentReadsProcessLeavesTheSharedRegistryUnchanged(t *testing.T) {
	check := func(t *testing.T, c *Client, refs []string) {
		t.Helper()
		r := c.NewAgentReads()
		var readers sync.WaitGroup
		for range 4 {
			for _, ref := range refs {
				readers.Go(func() {
					_, _ = r.ReadAgentProcess(context.Background(), core.AgentProcessRequest{Agent: ref})
				})
			}
		}
		readers.Wait()
		want, err := resources.Load(c.paths)
		if err != nil {
			t.Fatal(err)
		}
		if !r.held || !reflect.DeepEqual(r.registry, want) {
			t.Fatalf("shared Registry changed or was not held: held=%t", r.held)
		}
	}
	f := newAgentReadsFixture(t)
	_, refs := f.serveProcessReadsHosts(t)
	check(t, f.c, refs)
	for _, state := range []agentProcessFixtureState{fixtureCurrentExited, fixtureRetiredExited, fixtureRetiredBare, fixtureHostLost} {
		ended := agentProcessRegistryFixture(t, state)
		check(t, ended.client, []string{"uid:" + ended.agent})
	}
}
