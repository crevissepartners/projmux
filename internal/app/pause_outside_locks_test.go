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
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

// pauseOutsideLocks: the order the tests use today.
func pauseOutsideLocks(t *testing.T, ctx context.Context, process coremetadata.ProcessIdentity, locks ...string) (release func()) {
	t.Helper()
	var held []*os.File
	for _, path := range locks {
		lock, err := localstate.AcquireFileLockContext(ctx, path, 2*time.Second, nil)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, lock)
	}
	time.Sleep(5 * time.Millisecond)
	if err := syscall.Kill(process.PID, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	processCLIUntil(t, ctx, func() bool {
		out, err := exec.CommandContext(ctx, "/bin/ps", "-o", "state=", "-p", fmt.Sprint(process.PID)).Output()
		return err == nil && bytes.HasPrefix(bytes.TrimSpace(out), []byte("T"))
	})
	return func() {
		for _, lock := range held {
			_ = lock.Close()
		}
	}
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
