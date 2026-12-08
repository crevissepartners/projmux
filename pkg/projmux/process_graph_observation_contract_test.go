package projmux

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
	"golang.org/x/sys/unix"
)

func TestPreparedProcessGraphUsesObservedOwnerWithoutRefreshing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f := agentProcessRegistryFixture(t, fixtureCurrentLiveHost)
	registryPath := store.PathFor(f.state)
	registry, err := store.NewStore(registryPath).Update(func(reg *m.Registry) error {
		pane, _ := reg.Pane(f.pane)
		pane.Status.Activation.Process.Child = graphFixtureProviderBirth(t)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	pane, _ := registry.Pane(f.pane)
	activation := *pane.Status.Activation.Process
	binding := runtimeservice.ProcessSchemaBinding(activation.Binding)
	view := runtimeservice.ProcessHostObservation{Binding: binding, Host: activation.HostProcess, Child: activation.Child, Provider: "codex", State: "ready"}
	path := runtimeservice.ProcessHostSocket("codex", registryPath, f.pane, f.public.Generation)
	socketDir := filepath.Dir(path)
	if err := os.Mkdir(socketDir, 0700); err != nil {
		t.Fatal(err)
	}
	ownedDir, err := os.Lstat(socketDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		current, err := os.Lstat(socketDir)
		if err != nil || !os.SameFile(ownedDir, current) {
			t.Errorf("fixture socket directory changed: %v", err)
		} else if err := os.Remove(socketDir); err != nil {
			t.Error(err)
		}
	})
	listen := func(path string) *localipc.Listener {
		t.Helper()
		ln, err := localipc.Listen(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		return ln
	}
	owner := listen(path)
	req := core.AgentProcessRequest{Agent: "uid:" + f.agent, Binding: f.public, OwnerSocket: core.AgentProcessSocket{Device: owner.Identity().Device, Inode: owner.Identity().Inode}}
	prepared, _ := mustPrepare(t, f.client, nil)
	cached, err := f.client.ReadRegistrySnapshotCached(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	// The explicit observation uses the real owned socket exchange. Capture
	// the independent request on the other end, not a simulated status row.
	exchange := func() <-chan error {
		done := make(chan error, 1)
		go func() {
			conn, err := owner.Unix.AcceptUnix()
			if err != nil {
				done <- err
				return
			}
			defer conn.Close()
			deadline, _ := ctx.Deadline()
			if err := conn.SetDeadline(deadline); err != nil {
				done <- err
				return
			}
			var request struct{ Observe *processhost.Binding }
			if err := localipc.ReadJSON(conn, &request); err != nil {
				done <- err
				return
			}
			if request.Observe == nil || *request.Observe != binding {
				done <- fmt.Errorf("wrong observation binding: %+v", request.Observe)
				return
			}
			done <- localipc.WriteJSON(conn, struct {
				Accepted    bool
				Observation runtimeservice.ProcessHostObservation
			}{true, view})
		}()
		return done
	}
	checkExchange := func(done <-chan error) {
		t.Helper()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("explicit observation did not contact the exact owner")
		}
		requireGraphSocketNoDial(t, owner)
	}
	done := exchange()
	observed := runtimeservice.ObserveRegistryProcesses(ctx, registry, registryPath, nil)
	checkExchange(done)
	if len(observed.Declared) != 1 || len(observed.Observed) != 1 || observed.Observed[0].Status != "live" {
		t.Fatalf("exact kernel-proven ready owner not inventoried: %+v", observed)
	}
	exact := core.GraphProcessKey{Host: f.public.Host, Pane: f.pane, Generation: f.public.Generation}
	declared := publicGraphProcessKey(&observed.Declared[0])
	observedKey := publicGraphProcessKey(&observed.Observed[0].Key)
	if *declared != exact || *observedKey != exact {
		t.Fatalf("inventory lost exact binding: %+v", observed)
	}
	overlay := PreparedGraphOverlay{
		Runtime:   core.GraphRuntimeInventory{HostMode: "unknown", Unavailable: []core.RuntimeUnavailability{{Scope: "panes", Reason: "no tmux observation"}}},
		Processes: core.GraphProcessInventory{Declared: []core.GraphProcessKey{*declared}, Observed: []core.GraphProcessObservation{{Key: *observedKey, Status: string(observed.Observed[0].Status)}}},
	}
	previousReader := newResourceGraphReader
	newResourceGraphReader = func(config.Paths) runtimeservice.Reader {
		t.Error("cached/read-only path constructed an observing graph reader")
		return runtimeservice.Reader{}
	}
	t.Cleanup(func() { newResourceGraphReader = previousReader })
	checkGraph := func(t *testing.T, o PreparedGraphOverlay, wantLive bool) {
		t.Helper()
		graph := mustResolve(t, f.client, prepared, o)
		got := graphPane(t, graph, f.pane)
		if got.Runtime != nil || got.Process == nil {
			t.Fatalf("native process fell back to tmux coordinates: %+v", got)
		}
		if len(graph.Graph.Agents) != 1 || graph.Graph.Agents[0].Agent.Metadata.UID != f.agent ||
			graph.Graph.Agents[0].Status != got.Status || graph.Graph.Agents[0].Runtime != nil ||
			graph.Graph.Agents[0].Process == nil || *graph.Graph.Agents[0].Process != *got.Process {
			t.Fatalf("agent and pane disagree about the native owner: %+v", graph.Graph.Agents)
		}
		admitted, err := AdmitGraphProcess(o.Processes, got.Pane, core.GraphProcessTurn)
		if wantLive {
			if got.Status != "live" || *got.Process != exact || err != nil || admitted != exact {
				t.Fatalf("exact process did not outrank unavailable tmux: %+v, %+v, %v", got, admitted, err)
			}
		} else if got.Status != "unknown" || admitted != (core.GraphProcessKey{}) || err == nil || !strings.HasPrefix(err.Error(), "process-host-unavailable:") {
			t.Fatalf("non-exact process gained authority: %+v, %+v, %v", got, admitted, err)
		}
	}
	checkGraph(t, overlay, true)
	for _, change := range []string{"missing-observation", "partial-key", "old-generation", "partial-observation", "old-observation"} {
		t.Run(change, func(t *testing.T) {
			o := overlay
			o.Processes = overlay.Processes.Clone()
			switch change {
			case "missing-observation":
				o.Processes.Observed = nil
			case "partial-key":
				o.Processes.Declared[0].Host = ""
				o.Processes.Observed[0].Key.Host = ""
			case "old-generation":
				o.Processes.Declared[0].Generation = "previous-generation"
				o.Processes.Observed[0].Key.Generation = "previous-generation"
			case "partial-observation":
				o.Processes.Observed[0].Key.Host = ""
			case "old-observation":
				o.Processes.Observed[0].Key.Generation = "previous-generation"
			}
			checkGraph(t, o, false)
		})
	}
	requireGraphSocketNoDial(t, owner)

	parked := filepath.Join(filepath.Dir(path), "old.sock")
	// Rename changes ctime, so Listener.Close's original identity no longer
	// authorizes unlink at either name. Check the original inode before
	// passing freshly inspected evidence to the exact unlink guard.
	t.Cleanup(func() {
		initial := owner.Identity()
		for _, candidate := range []string{parked, path} {
			if _, err := os.Lstat(candidate); os.IsNotExist(err) {
				continue
			}
			current, err := localipc.InspectOwnedSocket(candidate)
			if err != nil || current.Device != initial.Device || current.Inode != initial.Inode || current.Owner != initial.Owner {
				t.Errorf("fixture socket changed at %s: %+v, %v", candidate, current, err)
				continue
			}
			if err := localipc.RemoveOwnedSocket(candidate, current); err != nil {
				t.Error(err)
			}
		}
	})
	if err := os.Rename(path, parked); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"absent", "replaced"} {
		var replacement *localipc.Listener
		if phase == "replaced" {
			replacement = listen(path)
			if replacement.Identity() == owner.Identity() {
				t.Fatal("replacement did not change the inode")
			}
		}
		if _, err := f.client.ReadRegistrySnapshotCached(ctx, &cached); err != nil {
			t.Fatal(err)
		}
		checkGraph(t, overlay, true) // stays cached until the caller refreshes
		_, err := f.client.ReadAgentProcess(ctx, req)
		if phase == "absent" {
			requireOwnerGone(t, err, ProcessOwnerSocketGone)
		} else {
			requireOwnerGone(t, err, ProcessOwnerSocketReplaced)
			requireGraphSocketNoDial(t, replacement)
			if err := replacement.Close(); err != nil {
				t.Fatal(err)
			}
		}
		requireGraphSocketNoDial(t, owner)
	}
	if err := os.Rename(parked, path); err != nil {
		t.Fatal(err)
	}
	done = exchange()
	current, err := f.client.ReadAgentProcess(ctx, req)
	checkExchange(done)
	if err != nil || current.OwnerSocket == nil || *current.OwnerSocket != req.OwnerSocket || current.Running {
		t.Fatalf("explicit SDK refresh lost exact idle owner: %+v, %v", current, err)
	}
}

// The wire observer requires the provider child to be under the owner's
// supervisor. The shell closes after its own child sees EOF on this pipe.
func graphFixtureProviderBirth(t *testing.T) m.ProcessIdentity {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", `exec 3<&0; /bin/cat <&3 >/dev/null & echo "$!"; wait "$!"`)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = input.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	})
	var pid int
	if _, err := fmt.Fscan(output, &pid); err != nil {
		t.Fatal(err)
	}
	birth, parent, err := localipc.Process(pid)
	if err != nil || parent != cmd.Process.Pid || birth.Start == "" {
		t.Fatalf("fixture provider birth: %+v parent=%d, %v", birth, parent, err)
	}
	return birth
}

// Each tested read is synchronous. Poll the kernel accept queue without
// sleeping or starting an acceptor that could race the zero-dial assertion.
func requireGraphSocketNoDial(t *testing.T, ln *localipc.Listener) {
	t.Helper()
	control, err := ln.Unix.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var ready int
	var pollErr error
	if err := control.Control(func(fd uintptr) {
		ready, pollErr = unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 0)
	}); err != nil || pollErr != nil || ready != 0 {
		t.Fatalf("unexpected socket activity: ready=%d, poll=%v, control=%v", ready, pollErr, err)
	}
}
