package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// claudeIdleOwnOwner answers a helper's host requests and reads no Registry, so
// every decode a test counts is the helper's, and only the helper's own read can
// refuse a change.
type claudeIdleOwnOwner struct {
	mu           sync.Mutex
	proof        claudeProcessProof
	registration *coremetadata.ClaudeRegistration
	generation   string
}

func (o *claudeIdleOwnOwner) serve(listener *localipc.Listener) {
	for {
		conn, err := listener.Unix.AcceptUnix()
		if err != nil {
			return
		}
		o.answer(conn)
	}
}

func (o *claudeIdleOwnOwner) answer(conn *net.UnixConn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(localipc.Deadline))
	var request claudeProcessCheck
	if localipc.ReadJSON(conn, &request) != nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if claim := request.Helper; claim != nil {
		o.registration = nil
		if claim.Phase == "register" {
			registration := claim.Registration
			registration.Ready = true
			o.registration, o.generation = &registration, registration.Authority.RegistrationGeneration
		}
	}
	result := claudeProcessCheckResult{Process: o.proof.Process, Binding: o.proof.Binding, Valid: true, RegistrationGeneration: o.generation}
	if o.registration != nil {
		registration := *o.registration
		result.Registration = &registration
	}
	_ = localipc.WriteJSON(conn, result)
}

func (o *claudeIdleOwnOwner) replaceRegistration() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.registration.Authority.RegistrationGeneration += "-next"
}

type claudeIdleOwnAck chan struct{}

func (a claudeIdleOwnAck) Write(p []byte) (int, error) {
	a <- struct{}{}
	return len(p), nil
}

// claudeIdleOwnHelper is one process host helper serving in this process. The
// test process stands for the host, its parent for the hook, and its
// grandparent for the provider, which is the chain the registration verifies.
type claudeIdleOwnHelper struct {
	path, agentUID, paneUID, generation string
	proof                               claudeProcessProof
	owner                               *claudeIdleOwnOwner
	probe                               *claudeEndpointIdleProbe
	ended                               chan diagnostics.ClaudeRegistrationReason
	done                                chan error
}

func startClaudeIdleOwnHelper(t *testing.T, configure ...func(*claudeEndpointIdleOptions)) *claudeIdleOwnHelper {
	t.Helper()
	root := shortTempDomain(t)
	process := func(pid int) (coremetadata.ProcessIdentity, int) {
		identity, parent, err := localipc.Process(pid)
		if err != nil {
			t.Fatalf("process %d: %v", pid, err)
		}
		return identity, parent
	}
	self, parentPID := process(os.Getpid())
	hook, providerPID := process(parentPID)
	provider, _ := process(providerPID)

	reg, activation := hostLostFixture(t)
	binding := activation.Binding
	pane, _ := reg.Pane(binding.PaneUID)
	pane.Status.Activation.Process.Child, pane.Status.Activation.Process.HostProcess = provider, self
	path := intmetadata.PathFor(filepath.Join(root, "state"))
	if _, _, err := intmetadata.NewStore(path).UpdateConvergent(func(r *coremetadata.Registry) error { *r = reg.Clone(); return nil }); err != nil {
		t.Fatal(err)
	}
	// A record of somebody else, for the tests that change one.
	rewriteClaudeDeliveryRegistry(t, path, func(r *coremetadata.Registry) {
		r.Projects = append(r.Projects, coremetadata.Project{Metadata: coremetadata.ObjectMeta{UID: "proj-somebody-else", Name: "somebody-else"}})
	})

	hostSocket, err := localipc.Listen(filepath.Join(root, "host.sock"))
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(root, "provider.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inbox.Close() })
	if err := os.Chmod(inbox.Addr().String(), 0o600); err != nil {
		t.Fatal(err)
	}
	proof := claudeProcessProof{Binding: processhost.Binding{Host: binding.HostInstanceID, Project: binding.ProjectUID, Window: binding.WindowUID,
		Agent: binding.AgentUID, Pane: binding.PaneUID, Generation: binding.Generation, Operation: binding.OperationID},
		Socket: hostSocket.Path, HostSocket: hostSocket.Identity(), Process: provider, HostProcess: self, Session: "session"}
	owner := &claudeIdleOwnOwner{proof: proof}
	served := make(chan struct{})
	go func() { defer close(served); owner.serve(hostSocket) }()

	h := &claudeIdleOwnHelper{path: path, agentUID: binding.AgentUID, paneUID: binding.PaneUID, generation: binding.Generation,
		proof: proof, owner: owner, ended: make(chan diagnostics.ClaudeRegistrationReason, 1), done: make(chan error, 1)}
	probe, options := newClaudeEndpointIdleProbe((*intmetadata.Store).RegistryFileIdentity, time.Hour)
	h.probe = probe
	for _, set := range configure {
		set(options)
	}
	bootstrap := claudeEndpointBootstrap{RegistryPath: path, AgentUID: binding.AgentUID, PaneUID: binding.PaneUID, Generation: binding.Generation,
		Registration: coremetadata.ClaudeRegistration{Authority: coremetadata.ClaudeAuthorityRef{SessionID: "session", Process: provider,
			LeaseProcess: provider, RegistrationGeneration: "registered"}},
		HookProcess: hook, Socket: inbox.Addr().String(), Token: "fixture-token", ProcessProof: &proof}
	ctx, cancel := context.WithCancel(context.Background())
	ack := make(claudeIdleOwnAck, 1)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		reason := serveClaudeRegistration(ctx, bootstrap, ack, *options)
		h.ended <- reason
		h.done <- nil
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
		_ = hostSocket.Close()
		<-served
	})
	select {
	case <-ack:
	case reason := <-h.ended:
		t.Fatalf("helper did not start: %s", reason)
	case <-time.After(10 * time.Second):
		t.Fatal("helper did not acknowledge")
	}
	if options.handOver == nil {
		probe.awaitTicks(t, h.done, 2)
	}
	return h
}

// A change that touches only other records costs the idle check no decode. The
// delivery-time check still reads the whole Registry and decodes it.
func TestClaudeProcessHelperIdleCheckDecodesOnlyWhenItsOwnRecordsChange(t *testing.T) {
	t.Parallel()
	h := startClaudeIdleOwnHelper(t)
	route, reason := processClaudeRouteResolver(h.path, h.proof)(mustLoadClaudeIdleOwn(t, h.path), h.agentUID)
	if reason != "" {
		t.Fatal(reason)
	}
	target, ok := claudeadapter.TargetForRoute(route)
	if !ok {
		t.Fatal("exact coordination target unavailable")
	}
	decodes := countRegistryDecodes(t, h.path)
	for _, name := range []string{"renamed", "renamed-again"} {
		rewriteClaudeDeliveryRegistry(t, h.path, func(reg *coremetadata.Registry) {
			other, _ := reg.Project("proj-somebody-else")
			other.Metadata.Name = name
		})
		// One tick may have begun before the write; the next ones observe it.
		h.probe.awaitTicks(t, h.done, 3)
	}
	if got := decodes.Load(); got != 0 {
		t.Fatalf("the idle check decoded %d times for changes to other records", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	response, err := requestClaudeCoordination(ctx, h.path, route, claudeCoordinationRequest{Version: claudeCoordinationVersion, Operation: "probe", Target: target})
	if err != nil || response.Kind != "ready" {
		t.Fatalf("delivery-time check = %q, %v", response.Kind, err)
	}
	if got := decodes.Load(); got != 1 {
		t.Fatalf("the delivery-time check decoded %d times, want the whole Registry once", got)
	}
}

func mustLoadClaudeIdleOwn(t *testing.T, path string) coremetadata.Registry {
	t.Helper()
	// A plain read leaves the reused read, which the helper's delivery check
	// shares in this process, as it was.
	reg, err := intmetadata.NewStore(path).LoadDegradedReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// Every change to the helper's own records ends it at the next idle check.
func TestClaudeProcessHelperIdleCheckEndsOnTheNextChange(t *testing.T) {
	t.Parallel()
	read := func(t *testing.T, h *claudeIdleOwnHelper) []byte {
		t.Helper()
		data, err := os.ReadFile(h.path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	rewrite := func(mutate func(*claudeIdleOwnHelper, *coremetadata.Registry)) func(*testing.T, *claudeIdleOwnHelper) {
		return func(t *testing.T, h *claudeIdleOwnHelper) {
			rewriteClaudeDeliveryRegistry(t, h.path, func(reg *coremetadata.Registry) { mutate(h, reg) })
		}
	}
	for name, change := range map[string]func(*testing.T, *claudeIdleOwnHelper){
		"agent stopped": rewrite(func(h *claudeIdleOwnHelper, reg *coremetadata.Registry) {
			agent, _ := reg.Agent(h.agentUID)
			agent.Status.Phase = coremetadata.PhaseOffline
		}),
		"pane replaced": rewrite(func(h *claudeIdleOwnHelper, reg *coremetadata.Registry) {
			agent, _ := reg.Agent(h.agentUID)
			agent.Status.PaneRef += "-next"
		}),
		"generation replaced": rewrite(func(h *claudeIdleOwnHelper, reg *coremetadata.Registry) {
			pane, _ := reg.Pane(h.paneUID)
			pane.Status.Activation.Generation += "-next"
		}),
		// Only the content tells this one: the size and the modification time
		// are those of the bytes that were current.
		"same size and time, other content": func(t *testing.T, h *claudeIdleOwnHelper) {
			before, err := os.Stat(h.path)
			if err != nil {
				t.Fatal(err)
			}
			data := read(t, h)
			other := []byte(h.generation)
			other[len(other)-1] ^= 1
			changed := bytes.ReplaceAll(data, []byte(h.generation), other)
			if bytes.Equal(changed, data) {
				t.Fatal("the Registry does not name the generation")
			}
			if len(changed) != len(data) {
				t.Fatal("the change moved the size")
			}
			replaceClaudeIdleOwnRegistry(t, h.path, changed, before.ModTime())
		},
		// The registration lives in the owner, not the Registry: the idle floor
		// finds it, and the kept own records must not keep the old judgment.
		"registration replaced": func(_ *testing.T, h *claudeIdleOwnHelper) {
			h.owner.replaceRegistration()
			h.probe.clock.Store(int64(2 * time.Hour))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startClaudeIdleOwnHelper(t)
			change(t, h)
			select {
			case reason := <-h.ended:
				if reason != diagnostics.ClaudeRegistrationEndedNotCurrent {
					t.Fatalf("helper ended: %s", reason)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("helper stayed after the change")
			}
		})
	}
}

// Another record damaged in a way that leaves the helper's own records alone is
// still refused by the owner the helper asks first. The owner puts that judgment
// off for at most claudeProcessOwnerDeferBound, whether the file is quiet after
// the damage or keeps changing. A damaged Registry proves nothing about the
// registration, so the helper stays. The owner check is the product's, the
// owner's clock is the test's, and the helper is the product's in its own
// process.
func TestClaudeProcessHelperStaysWhileTheOwnerRefusesAnotherDamagedRecord(t *testing.T) {
	// Each element is another record that carries none of the helper's UIDs. The
	// first verb is a mark the continuing changes rewrite.
	for name, damage := range map[string]struct {
		list, element string
		decodes       bool
	}{
		"type error": {list: "projects", element: `{"metadata":{"uid":7,"annotations":{"mark":"%s"}}}`},
		"duplicate uid": {list: "projects", decodes: true,
			element: `{"metadata":{"uid":"proj-twice","name":"twice-a","annotations":{"mark":"%s"}}},{"metadata":{"uid":"proj-twice","name":"twice-b"}}`},
		// OWN-NAME is the name the helper's own Project already has.
		"duplicate name": {list: "projects", decodes: true,
			element: `{"metadata":{"uid":"proj-same-name","name":"OWN-NAME","annotations":{"mark":"%s"}}}`},
		"broken reference": {list: "agents", decodes: true,
			element: `{"metadata":{"uid":"agent-orphan","name":"orphan","annotations":{"mark":"%s"},"ownerRef":{"kind":"Window","uid":"win-nowhere"}}}`},
	} {
		for _, continuing := range []bool{false, true} {
			mode := "quiet"
			if continuing {
				mode = "continuing"
			}
			t.Run(name+"/"+mode, func(t *testing.T) {
				journalPath := filepath.Join(t.TempDir(), "log", "helper.jsonl")
				t.Setenv("PMX_TEST_HELPER_JOURNAL", journalPath)
				clock := newClaudeOwnerTestClock()
				f := newProcessClaudeFixtureWithOwnerContext(t, processClaudeLeaseReadyProvider, "", shortTempDomain(t), productProcessOwnerCheck, clock.context())
				// The helper is asked only once SessionStart has let it go.
				proof := f.proof(t, func() bool { return processClaudeLeaseHookWaitComplete(f.root) })
				original, err := os.ReadFile(f.path)
				if err != nil {
					t.Fatal(err)
				}
				// Restored before the fixture stops its provider.
				t.Cleanup(func() { _ = os.WriteFile(f.path, original, 0o600) })
				reg, err := f.store.LoadDegradedReadOnly()
				if err != nil {
					t.Fatal(err)
				}
				route, reason := processClaudeRouteResolver(f.path, proof)(reg, f.binding.Agent)
				if reason != "" {
					t.Fatalf("helper is not serving: %s", reason)
				}
				requireClaudeLeaseServes(t, f.path, route, "helper is not serving")
				own := f.store.OwnRecords(intmetadata.OwnRecordUIDs{Project: f.binding.Project, Window: f.binding.Window, Pane: f.binding.Pane, Agent: f.binding.Agent})
				if _, err := own.Load(); err != nil {
					t.Fatal(err)
				}
				requireClaudeOwnerAnswer(t, proof, claudeOwnerAccepts, "the undamaged Registry")

				element := damage.element
				if strings.Contains(element, "OWN-NAME") {
					project, ok := reg.Project(f.binding.Project)
					if !ok {
						t.Fatal("own Project absent")
					}
					element = strings.ReplaceAll(element, "OWN-NAME", project.Metadata.Name)
				}
				damaged := func(mark string) []byte {
					t.Helper()
					marker := []byte(`"` + damage.list + `": [`)
					changed := bytes.Replace(original, marker, append(bytes.Clone(marker), []byte(fmt.Sprintf(element, mark)+",")...), 1)
					if bytes.Equal(changed, original) || !json.Valid(changed) {
						t.Fatalf("could not add the damaged record to %s", damage.list)
					}
					return changed
				}
				replaceClaudeIdleOwnRegistry(t, f.path, damaged("first"), time.Time{})
				// The helper's own read is unmoved: it is the owner that refuses.
				if answer, err := own.Load(); err != nil || len(answer.Projects) != 1 || len(answer.Agents) != 1 {
					t.Fatalf("own read after the damage = %d projects, %d agents, %v", len(answer.Projects), len(answer.Agents), err)
				}
				if _, err := intmetadata.NewStore(f.path).LoadDegradedReadOnly(); (err == nil) != damage.decodes {
					t.Fatalf("damaged Registry decode = %v", err)
				}
				if _, err := intmetadata.NewStore(f.path).LoadReadOnly(); err == nil {
					t.Fatal("the damaged Registry passes validation")
				}
				requireClaudeOwnerAnswer(t, proof, claudeOwnerAccepts, "the change just made")
				if continuing {
					// The bound runs from the first change put off, not the last.
					for step := range 9 {
						clock.set(time.Duration(step+1) * time.Second)
						replaceClaudeIdleOwnRegistry(t, f.path, damaged(fmt.Sprintf("step-%d", step)), time.Time{})
						requireClaudeOwnerAnswer(t, proof, claudeOwnerAccepts, "a change before the bound")
					}
					replaceClaudeIdleOwnRegistry(t, f.path, damaged("last"), time.Time{})
				}
				clock.set(claudeProcessOwnerDeferBound - time.Nanosecond)
				requireClaudeOwnerAnswer(t, proof, claudeOwnerAccepts, "the last moment before the bound")
				clock.set(claudeProcessOwnerDeferBound)
				requireClaudeOwnerAnswer(t, proof, claudeOwnerRefuses, "the bound")
				requireClaudeOwnerAnswer(t, proof, claudeOwnerRefuses, "the check after a refusal")
				// The owner could not judge, which is no proof: the helper stays,
				// refuses delivery, and serves again once the Registry reads.
				if err := checkClaudeProcessHost(proof, false); err == nil || claudeRegistrationEvidence(err) != "" {
					t.Fatalf("the owner's refusal reads as %v", err)
				}
				if probeClaudeRegistrationLease(f.path, route) {
					t.Fatal("delivery was admitted while the owner could not judge")
				}
				replaceClaudeIdleOwnRegistry(t, f.path, original, time.Time{})
				requireClaudeLeaseServes(t, f.path, route, "the helper did not serve again")
				if data, err := os.ReadFile(journalPath); err != nil || bytes.Contains(data, []byte(diagnostics.ClaudeRegistrationEndedNotCurrent)) {
					t.Fatalf("helper ended: %s (%v)", data, err)
				}
			})
		}
	}
}

// A Registry the helper cannot read proves nothing: it stays, refuses delivery,
// and serves the same registration once the file reads again.
func TestClaudeProcessHelperStaysWhileItsRegistryDoesNotRead(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(*testing.T, string, []byte){
		"schema version changed": func(t *testing.T, path string, data []byte) {
			var document map[string]any
			if err := json.Unmarshal(data, &document); err != nil {
				t.Fatal(err)
			}
			document["schemaVersion"] = coremetadata.SchemaVersion + 1
			changed, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			replaceClaudeIdleOwnRegistry(t, path, changed, time.Time{})
		},
		"syntax damaged": func(t *testing.T, path string, data []byte) {
			changed := bytes.Replace(data, []byte(`"somebody-else"`), []byte(`somebody-else`), 1)
			if bytes.Equal(changed, data) {
				t.Fatal("no other record to damage")
			}
			replaceClaudeIdleOwnRegistry(t, path, changed, time.Time{})
		},
		"file removed": func(t *testing.T, path string, _ []byte) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := startClaudeIdleOwnHelper(t)
			route, reason := processClaudeRouteResolver(h.path, h.proof)(mustLoadClaudeIdleOwn(t, h.path), h.agentUID)
			if reason != "" {
				t.Fatal(reason)
			}
			original, err := os.ReadFile(h.path)
			if err != nil {
				t.Fatal(err)
			}
			damage(t, h.path, original)
			h.probe.awaitTicks(t, h.done, 3)
			if probeClaudeRegistrationLease(h.path, route) {
				t.Fatal("delivery was admitted while the Registry did not read")
			}
			replaceClaudeIdleOwnRegistry(t, h.path, original, time.Time{})
			requireClaudeLeaseServes(t, h.path, route, "the helper did not serve again")
		})
	}
}

// requireClaudeLeaseServes waits out a helper that is only slow to answer the
// probe's short bounds. A stale answer fails at once.
func requireClaudeLeaseServes(t *testing.T, registryPath string, route coremetadata.AgentRouteRef, failure string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		outcome, step := classifyClaudeRegistrationLeaseStep(registryPath, route)
		if outcome == claudeProbeReady {
			return
		}
		if outcome != claudeProbeUnanswered || time.Now().After(deadline) {
			t.Fatalf("%s: outcome %d at step %q", failure, outcome, step)
		}
	}
}

// replaceClaudeIdleOwnRegistry replaces the file in one rename, so no reader
// sees it half written, keeping modTime when one is given.
func replaceClaudeIdleOwnRegistry(t *testing.T, path string, data []byte, modTime time.Time) {
	t.Helper()
	next := path + ".next"
	if err := os.WriteFile(next, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if !modTime.IsZero() {
		if err := os.Chtimes(next, modTime, modTime); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(next, path); err != nil {
		t.Fatal(err)
	}
}

func awaitClaudeHelperRecord(t *testing.T, journalPath string, reason diagnostics.ClaudeRegistrationReason) {
	t.Helper()
	journal := diagnostics.NewStore(journalPath)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		events, err := journal.Read()
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Code == reason.Code() {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("helper did not record %s: %+v", reason, events)
		}
	}
}
