package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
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

// The two answers an owner can give one check.
const claudeOwnerAccepts, claudeOwnerRefuses = true, false

// requireClaudeOwnerAnswer asks the live owner once and reads the answer it
// sent. A failed exchange is neither answer.
func requireClaudeOwnerAnswer(t *testing.T, proof claudeProcessProof, want bool, about string) {
	t.Helper()
	conn, err := dialProcessClaudeHost(proof)
	if err != nil {
		t.Fatalf("reach the owner about %s: %v", about, err)
	}
	defer conn.Close()
	var result claudeProcessCheckResult
	if err := errors.Join(localipc.WriteJSON(conn, claudeProcessCheck{Binding: proof.Binding, Session: proof.Session}),
		conn.CloseWrite(), localipc.ReadJSON(conn, &result)); err != nil {
		t.Fatalf("exchange with the owner about %s: %v", about, err)
	}
	current := result.Valid && result.Process == proof.Process && result.Binding == proof.Binding
	if want == claudeOwnerAccepts && !current || want == claudeOwnerRefuses && result.Valid {
		t.Fatalf("owner answer about %s: %+v", about, result)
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
	requireClaudeOwnerAnswer(t, targetProof, claudeOwnerAccepts, "the current Registry")

	takeOwnProjectName(t, target)
	requireClaudeOwnerAnswer(t, targetProof, claudeOwnerAccepts, "the change just made")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	response, err := requestClaudeCoordination(ctx, source.path, targetRoute, request)
	cancel()
	if err == nil && response.Delivery.State == agentdelivery.StateDelivered {
		t.Fatalf("a damaged Registry delivered: %+v", response)
	}
	requireClaudeOwnerAnswer(t, targetProof, claudeOwnerRefuses, "the Registry input refused")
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

// takeOwnProjectName adds another Project with this Agent's Project name, which
// decodes, fails validation, and leaves the own records alone.
func takeOwnProjectName(t *testing.T, f *processClaudeFixture) {
	t.Helper()
	rewriteClaudeDeliveryRegistry(t, f.path, func(reg *coremetadata.Registry) {
		own, _ := reg.Project(f.binding.Project)
		twin := *own
		twin.Metadata.UID, twin.Spec.Root = "proj-twin", own.Spec.Root+"-twin"
		reg.Projects = append(reg.Projects, twin)
	})
	if _, err := intmetadata.NewStore(f.path).LoadReadOnly(); err == nil {
		t.Fatal("the damaged Registry passes validation")
	}
}

// A refused check or registration ends the putting off: the next check judges
// the whole Registry.
func TestClaudeProcessOwnerJudgesWholeAfterARefusal(t *testing.T) {
	f := newProcessClaudeFixtureWithOwnerContext(t, nil, "", shortTempDomain(t), productProcessOwnerCheck, newClaudeOwnerTestClock().context())
	proof := f.proof(t)
	original, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	// Restored before the fixture stops its provider.
	t.Cleanup(func() { _ = os.WriteFile(f.path, original, 0o600) })
	for name, refuse := range map[string]func(*testing.T, *claudeProcessService){
		"a cancelled check": func(t *testing.T, owner *claudeProcessService) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if owner.checkHook(ctx, "check", f.binding, proof.Process.PID, proof.Session) == nil {
				t.Fatal("the cancelled check was admitted")
			}
		},
		"a refused registration": func(t *testing.T, owner *claudeProcessService) {
			request := claudeProcessCheck{Register: true, Binding: f.binding, Session: proof.Session}
			if owner.check(context.Background(), request, coremetadata.ProcessIdentity{}, proof.Process.PID).Valid {
				t.Fatal("the registration was admitted on a damaged Registry")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			replaceClaudeIdleOwnRegistry(t, f.path, original, time.Time{})
			clock := newClaudeOwnerTestClock()
			owner := &claudeProcessService{handle: f.handle, binding: f.binding, ownedProcess: proof.Process, registryPath: f.path, now: clock.now}
			check := func() error {
				return owner.checkHook(context.Background(), "check", f.binding, proof.Process.PID, proof.Session)
			}
			if err := check(); err != nil {
				t.Fatalf("the current Registry refused: %v", err)
			}
			takeOwnProjectName(t, f)
			if err := check(); err != nil || owner.hookDeferred.IsZero() {
				t.Fatalf("a change elsewhere was not put off: %v", err)
			}
			refuse(t, owner)
			if check() == nil {
				t.Fatal("the check after a refusal answered from the earlier judgment")
			}
		})
	}
}

// helper and input read the Registry again after their hook check accepted it.
// A refusal by that second read ends the earlier judgment too.
func TestClaudeProcessOwnerJudgesWholeAfterARefusedSecondRead(t *testing.T) {
	type damageAfter struct{}
	ownerCheck := func(path string) func(context.Context, processhost.Binding) error {
		current := productProcessOwnerCheck(path)
		return func(ctx context.Context, b processhost.Binding) error {
			if err := current(ctx, b); err != nil || ctx.Value(damageAfter{}) == nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			marker := []byte(`"projects": [`)
			damaged := bytes.Replace(data, marker, []byte(`"projects": [{"metadata":{"uid":7}},`), 1)
			if bytes.Equal(damaged, data) {
				t.Error("the damage moved nothing")
			}
			replaceClaudeIdleOwnRegistry(t, path, damaged, time.Time{})
			return nil
		}
	}
	f := newProcessClaudeFixtureWithOwnerContext(t, nil, "", shortTempDomain(t), ownerCheck, newClaudeOwnerTestClock().context())
	proof := f.proof(t)
	original, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	// Restored before the fixture stops its provider.
	t.Cleanup(func() { _ = os.WriteFile(f.path, original, 0o600) })
	snap, err := f.handle.Observe(f.binding)
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		request  claudeProcessCheck
		answered bool
	}{
		"helper": {request: claudeProcessCheck{Helper: &claudeProcessRegistration{}}},
		// Input answers a lost ownership as not admitted rather than refused.
		"input": {request: claudeProcessCheck{Input: &claudeProcessInput{Connection: snap.Connection}}, answered: true},
	} {
		t.Run(name, func(t *testing.T) {
			replaceClaudeIdleOwnRegistry(t, f.path, original, time.Time{})
			clock := newClaudeOwnerTestClock()
			owner := &claudeProcessService{handle: f.handle, binding: f.binding, ownedProcess: proof.Process, registryPath: f.path, now: clock.now}
			check := func() error {
				return owner.checkHook(context.Background(), "check", f.binding, proof.Process.PID, proof.Session)
			}
			if err := check(); err != nil {
				t.Fatalf("the current Registry refused: %v", err)
			}
			request := test.request
			request.Binding, request.Session = f.binding, proof.Session
			answer := owner.check(context.WithValue(context.Background(), damageAfter{}, true), request, coremetadata.ProcessIdentity{}, proof.Process.PID)
			if answer.Valid != test.answered || answer.Admitted {
				t.Fatalf("answer on the damaged second read: %+v", answer)
			}
			if check() == nil {
				t.Fatal("the check after a refused second read answered from the earlier judgment")
			}
		})
	}
}

// The owner keeps only what its own check judged. Another caller's read of the
// bytes it read first does not stand for that judgment.
func TestClaudeProcessOwnerKeepsOnlyWhatItJudged(t *testing.T) {
	type interleave struct{}
	var accepted, offline []byte
	var binding processhost.Binding
	ownerCheck := func(path string) func(context.Context, processhost.Binding) error {
		current := productProcessOwnerCheck(path)
		return func(ctx context.Context, b processhost.Binding) error {
			if ctx.Value(interleave{}) == nil {
				return current(ctx, b)
			}
			// Judge the accepted bytes, then let another caller refuse the
			// ones the guard read first.
			replaceClaudeIdleOwnRegistry(t, path, accepted, time.Time{})
			judged := current(ctx, b)
			replaceClaudeIdleOwnRegistry(t, path, offline, time.Time{})
			if err := productProcessOwnerCheck(path)(context.Background(), binding); !errors.Is(err, processhost.ErrStale) {
				t.Errorf("the other caller answered %v", err)
			}
			return judged
		}
	}
	f := newProcessClaudeFixtureWithOwnerContext(t, nil, "", shortTempDomain(t), ownerCheck, newClaudeOwnerTestClock().context())
	proof := f.proof(t)
	binding = f.binding
	var err error
	if accepted, err = os.ReadFile(f.path); err != nil {
		t.Fatal(err)
	}
	// Restored before the fixture stops its provider.
	t.Cleanup(func() { _ = os.WriteFile(f.path, accepted, 0o600) })
	rewriteClaudeDeliveryRegistry(t, f.path, func(reg *coremetadata.Registry) {
		agent, _ := reg.Agent(binding.Agent)
		agent.Status.Phase = coremetadata.PhaseOffline
	})
	if offline, err = os.ReadFile(f.path); err != nil {
		t.Fatal(err)
	}
	clock := newClaudeOwnerTestClock()
	owner := &claudeProcessService{handle: f.handle, binding: binding, registryPath: f.path, now: clock.now}
	check := func(ctx context.Context) error {
		return owner.checkHook(ctx, "check", binding, proof.Process.PID, proof.Session)
	}
	if err := check(context.WithValue(context.Background(), interleave{}, true)); err != nil {
		t.Fatal(err)
	}
	if owner.hookRecords.Unchanged() {
		t.Fatal("kept bytes the owner never judged")
	}
	clock.set(claudeEndpointPollInterval)
	if check(context.Background()) == nil {
		t.Fatal("the offline Agent was admitted")
	}
}
