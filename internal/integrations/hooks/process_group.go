package hooks

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
)

// hookTerminationSignals are the signals that end projmux while a hook runs.
// The hook sits in its own process group, so a terminal SIGINT/SIGHUP aimed at
// projmux's group no longer reaches it; forwardTerminationSignals covers that.
var hookTerminationSignals = [...]os.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM}

const (
	hookSighup = iota
	hookSigint
	hookSigterm
)

// startInOwnProcessGroup makes cmd the leader of a new process group and
// makes context cancellation (timeout or parent cancel) SIGKILL that whole
// group, so children and grandchildren the hook started stop with it.
func startInOwnProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return killProcessGroup(cmd.Process)
	}
}

// killProcessGroup SIGKILLs the group led by p. When the group is already gone
// it falls back to p.Kill, which keeps the default Cmd.Cancel result
// (os.ErrProcessDone for a finished process) and therefore Wait's outcome.
func killProcessGroup(p *os.Process) error {
	err := syscall.Kill(-p.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return p.Kill()
	}
	return err
}

type hookSignalSet uint8

// One slot per signal prevents repeated HUPs from crowding out a pending
// TERM. Like the OS, we coalesce repeats of the same signal.
type hookSignalInbox [len(hookTerminationSignals)]chan os.Signal

// Subscribe before Start can make a separate process group. A caller's
// ignored signals are left alone, since Notify would un-ignore them.
func subscribeHookLaunchSignals() hookSignalInbox {
	var wanted hookSignalSet
	for i, sig := range hookTerminationSignals {
		if !signal.Ignored(sig) {
			wanted |= 1 << i
		}
	}
	return subscribeHookSignals(wanted)
}

func subscribeHookSignals(wanted hookSignalSet) (inbox hookSignalInbox) {
	for i, sig := range hookTerminationSignals {
		if wanted&(1<<i) != 0 {
			inbox[i] = make(chan os.Signal, 1)
			signal.Notify(inbox[i], sig)
		}
	}
	return inbox
}

func (inbox hookSignalInbox) subscribed() (wanted hookSignalSet) {
	for i, ch := range inbox {
		if ch != nil {
			wanted |= 1 << i
		}
	}
	return wanted
}

func (inbox hookSignalInbox) stop() (pending hookSignalSet) {
	for i, ch := range inbox {
		if ch == nil {
			continue
		}
		signal.Stop(ch)
		select {
		case <-ch:
			pending |= 1 << i
		default:
		}
	}
	return pending
}

func (set hookSignalSet) reraise() {
	for i, sig := range hookTerminationSignals {
		if set&(1<<i) != 0 {
			reraiseSignal(sig)
		}
	}
}

// forwardTerminationSignals catches SIGINT, SIGTERM, and SIGHUP while the hook
// p runs. On a signal it kills the hook's group, stops catching, and re-raises
// the signal on projmux. On Linux the re-raise targets the calling thread, so
// a caller with the default disposition dies by it before release returns. On
// macOS it is process-directed and not deterministic, so the caller may still
// pass Run before it dies. A caller that catches the signal with its own
// Notify channel receives it once more, and Run returns. A signal the caller
// ignores is left alone, since Notify would un-ignore it. The returned release
// must be called once Wait has returned; a signal that arrives after that is
// re-raised without killing the finished hook.
//
// Concurrent hooks each register their own inbox. Every inbox receives the
// signal, each kills its own group before Stop, and a re-raise reaches the
// inboxes still registered, so the default action only runs once every
// running hook's group is dead. Process-level handlers elsewhere (e.g.
// signal.NotifyContext) may see the signal a second time, which they tolerate.
func forwardTerminationSignals(p *os.Process, launch hookSignalInbox) (release func()) {
	wanted := launch.subscribed()
	if wanted == 0 {
		return func() {}
	}

	// Overlap subscriptions so there is no unhandled gap. Stop waits for
	// dispatch to quiesce: an early signal isn't stranded in Go's signal
	// queue while Wait reaps the leader or releases its forwarding scope.
	running := subscribeHookSignals(wanted)
	if early := launch.stop(); early != 0 {
		_ = killProcessGroup(p)
		// A signal arriving during the handoff can appear in both inboxes;
		// merge by kind so it is re-raised only once.
		(early | running.stop()).reraise()
		return func() {}
	}

	var (
		mu       sync.Mutex
		finished bool
	)
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		var received hookSignalSet
		select {
		case <-running[hookSighup]:
			received = 1 << hookSighup
		case <-running[hookSigint]:
			received = 1 << hookSigint
		case <-running[hookSigterm]:
			received = 1 << hookSigterm
		case <-done:
			return
		}
		mu.Lock()
		if !finished {
			_ = killProcessGroup(p)
		}
		mu.Unlock()
		(received | running.stop()).reraise()
	}()

	return func() {
		mu.Lock()
		finished = true
		mu.Unlock()
		close(done)
		<-exited
		running.stop().reraise()
	}
}
