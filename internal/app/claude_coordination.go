package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexbroker"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/claudesettings"
)

const (
	claudeCoordinationVersion            = claudeadapter.CoordinationVersion
	claudeProviderFrameMaxBytes          = 8 << 10
	claudeCoordinationHookTimeout        = claudesettings.CoordinationHookTimeout
	priorClaudeCoordinationManagedMarker = claudesettings.PriorCoordinationManagedMarker
	priorClaudeCoordinationV2Marker      = claudesettings.PriorCoordinationV2Marker
	claudeCoordinationManagedMarker      = claudesettings.CoordinationManagedMarker
	claudeCoordinationHookCommand        = claudesettings.CoordinationHookCommand
	claudeCoordinationBoundaryCommand    = claudesettings.CoordinationBoundaryCommand
)

type claudeCoordinationSource struct {
	Kind      string `json:"kind"`
	Trust     string `json:"trust"`
	Authority string `json:"authority"`
}

type claudeCoordinationEnvelope struct {
	Version        int                      `json:"version"`
	MessageRef     string                   `json:"messageRef"`
	Target         claudeCoordinationTarget `json:"target"`
	Source         claudeCoordinationSource `json:"source"`
	Payload        string                   `json:"payload,omitempty"`
	Deadline       time.Time                `json:"deadline"`
	BrokerEnvelope *coremessage.Envelope    `json:"brokerEnvelope,omitempty"`
}

// claudeCoordinationSourceOf is the private envelope's source for a durable
// authority. The private source restates the durable authority so the helper
// can refuse a pair that disagrees; a peer message's is unchanged.
func claudeCoordinationSourceOf(authority coremessage.Authority) claudeCoordinationSource {
	return claudeCoordinationSource{Kind: authority.Kind, Trust: authority.Trust, Authority: authority.Permission}
}

func (e claudeCoordinationEnvelope) valid(now time.Time, route coremetadata.AgentRouteRef) bool {
	authority := coremessage.PeerAuthority()
	if e.BrokerEnvelope != nil && e.BrokerEnvelope.Operator() {
		authority = coremessage.OperatorAuthority()
	}
	if e.Version != claudeCoordinationVersion || !validCoordinationRef(e.MessageRef) || !e.Target.Matches(route) ||
		e.Source != claudeCoordinationSourceOf(authority) || e.Deadline.IsZero() {
		return false
	}
	if e.BrokerEnvelope != nil {
		broker := *e.BrokerEnvelope
		if broker.Validate() != nil || e.Payload != "" || broker.MessageRef != e.MessageRef ||
			!broker.Deadline.Equal(e.Deadline) || broker.Target.AgentUID != e.Target.AgentUID ||
			broker.Target.PaneUID != e.Target.PaneUID || broker.Target.ActivationGeneration != e.Target.Generation ||
			broker.Target.Provider != e.Target.Provider || !route.AcceptsIncarnation(broker.Target.Incarnation) ||
			broker.Authority != authority {
			return false
		}
	} else if e.Payload == "" {
		return false
	}
	payload, err := json.Marshal(e)
	return err == nil && len(payload)+1 <= claudeProviderFrameMaxBytes && e.Deadline.After(now) &&
		!e.Deadline.After(now.Add(coremessage.MaxTTL))
}

// claudeReplyReservation is this helper's in-memory hold on one original's
// explicit reply: reserved while a durable commit is in flight or its outcome
// is unknown, and the reply ref it last committed or attempted. The hub keeps
// it on a message it pushed, and in storeReplies for an original it read from
// the durable store instead, such as one its predecessor delivered before
// compact replaced it. storeReplies stays apart from messages, which holds
// only what this helper pushed.
type claudeReplyReservation struct {
	replyReserved bool
	replyRef      string
	deadline      time.Time // of a storeReplies original
}

type claudeCoordinationMessage struct {
	// carried says an earlier worker pushed this message, so envelope holds only
	// its ref and deadline; a reply reads the original from the durable store.
	carried  bool
	envelope claudeCoordinationEnvelope
	delivery agentdelivery.Delivery
	claudeReplyReservation
}

type claudeCoordinationHub struct {
	replyExecutable       string
	mu                    sync.Mutex
	now                   func() time.Time
	messages              map[string]*claudeCoordinationMessage
	storeReplies          map[string]*claudeReplyReservation
	boundary              uint64
	closed                bool
	qualification         *claudeQualificationState
	qualifiedVersion      string
	boundaryAnnouncements atomic.Uint64
	replyBoundaryLost     atomic.Bool
}

func newClaudeCoordinationHub() *claudeCoordinationHub {
	return &claudeCoordinationHub{now: time.Now, messages: make(map[string]*claudeCoordinationMessage)}
}

// UserPromptSubmit remains a bounded compatibility observation. It neither
// selects a reply nor revokes a valid explicit reply to a broker request.
func (h *claudeCoordinationHub) userPromptAt(announced uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.boundary = max(h.boundary, announced)
}

func (h *claudeCoordinationHub) status(messageRef string) agentdelivery.Delivery {
	h.mu.Lock()
	defer h.mu.Unlock()
	if message := h.messages[messageRef]; message != nil {
		return message.delivery
	}
	return agentdelivery.Delivery{MessageRef: messageRef, State: agentdelivery.StateStale, Reason: "unknown-message"}
}

func (h *claudeCoordinationHub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	h.closeQualificationLocked()
	for _, message := range h.messages {
		message.delivery, _ = agentdelivery.Reduce(message.delivery, agentdelivery.Event{Kind: agentdelivery.EventStale,
			MessageRef: message.envelope.MessageRef, Reason: "helper-restart"})
	}
}

func newCoordinationRef(prefix string) string {
	data := make([]byte, 18)
	if _, err := rand.Read(data); err != nil {
		sum := sha256.Sum256([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
		copy(data, sum[:])
	}
	return prefix + "-" + hex.EncodeToString(data)
}

func validCoordinationRef(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= 160 && !strings.ContainsAny(value, "\r\n\x00")
}

// claudeCoordinationHandler answers coordination requests for one registration.
// It is given each request and its peer, and owns no socket.
type claudeCoordinationHandler struct {
	profile *claudeDialogueObservedState
	tool    *claudeReplyToolGate
	// Serialize reply commits without making official hooks wait for each other.
	// A concurrent boundary announces invalidation before trying this mutex.
	hookMu sync.Mutex
	hub    *claudeCoordinationHub
	route  coremetadata.AgentRouteRef
	// state is nil while the registration is current. A failure without
	// evidence judged nothing.
	state  func() error
	broker claudeDialogueBroker
	poster claudeProviderPoster
}

// claudeCoordinationServer serves a handler on its socket.
type claudeCoordinationServer struct {
	*claudeCoordinationHandler
	listener *localipc.Listener
	done     chan struct{}
}

func claudeCoordinationCallPossiblyDispatched(err error) bool {
	var callErr claudeCoordinationCallError
	return errors.As(err, &callErr) && callErr.PossiblyDispatched
}

type claudeDialogueBroker interface {
	Current(coremessage.Envelope) bool
	MarkHandoff(coremessage.Envelope) error
	MarkDelivered(coremessage.Envelope, time.Time, ...string) error
	CommitReply(coremessage.Envelope, coremessage.Envelope) (bool, error)
}

// liveClaudeDialogueBroker holds two views of the same inbox. A reply commit
// refuses contention at once: that refusal precedes any durable write, so it
// is true and safe to retry, and waiting could land the commit after the
// caller gave up. The push records wait briefly instead: MarkDelivered runs
// after the provider write, so losing it would report a delivered message as
// failed.
type liveClaudeDialogueBroker struct {
	registryPath string
	store        *messagestore.Store
	pushStore    *messagestore.Store
	resolveRoute func(coremetadata.Registry, string) (coremetadata.AgentRouteRef, string)
	// judgeRoute, when set, resolves in resolveRoute's place for a push, and
	// tells a refusal that judged the route from one that could not.
	judgeRoute claudeRouteJudge
	// handoffRoute, when set, journals which envelope end MarkHandoff, or a
	// process target's proof before its reservation, could not prove. The
	// receipt reason stays the known zero-write reason of that step.
	handoffRoute func(diagnostics.ClaudeHandoffRouteRecord)
}

func newLiveClaudeDialogueBroker(registryPath string) (*liveClaudeDialogueBroker, error) {
	clean := filepath.Clean(registryPath)
	stateDir := filepath.Dir(filepath.Dir(clean))
	if registryPath == "" || intmetadata.PathFor(stateDir) != clean {
		return nil, errors.New("agent message registry path is not canonical")
	}
	return &liveClaudeDialogueBroker{registryPath: clean, store: messagestore.NewNonblockingStore(stateDir),
		pushStore: messagestore.NewBoundedWaitStore(stateDir)}, nil
}

// Current proves both ends again at the helper boundary. Target socket and
// process incarnation are additionally checked by the provider poster. Claude
// sources must still own their live registration lease; Codex consumes its
// existing composite Registry authority without an app-server write. Operator
// input has no source route, so only its target is proved.
func (b *liveClaudeDialogueBroker) Current(envelope coremessage.Envelope) bool {
	_, _, ok := b.current(envelope)
	return ok
}

// claudeUnprovenRoute is the envelope end Current could not prove and the
// proof step that refused it.
type claudeUnprovenRoute struct {
	agentUID string
	side     diagnostics.ClaudeHandoffRouteSide
	stage    diagnostics.ClaudeHandoffRouteStage
	// unjudged: the step could not judge that end now. Anything else is a proof
	// or a refusal that asking again would not change.
	unjudged bool
}

// errClaudeRouteUnjudged is a refusal by a check that could not judge now, with
// nothing written. The same message may be tried again.
var errClaudeRouteUnjudged = errors.New("the envelope route could not be judged now")

// refusal is what an unproved route is refused with.
func (u *claudeUnprovenRoute) refusal() error {
	if u != nil && u.unjudged {
		return errClaudeRouteUnjudged
	}
	return coremessage.EnvelopeRefusal(coremessage.ReasonRouteInvalid, "the envelope route is no longer current")
}

// current is Current that also names the envelope end which failed to prove,
// with the Registry it read and the refusing step. Before the Registry is read
// none is set. Naming the step reuses each check's own result; it adds no
// read, probe, or wait.
func (b *liveClaudeDialogueBroker) current(envelope coremessage.Envelope) (coremetadata.Registry, *claudeUnprovenRoute, bool) {
	if b == nil || envelope.Validate() != nil {
		return coremetadata.Registry{}, nil, false
	}
	registry, err := intmetadata.NewStore(b.registryPath).LoadDegradedReadOnlyReused()
	if err != nil {
		return coremetadata.Registry{}, &claudeUnprovenRoute{agentUID: envelope.Target.AgentUID,
			side: diagnostics.ClaudeHandoffTargetUnproven, stage: diagnostics.ClaudeHandoffStageRegistryUnreadable, unjudged: true}, false
	}
	routes := []coremessage.Route{envelope.Source, envelope.Target}
	if envelope.Operator() {
		routes = routes[1:]
	}
	unproven := func(i int, stage diagnostics.ClaudeHandoffRouteStage) *claudeUnprovenRoute {
		if i == len(routes)-1 {
			return &claudeUnprovenRoute{agentUID: routes[i].AgentUID, side: diagnostics.ClaudeHandoffTargetUnproven, stage: stage}
		}
		return &claudeUnprovenRoute{agentUID: routes[i].AgentUID, side: diagnostics.ClaudeHandoffSourceUnproven, stage: stage}
	}
	for i, expected := range routes {
		resolve := b.resolveRoute
		if resolve == nil {
			resolve = coremetadata.ResolveAgentRoute
		}
		judge := b.judgeRoute
		if judge == nil {
			judge = func(reg coremetadata.Registry, agentUID string) (coremetadata.AgentRouteRef, string, error) {
				route, reason := resolve(reg, agentUID)
				return route, reason, nil
			}
		}
		route, reason, failed := judge(registry, expected.AgentUID)
		if reason != "" && i == len(routes)-1 && !envelope.Operator() && envelope.ReplyTo != "" && deferredReplyTargetCurrent(b.registryPath, registry, expected) {
			continue
		}
		if reason != "" {
			end := unproven(i, diagnostics.ClaudeHandoffStageRouteUnresolved)
			end.unjudged = claudeUnjudged(failed)
			return registry, end, false
		}
		if !messageRouteAccepts(route, expected) {
			return registry, unproven(i, diagnostics.ClaudeHandoffStageRouteFenceMismatch), false
		}
		if authority, ok := route.Authority().(coremetadata.CodexRouteAuthority); ok {
			if !probeCodexMessageAuthority(filepath.Dir(filepath.Dir(b.registryPath)), authority) {
				return registry, unproven(i, diagnostics.ClaudeHandoffStageCodexAuthorityUnproven), false
			}
		}
		if authority, ok := route.Authority().(coremetadata.ClaudeAuthorityRef); ok {
			for _, process := range []struct {
				identity coremetadata.ProcessIdentity
				stage    diagnostics.ClaudeHandoffRouteStage
			}{
				{authority.Process, diagnostics.ClaudeHandoffStageProviderProcessMismatch},
				{authority.LeaseProcess, diagnostics.ClaudeHandoffStageLeaseHelperProcessMismatch},
			} {
				if err := checkClaudeRegisteredProcess(process.identity, diagnostics.ClaudeRegistrationEvidenceProviderProcess); err != nil {
					end := unproven(i, process.stage)
					end.unjudged = claudeUnjudged(err)
					return registry, end, false
				}
			}
			// Avoid probing this helper recursively. Its poster owns the target
			// lease/socket check, including the source==target case.
			if expected == envelope.Source && expected != envelope.Target {
				if outcome, step := classifyClaudeRegistrationLeaseStep(b.registryPath, route); outcome != claudeProbeReady {
					end := unproven(i, claudeHandoffLeaseStage(outcome, step))
					end.unjudged = outcome == claudeProbeUnanswered
					return registry, end, false
				}
			}
		}
	}
	return registry, nil, true
}

func probeCodexMessageAuthority(stateDir string, authority coremetadata.CodexRouteAuthority) bool {
	key, err := codexbroker.NewEndpointKey(authority.Authority.StateDomainID, authority.Authority.EndpointGenerationID)
	if err != nil {
		return false
	}
	// The authority names the runtime that granted it. Reach that runtime, not
	// whichever one this executable's image would start, so a binding an older
	// image still holds keeps receiving while that image drains.
	discovery, err := codexbroker.LocateRuntime(stateDir, key, authority.Authority.BrokerRuntimeID)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	return codexbroker.ProbeAuthority(ctx, discovery, codexbroker.DialConfig{Timeout: 200 * time.Millisecond},
		authority.Authority.BrokerRuntimeID, authority.ThreadID,
		codexbroker.Fence{Connection: codexbroker.ConnectionEpoch(authority.Authority.ConnectionEpoch),
			Binding: codexbroker.BindingEpoch(authority.Authority.BindingEpoch)}) == nil
}

func (b *liveClaudeDialogueBroker) MarkHandoff(envelope coremessage.Envelope) error {
	registry, unproven, ok := b.current(envelope)
	if !ok {
		b.recordHandoffRoute(registry, unproven)
		return unproven.refusal()
	}
	_, _, err := b.pushStore.MarkHandoffMatching(envelope, "claude-coordination")
	if err != nil {
		b.recordTargetRefusal(registry, envelope, diagnostics.ClaudeHandoffStageStoreRefused)
		if errors.Is(err, messagestore.ErrBusy) {
			// The lock was never had, so the handoff was not recorded.
			return errClaudeRouteUnjudged
		}
	}
	return err
}

// claudeHandoffJournal is a broker that journals the refusals outside
// MarkHandoff: a proof failing in a fence before the provider write, and a
// check of the target helper's own. Neither changes a receipt.
type claudeHandoffJournal interface {
	CurrentJournaled(coremessage.Envelope) error
	RecordTargetRefusal(coremessage.Envelope, diagnostics.ClaudeHandoffRouteStage)
}

// RecordTargetRefusal journals a check of the target helper's own that refused.
func (b *liveClaudeDialogueBroker) RecordTargetRefusal(envelope coremessage.Envelope, stage diagnostics.ClaudeHandoffRouteStage) {
	if b == nil || b.handoffRoute == nil {
		return
	}
	// An unread Registry only leaves the recorded peer unknown.
	registry, _ := intmetadata.NewStore(b.registryPath).LoadDegradedReadOnlyReused()
	b.recordTargetRefusal(registry, envelope, stage)
}

func (b *liveClaudeDialogueBroker) recordTargetRefusal(registry coremetadata.Registry, envelope coremessage.Envelope, stage diagnostics.ClaudeHandoffRouteStage) {
	b.recordHandoffRoute(registry, &claudeUnprovenRoute{agentUID: envelope.Target.AgentUID,
		side: diagnostics.ClaudeHandoffTargetUnproven, stage: stage})
}

// CurrentJournaled is Current for a fence before the provider write. A failed
// proof journals the unproved end exactly as MarkHandoff does; the receipt
// keeps the fence's zero-write reason. A proof that could not judge now is
// errClaudeRouteUnjudged.
func (b *liveClaudeDialogueBroker) CurrentJournaled(envelope coremessage.Envelope) error {
	registry, unproven, ok := b.current(envelope)
	if !ok {
		b.recordHandoffRoute(registry, unproven)
		return unproven.refusal()
	}
	return nil
}

func (b *liveClaudeDialogueBroker) recordHandoffRoute(registry coremetadata.Registry, unproven *claudeUnprovenRoute) {
	if b == nil || b.handoffRoute == nil || unproven == nil {
		return
	}
	b.handoffRoute(diagnostics.ClaudeHandoffRouteRecord{Side: unproven.side, Peer: claudeHandoffPeer(registry, unproven.agentUID),
		AgentUID: unproven.agentUID, Stage: unproven.stage})
}

// claudeHandoffLeaseStage names a failed source lease probe by the step that
// decided it and whether that step refused or its client bound expired.
func claudeHandoffLeaseStage(outcome claudeProbeOutcome, step claudeadapter.LeaseStep) diagnostics.ClaudeHandoffRouteStage {
	unanswered := outcome == claudeProbeUnanswered
	switch {
	case outcome == claudeProbeReady:
		return ""
	case step == claudeadapter.LeaseStepAuthority:
		return diagnostics.ClaudeHandoffStageLeaseAuthorityInvalid
	case step == claudeadapter.LeaseStepProcess:
		return diagnostics.ClaudeHandoffStageLeaseProcessMismatch
	case step == claudeadapter.LeaseStepSocket:
		return diagnostics.ClaudeHandoffStageLeaseSocketUnavailable
	case step == claudeadapter.LeaseStepDial && unanswered:
		return diagnostics.ClaudeHandoffStageLeaseDialUnanswered
	case step == claudeadapter.LeaseStepDial:
		return diagnostics.ClaudeHandoffStageLeaseDialStale
	case step == claudeadapter.LeaseStepPeer:
		return diagnostics.ClaudeHandoffStageLeasePeerMismatch
	case step == claudeadapter.LeaseStepPeerClosed:
		return diagnostics.ClaudeHandoffStageLeasePeerClosed
	case step == claudeadapter.LeaseStepReadiness && unanswered:
		return diagnostics.ClaudeHandoffStageLeaseReadinessUnanswered
	case step == claudeadapter.LeaseStepReadiness:
		return diagnostics.ClaudeHandoffStageLeaseReadinessStale
	case step == claudeadapter.LeaseStepNotReady:
		return diagnostics.ClaudeHandoffStageLeaseNotReady
	case step == claudeadapter.LeaseStepTarget:
		return diagnostics.ClaudeHandoffStageLeaseTargetInvalid
	case step == claudeadapter.LeaseStepCoordination && unanswered:
		return diagnostics.ClaudeHandoffStageLeaseProbeUnanswered
	case step == claudeadapter.LeaseStepCoordination:
		return diagnostics.ClaudeHandoffStageLeaseProbeStale
	case step == claudeadapter.LeaseStepCoordinationNotReady:
		return diagnostics.ClaudeHandoffStageLeaseProbeNotReady
	}
	return diagnostics.ClaudeHandoffStageLeaseUnclassified
}

// claudeHandoffPeer names the unproved Agent's host and provider from the
// Registry, never from the envelope's claimed provider.
func claudeHandoffPeer(registry coremetadata.Registry, agentUID string) diagnostics.ClaudeHandoffPeer {
	agent, found := registry.Agent(agentUID)
	if !found {
		return diagnostics.ClaudeHandoffPeerUnknown
	}
	process := processAgentAnswers(registry, *agent)
	switch {
	case agent.Spec.Provider == aiModeClaude && process:
		return diagnostics.ClaudeHandoffPeerProcessClaude
	case agent.Spec.Provider == aiModeCodex && process:
		return diagnostics.ClaudeHandoffPeerProcessCodex
	case agent.Spec.Provider == aiModeClaude:
		return diagnostics.ClaudeHandoffPeerTmuxClaude
	case agent.Spec.Provider == aiModeCodex:
		return diagnostics.ClaudeHandoffPeerTmuxCodex
	}
	return diagnostics.ClaudeHandoffPeerUnknown
}

func (b *liveClaudeDialogueBroker) MarkDelivered(envelope coremessage.Envelope, observedAt time.Time, reasons ...string) error {
	reason := ""
	if len(reasons) > 0 {
		if len(reasons) != 1 || reasons[0] != claudeNativePeerJoinedReason {
			return errors.New("invalid Claude delivery reason")
		}
		reason = reasons[0]
	}
	if err := envelope.Validate(); err != nil {
		return err
	}
	record, _, err := b.pushStore.ApplyMatching(envelope, "claude-coordination", coremessage.Event{Kind: coremessage.EventDeliver,
		MessageRef: envelope.MessageRef, ConversationRef: envelope.ConversationRef, Target: envelope.Target, Reason: reason, ObservedAt: observedAt.UTC()})
	if err != nil {
		return err
	}
	if record.Delivery.State != coremessage.StateDelivered {
		return coremessage.EnvelopeRefusal(coremessage.ReasonQualificationInvalid,
			"the delivery did not reach delivered: state="+string(record.Delivery.State))
	}
	return nil
}

func validClaudeAssistantReply(value string) bool {
	return value != "" && len(value) <= coremessage.MaxPayloadBytes && utf8.ValidString(value) && !strings.ContainsRune(value, '\x00')
}

func startClaudeCoordinationServerWithPoster(listener *localipc.Listener, route coremetadata.AgentRouteRef, state func() error,
	broker claudeDialogueBroker, poster claudeProviderPoster, tool ...*claudeReplyToolGate,
) *claudeCoordinationServer {
	handler := &claudeCoordinationHandler{hub: newClaudeCoordinationHub(), route: route, state: state,
		broker: broker, poster: poster}
	if len(tool) == 1 && tool[0] != nil {
		handler.tool = tool[0]
		handler.hub.replyExecutable = tool[0].policy.Executable
		if tool[0].profile != nil {
			handler.profile = &claudeDialogueObservedState{peer: tool[0].profileObserver}
		}
	}
	server := &claudeCoordinationServer{claudeCoordinationHandler: handler, listener: listener, done: make(chan struct{})}
	go server.serve()
	return server
}

func (s *claudeCoordinationServer) serve() {
	defer close(s.done)
	defer s.hub.close()
	for {
		conn, err := acceptThroughClaudeShortage(s.listener.Unix)
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *claudeCoordinationServer) handle(conn *net.UnixConn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(localipc.Deadline))
	var request claudeCoordinationRequest
	readErr := localipc.ReadJSON(conn, &request)
	if response := s.answer(request, readErr, func() (coremetadata.ProcessIdentity, int, error) {
		return localipc.PeerProcess(conn)
	}); response != nil {
		_ = localipc.WriteJSON(conn, response)
	}
}

// answer judges one request, which readErr says was not read whole. The peer is
// looked up only for a request to this registration while it is current. A nil
// answer means the asker is told nothing.
func (s *claudeCoordinationHandler) answer(request claudeCoordinationRequest, readErr error,
	peerProcess func() (coremetadata.ProcessIdentity, int, error),
) *claudeCoordinationResponse {
	if readErr != nil || request.Version != claudeCoordinationVersion || !request.Target.Matches(s.route) {
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "stale"}
	}
	if err := s.state(); err != nil {
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "stale", Unjudged: claudeUnjudged(err)}
	}
	peer, parent, err := peerProcess()
	if err != nil || int64(peer.OwnerUID) != int64(os.Getuid()) {
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "refused"}
	}
	authority := request.Target.Authority
	switch request.Operation {
	case "probe":
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "ready"}
	case "profile-observe":
		accepted := s.recordDialogueObservation(peer, parent, request.Observation)
		kind := "profile-refused"
		if accepted {
			kind = "profile-observed"
		}
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: kind}
	case "profile-evidence":
		evidence, available := s.dialogueProfileEvidence()
		response := claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "profile-unavailable"}
		if available {
			response.Kind = "profile-evidence"
			response.ProfileEvidence = &evidence
			response.ToolEvidence = s.dialogueToolEvidence()
		}
		return &response
	case "eligibility":
		// Delivery no longer requires the isolated reply-only profile or a
		// completed explicit-reply qualification. Any current activation that
		// owns a provider poster can receive. This deliberately drops the
		// isolation gate: peer text reaches a fully capable session as a user
		// turn, and the reply path stays the only thing qualification governs.
		kind, reason := "unqualified", "exact-version-isolated-qualification-required"
		if s.poster != nil {
			kind, reason = "qualified", "exact-public-init-and-explicit-reply"
		}
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: kind,
			ProviderVersion: claudeFrozenFrameProviderVersion, Reason: reason}
	case "qualify":
		if !s.dialogueProfileCurrent() || !s.tool.ready() {
			return &claudeCoordinationResponse{Version: claudeCoordinationVersion,
				Kind: "qualification-refused", Reason: "pinned-reply-execution-required"}
		}
		if request.Qualification == nil || !request.ExplicitOptIn {
			return &claudeCoordinationResponse{Version: claudeCoordinationVersion,
				Kind: "qualification-refused", Reason: "missing-public-init-evidence"}
		}
		evidence := *request.Qualification
		if s.profile != nil {
			current, ok := s.dialogueProfileEvidence()
			if !ok {
				return nil
			}
			evidence = current
		}
		response := s.hub.beginExplicitQualification(evidence, s.route, request.Envelope, s.broker, s.poster)
		return &response
	case "qualification-status":
		if !s.dialogueProfileCurrent() {
			return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "qualification-failed", QualificationRef: request.QualificationRef, ProviderVersion: claudeFrozenFrameProviderVersion, Reason: "reply-observer-not-current"}
		}
		response := s.hub.qualificationResponse(request.QualificationRef)
		return &response
	case "submit":
		if s.poster == nil || request.Envelope == nil || !request.Envelope.valid(time.Now(), s.route) {
			return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "refused"}
		}
		delivery := s.hub.submitPush(*request.Envelope, s.broker, s.poster)
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: string(delivery.State), Delivery: delivery,
			Unjudged: delivery.Unjudged}
	case "user-prompt":
		if parent != authority.Process.PID || request.SessionID != authority.SessionID {
			return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "refused"}
		}
		// Preserve the bounded compatibility observation. Explicit reply
		// authorization is independent of this human-turn counter.
		announced := s.hub.boundaryAnnouncements.Add(1)
		if s.hookMu.TryLock() {
			s.hub.userPromptAt(announced)
			s.hookMu.Unlock()
		} else {
			s.hub.replyBoundaryLost.Store(true)
		}
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "boundary-closed"}
	case "stop-reply":
		// Stop text has no reply authority. Kept as a quiet compatibility sink
		// for an older installed hook; it cannot qualify or publish a message.
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion,
			Kind: "reply-refused", Reason: "explicit-reply-required"}
	case "tool-prepare", "tool-consume":
		var result *claudeReplyToolResult
		toolErr := errClaudeReplyTool
		if s.tool != nil && s.dialogueProfileCurrent() && request.SessionID == authority.SessionID {
			if request.Operation == "tool-prepare" && request.ToolInput != nil {
				result, toolErr = s.tool.prepare(*request.ToolInput, peer, s.route, s.hub, s.broker)
			} else if request.Operation == "tool-consume" && request.ToolInput == nil {
				result, toolErr = s.tool.consume(request.ToolMarker, peer, s.route, s.hub, s.broker)
			}
		}
		kind := "tool-refused"
		if toolErr == nil {
			kind = "tool-permitted"
		}
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: kind, ToolResult: result}
	case "explicit-reply":
		// The reply-only profile is no longer required to reply. The caller
		// must still be a descendant of the exact provider process and match
		// its session, so the reply provably comes from inside this activation.
		if request.ReplyEnvelope == nil || request.SessionID != authority.SessionID ||
			!claudeProviderDescendant(peer, authority.Process) || (s.tool != nil && !s.tool.authorizeCommit(peer, *request.ReplyEnvelope)) {
			return &claudeCoordinationResponse{Version: claudeCoordinationVersion,
				Kind: "reply-refused", Reason: "exact-provider-caller-required"}
		}
		response := s.hub.commitExplicitReply(*request.ReplyEnvelope, s.route, s.broker)
		return &response
	case "status":
		delivery := s.hub.status(request.MessageRef)
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: string(delivery.State), Delivery: delivery}
	default:
		return &claudeCoordinationResponse{Version: claudeCoordinationVersion, Kind: "refused"}
	}
}

func (s *claudeCoordinationServer) Close() {
	if s == nil {
		return
	}
	s.hub.close()
	_ = s.listener.Close()
	<-s.done
	if s.tool != nil {
		s.tool.close()
	}
}

func resolveCurrentClaudeCoordinationActivation(registryPath, paneUID, generation string) (coremetadata.AgentRouteRef, bool) {
	if exactActivationRegistryPath(registryPath) != nil {
		return coremetadata.AgentRouteRef{}, false
	}
	reg, err := intmetadata.NewStore(registryPath).LoadDegradedReadOnly()
	if err != nil {
		return coremetadata.AgentRouteRef{}, false
	}
	pane, ok := reg.Pane(paneUID)
	if !ok || pane.Status.Activation.Generation != generation || pane.Status.Activation.AgentUID == "" {
		return coremetadata.AgentRouteRef{}, false
	}
	route, reason := coremetadata.ResolveAgentRoute(reg, pane.Status.Activation.AgentUID)
	_, authorityOK := route.Authority().(coremetadata.ClaudeAuthorityRef)
	return route, reason == "" && authorityOK && route.PaneUID == paneUID && route.Generation == generation
}

// runClaudeMessageBoundary is the short UserPromptSubmit guard. Its authority
// is the exact official-hook parent plus the private activation envelope, not
// user-controlled hook JSON. It deliberately does not parse or buffer stdin,
// so an oversized or malformed human prompt still closes correlation before
// the provider starts that turn.
func runClaudeMessageBoundary(args []string) error {
	return runClaudeMessageBoundaryInput(args, os.Stdin, os.Getenv)
}

func runClaudeMessageBoundaryInput(args []string, _ io.Reader, getenv func(string) string) error {
	if len(args) != 0 {
		return nil
	}
	registryPath := getenv(internalClaudeRegistryPathEnv)
	paneUID := getenv(internalActivationPaneUIDEnv)
	generation := getenv(internalActivationGenerationEnv)
	route, current := resolveCurrentClaudeCoordinationActivation(registryPath, paneUID, generation)
	if !current {
		return nil
	}
	authority, ok := route.Authority().(coremetadata.ClaudeAuthorityRef)
	target, targetOK := claudeadapter.TargetForRoute(route)
	if !ok || !targetOK {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), localipc.Deadline)
	defer cancel()
	_, _ = requestClaudeCoordination(ctx, registryPath, route, claudeCoordinationRequest{Version: claudeCoordinationVersion,
		Operation: "user-prompt", Target: target, SessionID: authority.SessionID})
	return nil
}

type claudeCoordinationTarget = claudeadapter.CoordinationTarget
type claudeCoordinationRequest = claudeadapter.CoordinationRequest[claudeDialogueObservation, claudeCoordinationEnvelope, claudeQualificationEvidence, claudeReplyToolInput, coremessage.Envelope]
type claudeCoordinationResponse = claudeadapter.CoordinationResponse[claudeDialogueToolEvidence, claudeQualificationEvidence, claudeReplyToolResult, agentdelivery.Delivery, coremessage.Delivery]
type claudeCoordinationCallError = claudeadapter.CoordinationCallError

// Bind app payload types to the adapter protocol without another transport implementation.
var requestClaudeCoordination = claudeadapter.CallCoordination[claudeDialogueObservation, claudeCoordinationEnvelope, claudeQualificationEvidence, claudeReplyToolInput, coremessage.Envelope, claudeDialogueToolEvidence, claudeReplyToolResult, agentdelivery.Delivery, coremessage.Delivery]
