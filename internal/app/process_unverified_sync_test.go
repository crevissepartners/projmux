package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// These tests run the product's owned Wait over a real supervisor and a
// scripted provider. A failure that proves nothing about the run keeps the
// provider and every question and approval it waits for; proof of another run
// stops it once.

// childProcessReads replaces codexChildProcess for one child pid.
var childProcessReads sync.Map // int -> childProcessRead

type childProcessRead func(int) (coremetadata.ProcessIdentity, int, error)

func init() {
	read := codexChildProcess
	codexChildProcess = func(pid int) (coremetadata.ProcessIdentity, int, error) {
		if fault, ok := childProcessReads.Load(pid); ok && calledFrom("(*codexProcessControl).syncControls") {
			return fault.(childProcessRead)(pid)
		}
		return read(pid)
	}
}

func calledFrom(name string) bool {
	pcs := make([]uintptr, 32)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	for {
		frame, more := frames.Next()
		if strings.HasSuffix(frame.Function, name) {
			return true
		}
		if !more {
			return false
		}
	}
}

// countedHandle is a real provider Handle with its Stop calls counted.
type countedHandle struct {
	processOwnedHandle
	stops atomic.Int32
}

func (h *countedHandle) Stop(b processhost.Binding) error {
	h.stops.Add(1)
	return h.processOwnedHandle.Stop(b)
}
func (h *countedHandle) Changed(b processhost.Binding) (<-chan struct{}, error) {
	return h.processOwnedHandle.(processChangeHandle).Changed(b)
}
func (h *countedHandle) CheckGeneration(ctx context.Context, b processhost.Binding) error {
	return h.processOwnedHandle.(processGenerationHandle).CheckGeneration(ctx, b)
}

type unverifiedRun struct {
	t         *testing.T
	root      string
	provider  string
	binding   processhost.Binding
	handle    *countedHandle
	result    *processAgentCreateResult
	control   processCreateControl
	approvals *agentapproval.Store
	questions *agentquestion.Store
	turn      func(prompt string)

	mu    sync.Mutex
	syncs int
}

// holdRequests is where a provider fixture, its hooks done, has yet to ask: it
// waits there while the file "hold" exists and says so with "held".
const holdRequests = `   while os.path.exists(os.path.join(os.environ['HOME'],'hold')):
    open(os.path.join(os.environ['HOME'],'held'),'w').close();__import__('time').sleep(0.005)
`

func newUnverifiedRun(t *testing.T, provider string) *unverifiedRun {
	t.Helper()
	r := &unverifiedRun{t: t, provider: provider}
	var path string
	var endpoint *codexProcessEndpoint
	var handle processOwnedHandle
	if provider == aiModeClaude {
		f := newProcessClaudeFixture(t, func(root, _ string) processhost.Command {
			// The provider keeps every answer it receives.
			text := mustPatchFixture(processClaudeProviderFixture, "   request_count+=1\n", holdRequests+"   request_count+=1\n")
			text = mustPatchFixture(text, "'wire_echo':frame})\n", `'wire_echo':frame})
  with open(os.path.join(os.environ['HOME'],'answered'),'a') as f:f.write(json.dumps(frame['response']['response'])+'\n')
`)
			return processhost.Command{Path: "python3", Args: []string{"-u", "-c", text}, Env: append(os.Environ(), "HOME="+root), Dir: root}
		})
		r.root, r.binding, path, handle = f.root, f.binding, f.path, f.handle
		r.turn = func(prompt string) { f.turn(t, "first", prompt) }
	} else {
		f := newProcessCodexFixture(t, func(root, _ string, env []string) processhost.Command {
			text := mustPatchFixture(processCodexProviderFixture, "   emit(a);emit(q);", holdRequests+"   emit(a);emit(q);")
			return processhost.Command{Path: "python3", Args: []string{"-u", "-c", text}, Env: env, Dir: root}
		})
		r.root, r.binding, path, handle, endpoint = f.root, f.endpoint.binding, f.path, f.endpoint.handle, f.endpoint
		r.turn = func(string) { f.turn(t, "first", "controls") }
	}
	// The product's own constructor builds the controls, with questions in
	// projmux's hands.
	state := filepath.Dir(filepath.Dir(path))
	paths := config.DefaultPaths(filepath.Join(r.root, "policy"), state)
	if err := config.SaveAgentQuestionAnsweringFile(paths.AgentQuestionAnsweringFile(), config.AgentQuestionAnsweringProjmux); err != nil {
		t.Fatal(err)
	}
	command := &createCommand{homeDir: func() (string, error) { return r.root, nil }, lookupEnv: func(key string) string {
		if key == "XDG_CONFIG_HOME" {
			return filepath.Dir(paths.ConfigDir)
		}
		return ""
	}}
	r.result = &processAgentCreateResult{Binding: r.binding, Handle: handle, Provider: provider, codexEndpoint: endpoint, registryPath: path}
	control, err := command.newProcessCreateControl(*r.result)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { processQuestionCallbacks.Delete(r.binding) })
	syncControls := control.syncControls
	control.syncControls = func(ctx context.Context) error {
		err := syncControls(ctx)
		r.mu.Lock()
		r.syncs++
		r.mu.Unlock()
		return err
	}
	r.control = control
	r.approvals, r.questions = agentapproval.NewStore(state), agentquestion.NewStore(state)
	r.handle = &countedHandle{processOwnedHandle: handle}
	r.result.Handle = r.handle
	return r
}

// turnInto opens a turn whose requests come only after fault is in place, so
// no order of the owner's reads can save them first.
func (r *unverifiedRun) turnInto(prompt string, fault func(*unverifiedRun) func()) (mend func()) {
	r.t.Helper()
	hold := filepath.Join(r.root, "hold")
	if err := os.WriteFile(hold, nil, 0o600); err != nil {
		r.t.Fatal(err)
	}
	r.turn(prompt)
	r.until("the turn about to ask", func() bool { _, err := os.Stat(filepath.Join(r.root, "held")); return err == nil })
	mend = fault(r)
	if err := os.Remove(hold); err != nil {
		r.t.Fatal(err)
	}
	return mend
}

func (r *unverifiedRun) snapshot() processhost.Snapshot {
	r.t.Helper()
	s, err := r.handle.Observe(r.binding)
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}

func (r *unverifiedRun) until(what string, ready func() bool) {
	r.t.Helper()
	for end := time.Now().Add(60 * time.Second); !ready(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatalf("never reached: %s; %s; stops=%d", what, r.state(), r.handle.stops.Load())
		}
	}
}

// more waits for n synchronizations that end from now on.
func (r *unverifiedRun) more(n int) {
	r.t.Helper()
	count := func() int { r.mu.Lock(); defer r.mu.Unlock(); return r.syncs }
	from := count()
	r.until(fmt.Sprintf("%d more synchronizations", n), func() bool { return count() >= from+n })
}

// saved lists the saved states of this Agent, questions first.
func (r *unverifiedRun) saved() string {
	q, qErr := r.questions.List(r.binding.Agent)
	a, aErr := r.approvals.List(r.binding.Agent)
	var out []string
	for _, record := range q {
		out = append(out, "question="+string(record.State))
	}
	for _, record := range a {
		out = append(out, "approval="+string(record.State))
	}
	if err := errors.Join(qErr, aErr); err != nil {
		out = append(out, err.Error())
	}
	return strings.Join(out, " ")
}

// counted is how many requests the Registry records for this run.
func (r *unverifiedRun) counted() int {
	r.t.Helper()
	reg, err := intmetadata.NewStore(r.result.registryPath).LoadReadOnly()
	if err != nil {
		r.t.Fatal(err)
	}
	pane, _ := reg.Pane(r.binding.Pane)
	return len(pane.Status.ProcessSession.Pending)
}

// received lists the answers the provider itself read.
func (r *unverifiedRun) received() []string {
	var out []string
	if r.provider == aiModeClaude {
		raw, _ := os.ReadFile(filepath.Join(r.root, "answered"))
		for line := range strings.Lines(string(raw)) {
			out = append(out, strings.TrimSpace(line))
		}
		return out
	}
	raw, _ := os.ReadFile(filepath.Join(r.root, "wire.jsonl"))
	for line := range strings.Lines(string(raw)) {
		var row struct{ Result json.RawMessage }
		if json.Unmarshal([]byte(line), &row) == nil && row.Result != nil {
			out = append(out, string(row.Result))
		}
	}
	return out
}

func (r *unverifiedRun) state() string {
	s := r.snapshot()
	return fmt.Sprintf("provider=%s turn_open=%t pending=%d saved=[%s] received=%v", s.State, s.Turn != "", len(s.Pending), r.saved(), r.received())
}

// answer settles every waiting record as the operator would.
func (r *unverifiedRun) answer(allow bool) {
	r.t.Helper()
	q, err := r.questions.List(r.binding.Agent)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, record := range q {
		answers := map[string]string{"Color?": "blue"}
		if r.provider == aiModeCodex {
			answers = map[string]string{"q": `["blue"]`}
		}
		if _, err = r.questions.Answer(record.ID, r.binding.Agent, answers); err != nil {
			r.t.Fatal(err)
		}
	}
	a, err := r.approvals.List(r.binding.Agent)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, record := range a {
		if _, err = r.approvals.Answer(record.ID, r.binding.Agent, allow, "fixture"); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *unverifiedRun) controlsJournal() []string {
	r.t.Helper()
	events, err := diagnostics.NewStore(filepath.Join(filepath.Dir(filepath.Dir(r.result.registryPath)), diagnostics.LogDirName, diagnostics.LogFileName)).Read()
	if err != nil {
		r.t.Fatal(err)
	}
	var codes []string
	for _, event := range events {
		if event.Event == "agent.controls.sync" {
			codes = append(codes, event.Code)
		}
	}
	return codes
}

func refuseFile(t *testing.T, path string, mode os.FileMode) (allow func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores file modes")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	allow = func() { _ = os.Chmod(path, info.Mode().Perm()) }
	t.Cleanup(allow)
	return allow
}

// openLock opens the lock file beside a saved file.
func openLock(t *testing.T, saved string) *os.File {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(saved), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(saved+".flock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func refuseLock(path func(*unverifiedRun) string) func(*unverifiedRun) func() {
	return func(r *unverifiedRun) func() {
		f := openLock(r.t, path(r))
		_ = f.Close()
		return refuseFile(r.t, f.Name(), 0o400)
	}
}

func holdLock(path func(*unverifiedRun) string) func(*unverifiedRun) func() {
	return func(r *unverifiedRun) func() {
		f := openLock(r.t, path(r))
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
			r.t.Fatal(err)
		}
		release := sync.OnceFunc(func() { _ = f.Close() })
		r.t.Cleanup(release)
		return release
	}
}

// refuseRegistry makes the Registry unreadable once it records every pending
// request: a writer still on its way would restore the file's mode or replace
// the file. Taking the lock lets the last writer finish.
func refuseRegistry(r *unverifiedRun) func() {
	r.t.Helper()
	r.until("the recorded requests", func() bool { return r.counted() == len(r.snapshot().Pending) })
	release := holdLock(func(r *unverifiedRun) string { return r.result.registryPath })(r)
	defer release()
	return refuseFile(r.t, r.result.registryPath, 0)
}

// openFiles counts this process's descriptors of path where /proc shows them.
func openFiles(path string) (n int) {
	links, _ := filepath.Glob("/proc/self/fd/*")
	for _, link := range links {
		if target, err := os.Readlink(link); err == nil && target == path {
			n++
		}
	}
	return n
}

func readChild(read childProcessRead) func(*unverifiedRun) func() {
	return func(r *unverifiedRun) func() {
		pid := r.snapshot().PID
		childProcessReads.Store(pid, read)
		mend := func() { childProcessReads.Delete(pid) }
		r.t.Cleanup(mend)
		return mend
	}
}

// own runs the owned Wait until end stops it.
func (r *unverifiedRun) own() (end func() error) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- waitCreatedProcessAgent(ctx, cancel, r.result, r.control, nil, &strings.Builder{})
	}()
	end = sync.OnceValue(func() error { cancel(); return <-done })
	r.t.Cleanup(func() { _ = end() })
	return end
}

func TestProcessOwnerKeepsProviderThroughUnverifiedFailures(t *testing.T) {
	approvals := func(r *unverifiedRun) string { return r.approvals.Path() }
	questions := func(r *unverifiedRun) string { return r.questions.Path() }
	registry := func(r *unverifiedRun) string { return r.result.registryPath }
	both := "question=waiting approval=waiting"
	for _, c := range []struct {
		name, provider, prompt string
		// arrives breaks before the provider asks; else after the request was
		// saved.
		arrives      bool
		fault        func(*unverifiedRun) func()
		during, want string // saved states while the fault lasts, and after it
		code         string
	}{
		{name: "process-read", provider: aiModeCodex, fault: readChild(func(int) (coremetadata.ProcessIdentity, int, error) {
			return coremetadata.ProcessIdentity{}, 0, syscall.EMFILE
		}), during: both, want: both, code: "controls.sync.unverified"},
		{name: "registry-read", provider: aiModeClaude, prompt: "permission", fault: refuseRegistry, during: "approval=waiting", want: "approval=waiting", code: "controls.sync.io"},
		{name: "registry-read", provider: aiModeCodex, fault: refuseRegistry, during: both, want: both, code: "controls.sync.io"},
		{name: "registry-write", provider: aiModeClaude, prompt: "permission", arrives: true, fault: refuseLock(registry), during: "approval=waiting", want: "approval=waiting", code: "controls.sync.io"},
		{name: "registry-write", provider: aiModeCodex, arrives: true, fault: refuseLock(registry), during: both, want: both, code: "controls.sync.io"},
		{name: "registry-lock", provider: aiModeClaude, prompt: "permission", arrives: true, fault: holdLock(registry), during: "approval=waiting", want: "approval=waiting", code: "controls.sync.lock-timeout"},
		{name: "registry-lock", provider: aiModeCodex, arrives: true, fault: holdLock(registry), during: both, want: both, code: "controls.sync.lock-timeout"},
		{name: "approval-write", provider: aiModeClaude, prompt: "permission", arrives: true, fault: refuseLock(approvals), want: "approval=waiting", code: "controls.sync.io"},
		{name: "question-write", provider: aiModeClaude, prompt: "question", arrives: true, fault: refuseLock(questions), want: "question=waiting", code: "controls.sync.io"},
		{name: "approval-write", provider: aiModeCodex, arrives: true, fault: refuseLock(approvals), during: "question=waiting", want: both, code: "controls.sync.io"},
		{name: "question-write", provider: aiModeCodex, arrives: true, fault: refuseLock(questions), during: "approval=waiting", want: both, code: "controls.sync.io"},
		{name: "approval-busy", provider: aiModeClaude, prompt: "permission", arrives: true, fault: holdLock(approvals), want: "approval=waiting", code: "controls.sync.lock-timeout"},
		{name: "question-busy", provider: aiModeCodex, arrives: true, fault: holdLock(questions), during: "approval=waiting", want: both, code: "controls.sync.lock-timeout"},
	} {
		t.Run(c.name+"/"+c.provider, func(t *testing.T) {
			t.Parallel()
			r := newUnverifiedRun(t, c.provider)
			asked := strings.Count(c.want, "=")
			var mend func()
			end := r.own()
			if c.arrives {
				mend = r.turnInto(c.prompt, c.fault)
			} else {
				r.turn(c.prompt)
			}
			r.until("the provider's requests", func() bool { return len(r.snapshot().Pending) == asked })
			if !c.arrives {
				r.until("saved requests", func() bool { return r.saved() == c.want })
				mend = c.fault(r)
			}
			r.until("the journaled failure", func() bool { return r.handle.stops.Load() > 0 || len(r.controlsJournal()) > 0 })
			if !strings.HasSuffix(c.name, "-busy") && r.handle.stops.Load() == 0 {
				r.more(3) // A busy store takes ten seconds each time.
			}
			if s := r.snapshot(); r.handle.stops.Load() != 0 || s.State != "ready" || s.Turn == "" || len(s.Pending) != asked || r.saved() != c.during || len(r.received()) != 0 {
				t.Fatalf("while unverified: %s stops=%d", r.state(), r.handle.stops.Load())
			}
			// The operator sees that the Agent waits, also for a request that
			// could not be saved.
			r.until("the attention that says so", func() bool {
				records, err := newProcessAttentionStore(filepath.Dir(filepath.Dir(r.result.registryPath))).read()
				_, record, ok := findProcessAttention(records, r.binding)
				return err == nil && ok && len(record.Pending) == asked
			})
			// The holder, and at most the one wait it outlasted.
			if open := openFiles(registry(r) + ".flock"); c.name == "registry-lock" && open > 2 {
				t.Fatalf("%d descriptors wait for the Registry lock", open)
			}
			mend()
			r.until("the recovered records", func() bool { return r.saved() == c.want && len(r.controlsJournal()) == 2 })
			if got := r.controlsJournal(); !slices.Equal(got, []string{c.code, "controls.sync.recovered"}) {
				t.Fatalf("journal %v", got)
			}
			if len(r.received()) != 0 {
				t.Fatalf("answered without the operator: %s", r.state())
			}
			r.answer(true)
			r.until("the answered turn end", func() bool { s := r.snapshot(); return s.Turn == "" && len(s.Pending) == 0 })
			if got := r.received(); len(got) != asked || r.handle.stops.Load() != 0 {
				t.Fatalf("after recovery: %s stops=%d", r.state(), r.handle.stops.Load())
			}
			if err := end(); err != nil || r.handle.stops.Load() != 1 {
				t.Fatalf("end: %v stops=%d", err, r.handle.stops.Load())
			}
		})
	}
}

// A request whose record is gone is asked once more. An answer the lost record
// held is not used: only a new one reaches the provider.
func TestProcessOwnerAsksAgainWhenRecordIsGone(t *testing.T) {
	for _, c := range []struct{ provider, prompt, want string }{
		{aiModeClaude, "permission", "approval=waiting"},
		{aiModeClaude, "question", "question=waiting"},
		{aiModeCodex, "controls", "question=waiting approval=waiting"},
	} {
		t.Run(c.provider+"/"+c.prompt, func(t *testing.T) {
			t.Parallel()
			r := newUnverifiedRun(t, c.provider)
			asked := strings.Count(c.want, "=")
			r.turn(c.prompt)
			r.until("the provider's requests", func() bool { return len(r.snapshot().Pending) == asked })
			if err := r.control.syncControls(context.Background()); err != nil || r.saved() != c.want {
				t.Fatalf("first: %v %s", err, r.state())
			}
			r.answer(true)
			for _, path := range []string{r.approvals.Path(), r.questions.Path()} {
				if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
			}
			end := r.own()
			r.until("the requests asked again", func() bool { return r.handle.stops.Load() > 0 || r.saved() == c.want })
			if r.handle.stops.Load() == 0 {
				r.more(3)
			}
			if len(r.snapshot().Pending) != asked || len(r.received()) != 0 || r.handle.stops.Load() != 0 || r.saved() != c.want {
				t.Fatalf("after the loss: %s stops=%d", r.state(), r.handle.stops.Load())
			}
			r.answer(false)
			r.until("the answered turn end", func() bool { s := r.snapshot(); return s.Turn == "" && len(s.Pending) == 0 })
			got := strings.Join(r.received(), "\n")
			if len(r.received()) != asked || strings.Contains(c.want, "approval") && !strings.Contains(got, "deny") && !strings.Contains(got, "decline") {
				t.Fatalf("the new answers did not arrive: %s", got)
			}
			if err := end(); err != nil || r.handle.stops.Load() != 1 {
				t.Fatalf("end: %v stops=%d", err, r.handle.stops.Load())
			}
		})
	}
}

// Proof of another run stops the provider once and closes what it asked.
func TestProcessOwnerStopsProviderOnProofOfAnotherRun(t *testing.T) {
	replaced := func(r *unverifiedRun) func() {
		if _, _, err := intmetadata.NewStore(r.result.registryPath).UpdateConvergent(func(reg *coremetadata.Registry) error {
			pane, _ := reg.Pane(r.binding.Pane)
			pane.Status.ProcessSession.Binding.Generation = "generation-after"
			if pane.Status.Activation.Process != nil {
				pane.Status.Activation.Process.Binding.Generation = "generation-after"
				pane.Status.Activation.Generation = "generation-after"
			}
			return nil
		}); err != nil {
			r.t.Fatal(err)
		}
		return nil
	}
	for _, c := range []struct {
		name, provider string
		change         func(*unverifiedRun) func()
	}{
		{"generation", aiModeClaude, replaced},
		{"generation", aiModeCodex, replaced},
		{"process-absent", aiModeCodex, readChild(func(int) (coremetadata.ProcessIdentity, int, error) {
			return coremetadata.ProcessIdentity{}, 0, localipc.ErrProcessAbsent
		})},
		{"pid-reused", aiModeCodex, readChild(func(pid int) (coremetadata.ProcessIdentity, int, error) {
			identity, parent, err := localipc.Process(pid)
			identity.PID++
			return identity, parent, err
		})},
	} {
		t.Run(c.name+"/"+c.provider, func(t *testing.T) {
			t.Parallel()
			r := newUnverifiedRun(t, c.provider)
			end := r.own()
			r.turn("permission")
			r.until("saved requests", func() bool { return strings.Contains(r.saved(), "approval=waiting") })
			c.change(r)
			r.until("the provider's end", func() bool { return r.snapshot().Exit != nil })
			_ = end()
			if got := r.saved(); r.handle.stops.Load() != 1 || strings.Contains(got, "waiting") || strings.Contains(got, "allowed") || len(r.received()) != 0 {
				t.Fatalf("another run: %s stops=%d", r.state(), r.handle.stops.Load())
			}
		})
	}
}

// A direct answer whose check fails before the write leaves the question
// waiting, whether its claim was taken back at once or by the owner later.
func TestProcessDirectAnswerNotWrittenKeepsQuestionWaiting(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			ctx := context.Background()
			r := newUnverifiedRun(t, provider)
			r.turn("question")
			r.until("the provider's question", func() bool { return len(r.snapshot().Pending) > 0 })
			if err := r.control.syncControls(ctx); err != nil {
				t.Fatal(err)
			}
			before, err := r.questions.List(r.binding.Agent)
			if err != nil || len(before) != 1 {
				t.Fatalf("questions %+v %v", before, err)
			}
			receipt, err := r.questions.BeginDirect(before[0])
			if err != nil {
				t.Fatal(err)
			}
			var request processhost.Request
			for _, pending := range r.snapshot().Pending {
				if pending.Kind == "question" {
					request = pending
				}
			}
			observe := func() (processhost.Snapshot, error) { return r.handle.Observe(r.binding) }
			if err = settleDirect(r.questions, receipt, request, observe, processhost.ErrNotJudged); err != nil {
				t.Fatal(err)
			}
			waiting := func(when string) agentquestion.Record {
				t.Helper()
				after, err := r.questions.List(r.binding.Agent)
				if err != nil || len(after) != 1 || after[0].State != agentquestion.StateWaiting || !after[0].Deadline.Equal(before[0].Deadline) {
					t.Fatalf("%s: %+v %v", when, after, err)
				}
				return after[0]
			}
			if _, err = r.questions.BeginDirect(waiting("taken back at once")); err != nil {
				t.Fatal(err)
			}
			if err = r.control.syncControls(ctx); err != nil {
				t.Fatal(err)
			}
			waiting("taken back by the owner")
			if len(r.received()) != 0 {
				t.Fatalf("answered: %s", r.state())
			}
		})
	}
}

// A provider may withdraw a request while its saved answer is on the way. A
// check that fails then proves nothing about the run.
func TestProcessAnswerOfWithdrawnRequestDoesNotEndRun(t *testing.T) {
	ctx := context.Background()
	check := func(t *testing.T, path string, answer func(processhost.Request) error, store *agentapproval.Store, binding processhost.Binding, pending []processhost.Request) {
		t.Helper()
		for _, request := range pending {
			if request.Kind == "question" {
				continue
			}
			if _, err := store.Answer(processControlID(binding, request), binding.Agent, true, "fixture"); err != nil {
				t.Fatal(err)
			}
			withdrawn := request
			withdrawn.ID = "withdrawn"
			allow := refuseFile(t, path, 0)
			if err := answer(withdrawn); err == nil || processRunEnded(err) {
				t.Fatalf("unreadable Registry: %v", err)
			}
			allow()
			return
		}
		t.Fatal("no approval")
	}
	t.Run(aiModeClaude, func(t *testing.T) {
		f := newProcessClaudeFixture(t, nil)
		f.turn(t, "first", "permission")
		s := f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 1 })
		if err := f.control.syncControls(ctx); err != nil {
			t.Fatal(err)
		}
		authority := processhost.Authority{Binding: f.binding, Connection: s.Connection, Session: s.Session}
		id := processControlID(f.binding, s.Pending[0])
		check(t, f.path, func(r processhost.Request) error { return f.control.answer(ctx, authority, id, r) }, f.control.approvals, f.binding, s.Pending)
	})
	t.Run(aiModeCodex, func(t *testing.T) {
		f := newProcessCodexFixture(t, nil)
		f.turn(t, "first", "controls")
		s := f.wait(t, func(s processhost.Snapshot) bool { return len(s.Pending) == 2 })
		if err := f.control.syncControls(ctx); err != nil {
			t.Fatal(err)
		}
		b := f.endpoint.binding
		check(t, f.path, func(r processhost.Request) error {
			for _, request := range s.Pending {
				if request.Kind != "question" {
					return f.control.answer(ctx, processControlID(b, request), r)
				}
			}
			return nil
		}, f.control.approvals, b, s.Pending)
	})
}

// What attention list and the recorded control count show while the owner
// cannot write or read, as docs/process-host-operations.md promises.
func TestProcessAttentionListWhileUnverified(t *testing.T) {
	r := newUnverifiedRun(t, aiModeClaude)
	state := filepath.Dir(filepath.Dir(r.result.registryPath))
	home := t.TempDir()
	if err := os.Symlink(state, filepath.Join(home, "projmux")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", home)
	list := func() ([]attentionPaneRow, error) {
		return (&attentionCommand{process: newRegistryProcessAttentionConsumer(snapshotResourceRegistry)}).processPaneRows()
	}
	r.own()
	writable := r.turnInto("permission", refuseLock(func(r *unverifiedRun) string { return r.result.registryPath }))
	r.until("the journaled failure", func() bool { return len(r.controlsJournal()) > 0 })
	waits := func() bool {
		rows, err := list()
		return err == nil && len(rows) == 1 && rows[0].AIState == "waiting"
	}
	r.until("the listed wait", waits)
	if r.counted() != 0 {
		t.Fatal("an unwritable Registry counts the request")
	}
	writable()
	r.until("the recorded request", func() bool { return r.counted() == 1 })
	readable := refuseRegistry(r)
	if rows, err := list(); err == nil {
		t.Fatalf("listed without the Registry: %+v", rows)
	}
	readable()
	if !waits() || r.handle.stops.Load() != 0 {
		t.Fatalf("after recovery: %s", r.state())
	}
}
