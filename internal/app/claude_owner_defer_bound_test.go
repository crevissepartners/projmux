package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// claudeOwnerTestClock is a process owner's clock that moves only when a test
// moves it, from the moment it was made.
type claudeOwnerTestClock struct {
	start  time.Time
	offset atomic.Int64
}

func newClaudeOwnerTestClock() *claudeOwnerTestClock {
	return &claudeOwnerTestClock{start: time.Now()}
}

func (c *claudeOwnerTestClock) now() time.Time { return c.start.Add(time.Duration(c.offset.Load())) }

func (c *claudeOwnerTestClock) set(offset time.Duration) { c.offset.Store(int64(offset)) }

func (c *claudeOwnerTestClock) context() context.Context {
	return context.WithValue(context.Background(), claudeProcessOwnerClockKey{}, c.now)
}

// requireClaudeOwnerAnswer asks the live owner once. A failed exchange is
// neither answer, so it never passes for a refusal.
func requireClaudeOwnerAnswer(t *testing.T, proof claudeProcessProof, want claudeProcessHostCheckOutcome, about string) {
	t.Helper()
	if got := observeClaudeProcessHost(proof, false); got != want {
		t.Fatalf("owner answer about %s = %v, want %v", about, got, want)
	}
}

func TestClaudeProcessOwnerDeferBoundStaysWithinTenSeconds(t *testing.T) {
	t.Parallel()
	if bound := claudeProcessOwnerDeferBound + 2*claudeEndpointPollInterval; bound > 10*time.Second {
		t.Fatalf("a change put off may be judged after %s", bound)
	}
}

// A change to this Agent's own records, to the format, or damage to the file is
// refused by the next check, as before, with the bound far away.
func TestClaudeProcessOwnerRefusesItsOwnChangeAtOnce(t *testing.T) {
	f := newProcessClaudeFixtureWithOwnerContext(t, nil, "", shortTempDomain(t), productProcessOwnerCheck, newClaudeOwnerTestClock().context())
	proof := f.proof(t)
	original, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	// Restored before the fixture stops its provider.
	t.Cleanup(func() { _ = os.WriteFile(f.path, original, 0o600) })
	clock := newClaudeOwnerTestClock()
	owner := &claudeProcessService{handle: f.handle, binding: f.binding, registryPath: f.path, now: clock.now}
	check := func() error {
		return owner.checkHook(context.Background(), "check", f.binding, proof.Process.PID, proof.Session)
	}
	rewrite := func(mutate func(*coremetadata.Registry)) func(*testing.T) {
		return func(t *testing.T) { rewriteClaudeDeliveryRegistry(t, f.path, mutate) }
	}
	replace := func(change func(*testing.T, []byte) []byte) func(*testing.T) {
		return func(t *testing.T) {
			before, err := os.Stat(f.path)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(f.path)
			if err != nil {
				t.Fatal(err)
			}
			changed := change(t, data)
			if bytes.Equal(changed, data) {
				t.Fatal("the change moved nothing")
			}
			replaceClaudeIdleOwnRegistry(t, f.path, changed, before.ModTime())
		}
	}
	for name, change := range map[string]func(*testing.T){
		"agent stopped": rewrite(func(reg *coremetadata.Registry) {
			agent, _ := reg.Agent(f.binding.Agent)
			agent.Status.Phase = coremetadata.PhaseOffline
		}),
		"pane replaced": rewrite(func(reg *coremetadata.Registry) {
			agent, _ := reg.Agent(f.binding.Agent)
			agent.Status.PaneRef += "-next"
		}),
		"generation replaced": rewrite(func(reg *coremetadata.Registry) {
			pane, _ := reg.Pane(f.binding.Pane)
			pane.Status.ProcessSession.Binding.Generation += "-next"
		}),
		"window renamed to nothing": rewrite(func(reg *coremetadata.Registry) {
			window, _ := reg.Window(f.binding.Window)
			window.Metadata.Name = ""
		}),
		"project root removed": rewrite(func(reg *coremetadata.Registry) {
			project, _ := reg.Project(f.binding.Project)
			project.Spec.Root = ""
		}),
		"schema version changed": replace(func(t *testing.T, data []byte) []byte {
			var document map[string]any
			if err := json.Unmarshal(data, &document); err != nil {
				t.Fatal(err)
			}
			document["schemaVersion"] = coremetadata.SchemaVersion + 1
			changed, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			return changed
		}),
		"syntax damaged": replace(func(_ *testing.T, data []byte) []byte { return data[:len(data)/2] }),
		"same size and time, other content": replace(func(_ *testing.T, data []byte) []byte {
			other := []byte(f.binding.Generation)
			other[len(other)-1] ^= 1
			return bytes.ReplaceAll(data, []byte(f.binding.Generation), other)
		}),
		"file removed": func(t *testing.T) {
			if err := os.Remove(f.path); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			replaceClaudeIdleOwnRegistry(t, f.path, original, time.Time{})
			if err := check(); err != nil {
				t.Fatalf("the current Registry refused: %v", err)
			}
			// The owner is putting a change off when its own change arrives.
			rewriteClaudeDeliveryRegistry(t, f.path, func(reg *coremetadata.Registry) { reg.UpdatedAt = time.Unix(1, 0).UTC() })
			if err := check(); err != nil || owner.hookDeferred.IsZero() {
				t.Fatalf("a change elsewhere was not put off: %v", err)
			}
			change(t)
			for range 2 {
				if err := check(); err == nil {
					t.Fatal("the change was admitted")
				}
			}
		})
	}
}

// Input judges the whole Registry even while the owner is putting a change off:
// nothing is reserved on the provider's stream, and the refusal ends the putting
// off. The helper is the product's and the owner check is the product's.
func TestClaudeProcessInputRefusesWhileTheOwnerDefers(t *testing.T) {
	// Both helpers are used only once SessionStart has let them go.
	source := newProcessClaudeFixture(t, processClaudeLeaseReadyProvider)
	sourceProof := source.proof(t, func() bool { return processClaudeLeaseHookWaitComplete(source.root) })
	clock := newClaudeOwnerTestClock()
	target := newProcessClaudeFixtureWithOwnerContext(t, processClaudeLeaseReadyProvider, source.path, shortTempDomain(t), productProcessOwnerCheck, clock.context())
	targetProof := target.proof(t, func() bool { return processClaudeLeaseHookWaitComplete(target.root) })
	original, err := os.ReadFile(source.path)
	if err != nil {
		t.Fatal(err)
	}
	// Restored before the fixtures stop their providers.
	t.Cleanup(func() { _ = os.WriteFile(source.path, original, 0o600) })
	reg, err := source.store.LoadDegradedReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	sourceRoute, reason := processClaudeRouteResolver(source.path, sourceProof)(reg, source.binding.Agent)
	if reason != "" {
		t.Fatal(reason)
	}
	targetRoute, reason := processClaudeRouteResolver(target.path, targetProof)(reg, target.binding.Agent)
	if reason != "" {
		t.Fatal(reason)
	}
	envelope := dialogueForRoute("message-process-deferred", targetRoute, time.Now().UTC())
	envelope.BrokerEnvelope.Source = publicMessageRoute(sourceRoute)
	store := messagestore.NewStore(filepath.Dir(filepath.Dir(source.path)))
	if _, _, err := store.PutAccepted(*envelope.BrokerEnvelope, "claude-coordination"); err != nil {
		t.Fatal(err)
	}
	coordTarget, _ := claudeadapter.TargetForRoute(targetRoute)
	request := claudeCoordinationRequest{Version: claudeCoordinationVersion, Operation: "submit", Target: coordTarget, Envelope: &envelope}
	requireClaudeOwnerAnswer(t, targetProof, claudeProcessHostCurrent, "the current Registry")

	// Another Project takes the name of this one: it decodes and fails validation.
	rewriteClaudeDeliveryRegistry(t, source.path, func(reg *coremetadata.Registry) {
		own, _ := reg.Project(target.binding.Project)
		twin := *own
		twin.Metadata.UID, twin.Spec.Root = "proj-twin", own.Spec.Root+"-twin"
		reg.Projects = append(reg.Projects, twin)
	})
	if _, err := intmetadata.NewStore(source.path).LoadReadOnly(); err == nil {
		t.Fatal("the damaged Registry passes validation")
	}
	requireClaudeOwnerAnswer(t, targetProof, claudeProcessHostCurrent, "the change just made")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	response, err := requestClaudeCoordination(ctx, source.path, targetRoute, request)
	cancel()
	if err == nil && response.Delivery.State == agentdelivery.StateDelivered {
		t.Fatalf("a damaged Registry delivered: %+v", response)
	}
	requireClaudeOwnerAnswer(t, targetProof, claudeProcessHostRejected, "the Registry input refused")
	snapshot, err := target.handle.Observe(target.binding)
	if err != nil || snapshot.Turn != "" || snapshot.MessageReservation != "" {
		t.Fatalf("the refused input reached the provider: %+v %v", snapshot, err)
	}
	events, _, _ := target.handle.Events(target.binding, 0)
	for _, event := range events {
		if event.Kind == "message-reserved" || bytes.Contains(event.Raw, []byte("message-process-deferred")) {
			t.Fatal("the refused input wrote", event)
		}
	}
}
