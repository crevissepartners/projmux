package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"golang.org/x/sys/unix"
)

// The owner of a detached create or resume that cannot read or lock a waiting
// record, or cannot write the Registry, says why in its first reply and names
// the file below its state directory only.
func TestDetachedProcessFirstReplyHidesStatePathsCLI(t *testing.T) {
	f := deferredResumeCLIFixture(t, aiModeClaude)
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
	caller, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Dir(filepath.Dir(f.store.Path()))
	claim := mutationruntime.DeferredClaimPath(f.store.Path(), agent.Metadata.UID)
	recovery := filepath.Join(filepath.Dir(f.store.Path()), "recovery")
	// replace puts another kind of file at path for one subtest.
	replace := func(t *testing.T, path string, put func() error) {
		t.Helper()
		kept := path + ".kept"
		if err := os.Rename(path, kept); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0700), put()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Remove(path); err != nil {
				t.Error(err)
			}
			if err := os.Rename(kept, path); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Error(err)
			}
		})
	}
	directory := func(path string) func() error { return func() error { return os.Mkdir(path, 0700) } }
	file := func(path string) func() error { return func() error { return os.WriteFile(path, nil, 0600) } }
	record := "deferred-claims/" + filepath.Base(claim)
	for _, tc := range []struct {
		name, path   string
		put          func() error
		peer         bool
		names, cause string
	}{
		{"record unreadable", claim, directory(claim), false, record, "is a directory"},
		{"record unreadable for peer", claim, directory(claim), true, record, "is a directory"},
		{"record lock", claim + ".lock", directory(claim + ".lock"), false, record + ".lock", "is a directory"},
		{"record lock for peer", claim + ".lock", directory(claim + ".lock"), true, record + ".lock", "is a directory"},
		{"prepared launch", filepath.Join(state, "deferred-launches"), file(filepath.Join(state, "deferred-launches")), false, "deferred-launches/" + filepath.Base(claim), "not a directory"},
		{"first input for peer", filepath.Join(state, "deferred-inputs"), file(filepath.Join(state, "deferred-inputs")), true, "deferred-inputs/" + filepath.Base(claim), "not a directory"},
		{"messages for peer", filepath.Join(state, "agent-messages"), file(filepath.Join(state, "agent-messages")), true, "agent-messages", "not a directory"},
		{"registry write", recovery, file(recovery), false, "metadata/recovery", "not a directory"},
	} {
		t.Run("resume "+tc.name, func(t *testing.T) {
			replace(t, tc.path, tc.put)
			if tc.name == "messages for peer" {
				// Only a record that was handing a message over reads the messages.
				left := deferredClaimRecord{Version: 1, Agent: agent.Metadata.UID, Binding: pane.Status.ProcessSession.Binding, Provider: aiModeClaude, Session: pane.Status.ProcessSession.SessionID, Process: caller, Nonce: "left", Inflight: "message-left"}
				left.Process.Start += "-ended"
				if err := writeDeferredClaim(claim, left); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Remove(claim) })
			}
			wire := processDetachedResumeRequest{Agent: agent.Metadata.UID, Previous: pane.Status.ProcessSession.Binding, WaitForPeer: tc.peer}
			if !tc.peer {
				wire.Prompt = processResumeFirstFrame{Kind: "user", Text: "again"}
			}
			var output bytes.Buffer
			reply, err := mutationruntime.ProcessDetachedLauncher{Executable: f.binary, PayloadDir: f.root}.Launch(ctx, processDetachedRequest{Resume: &wire, Caller: caller, RegistryPath: f.store.Path()}, &output, &output)
			raw, _ := json.Marshal(reply)
			t.Logf("reply = %s", raw)
			if err == nil || strings.Contains(string(raw), state) || !strings.Contains(reply.Error, tc.names) || !strings.Contains(reply.Error, tc.cause) || reply.ErrorCode != "resume-execution-failed" {
				t.Fatalf("err = %v, output %q", err, &output)
			}
		})
	}
	t.Run("create registry write", func(t *testing.T) {
		replace(t, recovery, file(recovery))
		args := f.args("--provider", "claude", "--profile", "none", "--detach", "--", "another")
		args[slices.Index(args, "owned")] = "another"
		output, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
		t.Logf("output = %s", output)
		if err == nil || strings.Contains(string(output), state) || !strings.Contains(string(output), "metadata/recovery") || !strings.Contains(string(output), "not a directory") {
			t.Fatalf("err = %v", err)
		}
		// In the terminal the same failure still names the whole path.
		args = slices.DeleteFunc(args, func(arg string) bool { return arg == "--detach" })
		output, err = exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
		t.Logf("foreground output = %s", output)
		if err == nil || !strings.Contains(string(output), recovery) {
			t.Fatalf("foreground err = %v", err)
		}
	})
}

// A wait for the Registry lock that runs out keeps how long it waited and who
// holds the lock. Only the reply loses the directory.
func TestDetachedReplyHidesTheRegistryLockPath(t *testing.T) {
	state := t.TempDir()
	storage := intmetadata.NewStore(intmetadata.PathFor(state))
	keep := func(*coremetadata.Registry) error { return nil }
	if _, err := storage.Update(keep); err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(storage.Path()+".flock", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	// Every reading is a minute after the last, so the deadline has passed.
	now := time.Now()
	storage.SetClock(func() time.Time { now = now.Add(time.Minute); return now })
	_, err = storage.Update(keep)
	if !errors.Is(err, intmetadata.ErrLockTimeout) || !strings.Contains(err.Error(), storage.Path()+".lock") {
		t.Fatalf("lock = %v", err)
	}
	want := strings.ReplaceAll(err.Error(), state+"/", "")
	if text := detachedReplyText(sleepEnded(true, "agent-source", err)); !strings.Contains(text, want) || strings.Contains(text, state) || !strings.Contains(text, "metadata/registry.json.lock: registry lock acquisition timed out after 30s") || !strings.Contains(text, "another writer holds the registry lock; holder: ") || !strings.Contains(text, "projmux agent resume uid:agent-source") {
		t.Fatalf("reply = %q", text)
	}
}

// Other files of the state directory fail with the same mark: what a Codex
// resume reads about the last turn, and the log that a committed owner opens.
func TestDetachedReplyHidesOtherStateFilePaths(t *testing.T) {
	state := t.TempDir()
	attention := newProcessAttentionStore(state)
	change := func(map[string]processAttentionRecord) error { return nil }
	if err := attention.update(change); err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(attention.path+".lock", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	attention.lockWaitLimit = time.Millisecond
	contended := attention.update(change)
	if err := errors.Join(os.Remove(attention.path), os.Mkdir(attention.path, 0700), os.WriteFile(filepath.Join(state, "process-owners"), nil, 0600)); err != nil {
		t.Fatal(err)
	}
	_, unreadable := attention.read()
	_, unopened := newProcessDetachedLog(intmetadata.PathFor(state), processhost.Binding{Agent: "agent-source", Generation: "gen-source"})
	journal, err := terminationJournalForRegistryPath(intmetadata.PathFor(state))
	if err == nil {
		err = os.Mkdir(journal.path, 0700)
	}
	if err != nil {
		t.Fatal(err)
	}
	_, unread := journal.read()
	name := filepath.Base(attention.path)
	for want, err := range map[string]error{
		name + ".lock after 1ms":            contended,
		"read " + name + ": is a directory": unreadable,
		"read termination journal: read " + terminationJournalFile + ": is a directory": unread,
		"mkdir process-owners: not a directory":                                         unopened,
	} {
		if err == nil || !strings.Contains(err.Error(), state) {
			t.Fatalf("%s: failure = %v", want, err)
		}
		if text := detachedReplyText(err); strings.Contains(text, state) || !strings.Contains(text, want) {
			t.Errorf("reply = %q, want %q", text, want)
		}
	}
}
