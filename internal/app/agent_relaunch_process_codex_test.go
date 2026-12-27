package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/persona"
	"github.com/crevissepartners/projmux/internal/core/profile"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

func TestProcessCodexRelaunchActualCLI(t *testing.T) {
	if os.Getenv("PMX_TEST_CLI") == "" {
		t.Skip("set PMX_TEST_CLI to a copied product binary")
	}
	f := processCodexRelaunchFixture(t)
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := persona.NewDefaultStore(paths).Write("different", []byte("different instructions")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "controls"))
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return len(r.Pending) == 2 })
	before, _ := f.store.LoadReadOnly()
	wireBefore, _ := os.ReadFile(f.trace)
	for _, tc := range []struct {
		flags []string
		token string
	}{
		{[]string{"--model", "new-model"}, relaunchReasonAgentBusy},
		{[]string{"--profile", "missing", "--yes"}, "profile-not-found"},
	} {
		out, err := exec.CommandContext(ctx, f.binary, append([]string{"agent", "relaunch", first.ref}, tc.flags...)...).CombinedOutput()
		if err == nil || !bytes.Contains(out, []byte(tc.token)) {
			t.Fatalf("refusal %q: %v %s", tc.flags, err, out)
		}
		after, err := f.store.LoadReadOnly()
		wire, _ := os.ReadFile(f.trace)
		if err != nil || !bytes.Equal(wireBefore, wire) {
			t.Fatal("refusal mutated the provider or left the Registry unreadable", err)
		}
		if changes := refusedAgentChanges(t, before, after, old.Binding.AgentUID); len(changes) > 0 {
			t.Fatalf("refusal %q changed the Agent: %s", tc.flags, changes)
		}
	}
	out, err := exec.CommandContext(ctx, f.binary, "agent", "relaunch", first.ref, "--model", "new-model", "--effort", "high", "--dry-run", "-o", "json").CombinedOutput()
	var preview agentRelaunchResult
	if err != nil || json.Unmarshal(out, &preview) != nil || preview.Outcome != personaOutcomeWouldRestart || !preview.ConfirmationRequired {
		t.Fatalf("preview %v %s", err, out)
	}
	after, _ := f.store.LoadReadOnly()
	wire, _ := os.ReadFile(f.trace)
	if changes := refusedAgentChanges(t, before, after, old.Binding.AgentUID); len(changes) > 0 || !bytes.Equal(wireBefore, wire) {
		t.Fatalf("dry-run mutated Registry or provider: %s", changes)
	}

	second, result := startProcessRelaunchCLI(t, ctx, f, first.ref, "--model", "new-model", "--effort", "high", "--yes")
	current := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
		return r.Binding.Generation != old.Binding.Generation && r.ThreadID != ""
	})
	assertProcessCLIForeground(t, f, current)
	if result.AgentUID != old.Binding.AgentUID || result.NewPaneUID != old.Binding.PaneUID || result.Outcome != personaOutcomeRestarted || !reflect.DeepEqual(result.RelaunchReasons, []string{"model-changed", "effort-changed"}) {
		t.Fatalf("result %+v", result)
	}
	if current.ThreadID != old.ThreadID || current.History == nil || current.History.Binding != old.Binding || len(current.History.Expired) != len(old.Pending) {
		t.Fatalf("history %+v", current)
	}
	err = first.cmd.Wait()
	first.done = true
	if err != nil && !strings.Contains(first.stderr.String(), "process control closed") {
		t.Fatalf("old owner Wait: %v %s", err, first.stderr.String())
	}
	if strings.Contains(first.stderr.String(), "delete agent") {
		t.Fatal("old owner gave destructive cleanup advice")
	}
	after, _ = f.store.LoadReadOnly()
	agent, _ := after.Agent(result.AgentUID)
	if agent.Metadata.Annotations[coremetadata.AnnotationAgentModel] != "new-model" || agent.Metadata.Annotations[coremetadata.AnnotationAgentEffort] != "high" || agent.Metadata.Annotations[coremetadata.AnnotationAgentModelSource] != coremetadata.SettingSourceRelaunch {
		t.Fatalf("annotations %+v", agent.Metadata.Annotations)
	}
	if _, _, live := after.CurrentProcessActivation(old.Binding); live {
		t.Fatal("old writer is still current")
	}
	pane, _ := after.Pane(current.Binding.PaneUID)
	socket := processHostSocket(aiModeCodex, f.store.Path(), current.Binding.PaneUID, current.Binding.Generation)
	identity, err := localipc.InspectOwnedSocket(socket)
	if err != nil {
		t.Fatal(err)
	}
	stale := processForegroundRequest{Authority: processhost.Authority{Binding: processSchemaBinding(old.Binding), Connection: old.ConnectionID, Session: old.ThreadID}, Action: "respond", Token: processForegroundToken{Request: processhost.Request{ID: old.Pending[0].ID, Kind: old.Pending[0].Kind, Connection: old.ConnectionID, Session: old.ThreadID, Turn: old.TurnID}}, Response: processhost.Response{Allow: true}}
	wireBefore, _ = os.ReadFile(f.trace)
	reply, err := callProcessForeground(ctx, socket, identity, pane.Status.Activation.Process.HostProcess, codexProcessExchange{Foreground: &stale})
	if err == nil && reply.Accepted {
		t.Fatal("old control accepted by new writer")
	}
	wire, _ = os.ReadFile(f.trace)
	if !bytes.Equal(wireBefore, wire) {
		t.Fatal("old control wrote to new provider")
	}
	if strings.Count(string(wire), "thread/start") != 1 || strings.Count(string(wire), "thread/resume") != 2 || strings.Count(string(wire), "turn/start") != 1 || strings.Count(string(wire), "thread/settings/update") != 1 || !bytes.Contains(wire, []byte("new-model")) || !bytes.Contains(wire, []byte("high")) {
		t.Fatalf("wire %s", wire)
	}
	third, promptOnly := startProcessRelaunchCLI(t, ctx, f, first.ref, "--yes", "--", "new task")
	if promptOnly.Outcome != personaOutcomeRestarted || len(promptOnly.RelaunchReasons) != 0 {
		t.Fatalf("prompt result %+v", promptOnly)
	}
	if err := second.cmd.Wait(); err != nil && !strings.Contains(second.stderr.String(), "is retired") {
		t.Fatalf("replaced owner %v %s", err, second.stderr.String())
	}
	second.done = true
	third.shutdown(t)
	wire, _ = os.ReadFile(f.trace)
	if strings.Count(string(wire), "new task") != 1 || strings.Count(string(wire), "thread/start") != 1 {
		t.Fatalf("prompt replay/new conversation: %s", wire)
	}
}

func TestProcessCodexRelaunchPermissionsKeptActualCLI(t *testing.T) {
	f := processCodexRelaunchFixture(t)
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	writeCodexProfile(t, profile.NewDefaultStore(paths), "guard", "model = \"stub-model\"\neffort = \"low\"\n[permissions]\nsandbox = \"read-only\"\napproval = \"on-request\"\n")
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "guard", "--", "first task"))
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ThreadID != "" && r.TurnID == "" })
	before, errBefore := f.store.LoadReadOnly()
	wireBefore, errWireBefore := os.ReadFile(f.trace)
	if errBefore != nil || errWireBefore != nil {
		t.Fatalf("read before the relaunch: Registry %v; provider wire %v", errBefore, errWireBefore)
	}
	out, err := exec.CommandContext(ctx, f.binary, "agent", "relaunch", first.ref, "--profile", "none", "--yes").CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte(relaunchReasonCodexPermissionsKept)) {
		t.Fatalf("permissions kept refusal: %v %s", err, out)
	}
	after, errAfter := f.store.LoadReadOnly()
	wire, errWire := os.ReadFile(f.trace)
	if errAfter != nil || errWire != nil {
		t.Fatalf("read after the relaunch: Registry %v; provider wire %v", errAfter, errWire)
	}
	if changes := refusedAgentChanges(t, before, after, strings.TrimPrefix(first.ref, "uid:")); len(changes) > 0 || !bytes.Equal(wireBefore, wire) {
		t.Fatalf("permissions refusal wrote Registry/provider: Agent changes %s; provider wire %d -> %d bytes, added methods %v",
			changes, len(wireBefore), len(wire), addedWireMethods(wireBefore, wire))
	}
	first.shutdown(t)
}

// refusedAgentChanges names what a refused command changed of the Agent it was
// asked for: the Agent, its Panes, and how many Agents and Panes there are. The
// owner of a live Agent keeps writing by itself: it acknowledges its activation
// about 0.1s after the conversation is recorded, which may fall between the two
// reads. That one step, and the time of the last write, are not changes here.
func refusedAgentChanges(t *testing.T, before, after coremetadata.Registry, agentUID string) []string {
	t.Helper()
	if len(before.Agents) != len(after.Agents) || len(before.Panes) != len(after.Panes) {
		return []string{fmt.Sprintf("Agents %d -> %d, Panes %d -> %d", len(before.Agents), len(after.Agents), len(before.Panes), len(after.Panes))}
	}
	view := func(registry coremetadata.Registry) (view coremetadata.Registry) {
		agent, found := registry.Agent(agentUID)
		if !found {
			t.Fatalf("Agent %s is not in the Registry", agentUID)
		}
		view.Agents = []coremetadata.Agent{agent.Clone()}
		for _, pane := range registry.Panes {
			if pane.Metadata.OwnerUID() == agentUID {
				view.Panes = append(view.Panes, pane.Clone())
			}
		}
		return view
	}
	was, is := view(before), view(after)
	if now := is.Agents[0].Status.Activation; was.Agents[0].Status.Activation.State == coremetadata.ActivationPending && now.State == coremetadata.ActivationAcknowledged {
		was.Agents[0].Status.Activation = now
	}
	return registryChanges(t, was, is)
}

// registryChanges names each stored field that differs with its value before
// and after. A field whose path reads like a credential keeps its value unsaid.
func registryChanges(t *testing.T, before, after coremetadata.Registry) []string {
	t.Helper()
	flatten := func(registry coremetadata.Registry) map[string]string {
		raw, err := json.Marshal(registry)
		if err != nil {
			t.Fatal(err)
		}
		var tree any
		if err = json.Unmarshal(raw, &tree); err != nil {
			t.Fatal(err)
		}
		fields := map[string]string{}
		var walk func(string, any)
		walk = func(path string, value any) {
			switch value := value.(type) {
			case map[string]any:
				for key, child := range value {
					walk(path+"."+key, child)
				}
			case []any:
				for i, child := range value {
					walk(fmt.Sprintf("%s[%d]", path, i), child)
				}
			default:
				fields[path] = fmt.Sprint(value)
			}
		}
		walk("", tree)
		return fields
	}
	old, current := flatten(before), flatten(after)
	paths := slices.Sorted(maps.Keys(old))
	for path := range current {
		if _, known := old[path]; !known {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	var changes []string
	for _, path := range paths {
		was, had := old[path]
		is, has := current[path]
		if had == has && was == is {
			continue
		}
		lower := strings.ToLower(path)
		if strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "credential") || strings.Contains(lower, "env") {
			was, is = "<unsaid>", "<unsaid>"
		}
		changes = append(changes, fmt.Sprintf("%s: %q(%t) -> %q(%t)", path, was, had, is, has))
	}
	return changes
}

// addedWireMethods names the requests the provider received after before.
func addedWireMethods(before, after []byte) []string {
	added, found := bytes.CutPrefix(after, before)
	if !found {
		return []string{"<wire rewritten>"}
	}
	var methods []string
	for line := range bytes.SplitSeq(added, []byte("\n")) {
		var frame struct{ Method string }
		if json.Unmarshal(line, &frame) == nil && frame.Method != "" {
			methods = append(methods, frame.Method)
		}
	}
	return methods
}

func TestProcessCodexRelaunchUnretiredWriterActualCLI(t *testing.T) {
	f := processCodexRelaunchFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "none", "--", "hold"))
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.TurnID != "" })
	before, _ := f.store.LoadReadOnly()
	wireBefore, _ := os.ReadFile(f.trace)
	pane, _ := before.Pane(old.Binding.PaneUID)
	child := pane.Status.Activation.Process.Child
	// Keep this an owner-only loss fixture. Freeze our exact child and its
	// supervisor until release, so EOF or forced retirement cannot turn the
	// negative into the both-absent recovery case under a slow runner.
	current, supervisorPID, err := localipc.Process(child.PID)
	if err != nil || current != child {
		t.Fatal("fixture child missing before freeze", err)
	}
	supervisor, parent, err := localipc.Process(supervisorPID)
	if err != nil || parent != first.cmd.Process.Pid {
		t.Fatal("fixture supervisor is not owned by this invocation", err)
	}
	if err = syscall.Kill(child.PID, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	if err = syscall.Kill(supervisorPID, syscall.SIGSTOP); err != nil {
		_ = syscall.Kill(child.PID, syscall.SIGCONT)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if current, _, err := localipc.Process(child.PID); err == nil && current == child {
			_ = syscall.Kill(child.PID, syscall.SIGKILL)
		}
		if current, _, err := localipc.Process(supervisorPID); err == nil && current == supervisor {
			_ = syscall.Kill(supervisorPID, syscall.SIGCONT)
		}
	})
	// A missing owner with a live child still has no authority for a new writer.
	_ = first.cmd.Process.Signal(syscall.SIGKILL)
	_ = first.cmd.Wait()
	first.done = true
	if current, _, err := localipc.Process(child.PID); err != nil || current != child {
		t.Fatal("fixture child must remain alive before relaunch", err)
	}
	out, err := exec.CommandContext(ctx, f.binary, "agent", "relaunch", first.ref, "--model", "new-model", "--yes").CombinedOutput()
	if err == nil {
		t.Fatalf("unretired owner accepted: %s", out)
	}
	after, _ := f.store.LoadReadOnly()
	wire, _ := os.ReadFile(f.trace)
	if changes := refusedAgentChanges(t, before, after, old.Binding.AgentUID); len(changes) > 0 || !bytes.Equal(wireBefore, wire) {
		t.Fatalf("unretired writer mutated Registry/provider: %s", changes)
	}
	if strings.Count(string(wire), "initialize") != 2 || bytes.Contains(wire, []byte("thread/resume")) {
		t.Fatalf("new writer started: %s", wire)
	}
	if err = syscall.Kill(child.PID, syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	if err = syscall.Kill(supervisorPID, syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	waitCodexCreate(t, ctx, func() bool { identity, _, err := localipc.Process(child.PID); return err != nil || identity != child })
}

func TestProcessCodexRelaunchActiveWriterFailureActualCLI(t *testing.T) {
	f := processCodexRelaunchFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeCodex, "--profile", "none", "--model", "stub-model", "--", "first task"))
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ThreadID != "" && r.TurnID == "" })
	first.shutdown(t)
	before, _ := f.store.LoadReadOnly()
	previous, _ := before.Agent(old.Binding.AgentUID)
	path := filepath.Join(f.root, "codex-provider.py")
	raw, _ := os.ReadFile(path)
	source := strings.Replace(string(raw), "elif method=='thread/resume':\n  reply({'thread':{'id':'process-thread'},'model':model,'reasoningEffort':effort,'sandbox':sandbox,'approvalPolicy':approval})", "elif method=='thread/resume':emit({'id':n['id'],'error':{'code':-32600,'message':'thread has an active writer'}})", 1)
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, f.binary, "agent", "relaunch", first.ref, "--model", "rejected-model").CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("active writer")) || !bytes.Contains(out, []byte("-32600")) || !bytes.Contains(out, []byte("recover with:")) || bytes.Contains(out, []byte("-- <prompt>")) {
		t.Fatalf("active writer refusal %v %s", err, out)
	}
	after, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := after.Agent(old.Binding.AgentUID)
	pane, _ := processResumePane(after, old.Binding.AgentUID)
	if agent.Status.Phase != coremetadata.PhaseOffline || !reflect.DeepEqual(agent.Metadata.Annotations, previous.Metadata.Annotations) || pane.Status.ProcessSession.ThreadID != old.ThreadID || !pane.Status.Activation.IsZero() {
		t.Fatalf("failed launch lost previous recipe/conversation: %+v %s", agent, out)
	}
	wire, _ := os.ReadFile(f.trace)
	if strings.Count(string(wire), "thread/start") != 1 || strings.Count(string(wire), "thread/resume") != 1 || strings.Count(string(wire), "turn/start") != 1 {
		t.Fatalf("failure created another conversation/turn: %s", wire)
	}
}

// This fixture models the existing ResumeThreadWithSettings barrier: a resume
// loads the saved settings, an update applies changed values, and a second
// resume echoes them. No no-op probe is sent to the old writer.
func processCodexRelaunchFixture(t *testing.T) processCreateCLI {
	f := processResumeCLIFixture(t, aiModeCodex)
	path := filepath.Join(f.root, "codex-provider.py")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Replace(string(raw), "turn=0", "model='stub-model'\neffort='low'\nsandbox={'type':'readOnly'}\napproval='on-request'\nturn=0", 1)
	source = strings.Replace(source, "elif method in ('thread/start','thread/resume'):", `elif method=='thread/resume':
  reply({'thread':{'id':'process-thread'},'model':model,'reasoningEffort':effort,'sandbox':sandbox,'approvalPolicy':approval})
 elif method=='thread/settings/update':
  p=n['params'];model=p.get('model',model);effort=p.get('effort',effort);sandbox=p.get('sandboxPolicy',sandbox);approval=p.get('approvalPolicy',approval);reply({})
 elif method=='thread/start':`, 1)
	if err = os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return f
}
