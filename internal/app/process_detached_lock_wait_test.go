package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

const detachedLockWaitChildEnv = "PMX_TEST_DETACHED_LOCK_WAIT"

// The test binary stands in for the product on the internal routes, with the
// report of a lock wait due at once instead of near the caller's 30 seconds.
func exitIfDetachedLockWaitChild() {
	after, err := time.ParseDuration(os.Getenv(detachedLockWaitChildEnv))
	if err != nil || len(os.Args) < 2 || os.Args[1] != "internal" {
		return
	}
	detachedLockWaitReportAfter, detachedLockWaitReportHeld = after, after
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
		if _, waiting := intmetadata.GiveUpLockWait(0, func() {}); waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the wait was never seen")
		}
	}
	owner := coremetadata.ProcessIdentity{PID: 42, OwnerUID: 1000, Start: "birth"}
	binding := processhost.Binding{Agent: "agent-new", Generation: "generation-new"}
	starting := processDetachedReply{Owner: owner, Binding: binding, Phase: "starting"}

	givenUp := 0
	giveUp := func() { givenUp++ }
	var sent bytes.Buffer
	replies := &detachedOwnerReplies{Writer: &sent}
	if err := json.NewEncoder(replies).Encode(starting); err != nil {
		t.Fatal(err)
	}
	sent.Reset()
	if replies.tryReportLockWait(owner, time.Hour, giveUp) || sent.Len() != 0 {
		t.Fatalf("a short wait was reported: %q", &sent)
	}
	if !replies.tryReportLockWait(owner, 0, giveUp) {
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
	if !replies.tryReportLockWait(owner, 0, giveUp) || sent.Len() != 0 {
		t.Errorf("sent after the report: %q", &sent)
	}

	settled := &detachedOwnerReplies{Writer: &sent}
	if err := errors.Join(json.NewEncoder(settled).Encode(starting), json.NewEncoder(settled).Encode(processDetachedReply{Owner: owner, Binding: binding})); err != nil {
		t.Fatal(err)
	}
	sent.Reset()
	if !settled.tryReportLockWait(owner, 0, giveUp) || sent.Len() != 0 {
		t.Errorf("a settled startup reported a wait: %q", &sent)
	}
	if givenUp != 1 {
		t.Errorf("gave up %d times, want once", givenUp)
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
