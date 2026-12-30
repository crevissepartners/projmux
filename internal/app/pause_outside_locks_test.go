package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

// pauseOutsideLocks stops a process that holds none of the locks and waits for
// none, and returns with the locks held by the test. The caller checks what
// they guard, releases them and continues the process.
//
// The process is stopped first and the locks are taken after it. Taken before,
// a process that queues behind the test is handed the lock on release: macOS
// completes the wait of a stopped process, which then keeps the lock until it
// is continued. A process stopped inside a critical section is let go on and
// stopped again.
func pauseOutsideLocks(t *testing.T, ctx context.Context, process coremetadata.ProcessIdentity, locks ...string) (release func()) {
	t.Helper()
	var held []*os.File
	release = func() {
		for _, lock := range held {
			_ = lock.Close()
		}
		held = nil
	}
	signal := func(sig syscall.Signal) {
		t.Helper()
		// Only the process the caller named: PID 0 is this test's own group.
		if identity, _, err := localipc.Process(process.PID); err != nil || process.PID <= 0 || identity != process {
			t.Fatalf("%v of process %+v, found %+v: %v", sig, process, identity, err)
		}
		if err := syscall.Kill(process.PID, sig); err != nil {
			t.Fatal(err)
		}
	}
	stopped := false
	// Neither a failure nor a retry leaves it stopped or a lock held.
	defer func() {
		if stopped {
			release()
			continuePaused(process)
		}
	}()
	for {
		signal(syscall.SIGSTOP)
		stopped = true
		processCLIUntil(t, ctx, func() bool {
			out, err := exec.CommandContext(ctx, "/bin/ps", "-o", "state=", "-p", fmt.Sprint(process.PID)).Output()
			return err == nil && bytes.HasPrefix(bytes.TrimSpace(out), []byte("T"))
		})
		busy := false
		for _, path := range locks {
			lock, err := tryFileLock(path)
			if errors.Is(err, syscall.EWOULDBLOCK) {
				busy = true
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, lock)
		}
		if !busy {
			stopped = false
			return release
		}
		release()
		signal(syscall.SIGCONT)
		stopped = false
		select {
		case <-ctx.Done():
			t.Fatal("the process was never outside its locks")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// continuePaused continues a process on a path that already fails. It signals
// only the process it is given, never another one that took over its PID.
func continuePaused(process coremetadata.ProcessIdentity) {
	if identity, _, err := localipc.Process(process.PID); err == nil && process.PID > 0 && identity == process {
		_ = syscall.Kill(process.PID, syscall.SIGCONT)
	}
}

// deferredPauseLocks names the locks a waiting claimant takes and a sender
// needs: the one of its claim and the one of the shared inbox.
func deferredPauseLocks(t *testing.T, f processCreateCLI, claimPath string) []string {
	t.Helper()
	inbox := messagestore.NewStore(filepath.Dir(filepath.Dir(f.store.Path()))).Path()
	if err := localstate.EnsurePrivateDir(filepath.Dir(inbox)); err != nil {
		t.Fatal(err)
	}
	return []string{claimPath + ".lock", inbox + ".flock"}
}

// tryFileLock takes the lock only if nothing holds it now. It never joins the
// queue of the lock.
func tryFileLock(path string) (*os.File, error) {
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, localstate.PrivateFileMode)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	return lock, nil
}

const pauseLockUserEnv = "PMX_TEST_PAUSE_LOCK_USER"

// A paused process must not keep a lock from the others: neither one it held
// when it was stopped nor one it was waiting for, which macOS hands to it while
// it is stopped.
func TestDetachedProcessPauseOutsideLocks(t *testing.T) {
	if path := os.Getenv(pauseLockUserEnv); path != "" {
		fmt.Println("started")
		for {
			lock, err := localstate.AcquireFileLock(path, 10*time.Second, nil)
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond)
			_ = lock.Close()
			time.Sleep(time.Millisecond)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "claim.lock")
	user := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDetachedProcessPauseOutsideLocks$")
	user.Env = append(os.Environ(), pauseLockUserEnv+"="+path)
	stdout, err := user.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = user.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = user.Process.Kill()
		_ = user.Wait()
	}()
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "started\n" {
		t.Fatalf("lock user: %q %v", line, err)
	}
	process, _, err := localipc.Process(user.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	for round := range 20 {
		pauseOutsideLocks(t, ctx, process, path)()
		// Long enough for a lock the kernel hands over to arrive.
		time.Sleep(20 * time.Millisecond)
		lock, err := tryFileLock(path)
		if err != nil {
			t.Fatalf("round %d: the paused process keeps the lock: %v", round, err)
		}
		_ = lock.Close()
		if err = user.Process.Signal(syscall.SIGCONT); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
