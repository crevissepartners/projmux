package projmux

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processquestions"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const (
	agentReadsAgents    = 28
	agentReadsMissingID = "question-ffffffffffffffff"
)

// agentReadsKind is what agent i of the fixture is: a running process Agent
// with a live fixture host, an Offline process Agent, a tmux Agent or an Agent
// without a Pane.
func agentReadsKind(i int) string {
	return []string{"running", "offline", "tmux", "paneless"}[i%4]
}

func agentReadsProvider(i int) string {
	return []string{"claude", "codex"}[(i/4)%2]
}

type agentReadsFixture struct {
	c        *Client
	path     string
	registry m.Registry
	refs     []string
	// question holds one saved question ID of the Agents that have one.
	question map[string]string
}

// newAgentReadsFixture writes 28 Agents, their saved questions and approvals,
// and serves the question list of every running one on its host socket. The
// test process is the host and a shell it starts supervises the child.
func newAgentReadsFixture(t *testing.T) *agentReadsFixture {
	t.Helper()
	state := t.TempDir()
	c, err := NewClient(Options{ConfigDir: filepath.Join(state, "config"), StateDir: state, HomeDir: state})
	if err != nil {
		t.Fatal(err)
	}
	f := &agentReadsFixture{c: c, path: store.PathFor(state), registry: m.NewRegistry(), question: map[string]string{}}
	host, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	child := agentReadsChild(t)
	meta := func(uid, name string, kind m.Kind, owner string) m.ObjectMeta {
		return m.ObjectMeta{UID: uid, Name: name, OwnerRef: &m.OwnerRef{Kind: kind, UID: owner}}
	}
	r := &f.registry
	r.Projects = []m.Project{{APIVersion: m.APIVersion, Kind: m.KindProject, Metadata: m.ObjectMeta{UID: "proj-reads", Name: "reads"}, Spec: m.ProjectSpec{Root: state, PrimaryWindowRef: "win-00"}}}
	for i := range agentReadsAgents {
		id := fmt.Sprintf("%02d", i)
		kind, provider := agentReadsKind(i), agentReadsProvider(i)
		uid, pane, window := "agent-"+id, "pane-"+id, "win-"+id
		f.refs = append(f.refs, "uid:"+uid)
		agent := m.Agent{APIVersion: m.APIVersion, Kind: m.KindAgent, Metadata: meta(uid, "a"+id, m.KindWindow, window), Spec: m.AgentSpec{Provider: provider}, Status: m.AgentStatus{Phase: m.PhaseOffline}}
		row := m.Window{APIVersion: m.APIVersion, Kind: m.KindWindow, Metadata: meta(window, "w"+id, m.KindProject, "proj-reads")}
		if kind != "paneless" {
			agent.Status.PaneRef, row.Spec.AnchorPaneRef = pane, pane
			p := m.Pane{APIVersion: m.APIVersion, Kind: m.KindPane, Metadata: meta(pane, "p"+id, m.KindAgent, uid), Spec: m.PaneSpec{Role: m.PaneRoleAgent, Runtime: m.PaneRuntimeSpec{Kind: m.RuntimeProcess}}}
			if kind == "tmux" {
				p.Spec.Runtime.Kind = m.RuntimeTmux
			}
			if kind == "running" {
				binding := m.ProcessBinding{HostInstanceID: "host", ProjectUID: "proj-reads", WindowUID: window, AgentUID: uid, PaneUID: pane, Generation: "gen-" + id, OperationID: "op-" + id}
				agent.Status.Phase = m.PhaseRunning
				agent.Status.SessionRef = &m.AgentSessionRef{Provider: provider}
				record := &m.ProcessSessionRecord{Provider: provider, Binding: binding, ConnectionID: binding.OperationID, ResumeState: m.ProcessResumeUnknown}
				if provider == "codex" {
					record.ThreadID = "conversation-" + id
					agent.Status.SessionRef.Codex = &m.CodexSessionRef{ThreadID: record.ThreadID}
				} else {
					record.SessionID = "conversation-" + id
					agent.Status.SessionRef.Claude = &m.ClaudeSessionRef{SessionID: record.SessionID}
				}
				p.Status.ProcessSession = record
				p.Status.Activation = m.PaneActivation{Kind: m.RuntimeProcess, Generation: binding.Generation, AgentUID: uid, OperationID: binding.OperationID, Process: &m.ProcessActivation{Binding: binding, HostProcess: host, Child: child}}
				serveAgentReadsHost(t, f.path, provider, pane, binding.Generation)
			}
			r.Panes = append(r.Panes, p)
		}
		r.Windows = append(r.Windows, row)
		r.Agents = append(r.Agents, agent)
	}
	f.write(t, f.registry)
	f.saveRequests(t)
	return f
}

// saveRequests stores a held, an async and a CLI async question and one
// permission request across the first Agents of each kind.
func (f *agentReadsFixture) saveRequests(t *testing.T) {
	t.Helper()
	questions := agentquestion.NewStore(f.c.paths.StateDir)
	prompts := json.RawMessage(`[{"id":"q1","question":"Choose a color","options":[{"label":"cobalt"}]}]`)
	deadline := time.Now().Add(time.Hour)
	for i := range 8 {
		uid := "agent-" + fmt.Sprintf("%02d", i)
		record := agentquestion.Record{ID: fmt.Sprintf("question-00000000000001%02d", i), AgentUID: uid, PaneUID: "pane-" + fmt.Sprintf("%02d", i), Generation: "old", Questions: prompts, Deadline: deadline}
		// The held store writes a Claude question with no provider.
		if agentReadsProvider(i) == "codex" {
			record.Provider = "codex"
		}
		held, err := questions.Create(record)
		if err != nil {
			t.Fatal(err)
		}
		f.question["uid:"+uid] = held.ID
		if agentReadsProvider(i) == "codex" {
			record.ID = fmt.Sprintf("question-00000000000002%02d", i)
			record.Delivery, record.RequestID, record.SessionID = "async", "item-"+uid, "conversation"
			if _, err := questions.AsyncStore().Create(record); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := questions.CLIAsyncStore().Create(uid, json.RawMessage(`[{"question":"Pick?","options":[{"label":"yes (Recommended)"}]}]`), time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	approvals := agentapproval.NewStore(f.c.paths.StateDir)
	if _, err := approvals.Create(agentapproval.Record{ID: "permission-0000000000000001", AgentUID: "agent-00", ToolName: "Bash", ToolInput: json.RawMessage(`{"command":"display fixture"}`), Deadline: deadline}); err != nil {
		t.Fatal(err)
	}
}

// write replaces the Registry file atomically, as every projmux writer does.
func (f *agentReadsFixture) write(t *testing.T, registry m.Registry) {
	t.Helper()
	data, err := json.Marshal(registry)
	if err != nil {
		t.Fatal(err)
	}
	f.writeBytes(t, data)
}

func (f *agentReadsFixture) writeBytes(t *testing.T, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		t.Fatal(err)
	}
	temp := f.path + ".next"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temp, f.path); err != nil {
		t.Fatal(err)
	}
}

func agentReadsChild(t *testing.T) m.ProcessIdentity {
	t.Helper()
	supervisor := exec.Command("/bin/sh", "-c", "sleep 600 >/dev/null 2>&1 & echo $!; wait")
	out, err := supervisor.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := supervisor.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || pid <= 1 {
		t.Fatalf("child pid %q: %v", line, err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		_ = supervisor.Wait()
	})
	child, _, err := localipc.Process(pid)
	if err != nil {
		t.Fatal(err)
	}
	return child
}

func serveAgentReadsHost(t *testing.T, registryPath, provider, pane, generation string) {
	t.Helper()
	dir := claudeadapter.ActivationLeaseDir(registryPath, pane, generation)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "host.sock")
	if provider == "codex" {
		socket = filepath.Join(dir, "codex-host.sock")
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		t.Fatal(err)
	}
	var served sync.WaitGroup
	served.Add(1)
	go func() {
		defer served.Done()
		for {
			conn, err := listener.AcceptUnix()
			if err != nil {
				return
			}
			var request struct{ Questions *processquestions.Request }
			if localipc.ReadJSON(conn, &request) == nil {
				question := processquestions.ExactQuestion{QuestionID: "native-" + pane, Delivery: "native", State: agentquestion.StateWaiting}
				_ = localipc.WriteJSON(conn, processquestions.Result{Accepted: true, Questions: []processquestions.ExactQuestion{question}})
			}
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		served.Wait()
	})
}

// countRegistryOpens reports how often the kernel saw the Registry file opened
// while read ran. The watch is on the directory, so it follows replacements.
func countRegistryOpens(t *testing.T, path string, read func()) int {
	t.Helper()
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	// Opening and closing events alternate, so the kernel cannot coalesce two
	// sequential reads into one.
	if _, err := syscall.InotifyAddWatch(fd, filepath.Dir(path), syscall.IN_OPEN|syscall.IN_CLOSE_NOWRITE); err != nil {
		t.Fatal(err)
	}
	read()
	opens := 0
	for {
		var buf [65536]byte
		n, err := syscall.Read(fd, buf[:])
		if errors.Is(err, syscall.EAGAIN) || n == 0 {
			return opens
		}
		if err != nil {
			t.Fatal(err)
		}
		for off := 0; off < n; {
			mask := binary.NativeEndian.Uint32(buf[off+4:])
			size := int(binary.NativeEndian.Uint32(buf[off+12:]))
			name := strings.TrimRight(string(buf[off+syscall.SizeofInotifyEvent:off+syscall.SizeofInotifyEvent+size]), "\x00")
			off += syscall.SizeofInotifyEvent + size
			if mask&syscall.IN_Q_OVERFLOW != 0 {
				t.Fatal("inotify queue overflowed")
			}
			if mask&syscall.IN_OPEN != 0 && name == filepath.Base(path) {
				opens++
			}
		}
	}
}

// agentReadSet is the five reads of one reader.
type agentReadSet struct {
	questions func(context.Context, string) (core.QuestionList, error)
	approvals func(context.Context, string) (core.ApprovalList, error)
	stored    func(context.Context, string) (core.QuestionList, error)
	one       func(context.Context, string, string) (core.QuestionView, error)
	snapshot  func(context.Context) (core.RegistrySnapshot, error)
}

// singleAgentReads is the existing Client methods, one Agent at a time.
func singleAgentReads(c *Client) agentReadSet {
	return agentReadSet{
		questions: func(ctx context.Context, ref string) (core.QuestionList, error) {
			return c.ListQuestionsWithOptions(ctx, ref, core.QuestionListOptions{IncludeSource: true})
		},
		approvals: func(ctx context.Context, ref string) (core.ApprovalList, error) {
			return c.ListApprovalsWithOptions(ctx, ref, core.ApprovalListOptions{FileOnly: true})
		},
		stored:   c.ReadStoredQuestions,
		one:      c.ReadStoredQuestion,
		snapshot: c.ReadRegistrySnapshot,
	}
}

// agentReadOutcome is everything a caller can see of one read.
func agentReadOutcome(t *testing.T, value any, err error) string {
	t.Helper()
	data, marshalErr := json.Marshal(value)
	if marshalErr != nil {
		t.Error(marshalErr)
	}
	if err == nil {
		return string(data)
	}
	code := ""
	var refusal *Refusal
	if errors.As(err, &refusal) {
		code = string(refusal.Code)
	}
	return string(data) + "|" + code + "|" + err.Error()
}

// readAgent runs the four per-Agent reads of ref.
func (f *agentReadsFixture) readAgent(t *testing.T, reads agentReadSet, ref string) []string {
	t.Helper()
	ctx := context.Background()
	id := f.question[ref]
	if id == "" {
		id = agentReadsMissingID
	}
	questions, questionsErr := reads.questions(ctx, ref)
	approvals, approvalsErr := reads.approvals(ctx, ref)
	stored, storedErr := reads.stored(ctx, ref)
	one, oneErr := reads.one(ctx, ref, id)
	return []string{
		agentReadOutcome(t, questions, questionsErr),
		agentReadOutcome(t, approvals, approvalsErr),
		agentReadOutcome(t, stored, storedErr),
		agentReadOutcome(t, one, oneErr),
	}
}

// Every existing read opens the Registry itself: a question list of a running
// process Agent five times, of an Agent with a Pane three times and without one
// twice, and each other read once.
func TestSingleAgentReadsOpenTheRegistryPerRead(t *testing.T) {
	f := newAgentReadsFixture(t)
	reads, ctx := singleAgentReads(f.c), context.Background()
	want := map[string]int{"running": 5, "offline": 3, "tmux": 3, "paneless": 2}
	total := 0
	for i, ref := range f.refs {
		kind := agentReadsKind(i)
		var err error
		opens := countRegistryOpens(t, f.path, func() { _, err = reads.questions(ctx, ref) })
		if opens != want[kind] || (err != nil) != (kind == "paneless") {
			t.Fatalf("%s %s question list: %d opens, %v", kind, ref, opens, err)
		}
		total += opens
		for name, read := range map[string]func(){
			"approvals": func() { _, _ = reads.approvals(ctx, ref) },
			"stored":    func() { _, _ = reads.stored(ctx, ref) },
			"one":       func() { _, _ = reads.one(ctx, ref, agentReadsMissingID) },
		} {
			opens := countRegistryOpens(t, f.path, read)
			if opens != 1 {
				t.Fatalf("%s %s %s: %d opens", kind, ref, name, opens)
			}
			total += opens
		}
	}
	total += countRegistryOpens(t, f.path, func() { _, _ = reads.snapshot(ctx) })
	if total != 176 {
		t.Fatalf("28 Agents opened the Registry %d times, want 176", total)
	}
}
