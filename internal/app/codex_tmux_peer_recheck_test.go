package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// A tmux Codex target proves both ends of a message before it takes it. A check
// that decided nothing is made once more, with every fence read again. A proof
// ends the message at once, and the provider is written to once at most.
func TestTmuxCodexMessageWhoseRouteWasNotJudged(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lease []string
		// The Registry or the binding cannot be read this many times.
		unread, unbound int
		// replace changes the activation of that end while the source is late.
		replace string
		reads   int
		refusal string
	}{
		{name: "in time", lease: []string{scriptOK}, reads: 1},
		{name: "late once", lease: []string{scriptSilent, scriptOK}, reads: 2},
		{name: "unjudged once", lease: []string{scriptUnjudged, scriptOK}, reads: 2},
		{name: "registry unread once", lease: []string{scriptOK}, unread: 1, reads: 2},
		{name: "binding unread once", lease: []string{scriptOK}, unbound: 1, reads: 1},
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
			unread, unbound := tc.unread, tc.unbound
			epoch.current = func(codexLifecycleIdentity) bool { unbound--; return unbound < 0 }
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
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	got := epoch.Handle(ctx, peerRequest(r.Envelope.MessageRef))
	if got.OK || got.Code != "peer-invalid" || ctx.Err() != nil || checks != 2 || wire.injected+wire.start != 0 {
		t.Fatalf("answer = %+v after %d checks (%v), wire = %+v", got, checks, ctx.Err(), wire)
	}
}
