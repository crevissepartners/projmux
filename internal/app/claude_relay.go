package app

// An idle Claude endpoint helper may hand its sockets to a small program, the
// holder, which replaces the helper's process image and keeps its pid. The
// holder answers only what it knows to be unchanged since the hand-off. For the
// rest it starts one worker at a time and relays each request to it over pipes:
// the holder is the registered pid, so it alone accepts on the sockets and
// sends the host an input. When the registration has ended, the holder becomes
// projmux again to clear it.
//
// The worker reads and writes one JSON frame a line. The holder sends init
// first, then req, host, and judge. The worker sends ready, took, mark, undo,
// host, resp, and verdict. Its stdin closing ends the worker.
//
// A worker can end at any instruction. What it leaves is settled by what it had
// sent: a worker that was never ready took no request, a request with no mark wrote nothing and may be refused, a marked one
// has an unknown outcome, and an undo is the host message that ends a
// reservation the worker still held.

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

const (
	claudeEndpointWorkerRoute   = "claude-endpoint-worker"
	claudeEndpointFinalizeRoute = "claude-endpoint-finalize"

	claudeRelayVersion = 1

	// How a relayed host exchange failed.
	claudeRelayHostUnanswered = "unanswered"

	claudeRelayVerdictCurrent = "current"
	claudeRelayVerdictUnknown = "unknown"
	claudeRelayVerdictEnded   = "ended"
)

// claudeRelayHandoff is everything projmux needs to serve or end a registration
// whose sockets the holder keeps. It carries the messaging token, so it travels
// only over anonymous pipes. The holder passes it on unread.
type claudeRelayHandoff struct {
	Version              int
	Bootstrap            claudeEndpointBootstrap
	LeasePath            string
	LeaseIdentity        claudeSocketIdentity
	CoordinationPath     string
	CoordinationIdentity localipc.SocketIdentity
	ProviderIdentity     claudeSocketIdentity
}

func (claudeRelayHandoff) String() string   { return "[private Claude relay]" }
func (claudeRelayHandoff) GoString() string { return "[private Claude relay]" }

// parseClaudeRelayHandoff refuses a hand-off which is not for the live process
// holder. A reply tool keeps state no hand-off carries, and only a process host
// proves a registration by pid.
func parseClaudeRelayHandoff(data string, holder int) (claudeRelayHandoff, error) {
	var handoff claudeRelayHandoff
	if err := json.Unmarshal([]byte(data), &handoff); err != nil {
		return claudeRelayHandoff{}, errors.New("claude relay hand-off is malformed")
	}
	bootstrap := handoff.Bootstrap
	process, _, err := claudeadapter.Process(holder)
	if err != nil || handoff.Version != claudeRelayVersion || process != bootstrap.Registration.Authority.LeaseProcess ||
		bootstrap.ProcessProof == nil || bootstrap.ReplyTool != nil || bootstrap.Token == "" || exactActivationRegistryPath(bootstrap.RegistryPath) != nil {
		return claudeRelayHandoff{}, errors.New("claude relay hand-off is not for this process")
	}
	return handoff, nil
}

type claudeRelayFrame struct {
	T string `json:"t"`
	// ID pairs a req with its took and resp, and a host with its answer.
	ID uint64 `json:"id,omitempty"`
	// Data is the hand-off of an init, the request or response bytes of a req or
	// resp, the host message or its answer, or the name of a mark. A took names
	// the mark its request may get, and the Ref of its message: the worker alone
	// reads what a request says.
	Data string `json:"data,omitempty"`
	// Ref is the message whose reservation Undo ends. A host frame with no Undo
	// has ended it.
	Ref     string                        `json:"ref,omitempty"`
	Undo    string                        `json:"undo,omitempty"`
	Err     string                        `json:"err,omitempty"`
	Peer    *coremetadata.ProcessIdentity `json:"peer,omitempty"`
	Parent  int                           `json:"parent,omitempty"`
	State   string                        `json:"state,omitempty"`
	Unknown []string                      `json:"unknown,omitempty"`
	Verdict string                        `json:"verdict,omitempty"`
	// Evidence is what proved an ended verdict.
	Evidence diagnostics.ClaudeRegistrationEvidence `json:"evidence,omitempty"`
}

// claudeRelayWorker serves the requests which the holder relays.
type claudeRelayWorker struct {
	served  *claudeServedRegistration
	handler *claudeCoordinationHandler
	// over is the proof, found as the worker started, that the registration has
	// ended. No request is current then.
	over error
	// exit ends the process. It does not return.
	exit func(int)

	mu      sync.Mutex
	out     *json.Encoder
	next    uint64
	waiting map[uint64]chan claudeRelayFrame
}

func runClaudeEndpointWorker(args []string, recorder *diagnostics.ClaudeRegistrationRecorder) error {
	if len(args) != 0 {
		return nil
	}
	return serveClaudeRelay(os.Stdin, os.Stdout, os.Getppid(), recorder.RecordHandoffRoute, os.Exit)
}

func serveClaudeRelay(in io.Reader, out io.Writer, holder int, handoffRoute func(diagnostics.ClaudeHandoffRouteRecord), exit func(int)) error {
	reader := bufio.NewReader(in)
	read := func() (claudeRelayFrame, error) {
		var frame claudeRelayFrame
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return frame, err
		}
		return frame, json.Unmarshal(line, &frame)
	}
	first, err := read()
	if err != nil || first.T != "init" {
		return errors.New("claude endpoint worker requires its private input")
	}
	handoff, err := parseClaudeRelayHandoff(first.Data, holder)
	if err != nil {
		return err
	}
	var state claudeRelayState
	if first.State != "" && json.Unmarshal([]byte(first.State), &state) != nil {
		return errors.New("claude endpoint worker state is malformed")
	}
	w := &claudeRelayWorker{exit: exit, out: json.NewEncoder(out), waiting: make(map[uint64]chan claudeRelayFrame)}
	if err := w.build(handoff, handoffRoute); err != nil {
		return err
	}
	w.handler.hub.restore(state, first.Unknown)
	w.send(claudeRelayFrame{T: "ready"})
	for {
		frame, err := read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return errors.New("claude endpoint worker input is malformed")
		}
		switch frame.T {
		case "host":
			w.mu.Lock()
			answer := w.waiting[frame.ID]
			delete(w.waiting, frame.ID)
			w.mu.Unlock()
			if answer != nil {
				answer <- frame
			}
		case "req":
			go w.request(frame)
		case "judge":
			go w.judge()
		}
	}
}

// build makes what serveClaudeRegistration makes, without its sockets. It fails
// when nothing says whether the registration is current: the next worker looks
// again, where this one would refuse every request it is kept for.
func (w *claudeRelayWorker) build(handoff claudeRelayHandoff, handoffRoute func(diagnostics.ClaudeHandoffRouteRecord)) error {
	bootstrap := handoff.Bootstrap
	broker, err := newLiveClaudeDialogueBroker(bootstrap.RegistryPath)
	if err != nil {
		return err
	}
	w.served = &claudeServedRegistration{bootstrap: bootstrap, store: intmetadata.NewStore(bootstrap.RegistryPath),
		leasePath: handoff.LeasePath, leaseIdentity: handoff.LeaseIdentity,
		coordinationPath: handoff.CoordinationPath, coordinationIdentity: handoff.CoordinationIdentity,
		providerIdentity: handoff.ProviderIdentity, resolveRoute: processClaudeRouteResolver(bootstrap.RegistryPath, *bootstrap.ProcessProof)}
	broker.resolveRoute, broker.judgeRoute = w.served.resolveRoute, claudeHelperRouteJudge(bootstrap)
	broker.handoffRoute = handoffRoute
	if err := w.start(); err != nil {
		if claudeRegistrationEvidence(err) == "" {
			return err
		}
		w.over = err
	}
	poster := w.served.processPoster()
	poster.ask = w.askHost
	poster.native = claudeRelayNativePoster{claudeProviderPoster: poster.native, worker: w, poster: poster}
	w.handler = &claudeCoordinationHandler{hub: newClaudeCoordinationHub(), route: w.served.route, broker: claudeRelayBroker{broker, w}, poster: poster,
		state: func() error {
			if w.over != nil {
				return w.over
			}
			return w.served.state()
		}}
	return nil
}

// start resolves the registration, or says what is known instead. What is proved
// without the host goes first: a host that does not answer must not hide it.
func (w *claudeRelayWorker) start() error {
	if err := w.served.localState(); claudeRegistrationEvidence(err) != "" {
		return err
	}
	err := w.resolve()
	if err != nil && claudeRegistrationEvidence(err) == "" {
		if proof := w.served.identityState(); claudeRegistrationEvidence(proof) != "" {
			return proof
		}
	}
	return err
}

// resolve reads the route this registration was admitted with. The target it is
// matched against holds every part of a route.
func (w *claudeRelayWorker) resolve() error {
	bootstrap := w.served.bootstrap
	reg, err := w.served.store.LoadDegradedReadOnlyReused()
	if err != nil {
		return err
	}
	route, reason, err := w.served.judgeRoute(reg)
	if err != nil {
		return err
	}
	target := claudeCoordinationTarget{AgentUID: bootstrap.AgentUID, PaneUID: bootstrap.PaneUID, Generation: bootstrap.Generation,
		Provider: aiModeClaude, Authority: bootstrap.Registration.Authority}
	if reason != "" || !target.Matches(route) {
		return claudeRegistrationGone(diagnostics.ClaudeRegistrationEvidenceRegistryRoute)
	}
	w.served.route = route
	return nil
}

// send writes one frame. Without the holder no outcome could be settled, so a
// frame that cannot be written ends the worker before it does anything more.
func (w *claudeRelayWorker) send(frame claudeRelayFrame) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sendLocked(frame)
}

func (w *claudeRelayWorker) sendLocked(frame claudeRelayFrame) {
	if w.out.Encode(frame) != nil {
		w.exit(1)
	}
}

// request answers one coordination request. The response carries the state after
// it, under the hub's lock, so a later response never carries an earlier state.
func (w *claudeRelayWorker) request(frame claudeRelayFrame) {
	var request claudeCoordinationRequest
	readErr := localipc.ReadJSON(strings.NewReader(frame.Data), &request)
	took := claudeRelayFrame{T: "took", ID: frame.ID}
	switch {
	case readErr != nil:
	case request.Operation == "submit" && request.Envelope != nil:
		took.Data, took.Ref = claudeRelaySubmitMark+request.Envelope.MessageRef, request.Envelope.MessageRef
	case request.Operation == "explicit-reply" && request.ReplyEnvelope != nil:
		took.Data = claudeRelayReplyMark + request.ReplyEnvelope.ReplyTo
	}
	w.send(took)
	response := w.handler.answer(request, readErr, func() (coremetadata.ProcessIdentity, int, error) {
		if frame.Peer == nil {
			return coremetadata.ProcessIdentity{}, 0, errors.New("peer unavailable")
		}
		return *frame.Peer, frame.Parent, nil
	})
	var data []byte
	if response != nil {
		data, _ = localipc.MarshalJSON(response)
	}
	hub := w.handler.hub
	hub.mu.Lock()
	defer hub.mu.Unlock()
	state, err := json.Marshal(hub.saveLocked())
	if err != nil {
		w.exit(1)
	}
	w.send(claudeRelayFrame{T: "resp", ID: frame.ID, Data: string(data), State: string(state)})
}

// judge says whether the registration is over, as the helper's own idle check
// does: only a proof ends it.
func (w *claudeRelayWorker) judge() {
	err := w.over
	if err == nil {
		err = w.served.identityState()
	}
	if claudeRegistrationEvidence(err) == "" {
		later := w.served.registryState(w.served.store.LoadDegradedReadOnlyReused)
		if err == nil || claudeRegistrationEvidence(later) != "" {
			err = later
		}
	}
	frame := claudeRelayFrame{T: "verdict", Verdict: claudeRelayVerdictCurrent}
	if err != nil {
		frame.Verdict, frame.Evidence = claudeRelayVerdictUnknown, claudeRegistrationEvidence(err)
		if frame.Evidence != "" {
			frame.Verdict = claudeRelayVerdictEnded
		}
	}
	w.send(frame)
}

// askHost has the holder send a host input: the host admits one only from the
// registered pid.
func (w *claudeRelayWorker) askHost(proof claudeProcessProof, request claudeProcessCheck) (claudeProcessCheckResult, error) {
	data, err := localipc.MarshalJSON(request)
	if err != nil {
		return claudeProcessCheckResult{}, err
	}
	frame := claudeRelayFrame{T: "host", Data: string(data)}
	if input := request.Input; input != nil {
		frame.Ref = claudeRelayMessageRef(input.Content)
		if input.Phase != "finish" {
			frame.Undo = claudeRelayUndo(request, claudeProviderPostOutcome{})
		}
	}
	answer := make(chan claudeRelayFrame, 1)
	w.mu.Lock()
	w.next++
	frame.ID = w.next
	w.waiting[frame.ID] = answer
	w.sendLocked(frame)
	w.mu.Unlock()
	reply := <-answer
	switch reply.Err {
	case "":
	case claudeRelayHostUnanswered:
		return claudeProcessCheckResult{}, localipc.ErrFrameReadDeadline
	default:
		return claudeProcessCheckResult{}, processhost.ErrStale
	}
	var result claudeProcessCheckResult
	err = localipc.ReadJSON(strings.NewReader(reply.Data), &result)
	return result, err
}

func claudeRelayMessageRef(content string) string {
	var decoded claudeProviderCoordinationContent
	if json.Unmarshal([]byte(content), &decoded) != nil {
		return ""
	}
	return decoded.MessageRef
}

// claudeRelayUndo is the host message that ends request's reservation with
// outcome, or empty when it cannot be written.
func claudeRelayUndo(request claudeProcessCheck, outcome claudeProviderPostOutcome) string {
	input := *request.Input
	input.Phase, input.Written, input.Uncertain = "finish", outcome.FullFrameWritten, outcome.Ambiguous()
	request.Input = &input
	data, err := localipc.MarshalJSON(request)
	if err != nil {
		return ""
	}
	return string(data)
}

// claudeRelayBroker marks each outcome before the durable write that could make
// it unknown.
type claudeRelayBroker struct {
	*liveClaudeDialogueBroker
	worker *claudeRelayWorker
}

func (b claudeRelayBroker) MarkHandoff(envelope coremessage.Envelope) error {
	b.worker.send(claudeRelayFrame{T: "mark", Data: claudeRelaySubmitMark + envelope.MessageRef})
	return b.liveClaudeDialogueBroker.MarkHandoff(envelope)
}

func (b claudeRelayBroker) CommitReply(original, reply coremessage.Envelope) (bool, error) {
	b.worker.send(claudeRelayFrame{T: "mark", Data: claudeRelayReplyMark + original.MessageRef})
	return b.liveClaudeDialogueBroker.CommitReply(original, reply)
}

// claudeRelayNativePoster changes the undo of a reservation before its message
// may reach the provider: from here the host must hear that the write is
// uncertain, not that it never happened.
type claudeRelayNativePoster struct {
	claudeProviderPoster
	worker *claudeRelayWorker
	poster *processClaudeProviderPoster
}

func (p claudeRelayNativePoster) Post(content string, fence func() bool) (claudeProviderPostOutcome, error) {
	p.worker.send(claudeRelayFrame{T: "undo", Ref: claudeRelayMessageRef(content),
		Undo: claudeRelayUndo(p.poster.request(content, "finish", claudeProviderPostOutcome{}), claudeProviderPostOutcome{WroteAny: true})})
	return p.claudeProviderPoster.Post(content, fence)
}

// claudeRelayEnd is what the holder gives the process it becomes to end.
type claudeRelayEnd struct {
	Handoff  string                                 `json:"handoff"`
	Evidence diagnostics.ClaudeRegistrationEvidence `json:"evidence"`
}

// runClaudeEndpointFinalize ends the registration of this very process, which
// was its holder until it became projmux again. It does what
// serveClaudeRegistration does as it returns.
func runClaudeEndpointFinalize(args []string, recorder *diagnostics.ClaudeRegistrationRecorder) error {
	if len(args) != 0 {
		return nil
	}
	return finalizeClaudeRelay(os.Stdin, os.Getpid(), recorder)
}

// removeClaudeRelayLease removes the very socket the helper bound, whatever its
// permissions are by now, and never one that replaced it.
func removeClaudeRelayLease(path string, owned claudeSocketIdentity) {
	info, err := os.Lstat(path)
	if err != nil {
		return
	}
	// #nosec G115 -- the widths of one platform's stat fields differ from another's.
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && uint64(stat.Dev) == owned.Device && stat.Ino == owned.Inode {
		_ = os.Remove(path)
	}
}

func finalizeClaudeRelay(in io.Reader, holder int, recorder *diagnostics.ClaudeRegistrationRecorder) error {
	started := time.Now()
	var end claudeRelayEnd
	if json.NewDecoder(in).Decode(&end) != nil {
		return errors.New("claude endpoint finalize requires its private input")
	}
	handoff, err := parseClaudeRelayHandoff(end.Handoff, holder)
	if err != nil {
		return err
	}
	_ = localipc.RemoveOwnedSocket(handoff.CoordinationPath, handoff.CoordinationIdentity)
	_ = registerClaudeProcessHelper(handoff.Bootstrap, "clear")
	_ = os.Remove(handoff.LeasePath + ".json")
	removeClaudeRelayLease(handoff.LeasePath, handoff.LeaseIdentity)
	_ = os.Remove(filepath.Dir(handoff.LeasePath))
	recorder.Record(diagnostics.ClaudeRegistrationRecord{Source: diagnostics.ClaudeRegistrationSourceHelper,
		Reason: diagnostics.ClaudeRegistrationEndedNotCurrent, Evidence: end.Evidence, Duration: time.Since(started),
		AgentUID: handoff.Bootstrap.AgentUID, PaneUID: handoff.Bootstrap.PaneUID})
	return nil
}
