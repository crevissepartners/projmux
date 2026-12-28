package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

const detachedLockWaitChildEnv = "PMX_TEST_DETACHED_LOCK_WAIT"

// The test binary stands in for the product on the internal routes, with the
// report of a lock wait due at once instead of near the caller's 30 seconds.
func exitIfDetachedLockWaitChild() {
	if len(os.Args) < 2 || os.Args[1] != "internal" {
		return
	}
	if after, err := time.ParseDuration(os.Getenv(detachedLockWaitChildEnv)); err == nil {
		detachedLockWaitReportAfter, detachedLockWaitReportHeld = after, after
	}
	if err := Run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// holdRegistryLock takes the Registry lock as any other writer does.
func holdRegistryLock(t *testing.T, store *intmetadata.Store) (release func()) {
	t.Helper()
	held, let, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	unchanged := errors.New("only the lock was wanted")
	go func() {
		_, err := store.Update(func(*coremetadata.Registry) error {
			close(held)
			<-let
			return unchanged
		})
		done <- err
	}()
	select {
	case <-held:
	case err := <-done:
		t.Fatalf("hold the Registry lock: %v", err)
	}
	released := false
	release = func() {
		if released {
			return
		}
		released = true
		close(let)
		if err := <-done; !errors.Is(err, unchanged) {
			t.Errorf("hold the Registry lock: %v", err)
		}
	}
	t.Cleanup(release)
	return release
}

// A detached create or resume that ends because another writer keeps the
// Registry lock says so and names that writer. Any other slow start still ends
// at the caller's deadline.
func TestDetachedStartNamesTheRegistryLockHolder(t *testing.T) {
	f := deferredResumeCLIFixture(t, aiModeClaude)
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(detachedLockWaitChildEnv, "200ms")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", "claude", "--profile", "none", "--", "initial"))
	awaitDetachedInitialConversation(t, ctx, f, first.ref)
	first.shutdown(t)
	registry, err := f.store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := registry.Agent(strings.TrimPrefix(first.ref, "uid:"))
	pane, _ := registry.Pane(agent.Status.PaneRef)
	window, _ := registry.Window(agent.Metadata.OwnerUID())
	caller, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Dir(filepath.Dir(f.store.Path()))
	agents := func() []string {
		reg, err := f.store.LoadReadOnly()
		if err != nil {
			t.Error(err)
		}
		var names []string
		for _, agent := range reg.Agents {
			names = append(names, agent.Metadata.Name)
		}
		return names
	}
	before := agents()
	// From here on a provider starts only when this file is there.
	open := filepath.Join(f.root, "open")
	script, err := os.ReadFile(filepath.Join(f.root, "claude"))
	if err != nil {
		t.Fatal(err)
	}
	gate := fmt.Sprintf("#!/bin/sh\n: > %q$$\nwhile [ ! -e %q ]; do sleep 0.01; done\n", filepath.Join(f.root, "gated-"), open)
	if err := os.WriteFile(filepath.Join(f.root, "claude"), []byte(gate+strings.TrimPrefix(string(script), "#!/bin/sh\n")), 0700); err != nil {
		t.Fatal(err)
	}
	waitingProviders := func() []string {
		found, _ := filepath.Glob(filepath.Join(f.root, "gated-*"))
		return found
	}
	create := func(name string) processDetachedRequest {
		return processDetachedRequest{Options: processAgentCreateOptions{Name: name, Provider: aiModeClaude, Profile: "none",
			Project: selector.Ref{Kind: coremetadata.KindProject, UID: window.Metadata.OwnerUID()}, Window: selector.Ref{Kind: coremetadata.KindWindow, UID: window.Metadata.UID}}}
	}
	resume := processDetachedResumeRequest{Agent: agent.Metadata.UID, Previous: pane.Status.ProcessSession.Binding, Prompt: processResumeFirstFrame{Kind: "user", Text: "again"}}
	// launch ends the start as the public commands do, except that the lock is
	// released once the caller has its answer.
	launch := func(limit time.Duration, request processDetachedRequest, release func()) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		request.Caller, request.RegistryPath = caller, f.store.Path()
		var output bytes.Buffer
		reply, err := mutationruntime.ProcessDetachedLauncher{Executable: binary, PayloadDir: f.root, Cleanup: func(owner coremetadata.ProcessIdentity, ready mutationruntime.ProcessDetachedReply) error {
			release()
			if request.Resume != nil {
				return mutationruntime.AwaitDetachedProcessResumeCleanup(f.store.LoadReadOnly, f.store.Path(), mutationruntime.ProcessDetachedResumeRequest(resume), owner, ready.Binding)
			}
			return mutationruntime.AwaitDetachedProcessCreateCleanup(f.store.LoadReadOnly, owner, ready.Binding)
		}}.Launch(ctx, request, &output, &output)
		raw, _ := json.Marshal(reply)
		t.Logf("err = %v\nreply = %s", err, raw)
		return string(raw), err
	}
	named := func(t *testing.T, reply string, err error) {
		t.Helper()
		if err == nil || strings.Contains(err.Error()+reply, state) {
			t.Fatalf("err = %v", err)
		}
		for _, want := range []string{"process-detached-registry-lock-wait: ", "lock on metadata/registry.json.lock after ", "another writer holds the registry lock; holder: "} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("err = %v, want %q", err, want)
			}
		}
		if !strings.Contains(err.Error(), fmt.Sprintf("holder: pid %d (", os.Getpid())) || strings.Contains(err.Error(), "cleanup-unconfirmed") {
			t.Errorf("err = %v, want this process as the holder and a finished cleanup", err)
		}
		if after := agents(); !slices.Equal(after, before) {
			t.Errorf("Agents = %v, want %v", after, before)
		}
	}
	t.Run("create", func(t *testing.T) {
		reply, err := launch(10*time.Second, create("waiting"), holdRegistryLock(t, f.store))
		named(t, reply, err)
	})
	t.Run("resume", func(t *testing.T) {
		reply, err := launch(10*time.Second, processDetachedRequest{Resume: &resume}, holdRegistryLock(t, f.store))
		named(t, reply, err)
	})
	t.Run("another cause", func(t *testing.T) {
		_, err := launch(2*time.Second, create("slow"), func() {})
		if err == nil || !strings.HasPrefix(err.Error(), "process-detached-startup-handshake-failed: ") || strings.Contains(err.Error(), "lock") {
			t.Fatalf("err = %v", err)
		}
	})
	// The lock is taken only after the provider has started. The owner may have
	// announced the reserved Agent by then, or be about to.
	t.Run("create after reservation", func(t *testing.T) {
		type outcome struct {
			reply string
			err   error
		}
		gated := len(waitingProviders())
		ended, release := make(chan outcome, 1), make(chan func(), 1)
		go func() {
			reply, err := launch(10*time.Second, create("reserved"), func() { (<-release)() })
			ended <- outcome{reply, err}
		}()
		for deadline := time.Now().Add(10 * time.Second); ; {
			if len(waitingProviders()) > gated {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the provider did not start")
			}
			select {
			case early := <-ended:
				t.Fatalf("ended before the reservation: %v", early.err)
			case <-time.After(5 * time.Millisecond):
			}
		}
		release <- holdRegistryLock(t, f.store)
		if err := os.WriteFile(open, nil, 0600); err != nil {
			t.Fatal(err)
		}
		result := <-ended
		named(t, result.reply, result.err)
	})
}

// A wait that is met after the Agent was announced is reported for that Agent,
// and nothing is sent after the report. A settled startup reports none.
func TestDetachedOwnerReportsALockWaitUntilTheStartupIsSettled(t *testing.T) {
	store := intmetadata.NewStore(intmetadata.PathFor(t.TempDir()))
	release := holdRegistryLock(t, store)
	done := make(chan error, 1)
	go func() {
		_, err := store.Update(func(*coremetadata.Registry) error { return nil })
		done <- err
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, waiting := intmetadata.CurrentLockWait(0); waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the wait was never seen")
		}
	}
	owner := coremetadata.ProcessIdentity{PID: 42, OwnerUID: 1000, Start: "birth"}
	binding := processhost.Binding{Agent: "agent-new", Generation: "generation-new"}
	starting := processDetachedReply{Owner: owner, Binding: binding, Phase: "starting"}

	var sent bytes.Buffer
	replies := &detachedOwnerReplies{Writer: &sent}
	if err := json.NewEncoder(replies).Encode(starting); err != nil {
		t.Fatal(err)
	}
	sent.Reset()
	if replies.tryReportLockWait(owner, time.Hour) || sent.Len() != 0 {
		t.Fatalf("a short wait was reported: %q", &sent)
	}
	if !replies.tryReportLockWait(owner, 0) {
		t.Fatal("the wait was not reported")
	}
	var reply processDetachedReply
	if err := json.Unmarshal(sent.Bytes(), &reply); err != nil || reply.Owner != owner || reply.Binding != binding || !strings.HasPrefix(reply.Error, "process-detached-registry-lock-wait: ") {
		t.Fatalf("sent %q (%v)", &sent, err)
	}
	sent.Reset()
	if err := json.NewEncoder(replies).Encode(processDetachedReply{Owner: owner, Binding: binding}); !errors.Is(err, detachedOwnerRegistryLockWait) {
		t.Errorf("a reply after the report = %v", err)
	}
	replies.finish(owner, errors.New("ended"))
	if !replies.tryReportLockWait(owner, 0) || sent.Len() != 0 {
		t.Errorf("sent after the report: %q", &sent)
	}

	settled := &detachedOwnerReplies{Writer: &sent}
	if err := errors.Join(json.NewEncoder(settled).Encode(starting), json.NewEncoder(settled).Encode(processDetachedReply{Owner: owner, Binding: binding})); err != nil {
		t.Fatal(err)
	}
	sent.Reset()
	if !settled.tryReportLockWait(owner, 0) || sent.Len() != 0 {
		t.Errorf("a settled startup reported a wait: %q", &sent)
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
