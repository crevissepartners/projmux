package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// claudeRelayFixture is one registration whose sockets this test holds, as the
// small program does after a hand-off. The test process stands for the host and
// the registered holder. It also stands for the provider, whose socket must be
// its own, unless the test clears the registration: that verifies the chain of
// holder, hook, and provider, so the provider is then its grandparent.
type claudeRelayFixture struct {
	owner   *claudeIdleOwnOwner
	handoff claudeRelayHandoff
	store   *messagestore.Store
	target  claudeCoordinationTarget
	route   coremetadata.AgentRouteRef
	// frames receives each provider frame's second line, the message.
	frames chan string
	host   *localipc.Listener
	// lease and coordination are the holder's own sockets.
	lease, coordination *localipc.Listener
}

func newClaudeRelayFixture(t *testing.T, chain ...bool) *claudeRelayFixture {
	t.Helper()
	root := shortTempDomain(t)
	process := func(pid int) (coremetadata.ProcessIdentity, int) {
		identity, parent, err := localipc.Process(pid)
		if err != nil {
			t.Fatalf("process %d: %v", pid, err)
		}
		return identity, parent
	}
	self, parentPID := process(os.Getpid())
	hook, providerPID := process(parentPID)
	provider := self
	if len(chain) == 1 && chain[0] {
		provider, _ = process(providerPID)
	}
	reg, activation := hostLostFixture(t)
	binding := activation.Binding
	pane, _ := reg.Pane(binding.PaneUID)
	pane.Status.Activation.Process.Child, pane.Status.Activation.Process.HostProcess = provider, self
	stateDir := filepath.Join(root, "state")
	path := intmetadata.PathFor(stateDir)
	if _, _, err := intmetadata.NewStore(path).UpdateConvergent(func(r *coremetadata.Registry) error { *r = reg.Clone(); return nil }); err != nil {
		t.Fatal(err)
	}
	listen := func(name string) *localipc.Listener {
		listener, err := localipc.Listen(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = listener.Close() })
		return listener
	}
	host, inbox := listen("host.sock"), listen("provider.sock")
	proof := claudeProcessProof{Binding: processhost.Binding{Host: binding.HostInstanceID, Project: binding.ProjectUID, Window: binding.WindowUID,
		Agent: binding.AgentUID, Pane: binding.PaneUID, Generation: binding.Generation, Operation: binding.OperationID},
		Socket: host.Path, HostSocket: host.Identity(), Process: provider, HostProcess: self, Session: "session"}
	registration := coremetadata.ClaudeRegistration{Authority: coremetadata.ClaudeAuthorityRef{SessionID: "session", Process: provider,
		LeaseProcess: self, RegistrationGeneration: "registered"}}
	ready := registration
	ready.Ready = true
	f := &claudeRelayFixture{owner: &claudeIdleOwnOwner{proof: proof, registration: &ready, generation: "registered"}, host: host,
		store: messagestore.NewStore(stateDir), frames: make(chan string, 16)}
	go f.owner.serve(host)
	go f.receive(inbox)
	inspect := func(path string) claudeSocketIdentity {
		identity, err := claudeadapter.InspectSocket(path)
		if err != nil {
			t.Fatal(err)
		}
		return identity
	}
	f.target = claudeCoordinationTarget{AgentUID: binding.AgentUID, PaneUID: binding.PaneUID, Generation: binding.Generation,
		Provider: aiModeClaude, Authority: registration.Authority}
	leases := filepath.Join(root, "leases")
	if err := os.Mkdir(leases, 0o700); err != nil {
		t.Fatal(err)
	}
	lease, coordination := listen("leases/lease.sock"), listen("coordination.sock")
	f.lease, f.coordination = lease, coordination
	f.handoff = claudeRelayHandoff{Version: claudeRelayVersion,
		Bootstrap: claudeEndpointBootstrap{RegistryPath: path, AgentUID: binding.AgentUID, PaneUID: binding.PaneUID, Generation: binding.Generation,
			Registration: registration, HookProcess: hook, Socket: inbox.Path, Token: "fixture-token", ProcessProof: &proof},
		LeasePath: lease.Path, LeaseIdentity: inspect(lease.Path),
		CoordinationPath: coordination.Path, CoordinationIdentity: coordination.Identity(), ProviderIdentity: inspect(inbox.Path)}
	route, reason := processClaudeRouteResolver(path, proof)(mustLoadClaudeIdleOwn(t, path), binding.AgentUID)
	if reason != "" {
		t.Fatal(reason)
	}
	f.route = route
	return f
}

// receive reads provider frames. The peer that wrote one is the worker, which
// need not be the registered process.
func (f *claudeRelayFixture) receive(inbox *localipc.Listener) {
	for {
		conn, err := inbox.Unix.AcceptUnix()
		if err != nil {
			return
		}
		data, _ := io.ReadAll(conn)
		_ = conn.Close()
		if lines := strings.Split(strings.TrimSpace(string(data)), "\n"); len(lines) == 2 {
			f.frames <- lines[1]
		}
	}
}

func (f *claudeRelayFixture) data(t *testing.T) string {
	t.Helper()
	data, err := json.Marshal(f.handoff)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// submit is the coordination request for one operator message, which the store
// has accepted as a sender leaves it.
func (f *claudeRelayFixture) submit(t *testing.T, ref string) string {
	t.Helper()
	envelope := operatorDialogueEnvelope(ref, time.Now().UTC().Add(time.Minute))
	envelope.Target, envelope.BrokerEnvelope.Target = f.target, publicMessageRoute(f.route)
	if _, _, err := f.store.PutAccepted(*envelope.BrokerEnvelope, "claude-coordination"); err != nil {
		t.Fatal(err)
	}
	return f.request(t, claudeCoordinationRequest{Operation: "submit", Envelope: &envelope})
}

func (f *claudeRelayFixture) request(t *testing.T, request claudeCoordinationRequest) string {
	t.Helper()
	request.Version, request.Target = claudeCoordinationVersion, f.target
	data, err := localipc.MarshalJSON(request)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// claudeRelayHolder is the holder's end of one worker. It keeps what the small
// program keeps: the state, the marks, and the undo of each reservation.
type claudeRelayHolder struct {
	t        *testing.T
	provider coremetadata.ProcessIdentity
	in       *io.PipeWriter
	out      *io.PipeReader
	frames   *bufio.Reader
	ended    chan error
	seen     []string
	state    string
	marks    []string
	took     []claudeRelayFrame
	undo     map[string]string
	// stop, when set, names the frame at which the worker is cut off, before
	// that frame is answered.
	stop string
}

func (f *claudeRelayFixture) worker(t *testing.T, state string, unknown []string, stop string) *claudeRelayHolder {
	t.Helper()
	inRead, inWrite := io.Pipe()
	outRead, outWrite := io.Pipe()
	h := &claudeRelayHolder{t: t, provider: f.handoff.Bootstrap.ProcessProof.Process, in: inWrite, out: outRead, frames: bufio.NewReader(outRead), ended: make(chan error, 1),
		state: state, undo: map[string]string{}, stop: stop}
	go func() {
		// A worker that exits leaves the goroutine which could not write.
		h.ended <- serveClaudeRelay(inRead, outWrite, os.Getpid(), nil, func(int) { runtime.Goexit() })
		_ = outWrite.Close()
	}()
	t.Cleanup(h.cut)
	h.send(claudeRelayFrame{T: "init", Data: f.data(t), State: state, Unknown: unknown})
	if stop == "ready" {
		return h
	}
	if frame := h.next(); frame.T != "ready" {
		t.Fatalf("first frame = %+v", frame)
	}
	return h
}

func (h *claudeRelayHolder) cut() { _ = h.in.Close(); _ = h.out.Close() }

func (h *claudeRelayHolder) send(frame claudeRelayFrame) {
	h.t.Helper()
	data, err := json.Marshal(frame)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.in.Write(append(data, '\n')); err != nil {
		h.t.Fatal(err)
	}
}

func (h *claudeRelayHolder) next() claudeRelayFrame {
	h.t.Helper()
	var frame claudeRelayFrame
	line, err := h.frames.ReadBytes('\n')
	if err != nil || json.Unmarshal(line, &frame) != nil {
		h.t.Fatalf("worker frame %q: %v", line, err)
	}
	if frame.T == "took" {
		h.took = append(h.took, frame)
		return h.next()
	}
	return frame
}

// exchange relays one request until its response, and reports false when it cut
// the worker off first. The host admits every input.
func (h *claudeRelayHolder) exchange(request string) (claudeCoordinationResponse, bool) {
	h.t.Helper()
	self, parent, err := localipc.Process(os.Getpid())
	if err != nil {
		h.t.Fatal(err)
	}
	h.send(claudeRelayFrame{T: "req", ID: 1, Data: request, Peer: &self, Parent: parent})
	for {
		frame := h.next()
		name := frame.T
		var input claudeProcessCheck
		if frame.T == "host" {
			if json.Unmarshal([]byte(frame.Data), &input) != nil || input.Input == nil {
				h.t.Fatalf("host frame %q", frame.Data)
			}
			name += " " + input.Input.Phase
		}
		h.seen = append(h.seen, name)
		switch frame.T {
		case "mark":
			h.marks = append(h.marks, frame.Data)
		case "undo", "host":
			if h.undo[frame.Ref] = frame.Undo; frame.Undo == "" {
				delete(h.undo, frame.Ref)
			}
		}
		if name == h.stop {
			h.cut()
			return claudeCoordinationResponse{}, false
		}
		switch frame.T {
		case "host":
			answer, err := localipc.MarshalJSON(claudeProcessCheckResult{Process: h.provider, Binding: input.Binding, Valid: true, Admitted: true})
			if err != nil {
				h.t.Fatal(err)
			}
			h.send(claudeRelayFrame{T: "host", ID: frame.ID, Data: string(answer)})
		case "resp":
			h.state, h.marks = frame.State, nil
			var response claudeCoordinationResponse
			if err := json.Unmarshal([]byte(frame.Data), &response); err != nil {
				h.t.Fatalf("response %q: %v", frame.Data, err)
			}
			return response, true
		}
	}
}

func (f *claudeRelayFixture) wrote(t *testing.T) []string {
	t.Helper()
	var got []string
	for {
		select {
		case frame := <-f.frames:
			got = append(got, frame)
		case <-time.After(100 * time.Millisecond):
			return got
		}
	}
}

// A worker delivers through the holder, and the next one answers for that
// message from the state alone.
func TestClaudeRelayWorkerDeliversOnceAcrossWorkers(t *testing.T) {
	t.Parallel()
	f := newClaudeRelayFixture(t)
	request := f.submit(t, "message-relayed")
	first := f.worker(t, "", nil, "")
	got, _ := first.exchange(request)
	if got.Delivery.State != agentdelivery.StateDelivered {
		t.Fatalf("delivery = %+v", got.Delivery)
	}
	if want := []string{"host reserve-before-handoff", "mark", "undo", "host finish", "resp"}; !slices.Equal(first.seen, want) {
		t.Fatalf("frames = %q, want %q", first.seen, want)
	}
	if len(first.took) != 1 || first.took[0].ID != 1 || first.took[0].Data != "submit:message-relayed" || first.took[0].Ref != "message-relayed" {
		t.Fatalf("the worker took %+v", first.took)
	}
	if len(first.undo) != 0 {
		t.Fatalf("a finished message kept an undo: %q", first.undo)
	}
	if frames := f.wrote(t); len(frames) != 1 || !strings.Contains(frames[0], "message-relayed") {
		t.Fatalf("provider frames = %q", frames)
	}
	if strings.Contains(first.state, "fixture-token") || strings.Contains(first.state, "payload") {
		t.Fatalf("state holds more than outcomes: %s", first.state)
	}
	first.cut()

	second := f.worker(t, first.state, nil, "")
	if again, _ := second.exchange(request); again.Delivery != got.Delivery {
		t.Fatalf("next worker = %+v, want %+v", again.Delivery, got.Delivery)
	}
	if status, _ := second.exchange(f.request(t, claudeCoordinationRequest{Operation: "status", MessageRef: "message-relayed"})); status.Delivery != got.Delivery {
		t.Fatalf("status = %+v, want %+v", status.Delivery, got.Delivery)
	}
	if frames := f.wrote(t); len(frames) != 0 {
		t.Fatalf("a settled message was written again: %q", frames)
	}
}

// Wherever a worker is cut off, its message reaches the provider at most once,
// a sender is never told a delivery that did not happen, the reservation it
// held can be ended, and the next worker serves on.
func TestClaudeRelayWorkerCutOffNeverWritesTwice(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		at      string
		marked  bool
		written []int
		undo    string // "", or whether the host must hear an uncertain write
	}{
		{at: "host reserve-before-handoff", written: []int{0}, undo: `"Uncertain":false`},
		{at: "mark", marked: true, written: []int{0}, undo: `"Uncertain":false`},
		// It is told of the cut only at its next frame, after the write.
		{at: "undo", marked: true, written: []int{0, 1}, undo: `"Uncertain":true`},
		{at: "host finish", marked: true, written: []int{1}},
	} {
		t.Run(test.at, func(t *testing.T) {
			t.Parallel()
			f := newClaudeRelayFixture(t)
			request := f.submit(t, "message-cut")
			cut := f.worker(t, "", nil, test.at)
			if _, answered := cut.exchange(request); answered {
				t.Fatal("the cut worker answered")
			}
			<-cut.ended
			if frames := f.wrote(t); !slices.Contains(test.written, len(frames)) {
				t.Fatalf("provider frames = %q, want %d", frames, test.written)
			}
			if marked := slices.Equal(cut.marks, []string{"submit:message-cut"}); marked != test.marked {
				t.Fatalf("marks = %q", cut.marks)
			}
			if undo := cut.undo["message-cut"]; (undo == "") != (test.undo == "") || !strings.Contains(undo, test.undo) {
				t.Fatalf("undo = %q, want %q", undo, test.undo)
			}

			next := f.worker(t, cut.state, cut.marks, "")
			got, _ := next.exchange(request)
			if test.marked {
				if got.Delivery.State != agentdelivery.StateFailed || !got.Delivery.Ambiguous {
					t.Fatalf("an unknown outcome was answered %+v", got.Delivery)
				}
				if frames := f.wrote(t); len(frames) != 0 {
					t.Fatalf("an unknown outcome was written again: %q", frames)
				}
			} else if frames := f.wrote(t); got.Delivery.State != agentdelivery.StateDelivered || len(frames) != 1 {
				t.Fatalf("retry of an unwritten message = %+v, frames %q", got.Delivery, frames)
			}
			// The unknown mark now travels in the state.
			last := f.worker(t, next.state, nil, "")
			if again, _ := last.exchange(request); again.Delivery != got.Delivery {
				t.Fatalf("third worker = %+v, want %+v", again.Delivery, got.Delivery)
			}
			if other, _ := last.exchange(f.submit(t, "message-after")); other.Delivery.State != agentdelivery.StateDelivered {
				t.Fatalf("a new message = %+v", other.Delivery)
			}
			if frames := f.wrote(t); len(frames) != 1 || !strings.Contains(frames[0], "message-after") {
				t.Fatalf("provider frames = %q, want the new message", frames)
			}
		})
	}
}

// Only a proof ends a registration. A host that does not judge leaves it.
func TestClaudeRelayWorkerJudges(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		change   func(*claudeRelayFixture)
		verdict  string
		evidence diagnostics.ClaudeRegistrationEvidence
	}{
		{name: "unchanged", change: func(*claudeRelayFixture) {}, verdict: claudeRelayVerdictCurrent},
		{name: "lease socket gone", change: func(f *claudeRelayFixture) { _ = os.Remove(f.handoff.LeasePath) },
			verdict: claudeRelayVerdictEnded, evidence: diagnostics.ClaudeRegistrationEvidenceLeaseSocket},
		{name: "registration replaced", change: func(f *claudeRelayFixture) { f.owner.replaceRegistration() },
			verdict: claudeRelayVerdictEnded, evidence: diagnostics.ClaudeRegistrationEvidenceRegistryRoute},
		{name: "host does not answer", change: func(f *claudeRelayFixture) { _ = f.host.Unix.Close() },
			verdict: claudeRelayVerdictUnknown},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			f := newClaudeRelayFixture(t)
			f.host.Unix.SetUnlinkOnClose(false)
			running := f.worker(t, "", nil, "")
			running.send(claudeRelayFrame{T: "judge"})
			if got := running.next(); got.T != "verdict" || got.Verdict != claudeRelayVerdictCurrent {
				t.Fatalf("before the change = %+v", got)
			}
			test.change(f)
			// A worker that saw the registration current, and one that did not.
			workers := []*claudeRelayHolder{running}
			if test.verdict != claudeRelayVerdictUnknown {
				workers = append(workers, f.worker(t, "", nil, ""))
			}
			for _, h := range workers {
				h.send(claudeRelayFrame{T: "judge"})
				if got := h.next(); got.T != "verdict" || got.Verdict != test.verdict || got.Evidence != test.evidence {
					t.Fatalf("verdict = %+v, want %s %s", got, test.verdict, test.evidence)
				}
			}
			if test.verdict != claudeRelayVerdictCurrent {
				if got, _ := running.exchange(f.submit(t, "message-late")); got.Kind != "stale" {
					t.Fatalf("a registration that is not current answered %+v", got)
				}
			}
		})
	}
}

// A worker that cannot read the registration takes no request, so that the next
// one can deliver it once the registration is readable again.
func TestClaudeRelayWorkerEndsWhenItCannotJudge(t *testing.T) {
	t.Parallel()
	f := newClaudeRelayFixture(t)
	path := f.handoff.Bootstrap.RegistryPath
	registry, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	unread := f.worker(t, "", nil, "ready")
	if data, err := io.ReadAll(unread.frames); err != nil || len(data) != 0 || <-unread.ended == nil {
		t.Fatalf("a worker that cannot judge said %q, %v", data, err)
	}
	if err := os.WriteFile(path, registry, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.worker(t, "", nil, "").exchange(f.submit(t, "message-1")); got.Kind != "delivered" {
		t.Fatalf("after the registry is readable again = %+v", got)
	}
}

// What ended the registration here is told at once, also while the host hangs:
// the holder does not wait long for a worker.
func TestClaudeRelayWorkerTellsALocalProofWithoutTheHost(t *testing.T) {
	t.Parallel()
	f := newClaudeRelayFixture(t)
	f.owner.mu.Lock()
	defer f.owner.mu.Unlock()
	if err := os.Remove(f.handoff.LeasePath); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	h := f.worker(t, "", nil, "")
	h.send(claudeRelayFrame{T: "judge"})
	if got := h.next(); got.Verdict != claudeRelayVerdictEnded || got.Evidence != diagnostics.ClaudeRegistrationEvidenceLeaseSocket {
		t.Fatalf("verdict = %+v", got)
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("the verdict took %s", took)
	}
}

// A hand-off serves and ends only the process it was made for.
func TestClaudeRelayRefusesAnotherHandoff(t *testing.T) {
	t.Parallel()
	f := newClaudeRelayFixture(t)
	valid := f.handoff
	for name, change := range map[string]func(*claudeRelayHandoff){
		"another version":     func(h *claudeRelayHandoff) { h.Version++ },
		"another process":     func(h *claudeRelayHandoff) { h.Bootstrap.Registration.Authority.LeaseProcess.Start = "other" },
		"no process host":     func(h *claudeRelayHandoff) { h.Bootstrap.ProcessProof = nil },
		"reply tool":          func(h *claudeRelayHandoff) { h.Bootstrap.ReplyTool = &claudeReplyToolPolicy{} },
		"no token":            func(h *claudeRelayHandoff) { h.Bootstrap.Token = "" },
		"a relative registry": func(h *claudeRelayHandoff) { h.Bootstrap.RegistryPath = "metadata/registry.json" },
	} {
		f.handoff = valid
		change(&f.handoff)
		init, err := json.Marshal(claudeRelayFrame{T: "init", Data: f.data(t)})
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		if err := serveClaudeRelay(strings.NewReader(string(init)+"\n"), &out, os.Getpid(), nil, func(int) { t.Error("exit") }); err == nil || out.Len() != 0 {
			t.Errorf("%s: err=%v out=%q", name, err, out.String())
		}
		end, err := json.Marshal(claudeRelayEnd{Handoff: f.data(t)})
		if err != nil {
			t.Fatal(err)
		}
		if err := finalizeClaudeRelay(strings.NewReader(string(end)), os.Getpid(), nil); err == nil {
			t.Errorf("%s: finalize accepted it", name)
		}
	}
	if _, err := os.Lstat(valid.LeasePath); err != nil {
		t.Fatalf("a refused finalize removed the lease: %v", err)
	}
	if text := valid.String() + valid.GoString(); strings.Contains(text, "fixture-token") {
		t.Fatal("the hand-off prints its token")
	}
}

// Finalize clears the registration and removes what the helper left, also when
// the lease's own permissions are what ended it.
func TestClaudeRelayFinalizeEndsTheRegistration(t *testing.T) {
	t.Parallel()
	for name, mode := range map[string]os.FileMode{"as bound": 0o600, "opened to others": 0o640} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			testClaudeRelayFinalize(t, mode)
		})
	}
}

func testClaudeRelayFinalize(t *testing.T, mode os.FileMode) {
	f := newClaudeRelayFixture(t, true)
	if err := os.Chmod(f.handoff.LeasePath, mode); err != nil {
		t.Fatal(err)
	}
	receipt := f.handoff.LeasePath + ".json"
	if err := writeClaudeLeaseOwner(receipt, f.handoff.Bootstrap, f.handoff.CoordinationIdentity); err != nil {
		t.Fatal(err)
	}
	end, err := json.Marshal(claudeRelayEnd{Handoff: f.data(t), Evidence: diagnostics.ClaudeRegistrationEvidenceProviderProcess})
	if err != nil {
		t.Fatal(err)
	}
	if err := finalizeClaudeRelay(strings.NewReader(string(end)), os.Getpid(), nil); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{f.handoff.LeasePath, receipt, f.handoff.CoordinationPath, filepath.Dir(f.handoff.LeasePath)} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s remains: %v", path, err)
		}
	}
	f.owner.mu.Lock()
	defer f.owner.mu.Unlock()
	if f.owner.registration != nil {
		t.Fatalf("registration remains: %+v", f.owner.registration)
	}
}

// The next worker answers a message an earlier one delivered from the durable
// store, and keeps every reply reservation.
func TestClaudeRelayStateKeepsReplies(t *testing.T) {
	_, store, original, route, durable := compactedHelperFixture(t)
	relay := func(from *claudeCoordinationHub, unknown ...string) *claudeCoordinationHub {
		t.Helper()
		from.mu.Lock()
		data, err := json.Marshal(from.saveLocked())
		from.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), original.Payload) {
			t.Fatalf("state holds the message: %s", data)
		}
		var state claudeRelayState
		if err := json.Unmarshal(data, &state); err != nil {
			t.Fatal(err)
		}
		next := newClaudeCoordinationHub()
		next.restore(state, unknown)
		return next
	}
	// pushed is a hub which itself delivered the original.
	pushed := func() *claudeCoordinationHub {
		hub := newClaudeCoordinationHub()
		hub.messages[original.MessageRef] = &claudeCoordinationMessage{
			envelope: claudeCoordinationEnvelope{MessageRef: original.MessageRef, Deadline: original.Deadline, BrokerEnvelope: &original},
			delivery: agentdelivery.Delivery{MessageRef: original.MessageRef, State: agentdelivery.StateDelivered}}
		return hub
	}
	reply := explicitTestReply(original, "answer")
	for name, from := range map[string]func() *claudeCoordinationHub{"pushed": pushed, "stored": newClaudeCoordinationHub} {
		// A lost commit stays reserved, in this worker and in the next two.
		ambiguous := &ambiguousCommitBroker{durableReplyTestBroker: durable}
		hub := from()
		for i := range 3 {
			got := hub.commitExplicitReply(reply, route, ambiguous)
			if got.Kind != "reply-refused" || got.Reason != "broker-reply-outcome-unknown" || got.ReplyRef != reply.MessageRef || ambiguous.commits != 1 {
				t.Fatalf("%s worker %d: %+v commits=%d", name, i, got, ambiguous.commits)
			}
			hub = relay(hub)
		}
		// So does one whose worker ended before it could answer.
		hub = relay(from(), claudeRelayReplyMark+original.MessageRef)
		for i := range 2 {
			if got := hub.commitExplicitReply(reply, route, durable); got.Kind != "reply-refused" || got.Reason != "broker-reply-outcome-unknown" {
				t.Fatalf("%s mark %d: %+v", name, i, got)
			}
			hub = relay(hub)
		}
	}
	if _, found, err := store.Reply(original.MessageRef); err != nil || found {
		t.Fatalf("a reserved reply was stored: found=%t err=%v", found, err)
	}
	if got := relay(pushed()).commitExplicitReply(reply, route, durable); got.Kind != "reply-accepted" || !got.ReplyCreated {
		t.Fatalf("the next worker refused the reply: %+v", got)
	}
}

// The state keeps nothing past its deadline.
func TestClaudeRelayStateForgetsExpired(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_000, 0).UTC()
	hub := newClaudeCoordinationHub()
	hub.now = func() time.Time { return now }
	hub.restore(claudeRelayState{
		Messages: map[string]claudeRelayMessage{"old": {claudeRelayReply: claudeRelayReply{Deadline: now}}, "new": {claudeRelayReply: claudeRelayReply{Deadline: now.Add(time.Second)}}},
		Replies:  map[string]claudeRelayReply{"old-reply": {Deadline: now, Reserved: true}, "new-reply": {Deadline: now.Add(time.Second), Reserved: true}},
	}, []string{"submit:lost", "reply:lost-reply"})
	hub.mu.Lock()
	defer hub.mu.Unlock()
	state := hub.saveLocked()
	if len(state.Messages) != 2 || len(state.Replies) != 2 || state.Messages["new"].Deadline.IsZero() || !state.Messages["lost"].Delivery.Ambiguous ||
		!state.Replies["new-reply"].Reserved || !state.Replies["lost-reply"].Reserved {
		t.Fatalf("state = %+v", state)
	}
	now = now.Add(coremessage.MaxTTL)
	if state = hub.saveLocked(); len(state.Messages)+len(state.Replies) != 0 {
		t.Fatalf("expired state = %+v", state)
	}
}
