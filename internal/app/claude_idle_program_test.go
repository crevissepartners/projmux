package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/agentdelivery"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/testutil/execfile"
)

const (
	// claudeIdleHelperTestEnv names a built projmux-idle-helper. With it, every
	// process fixture's helper hands over to that program, so the tests of the
	// ordinary helper run against it as well.
	claudeIdleHelperTestEnv = "PROJMUX_TEST_IDLE_HELPER"
	// claudeIdleWorkerStopEnv names a file with the frame at which the next
	// worker that sends it ends. The worker removes the file.
	claudeIdleWorkerStopEnv = "PMX_TEST_IDLE_WORKER_STOP"
)

// installClaudeIdleHelperFixture returns what the fixture's children need in
// their environment to find the setting.
func installClaudeIdleHelperFixture(t *testing.T, root string) []string {
	t.Helper()
	program := os.Getenv(claudeIdleHelperTestEnv)
	if program == "" {
		return nil
	}
	raw, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	if err := execfile.WriteProgram(filepath.Join(root, claudeIdleHelperProgram), raw, 0o700); err != nil {
		t.Fatal(err)
	}
	paths, err := config.Homes{HomeDir: root, ConfigHome: filepath.Join(root, ".config")}.Paths()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.ExperimentalClaudeIdleHelperFile(), []byte("on\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{"XDG_CONFIG_HOME=" + filepath.Join(root, ".config")}
}

func runClaudeEndpointWorkerFixture() error {
	stop := os.Getenv(claudeIdleWorkerStopEnv)
	if stop == "" {
		return runClaudeEndpointWorker(nil, nil)
	}
	return serveClaudeRelay(os.Stdin, claudeRelayStopWriter{os.Stdout, stop}, os.Getppid(), nil, os.Exit)
}

// claudeRelayStopWriter ends the process right after it sent one frame. It
// removes the file before: once the frame is out, the test may already look for
// the file, or write it for the next worker.
type claudeRelayStopWriter struct {
	out  io.Writer
	stop string
}

func (w claudeRelayStopWriter) Write(line []byte) (int, error) {
	at, readErr := os.ReadFile(w.stop)
	ends := readErr == nil && string(at) == claudeRelayFrameName(line) && os.Remove(w.stop) == nil
	n, err := w.out.Write(line)
	if ends {
		os.Exit(9)
	}
	return n, err
}

func claudeRelayFrameName(line []byte) string {
	var frame claudeRelayFrame
	var input claudeProcessCheck
	if json.Unmarshal(line, &frame) == nil && frame.T == "host" && json.Unmarshal([]byte(frame.Data), &input) == nil && input.Input != nil {
		return frame.T + " " + input.Input.Phase
	}
	return frame.T
}

// claudeIdleProgramFixture is one registered Agent whose sockets the program holds.
type claudeIdleProgramFixture struct {
	*processClaudeFixture
	route  coremetadata.AgentRouteRef
	target claudeCoordinationTarget
	store  *messagestore.Store
	holder int
}

func newClaudeIdleProgramFixture(t *testing.T) *claudeIdleProgramFixture {
	t.Helper()
	return newClaudeIdleProgramFixtureFor(t, func() *processClaudeFixture { return newProcessClaudeFixture(t, nil) })
}

func newClaudeIdleProgramFixtureFor(t *testing.T, process func() *processClaudeFixture) *claudeIdleProgramFixture {
	t.Helper()
	if os.Getenv(claudeIdleHelperTestEnv) == "" {
		t.Skipf("%s names no built idle helper", claudeIdleHelperTestEnv)
	}
	f := &claudeIdleProgramFixture{processClaudeFixture: process()}
	proof := f.proof(t)
	registry, err := f.processClaudeFixture.store.LoadDegradedReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	route, reason := processClaudeRouteResolver(f.path, proof)(registry, f.binding.Agent)
	if reason != "" {
		t.Fatal(reason)
	}
	target, ok := claudeadapter.TargetForRoute(route)
	if !ok {
		t.Fatal("exact coordination target unavailable")
	}
	f.route, f.target, f.holder = route, target, target.Authority.LeaseProcess.PID
	f.store = messagestore.NewStore(filepath.Dir(filepath.Dir(f.path)))
	want := filepath.Join(f.root, claudeIdleHelperProgram)
	f.eventually(t, "the program to take over", func() bool {
		image, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", f.holder))
		return err == nil && image == want
	})
	if got, _, err := localipc.Process(f.holder); err != nil || got != target.Authority.LeaseProcess {
		t.Fatalf("the program is %+v, %v; registered %+v", got, err, target.Authority.LeaseProcess)
	}
	return f
}

func (f *claudeIdleProgramFixture) eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}
	}
}

func (f *claudeIdleProgramFixture) workers() string {
	children, _ := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", f.holder, f.holder))
	return strings.TrimSpace(string(children))
}

func (f *claudeIdleProgramFixture) call(request claudeCoordinationRequest) (claudeCoordinationResponse, error) {
	request.Version, request.Target = claudeCoordinationVersion, f.target
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return requestClaudeCoordination(ctx, f.path, f.route, request)
}

func (f *claudeIdleProgramFixture) message(t *testing.T, ref string, source ...coremessage.Route) claudeCoordinationRequest {
	t.Helper()
	envelope := dialogueForRoute(ref, f.route, time.Now().UTC())
	envelope.BrokerEnvelope.Source = append(source, publicMessageRoute(f.route))[0]
	if _, _, err := f.store.PutAccepted(*envelope.BrokerEnvelope, "claude-coordination"); err != nil {
		t.Fatal(err)
	}
	return claudeCoordinationRequest{Operation: "submit", Envelope: &envelope}
}

// written counts how often the provider read this message.
func (f *claudeIdleProgramFixture) written(ref string) int {
	events, _, _ := f.handle.Events(f.binding, 0)
	count := 0
	for _, event := range events {
		if bytes.Contains(event.Raw, []byte(`"message_echo"`)) && bytes.Contains(event.Raw, []byte(ref)) {
			count++
		}
	}
	return count
}

// settle answers the questions that the fixture's provider asks, one for each
// message, until its turn ends.
func (f *claudeIdleProgramFixture) settle(t *testing.T) {
	t.Helper()
	f.eventually(t, "the turn to end", func() bool {
		if err := f.control.sync(context.Background()); err != nil {
			t.Fatal(err)
		}
		questions, err := f.control.questions.List(f.binding.Agent)
		if err != nil {
			t.Fatal(err)
		}
		for _, question := range questions {
			_, _ = f.control.questions.Answer(question.ID, f.binding.Agent, map[string]string{"Color?": "blue"})
		}
		s, err := f.handle.Observe(f.binding)
		if err != nil {
			t.Fatal(err)
		}
		return s.Turn == "" && s.MessageReservation == ""
	})
}

// An idle registration costs no projmux process. Each message starts one, which
// delivers it once and then leaves.
func TestClaudeIdleProgramDeliversOnceAndRests(t *testing.T) {
	f := newClaudeIdleProgramFixture(t)
	if response, err := f.call(claudeCoordinationRequest{Operation: "probe"}); err != nil || response.Kind != "ready" {
		t.Fatalf("probe = %+v, %v", response, err)
	}
	if response, err := f.call(claudeCoordinationRequest{Operation: "eligibility"}); err != nil || response.Kind != "qualified" {
		t.Fatalf("eligibility = %+v, %v", response, err)
	}
	if !probeClaudeRegistrationLease(f.path, f.route) {
		t.Fatal("the lease is not ready")
	}
	if workers := f.workers(); workers != "" {
		t.Fatalf("a check started a worker: %s", workers)
	}
	// Its asker may still look its peer up, so the answered connection is held.
	asked := servedLease{path: claudeadapter.LeaseSocket(f.path, f.route.PaneUID, f.route.Generation, f.target.Authority.RegistrationGeneration)}
	held, next := asked.ask(t), asked.ask(t)
	assertHeld(t, held)
	assertHeld(t, next)
	assertHelperClosed(t, held)
	for i := range 3 {
		ref := fmt.Sprintf("message-idle-program-%d", i)
		request := f.message(t, ref)
		response, err := f.call(request)
		if err != nil || response.Delivery.State != agentdelivery.StateDelivered {
			t.Fatalf("%s = %+v, %v", ref, response, err)
		}
		f.settle(t)
		f.eventually(t, "the worker to leave", func() bool { return f.workers() == "" })
		// The next worker knows the message from the state alone.
		if response, err = f.call(request); err != nil || response.Delivery.State != agentdelivery.StateDelivered {
			t.Fatalf("%s again = %+v, %v", ref, response, err)
		}
		if got := f.written(ref); got != 1 {
			t.Fatalf("%s was written %d times", ref, got)
		}
	}
}

// Wherever a worker ends, the message is not written again, the caller is not
// told that it was not written when it may have been, and the next message
// passes.
func TestClaudeIdleProgramOutlivesItsWorker(t *testing.T) {
	stop := filepath.Join(t.TempDir(), "stop")
	t.Setenv(claudeIdleWorkerStopEnv, stop)
	f := newClaudeIdleProgramFixture(t)
	for i, test := range []struct {
		frame   string
		unknown bool
		written int
		retry   bool
		// next says that the next worker may deliver the message at once.
		next bool
	}{
		// The program refuses a request which it gave to this worker. When it
		// reads the frame and the worker's end together, it gave nothing, and
		// the next worker gets the request.
		{frame: "ready", retry: true, next: true},
		// Its reservation is ended as unwritten, so the message may come again.
		{frame: "host reserve-before-handoff", retry: true},
		{frame: "mark", unknown: true},
		{frame: "host finish", unknown: true, written: 1},
		{frame: "resp", written: 1},
	} {
		ref := fmt.Sprintf("message-idle-stop-%d", i)
		request := f.message(t, ref)
		if err := os.WriteFile(stop, []byte(test.frame), 0o600); err != nil {
			t.Fatal(err)
		}
		response, err := f.call(request)
		delivered := err == nil && response.Delivery.State == agentdelivery.StateDelivered
		switch {
		case test.unknown:
			var callErr claudeCoordinationCallError
			if !errors.As(err, &callErr) || !callErr.PossiblyDispatched {
				t.Errorf("%s: %+v, %v; want an unknown outcome", test.frame, response, err)
			}
		case test.written == 1:
			if !delivered {
				t.Errorf("%s: %+v, %v; want delivered", test.frame, response, err)
			}
		case test.next && delivered:
		default:
			if err != nil || response.Kind != "refused" || !response.Unjudged {
				t.Errorf("%s: %+v, %v; want refused and unjudged", test.frame, response, err)
			}
		}
		if _, err := os.Lstat(stop); err == nil {
			t.Fatalf("%s: no worker ended there", test.frame)
		}
		if test.written == 1 || delivered {
			f.settle(t)
			if got := f.written(ref); got != 1 {
				t.Errorf("%s: written %d times before it came again, want 1", test.frame, got)
			}
		}
		again, err := f.call(request)
		if err != nil {
			t.Fatalf("%s: again: %v", test.frame, err)
		}
		wantWritten := test.written
		if test.retry {
			if wantWritten = 1; again.Delivery.State != agentdelivery.StateDelivered {
				t.Fatalf("%s: again = %+v, want delivered", test.frame, again)
			}
			f.settle(t)
		}
		if test.unknown && (again.Delivery.State != agentdelivery.StateFailed || !again.Delivery.Ambiguous) {
			t.Errorf("%s: again = %+v, want the unknown outcome", test.frame, again)
		}
		if got := f.written(ref); got != wantWritten {
			t.Errorf("%s: written %d times, want %d", test.frame, got, wantWritten)
		}
		next := ref + "-next"
		if response, err := f.call(f.message(t, next)); err != nil || response.Delivery.State != agentdelivery.StateDelivered {
			t.Fatalf("%s: the next message = %+v, %v", test.frame, response, err)
		}
		f.settle(t)
		if got := f.written(next); got != 1 {
			t.Errorf("%s: the next message was written %d times", test.frame, got)
		}
	}
}

// A reply whose worker ended as it stored it is not tried again: nobody knows
// whether it was.
func TestClaudeIdleProgramKeepsAReplyItsWorkerLost(t *testing.T) {
	stop := filepath.Join(t.TempDir(), "stop")
	t.Setenv(claudeIdleWorkerStopEnv, stop)
	replier := newClaudeIdleProgramFixtureFor(t, func() *processClaudeFixture { return newProcessClaudeFixture(t, processClaudeReplyProvider) })
	sender := newClaudeIdleProgramFixtureFor(t, func() *processClaudeFixture { return newProcessClaudeFixtureAt(t, nil, replier.path) })
	const original = "message-idle-original"
	request := replier.message(t, original, publicMessageRoute(sender.route))
	if response, err := replier.call(request); err != nil || response.Delivery.State != agentdelivery.StateDelivered {
		t.Fatalf("the original = %+v, %v", response, err)
	}
	replier.settle(t)
	argv, err := json.Marshal([]string{replier.path, "uid:" + sender.binding.Agent, "--source", "uid:" + replier.binding.Agent,
		"--reply-to", original, "--message-ref", "reply-idle", "--", "the answer"})
	if err != nil {
		t.Fatal(err)
	}
	reply := func(turn string) string {
		t.Helper()
		path := filepath.Join(replier.root, "reply-result")
		_ = os.Remove(path)
		replier.turn(t, turn, "send-reply "+string(argv))
		var result struct {
			Exit   int    `json:"exit"`
			Output string `json:"output"`
		}
		replier.eventually(t, "the reply to end", func() bool {
			raw, err := os.ReadFile(path)
			return err == nil && json.Unmarshal(raw, &result) == nil
		})
		replier.settle(t)
		if result.Exit == 0 {
			t.Fatalf("%s: the reply passed: %s", turn, result.Output)
		}
		return result.Output
	}
	if err := os.WriteFile(stop, []byte("mark"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := reply("reply-lost")
	if _, err := os.Lstat(stop); err == nil {
		t.Fatalf("no worker ended at the reply: %s", first)
	}
	if again := reply("reply-again"); !strings.Contains(again, "broker-reply-outcome-unknown") {
		t.Errorf("again = %s, want the unknown outcome", again)
	}
	if _, found, err := replier.store.Reply(original); err != nil || found {
		t.Errorf("the reply was stored after all: found=%t err=%v", found, err)
	}
}

// Many callers at once are each answered for their own message, and none is
// written twice.
func TestClaudeIdleProgramAnswersManyAtOnce(t *testing.T) {
	f := newClaudeIdleProgramFixture(t)
	const callers = 24
	requests := make([]claudeCoordinationRequest, callers)
	for i := range requests {
		requests[i] = f.message(t, fmt.Sprintf("message-idle-many-%d-end", i))
	}
	type outcome struct {
		response claudeCoordinationResponse
		err      error
	}
	outcomes := make([]chan outcome, callers)
	for i, request := range requests {
		outcomes[i] = make(chan outcome, 1)
		go func() {
			response, err := f.call(request)
			outcomes[i] <- outcome{response, err}
		}()
	}
	delivered := 0
	for i, request := range requests {
		got := <-outcomes[i]
		if got.err != nil {
			t.Fatalf("caller %d: %v", i, got.err)
		}
		ref := request.Envelope.MessageRef
		if got.response.Delivery.State == agentdelivery.StateDelivered {
			delivered++
			f.eventually(t, ref, func() bool { return f.written(ref) == 1 })
		} else if got.response.Delivery.MessageRef != ref || f.written(ref) != 0 {
			t.Errorf("%s: %+v, written %d times", ref, got.response, f.written(ref))
		}
	}
	if delivered == 0 {
		t.Fatal("nothing was delivered")
	}
	f.settle(t)
}

// The end of the provider ends the program, the registration, and the sockets.
func TestClaudeIdleProgramEndsWithItsProvider(t *testing.T) {
	f := newClaudeIdleProgramFixture(t)
	lease := claudeadapter.LeaseSocket(f.path, f.route.PaneUID, f.route.Generation, f.target.Authority.RegistrationGeneration)
	if err := f.handle.Stop(f.binding); err != nil {
		t.Fatal(err)
	}
	// The program outlives its parent, the provider. A look at it while its
	// parent changes fails too, and proves no end.
	f.eventually(t, "the program to end", func() bool {
		now, _, err := localipc.Process(f.holder)
		return errors.Is(err, localipc.ErrProcessAbsent) || err == nil && now != f.target.Authority.LeaseProcess
	})
	if _, err := os.Lstat(lease); err == nil {
		t.Error("the lease socket is left")
	}
}

// A program whose projmux cannot judge the registration says so to a readiness
// asker, and is ready again once it can.
func TestClaudeIdleProgramSaysThatItCouldNotJudge(t *testing.T) {
	f := newClaudeIdleProgramFixture(t)
	registry, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("unix", claudeadapter.LeaseSocket(f.path, f.route.PaneUID, f.route.Generation, f.target.Authority.RegistrationGeneration))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(leaseTestWatch))
	var answer [1]byte
	if _, err := io.ReadFull(conn, answer[:]); err != nil || answer[0] != claudeadapter.LeaseUnjudged {
		t.Fatalf("answer = %v, %v; want unjudged", answer, err)
	}
	if err := os.WriteFile(f.path, registry, 0o600); err != nil {
		t.Fatal(err)
	}
	f.eventually(t, "the lease to be ready again", func() bool { return probeClaudeRegistrationLease(f.path, f.route) })
}
