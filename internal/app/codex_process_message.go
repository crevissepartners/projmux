package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// The foreground owner supplies the exact endpoint set. There is no ambient
// daemon lookup or fallback to the shared broker. Delivered witnesses a typed
// turn/start acceptance while idle, or history acceptance into the exact
// active thread, separately from the provider's later turn result.
type codexProcessMessages struct {
	mu            sync.Mutex
	store         *messagestore.Store
	endpoints     map[string]*codexProcessEndpoint
	outcomes      map[string]coremessage.Event
	now           func() time.Time
	resolveSource func(context.Context, string) (coremessage.Route, error)
}
type codexProcessReceipt struct{ Delivery coremessage.Delivery }

func processCodexMessageRoute(ctx context.Context, e *codexProcessEndpoint) (coremessage.Route, error) {
	if e == nil {
		return coremessage.Route{}, processhost.ErrStale
	}
	route, err := e.route(ctx)
	if err != nil {
		return coremessage.Route{}, err
	}
	return coremessage.Route{AgentUID: route.AgentUID, PaneUID: route.PaneUID, ActivationGeneration: route.Generation, Provider: "codex", Incarnation: route.Incarnation()}, nil
}

// codexMessageRouteOf is processCodexMessageRoute for an end that a message names.
// An endpoint of another activation than that end's is stale without a check.
func codexMessageRouteOf(ctx context.Context, e *codexProcessEndpoint, end coremessage.Route) (coremessage.Route, error) {
	if e != nil && (e.binding.Pane != end.PaneUID || e.binding.Generation != end.ActivationGeneration) {
		return coremessage.Route{}, processhost.ErrStale
	}
	return processCodexMessageRoute(ctx, e)
}

// peerSourceRoute resolves the source of a message as it is now. An Agent that
// runs another activation is stale before anything is asked.
func (m *codexProcessMessages) peerSourceRoute(ctx context.Context, target *codexProcessEndpoint, source coremessage.Route) (coremessage.Route, error) {
	uid := source.AgentUID
	if local := m.endpoints[uid]; local != nil {
		return codexMessageRouteOf(ctx, local, source)
	}
	// Receiver-local override avoids changing the creation owner's closure.
	// Production endpoints always carry their exact Registry path.
	if target.registryPath != "" {
		reg, err := intmetadata.NewStore(target.registryPath).LoadDegradedReadOnly()
		if err != nil {
			return coremessage.Route{}, err
		}
		if messageRouteReplaced(reg, source) {
			return coremessage.Route{}, processhost.ErrStale
		}
		route, err := resolveCodexPeerSourceRoute(ctx, target.registryPath, reg, uid)
		if err != nil {
			return coremessage.Route{}, err
		}
		return publicMessageRoute(route), nil
	}
	return coremessage.Route{}, processhost.ErrStale
}

// codexPeerRouteRefusal judges both ends of a message as they were just
// resolved. A proof about either end decides over a check that could not be made.
func codexPeerRouteRefusal(envelope coremessage.Envelope, to coremessage.Route, targetErr error, from coremessage.Route, sourceErr error) error {
	unjudged := false
	for _, end := range []struct {
		route, want coremessage.Route
		err         error
	}{{to, envelope.Target, targetErr}, {from, envelope.Source, sourceErr}} {
		switch {
		case processhost.Unjudged(end.err):
			unjudged = true
		case end.err != nil || !end.route.Same(end.want):
			return processhost.ErrStale
		}
	}
	if unjudged {
		return processhost.ErrNotJudged
	}
	return nil
}

func (m *codexProcessMessages) send(ctx context.Context, source, target, messageRef, conversationRef, payload string, now, deadline time.Time) (codexProcessReceipt, error) {
	from, err := processCodexMessageRoute(ctx, m.endpoints[source])
	if err != nil {
		return codexProcessReceipt{}, err
	}
	to, err := processCodexMessageRoute(ctx, m.endpoints[target])
	if err != nil {
		return codexProcessReceipt{}, err
	}
	envelope := coremessage.Envelope{Version: coremessage.Version, MessageRef: messageRef, ConversationRef: conversationRef, Source: from, Target: to, Authority: coremessage.PeerAuthority(), Payload: payload, AcceptedAt: now, Deadline: deadline}
	record, _, err := m.store.PutAccepted(envelope, "codex-inbox")
	if err != nil {
		return codexProcessReceipt{}, err
	}
	return m.deliver(ctx, record)
}
func (m *codexProcessMessages) reply(ctx context.Context, source, target, originalRef, messageRef, payload string, now, deadline time.Time) (codexProcessReceipt, error) {
	from, err := processCodexMessageRoute(ctx, m.endpoints[source])
	if err != nil {
		return codexProcessReceipt{}, err
	}
	to, err := processCodexMessageRoute(ctx, m.endpoints[target])
	if err != nil {
		return codexProcessReceipt{}, err
	}
	record, _, err := m.store.PutReply(originalRef, messageRef, payload, from, to, now, deadline)
	if err != nil {
		return codexProcessReceipt{}, err
	}
	return m.deliver(ctx, record)
}
func (m *codexProcessMessages) deliver(ctx context.Context, record messagestore.Record) (codexProcessReceipt, error) {
	if record.Delivery.State.Terminal() {
		m.mu.Lock()
		delete(m.outcomes, record.Envelope.MessageRef)
		m.mu.Unlock()
		return codexProcessReceipt{Delivery: record.Delivery}, nil
	}
	e := m.endpoints[record.Envelope.Target.AgentUID]
	if e == nil {
		return codexProcessReceipt{}, processhost.ErrStale
	}
	result, err := e.call(ctx, record.Envelope.MessageRef)
	if err != nil {
		return codexProcessReceipt{}, err
	}
	if result.Receipt == nil {
		return codexProcessReceipt{}, processhost.ErrStale
	}
	return *result.Receipt, nil
}
func (m *codexProcessMessages) receive(ctx context.Context, target *codexProcessEndpoint, messageRef string) (codexProcessReceipt, error) {
	return m.receiveInto(ctx, processPeerInbox{adapter: "codex-inbox",
		target: func(ctx context.Context, end coremessage.Route) (coremessage.Route, error) {
			return codexMessageRouteOf(ctx, target, end)
		},
		source: func(ctx context.Context, end coremessage.Route) (coremessage.Route, error) {
			return m.peerSourceRoute(ctx, target, end)
		},
		deliver: func(ctx context.Context, operation, content string, validate func(context.Context) error) (string, error) {
			// Active peer input appends history without steering. Recheck both
			// routes inside serialized host admission, before consuming the claim.
			delivery, err := target.handle.DeliverPeerContext(ctx, target.authority(), operation, content, validate)
			if err == nil && delivery.Mode == processhost.PeerHistoryInject {
				return "host-history-injected", nil
			}
			return "host-turn-accepted", err
		}}, messageRef)
}

// processPeerInbox is one process host's end of a peer message: how it proves
// both routes and how its provider takes the content. deliver calls validate
// before it writes. A busy host keeps the message for later when holdsBusy.
type processPeerInbox struct {
	adapter        string
	target, source func(context.Context, coremessage.Route) (coremessage.Route, error)
	deliver        func(ctx context.Context, operation, content string, validate func(context.Context) error) (string, error)
	holdsBusy      bool
}

func (m *codexProcessMessages) receiveInto(ctx context.Context, inbox processPeerInbox, messageRef string) (codexProcessReceipt, error) {
	// One claim covers the read, host admission and terminal receipt. A failed
	// receipt commit cannot cause a replay: the host consumes the operation ID.
	m.mu.Lock()
	defer m.mu.Unlock()
	record, found, err := m.store.Get(messageRef)
	if err != nil {
		return codexProcessReceipt{}, err
	}
	if !found {
		return codexProcessReceipt{}, messagestore.ErrNotFound
	}
	if record.Delivery.State.Terminal() {
		delete(m.outcomes, messageRef)
		return codexProcessReceipt{Delivery: record.Delivery}, nil
	}
	envelope := record.Envelope
	now := time.Now
	if m.now != nil {
		now = m.now
	}
	observedAt := now().UTC()
	if envelope.AcceptedAt.After(observedAt) {
		return codexProcessReceipt{}, coremessage.EnvelopeRefusal(coremessage.ReasonQualificationInvalid, "message acceptance is in the future")
	}
	checks, done := processhost.CheckTime(ctx)
	defer done()
	to, err := inbox.target(checks, envelope.Target)
	kind, reason, unknown := coremessage.EventDeliver, "host-turn-accepted", false
	from, sourceErr := inbox.source(checks, envelope.Source)
	routeErr := codexPeerRouteRefusal(envelope, to, err, from, sourceErr)
	previous, known := m.outcomes[messageRef]
	switch {
	case !envelope.Deadline.After(observedAt):
		kind, reason = coremessage.EventExpire, "deadline-expired"
	case processhost.Unjudged(routeErr) && !known:
		// Nothing is proved and nothing was written: the message stays as it is
		// for its sender to bring again.
		return codexProcessReceipt{}, routeErr
	case routeErr != nil && !processhost.Unjudged(routeErr):
		kind, reason = coremessage.EventStale, "stale-binding"
	default:
		content, encodeErr := codexCoordinationContent(envelope)
		if encodeErr != nil {
			return codexProcessReceipt{}, encodeErr
		}
		if known {
			kind, reason, unknown = previous.Kind, previous.Reason, previous.OutcomeUnknown
			break
		}
		// The bounded inbox and host operation ledger forbid replay. Retain
		// the witnessed outcome if its disk receipt commit fails, so a later
		// query settles that receipt without another turn/start.
		if len(m.outcomes) >= 256 {
			kind, reason = coremessage.EventRefuse, "host-busy"
			break
		}
		operation := fmt.Sprintf("message-%x", sha256.Sum256([]byte(messageRef)))
		accepted, turnErr := inbox.deliver(ctx, operation, content, func(ctx context.Context) error {
			if envelope.Authority != coremessage.PeerAuthority() || envelope.Origin != (coremessage.Origin{}) || envelope.Validate() != nil || !envelope.Deadline.After(now().UTC()) {
				return processhost.ErrStale
			}
			freshTo, targetErr := inbox.target(ctx, envelope.Target)
			freshFrom, sourceErr := inbox.source(ctx, envelope.Source)
			return codexPeerRouteRefusal(envelope, freshTo, targetErr, freshFrom, sourceErr)
		})
		if errors.Is(turnErr, processhost.ErrNotJudged) || inbox.holdsBusy && errors.Is(turnErr, processhost.ErrBusy) {
			return codexProcessReceipt{}, turnErr
		}
		switch {
		case turnErr == nil:
			reason = accepted
		case errors.Is(turnErr, processhost.ErrBusy):
			kind, reason = coremessage.EventRefuse, "host-busy"
		case errors.Is(turnErr, processhost.ErrStale):
			kind, reason = coremessage.EventStale, "stale-binding"
		case errors.Is(turnErr, codexappserver.ErrUnsupported):
			kind, reason = coremessage.EventRefuse, "peer-injection-unsupported"
		case codexappserver.IsResponseError(turnErr):
			kind, reason = coremessage.EventRefuse, "provider-refused"
		default:
			kind, reason, unknown = coremessage.EventFail, "delivery-outcome-unknown", true
		}
		if m.outcomes == nil {
			m.outcomes = make(map[string]coremessage.Event)
		}
		m.outcomes[messageRef] = coremessage.Event{Kind: kind, Reason: reason, OutcomeUnknown: unknown}
	}
	record, _, err = m.store.ApplyMatching(envelope, inbox.adapter, coremessage.Event{Kind: kind, MessageRef: envelope.MessageRef, ConversationRef: envelope.ConversationRef, Target: envelope.Target, Reason: reason, ObservedAt: now().UTC(), OutcomeUnknown: unknown})
	if err == nil {
		delete(m.outcomes, messageRef)
	}
	return codexProcessReceipt{Delivery: record.Delivery}, err
}
