package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// processClaudeReplyProvider is the fixture provider with one more prompt: it
// runs the public `agent message send` in a child of its own, the only caller
// a helper accepts an explicit reply from, and records that child's result.
func processClaudeReplyProvider(root, _ string) processhost.Command {
	branch := `  elif prompt.startswith('send-reply '):
   clean={k:v for k,v in os.environ.items() if not k.startswith(('XDG_','PROJMUX','TMUX','__PROJMUX'))}
   p=subprocess.run([os.environ['PMX_TEST_PROCESS_BINARY'],'internal','test-explicit-reply']+json.loads(prompt[len('send-reply '):]),env=clean,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=60)
   out=os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],'reply-result')
   open(out+'.tmp','w').write(json.dumps({'exit':p.returncode,'output':(p.stdout+p.stderr).decode()}));os.replace(out+'.tmp',out)
   emit({'type':'result','subtype':'success','session_id':'process-session'})
  elif prompt=='register-again':
`
	script := strings.Replace(processClaudeProviderFixture, "  elif prompt=='register-again':\n", branch, 1)
	return processhost.Command{Path: "python3", Args: []string{"-u", "-c", script}, Env: append(os.Environ(), "HOME="+root), Dir: root}
}

// runClaudeProcessExplicitReplyChild is `agent message send` over the
// fixture's own state directory: args are the Registry path, then the public
// argv.
func runClaudeProcessExplicitReplyChild(args []string) error {
	if len(args) < 2 {
		return errors.New("test reply child requires a registry path and argv")
	}
	registryPath := args[0]
	stateDir := filepath.Dir(filepath.Dir(registryPath))
	command := newAgentCommand()
	command.messagePaths = defaultAgentMessagePaths(config.Paths{ConfigDir: stateDir, StateDir: stateDir})
	command.messageStore = newAgentMessageStore(stateDir)
	command.messageRoute = liveAgentMessageRouteResolver{registryPath: command.messagePaths.registryPath}
	command.loadRegistry = command.messagePaths.loadRegistry
	command.messageRelease = func(string) error { return nil }
	command.mirror = nil
	return command.runMessageSend(args[1:], os.Stdout, os.Stderr)
}

// processClaudeHelperRoute is the route of the helper registered now.
func processClaudeHelperRoute(t *testing.T, f *processClaudeFixture, proof claudeProcessProof) coremetadata.AgentRouteRef {
	t.Helper()
	reg, err := f.store.LoadDegradedReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	route, reason := processClaudeRouteResolver(f.path, proof)(reg, f.binding.Agent)
	if reason != "" {
		t.Fatal(reason)
	}
	return route
}

// replaceProcessClaudeHelper starts a new lease helper in the same provider
// session, as compact does, and returns the new helper's route.
func replaceProcessClaudeHelper(t *testing.T, f *processClaudeFixture, proof claudeProcessProof, previous coremetadata.AgentRouteRef) coremetadata.AgentRouteRef {
	t.Helper()
	f.turn(t, "registration-replacement", "register-again")
	var route coremetadata.AgentRouteRef
	f.wait(t, func(s processhost.Snapshot) bool {
		reg, err := f.store.LoadDegradedReadOnly()
		if err != nil || s.Turn != "" {
			return false
		}
		next, reason := processClaudeRouteResolver(f.path, proof)(reg, f.binding.Agent)
		if reason != "" || next.Same(previous) || !probeClaudeRegistrationLease(f.path, next) {
			return false
		}
		route = next
		return true
	})
	if route.SessionIncarnation() != previous.SessionIncarnation() {
		t.Fatal("replacement helper left the provider session")
	}
	return route
}

func processClaudeReplyBroker(t *testing.T, f *processClaudeFixture, proof claudeProcessProof) *liveClaudeDialogueBroker {
	t.Helper()
	broker, err := newLiveClaudeDialogueBroker(f.path)
	if err != nil {
		t.Fatal(err)
	}
	broker.resolveRoute = processClaudeRouteResolver(f.path, proof)
	return broker
}

// A process Claude whose helper was replaced answers, through the replacement
// that is really running, the message its previous helper received.
func TestClaudeProcessReplacedHelperAnswersStoredOriginal(t *testing.T) {
	replier := newProcessClaudeFixture(t, processClaudeReplyProvider)
	replierProof := replier.proof(t)
	sender := newProcessClaudeFixtureAt(t, nil, replier.path)
	senderProof := sender.proof(t)
	replier.turn(t, "first", "ordinary")
	replier.wait(t, func(s processhost.Snapshot) bool { return s.Turn == "" })
	sender.turn(t, "first", "ordinary")
	sender.wait(t, func(s processhost.Snapshot) bool { return s.Turn == "" })
	previous := processClaudeHelperRoute(t, replier, replierProof)
	senderRoute := processClaudeHelperRoute(t, sender, senderProof)

	store := messagestore.NewStore(filepath.Dir(filepath.Dir(replier.path)))
	now := time.Now().UTC()
	envelope := dialogueForRoute("message-before-replacement", previous, now)
	envelope.BrokerEnvelope.Source = publicMessageRoute(senderRoute)
	envelope.Deadline, envelope.BrokerEnvelope.Deadline = now.Add(5*time.Minute), now.Add(5*time.Minute)
	original := *envelope.BrokerEnvelope
	if _, _, err := store.PutAccepted(original, "claude-coordination"); err != nil {
		t.Fatal(err)
	}
	target, _ := claudeadapter.TargetForRoute(previous)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	response, err := requestClaudeCoordination(ctx, replier.path, previous, claudeCoordinationRequest{
		Version: claudeCoordinationVersion, Operation: "submit", Target: target, Envelope: &envelope})
	cancel()
	if err != nil || response.Delivery.State != agentdelivery.StateDelivered {
		t.Fatalf("previous helper did not receive the original: %+v %v", response, err)
	}
	answerProcessEndpointQuestion(t, replier)
	replier.wait(t, func(s processhost.Snapshot) bool { return s.Turn == "" })

	replaceProcessClaudeHelper(t, replier, replierProof, previous)

	argv, err := json.Marshal([]string{replier.path, "uid:" + sender.binding.Agent, "--source", "uid:" + replier.binding.Agent,
		"--reply-to", original.MessageRef, "--message-ref", "reply-after-replacement", "--", "answer after the replacement"})
	if err != nil {
		t.Fatal(err)
	}
	replier.turn(t, "reply-turn", "send-reply "+string(argv))
	var result struct {
		Exit   int    `json:"exit"`
		Output string `json:"output"`
	}
	replier.wait(t, func(s processhost.Snapshot) bool {
		raw, err := os.ReadFile(filepath.Join(replier.root, "reply-result"))
		return err == nil && json.Unmarshal(raw, &result) == nil && s.Turn == ""
	})
	if result.Exit != 0 {
		t.Fatalf("replacement helper's reply refused: exit=%d %s", result.Exit, result.Output)
	}
	reply, found, err := store.Reply(original.MessageRef)
	if err != nil || !found || reply.Envelope.MessageRef != "reply-after-replacement" || reply.Envelope.ReplyTo != original.MessageRef ||
		reply.Envelope.Target.AgentUID != sender.binding.Agent || reply.Delivery.State != coremessage.StateDelivered {
		t.Fatalf("reply not stored and delivered: %+v %+v found=%t err=%v output=%s", reply.Envelope, reply.Delivery, found, err, result.Output)
	}
	answerProcessEndpointQuestion(t, sender)
	sender.wait(t, func(s processhost.Snapshot) bool { return s.Turn == "" })
}

// storedProcessClaudeOriginal is a delivered original in the durable store,
// addressed to route's Agent and answered to itself.
func storedProcessClaudeOriginal(t *testing.T, broker *liveClaudeDialogueBroker, ref string, route coremetadata.AgentRouteRef) coremessage.Envelope {
	t.Helper()
	original := *dialogueForRoute(ref, route, time.Now().UTC()).BrokerEnvelope
	original.Source = original.Target
	if _, _, err := broker.store.PutAccepted(original, "claude-coordination"); err != nil {
		t.Fatal(err)
	}
	if err := broker.MarkHandoff(original); err != nil {
		t.Fatal(err)
	}
	if err := broker.MarkDelivered(original, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	return original
}

// Only the helper registered now reads the store: the replaced helper, and a
// route that differs in its lease process, registration generation, or
// provider process, are refused before any read.
func TestClaudeProcessStoredOriginalRefusesNonCurrentHelper(t *testing.T) {
	f := newProcessClaudeFixture(t, nil)
	proof := f.proof(t)
	previous := processClaudeHelperRoute(t, f, proof)
	broker := processClaudeReplyBroker(t, f, proof)
	original := storedProcessClaudeOriginal(t, broker, "original-process", previous)
	current := replaceProcessClaudeHelper(t, f, proof, previous)

	registration, err := lookupClaudeProcessRegistration(proof)
	if err != nil {
		t.Fatal(err)
	}
	changed := func(mutate func(*coremetadata.ProcessActivation, *coremetadata.ClaudeAuthorityRef)) coremetadata.AgentRouteRef {
		t.Helper()
		reg, err := f.store.LoadDegradedReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		pane, ok := reg.Pane(f.binding.Pane)
		if !ok || pane.Status.Activation.Process == nil {
			t.Fatal("fixture process activation unavailable")
		}
		activation := *pane.Status.Activation.Process
		next := *registration
		mutate(&activation, &next.Authority)
		pane.Status.Activation.Process = &activation
		route, reason := coremetadata.ResolveProcessClaudeRoute(reg, f.binding.Agent, coremetadata.ClaudeProcessRouteEvidence{
			HostInstance: f.binding.Host, PaneUID: f.binding.Pane, Generation: f.binding.Generation, SessionID: proof.Session,
			Process: next.Authority.Process, HostProcess: activation.HostProcess, Registration: next,
		}, func(coremetadata.ClaudeProcessRouteEvidence) bool { return true })
		if reason != "" {
			t.Fatal(reason)
		}
		return route
	}
	stale := map[string]coremetadata.AgentRouteRef{
		"replaced helper": previous,
		"other lease process": changed(func(_ *coremetadata.ProcessActivation, a *coremetadata.ClaudeAuthorityRef) {
			a.LeaseProcess.Start = "test:other-helper"
		}),
		"other registration generation": changed(func(_ *coremetadata.ProcessActivation, a *coremetadata.ClaudeAuthorityRef) {
			a.RegistrationGeneration = "other-registration"
		}),
		"other provider process": changed(func(activation *coremetadata.ProcessActivation, a *coremetadata.ClaudeAuthorityRef) {
			activation.Child.Start, a.Process.Start = "test:other-provider", "test:other-provider"
		}),
	}
	for name, route := range stale {
		if route.Same(current) || route.SessionIncarnation() != current.SessionIncarnation() {
			t.Fatalf("%s: fixture route is current or left the session", name)
		}
		if _, found, err := broker.StoredOriginal(original.MessageRef, route); !errors.Is(err, errClaudeHelperNotCurrent) || found {
			t.Fatalf("%s read the store: found=%t err=%v", name, found, err)
		}
		before := storeFileBytes(t, broker.store)
		got := newClaudeCoordinationHub().commitExplicitReply(explicitTestReply(original, "answer"), route, broker)
		if got.Kind != "reply-refused" || got.Reason != "broker-reply-helper-not-current" {
			t.Fatalf("%s answered: %+v", name, got)
		}
		if !bytes.Equal(before, storeFileBytes(t, broker.store)) {
			t.Fatalf("%s wrote the store", name)
		}
	}
	// Control: the helper registered now reads and answers the same original.
	if _, found, err := broker.StoredOriginal(original.MessageRef, current); err != nil || !found {
		t.Fatalf("current helper could not read the original: found=%t err=%v", found, err)
	}
	if got := newClaudeCoordinationHub().commitExplicitReply(explicitTestReply(original, "answer"), current, broker); got.Kind != "reply-accepted" {
		t.Fatalf("current helper refused: %+v", got)
	}
	// The refusal comes before the read: a store that cannot be read refuses a
	// stale route the same way, and only the current one reaches it.
	if err := os.WriteFile(broker.store.Path(), []byte("not a store"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, route := range stale {
		if _, _, err := broker.StoredOriginal(original.MessageRef, route); !errors.Is(err, errClaudeHelperNotCurrent) {
			t.Fatalf("%s reached the store: %v", name, err)
		}
	}
	if _, _, err := broker.StoredOriginal(original.MessageRef, current); err == nil || errors.Is(err, errClaudeHelperNotCurrent) {
		t.Fatalf("control: the current helper did not reach the unreadable store: %v", err)
	}
}

// A host that cannot be asked proves nothing: the helper is refused when the
// host socket is missing or does not answer.
func TestClaudeProcessStoredOriginalRefusesWithoutTheOwningHost(t *testing.T) {
	f := newProcessClaudeFixture(t, nil)
	proof := f.proof(t)
	route := processClaudeHelperRoute(t, f, proof)
	broker := processClaudeReplyBroker(t, f, proof)
	original := storedProcessClaudeOriginal(t, broker, "original-host", route)
	if _, found, err := broker.StoredOriginal(original.MessageRef, route); err != nil || !found {
		t.Fatalf("control: current helper could not read the original: found=%t err=%v", found, err)
	}
	missing := proof
	missing.Socket = filepath.Join(f.root, "missing.sock")
	silent, err := localipc.Listen(filepath.Join(f.root, "silent.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	unanswered := proof
	unanswered.Socket, unanswered.HostSocket = silent.Path, silent.Identity()
	before := storeFileBytes(t, broker.store)
	for name, unreachable := range map[string]claudeProcessProof{"missing socket": missing, "silent socket": unanswered} {
		asked := processClaudeReplyBroker(t, f, unreachable)
		if _, found, err := asked.StoredOriginal(original.MessageRef, route); !errors.Is(err, errClaudeHelperNotCurrent) || found {
			t.Fatalf("%s: helper read the store: found=%t err=%v", name, found, err)
		}
		got := newClaudeCoordinationHub().commitExplicitReply(explicitTestReply(original, "answer"), route, asked)
		if got.Kind != "reply-refused" || got.Reason != "broker-reply-helper-not-current" {
			t.Fatalf("%s: answered: %+v", name, got)
		}
	}
	if !bytes.Equal(before, storeFileBytes(t, broker.store)) {
		t.Fatal("a refused reply wrote the store")
	}
}
