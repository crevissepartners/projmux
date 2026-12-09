package hooks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// blockingHookWithChildren leaves a background child and a foreground child
// (a grandchild of projmux) running, records both pids in the hook's cwd, and
// blocks. The trailing `exit 0` keeps sh from exec'ing the foreground child in
// place of itself, so both pids are real descendants of the hook's sh.
const blockingHookWithChildren = `sleep 300 & echo $! > bg.pid; sh -c 'echo $$ > fg.pid; exec sleep 301'; exit 0`

const signalHelperEnv = "PROJMUX_HOOKS_SIGNAL_HELPER"
const signalHelperDirEnv = "PROJMUX_HOOKS_SIGNAL_HELPER_DIR"
const signalHelperNumberEnv = "PROJMUX_HOOKS_SIGNAL_HELPER_NUMBER"
const signalHelperPhaseEnv = "PROJMUX_HOOKS_SIGNAL_HELPER_PHASE"
const signalHelperReadyFile = "signal-ready.pid"

func TestRunnerTimeoutKillsHookProcessGroup(t *testing.T) {
	t.Parallel()

	cwd := t.TempDir()
	cleanupHookPidFiles(t, cwd, "bg.pid", "fg.pid")
	runner, logger := processGroupRunner(t, blockingHookWithChildren, time.Second)

	_, err := runner.Run(context.Background(), EventPostCreate, Context{CWD: cwd})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !strings.Contains(logger.String(), "timed out after 1s") {
		t.Fatalf("expected timeout warning, got:\n%s", logger.String())
	}

	bg, fg := readHookPids(t, cwd)
	waitHookPidsGone(t, bg, fg)
}

func TestRunnerParentCancelKillsHookProcessGroup(t *testing.T) {
	t.Parallel()

	cwd := t.TempDir()
	cleanupHookPidFiles(t, cwd, "bg.pid", "fg.pid")
	runner, _ := processGroupRunner(t, blockingHookWithChildren, time.Minute)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan error, 1)
	go func() {
		ready <- waitForFiles(filepath.Join(cwd, "bg.pid"), filepath.Join(cwd, "fg.pid"))
		cancel()
	}()

	returned := make(chan error, 1)
	go func() {
		_, err := runner.Run(ctx, EventPostCreate, Context{CWD: cwd})
		returned <- err
	}()
	select {
	case err := <-returned:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Run() did not return after the parent context was canceled")
	}
	if err := <-ready; err != nil {
		t.Fatal(err)
	}

	bg, fg := readHookPids(t, cwd)
	waitHookPidsGone(t, bg, fg)
}

func TestRunnerOnTimeHookKeepsBackgroundChild(t *testing.T) {
	t.Parallel()

	cwd := t.TempDir()
	cleanupHookPidFiles(t, cwd, "bg.pid")
	runner, logger := processGroupRunner(t, `(sleep 300 & echo $! > bg.pid) >/dev/null 2>&1; exit 0`, 10*time.Second)

	_, err := runner.Run(context.Background(), EventPostCreate, Context{CWD: cwd})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if logger.Len() != 0 {
		t.Fatalf("logger output = %q, want empty", logger.String())
	}

	bg := readPidFile(t, filepath.Join(cwd, "bg.pid"))
	if !pidAlive(bg) {
		t.Fatalf("background child %d of an on-time hook was killed", bg)
	}
}

func TestRunnerHookRunsInOwnProcessGroup(t *testing.T) {
	t.Parallel()

	cwd := t.TempDir()
	cleanupHookPidFiles(t, cwd, "bg.pid")
	runner, _ := processGroupRunner(t, `(sleep 300 & echo $! > bg.pid) >/dev/null 2>&1; exit 0`, 10*time.Second)

	if _, err := runner.Run(context.Background(), EventPostCreate, Context{CWD: cwd}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	bg := readPidFile(t, filepath.Join(cwd, "bg.pid"))

	pgid, err := syscall.Getpgid(bg)
	if err != nil {
		t.Fatalf("Getpgid(%d) error = %v", bg, err)
	}
	if own := syscall.Getpgrp(); pgid == own {
		t.Fatalf("hook child %d runs in the caller's process group %d", bg, own)
	}
}

func TestRunnerReportsHookStartFailure(t *testing.T) {
	t.Parallel()

	cwd := t.TempDir()
	missing := filepath.Join(cwd, "missing-hook")
	runner := &Runner{Logger: os.Stderr}
	_, err := runner.runCommand(context.Background(), EventPostCreate, Context{CWD: cwd}, missing, nil,
		"global", time.Minute, outputLog, (*exec.Cmd).Start, func(*exec.Cmd) error {
			t.Fatal("Wait called after failed Start")
			return nil
		})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Run() error = %v, want missing executable", err)
	}
}

// TestRunnerHookSignalHelperProcess is not a test on its own. It is the child
// process the forwarding tests re-execute: it runs a blocking hook that only
// a signal to this process can end.
func TestRunnerHookSignalHelperProcess(t *testing.T) {
	if os.Getenv(signalHelperEnv) != "1" {
		return
	}
	cwd := os.Getenv(signalHelperDirEnv)
	phase := os.Getenv(signalHelperPhaseEnv)
	if phase == "start-many" || phase == "fail-many" {
		runHookWithSeveralEarlySignals(t, cwd, phase == "fail-many")
		return
	}
	number, err := strconv.Atoi(os.Getenv(signalHelperNumberEnv))
	if err != nil {
		t.Fatal(err)
	}
	sig := syscall.Signal(number)
	if signal.Ignored(sig) {
		t.Fatalf("helper inherited ignored signal %v", sig)
	}
	ready := func() error {
		return os.WriteFile(filepath.Join(cwd, signalHelperReadyFile), []byte(strconv.Itoa(os.Getpid())), 0600)
	}
	start, wait := (*exec.Cmd).Start, (*exec.Cmd).Wait
	switch phase {
	case "start":
		start = func(cmd *exec.Cmd) error {
			if err := cmd.Start(); err != nil {
				return err
			}
			// Observe delivery while Start is held open, then unsubscribe
			// before forwarding can begin. Stop waits for Go's signal dispatch
			// to quiesce, so a launch subscription must already have the signal.
			observed := make(chan os.Signal, 1)
			signal.Notify(observed, sig)
			defer signal.Stop(observed)
			if err := ready(); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "helper: observed %v while Start was held\n", <-observed)
			return nil
		}
	case "wait":
		wait = func(cmd *exec.Cmd) error {
			// Runner calls Wait only after transferring responsibility to the
			// running-hook forwarder. PIDs alone don't prove this transition.
			if err := ready(); err != nil {
				t.Fatal(err)
			}
			return cmd.Wait()
		}
	default:
		t.Fatalf("unknown signal helper phase %q", phase)
	}
	runner := &Runner{Logger: os.Stderr}
	_, err = runner.runCommand(context.Background(), EventPostCreate, Context{CWD: cwd}, "sh",
		[]string{"-c", blockingHookWithChildren}, "global", time.Minute, outputLog, start, wait)
	fmt.Fprintf(os.Stderr, "helper: Run returned: %v\n", err)
	parkAfterHookOnDarwin()
	os.Exit(3)
}

func parkAfterHookOnDarwin() {
	// Unlike Linux, Darwin can return from Run before the process-directed
	// re-raise takes effect. Only there, wait for the signal or parent cleanup.
	if runtime.GOOS == "darwin" {
		_, _ = os.Stdin.Read(make([]byte, 1))
	}
}

func runHookWithSeveralEarlySignals(t *testing.T, cwd string, failStart bool) {
	t.Helper()
	if signal.Ignored(syscall.SIGHUP) || signal.Ignored(syscall.SIGTERM) {
		t.Fatal("helper inherited ignored HUP or TERM")
	}
	// This caller keeps only HUP subscribed beyond Start. The temporary TERM
	// observer confirms delivery, then Stop restores TERM's default behavior.
	hups := make(chan os.Signal, 1)
	signal.Notify(hups, syscall.SIGHUP)
	defer signal.Stop(hups)

	wait := (*exec.Cmd).Wait
	name, args := "sh", []string{"-c", blockingHookWithChildren}
	if failStart {
		name, args = filepath.Join(cwd, "missing-hook"), nil
		wait = func(*exec.Cmd) error {
			t.Fatal("Wait called after failed Start")
			return nil
		}
	}
	start := func(cmd *exec.Cmd) error {
		err := cmd.Start()
		if failStart {
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Start error = %v, want missing executable", err)
			}
		} else {
			if err != nil {
				t.Fatal(err)
			}
			if err := waitForFiles(filepath.Join(cwd, "bg.pid"), filepath.Join(cwd, "fg.pid")); err != nil {
				t.Fatal(err)
			}
		}
		terms := make(chan os.Signal, 1)
		signal.Notify(terms, syscall.SIGTERM)
		defer signal.Stop(terms)
		for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGHUP, syscall.SIGTERM} {
			if err := syscall.Kill(os.Getpid(), sig); err != nil {
				t.Fatal(err)
			}
			observed := hups
			if sig == syscall.SIGTERM {
				observed = terms
			}
			if got := <-observed; got != sig {
				t.Fatalf("observed %v in Start, want %v", got, sig)
			}
		}
		fmt.Fprintln(os.Stderr, "helper: observed HUP, HUP, TERM while Start was held")
		return err
	}
	runner := &Runner{Logger: os.Stderr}
	_, err := runner.runCommand(context.Background(), EventPostCreate, Context{CWD: cwd}, name, args,
		"global", time.Minute, outputLog, start, wait)
	fmt.Fprintf(os.Stderr, "helper: multi-signal Run returned without TERM: %v\n", err)
	parkAfterHookOnDarwin()
	os.Exit(0) // Returning normally is the regression; parent requires SIGTERM.
}

func TestRunnerForwardsTerminationSignalToHookGroup(t *testing.T) {
	t.Parallel()
	runHookSignalTests(t, "wait")
}

func TestRunnerForwardsEarlyTerminationSignalToHookGroup(t *testing.T) {
	t.Parallel()
	runHookSignalTests(t, "start")
}

func TestRunnerPreservesDistinctLaunchSignals(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"start-many", "fail-many"} {
		t.Run(phase, func(t *testing.T) {
			t.Parallel()
			runHookSignalTest(t, phase, syscall.SIGTERM)
		})
	}
}

func runHookSignalTests(t *testing.T, phase string) {
	t.Helper()
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			runHookSignalTest(t, phase, sig)
		})
	}
}

func runHookSignalTest(t *testing.T, phase string, sig syscall.Signal) {
	t.Helper()
	many := phase == "start-many" || phase == "fail-many"
	cwd := t.TempDir()
	cleanupHookPidFiles(t, cwd, "bg.pid", "fg.pid")
	outputPath := filepath.Join(cwd, "helper.log")
	output, err := os.Create(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = output.Close() })
	readOutput := func() string {
		data, _ := os.ReadFile(outputPath)
		return string(data)
	}
	args := []string{os.Args[0], "-test.run=^TestRunnerHookSignalHelperProcess$", "-test.count=1"}
	var helper *exec.Cmd
	var ignored []string
	if signal.Ignored(sig) {
		ignored = append(ignored, strconv.Itoa(int(sig)))
	}
	if many && signal.Ignored(syscall.SIGHUP) {
		ignored = append(ignored, strconv.Itoa(int(syscall.SIGHUP)))
	}
	if len(ignored) > 0 {
		// Reset only the re-exec's disposition before the Go runtime
		// observes it. The test runner's inherited state is unchanged.
		helper = exec.Command("python3", append([]string{"-c",
			"import os,signal,sys\nfor sig in sys.argv[1].split(','): signal.signal(int(sig),signal.SIG_DFL)\nos.execv(sys.argv[2],sys.argv[2:])",
			strings.Join(ignored, ",")}, args...)...)
	} else {
		helper = exec.Command(args[0], args[1:]...)
	}
	helper.Env = append(os.Environ(), signalHelperEnv+"=1", signalHelperDirEnv+"="+cwd,
		signalHelperNumberEnv+"="+strconv.Itoa(int(sig)), signalHelperPhaseEnv+"="+phase)
	holdOpen, err := helper.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holdOpen.Close() })
	helper.Stdout = output
	helper.Stderr = output
	if err := helper.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	waited := make(chan error, 1)
	go func() { waited <- helper.Wait() }()
	exited := false
	t.Cleanup(func() {
		if !exited {
			_ = helper.Process.Kill()
			<-waited
		}
	})

	var bg, fg int
	if !many {
		if err := waitForFiles(filepath.Join(cwd, "bg.pid"), filepath.Join(cwd, "fg.pid"), filepath.Join(cwd, signalHelperReadyFile)); err != nil {
			t.Fatalf("%v\nhelper output:\n%s", err, readOutput())
		}
		if ready := readPidFile(t, filepath.Join(cwd, signalHelperReadyFile)); ready != helper.Process.Pid {
			t.Fatalf("%s ready in pid %d, want helper %d", phase, ready, helper.Process.Pid)
		}
		bg, fg = readHookPids(t, cwd)
		if err := helper.Process.Signal(sig); err != nil {
			t.Fatalf("signal helper: %v", err)
		}
	}
	select {
	case <-waited:
		exited = true
	case <-time.After(15 * time.Second):
		t.Fatalf("helper did not exit after %v\nhelper output:\n%s", sig, readOutput())
	}
	status, ok := helper.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != sig {
		t.Fatalf("helper exit = %v, want death by %v\nhelper output:\n%s", helper.ProcessState, sig, readOutput())
	}
	if many && !strings.Contains(readOutput(), "helper: observed HUP, HUP, TERM while Start was held") {
		t.Fatalf("missing Start signal receipt:\n%s", readOutput())
	}
	if phase == "start-many" {
		bg, fg = readHookPids(t, cwd)
	}
	if phase != "fail-many" {
		waitHookPidsGone(t, bg, fg)
	}
}

// TestRunnerReturnsWhenCallerCatchesTheSignal proves a caller that catches a
// termination signal with its own Notify channel survives the re-raise: the
// hook's group dies, the caller's channel receives the signal, and Run
// returns. It signals the test process itself, so it must not run in parallel.
func TestRunnerReturnsWhenCallerCatchesTheSignal(t *testing.T) {
	if signal.Ignored(syscall.SIGTERM) {
		t.Skipf("%v is ignored by this process; Notify would un-ignore it", syscall.SIGTERM)
	}

	other := make(chan os.Signal, 2)
	signal.Notify(other, syscall.SIGTERM)

	cwd := t.TempDir()
	cleanupHookPidFiles(t, cwd, "bg.pid", "fg.pid")
	runner, _ := processGroupRunner(t, blockingHookWithChildren, time.Minute)

	returned := make(chan error, 1)
	go func() {
		_, err := runner.Run(context.Background(), EventPostCreate, Context{CWD: cwd})
		returned <- err
	}()
	if err := waitForFiles(filepath.Join(cwd, "bg.pid"), filepath.Join(cwd, "fg.pid")); err != nil {
		t.Fatal(err)
	}
	bg, fg := readHookPids(t, cwd)

	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatalf("signal test process: %v", err)
	}
	select {
	case err := <-returned:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Run() did not return after a SIGTERM the caller catches")
	}
	select {
	case sig := <-other:
		if sig != syscall.SIGTERM {
			t.Fatalf("caller received %v, want %v", sig, syscall.SIGTERM)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("caller's Notify channel did not receive SIGTERM within 5s")
	}
	waitHookPidsGone(t, bg, fg)
	signal.Stop(other)
}

func processGroupRunner(t *testing.T, run string, timeout time.Duration) (*Runner, *bytes.Buffer) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("process groups require POSIX")
	}
	globalConfigPath := filepath.Join(t.TempDir(), "global", "config.toml")
	writeFileEnsuringDir(t, globalConfigPath, "[hooks.post-create]\nrun = "+strconv.Quote(run))
	logger := &bytes.Buffer{}
	return &Runner{GlobalConfigPath: globalConfigPath, Logger: logger, Timeout: timeout}, logger
}

// readHookPids reads the pid files blockingHookWithChildren writes. A missing
// file fails the test: without the pids the kill assertion would pass
// vacuously.
func readHookPids(t *testing.T, cwd string) (bg, fg int) {
	t.Helper()
	return readPidFile(t, filepath.Join(cwd, "bg.pid")), readPidFile(t, filepath.Join(cwd, "fg.pid"))
}

func readPidFile(t *testing.T, path string) int {
	t.Helper()
	pid, err := parsePidFile(path)
	if err != nil {
		t.Fatalf("hook pid file %s not written before the hook ended: %v", path, err)
	}
	return pid
}

func parsePidFile(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("pid file %s holds %q", path, data)
	}
	return pid, nil
}

// waitForFiles polls until every path holds a pid, bounded to 10s.
func waitForFiles(paths ...string) error {
	deadline := time.Now().Add(10 * time.Second)
	for {
		missing := ""
		for _, path := range paths {
			if _, err := parsePidFile(path); err != nil {
				missing = path
				break
			}
		}
		if missing == "" {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("hook pid file %s was not written within 10s", missing)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitHookPidsGone fails unless every pid is gone within 5s.
func waitHookPidsGone(t *testing.T, pids ...int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var alive []int
		for _, pid := range pids {
			if pidAlive(pid) {
				alive = append(alive, pid)
			}
		}
		if len(alive) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("hook descendants %v still running 5s after the hook ended", alive)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// pidAlive reports whether pid is a running process. A zombie awaiting its
// reaper counts as gone.
func pidAlive(pid int) bool {
	if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
		return false
	}
	if data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		// The state follows the parenthesized command name.
		if idx := bytes.LastIndexByte(data, ')'); idx >= 0 && idx+2 < len(data) && data[idx+2] == 'Z' {
			return false
		}
	}
	return true
}

// cleanupHookPidFiles SIGKILLs, by exact pid, every process recorded in the
// named pid files under dir that is still running when the test ends, so a
// failing run leaks nothing.
func cleanupHookPidFiles(t *testing.T, dir string, names ...string) {
	t.Cleanup(func() {
		for _, name := range names {
			pid, err := parsePidFile(filepath.Join(dir, name))
			if err == nil && pidAlive(pid) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
}
