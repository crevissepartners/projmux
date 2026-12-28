package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// claudeDeliveryReuseHelper is one in-process endpoint helper whose provider
// socket this test reads, so a submit runs the whole delivery path.
type claudeDeliveryReuseHelper struct {
	f       *claudeEndpointTestFixture
	route   coremetadata.AgentRouteRef
	target  claudeCoordinationTarget
	store   *messagestore.Store
	mu      sync.Mutex
	frames  [][]byte
	drained chan struct{}
}

func newClaudeDeliveryReuseHelper(t *testing.T) *claudeDeliveryReuseHelper {
	t.Helper()
	h := &claudeDeliveryReuseHelper{f: newClaudeEndpointTestFixtureFor(t, os.Getpid())}
	// A held stat identity and an hour floor leave the idle check's first
	// evaluation as its only one, so what follows is the delivery's own.
	probe, options := newClaudeEndpointIdleProbe(claudeEndpointHeldIdleStat, time.Hour)
	h.f.idle = options
	_, done := h.f.start(t)
	probe.awaitTicks(t, done, 2)
	route, reason := h.f.route(t)
	target, ok := claudeadapter.TargetForRoute(route)
	if reason != "" || !ok {
		t.Fatalf("exact registration unavailable: %s", reason)
	}
	h.route, h.target = route, target
	h.store = messagestore.NewStore(filepath.Dir(filepath.Dir(h.f.bootstrap.RegistryPath)))
	// Connections are read one at a time in the order they were accepted, so
	// reaching the drain mark means every earlier one has been read.
	h.drained = make(chan struct{}, 1)
	accepted := make(chan struct{})
	go func() {
		defer close(accepted)
		for {
			conn, err := h.f.inbox.AcceptUnix()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			frame, _ := io.ReadAll(conn)
			_ = conn.Close()
			if string(frame) == claudeDeliveryDrainMark {
				h.drained <- struct{}{}
				continue
			}
			h.mu.Lock()
			h.frames = append(h.frames, frame)
			h.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = h.f.inbox.Close()
		<-accepted
	})
	return h
}

const claudeDeliveryDrainMark = "drain"

// request stores one accepted message and returns the submit that delivers it.
func (h *claudeDeliveryReuseHelper) request(t *testing.T, ref string) claudeCoordinationRequest {
	t.Helper()
	envelope := dialogueForRoute(ref, h.route, time.Now().UTC())
	envelope.BrokerEnvelope.Source = envelope.BrokerEnvelope.Target
	if _, _, err := h.store.PutAccepted(*envelope.BrokerEnvelope, "claude-coordination"); err != nil {
		t.Fatal(err)
	}
	return claudeCoordinationRequest{Version: claudeCoordinationVersion, Operation: "submit", Target: h.target, Envelope: &envelope}
}

func (h *claudeDeliveryReuseHelper) submit(request claudeCoordinationRequest) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	response, err := requestClaudeCoordination(ctx, h.f.bootstrap.RegistryPath, h.route, request)
	if err != nil || response.Delivery.State != agentdelivery.StateDelivered {
		return fmt.Errorf("submit %s: %+v %v", request.Envelope.MessageRef, response.Delivery, err)
	}
	return nil
}

// writes reads every provider connection made so far, checks that there were
// want of them and reports how many carry each ref. Call it after the submits
// have returned.
func (h *claudeDeliveryReuseHelper) writes(t *testing.T, want int, refs ...string) map[string]int {
	t.Helper()
	mark, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: h.f.inbox.Addr().String(), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = mark.Write([]byte(claudeDeliveryDrainMark))
	if closeErr := mark.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	select {
	case <-h.drained:
	case <-time.After(10 * time.Second):
		t.Fatal("provider connections were not drained")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.frames) != want {
		t.Fatalf("provider connections = %d, want %d", len(h.frames), want)
	}
	counts := map[string]int{}
	for _, ref := range refs {
		for _, frame := range h.frames {
			if bytes.Contains(frame, []byte(ref)) {
				counts[ref]++
			}
		}
	}
	return counts
}

// One delivery checks the target several times. An unchanged Registry is
// decoded by none of them: the helper's idle check has decoded these bytes
// already, so the bound is zero and not one per check.
func TestClaudeHelperDeliveryReusesUnchangedRegistry(t *testing.T) {
	t.Parallel()
	h := newClaudeDeliveryReuseHelper(t)
	const ref = "message-reuse-delivery"
	request := h.request(t, ref)
	decodes := countRegistryDecodes(t, h.f.bootstrap.RegistryPath)
	if err := h.submit(request); err != nil {
		t.Fatal(err)
	}
	if got := decodes.Load(); got != 0 {
		t.Fatalf("one delivery decoded an unchanged Registry %d times", got)
	}
	if got := h.writes(t, 1, ref); got[ref] != 1 {
		t.Fatalf("provider writes = %v", got)
	}
	record, found, err := h.store.Get(ref)
	if err != nil || !found || !record.HandoffObserved || record.Delivery.State != coremessage.StateDelivered {
		t.Fatalf("durable record=%+v found=%t err=%v", record, found, err)
	}
}

// Messages arriving together share the one kept decode; each is delivered once.
func TestClaudeHelperConcurrentDeliveriesLoseAndRepeatNothing(t *testing.T) {
	t.Parallel()
	h := newClaudeDeliveryReuseHelper(t)
	var refs []string
	var requests []claudeCoordinationRequest
	for i := range 8 {
		refs = append(refs, fmt.Sprintf("message-reuse-concurrent-%02d", i))
		requests = append(requests, h.request(t, refs[i]))
	}
	var senders sync.WaitGroup
	results := make(chan error, 2*len(requests))
	for _, request := range requests {
		// The same message twice at once is one delivery.
		for range 2 {
			senders.Go(func() { results <- h.submit(request) })
		}
	}
	senders.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	got := h.writes(t, len(refs), refs...)
	for _, ref := range refs {
		if got[ref] != 1 {
			t.Fatalf("provider writes = %v", got)
		}
		record, found, err := h.store.Get(ref)
		if err != nil || !found || record.Delivery.State != coremessage.StateDelivered {
			t.Fatalf("durable record=%+v found=%t err=%v", record, found, err)
		}
	}
}

// claudeDeliveryCheck is one of the three delivery-time Registry reads, with
// the Registry and the identities it judges.
type claudeDeliveryCheck struct {
	path, agentUID, paneUID, generation string
	current                             func() bool
}

// claudeHelperDeliveryCheck asks the running helper over its coordination
// socket, which answers from its own current check.
func claudeHelperDeliveryCheck(t *testing.T) claudeDeliveryCheck {
	t.Helper()
	f, _, _, route, _ := startClaudeEndpointWithIdleProbe(t, claudeEndpointHeldIdleStat, time.Hour)
	original, err := os.ReadFile(f.bootstrap.RegistryPath)
	if err != nil {
		t.Fatal(err)
	}
	// The helper releases its lease against the Registry it registered in.
	t.Cleanup(func() { _ = os.WriteFile(f.bootstrap.RegistryPath, original, 0o600) })
	return claudeDeliveryCheck{path: f.bootstrap.RegistryPath, agentUID: f.bootstrap.AgentUID, paneUID: f.bootstrap.PaneUID,
		generation: f.bootstrap.Generation, current: func() bool {
			// Only the helper's own stale answer is a refusal; a call that got
			// no answer proves nothing about its check.
			response, err := callClaudeEndpointCoordinationProbe(t, f, route)
			if err != nil || (response.Kind != "ready" && response.Kind != "stale") {
				t.Fatalf("coordination probe = %q, %v", response.Kind, err)
			}
			return response.Kind == "ready"
		}}
}

func claudeBrokerDeliveryCheck(t *testing.T) claudeDeliveryCheck {
	t.Helper()
	f := newClaudeCoordinationTestFixture(t)
	broker, err := newLiveClaudeDialogueBroker(f.registryPath)
	if err != nil {
		t.Fatal(err)
	}
	envelope := *dialogueForRoute("message-reuse-broker", f.route, time.Now().UTC()).BrokerEnvelope
	envelope.Source = envelope.Target
	return claudeDeliveryCheck{path: f.registryPath, agentUID: f.route.AgentUID, paneUID: f.paneUID, generation: f.generation,
		current: func() bool { return broker.Current(envelope) }}
}

func claudeOwnerDeliveryCheck(t *testing.T) claudeDeliveryCheck {
	t.Helper()
	reg, activation := hostLostFixture(t)
	store := intmetadata.NewStore(intmetadata.PathFor(t.TempDir()))
	if _, _, err := store.UpdateConvergent(func(r *coremetadata.Registry) error { *r = reg.Clone(); return nil }); err != nil {
		t.Fatal(err)
	}
	child, lease := activation.Child, coremetadata.ProcessIdentity{PID: 987655, OwnerUID: activation.Child.OwnerUID, Start: "helper"}
	b := processSchemaBinding(activation.Binding)
	service := &claudeProcessService{registryPath: store.Path(), binding: b, ownedProcess: child, ownedHostProcess: activation.HostProcess,
		registration: &coremetadata.ClaudeRegistration{Ready: true, Authority: coremetadata.ClaudeAuthorityRef{Process: child,
			LeaseProcess: lease, SessionID: "session", RegistrationGeneration: "registered"}}}
	request := claudeProcessCheck{Binding: b, Session: "session", Input: &claudeProcessInput{RegistrationGeneration: "registered"}}
	return claudeDeliveryCheck{path: store.Path(), agentUID: b.Agent, paneUID: b.Pane, generation: b.Generation,
		current: func() bool { current, _ := service.inputCurrent(request, lease); return current }}
}

var claudeDeliveryChecks = map[string]func(*testing.T) claudeDeliveryCheck{
	"helper": claudeHelperDeliveryCheck,
	"broker": claudeBrokerDeliveryCheck,
	"owner":  claudeOwnerDeliveryCheck,
}

// The broker's and the owner's checks decode an unchanged Registry no more once
// its bytes have been decoded.
func TestClaudeDeliveryChecksReuseUnchangedRegistry(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"broker", "owner"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			check := claudeDeliveryChecks[name](t)
			if !check.current() {
				t.Fatal("current target refused")
			}
			decodes := countRegistryDecodes(t, check.path)
			var callers sync.WaitGroup
			refused := make(chan struct{}, 10)
			for range 10 {
				callers.Go(func() {
					if !check.current() {
						refused <- struct{}{}
					}
				})
			}
			callers.Wait()
			if len(refused) != 0 {
				t.Fatalf("%d of 10 checks refused the current target", len(refused))
			}
			if got := decodes.Load(); got != 0 {
				t.Fatalf("10 checks decoded an unchanged Registry %d times", got)
			}
		})
	}
}

// rewriteClaudeDeliveryRegistry replaces the Registry file as a writer does,
// without the Store's own checks.
func rewriteClaudeDeliveryRegistry(t *testing.T, path string, mutate func(*coremetadata.Registry)) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var reg coremetadata.Registry
	if err := json.Unmarshal(data, &reg); err != nil {
		t.Fatal(err)
	}
	mutate(&reg)
	if data, err = json.MarshalIndent(reg, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".next", data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".next", path); err != nil {
		t.Fatal(err)
	}
}

// Whatever changes between two checks, the very next one refuses, and so does
// the one after it.
func TestClaudeDeliveryChecksRefuseTheNextCheckAfterAChange(t *testing.T) {
	t.Parallel()
	changes := map[string]func(*testing.T, claudeDeliveryCheck){
		"registration changed, owner agent offline": func(t *testing.T, check claudeDeliveryCheck) {
			rewriteClaudeDeliveryRegistry(t, check.path, func(reg *coremetadata.Registry) {
				// A tmux target records its registration in the Pane; the
				// process owner's check holds its own and judges the Agent.
				pane, _ := reg.Pane(check.paneUID)
				if claude := pane.Status.Activation.Claude; claude != nil && claude.Registration != nil {
					claude.Registration.Authority.LeaseProcess.Start += "-next"
					return
				}
				agent, _ := reg.Agent(check.agentUID)
				agent.Status.Phase = coremetadata.PhaseOffline
			})
		},
		"generation changed": func(t *testing.T, check claudeDeliveryCheck) {
			rewriteClaudeDeliveryRegistry(t, check.path, func(reg *coremetadata.Registry) {
				pane, _ := reg.Pane(check.paneUID)
				pane.Status.Activation.Generation += "-next"
			})
		},
		"pane changed": func(t *testing.T, check claudeDeliveryCheck) {
			rewriteClaudeDeliveryRegistry(t, check.path, func(reg *coremetadata.Registry) {
				agent, _ := reg.Agent(check.agentUID)
				agent.Status.PaneRef += "-next"
			})
		},
		"file damaged": func(t *testing.T, check claudeDeliveryCheck) {
			data, err := os.ReadFile(check.path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(check.path, data[:len(data)/2], 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"file removed": func(t *testing.T, check claudeDeliveryCheck) {
			if err := os.Remove(check.path); err != nil {
				t.Fatal(err)
			}
		},
		// Only the content tells this one: the size and the modification time
		// are those of the bytes that were current.
		"same size and time, other content": func(t *testing.T, check claudeDeliveryCheck) {
			before, err := os.Stat(check.path)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(check.path)
			if err != nil {
				t.Fatal(err)
			}
			other := []byte(check.generation)
			other[len(other)-1] ^= 1
			changed := bytes.ReplaceAll(data, []byte(check.generation), other)
			if bytes.Equal(changed, data) {
				t.Fatal("the Registry does not name the generation")
			}
			if err := os.WriteFile(check.path, changed, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(check.path, before.ModTime(), before.ModTime()); err != nil {
				t.Fatal(err)
			}
			after, err := os.Stat(check.path)
			if err != nil || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
				t.Fatalf("size or time moved: %v %v", after, err)
			}
			if _, err := intmetadata.NewStore(check.path).LoadDegradedReadOnly(); err != nil {
				t.Fatalf("the changed Registry does not decode: %v", err)
			}
		},
	}
	for name, newCheck := range claudeDeliveryChecks {
		for change, apply := range changes {
			t.Run(name+"/"+change, func(t *testing.T) {
				t.Parallel()
				check := newCheck(t)
				for range 2 {
					if !check.current() {
						t.Fatal("current target refused")
					}
				}
				apply(t, check)
				for attempt := range 2 {
					if check.current() {
						t.Fatalf("check %d after the change accepted the old target", attempt)
					}
				}
			})
		}
	}
}
