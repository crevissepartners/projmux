package app

// A helper that is late or cannot judge its registration proves nothing about
// it. It is asked once more, and a message ends only on proof: until then the
// same message is brought again or held, and never written twice.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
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
	"github.com/crevissepartners/projmux/internal/diagnostics"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
)

const (
	scriptedLease = "lease"
	scriptSilent  = "silent"
	scriptClose   = "close"
	scriptOK      = "ok"
	// scriptUnjudged is a refusal that says it judged nothing.
	scriptUnjudged = "unjudged"
	scriptStale    = "stale"
)

// scriptedHelper takes the place of an ended helper. Each operation answers its
// script in order and repeats the last step; one without a script answers ok.
type scriptedHelper struct {
	registryPath string
	route        coremetadata.AgentRouteRef

	mu     sync.Mutex
	script map[string][]string
	asked  map[string]int
}

func (h *scriptedHelper) next(operation string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked[operation]++
	steps := h.script[operation]
	if len(steps) == 0 {
		return scriptOK
	}
	if len(steps) > 1 {
		h.script[operation] = steps[1:]
	}
	return steps[0]
}

func (h *scriptedHelper) count(operation string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.asked[operation]
}

func startScriptedHelper(t *testing.T, script map[string][]string) *scriptedHelper {
	t.Helper()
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
	h := &scriptedHelper{registryPath: f.bootstrap.RegistryPath, route: route, script: script, asked: map[string]int{}}
	release := make(chan struct{})
	serveClaudeHelperSocket(t, claudeadapter.LeaseSocket(h.registryPath, route.PaneUID, route.Generation, target.Authority.RegistrationGeneration), release,
		func(conn *net.UnixConn, release <-chan struct{}) {
			switch h.next(scriptedLease) {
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
	serveClaudeHelperSocket(t, claudeadapter.CoordinationSocket(h.registryPath, target), release, func(conn *net.UnixConn, release <-chan struct{}) {
		var request claudeCoordinationRequest
		if localipc.ReadJSON(conn, &request) != nil {
			return
		}
		ref := request.MessageRef
		if request.Envelope != nil {
			ref = request.Envelope.MessageRef
		}
		response := claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "ready"}
		failed := agentdelivery.Delivery{State: agentdelivery.StateFailed, MessageRef: ref, WaiterRef: "push-refused", Reason: "provider-prewrite-refused"}
		switch step := h.next(request.Operation); {
		case step == scriptSilent:
			<-release
			return
		case step == scriptClose:
			return
		case step == scriptStale:
			response.Kind = "stale"
		case step == scriptUnjudged && request.Operation == "submit":
			response.Kind, response.Delivery, response.Unjudged = "failed", failed, true
		case step == "denied":
			response.Kind = "refused"
		case step == scriptUnjudged:
			response.Kind, response.Unjudged = "stale", true
		case step == "refused":
			response.Kind, response.Delivery = "failed", failed
		case step == "unknown":
			response.Kind = "stale"
			response.Delivery = agentdelivery.Delivery{State: agentdelivery.StateStale, MessageRef: ref, Reason: "unknown-message"}
		case request.Operation == "submit" || request.Operation == "status":
			response.Kind = "delivered"
			response.Delivery = agentdelivery.Delivery{State: agentdelivery.StateDelivered, MessageRef: ref, WaiterRef: "push-done", Reason: "provider-pipe-full-frame"}
		}
		_ = localipc.WriteJSON(conn, response)
	})
	t.Cleanup(func() { close(release) })
	return h
}

// An older or a newer helper alike: late once, or unable to judge once, is
// asked again and then believed. A proof is final at the first answer.
func TestClaudeProbeThatDecidesNothingIsMadeOnceMore(t *testing.T) {
	for _, tc := range []struct {
		name, operation string
		steps           []string
		want            claudeProbeOutcome
		asked           int
	}{
		{"late readiness then ready", scriptedLease, []string{scriptSilent, scriptOK}, claudeProbeReady, 2},
		{"unjudged readiness then ready", scriptedLease, []string{scriptUnjudged, scriptOK}, claudeProbeReady, 2},
		{"unjudged twice", scriptedLease, []string{scriptUnjudged}, claudeProbeUnanswered, 2},
		{"unjudged then ended", scriptedLease, []string{scriptUnjudged, scriptClose}, claudeProbeStale, 2},
		{"proved ended", scriptedLease, []string{scriptClose, scriptOK}, claudeProbeStale, 1},
		{"late probe then ready", "probe", []string{scriptSilent, scriptOK}, claudeProbeReady, 2},
		{"unjudged probe then ready", "probe", []string{scriptUnjudged, scriptOK}, claudeProbeReady, 2},
		{"stale probe", "probe", []string{scriptStale, scriptOK}, claudeProbeStale, 1},
		// This stand-in answers no qualification, so asked again it is unqualified.
		{"late eligibility", "eligibility", []string{scriptSilent, scriptOK}, claudeProbeUnqualified, 2},
		{"unjudged eligibility", "eligibility", []string{scriptUnjudged, scriptOK}, claudeProbeUnqualified, 2},
		{"stale eligibility", "eligibility", []string{scriptStale, scriptOK}, claudeProbeStale, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := startScriptedHelper(t, map[string][]string{tc.operation: tc.steps})
			classify := classifyClaudeRegistrationLease
			if tc.operation == "eligibility" {
				classify = classifyClaudeCoordinationEligibility
			}
			if got := classify(h.registryPath, h.route); got != tc.want || h.count(tc.operation) != tc.asked {
				t.Fatalf("outcome = %d after %d asks, want %d after %d", got, h.count(tc.operation), tc.want, tc.asked)
			}
		})
	}
}

// The same message is brought again only when nothing of it was written. Past
// that the helper is asked how it ended, and it is not sent twice.
func TestClaudeSubmitToAHelperThatDecidesNothing(t *testing.T) {
	for _, tc := range []struct {
		name              string
		submit, status    []string
		state             agentdelivery.State
		reason            string
		ambiguous         bool
		submits, statuses int
	}{
		{"unjudged then delivered", []string{scriptUnjudged, scriptOK}, nil, agentdelivery.StateDelivered, "provider-pipe-full-frame", false, 2, 0},
		{"unjudged twice", []string{scriptUnjudged}, nil, agentdelivery.StateHeld, agentmessages.HoldReasonUnconfirmed, false, 2, 0},
		{"unjudged then changed", []string{scriptUnjudged, scriptStale}, nil, agentdelivery.StateStale, "target-activation-stale", false, 2, 0},
		{"denied", []string{"denied", scriptOK}, nil, agentdelivery.StateRefused, "provider-refused", false, 1, 0},
		{"changed", []string{scriptStale, scriptOK}, nil, agentdelivery.StateStale, "target-activation-stale", false, 1, 0},
		{"refused", []string{"refused", scriptOK}, nil, agentdelivery.StateFailed, "provider-prewrite-refused", false, 1, 0},
		{"late answer, delivered", []string{scriptSilent}, nil, agentdelivery.StateDelivered, "provider-pipe-full-frame", false, 1, 1},
		{"late answer, unknown", []string{scriptSilent}, []string{"unknown"}, agentdelivery.StateFailed, "provider-handoff-outcome-unknown", true, 1, 1},
		{"lost answer, status denied", []string{scriptClose}, []string{"denied"}, agentdelivery.StateFailed, "provider-handoff-outcome-unknown", true, 1, 1},
		{"lost answer, unjudged", []string{scriptClose}, []string{scriptUnjudged}, agentdelivery.StateFailed, "provider-handoff-outcome-unknown", true, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := startScriptedHelper(t, map[string][]string{"submit": tc.submit, "status": tc.status})
			public := publicMessageRoute(h.route)
			now := time.Now().UTC()
			// The short deadline is what bounds a silent submit.
			envelope := coremessage.Envelope{Version: coremessage.Version, MessageRef: "message-recheck", ConversationRef: "conversation-recheck",
				Source: public, Target: public, Authority: coremessage.PeerAuthority(), Payload: "text", AcceptedAt: now, Deadline: now.Add(2 * time.Second)}
			got, err := agentmessages.ClaudeAdapter{}.Submit(context.Background(), h.registryPath, h.route, envelope)
			if err != nil || got.State != tc.state || got.Reason != tc.reason || got.Ambiguous != tc.ambiguous {
				t.Fatalf("delivery = %+v err=%v", got, err)
			}
			if h.count("submit") != tc.submits || h.count("status") != tc.statuses {
				t.Fatalf("submits=%d statuses=%d, want %d and %d", h.count("submit"), h.count("status"), tc.submits, tc.statuses)
			}
		})
	}
}

// A status that learned nothing is not an answer about the message.
func TestClaudeStatusOfAHelperThatDecidesNothing(t *testing.T) {
	h := startScriptedHelper(t, map[string][]string{"status": {scriptUnjudged}})
	_, err := agentmessages.ClaudeAdapter{}.Status(context.Background(), h.registryPath, h.route, "message-recheck")
	if unanswered := (claudeProbeUnansweredError{}); !errors.As(err, &unanswered) {
		t.Fatalf("err = %v, want an unanswered probe", err)
	}
}

func TestClaudeDeliveryStateIsCheckedOnceMore(t *testing.T) {
	t.Parallel()
	unjudged := errors.New("the check could not be made")
	gone := claudeRegistrationGone(diagnostics.ClaudeRegistrationEvidenceProviderProcess)
	for _, tc := range []struct {
		name    string
		answers []error
		want    error
		checks  int
	}{
		{"current", []error{nil}, nil, 1},
		{"unjudged once", []error{unjudged, nil}, nil, 2},
		{"unjudged twice", []error{unjudged, unjudged}, unjudged, 2},
		{"unjudged then gone", []error{unjudged, gone}, gone, 2},
		{"gone", []error{gone, nil}, gone, 1},
	} {
		checks := 0
		got := settleClaudeCheck(func() error { checks++; return tc.answers[checks-1] }, claudeUnjudged)
		if !errors.Is(got, tc.want) || checks != tc.checks {
			t.Errorf("%s: %v after %d checks", tc.name, got, checks)
		}
	}
}

// oneBusyBroker fails its first handoff or first delivery record.
type oneBusyBroker struct {
	failingClaudeDialogueBroker
	handoff, delivered error
}

func (b *oneBusyBroker) MarkHandoff(e coremessage.Envelope) error {
	_ = b.failingClaudeDialogueBroker.MarkHandoff(e)
	err := b.handoff
	b.handoff = nil
	return err
}

func (b *oneBusyBroker) MarkDelivered(e coremessage.Envelope, at time.Time, reasons ...string) error {
	_ = b.failingClaudeDialogueBroker.MarkDelivered(e, at, reasons...)
	err := b.delivered
	b.delivered = nil
	return err
}

// requireSenderReads fails when a sender would take the helper's answer for a
// broken one, and so its message's end for unknown.
func requireSenderReads(t *testing.T, name string, delivery agentdelivery.Delivery) {
	t.Helper()
	frame, err := json.Marshal(claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: string(delivery.State),
		Delivery: delivery, Unjudged: delivery.Unjudged})
	if err != nil {
		t.Fatal(err)
	}
	var response agentmessages.ClaudeResponse
	if err := json.Unmarshal(frame, &response); err != nil {
		t.Fatal(err)
	}
	read, valid := agentmessages.ClaudeResponseDelivery(delivery.MessageRef, response)
	if !valid || read.State != delivery.State || read.Reason != delivery.Reason {
		t.Errorf("%s: the sender reads %+v as %+v, valid=%v", name, delivery, read, valid)
	}
}

// A refusal that judged nothing leaves the helper ready to take the same
// message; any other end of a message is its last.
func TestClaudePushTakesAMessageAgainOnlyWhenNothingWasJudged(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	written := claudeProviderPostOutcome{FullFrameWritten: true, WroteAny: true}
	for _, tc := range []struct {
		name          string
		broker        *oneBusyBroker
		unjudged      bool
		first, second agentdelivery.State
		writes        int
	}{
		{"handoff route unjudged", &oneBusyBroker{handoff: errClaudeRouteUnjudged}, true, agentdelivery.StateFailed, agentdelivery.StateDelivered, 1},
		{"handoff refused", &oneBusyBroker{handoff: errors.New("refused")}, false, agentdelivery.StateFailed, agentdelivery.StateFailed, 0},
		{"delivery record busy", &oneBusyBroker{delivered: messagestore.ErrBusy}, false, agentdelivery.StateDelivered, agentdelivery.StateDelivered, 1},
		{"delivery record failed", &oneBusyBroker{delivered: errors.New("disk")}, false, agentdelivery.StateFailed, agentdelivery.StateFailed, 1},
	} {
		hub := clockedPushHub(now)
		poster := &providerPosterRecorder{outcome: written}
		envelope := dialogueEnvelope("message-again", now.Add(time.Minute))
		first := hub.submitPush(envelope, tc.broker, poster)
		if first.State != tc.first || first.Unjudged != tc.unjudged {
			t.Errorf("%s: first = %+v", tc.name, first)
		}
		requireSenderReads(t, tc.name, first)
		if second := hub.submitPush(envelope, tc.broker, poster); second.State != tc.second || poster.calls != tc.writes {
			t.Errorf("%s: second = %+v after %d writes, want %s after %d", tc.name, second, poster.calls, tc.second, tc.writes)
		}
	}
}

// The process helper's own check before its reservation asks the host nothing
// and says whether it judged.
func TestClaudeProcessReservationSaysWhatItJudged(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	for _, tc := range []struct {
		name     string
		state    error
		unjudged bool
	}{
		{"unjudged", errors.New("the check could not be made"), true},
		{"gone", claudeRegistrationGone(diagnostics.ClaudeRegistrationEvidenceProviderProcess), false},
	} {
		hub := clockedPushHub(now)
		native := &providerPosterRecorder{}
		poster := &processClaudeProviderPoster{native: native, state: func() error { return tc.state },
			ask: func(claudeProcessProof, claudeProcessCheck) (claudeProcessCheckResult, error) {
				t.Errorf("%s: the host was asked", tc.name)
				return claudeProcessCheckResult{}, errors.New("unexpected")
			}}
		broker := &journalingClaudeDialogueBroker{}
		got := hub.submitPush(dialogueEnvelope("message-reservation", now.Add(time.Minute)), broker, poster)
		if got.State != agentdelivery.StateFailed || got.Reason != "provider-prewrite-refused" || got.Unjudged != tc.unjudged || native.calls != 0 || broker.handoffs != 0 {
			t.Errorf("%s: %+v writes=%d handoffs=%d", tc.name, got, native.calls, broker.handoffs)
		}
		requireSenderReads(t, tc.name, got)
		if known := hub.messages["message-reservation"] != nil; known == tc.unjudged {
			t.Errorf("%s: the helper remembers the message = %v", tc.name, known)
		}
	}
}

// A Registry that cannot be read judges no route.
func TestClaudeHandoffRouteWithoutARegistryIsUnjudged(t *testing.T) {
	t.Parallel()
	registryPath := filepath.Join(t.TempDir(), "metadata", "registry.json")
	if err := os.MkdirAll(registryPath, 0o700); err != nil {
		t.Fatal(err)
	}
	broker, err := newLiveClaudeDialogueBroker(registryPath)
	if err != nil {
		t.Fatal(err)
	}
	broker.handoffRoute = func(diagnostics.ClaudeHandoffRouteRecord) {}
	envelope := *dialogueEnvelope("message-no-registry", time.Now().Add(time.Minute)).BrokerEnvelope
	if err := broker.CurrentJournaled(envelope); !errors.Is(err, errClaudeRouteUnjudged) {
		t.Errorf("fence err = %v", err)
	}
	if err := broker.MarkHandoff(envelope); !errors.Is(err, errClaudeRouteUnjudged) {
		t.Errorf("handoff err = %v", err)
	}
}

// Only a proof ends a message that already has a receipt.
func TestClaudeRouteUndecidedNeedsNoProof(t *testing.T) {
	t.Parallel()
	unjudged := func(claudeProcessCheckResult) (claudeProcessCheckResult, bool) {
		return claudeProcessCheckResult{Unjudged: true}, true
	}
	stale := agentmessages.StaleClaudeRoute(errClaudeLeaseStale)
	late := claudeProbeUnansweredError{Probe: "registration lease probe"}
	for _, tc := range []struct {
		name    string
		refusal error
		arrange func(o *recoveryOwner, target *coremessage.Route)
		want    bool
	}{
		{"late probe", late, func(*recoveryOwner, *coremessage.Route) {}, true},
		{"nothing proved", stale, func(*recoveryOwner, *coremessage.Route) {}, true},
		{"unmarked refusal", errClaudeLeaseStale, func(*recoveryOwner, *coremessage.Route) {}, false},
		{"registration cleared", stale, func(o *recoveryOwner, _ *coremessage.Route) { o.answers(clearedRegistration) }, false},
		{"provider gone", stale, func(o *recoveryOwner, _ *coremessage.Route) {
			agent, _ := o.reg.Agent(o.uid)
			pane, _ := o.reg.Pane(agent.Status.PaneRef)
			pane.Status.Activation.Process.Child.Start = "another-birth"
		}, false},
		{"late probe of another activation", late, func(_ *recoveryOwner, target *coremessage.Route) { target.ActivationGeneration = "earlier" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			o := startRecoveryOwner(t)
			o.answers(unjudged)
			agent, _ := o.reg.Agent(o.uid)
			pane, _ := o.reg.Pane(agent.Status.PaneRef)
			target := coremessage.Route{AgentUID: o.uid, PaneUID: pane.Metadata.UID, ActivationGeneration: pane.Status.Activation.Generation}
			tc.arrange(o, &target)
			if got := agentmessages.RouteUndecided(context.Background(), o.registryPath, o.reg, *agent, target, tc.refusal); got != tc.want {
				t.Fatalf("undecided = %v, want %v", got, tc.want)
			}
		})
	}
}

// A status read of a message whose target is late leaves it for a later read.
// The same read of a target that another activation replaced ends it.
func TestAgentMessageStatusEndsNothingWithoutProof(t *testing.T) {
	const ref = "message-status-undecided"
	late := claudeProbeUnansweredError{Probe: "registration lease probe"}
	accept := func(t *testing.T, f *holdFixture, generation string) {
		t.Helper()
		target := publicMessageRoute(f.route)
		if generation != "" {
			target.ActivationGeneration = generation
		} else {
			agent, _ := f.registry.Agent(f.claudeUID)
			pane, _ := f.registry.Pane(agent.Status.PaneRef)
			target.PaneUID, target.ActivationGeneration = pane.Metadata.UID, pane.Status.Activation.Generation
		}
		envelope := coremessage.Envelope{Version: coremessage.Version, MessageRef: ref, ConversationRef: conversationRefFor(ref),
			Source: publicMessageRoute(f.route), Target: target, Authority: coremessage.PeerAuthority(), Payload: "text",
			AcceptedAt: f.now, Deadline: f.now.Add(time.Minute)}
		if _, _, err := f.store.PutAccepted(envelope, "claude-coordination"); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, generation string
		want             coremessage.State
	}{
		{"late target", "", coremessage.StateAccepted},
		{"replaced target", "earlier-activation", coremessage.StateStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHoldFixture(t)
			accept(t, f, tc.generation)
			f.routeErr = late
			if _, _, err := runRoute(t, f.cmd, "message", "status", ref); err != nil {
				t.Fatal(err)
			}
			if got := f.delivery(t, ref); got.State != tc.want {
				t.Fatalf("record = %+v, want %s", got, tc.want)
			}
		})
	}
}

// A host that answers an input without judging it reserved nothing; one that did
// not answer says neither.
func TestClaudeReservationTheHostDidNotJudge(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	for _, tc := range []struct {
		name     string
		answer   claudeProcessCheckResult
		err      error
		unjudged bool
	}{
		{"not judged before the input", claudeProcessCheckResult{Unjudged: true}, nil, true},
		{"input not judged", claudeProcessCheckResult{Valid: true, Unjudged: true}, nil, true},
		{"not admitted", claudeProcessCheckResult{Valid: true}, nil, false},
		{"no answer", claudeProcessCheckResult{}, localipc.ErrFrameReadDeadline, false},
		{"never asked", claudeProcessCheckResult{}, claudeHostNotAskedError{os.ErrDeadlineExceeded}, true},
		{"host gone", claudeProcessCheckResult{}, claudeHostNotAskedError{claudeRegistrationGone(diagnostics.ClaudeRegistrationEvidenceHostSocket)}, false},
	} {
		hub := clockedPushHub(now)
		native, broker := &providerPosterRecorder{}, &journalingClaudeDialogueBroker{}
		poster := &processClaudeProviderPoster{native: native, state: func() error { return nil },
			ask: func(claudeProcessProof, claudeProcessCheck) (claudeProcessCheckResult, error) {
				return tc.answer, tc.err
			}}
		got := hub.submitPush(dialogueEnvelope("message-host", now.Add(time.Minute)), broker, poster)
		if got.State != agentdelivery.StateFailed || got.Unjudged != tc.unjudged || native.calls != 0 || broker.handoffs != 0 {
			t.Errorf("%s: %+v writes=%d handoffs=%d", tc.name, got, native.calls, broker.handoffs)
		}
	}
}

// unjudgedFenceBroker cannot judge the route the first unjudged times.
type unjudgedFenceBroker struct {
	journalingClaudeDialogueBroker
	unjudged int
}

func (b *unjudgedFenceBroker) CurrentJournaled(coremessage.Envelope) error {
	b.journaled++
	if b.journaled <= b.unjudged {
		return errClaudeRouteUnjudged
	}
	return nil
}

// Past the durable handoff the sender cannot bring the message again, so the
// fence itself asks once more.
func TestClaudeFenceAfterTheHandoffIsAskedOnceMore(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	for _, tc := range []struct{ unjudged, writes int }{{1, 1}, {2, 0}} {
		hub := clockedPushHub(now)
		poster := &providerPosterRecorder{outcome: claudeProviderPostOutcome{FullFrameWritten: true, WroteAny: true}}
		broker := &unjudgedFenceBroker{unjudged: tc.unjudged}
		got := hub.submitPush(dialogueEnvelope("message-fence", now.Add(time.Minute)), broker, poster)
		if delivered := got.State == agentdelivery.StateDelivered; delivered != (tc.writes == 1) || poster.calls != tc.writes || broker.handoffs != 1 || broker.journaled != 2 || got.Ambiguous {
			t.Errorf("unjudged %d times: %+v writes=%d fences=%d", tc.unjudged, got, poster.calls, broker.journaled)
		}
	}
}

// The one more route check may outlast the message. It is not written then.
func TestClaudeFenceJudgesTheDeadlineAfterItsProof(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	clock := now
	hub := clockedPushHub(now)
	hub.now = func() time.Time { return clock }
	poster := &providerPosterRecorder{outcome: claudeProviderPostOutcome{FullFrameWritten: true, WroteAny: true}}
	broker := &expiringFenceBroker{expire: func() { clock = now.Add(time.Minute) }}
	got := hub.submitPush(dialogueEnvelope("message-late-proof", now.Add(time.Minute)), broker, poster)
	if got.State != agentdelivery.StateFailed || got.Ambiguous || poster.calls != 0 || broker.handoffs != 1 {
		t.Fatalf("%+v writes=%d", got, poster.calls)
	}
}

type expiringFenceBroker struct {
	journalingClaudeDialogueBroker
	expire func()
}

func (b *expiringFenceBroker) CurrentJournaled(coremessage.Envelope) error {
	b.expire()
	return nil
}

// A host that could not judge the end of a reservation still holds it, so it is
// told once more. One that did not answer may have ended it, and is not.
func TestClaudeReservationEndIsToldOnceMore(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		first claudeProcessCheckResult
		err   error
		told  int
	}{
		{"judged", claudeProcessCheckResult{Valid: true, Admitted: true}, nil, 1},
		{"not judged", claudeProcessCheckResult{Unjudged: true}, nil, 2},
		{"input not judged", claudeProcessCheckResult{Valid: true, Unjudged: true}, nil, 2},
		{"no answer", claudeProcessCheckResult{}, localipc.ErrFrameReadDeadline, 1},
	} {
		told := 0
		poster := &processClaudeProviderPoster{ask: func(claudeProcessProof, claudeProcessCheck) (claudeProcessCheckResult, error) {
			if told++; told == 1 {
				return tc.first, tc.err
			}
			return claudeProcessCheckResult{Valid: true, Admitted: true}, nil
		}}
		if err := poster.finish("content", claudeProviderPostOutcome{}); !errors.Is(err, tc.err) || told != tc.told {
			t.Errorf("%s: %v after %d", tc.name, err, told)
		}
	}
}

// The owner ends a reservation of its registered helper while the Registry that
// it and its host share cannot be read, and admits none then.
func TestClaudeOwnerWithoutItsRegistry(t *testing.T) {
	f := newProcessClaudeFixture(t, processClaudeLeaseReadyProvider)
	proof := f.proof(t, func() bool { return processClaudeLeaseHookWaitComplete(f.root) })
	registration, err := lookupClaudeProcessRegistration(proof)
	if err != nil {
		t.Fatal(err)
	}
	service := &claudeProcessService{registryPath: f.path, handle: f.handle, binding: f.binding,
		ownedProcess: proof.Process, ownedHostProcess: proof.HostProcess, registration: registration}
	snap := f.wait(t, func(s processhost.Snapshot) bool { return s.Turn == "" })
	content := `{"kind":"projmux-coordination","messageRef":"message-owner"}`
	turn := fmt.Sprintf("endpoint-%x", sha256.Sum256([]byte("message-owner")))
	authority := processhost.Authority{Binding: f.binding, Connection: snap.Connection, Session: snap.Session}
	if _, err := f.handle.ReserveClaudePeerMessage(context.Background(), authority, turn, len(content)); err != nil {
		t.Fatal(err)
	}
	registry, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.WriteFile(f.path, registry, 0o600) }()
	ask := func(phase string, peer coremetadata.ProcessIdentity) claudeProcessCheckResult {
		return service.check(context.Background(), claudeProcessCheck{Binding: f.binding, Session: registration.Authority.SessionID,
			Input: &claudeProcessInput{Connection: snap.Connection, RegistrationGeneration: registration.Authority.RegistrationGeneration, Content: content, Phase: phase}}, peer, 0)
	}
	helper := registration.Authority.LeaseProcess
	if got := ask("reserve-before-handoff", helper); got.Admitted || !got.Unjudged {
		t.Fatalf("reserve = %+v", got)
	}
	if got := ask("finish", proof.Process); got.Admitted {
		t.Fatalf("another process ended the reservation: %+v", got)
	}
	if got := ask("finish", helper); !got.Admitted || got.Unjudged {
		t.Fatalf("finish = %+v", got)
	}
	if after, _ := f.handle.Observe(f.binding); after.MessageReservation != "" || after.Turn != "" {
		t.Fatalf("the reservation stayed: %+v", after)
	}
}

type ownerCheckFaultKey struct{}

// The host checks its ownership once more as it reserves. That check failing
// alone is no refusal of the message.
func TestClaudeReservationWhoseLastCheckFailed(t *testing.T) {
	f := newProcessClaudeFixtureWithOwnerCheck(t, processClaudeLeaseReadyProvider, "", shortTempDomain(t), func(string) func(context.Context, processhost.Binding) error {
		return func(ctx context.Context, _ processhost.Binding) error {
			if checks, ok := ctx.Value(ownerCheckFaultKey{}).(*int); ok {
				if *checks++; *checks == 2 {
					return errors.New("the Registry could not be read")
				}
			}
			return ctx.Err()
		}
	})
	proof := f.proof(t, func() bool { return processClaudeLeaseHookWaitComplete(f.root) })
	registration, err := lookupClaudeProcessRegistration(proof)
	if err != nil {
		t.Fatal(err)
	}
	service := &claudeProcessService{registryPath: f.path, handle: f.handle, binding: f.binding,
		ownedProcess: proof.Process, ownedHostProcess: proof.HostProcess, registration: registration}
	snap := f.wait(t, func(s processhost.Snapshot) bool { return s.Turn == "" })
	route, reason := processClaudeRouteResolver(f.path, proof)(mustLoadClaudeIdleOwn(t, f.path), f.binding.Agent)
	if reason != "" {
		t.Fatal(reason)
	}
	envelope := *dialogueForRoute("message-owner", route, time.Now().UTC()).BrokerEnvelope
	envelope.Source = envelope.Target
	if _, _, err := messagestore.NewStore(filepath.Dir(filepath.Dir(f.path))).PutAccepted(envelope, "claude-coordination"); err != nil {
		t.Fatal(err)
	}
	request := claudeProcessCheck{Binding: f.binding, Session: registration.Authority.SessionID, Input: &claudeProcessInput{Connection: snap.Connection,
		RegistrationGeneration: registration.Authority.RegistrationGeneration, Content: `{"kind":"projmux-coordination","messageRef":"message-owner"}`, Phase: "reserve-before-handoff"}}
	checks := 0
	if got := service.check(context.WithValue(context.Background(), ownerCheckFaultKey{}, &checks), request, registration.Authority.LeaseProcess, 0); checks != 2 || got.Admitted || !got.Unjudged {
		t.Fatalf("after %d checks: %+v", checks, got)
	}
	if got := service.check(context.Background(), request, registration.Authority.LeaseProcess, 0); !got.Admitted || got.Unjudged {
		t.Fatalf("again: %+v", got)
	}
}
