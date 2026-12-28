package app

import (
	"bytes"
	"context"
	"encoding/json"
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
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// A detached create or resume that ends because another writer keeps the
// Registry lock says so and names that writer. Any other slow start still ends
// at the caller's deadline.
func TestDetachedProcessNamesTheRegistryLockHolderCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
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
		launcher := mutationruntime.ProcessDetachedLauncher{Executable: binary, PayloadDir: f.root}
		if request.Resume != nil {
			launcher.Cleanup = func(owner coremetadata.ProcessIdentity, ready mutationruntime.ProcessDetachedReply) error {
				release()
				return mutationruntime.AwaitDetachedProcessResumeCleanup(f.store.LoadReadOnly, f.store.Path(), mutationruntime.ProcessDetachedResumeRequest(resume), owner, ready.Binding)
			}
		} else {
			cleanup := mutationruntime.DetachedCreateCleanup{Load: f.store.LoadReadOnly, Before: registry, Name: request.Options.Name}
			launcher.CleanupCreate = func(owner coremetadata.ProcessIdentity, ready mutationruntime.ProcessDetachedReply, later <-chan mutationruntime.ProcessDetachedReply) (processhost.Binding, error) {
				release()
				return cleanup.Await(owner, ready, later)
			}
		}
		reply, err := launcher.Launch(ctx, request, &output, &output)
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
