package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexbroker"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"golang.org/x/sys/unix"
)

// A tmux Codex target proves both ends of a message before it takes it. A check
// that decided nothing is made once more, with every fence read again. A proof
// ends the message at once, and the provider is written to once at most.
func TestTmuxCodexMessageWhoseRouteWasNotJudged(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lease []string
		// The Registry cannot be read this many times.
		unread int
		// replace changes the activation of that end while the source is late.
		replace string
		reads   int
		refusal string
	}{
		{name: "in time", lease: []string{scriptOK}, reads: 1},
		{name: "late once", lease: []string{scriptSilent, scriptOK}, reads: 2},
		{name: "unjudged once", lease: []string{scriptUnjudged, scriptOK}, reads: 2},
		{name: "registry unread once", lease: []string{scriptOK}, unread: 1, reads: 2},
		{name: "late", lease: []string{scriptSilent}, reads: 2, refusal: "could not be checked now"},
		{name: "gone", lease: []string{scriptClose}, reads: 1, refusal: "no longer current"},
		{name: "late then gone", lease: []string{scriptSilent, scriptClose}, reads: 2, refusal: "no longer current"},
		{name: "late and source replaced", lease: []string{scriptSilent}, replace: "source", reads: 1, refusal: "no longer current"},
		{name: "late and target replaced", lease: []string{scriptSilent}, replace: "target", reads: 1, refusal: "no longer current"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, epoch, wire := peerEpochFixture(t, true)
			path := intmetadata.PathFor(t.TempDir())
			registry := &processCodexFixture{path: path, store: intmetadata.NewStore(path)}
			if _, err := registry.store.Update(func(reg *coremetadata.Registry) error { appendPeerFixtureRegistry(t, reg, f.registry); return nil }); err != nil {
				t.Fatal(err)
			}
			source := scriptedClaudeSource(t, registry, tc.lease...)
			now := f.clock
			record, _, err := f.store.PutAccepted(coremessage.Envelope{Version: coremessage.Version, MessageRef: "message-late-source", ConversationRef: "conversation-late-source",
				Source: publicMessageRoute(source), Target: f.route, Authority: coremessage.PeerAuthority(), Payload: "peer text", AcceptedAt: now, Deadline: now.Add(time.Minute)}, "codex-inbox")
			if err != nil {
				t.Fatal(err)
			}
			if tc.replace != "" {
				uid := map[string]string{"source": source.PaneUID, "target": f.route.PaneUID}[tc.replace]
				if _, err := registry.store.Update(func(reg *coremetadata.Registry) error {
					pane, _ := reg.Pane(uid)
					pane.Status.Activation.Generation = "generation-replaced"
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			unread := tc.unread
			configureCodexPeer(epoch, filepath.Dir(filepath.Dir(f.store.Path())), func() (coremetadata.Registry, error) {
				if unread--; unread >= 0 {
					return coremetadata.Registry{}, errors.New("registry is unreadable")
				}
				return registry.store.LoadDegradedReadOnly()
			}, path)
			f.cmd.controlCall = func(ctx context.Context, _ string, _ coremetadata.CodexEndpointRef, _ codexLifecycleIdentity, request agentControlRequest) (agentControlResponse, error) {
				ctx, cancel := context.WithTimeout(ctx, agentControlDeadline)
				defer cancel()
				return epoch.Handle(ctx, request), nil
			}
			got, err := f.cmd.pushCodexCoordination(record, f.target, record.Envelope)
			state, writes := coremessage.StateDelivered, 1
			if tc.refusal != "" {
				state, writes = coremessage.StateFailed, 0
			}
			if got.Delivery.State != state || got.Delivery.OutcomeUnknown || wire.injected != writes || wire.start+wire.steer != 0 || wire.reads != tc.reads {
				t.Fatalf("delivery = %+v (%v) after %d writes and %d reads, want %s after %d and %d", got.Delivery, err, wire.injected, wire.reads, state, writes, tc.reads)
			}
			if tc.refusal != "" && (err == nil || !strings.Contains(err.Error(), tc.refusal) || got.Delivery.Reason != codexPushRefusedReason) {
				t.Fatalf("refusal = %v (%s), want %q", err, got.Delivery.Reason, tc.refusal)
			}
		})
	}
}

// A source that takes all the time it is given leaves enough of it to answer.
func TestTmuxCodexAnswersBeforeItsDeadlineWhenAnEndIsSilent(t *testing.T) {
	t.Parallel()
	f, epoch, wire := peerEpochFixture(t, true)
	r := f.accept(t, "message-silent-end")
	checks := 0
	epoch.peerEnvelope = func(ctx context.Context, _ string) (string, error) {
		checks++
		<-ctx.Done()
		return "", errPeerRouteUndecided
	}
	ctx, cancel := context.WithTimeout(t.Context(), agentControlDeadline)
	defer cancel()
	got := epoch.Handle(ctx, peerRequest(r.Envelope.MessageRef))
	if got.OK || got.Code != "peer-invalid" || ctx.Err() != nil || checks != 2 || wire.injected+wire.start != 0 {
		t.Fatalf("answer = %+v after %d checks (%v), wire = %+v", got, checks, ctx.Err(), wire)
	}
}

// The binding of the target is checked before anything else. One that changed
// ends the message at once; one that could not be read is read once more.
func TestTmuxCodexMessageWhoseBindingWasNotJudged(t *testing.T) {
	unread := errors.New("unreadable")
	for _, tc := range []struct {
		name string
		// registry and pane are the errors of each read in turn; the last repeats.
		registry, pane []error
		replaced       bool
		uid            string
		// checks is the number of Registry reads of a refused message.
		checks  int
		refusal string
	}{
		{name: "registry unread once", registry: []error{unread, nil}, pane: []error{nil}},
		{name: "pane unread once", registry: []error{nil}, pane: []error{unread, nil}},
		{name: "pane unread after the turn state", registry: []error{nil}, pane: []error{nil, unread, nil}},
		{name: "registry unread", registry: []error{unread}, pane: []error{nil}, checks: 2, refusal: "could not be checked now"},
		{name: "pane unread", registry: []error{nil}, pane: []error{unread}, checks: 2, refusal: "could not be checked now"},
		{name: "activation replaced", registry: []error{nil}, pane: []error{nil}, replaced: true, checks: 1, refusal: "generation changed"},
		{name: "pane replaced", registry: []error{nil}, pane: []error{nil}, uid: "another-pane", checks: 1, refusal: "generation changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, epoch, wire := peerEpochFixture(t, true)
			r := f.accept(t, "message-binding")
			step := func(script []error, n int) error { return script[min(n, len(script))-1] }
			loads, looks := 0, 0
			epoch.checkBinding = aiCodexLifecycleSink{
				command: &aiCommand{loadRegistry: func() (coremetadata.Registry, error) {
					loads++
					registry := f.registry.Clone()
					if tc.replaced {
						pane, _ := registry.Pane(epoch.identity.PaneUID)
						pane.Status.Activation.Generation = "generation-replaced"
					}
					return registry, step(tc.registry, loads)
				}},
				runner: phase0RTmuxRunner(func(context.Context, string, ...string) ([]byte, error) {
					looks++
					if tc.uid != "" {
						return []byte(tc.uid), nil
					}
					return []byte(epoch.identity.PaneUID), step(tc.pane, looks)
				}),
			}.CheckBinding
			ctx, cancel := context.WithTimeout(t.Context(), agentControlDeadline)
			defer cancel()
			got := epoch.Handle(ctx, peerRequest(r.Envelope.MessageRef))
			if tc.refusal == "" {
				if !got.OK || wire.injected != 1 {
					t.Fatalf("answer = %+v after %d writes, want one accepted write", got, wire.injected)
				}
				return
			}
			if got.OK || wire.injected != 0 || loads != tc.checks || !strings.Contains(got.Message, tc.refusal) {
				t.Fatalf("answer = %+v after %d checks and %d writes, want %q after %d and none", got, loads, wire.injected, tc.refusal, tc.checks)
			}
		})
	}
}

// A Pane that does not answer cannot use up the time to answer the sender, so
// the refusal stays one that wrote nothing.
func TestTmuxCodexRefusalReachesTheSenderWhenThePaneIsSilent(t *testing.T) {
	for _, first := range []error{nil, errors.New("unreadable")} {
		t.Run(fmt.Sprint(first), func(t *testing.T) {
			t.Parallel()
			f, epoch, wire := peerEpochFixture(t, true)
			r := f.accept(t, "message-silent-pane")
			looks := 0
			epoch.checkBinding = aiCodexLifecycleSink{command: &aiCommand{loadRegistry: f.cmd.loadRegistry}, runner: phase0RTmuxRunner(func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
				if looks++; looks == 1 && first != nil {
					return nil, first
				}
				<-ctx.Done()
				return nil, ctx.Err()
			})}.CheckBinding
			root := shortTempDomain(t)
			server, err := startCodexControlServer(root, phase6CLIEndpoint(), epoch)
			if err != nil {
				t.Fatal(err)
			}
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 2*agentControlDeadline)
			defer cancel()
			response, err := callCodexControl(ctx, root, phase6CLIEndpoint(), epoch.identity, peerRequest(r.Envelope.MessageRef))
			got := classifyCodexTurnPush(agentControlOpPeer, response, err)
			if got.unknown || got.reason != codexPushRefusedReason || looks != 2 || wire.injected+wire.start != 0 {
				t.Fatalf("outcome = %+v (%v) after %d checks, wire = %+v", got, err, looks, wire)
			}
		})
	}
}

// Another holder of the message store is waited for only while there is time to
// answer, both for the stored message and for the claims that are pruned first.
func TestTmuxCodexRefusalReachesTheSenderWhileTheStoreIsHeld(t *testing.T) {
	for _, tc := range []struct {
		name string
		// claimed leaves an earlier claim, so that pruning reads the store first.
		claimed, released bool
		refusal           string
	}{
		{name: "message", refusal: "the source or target of the message could not be checked now"},
		{name: "claims", claimed: true, refusal: "the settled messages of the target could not be checked now"},
		{name: "released", claimed: true, released: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, epoch, wire := peerEpochFixture(t, true)
			if tc.claimed {
				if err := epoch.peerClaim(f.accept(t, "message-earlier").Envelope.MessageRef); err != nil {
					t.Fatal(err)
				}
			}
			r := f.accept(t, "message-held-store")
			lock, err := os.OpenFile(f.store.Path()+".flock", os.O_RDWR, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
				t.Fatal(err)
			}
			if tc.released {
				time.AfterFunc(300*time.Millisecond, func() { _ = unix.Flock(int(lock.Fd()), unix.LOCK_UN) })
			}
			root := shortTempDomain(t)
			server, err := startCodexControlServer(root, phase6CLIEndpoint(), epoch)
			if err != nil {
				t.Fatal(err)
			}
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 2*agentControlDeadline)
			defer cancel()
			response, err := callCodexControl(ctx, root, phase6CLIEndpoint(), epoch.identity, peerRequest(r.Envelope.MessageRef))
			got := classifyCodexTurnPush(agentControlOpPeer, response, err)
			if tc.released {
				if !got.delivered || wire.injected != 1 {
					t.Fatalf("outcome = %+v (%v) after %d writes, want one", got, err, wire.injected)
				}
				return
			}
			if got.delivered || got.unknown || !strings.Contains(response.Message, tc.refusal) || wire.injected+wire.start != 0 {
				t.Fatalf("outcome = %+v, answer = %+v (%v), wire = %+v", got, response, err, wire)
			}
		})
	}
}

// The real broker refuses a second read of a thread within its interval. The
// message is asked about again after it, so the new turn state is really read.
func TestTmuxCodexMessageIsCheckedAgainThroughTheBroker(t *testing.T) {
	for _, tc := range []struct {
		name         string
		late, writes int
	}{{"late once", 1, 1}, {"late", 2, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			identity := brokerTestIdentity("thread-admission")
			ref := coremetadata.CodexEndpointRef{StateDomainID: "admission-state", EndpointGenerationID: "codex-0.162.1"}
			key, err := codexbroker.NewEndpointKey(ref.StateDomainID, ref.EndpointGenerationID)
			if err != nil {
				t.Fatal(err)
			}
			discovery, err := codexbroker.NewDiscovery(shortTempDomain(t), key)
			if err != nil {
				t.Fatal(err)
			}
			endpoint := newBrokerTestEndpoint()
			endpoint.respondWith("thread/read", `{"thread":{"id":"thread-admission","status":{"type":"idle"},"turns":[{"id":"old-turn","status":"completed"}]}}`)
			endpoint.respondWith("turn/start", `{"turn":{"id":"new-turn"}}`)
			broker, err := codexbroker.NewBroker(codexbroker.Config{Endpoint: key,
				Opener: func(context.Context) (codexbroker.Endpoint, error) { return endpoint, nil },
				Lifecycle: func(context.Context, codexappserver.PeerIdentity) (codexappserver.LifecycleEndpoint, error) {
					return &brokerTestLifecycleEndpoint{shared: endpoint, peer: endpoint.peer}, nil
				}})
			if err != nil {
				t.Fatal(err)
			}
			host, err := codexbroker.StartHost(codexbroker.HostConfig{Discovery: discovery, Broker: broker, IdleTimeout: -1})
			if err != nil {
				_ = broker.Close()
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = host.Close(); _ = broker.Close() })
			session := newCodexBrokerObserverSessionOn(identity, "", nil, discovery, nil)
			session.endpoint = ref
			t.Cleanup(func() { _ = session.Close() })
			var control *codexControlEpoch
			startup := make(chan codexObserverStartupResult, 2)
			observer := codexNativeObserver{identity: identity, sink: newRecordingCodexLifecycleSink(), requireControl: true, open: session.Open,
				startControl: func(epoch *codexControlEpoch) (*codexControlServer, error) {
					control = epoch
					return &codexControlServer{epoch: epoch}, nil
				},
				reportStartup: func(result codexObserverStartupResult) { startup <- result }}
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() { done <- observer.Run(ctx) }()
			t.Cleanup(func() { cancel(); <-done })
			ready := waitForCodexObserverStartupResult(t, startup, codexObserverStartupReady)
			checks := 0
			control.peerClaim = func(string) error { return nil }
			control.peerEnvelope = func(context.Context, string) (string, error) {
				if checks++; checks <= tc.late {
					return "", errPeerRouteUndecided
				}
				return "peer text", nil
			}
			// Let the interval of the read at startup pass.
			time.Sleep(codexbroker.LifecycleReadInterval)
			bounded, stop := context.WithTimeout(ctx, agentControlDeadline)
			defer stop()
			got := control.Handle(bounded, agentControlRequest{Identity: identity, Epoch: ready.Epoch, Operation: agentControlOpPeer, RequestKey: "message-late-source"})
			if got.OK != (tc.writes == 1) || !got.OK && got.Code != "peer-invalid" || checks != 2 || endpoint.requestCount("turn/start") != tc.writes {
				t.Fatalf("answer = %+v after %d checks and %d writes, want 2 and %d", got, checks, endpoint.requestCount("turn/start"), tc.writes)
			}
		})
	}
}
