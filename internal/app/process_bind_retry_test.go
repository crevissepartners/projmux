package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// These tests bind a session through the product's own Registry write, over a
// real supervisor and a scripted provider.

type fixtureCommitKey struct{}

// fixtureCommit builds a fixture's session binding for its Registry path.
type fixtureCommit func(path string) func(context.Context, processhost.Binding, string) error

// bindFault runs the product's session binding and stands in its way.
type bindFault struct {
	// before runs ahead of each write with its number, from 1.
	before func(path string, b processhost.Binding, write int)
	// after runs once a write has returned.
	after func(path string, b processhost.Binding, write int)

	mu     sync.Mutex
	errors []error
}

func (f *bindFault) commit(path string) func(context.Context, processhost.Binding, string) error {
	product := (&createCommand{}).processCreateTransactions(path).Commit
	return func(ctx context.Context, b processhost.Binding, session string) error {
		f.mu.Lock()
		write := len(f.errors) + 1
		f.mu.Unlock()
		if f.before != nil {
			f.before(path, b, write)
		}
		// The owner's own journal, as every product start carries it.
		ctx, _ = newProcessOwnerStop(ctx, path, b)
		err := product(ctx, b, session)
		if f.after != nil {
			f.after(path, b, write)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.errors = append(f.errors, err)
		return err
	}
}

func (f *bindFault) results() []error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.errors)
}

func (f *bindFault) context(ctx context.Context) context.Context {
	return context.WithValue(ctx, fixtureCommitKey{}, fixtureCommit(f.commit))
}

// boundSession is the conversation the Registry holds for a binding.
func boundSession(t *testing.T, path string, b processhost.Binding) string {
	t.Helper()
	reg, err := intmetadata.NewStore(path).LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	pane, ok := reg.Pane(b.Pane)
	agent, found := reg.Agent(b.Agent)
	if !ok || !found || pane.Status.ProcessSession == nil || agent.Status.SessionRef == nil {
		return ""
	}
	return pane.Status.ProcessSession.SessionID + pane.Status.ProcessSession.ThreadID
}

// controlSyncs lists the controls.sync codes journaled beside a Registry.
func controlSyncs(t *testing.T, path string) []string {
	t.Helper()
	r := &unverifiedRun{t: t, result: &processAgentCreateResult{registryPath: path}}
	return r.controlsJournal()
}

// boundFixture is a started provider of either kind.
type boundFixture struct {
	path     string
	binding  processhost.Binding
	handle   processOwnedHandle
	session  string
	snapshot processhost.Snapshot // Its first turn has ended, or it has.
}

func startBoundFixture(t *testing.T, provider string, fault *bindFault) boundFixture {
	t.Helper()
	return startBoundFixtureIn(t, context.Background(), provider, fault)
}

func startBoundFixtureIn(t *testing.T, ctx context.Context, provider string, fault *bindFault) boundFixture {
	t.Helper()
	settled := func(s processhost.Snapshot) bool { return s.Exit != nil || s.State == "ready" && s.Turn == "" }
	ctx = fault.context(ctx)
	if provider == aiModeClaude {
		f := newProcessClaudeFixtureWithOwnerContext(t, nil, "", shortTempDomain(t), productProcessOwnerCheck, ctx)
		f.turn(t, "first", "ordinary")
		return boundFixture{f.path, f.binding, f.handle, "process-session", f.wait(t, settled)}
	}
	f := newProcessCodexFixtureWithOwnerContext(t, nil, processhost.DefaultLimits().Events, shortTempDomain(t), ctx)
	f.turn(t, "first", "ordinary")
	return boundFixture{f.path, f.endpoint.binding, f.endpoint.handle, "process-thread", f.wait(t, settled)}
}

func refuseRegistryWrites(t *testing.T, path string) (allow func()) {
	t.Helper()
	f := openLock(t, path)
	_ = f.Close()
	return refuseFile(t, f.Name(), 0o400)
}

func TestProcessProviderSurvivesOneFailedSessionBinding(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			var allow func()
			fault := &bindFault{before: func(path string, _ processhost.Binding, write int) {
				switch write {
				case 1:
					allow = refuseRegistryWrites(t, path)
				case 2:
					allow()
				}
			}}
			f := startBoundFixture(t, provider, fault)
			if results := fault.results(); len(results) != 2 || results[0] == nil || results[1] != nil {
				t.Fatalf("binding writes: %v; provider=%s failure=%q", results, f.snapshot.State, f.snapshot.Failure)
			}
			if s := f.snapshot; s.Exit != nil || s.Failure != "" || s.Session != f.session || boundSession(t, f.path, f.binding) != f.session {
				t.Fatalf("provider=%s session=%q failure=%q registry=%q", s.State, s.Session, s.Failure, boundSession(t, f.path, f.binding))
			}
			if codes := controlSyncs(t, f.path); !slices.Equal(codes, []string{"controls.sync.io", "controls.sync.recovered"}) {
				t.Fatalf("journal: %v", codes)
			}
		})
	}
}

// Codex writes the endpoint of a bound thread in a second transaction, and reads
// the Registry again to check its route.
func TestCodexProviderSurvivesOneFailedEndpointRecord(t *testing.T) {
	for _, refuse := range []struct {
		name string
		file func(t *testing.T, path string) (allow func())
	}{
		{"write", refuseRegistryWrites},
		{"read", func(t *testing.T, path string) func() { return refuseFile(t, path, 0) }},
	} {
		t.Run(refuse.name, func(t *testing.T) {
			var down error
			failure := new(processBindFailure)
			fault := &bindFault{after: func(path string, _ processhost.Binding, _ int) {
				allow := refuse.file(t, path)
				time.AfterFunc(200*time.Millisecond, func() { down = failure.get(); allow() })
			}}
			ctx := context.WithValue(context.Background(), processBindFailureKey{}, failure)
			f := startBoundFixtureIn(t, ctx, aiModeCodex, fault)
			reported := failure.get()
			if s := f.snapshot; s.Exit != nil || s.Failure != "" || boundSession(t, f.path, f.binding) != f.session {
				t.Fatalf("provider=%s failure=%q registry=%q", s.State, s.Failure, boundSession(t, f.path, f.binding))
			}
			if down == nil || !strings.Contains(down.Error(), "permission denied") || reported != nil {
				t.Fatalf("a detached caller is told %v, and %v after the recovery", down, reported)
			}
		})
	}
}

// takeSeat puts another run into the binding's place in the Registry.
func takeSeat(t *testing.T, path string, b processhost.Binding) {
	t.Helper()
	if _, err := intmetadata.NewStore(path).Update(func(reg *coremetadata.Registry) error {
		pane, _ := reg.Pane(b.Pane)
		pane.Status.Activation = coremetadata.PaneActivation{}
		pane.Status.ProcessSession.Binding.Generation = "another-generation"
		pane.Status.ProcessSession.Binding.OperationID = "another-operation"
		pane.Status.ProcessSession.Binding.HostInstanceID = "another-operation"
		pane.Status.ProcessSession.SessionID, pane.Status.ProcessSession.ThreadID, pane.Status.ProcessSession.ConnectionID = "", "", ""
		return nil
	}); err != nil {
		t.Error(err)
	}
}

func TestProcessProviderEndsWhenAnotherRunTookTheSeatWhileBinding(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			var allow func()
			fault := &bindFault{before: func(path string, b processhost.Binding, write int) {
				switch write {
				case 1:
					allow = refuseRegistryWrites(t, path)
				case 2:
					allow()
					takeSeat(t, path, b)
				}
			}}
			if provider == aiModeClaude {
				if f := startBoundFixture(t, provider, fault); f.snapshot.Exit == nil {
					t.Fatalf("a replaced run goes on: %+v", f.snapshot)
				}
			} else if err := startCodexBinding(t, fault); !errors.Is(err, processhost.ErrStale) || errors.Is(err, processhost.ErrNotJudged) {
				t.Fatalf("a replaced run started: %v", err)
			}
			if results := fault.results(); len(results) != 2 || !processRunEnded(results[1]) || processRunEnded(results[0]) {
				t.Fatalf("binding writes: %v", results)
			}
		})
	}
}

// A run that ends while its binding still fails keeps its conversation, also
// when its SessionStart could not be written either.
func TestClaudeConversationSurvivesAnEndBeforeItsBinding(t *testing.T) {
	var allow func()
	tried := make(chan struct{})
	fault := &bindFault{before: func(path string, _ processhost.Binding, write int) {
		switch write {
		case 1:
			allow = refuseRegistryWrites(t, path)
		case 2:
			close(tried)
		}
	}}
	f := newProcessClaudeFixtureWithOwnerContext(t, nil, "", shortTempDomain(t), productProcessOwnerCheck, fault.context(context.Background()))
	f.turn(t, "first", "ordinary")
	<-tried
	if s, _ := f.handle.Observe(f.binding); s.State != "starting" || boundSession(t, f.path, f.binding) != "" {
		t.Fatalf("while unbound: %+v", s)
	}
	if err := f.handle.Stop(f.binding); err != nil {
		t.Fatal(err)
	}
	f.wait(t, func(s processhost.Snapshot) bool { return s.Exit != nil })
	allow()
	if _, err := f.store.Update(func(reg *coremetadata.Registry) error {
		pane, _ := reg.Pane(f.binding.Pane)
		pane.Status.ProcessSession.SessionID, pane.Status.ProcessSession.ConnectionID = "", ""
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	owner := &processAgentCreateResult{Binding: f.binding, Handle: f.handle, Provider: aiModeClaude, registryPath: f.path}
	if _, err := owner.waitProcessAgent(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if got := boundSession(t, f.path, f.binding); got != "process-session" {
		t.Fatalf("the Registry holds conversation %q", got)
	}
}

// One waiter outlives a Registry lock that stays held, however often the
// binding is tried.
func TestProcessBindWriterQueuesOnceForAHeldRegistryLock(t *testing.T) {
	t.Parallel()
	path := intmetadata.PathFor(t.TempDir())
	if _, err := intmetadata.NewStore(path).Update(func(*coremetadata.Registry) error { return nil }); err != nil {
		t.Fatal(err)
	}
	release := holdLock(func(*unverifiedRun) string { return path })(&unverifiedRun{t: t})
	w := &processBindWriter{store: intmetadata.NewStore(path)}
	entered := 0
	bind := func() error {
		return w.write(context.Background(), func(update processBindUpdate) error {
			return update(func(*coremetadata.Registry) error { entered++; return nil })
		})
	}
	for range 5 {
		if err := bind(); !errors.Is(err, processhost.ErrNotJudged) || !errors.Is(err, intmetadata.ErrLockTimeout) {
			t.Fatalf("held lock: %v", err)
		}
	}
	// The holder, and the one wait it outlasted.
	if open := openFiles(path + ".flock"); open > 2 || entered != 0 {
		t.Fatalf("%d descriptors wait for the Registry lock; entered=%d", open, entered)
	}
	release()
	// The wait that was given up is granted first, and ends at once.
	err := bind()
	for end := time.Now().Add(10 * time.Second); err != nil && time.Now().Before(end); err = bind() {
		time.Sleep(time.Millisecond)
	}
	if err != nil || entered != 1 {
		t.Fatalf("released lock: %v; entered=%d", err, entered)
	}
}

// A detached startup whose binding keeps failing tells its caller why, once, and
// ends. One whose caller already has its answer goes on trying.
func TestDetachedOwnerReportsAFailingSessionBinding(t *testing.T) {
	owner := coremetadata.ProcessIdentity{PID: 42, OwnerUID: 1000, Start: "birth"}
	life, giveUp := withDetachedGiveUp(context.Background())
	path := intmetadata.PathFor(t.TempDir())
	if _, err := intmetadata.NewStore(path).Update(func(*coremetadata.Registry) error { return nil }); err != nil {
		t.Fatal(err)
	}
	w := &processBindWriter{store: intmetadata.NewStore(path)}
	bind := func() error {
		return w.write(life, func(update processBindUpdate) error {
			return update(func(*coremetadata.Registry) error { return nil })
		})
	}
	var sent bytes.Buffer
	replies := &detachedOwnerReplies{Writer: &sent, binding: processBindFailureOf(life)}
	settled := &detachedOwnerReplies{Writer: &sent, binding: processBindFailureOf(life), settled: true}
	allow := refuseRegistryWrites(t, path)
	if err := bind(); !errors.Is(err, processhost.ErrNotJudged) {
		t.Fatal(err)
	}
	allow()
	if err := bind(); err != nil || replies.tryReportLockWait(owner, time.Hour, giveUp) {
		t.Fatalf("a binding that caught up was reported: %v %q", err, &sent)
	}
	refuseRegistryWrites(t, path)
	if err := bind(); err == nil {
		t.Fatal("refused write succeeded")
	}
	if !settled.tryReportLockWait(owner, time.Hour, giveUp) || sent.Len() != 0 || life.Err() != nil {
		t.Fatalf("a settled startup ended: %q", &sent)
	}
	if !replies.tryReportLockWait(owner, time.Hour, giveUp) || life.Err() == nil {
		t.Fatal("the failing binding was not reported")
	}
	var reply processDetachedReply
	if err := json.Unmarshal(sent.Bytes(), &reply); err != nil || reply.Owner != owner || !strings.HasPrefix(reply.Error, "process-detached-session-binding-failed: ") ||
		!strings.Contains(reply.Error, "permission denied") || strings.Contains(reply.Error, filepath.Dir(filepath.Dir(path))) {
		t.Fatalf("sent %q (%v)", &sent, err)
	}
}

// fixtureStartFailedKey carries where a Codex fixture leaves the error of a
// start that a test expects to fail.
type fixtureStartFailedKey struct{}

func startCodexBinding(t *testing.T, fault *bindFault) error {
	t.Helper()
	var failed error
	ctx := context.WithValue(fault.context(context.Background()), fixtureStartFailedKey{}, &failed)
	newProcessCodexFixtureWithOwnerContext(t, nil, processhost.DefaultLimits().Events, shortTempDomain(t), ctx)
	return failed
}
