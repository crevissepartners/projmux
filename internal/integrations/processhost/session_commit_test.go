package processhost

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"syscall"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
)

var errRegistryDown = fmt.Errorf("%w: registry unavailable", ErrNotJudged)

// commits is a Transactions.Commit whose answer a test changes.
type commits struct {
	mu            sync.Mutex
	answer        error
	block         bool // Answer only when the caller gives up.
	tries, inside int
	overlapped    bool
}

func (c *commits) commit(ctx context.Context, _ Binding, _ string) error {
	c.mu.Lock()
	c.tries++
	c.inside++
	c.overlapped = c.overlapped || c.inside > 1
	answer, block := c.answer, c.block
	c.mu.Unlock()
	if block {
		<-ctx.Done()
		answer = ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.inside--
	return answer
}

func (c *commits) set(answer error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.answer = answer
}

func (c *commits) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tries
}

func (c *commits) await(t *testing.T, tries int) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); c.count() < tries; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d binding writes, want %d", c.count(), tries)
		}
	}
}

func (c *commits) host(t *testing.T) *Host {
	return testHost(t, func(tx *Transactions, _ *Limits) { tx.Commit = c.commit })
}

func waitExit(t *testing.T, p *Handle, limit time.Duration) Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	s, err := p.Wait(ctx, binding())
	if err != nil || s.Exit == nil {
		t.Fatalf("provider did not end: %+v %v", s, err)
	}
	return s
}

func TestClaudeSessionBindingIsTriedAgain(t *testing.T) {
	c := &commits{answer: errRegistryDown}
	p := start(t, c.host(t), "normal")
	// The wait for init ends long before the Registry is back.
	shortenStartup(p, 200*time.Millisecond)
	turn(t, p, "first", "allow")
	began := time.Now()
	c.await(t, 5)
	s, _ := p.Observe(binding())
	if s.State != "starting" || s.Session != "" || s.Failure != "" || s.Turn != "first" || len(s.Pending) != 0 || hasEvent(p, "control-pending") {
		t.Fatalf("while unbound: %+v", s)
	}
	a := Authority{Binding: binding(), Connection: s.Connection, Session: "session"}
	if err := p.Respond(context.Background(), a, Request{ID: "allow", Connection: s.Connection, Session: "session", Turn: "first", Kind: "permission", Tool: "Bash"}, Response{Allow: true}); !errors.Is(err, ErrStale) {
		t.Fatalf("an unbound session took an answer: %v", err)
	}
	if err := p.BindClaudeHook(context.Background(), binding(), s.PID, "other"); !errors.Is(err, ErrStale) {
		t.Fatalf("a hook replaced the session being bound: %v", err)
	}
	// 0.1 + 0.2 + 0.4 + 0.8 seconds lie between five tries.
	if spent := time.Since(began); spent < 1400*time.Millisecond || c.overlapped {
		t.Fatalf("5 binding writes in %v, overlapped=%t", spent, c.overlapped)
	}
	c.set(nil)
	s = observeUntil(t, p, func(s Snapshot) bool { return len(s.Pending) == 1 })
	if s.State != "ready" || s.Session != "session" || s.Failure != "" {
		t.Fatalf("after the Registry came back: %+v", s)
	}
	if err := p.Respond(context.Background(), authority(p), s.Pending[0], Response{Deny: "no"}); err != nil {
		t.Fatal(err)
	}
	if tries := c.count(); tries != 6 {
		t.Fatalf("%d binding writes, want 6", tries)
	}
}

func TestClaudeStopEndsAnUnfinishedSessionBinding(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		t.Run(fmt.Sprintf("blocked=%t", blocked), func(t *testing.T) {
			c := &commits{answer: errRegistryDown, block: blocked}
			p := start(t, c.host(t), "normal")
			turn(t, p, "first", "hold")
			c.await(t, 1)
			if err := p.Stop(binding()); err != nil {
				t.Fatal(err)
			}
			s := waitExit(t, p, 3*time.Second)
			// The provider opened this conversation, and its owner ended it.
			evidence, ok := s.Termination(time.Now())
			if s.Session != "session" || !ok || evidence.Classification != metadata.TerminationNormal || hasEvent(p, "ready") {
				t.Fatalf("stopped: %+v %+v", s, evidence)
			}
			tries := c.count()
			time.Sleep(300 * time.Millisecond)
			if c.count() != tries {
				t.Fatal("the binding was tried again after the run ended")
			}
		})
	}
}

func TestClaudeSessionBindingEndsWithProofOrProvider(t *testing.T) {
	t.Run("another run", func(t *testing.T) {
		c := &commits{answer: errRegistryDown}
		p := start(t, c.host(t), "normal")
		turn(t, p, "first", "hold")
		c.await(t, 1)
		c.set(ErrStale)
		if s := waitExit(t, p, 5*time.Second); s.Session != "" || s.Failure != "binding CAS: "+ErrStale.Error() || hasEvent(p, "ready") {
			t.Fatalf("replaced: %+v", s)
		}
	})
	t.Run("provider exit", func(t *testing.T) {
		c := &commits{answer: errRegistryDown}
		p := start(t, c.host(t), "normal")
		turn(t, p, "first", "hold")
		c.await(t, 1)
		s, _ := p.Observe(binding())
		if err := syscall.Kill(s.PID, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		if s = waitExit(t, p, 3*time.Second); s.Session != "session" || s.Exit.Signal == "" {
			t.Fatalf("exited: %+v", s)
		}
	})
}

func TestClaudeResumeOutlastsItsInitLimitWhileBinding(t *testing.T) {
	c := &commits{answer: errRegistryDown}
	host := c.host(t)
	launch := Launch{Binding: resumedBinding(), Command: fixtureCommand("resume-claude"), InitLimit: 300 * time.Millisecond}
	record := SessionRecord{Provider: "claude", Binding: binding(), Connection: "old", Session: "session"}
	time.AfterFunc(900*time.Millisecond, func() { c.set(nil) })
	p, err := host.ResumeClaude(context.Background(), launch, record, "new", "ordinary")
	if err != nil {
		t.Fatalf("resume: %v after %d binding writes", err, c.count())
	}
	defer func() { _ = p.Stop(launch.Binding) }()
	if s, _ := p.Observe(launch.Binding); s.State != "ready" || s.Session != "session" || c.count() < 3 {
		t.Fatalf("resumed: %+v after %d binding writes", s, c.count())
	}
}

// A goal turn that the resume opened talks and asks while the binding fails.
func TestCodexSessionBindingIsTriedAgain(t *testing.T) {
	c := &commits{answer: errRegistryDown}
	host := c.host(t)
	launch := Launch{Binding: resumedBinding(), Command: fixtureCommand("codex-goal-resume-busy")}
	record := SessionRecord{Provider: "codex", Binding: binding(), Connection: "old", Session: "thread"}
	time.AfterFunc(2*time.Second, func() { c.set(nil) })
	p, err := host.ResumeCodex(context.Background(), launch, codexSettings(), record)
	if err != nil {
		t.Fatalf("resume: %v after %d binding writes", err, c.count())
	}
	t.Cleanup(func() {
		_ = p.Stop(launch.Binding)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = p.Wait(ctx, launch.Binding)
	})
	s, _ := p.Observe(launch.Binding)
	if s.State != "ready" || s.Session != "thread" || s.Turn != "goal-resumed" || len(s.Pending) != 1 || c.count() < 4 || c.overlapped {
		t.Fatalf("resumed: %+v after %d binding writes", s, c.count())
	}
	a := Authority{Binding: launch.Binding, Connection: s.Connection, Session: s.Session}
	if err := p.RespondApproval(context.Background(), a, s.Pending[0], codexappserver.DecisionDecline); err != nil {
		t.Fatal(err)
	}
}

func TestCodexSessionBindingEndsWithProofProviderOrCaller(t *testing.T) {
	for _, end := range []string{"another run", "provider exit", "caller"} {
		t.Run(end, func(t *testing.T) {
			c := &commits{answer: errRegistryDown}
			host := c.host(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var child *Handle
			launch := Launch{Binding: binding(), Command: fixtureCommand("codex-normal"), Spawned: &SpawnCallback{Publish: func(_ context.Context, p *Handle) error { child = p; return nil }}}
			done := make(chan error, 1)
			go func() { _, err := host.StartCodex(ctx, launch, codexSettings()); done <- err }()
			c.await(t, 2)
			want := ErrClosed
			switch end {
			case "another run":
				c.set(ErrStale)
				want = ErrStale
			case "provider exit":
				s, _ := child.Observe(binding())
				_ = syscall.Kill(s.PID, syscall.SIGKILL)
			case "caller":
				cancel()
				want = context.Canceled
			}
			select {
			case err := <-done:
				if !errors.Is(err, want) || end == "another run" && errors.Is(err, ErrNotJudged) {
					t.Fatalf("start: %v, want %v", err, want)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("start still tries")
			}
			if waitExit(t, child, 5*time.Second); hasEvent(child, "ready") {
				t.Fatal("an unbound session became ready")
			}
		})
	}
}
