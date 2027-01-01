package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// stopIfIdleCLI is one detached process Agent of a copied product binary and a
// fake provider that answers what an idle check asks.
type stopIfIdleCLI struct {
	processCreateCLI
	t      *testing.T
	ctx    context.Context
	client *projmux.Client
	ref    string
}

func newStopIfIdleCLI(t *testing.T, ctx context.Context, provider string) stopIfIdleCLI {
	t.Helper()
	f := deferredResumeCLIFixture(t, provider)
	name := "provider.py"
	if provider == aiModeCodex {
		name = "codex-provider.py"
	}
	script := filepath.Join(f.root, name)
	raw, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	patched := string(raw)
	if provider == aiModeCodex {
		patched = patchFixture(t, patched, "reply({'thread':{'id':'process-thread'},", "reply({'thread':{'id':'process-thread','path':os.path.join(os.environ['HOME'],'rollout.jsonl')},")
		patched = patchFixture(t, patched, " elif method=='turn/start':\n", ` elif method=='thread/loaded/list':reply({'data':['process-thread'],'nextCursor':None})
 elif method=='thread/backgroundTerminals/list':reply({'data':[]})
 elif method=='turn/start':
  open(os.path.join(os.environ['HOME'],'rollout.jsonl'),'a').write('{}\n')
`)
	} else {
		patched = patchFixtureAll(t, patched, "'subtype':'init',", "'subtype':'init','model':'stub-model','permissionMode':'default',")
	}
	if err = os.WriteFile(script, []byte(patched), 0600); err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: filepath.Join(f.root, "config", "projmux"), StateDir: filepath.Dir(filepath.Dir(f.store.Path())), ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"}
	first := startResumeCLIInvocation(t, ctx, f, f.args(args...))
	awaitProcessConversationConfirmed(t, ctx, f, first.ref)
	first.shutdown(t)
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	if provider == aiModeClaude {
		// The owner reads a resumed conversation's schedules from it.
		reg, err := f.store.LoadReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		agent, _ := reg.Agent(strings.TrimPrefix(first.ref, "uid:"))
		transcript := claudeAgentTranscriptPath(*agent)
		if err = os.MkdirAll(filepath.Dir(transcript), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(transcript, []byte("{}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cleanupDetachedResume(t, f, first.ref)
	return stopIfIdleCLI{processCreateCLI: f, t: t, ctx: ctx, client: client, ref: first.ref}
}

func (s stopIfIdleCLI) resume() {
	s.t.Helper()
	detachedResumeCLI(s.t, s.ctx, s.processCreateCLI, "agent", "resume", s.ref, "--detach", "--", "continue dialogue")
}

func (s stopIfIdleCLI) process() core.AgentProcessSnapshot {
	s.t.Helper()
	snapshot, err := s.client.ReadAgentProcess(s.ctx, core.AgentProcessRequest{Agent: s.ref})
	if err != nil {
		s.t.Fatal(err)
	}
	return snapshot
}

// rest waits until the owner reports nothing that keeps the Agent at work.
func (s stopIfIdleCLI) rest() {
	s.t.Helper()
	idle := defaultProcessIdleLookup()
	for {
		reg, err := s.store.LoadReadOnly()
		if err != nil {
			s.t.Fatal(err)
		}
		agent, _ := reg.Agent(strings.TrimPrefix(s.ref, "uid:"))
		pane, _ := reg.Pane(agent.Status.PaneRef)
		report, answered := idle(reg, *pane)
		if answered && len(report.Blockers) == 0 {
			return
		}
		select {
		case <-s.ctx.Done():
			s.t.Fatalf("the Agent never rested: answered=%v %+v", answered, report)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (s stopIfIdleCLI) stop(accept ...core.AgentIdleBlockerKind) (core.StopAgentIfIdleResult, error) {
	return s.client.StopAgentIfIdle(s.ctx, core.StopAgentIfIdleRequest{Ref: s.ref, Accept: accept})
}

// holds counts the turns that the provider was given and keeps open.
func (s stopIfIdleCLI) holds() (count int) {
	s.t.Helper()
	raw, err := os.ReadFile(s.trace)
	if err != nil {
		s.t.Fatal(err)
	}
	for line := range bytes.SplitSeq(raw, []byte("\n")) {
		var frame struct {
			Type    string `json:"type"`
			Method  string `json:"method"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
			Params struct {
				Input []struct {
					Text string `json:"text"`
				} `json:"input"`
			} `json:"params"`
		}
		if json.Unmarshal(line, &frame) != nil {
			continue
		}
		if frame.Type == "user" && string(frame.Message.Content) == `"hold"` ||
			frame.Method == "turn/start" && len(frame.Params.Input) == 1 && frame.Params.Input[0].Text == "hold" {
			count++
		}
	}
	return count
}

func (s stopIfIdleCLI) refusedForATurn(result core.StopAgentIfIdleResult, err error) {
	s.t.Helper()
	var refusal *projmux.Refusal
	if !errors.As(err, &refusal) || refusal.Code != projmux.CodeStopAgentNotIdle || result.Stopped || len(result.Blockers) == 0 ||
		result.Blockers[0] != (core.AgentIdleBlocker{Kind: core.AgentIdleBlockerTurn, Count: 1}) {
		s.t.Fatalf("stop of a working Agent: %+v %v", result, err)
	}
}

// StopAgentIfIdle through the real owner and its socket: a working Agent is left
// at work, and a turn sent at the moment of the stop is never cut.
func TestSDKStopAgentIfIdleActualCLI(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			s := newStopIfIdleCLI(t, ctx, provider)
			s.resume()
			s.rest()
			hold := func() error {
				accepted, err := s.client.StartTurn(ctx, core.TurnRequest{Ref: s.ref, Text: "hold"})
				if err == nil && !accepted.Accepted {
					t.Errorf("turn neither accepted nor refused: %+v", accepted)
				}
				return err
			}
			interrupt := func() {
				t.Helper()
				request := core.TurnRequest{Ref: s.ref}
				if provider == aiModeClaude {
					request.Via = "stop-if-idle-test"
				}
				if _, err := s.client.InterruptTurn(ctx, request); err != nil {
					t.Fatal(err)
				}
				s.rest()
			}

			// A working Agent says so and keeps its turn.
			if err := hold(); err != nil {
				t.Fatal(err)
			}
			before := s.process()
			s.refusedForATurn(s.stop(core.AgentIdleBlockerCron, core.AgentIdleBlockerSettings))
			if after := s.process(); !after.Running || after.Binding != before.Binding || after.State != "ready" {
				t.Fatalf("the refused stop changed the Agent: %+v", after)
			}
			interrupt()

			// The turn and the stop meet, either a little ahead.
			turns, stops := 0, 0
			for _, lead := range []time.Duration{0, -2, 2, -5, 5, -10, 10, -20, 20, -30} {
				lead *= time.Millisecond
				given := s.holds()
				var turnErr, stopErr error
				var result core.StopAgentIfIdleResult
				var wait sync.WaitGroup
				wait.Go(func() { time.Sleep(max(-lead, 0)); turnErr = hold() })
				wait.Go(func() { time.Sleep(max(lead, 0)); result, stopErr = s.stop() })
				wait.Wait()
				given = s.holds() - given
				if turnErr == nil {
					turns++
					s.refusedForATurn(result, stopErr)
					if now := s.process(); !now.Running || given != 1 {
						t.Fatalf("lead %s: an accepted turn was cut: given %d, %+v", lead, given, now)
					}
					interrupt()
					continue
				}
				stops++
				if stopErr != nil || !result.Stopped || result.Termination == nil || given != 0 {
					t.Fatalf("lead %s: turn refused with %v, given %d; stop %+v %v", lead, turnErr, given, result, stopErr)
				}
				s.resume()
				s.rest()
			}
			t.Logf("turn first %d, stop first %d", turns, stops)

			result, err := s.stop()
			if err != nil || !result.Stopped {
				t.Fatalf("stop of an idle Agent: %+v %v", result, err)
			}
			reg, err := s.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			if pane, _ := reg.Pane(result.PaneUID); !pane.Status.Activation.IsZero() || !pane.Status.ProcessSession.StopRequested {
				t.Fatalf("stop not recorded: %+v", pane.Status)
			}
			requireNoOwnerErrorOutcome(t, s.store.Path())
		})
	}
}

// lateAcceptStore accepts a message only once ready returns, so that a send which
// found its target awake is accepted during the sleep.
type lateAcceptStore struct {
	*messagestore.Store
	ready    func() error
	accepted chan<- struct{}
}

func (s lateAcceptStore) PutAccepted(envelope coremessage.Envelope, adapter string) (messagestore.Record, bool, error) {
	if err := s.ready(); err != nil {
		return messagestore.Record{}, false, err
	}
	defer close(s.accepted)
	return s.Store.PutAccepted(envelope, adapter)
}

// A message accepted while the provider goes to sleep, before anything waits to
// wake it, is not lost to a conditional stop: the stop is refused and the
// message wakes the Agent.
func TestSDKStopAgentIfIdleKeepsAMessageThatWakesActualCLI(t *testing.T) {
	product := os.Getenv("PMX_TEST_CLAUDE_REGRESSION_CLI")
	if product == "" {
		if os.Getenv("PMX_TEST_CLI") != "" {
			t.Fatal("missing tagged regression CLI; refusing ordinary CLI fallback")
		}
		t.Skip("set PMX_TEST_CLAUDE_REGRESSION_CLI to the tagged copied CLI")
	}
	t.Setenv("PMX_TEST_CLI", product)
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			s := newStopIfIdleCLI(t, ctx, provider)
			// The provider lingers after the end of its input, which a sleep closes.
			name := "provider.py"
			if provider == aiModeCodex {
				name = "codex-provider.py"
			}
			script, ended := filepath.Join(s.root, name), filepath.Join(s.root, "input-ended")
			raw, err := os.ReadFile(script)
			if err != nil {
				t.Fatal(err)
			}
			lingering := "import signal\nsignal.signal(signal.SIGTERM,signal.SIG_IGN)\n" + string(raw) +
				"\nopen(os.path.join(os.environ['HOME'],'input-ended'),'w').close()\n__import__('time').sleep(1.5)\n"
			if err = os.WriteFile(script, []byte(lingering), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PMX_TEST_AGENT_IDLE_SLEEP", "1s")
			s.resume()
			s.rest()

			stateDir := filepath.Dir(filepath.Dir(s.store.Path()))
			store := messagestore.NewStore(stateDir)
			poll := func(condition func() bool) error {
				for !condition() {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(2 * time.Millisecond):
					}
				}
				return nil
			}
			accepted, sent := make(chan struct{}), make(chan error, 1)
			sender := agentmessages.New(agentmessages.Options{RegistryPath: s.store.Path(), StateDir: stateDir, LoadRegistry: s.store.LoadReadOnly})
			sender.Store = lateAcceptStore{Store: store, accepted: accepted, ready: func() error {
				return poll(func() bool { _, err := os.Stat(ended); return err == nil })
			}}
			go func() {
				_, err := sender.Send(ctx, agentmessages.SendRequest{Source: s.ref, Target: s.ref, Text: "wake up", MessageRef: "wake", TTL: time.Minute})
				sent <- err
			}()
			select {
			case <-accepted:
			case err := <-sent:
				t.Fatalf("not accepted: %v", err)
			}

			result, err := s.stop()
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || refusal.Code != projmux.CodeStopAgentNotIdle || result.Stopped ||
				!reflect.DeepEqual(result.Blockers, []core.AgentIdleBlocker{{Kind: core.AgentIdleBlockerMessage, Count: 1}}) {
				t.Fatalf("stop with a message that wakes: %+v %v", result, err)
			}
			if err = <-sent; err != nil {
				t.Fatalf("the message was lost: %v", err)
			}
			if err = poll(func() bool {
				record, _, err := store.Get("wake")
				if err == nil && record.Delivery.State.Terminal() && record.Delivery.State != coremessage.StateDelivered {
					t.Fatalf("the message was lost: %+v", record.Delivery)
				}
				return err == nil && record.Delivery.State == coremessage.StateDelivered
			}); err != nil {
				t.Fatalf("the message was not delivered: %v", err)
			}
		})
	}
}

// The owner takes a send under way, and every message not yet delivered, for
// work, and holds off new sends until it has decided.
func TestStopIdleProcessCountsMessagesUnderTheDispatchLock(t *testing.T) {
	registryPath := filepath.Join(t.TempDir(), "metadata", "registry.json")
	store := messagestore.NewNonblockingStore(filepath.Dir(filepath.Dir(registryPath)))
	binding := processhost.Binding{Agent: "agent", Pane: "pane", Generation: "generation"}
	awake := func(processhost.Binding) (processhost.Snapshot, error) { return processhost.Snapshot{}, nil }
	held := func() (got []int) {
		t.Helper()
		if err := stopIdleProcess(registryPath, binding, awake, func(held processhost.WaitingMessages) error { got = append(got, held(false)); return nil }); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := held(); !reflect.DeepEqual(got, []int{0}) {
		t.Fatalf("nothing waits: %v", got)
	}
	if err := stopIdleProcess(registryPath, binding, awake, func(processhost.WaitingMessages) error {
		if unlock, err := store.LockTargetDispatch(binding.Agent, 0); !errors.Is(err, messagestore.ErrBusy) {
			unlock()
			t.Error("a send could begin during the decision")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	unlock, err := store.LockTargetDispatch(binding.Agent, 0)
	if err != nil {
		t.Fatal("the lock was kept", err)
	}
	if got := held(); !reflect.DeepEqual(got, []int{1}) {
		t.Fatalf("a send under way: %v", got)
	}
	unlock()

	// The dispatch lock keeps no message from being accepted, to the Agent or
	// from it, so the count is that of the moment it is asked for.
	own := coremessage.Route{AgentUID: binding.Agent, PaneUID: binding.Pane, ActivationGeneration: binding.Generation, Provider: "claude", Incarnation: "own"}
	peer := coremessage.Route{AgentUID: "peer", PaneUID: "peer-pane", ActivationGeneration: "peer-generation", Provider: "codex", Incarnation: "peer"}
	if err := stopIdleProcess(registryPath, binding, awake, func(held processhost.WaitingMessages) error {
		got := []int{held(false)}
		for ref, route := range map[string][2]coremessage.Route{"to": {peer, own}, "from": {own, peer}} {
			now := time.Now().UTC()
			if _, _, err := store.PutAccepted(coremessage.Envelope{Version: coremessage.Version, MessageRef: ref, ConversationRef: ref, Source: route[0], Target: route[1], Authority: coremessage.PeerAuthority(), Payload: ref, AcceptedAt: now, Deadline: now.Add(time.Hour)}, messagestore.AdapterFor(route[1].Provider)); err != nil {
				t.Fatal(err)
			}
			got = append(got, held(false))
		}
		if !reflect.DeepEqual(got, []int{0, 1, 2}) {
			t.Errorf("accepted during the decision: %v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
