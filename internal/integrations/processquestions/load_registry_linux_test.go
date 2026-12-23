package processquestions

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// A Dispatcher given a Registry read uses it before and after the host answers
// a question list, and refuses the list when the second read shows another
// conversation. An answer reads the file itself. An empty path, which resolves
// the production one, keeps the given read.
func TestDispatcherLoadRegistryReadsBothSidesOfTheHostCall(t *testing.T) {
	t.Run("explicit path", func(t *testing.T) {
		path := intmetadata.PathFor(t.TempDir())
		loadRegistryReadsBothSides(t, path, path)
	})
	t.Run("empty path", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		paths, err := config.DefaultPathsFromEnv()
		if err != nil {
			t.Fatal(err)
		}
		loadRegistryReadsBothSides(t, "", intmetadata.PathFor(paths.StateDir))
	})
}

// loadRegistryReadsBothSides runs the reads of a Dispatcher holding
// registryPath against the Registry written at path.
func loadRegistryReadsBothSides(t *testing.T, registryPath, path string) {
	t.Helper()
	host, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	child := supervisedChild(t)
	binding := coremetadata.ProcessBinding{HostInstanceID: "host", ProjectUID: "project", WindowUID: "window", AgentUID: "agent", PaneUID: "pane", Generation: "generation", OperationID: "operation"}
	meta := func(uid string, kind coremetadata.Kind, owner string) coremetadata.ObjectMeta {
		return coremetadata.ObjectMeta{UID: uid, Name: uid, OwnerRef: &coremetadata.OwnerRef{Kind: kind, UID: owner}}
	}
	registry := coremetadata.NewRegistry()
	registry.Projects = []coremetadata.Project{{Kind: coremetadata.KindProject, Metadata: coremetadata.ObjectMeta{UID: "project", Name: "project"}}}
	registry.Windows = []coremetadata.Window{{Kind: coremetadata.KindWindow, Metadata: meta("window", coremetadata.KindProject, "project")}}
	registry.Agents = []coremetadata.Agent{{Kind: coremetadata.KindAgent, Metadata: meta("agent", coremetadata.KindWindow, "window"), Spec: coremetadata.AgentSpec{Provider: "claude"}, Status: coremetadata.AgentStatus{
		Phase: coremetadata.PhaseRunning, PaneRef: "pane",
		SessionRef: &coremetadata.AgentSessionRef{Provider: "claude", Claude: &coremetadata.ClaudeSessionRef{SessionID: "conversation"}},
	}}}
	registry.Panes = []coremetadata.Pane{{Kind: coremetadata.KindPane, Metadata: meta("pane", coremetadata.KindAgent, "agent"), Spec: coremetadata.PaneSpec{Role: coremetadata.PaneRoleAgent, Runtime: coremetadata.PaneRuntimeSpec{Kind: coremetadata.RuntimeProcess}}, Status: coremetadata.PaneStatus{
		ProcessSession: &coremetadata.ProcessSessionRecord{Provider: "claude", Binding: binding, SessionID: "conversation", ConnectionID: "operation", ResumeState: coremetadata.ProcessResumeUnknown},
		Activation:     coremetadata.PaneActivation{Kind: coremetadata.RuntimeProcess, Generation: "generation", AgentUID: "agent", OperationID: "operation", Process: &coremetadata.ProcessActivation{Binding: binding, HostProcess: host, Child: child}},
	}}}
	data, err := json.Marshal(registry)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	serveQuestionHost(t, hostSocket("claude", path, "pane", "generation"))
	read := func() coremetadata.Registry {
		reg, err := intmetadata.NewStore(path).LoadDegradedReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		return reg
	}

	loads, replaced := 0, false
	d := Dispatcher{RegistryPath: registryPath, LoadRegistry: func() (coremetadata.Registry, error) {
		loads++
		reg := read()
		if replaced && loads == 2 {
			pane, _ := reg.Pane("pane")
			pane.Status.ProcessSession.ConnectionID = "replacement"
		}
		return reg, nil
	}}
	ctx := context.Background()
	questions, err := d.ReadExactProcessQuestions(ctx, "agent")
	if err != nil || loads != 2 || len(questions) != 1 {
		t.Fatalf("question list: %d loads, %v %v", loads, questions, err)
	}
	loads, replaced = 0, true
	questions, err = d.ReadExactProcessQuestions(ctx, "agent")
	if !errors.Is(err, processhost.ErrStale) || loads != 2 || questions != nil {
		t.Fatalf("changed after the host call: %d loads, %v %v", loads, questions, err)
	}
	loads, replaced = 0, false
	selections := map[int]agentquestion.Selection{0: {Text: "yes", HasText: true}}
	if err := d.AnswerExactProcessQuestion(ctx, "agent", "question-0000000000000001", selections); err != nil || loads != 0 {
		t.Fatalf("answer: %d loads, %v", loads, err)
	}
}

// supervisedChild starts a shell of this process and returns the identity of
// the sleep it supervises.
func supervisedChild(t *testing.T) coremetadata.ProcessIdentity {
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

func serveQuestionHost(t *testing.T, socket string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(socket)) })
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
			var request envelope
			if localipc.ReadJSON(conn, &request) == nil {
				_ = localipc.WriteJSON(conn, Result{Accepted: true, Questions: []ExactQuestion{{QuestionID: "native", Delivery: "native", State: agentquestion.StateWaiting}}})
			}
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		served.Wait()
	})
}
