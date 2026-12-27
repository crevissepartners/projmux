package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

const claudeIdleHandOverChildEnv = "PMX_TEST_IDLE_HAND_OVER_PROGRAM"

// served is the fixture's registration as the helper holds it.
func (f *claudeRelayFixture) served() *claudeServedRegistration {
	h := f.handoff
	return &claudeServedRegistration{bootstrap: h.Bootstrap, store: intmetadata.NewStore(h.Bootstrap.RegistryPath), route: f.route,
		leasePath: h.LeasePath, leaseIdentity: h.LeaseIdentity,
		coordinationPath: h.CoordinationPath, coordinationIdentity: h.CoordinationIdentity, providerIdentity: h.ProviderIdentity,
		resolveRoute: processClaudeRouteResolver(h.Bootstrap.RegistryPath, *h.Bootstrap.ProcessProof)}
}

func (f *claudeRelayFixture) start(t *testing.T) (claudeIdleStart, string) {
	t.Helper()
	data, err := newClaudeIdleStart(f.served())
	if err != nil {
		t.Fatal(err)
	}
	var start claudeIdleStart
	if err := json.Unmarshal(data, &start); err != nil {
		t.Fatal(err)
	}
	return start, string(data)
}

// What the program answers by itself is what a worker answers to the same bytes.
func TestClaudeIdleStartAnswersAsAWorkerDoes(t *testing.T) {
	t.Parallel()
	f := newClaudeRelayFixture(t)
	start, data := f.start(t)
	if start.Handoff != f.data(t) || strings.Count(data, "fixture-token") != 1 {
		t.Fatal("the token is not in the hand-off alone")
	}
	if text := start.String() + start.GoString(); strings.Contains(text, "fixture-token") {
		t.Fatal("the start message prints its token")
	}
	self, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	worker := f.worker(t, "", nil, "")
	kinds := map[string]bool{}
	for _, direct := range start.Direct {
		worker.send(claudeRelayFrame{T: "req", ID: 1, Data: direct.Request, Peer: &self, Parent: direct.Parent})
		answer := worker.next()
		if answer.T != "resp" || answer.Data != direct.Answer {
			t.Errorf("%s: worker answered %q, the program would answer %q", direct.Request, answer.Data, direct.Answer)
		}
		var response claudeCoordinationResponse
		if err := json.Unmarshal([]byte(direct.Answer), &response); err != nil {
			t.Fatal(err)
		}
		kinds[response.Kind] = true
	}
	if len(kinds) != 3 || !kinds["ready"] || !kinds["qualified"] || !kinds["boundary-closed"] {
		t.Fatalf("direct answers = %v", kinds)
	}
	for operation, want := range map[string]string{"": "refused", "explicit-reply": "reply-refused"} {
		var response claudeCoordinationResponse
		if err := json.Unmarshal([]byte(start.Refusals[operation]), &response); err != nil || response.Kind != want || response.Version != claudeCoordinationVersion {
			t.Errorf("refusal of %q = %+v, %v", operation, response, err)
		}
	}
	// The host says the same bytes again, and other bytes once the registration
	// is another one.
	bootstrap := f.handoff.Bootstrap
	lookup, answer, err := readClaudeHostLookup(*bootstrap.ProcessProof, bootstrap.Registration)
	if err != nil || lookup != start.Host.Lookup || answer != start.Host.Answer {
		t.Fatalf("a second lookup differs: %v", err)
	}
	f.owner.replaceRegistration()
	if _, _, err := readClaudeHostLookup(*bootstrap.ProcessProof, bootstrap.Registration); err == nil {
		t.Fatal("another registration was taken for this one")
	}
	if _, err := newClaudeIdleStart(f.served()); err == nil {
		t.Fatal("a registration that is over was handed over")
	}
}

// A program that cannot take the registration leaves this process serving it.
func TestClaudeIdleHandOverRefusals(t *testing.T) {
	t.Parallel()
	f := newClaudeRelayFixture(t)
	dir := t.TempDir()
	script := func(name, body string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	good := script("good", "echo projmux-idle-helper 1\n", 0o700)
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o700); err != nil {
		t.Fatal(err)
	}
	tooLarge := f.served()
	tooLarge.bootstrap.PriorRegistrationGeneration = strings.Repeat("x", 1<<20)
	gone := f.served()
	gone.route.Generation += "-other"
	for _, test := range []struct {
		name, program string
		served        *claudeServedRegistration
		want          diagnostics.ClaudeRegistrationReason
	}{
		{"no program", filepath.Join(dir, "none"), f.served(), diagnostics.ClaudeRegistrationIdleHelperMissing},
		{"a directory", dir, f.served(), diagnostics.ClaudeRegistrationIdleHelperMissing},
		{"a pipe", fifo, f.served(), diagnostics.ClaudeRegistrationIdleHelperMissing},
		{"not executable", script("plain", "", 0o600), f.served(), diagnostics.ClaudeRegistrationIdleHelperMissing},
		{"another version", script("other", "echo projmux-idle-helper 2\n", 0o700), f.served(), diagnostics.ClaudeRegistrationIdleHelperIncompatible},
		{"a failing program", script("failing", "echo projmux-idle-helper 1\nexit 1\n", 0o700), f.served(), diagnostics.ClaudeRegistrationIdleHelperIncompatible},
		{"a silent program", script("silent", "exec sleep 30\n", 0o700), f.served(), diagnostics.ClaudeRegistrationIdleHelperIncompatible},
		{"a silent child", script("child", "echo projmux-idle-helper 1\nsleep 30 &\n", 0o700), f.served(), diagnostics.ClaudeRegistrationIdleHelperIncompatible},
		{"a registration that is over", good, gone, diagnostics.ClaudeRegistrationIdleHelperNotStarted},
		{"a message no pipe holds", good, tooLarge, diagnostics.ClaudeRegistrationIdleHelperNotStarted},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			listeners := make([]*net.UnixListener, 2)
			for i := range listeners {
				listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: "", Net: "unix"})
				if err != nil {
					t.Fatal(err)
				}
				defer listener.Close()
				listeners[i] = listener
			}
			began := time.Now()
			if got := handOverClaudeRegistration(test.program, test.served, listeners[0], listeners[1]); got != test.want {
				t.Errorf("%q, want %q", got, test.want)
			}
			if took := time.Since(began); took > 10*time.Second {
				t.Errorf("the helper answered nothing for %s", took)
			}
		})
	}
}

// TestClaudeIdleHandOverChild is the process that the test below replaces.
func TestClaudeIdleHandOverChild(t *testing.T) {
	program := os.Getenv(claudeIdleHandOverChildEnv)
	if program == "" {
		t.Skip("hand over process entry")
	}
	// Whatever started the tests may have left descriptors open in all of them.
	// Those are not the hand-over's.
	for fd := 3; fd < 64; fd++ {
		syscall.CloseOnExec(fd)
	}
	f := newClaudeRelayFixture(t)
	lease, coordination := f.lease.Unix, f.coordination.Unix
	t.Fatalf("not handed over: %s", handOverClaudeRegistration(program, f.served(), lease, coordination))
}

// claudeIdleProgramEnv makes this test binary the program. When it names a path,
// the check also replaces what is there, as an install would.
const claudeIdleProgramEnv = "PMX_TEST_IDLE_PROGRAM"

func init() {
	replace := os.Getenv(claudeIdleProgramEnv)
	if replace == "" || len(os.Args) < 2 {
		return
	}
	switch os.Args[1] {
	case "check":
		if err := os.Rename(replace+".next", replace); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Println("projmux-idle-helper 1")
	case "internal":
		fmt.Println("pid", os.Getpid())
		fmt.Println("args", strings.Join(os.Args[1:5], " "), len(os.Args)-1)
		start, _ := os.ReadFile("/proc/self/fd/" + os.Args[5])
		fmt.Println("start", string(start))
		for i, name := range []string{"lease", "coordination", "image"} {
			target, _ := os.Readlink("/proc/self/fd/" + os.Args[6+i])
			fmt.Println(name, target)
		}
		for fd := range 64 {
			target, _ := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
			fmt.Println("descriptor", fd, "->", target)
		}
	default:
		return
	}
	os.Exit(0)
}

// The program becomes this very process, also when an install replaces its file
// after the check. It gets the start message, the two listeners, and this
// projmux, and nothing else.
func TestClaudeIdleHandOverReplacesTheProcess(t *testing.T) {
	t.Parallel()
	program := filepath.Join(t.TempDir(), claudeIdleHelperProgram)
	self, err := filepath.EvalSymlinks(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, program); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program+".next", []byte("#!/bin/sh\necho replaced\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestClaudeIdleHandOverChild$")
	command.Env = append(os.Environ(), claudeIdleHandOverChildEnv+"="+program, claudeIdleProgramEnv+"="+program)
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	output, _ := io.ReadAll(stdout)
	if err := command.Wait(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	got := map[string]string{}
	for line := range strings.Lines(string(output)) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		got[name] = value
	}
	var pid int
	if err := json.Unmarshal([]byte(got["pid"]), &pid); err != nil || pid != command.Process.Pid {
		t.Errorf("the program runs as %q, the helper was %d", got["pid"], command.Process.Pid)
	}
	if want := "internal " + claudeEndpointHelperRoute + " serve 1 8"; got["args"] != want {
		t.Errorf("arguments = %q, want %q", got["args"], want)
	}
	var start claudeIdleStart
	if err := json.Unmarshal([]byte(got["start"]), &start); err != nil || len(start.Sockets) != 4 {
		t.Errorf("start message = %v, %v", start, err)
	}
	if !strings.HasPrefix(got["lease"], "socket:") || !strings.HasPrefix(got["coordination"], "socket:") || got["lease"] == got["coordination"] {
		t.Errorf("listeners = %q %q", got["lease"], got["coordination"])
	}
	if got["image"] != self {
		t.Errorf("image = %q, want %q", got["image"], self)
	}
	if _, err := os.Lstat(program + ".next"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the program was not replaced after its check: %v", err)
	}
	// Standard output is the one other pipe. The start message's was read here
	// and is still open.
	if sockets, pipes := strings.Count(string(output), "-> socket:"), strings.Count(string(output), "-> pipe:"); sockets != 2 || pipes != 2 {
		t.Errorf("the program inherited %d sockets and %d pipes:\n%s", sockets, pipes, output)
	}
}

// Requests wait while a hand-over is tried, and the helper answers them when it
// did not happen.
func TestClaudeEndpointServesWhatItCouldNotHandOver(t *testing.T) {
	t.Parallel()
	entered, leave := make(chan struct{}), make(chan struct{})
	h := startClaudeIdleOwnHelper(t, func(idle *claudeEndpointIdleOptions) {
		idle.handOver = func(served *claudeServedRegistration, lease, coordination *net.UnixListener) {
			if !served.current() || lease.Addr().String() != served.leasePath || coordination.Addr().String() != served.coordinationPath {
				t.Error("the hand-over was given something else")
			}
			close(entered)
			<-leave
		}
	})
	<-entered
	route, reason := processClaudeRouteResolver(h.path, h.proof)(mustLoadClaudeIdleOwn(t, h.path), h.agentUID)
	if reason != "" {
		t.Fatal(reason)
	}
	target, ok := claudeadapter.TargetForRoute(route)
	if !ok {
		t.Fatal("exact coordination target unavailable")
	}
	answered := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		response, err := requestClaudeCoordination(ctx, h.path, route, claudeCoordinationRequest{Version: claudeCoordinationVersion, Operation: "probe", Target: target})
		if err == nil && response.Kind != "ready" {
			err = errors.New(response.Kind)
		}
		answered <- err
	}()
	select {
	case err := <-answered:
		t.Fatalf("answered during the hand-over: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(leave)
	if err := <-answered; err != nil {
		t.Fatal(err)
	}
	h.probe.awaitTicks(t, h.done, 2)
}

func TestClaudeIdleHelperPathNeedsTheSetting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	if got := claudeIdleHelperPath(); got != "" {
		t.Fatalf("without the setting = %q", got)
	}
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.ExperimentalClaudeIdleHelperFile(), []byte("on\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := claudeIdleHelperPath(), filepath.Join(filepath.Dir(executable), claudeIdleHelperProgram); got != want {
		t.Fatalf("with the setting = %q, want %q", got, want)
	}
}

// The census counts the program as the endpoint helper it replaced.
func TestClaudeIdleHelperImageIsAnEndpointHelper(t *testing.T) {
	t.Parallel()
	argv := []string{"/opt/bin/projmux", "internal", claudeEndpointHelperRoute, "serve", "1", "3", "4", "5", "6"}
	for _, test := range []struct{ exe, want string }{
		{"/opt/bin/projmux-idle-helper", "/opt/bin/projmux"},
		{"/opt/bin/projmux-idle-helper (deleted)", "/opt/bin/projmux (deleted)"},
		{"/other/bin/projmux-idle-helper", "/other/bin/projmux-idle-helper"},
		{"/opt/bin/projmux", "/opt/bin/projmux"},
	} {
		got := claudeIdleHelperImage(codexProcessImage{PID: 2, Exe: test.exe, Cmdline: argv})
		if got.Exe != test.want {
			t.Errorf("%s: image = %q, want %q", test.exe, got.Exe, test.want)
		}
	}
	image := claudeIdleHelperImage(codexProcessImage{PID: 2, Exe: "/opt/bin/projmux-idle-helper (deleted)", Cmdline: argv})
	for _, role := range projectProjmuxProcessVintage("/opt/bin/projmux", 1, []codexProcessImage{image}, true).Roles {
		if role.Role == projmuxProcessRoleAgentEndpoint && role.Replaced == 1 {
			return
		}
	}
	t.Fatal("the program is not counted as a replaced agent endpoint")
}
