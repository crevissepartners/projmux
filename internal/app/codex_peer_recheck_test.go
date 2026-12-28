package app

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
)

// scriptedClaudeSource records a tmux Claude Agent beside the target of f and
// serves its registration helper. Each check of the lease takes one step of
// lease; the last step repeats.
func scriptedClaudeSource(t *testing.T, f *processCodexFixture, lease ...string) coremetadata.AgentRouteRef {
	t.Helper()
	h := newSessionRefHarness(t, aiModeClaude)
	process, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := h.registry.Agent(h.agentUID)
	pane, _ := h.registry.Pane(h.paneUID)
	agent.Status.Phase = coremetadata.PhaseRunning
	authority := coremetadata.ClaudeAuthorityRef{SessionID: "session-late-source", RegistrationGeneration: "registration-late-source", Process: process, LeaseProcess: process}
	pane.Status.Activation = coremetadata.PaneActivation{AgentUID: h.agentUID, Generation: "generation-late-source", RuntimeID: "%40",
		Claude: &coremetadata.ClaudeActivationBinding{Process: process, RegistrationSessionID: authority.SessionID, RegistrationGeneration: authority.RegistrationGeneration,
			Registration: &coremetadata.ClaudeRegistration{Authority: authority, Ready: true}}}
	route, reason := coremetadata.ResolveAgentRoute(*h.registry, h.agentUID)
	if reason != "" {
		t.Fatal(reason)
	}
	if _, err := f.store.Update(func(reg *coremetadata.Registry) error { appendPeerFixtureRegistry(t, reg, *h.registry); return nil }); err != nil {
		t.Fatal(err)
	}
	target, ok := claudeadapter.TargetForRoute(route)
	if !ok {
		t.Fatal("no coordination target")
	}
	release := make(chan struct{})
	var asked atomic.Int32
	serveClaudeHelperSocket(t, claudeadapter.LeaseSocket(f.path, route.PaneUID, route.Generation, authority.RegistrationGeneration), release, func(conn *net.UnixConn, release <-chan struct{}) {
		switch lease[min(int(asked.Add(1)), len(lease))-1] {
		case scriptOK:
			_, _ = conn.Write([]byte{claudeadapter.LeaseReady})
		case scriptUnjudged:
			_, _ = conn.Write([]byte{claudeadapter.LeaseUnjudged})
		case scriptSilent:
			<-release
			return
		default:
			return
		}
		_, _ = io.Copy(io.Discard, conn)
	})
	serveClaudeHelperSocket(t, claudeadapter.CoordinationSocket(f.path, target), release, func(conn *net.UnixConn, _ <-chan struct{}) {
		var request claudeCoordinationRequest
		if localipc.ReadJSON(conn, &request) == nil {
			_ = localipc.WriteJSON(conn, claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "ready"})
		}
	})
	t.Cleanup(func() { close(release) })
	return route
}

// A Codex target proves its message's source before it takes the message. A
// source that is only late proves nothing, so the message is brought again and
// then held. Only a proof ends it as stale, and it is written once at most.
func TestCodexMessageWhoseSourceWasNotJudged(t *testing.T) {
	for _, tc := range []struct {
		name   string
		lease  []string
		state  coremessage.State
		reason string
		starts int
	}{
		{"late once", []string{scriptSilent, scriptOK}, coremessage.StateDelivered, "host-turn-accepted", 1},
		{"unjudged once", []string{scriptUnjudged, scriptOK}, coremessage.StateDelivered, "host-turn-accepted", 1},
		// The first check passes and the one before the write does not.
		{"late before the write", []string{scriptOK, scriptSilent, scriptOK}, coremessage.StateDelivered, "host-turn-accepted", 1},
		{"late", []string{scriptSilent}, coremessage.StateHeld, agentmessages.HoldReasonUnconfirmed, 0},
		{"gone", []string{scriptClose}, coremessage.StateStale, "stale-binding", 0},
		{"late then gone", []string{scriptSilent, scriptClose}, coremessage.StateStale, "stale-binding", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newProcessCodexPeerFixture(t, nil)
			source := scriptedClaudeSource(t, f, tc.lease...)
			store := messagestore.NewStore(f.root)
			f.endpoint.messages.Store(&codexProcessMessages{store: store, endpoints: map[string]*codexProcessEndpoint{f.endpoint.binding.Agent: f.endpoint}})
			route, err := f.endpoint.route(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			record, _, err := store.PutAccepted(coremessage.Envelope{Version: coremessage.Version, MessageRef: "message-late-source", ConversationRef: "conversation-late-source",
				Source: publicMessageRoute(source), Target: publicMessageRoute(route), Authority: coremessage.PeerAuthority(), Payload: "peer text", AcceptedAt: now, Deadline: now.Add(time.Minute)}, "codex-inbox")
			if err != nil {
				t.Fatal(err)
			}
			c := &agentCommand{messageStore: store, messagePaths: agentMessagePaths{registryPath: f.path, loadRegistry: f.store.LoadDegradedReadOnly}}
			got, _ := c.pushProcessCodexCoordination(record, route)
			stored, _, err := store.Get(record.Envelope.MessageRef)
			if err != nil || got.Delivery != stored.Delivery || got.Delivery.State != tc.state || got.Delivery.Reason != tc.reason {
				t.Fatalf("delivery = %+v, stored = %+v (%v), want %s %s", got.Delivery, stored.Delivery, err, tc.state, tc.reason)
			}
			writes := 0
			for _, frame := range f.wire(t) {
				if strings.Contains(string(frame["params"]), "peer text") {
					writes++
				}
			}
			if writes != tc.starts {
				t.Fatalf("the provider was given the message %d times, want %d", writes, tc.starts)
			}
		})
	}
}

type liveCodexMessageRoute struct{ path string }

func (r liveCodexMessageRoute) Resolve(reg coremetadata.Registry, agent coremetadata.Agent) (coremetadata.AgentRouteRef, error) {
	return resolveLiveProcessCodexRoute(context.Background(), r.path, reg, agent.Metadata.UID)
}

// A message held because its source was late is brought again by the release,
// in order with one sent meanwhile, and each is written once.
func TestHeldCodexMessageIsReleasedOnceItsSourceAnswers(t *testing.T) {
	t.Parallel()
	// The second message meets the turn the first one started.
	fixture := mustPatchFixture(processCodexPeerProviderFixture(), " elif method=='turn/interrupt':", " elif method=='thread/inject_items':reply({})\n elif method=='turn/interrupt':")
	f := newProcessCodexPeerFixture(t, func(root, _ string, env []string) processhost.Command {
		return processhost.Command{Path: "python3", Args: []string{"-u", "-c", fixture}, Dir: root, Env: env}
	})
	// Two tries of the send are late, and the first two of the release.
	source := scriptedClaudeSource(t, f, scriptSilent, scriptSilent, scriptSilent, scriptSilent, scriptOK)
	store := messagestore.NewStore(f.root)
	f.endpoint.messages.Store(&codexProcessMessages{store: store, endpoints: map[string]*codexProcessEndpoint{f.endpoint.binding.Agent: f.endpoint}})
	route, err := f.endpoint.route(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	released := 0
	c := &agentCommand{messageStore: store, messageRoute: liveCodexMessageRoute{f.path}, messagePaths: agentMessagePaths{registryPath: f.path, loadRegistry: f.store.LoadDegradedReadOnly},
		messageRelease: func(string) error { released++; return nil }, messageSleep: func(context.Context, time.Duration) error { return nil }}
	registry, err := f.store.LoadDegradedReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	target, _ := registry.Agent(f.endpoint.binding.Agent)
	now := time.Now().UTC()
	refs := []string{"message-held-first", "message-held-second"}
	for i, ref := range refs {
		at := now.Add(time.Duration(i) * time.Millisecond)
		record, _, err := store.PutAccepted(coremessage.Envelope{Version: coremessage.Version, MessageRef: ref, ConversationRef: "conversation-held-codex",
			Source: publicMessageRoute(source), Target: publicMessageRoute(route), Authority: coremessage.PeerAuthority(), Payload: "text of " + ref, AcceptedAt: at, Deadline: at.Add(time.Minute)}, "codex-inbox")
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.deliverOrHoldCoordination(record, *target, route, record.Envelope)
		if err != nil || got.Delivery.State != coremessage.StateHeld || got.Delivery.Reason != agentmessages.HoldReasonUnconfirmed || released != i+1 {
			t.Fatalf("%s: %+v (%v) after %d releases", ref, got.Delivery, err, released)
		}
	}
	if err := c.releaseHeldMessages(f.endpoint.binding.Agent); err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, frame := range f.wire(t) {
		for _, ref := range refs {
			if strings.Contains(string(frame["params"]), "text of "+ref) {
				texts = append(texts, ref)
			}
		}
	}
	if strings.Join(texts, " ") != strings.Join(refs, " ") {
		t.Fatalf("the provider was given %v, want %v", texts, refs)
	}
	for _, ref := range refs {
		if got, _, err := store.Get(ref); err != nil || got.Delivery.State != coremessage.StateDelivered {
			t.Fatalf("%s ended as %+v (%v)", ref, got.Delivery, err)
		}
	}
}

// A Codex host that did not answer in time leaves its message undecided. One
// whose socket is gone, or that answers that the binding ended, proves it stale.
func TestLiveCodexRouteTellsALateHostFromAGoneOne(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		result   processForegroundResult
		err      error
		unjudged bool
	}{
		{"late", processForegroundResult{}, context.DeadlineExceeded, true},
		{"answer lost", processForegroundResult{}, io.EOF, true},
		{"peer unread", processForegroundResult{}, localipc.ErrPeerUnread, true},
		{"host could not judge", processForegroundResult{Stale: true, Unjudged: true}, nil, true},
		{"older host that refused", processForegroundResult{Stale: true}, nil, false},
		{"socket replaced", processForegroundResult{}, localipc.ErrSocketReplaced, false},
		{"nothing listens", processForegroundResult{}, &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := processCodexValidateRefusal(tc.result, tc.err)
			if !errors.Is(err, processhost.ErrStale) || processhost.Unjudged(err) != tc.unjudged {
				t.Fatalf("refusal %v, unjudged %v, want %v", err, processhost.Unjudged(err), tc.unjudged)
			}
		})
	}
}

// pushPeerMessage stores one message to the Codex of f and brings it there.
func pushPeerMessage(t *testing.T, f *processCodexFixture, source coremessage.Route) (stored coremessage.Delivery, writes int, took time.Duration) {
	t.Helper()
	store := messagestore.NewStore(f.root)
	f.endpoint.messages.Store(&codexProcessMessages{store: store, endpoints: map[string]*codexProcessEndpoint{f.endpoint.binding.Agent: f.endpoint}})
	route, err := f.endpoint.route(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	record, _, err := store.PutAccepted(coremessage.Envelope{Version: coremessage.Version, MessageRef: "message-peer-check", ConversationRef: "conversation-peer-check",
		Source: source, Target: publicMessageRoute(route), Authority: coremessage.PeerAuthority(), Payload: "peer text", AcceptedAt: now, Deadline: now.Add(time.Minute)}, "codex-inbox")
	if err != nil {
		t.Fatal(err)
	}
	c := &agentCommand{messageStore: store, messagePaths: agentMessagePaths{registryPath: f.path, loadRegistry: f.store.LoadDegradedReadOnly}}
	started := time.Now()
	_, _ = c.pushProcessCodexCoordination(record, route)
	took = time.Since(started)
	record, _, err = store.Get(record.Envelope.MessageRef)
	if err != nil {
		t.Fatal(err)
	}
	for _, frame := range f.wire(t) {
		if strings.Contains(string(frame["params"]), "peer text") {
			writes++
		}
	}
	return record.Delivery, writes, took
}

// A Codex source whose host takes the connection and never answers uses up no
// more than the time its check has, so the target still answers its sender.
func TestCodexMessageWhoseCodexSourceIsSilentIsHeld(t *testing.T) {
	t.Parallel()
	f := newProcessCodexPeerFixture(t, nil)
	sender := secondPeerSourceFixture(t, f)
	source, err := processCodexMessageRoute(t.Context(), sender.endpoint)
	if err != nil {
		t.Fatal(err)
	}
	s := sender.endpoint.peerSource
	if err := s.close(t.Context()); err != nil {
		t.Fatal(err)
	}
	silent, err := localipc.Listen(s.listener.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	got, writes, took := pushPeerMessage(t, f, source)
	if got.State != coremessage.StateHeld || got.Reason != agentmessages.HoldReasonUnconfirmed || writes != 0 {
		t.Fatalf("%+v after %s with %d writes", got, took, writes)
	}
}

// A message of an earlier activation of its source is stale at the first look,
// also while the helper of the current one cannot judge.
func TestCodexMessageOfAReplacedSourceIsStaleWhateverItsHelperSays(t *testing.T) {
	t.Parallel()
	for _, answer := range []string{scriptUnjudged, scriptSilent} {
		t.Run(answer, func(t *testing.T) {
			t.Parallel()
			f := newProcessCodexPeerFixture(t, nil)
			source := publicMessageRoute(scriptedClaudeSource(t, f, answer))
			source.ActivationGeneration = "generation-earlier"
			if got, writes, _ := pushPeerMessage(t, f, source); got.State != coremessage.StateStale || got.Reason != "stale-binding" || writes != 0 {
				t.Fatalf("%+v with %d writes", got, writes)
			}
		})
	}
}

// A host that could not read who brings a message has done nothing with it. The
// message is brought again, and held if that does not help either.
func TestCodexHostThatCannotReadItsPeerIsAskedAgain(t *testing.T) {
	for _, tc := range []struct {
		name   string
		unread int32
		state  coremessage.State
		writes int
	}{
		{"once", 1, coremessage.StateDelivered, 1},
		{"twice", 2, coremessage.StateHeld, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Replaced before any host starts and put back after they end.
			var unread atomic.Int32
			original := codexHostPeer
			t.Cleanup(func() { codexHostPeer = original })
			codexHostPeer = func(conn *net.UnixConn) (coremetadata.ProcessIdentity, int, error) {
				if unread.Add(-1) >= 0 {
					return coremetadata.ProcessIdentity{}, 0, errors.New("the peer could not be read")
				}
				return original(conn)
			}
			f := newProcessCodexPeerFixture(t, nil)
			source := publicMessageRoute(scriptedClaudeSource(t, f, scriptOK))
			unread.Store(tc.unread)
			if got, writes, _ := pushPeerMessage(t, f, source); got.State != tc.state || writes != tc.writes {
				t.Fatalf("%+v with %d writes", got, writes)
			}
		})
	}
}

// A Claude helper whose message comes from a silent Codex learns within the time
// of one check that nothing was judged. An earlier activation is a proof still.
func TestClaudeHelperJudgesASilentCodexSourceInTime(t *testing.T) {
	t.Parallel()
	f := newProcessCodexPeerFixture(t, nil)
	source, err := processCodexMessageRoute(t.Context(), f.endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.endpoint.listener.Close(); err != nil {
		t.Fatal(err)
	}
	silent, err := localipc.Listen(f.endpoint.listener.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	broker, err := newLiveClaudeDialogueBroker(f.path)
	if err != nil {
		t.Fatal(err)
	}
	broker.handoffRoute = func(diagnostics.ClaudeHandoffRouteRecord) {}
	broker.judgeRoute = func(reg coremetadata.Registry, uid string) (coremetadata.AgentRouteRef, string, error) {
		return judgeClaudePeerRoute(f.path, reg, uid)
	}
	envelope := *dialogueEnvelope("message-silent-codex", time.Now().Add(time.Minute)).BrokerEnvelope
	envelope.Source = source
	started := time.Now()
	if err := broker.CurrentJournaled(envelope); !errors.Is(err, errClaudeRouteUnjudged) || time.Since(started) >= localipc.Deadline/2 {
		t.Fatalf("%v after %s", err, time.Since(started))
	}
	envelope.Source.ActivationGeneration = "generation-earlier"
	if err := broker.CurrentJournaled(envelope); err == nil || errors.Is(err, errClaudeRouteUnjudged) {
		t.Fatalf("an earlier activation: %v", err)
	}
}

// A push comes again only when it was never sent or its host says that it did
// nothing. A push whose answer was lost does not.
func TestProcessPushIsUndecidedOnlyBeforeItIsSent(t *testing.T) {
	t.Parallel()
	root := shortTempDomain(t)
	listener, err := localipc.Listen(root + "/host.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	self, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	push := func(ctx context.Context, host coremetadata.ProcessIdentity) error {
		_, err := callProcessForeground(ctx, listener.Path, listener.Identity(), host, struct{}{})
		return err
	}
	ended, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	short, cancelShort := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancelShort()
	other := self
	other.Start += "-other"
	for _, tc := range []struct {
		name     string
		unjudged bool
		err      error
		want     bool
	}{
		{"answered unjudged", true, nil, true},
		{"answered", false, nil, false},
		{"never connected", false, push(ended, self), true},
		{"peer unread", false, localipc.ErrPeerUnread, true},
		{"peer unread at the caller", false, processhost.ErrNotJudged, true},
		{"another host", false, push(t.Context(), other), false},
		{"answer lost", false, push(short, self), false},
	} {
		if got := agentmessages.ProcessPushUndecided(tc.unjudged, tc.err); got != tc.want {
			t.Errorf("%s (%v): undecided %v", tc.name, tc.err, got)
		}
	}
}
