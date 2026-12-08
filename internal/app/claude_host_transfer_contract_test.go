package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

const (
	transferFixtureSession = "fixture-conversation"
	transferFixtureBefore  = "{\"type\":\"user\",\"message\":{\"content\":\"earlier context\"}}\n"
	transferFixtureAfter   = "{\"type\":\"assistant\",\"message\":{\"content\":\"continued earlier context\"}}\n"
	transferFixtureBarrier = "wire observation barrier"
)

func TestClaudeOwnedTransferKeepsConversationAndExactSocketEvidence(t *testing.T) {
	root := shortTempDomain(t)
	for key, value := range map[string]string{
		"HOME": root, "XDG_STATE_HOME": root, "XDG_CONFIG_HOME": root, "XDG_CACHE_HOME": root,
		"CLAUDE_CONFIG_DIR": root, "TMUX": "", "TMUX_PANE": "", "TMUX_TMPDIR": root,
	} {
		t.Setenv(key, value)
	}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "PROJMUX_") || strings.HasPrefix(key, "__PROJMUX_") {
			t.Setenv(key, "")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "source.sock")
	transcript := filepath.Join(root, transferFixtureSession+".jsonl")
	args := []string{"-test.run=^TestClaudeTransferContractProvider$", "--"}
	native := exec.CommandContext(ctx, executable, append(append([]string{}, args...), "source", transcript, socket)...)
	native.Stderr = os.Stderr
	hold, err := native.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	ready, err := native.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := native.Start(); err != nil {
		t.Fatal(err)
	}
	retired := false
	t.Cleanup(func() {
		_ = hold.Close()
		if !retired {
			_ = native.Wait()
		}
	})
	if line, err := bufio.NewReader(ready).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("native fixture did not publish its socket: %q, %v", line, err)
	}
	sourceBirth, _, err := localipc.Process(native.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	sourceSocket := exactTransferSocket(t, ctx, socket, sourceBirth)
	sourceTranscript, err := os.ReadFile(transcript)
	if err != nil || string(sourceTranscript) != transferFixtureBefore {
		t.Fatalf("source transcript: %q, %v", sourceTranscript, err)
	}

	h := newSessionRefHarness(t, aiModeClaude)
	db := store.NewStore(store.PathFor(root))
	mut := store.DefaultMutator()
	original, err := db.Update(func(reg *m.Registry) error {
		*reg = h.registry.Clone()
		agent, _ := reg.Agent(h.agentUID)
		agent.Spec.Workspace.CWD, agent.Status.Phase = root, m.PhaseRunning
		// Model the pending launch established by create with an initial
		// payload. A provider acknowledgement cannot refine an unrequested one.
		agent.Status.Activation = m.AgentActivation{State: m.ActivationPending, ObservedAt: time.Now().UTC()}
		if err := mut.RecordClaudeProcess(reg, h.paneUID, h.agentUID, h.envGeneration, sourceBirth); err != nil {
			return err
		}
		if _, _, err := mut.RecordAgentSessionRef(reg, h.agentUID, m.AgentSessionObservation{Provider: aiModeClaude, SessionID: transferFixtureSession}); err != nil {
			return err
		}
		if _, err := mut.SetAgentActivation(reg, h.agentUID, m.ActivationAcknowledged, "provider-hook", ""); err != nil {
			return err
		}
		_, err := mut.SetAgentInteraction(reg, h.agentUID, m.InteractionIdle, "provider-hook")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	load := func() m.Registry {
		t.Helper()
		reg, err := db.LoadReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		return reg
	}
	before := load()
	agent, _ := before.Agent(h.agentUID)
	pane, _ := before.Pane(h.paneUID)
	window, _ := before.Window(agent.Metadata.OwnerUID())
	if pane.Status.Activation.Claude.Process != sourceBirth || agent.Status.SessionRef.ConversationID() != transferFixtureSession ||
		agent.Status.Activation.State != m.ActivationAcknowledged || agent.EffectiveInteraction(time.Now()).Kind != m.InteractionIdle {
		t.Fatalf("source was not durably projected: %+v, %+v", agent.Status, pane.Status.Activation)
	}
	cmd := New().agent
	cmd.loadRegistry = db.LoadReadOnly
	cmd.rebind.create.store = &resourceStore{load: db.LoadReadOnly, update: db.Update, mutator: store.DefaultMutator, stateDir: func() (string, error) { return root, nil }}
	// The fixture does not run tmux. An absent mirror alone must not
	// authorize a transfer while the independently measured writer lives.
	cmd.managedPaneLive = func(tmuxTransport, string) (bool, error) { return false, nil }
	request := agentRelaunchRequest{host: "process", socket: deleteSocketFlags{socketPath: filepath.Join(root, "unused-tmux.sock")}, prompt: []string{"continue"}}
	source := tmuxRelaunchSource{conversation: processhost.TmuxConversationSource{
		Project: window.Metadata.OwnerUID(), Window: window.Metadata.UID, Agent: h.agentUID, Pane: h.paneUID,
		Generation: pane.Status.Activation.Generation, Operation: pane.Status.Activation.OperationID,
		RuntimeID: pane.Status.Activation.RuntimeID, Session: agent.Status.SessionRef.ConversationID(),
	}, process: sourceBirth, request: request}
	if err := cmd.verifyTmuxTransferRetirement(h.paneUID, sourceBirth, request); err == nil || !strings.Contains(err.Error(), "old Claude writer remains alive") {
		t.Fatalf("live native source was not fenced: %v", err)
	}
	if !reflect.DeepEqual(load(), before) || exactTransferSocket(t, ctx, socket, sourceBirth) != sourceSocket {
		t.Fatal("retirement refusal changed the native source binding or socket")
	}
	if err := hold.Close(); err != nil {
		t.Fatal(err)
	}
	err = native.Wait()
	retired = true
	if err != nil {
		t.Fatal(err)
	}
	retiredReg, err := db.Update(func(reg *m.Registry) error { return mut.DeletePane(reg, h.paneUID) })
	if err != nil {
		t.Fatal(err)
	}
	old, _ := retiredReg.Agent(h.agentUID)
	source.retired = old.Clone()
	result := &agentHostTransferResult{}
	cmd.hostTransferContext, cmd.hostTransferResult = ctx, result
	lifetime, end, release := cmd.hostTransferLifetime()
	defer release()
	provider := processhost.Command{Path: executable, Args: append(args, "target", transcript), Dir: root,
		Env: []string{"HOME=" + root, "XDG_STATE_HOME=" + root, "XDG_CONFIG_HOME=" + root, "GORACE=atexit_sleep_ms=0"}}
	err = cmd.startTmuxTransfer(lifetime, end, original, source, processRelaunchRecipe{workspace: agent.Spec.Workspace}, provider, agentSettingsLaunch{}, agentRelaunchResult{}, io.Discard, io.Discard)
	if err != nil || result.Owned == nil {
		t.Fatalf("isolated transfer: %v", err)
	}
	owned := result.Owned
	t.Cleanup(func() {
		owned.Cancel()
		_ = owned.Wait(context.Background())
	})
	binding := owned.Target.Binding
	var snapshot processhost.Snapshot
	processCLIUntil(t, ctx, func() bool {
		snapshot, err = owned.Target.Handle.Observe(binding)
		return err == nil && snapshot.State == "ready" && snapshot.Session == transferFixtureSession && snapshot.Turn == ""
	})
	if err := owned.synchronization.changed(snapshot); err != nil {
		t.Fatal(err)
	}
	after := load()
	current, _ := after.Agent(h.agentUID)
	target, _ := after.Pane(binding.Pane)
	activation := target.Status.Activation.Process
	if binding.Pane == h.paneUID || binding.Generation == source.conversation.Generation || current.Metadata.OwnerUID() != agent.Metadata.OwnerUID() ||
		current.Status.PaneRef != binding.Pane || !current.Status.SessionRef.SameConversation(agent.Status.SessionRef) ||
		current.Status.Activation.State != m.ActivationAcknowledged || activation == nil || activation.Binding != metadataProcessBinding(binding) {
		t.Fatalf("target did not durably project the same conversation: %+v, %+v", current.Status, target.Status)
	}
	child, _, err := localipc.Process(snapshot.PID)
	if err != nil || child != activation.Child || child == sourceBirth {
		t.Fatalf("target child birth not projected: %+v vs %+v, %v", child, activation.Child, err)
	}
	host, _, err := localipc.Process(os.Getpid())
	if err != nil || host != activation.HostProcess {
		t.Fatalf("target host birth not projected: %+v vs %+v, %v", host, activation.HostProcess, err)
	}
	address := processClaudeHostSocket(db.Path(), binding.Pane, binding.Generation)
	targetSocket := exactTransferSocket(t, ctx, address, host)
	if sourceSocket.Device == targetSocket.Device && sourceSocket.Inode == targetSocket.Inode {
		t.Fatal("target reused the still-linked source inode")
	}
	view, ok := observeProcessHostOwner(after, db.Path(), target.Clone())
	if !ok || view.Binding != binding || view.Child != child || view.State != "ready" || view.Turn ||
		target.Status.ProcessSession.TurnID != "" {
		t.Fatalf("exact target was not idle: %+v", view)
	}
	raw, err := os.ReadFile(transcript)
	if err != nil || string(raw) != string(sourceTranscript)+transferFixtureAfter {
		t.Fatalf("transfer did not continue the same transcript: %q, %v", raw, err)
	}
	stale := binding
	stale.Generation = source.conversation.Generation
	refused, err := callProcessForeground(ctx, address, targetSocket, host, claudeProcessCheck{Foreground: &processForegroundRequest{
		Authority: processhost.Authority{Binding: stale, Connection: snapshot.Connection, Session: snapshot.Session},
		Action:    "turn", Operation: "stale-operation", Prompt: "must not be sent",
	}})
	if err != nil || !refused.Stale || refused.Accepted {
		t.Fatalf("retired generation was not refused: %+v, %v", refused, err)
	}
	next, err := os.ReadFile(transcript)
	if err != nil || !bytes.Equal(next, raw) || !reflect.DeepEqual(load(), after) || exactTransferSocket(t, ctx, address, host) != targetSocket {
		t.Fatal("stale request changed target transcript, binding or socket")
	}
	// The exact current writer sends a positive control after the refusal.
	// Its result comes only after the fake provider has logged every frame
	// preceding and including the barrier on the same ordered input stream.
	probe, err := callProcessForeground(ctx, address, targetSocket, host, claudeProcessCheck{Foreground: &processForegroundRequest{
		Authority: processhost.Authority{Binding: binding, Connection: snapshot.Connection, Session: snapshot.Session},
		Action:    "turn", Operation: "observe-wire", Prompt: transferFixtureBarrier,
	}})
	if err != nil || !probe.Accepted {
		t.Fatalf("exact live writer did not accept the wire barrier: %+v, %v", probe, err)
	}
	processCLIUntil(t, ctx, func() bool {
		got, err := owned.Target.Handle.Observe(binding)
		return err == nil && got.State == "ready" && got.Turn == ""
	})
	wire, err := os.ReadFile(transcript + ".wire")
	var received transferFixtureFrame
	if err != nil || json.Unmarshal(wire, &received) != nil || received.Type != "user" || received.Message.Content != transferFixtureBarrier {
		t.Fatalf("provider received something other than the single accepted barrier: %q, %v", wire, err)
	}

	owned.Cancel()
	if err := owned.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	final := load()
	offline, _ := final.Agent(h.agentUID)
	stopped, _ := final.Pane(binding.Pane)
	finalSnapshot, err := owned.Target.Handle.Wait(ctx, binding)
	receipt := stopped.Status.LastTermination
	if err != nil || finalSnapshot.Exit == nil || !m.MatchesProcessWait(metadataProcessBinding(binding), receipt) ||
		!m.SameProcessWait(receipt, offline.Status.LastTermination) || offline.Status.Phase != m.PhaseOffline ||
		receipt.Signal != finalSnapshot.Exit.Signal || (receipt.ExitCode != nil && *receipt.ExitCode != finalSnapshot.Exit.Code) {
		t.Fatalf("transfer owner did not persist its exact Wait: %+v, %+v, %v", finalSnapshot.Exit, receipt, err)
	}
	// An intervening Registry writer wins over a late rollback. Keep the
	// actual Wait and the winning row; do not seed a synthetic receipt.
	nextWorkspace := t.TempDir()
	if _, err := db.Update(func(reg *m.Registry) error {
		a, _ := reg.Agent(h.agentUID)
		a.Spec.Workspace.CWD = nextWorkspace
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	winner := load()
	_, err = db.Update(func(reg *m.Registry) error {
		return restoreTmuxTransferReservation(reg, mut, binding, current.Clone(), source.retired)
	})
	if !errors.Is(err, processhost.ErrStale) || !reflect.DeepEqual(load(), winner) {
		t.Fatalf("late rollback overwrote the competing recipe or exact Wait: %v", err)
	}
}

func exactTransferSocket(t *testing.T, ctx context.Context, path string, birth m.ProcessIdentity) localipc.SocketIdentity {
	t.Helper()
	inode, err := localipc.InspectOwnedSocket(path)
	if err != nil || inode.Inode == 0 {
		t.Fatalf("owned socket: %+v, %v", inode, err)
	}
	raw, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	peer, _, err := localipc.PeerProcess(raw.(*net.UnixConn))
	_ = raw.Close()
	after, statErr := localipc.InspectOwnedSocket(path)
	if err != nil || peer != birth || !peer.Valid() || statErr != nil || after != inode {
		t.Fatalf("kernel peer or socket identity mismatch: peer=%+v expected=%+v inode=%+v again=%+v, %v %v", peer, birth, inode, after, err, statErr)
	}
	return inode
}

type transferFixtureFrame struct {
	Type    string
	Message struct{ Content string }
}

// Re-executed only by the fixture above, with a private transcript and
// socket. The resumed provider must use the original ledger and Session ID.
func TestClaudeTransferContractProvider(t *testing.T) {
	if len(os.Args) < 5 || os.Args[2] != "--" {
		return
	}
	mode, transcript := os.Args[3], os.Args[4]
	if mode == "source" && len(os.Args) == 6 {
		ln, err := localipc.Listen(os.Args[5])
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(transcript, []byte(transferFixtureBefore), 0600); err != nil {
			t.Fatal(err)
		}
		fmt.Println("ready")
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			t.Fatal(err)
		}
		// Keep this old pathname inode linked until the parent's temp-root
		// cleanup, so the target cannot coincidentally recycle its number.
		_ = ln.Unix.Close()
		os.Exit(0)
	}
	if mode != "target" || len(os.Args) != 7 || os.Args[5] != "--resume" || os.Args[6] != transferFixtureSession {
		t.Fatal("provider was not resumed on the original session")
	}
	data, err := os.ReadFile(transcript)
	if err != nil || string(data) != transferFixtureBefore {
		t.Fatalf("original transcript missing: %q, %v", data, err)
	}
	input := bufio.NewScanner(os.Stdin)
	if !input.Scan() {
		t.Fatal("no transfer input")
	}
	var frame transferFixtureFrame
	if err := json.Unmarshal(input.Bytes(), &frame); err != nil || frame.Type != "user" || frame.Message.Content != "continue" {
		t.Fatalf("unexpected transfer input: %+v, %v", frame, err)
	}
	out, err := os.OpenFile(transcript, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.WriteString(out, transferFixtureAfter)
	if err := errors.Join(err, out.Close()); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":%q}\n", transferFixtureSession)
	fmt.Printf("{\"type\":\"result\",\"subtype\":\"success\",\"session_id\":%q}\n", transferFixtureSession)
	for input.Scan() {
		wire, err := os.OpenFile(transcript+".wire", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = fmt.Fprintln(wire, input.Text())
		if err := errors.Join(err, wire.Close()); err != nil {
			t.Fatal(err)
		}
		frame = transferFixtureFrame{}
		if err := json.Unmarshal(input.Bytes(), &frame); err != nil {
			t.Fatal(err)
		}
		if frame.Type == "user" && frame.Message.Content == transferFixtureBarrier {
			fmt.Printf("{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":%q}\n", transferFixtureSession)
			fmt.Printf("{\"type\":\"result\",\"subtype\":\"success\",\"session_id\":%q}\n", transferFixtureSession)
		}
	}
	if err := input.Err(); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}
