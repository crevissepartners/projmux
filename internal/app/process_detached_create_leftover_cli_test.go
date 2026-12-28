package app

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/cli"
	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/projectlinks"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

const detachedLeftoverChildEnv = "PMX_TEST_DETACHED_LEFTOVER"

// The test binary stands in for the product.
func exitIfDetachedLeftoverChild() {
	if os.Getenv(detachedLeftoverChildEnv) == "" || len(os.Args) < 2 || strings.HasPrefix(os.Args[1], "-") {
		return
	}
	if err := Run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// A supervisor receives only the provider environment, so a file in the
// fixture's HOME asks it to hold its start.
const holdProviderStartFile = "hold-provider-start"

func heldProviderStartMarker() string {
	path := filepath.Join(os.Getenv("HOME"), holdProviderStartFile)
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path + "-held"
}

// serveSupervisorHoldingItsStart starts the provider but keeps that start from
// the owner until the provider has ended, and writes the owner's PID to marker.
// So the owner is held where its provider runs and the Registry does not know
// the child yet.
func serveSupervisorHoldingItsStart(marker string) error {
	status := os.NewFile(5, "status")
	syscall.CloseOnExec(5)
	read, write, err := os.Pipe()
	if err != nil {
		return err
	}
	relayed := make(chan struct{})
	go func() {
		defer close(relayed)
		var held []byte
		lines := bufio.NewReader(read)
		for n := 0; ; n++ {
			line, err := lines.ReadBytes('\n')
			if held = append(held, line...); n != 1 {
				_, _ = status.Write(held)
				held = nil
			} else {
				_ = os.WriteFile(marker+".part", []byte(strconv.Itoa(os.Getppid())), 0600)
				_ = os.Rename(marker+".part", marker)
			}
			if err != nil {
				return
			}
		}
	}()
	err = processhost.ServeSupervisor(os.NewFile(3, "lifetime"), os.NewFile(4, "spec"), write)
	<-relayed
	_ = os.WriteFile(marker+"-ended", nil, 0600)
	return err
}

type detachedLeftover struct {
	processCreateCLI
	args   []string
	before coremetadata.Registry
}

func newDetachedLeftover(t *testing.T, provider string) detachedLeftover {
	t.Helper()
	var f detachedLeftover
	if provider == aiModeCodex {
		codex := newProcessCodexCreateCLI(t)
		f.processCreateCLI, f.args = codex.processCreateCLI, codex.args("--detach", "--", "initial task")
	} else {
		f.processCreateCLI = newProcessCreateCLI(t)
		f.args = f.processCreateCLI.args("--detach", "--", "initial task")
	}
	f.before = mustRegistry(t, f.processCreateCLI)
	return f
}

// nothingLeft wants the Registry's resources as they were before the create.
func (f detachedLeftover) nothingLeft(t *testing.T) {
	t.Helper()
	reg := mustRegistry(t, f.processCreateCLI)
	if len(reg.Agents) != len(f.before.Agents) || len(reg.Panes) != len(f.before.Panes) || len(reg.Windows) != len(f.before.Windows) {
		t.Errorf("left behind: agents %+v", reg.Agents)
	}
}

// A create that is refused after it reserved its Agent takes the reservation
// back. An initial task is part of that reservation, and so of what is taken.
func TestDetachedCreateRefusalLeavesNoAgentCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	for _, tc := range []struct {
		name, provider, want string
		foreground, promptless,
		badLinks bool
	}{
		{name: "managed base", provider: aiModeCodex, badLinks: true, want: "codex-managed-base-unavailable"},
		{name: "managed base, no task", provider: aiModeCodex, badLinks: true, promptless: true, want: "codex-managed-base-unavailable"},
		{name: "managed base, foreground", provider: aiModeCodex, badLinks: true, foreground: true, want: "codex-managed-base-unavailable"},
		{name: "codex cannot run", provider: aiModeCodex, want: "no such file or directory"},
		{name: "claude cannot run", provider: aiModeClaude, want: "no such file or directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDetachedLeftover(t, tc.provider)
			if tc.badLinks {
				paths, err := config.DefaultPathsFromEnv()
				if err != nil {
					t.Fatal(err)
				}
				path, err := projectlinks.NewDefaultStore(paths).Path(f.project)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(path, []byte("{broken"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(filepath.Join(f.root, tc.provider), []byte("#!/projmux-fixture/no-interpreter\n"), 0700); err != nil {
				t.Fatal(err)
			}
			args := f.args
			if tc.promptless {
				args = args[:len(args)-2]
			}
			if tc.foreground {
				args = append([]string{}, args...)
				args[len(args)-3] = "--detach=false"
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			started := time.Now()
			out, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
			t.Logf("%s: %v\n%s", time.Since(started), err, out)
			if err == nil || !bytes.Contains(out, []byte(tc.want)) || !bytes.Contains(out, []byte("remaining: none")) || bytes.Contains(out, []byte("cleanup-unconfirmed")) {
				t.Errorf("err = %v, output = %s", err, out)
			}
			if took := time.Since(started); took > 8*time.Second {
				t.Errorf("the refusal took %s", took)
			}
			f.nothingLeft(t)
		})
	}
}

// A create that ends while its provider starts takes its Agent back, although
// the Registry never knew the provider.
func TestDetachedCreateCancelledWhileItsProviderStartsLeavesNoAgentCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		for _, end := range []string{"SIGTERM", "deadline"} {
			for _, window := range []string{"existing", "new"} {
				t.Run(provider+"/"+end+"/"+window+" window", func(t *testing.T) {
					f := newDetachedLeftover(t, provider)
					held := f.holdProviderStart(t)
					ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
					defer cancel()
					var out string
					var err error
					if end == "SIGTERM" {
						args := append([]string{}, f.args...)
						if window == "new" {
							args = createWindowArgs(args)
						}
						out, err = held.terminate(t, ctx, args)
					} else {
						options := processAgentCreateOptions{Project: selector.Ref{Kind: coremetadata.KindProject, UID: f.project}, Window: selector.Ref{Kind: coremetadata.KindWindow, UID: f.window}, Provider: provider, Name: "owned", Payload: []string{"initial task"}}
						if window == "new" {
							options.Window = selector.Ref{Kind: coremetadata.KindWindow, Name: "fresh"}
							options.NewWindow = &coremetadata.BootstrapWindow{Name: "fresh"}
						}
						out, err = held.expire(t, options)
					}
					t.Logf("%v\n%s", err, out)
					if err == nil || strings.Contains(out, "cleanup-unconfirmed") {
						t.Errorf("err = %v, output = %s", err, out)
					}
					f.nothingLeft(t)
				})
			}
		}
	}
}

// What an owner cannot take back is named to the caller at once, without the
// path of the state directory.
func TestDetachedCreateNamesWhatItsOwnerLeftCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	for _, tc := range []struct {
		name string
		end  func(t *testing.T, f heldProviderStart, caller *os.Process, owner int)
		want []string
	}{
		// The provider ended, but its actual Wait cannot be kept.
		{"unrecorded Wait", func(t *testing.T, f heldProviderStart, caller *os.Process, _ int) {
			if err := os.MkdirAll(filepath.Join(f.root, "state", "projmux", terminationJournalFile), 0700); err != nil {
				t.Error(err)
			}
			if err := caller.Signal(syscall.SIGTERM); err != nil {
				t.Error(err)
			}
		}, []string{"remaining agent uid:%s pane uid:%s", "cleanup: projmux delete agent uid:%[1]s", "its owner has ended; it said: ", "remaining window uid:"}},
		// The owner could not say anything.
		{"killed owner", func(t *testing.T, _ heldProviderStart, _ *os.Process, owner int) {
			if err := syscall.Kill(owner, syscall.SIGKILL); err != nil {
				t.Error(err)
			}
		}, []string{"possibly remaining agent uid:%s pane uid:%s", "inspect exact owner pid "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDetachedLeftover(t, aiModeClaude).holdProviderStart(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			var ended time.Time
			out, err := f.during(t, ctx, createWindowArgs(f.args), func(caller *os.Process, owner int) {
				ended = time.Now()
				tc.end(t, f, caller, owner)
			})
			took := time.Since(ended)
			t.Logf("%s: %v\n%s", took, err, out)
			// A killed owner leaves its provider to end on its own.
			processCLIUntil(t, ctx, func() bool { _, err := os.Stat(f.marker + "-ended"); return err == nil })
			reg := mustRegistry(t, f.processCreateCLI)
			if err == nil || len(reg.Agents) != 1 {
				t.Fatalf("err = %v, agents = %d", err, len(reg.Agents))
			}
			for _, want := range append(tc.want, "process-detached-cleanup-unconfirmed: ") {
				if strings.Contains(want, "%") {
					want = fmt.Sprintf(want, reg.Agents[0].Metadata.UID, reg.Agents[0].Status.PaneRef)
					want, _, _ = strings.Cut(want, "%!(EXTRA")
				}
				if !strings.Contains(out, want) {
					t.Errorf("output does not contain %q", want)
				}
			}
			if strings.Contains(out, filepath.Join(f.root, "state")) {
				t.Error("output names the state directory")
			}
			if took > 8*time.Second {
				t.Errorf("the answer took %s", took)
			}
		})
	}
}

// The same holds once the provider is recorded: for an Agent that its label
// protects, and for a Registry that can no longer be read.
func TestDetachedCreateCancelledInItsHookNamesWhatRemainsCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	for _, broken := range []bool{false, true} {
		t.Run(map[bool]string{false: "protected", true: "unreadable Registry"}[broken], func(t *testing.T) {
			f := newDetachedLeftover(t, aiModeClaude)
			marker := filepath.Join(f.root, "hook-started")
			f.config(t, "[hooks.post-create]\nruntime = \"process\"\nrun = "+fmt.Sprintf("%q", "printf 1 > "+marker+"; sleep 20")+"\n")
			args := createWindowArgs(f.args)
			if !broken {
				args = append([]string{"create", "agent", "--label", coremetadata.LabelProtected + "=true"}, args[2:]...)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			var agent coremetadata.Agent
			var ended time.Time
			out, err := heldProviderStart{f, f.binary, marker}.during(t, ctx, args, func(caller *os.Process, _ int) {
				agent = mustRegistry(t, f.processCreateCLI).Agents[0]
				if broken {
					if err := os.WriteFile(f.store.Path(), []byte("{"), 0600); err != nil {
						t.Error(err)
					}
				}
				ended = time.Now()
				if err := caller.Signal(syscall.SIGTERM); err != nil {
					t.Error(err)
				}
			})
			took := time.Since(ended)
			t.Logf("%s: %v\n%s", took, err, out)
			for _, want := range []string{"process-detached-cleanup-unconfirmed: remaining agent uid:" + agent.Metadata.UID + " pane uid:" + agent.Status.PaneRef, "it said: ", "remaining window uid:"} {
				if err == nil || !strings.Contains(out, want) {
					t.Errorf("err = %v, output does not contain %q", err, want)
				}
			}
			if strings.Contains(out, filepath.Join(f.root, "state")) || took > 8*time.Second {
				t.Errorf("output names the state directory, or came after %s", took)
			}
		})
	}
}

// A refusal says so with the same code when its Agent is protected.
func TestDetachedCreateRefusalNamesItsProtectedAgentCLI(t *testing.T) {
	f := newDetachedLeftover(t, aiModeClaude)
	f.config(t, "[hooks.post-create]\nruntime = \"process\"\nrun = \"exit 7\"\n")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	args := append([]string{"create", "agent", "--label", coremetadata.LabelProtected + "=true"}, f.args[2:]...)
	out, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
	reg := mustRegistry(t, f.processCreateCLI)
	if err == nil || len(reg.Agents) != 1 {
		t.Fatalf("err = %v, agents = %d\n%s", err, len(reg.Agents), out)
	}
	for _, want := range []string{"process-post-create-hook-failed", "agent-protected", "process-detached-cleanup-unconfirmed: remaining agent uid:" + reg.Agents[0].Metadata.UID + " pane uid:" + reg.Agents[0].Status.PaneRef} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("output does not contain %q\n%s", want, out)
		}
	}
}

// A Registry that cannot be read before the create is refused without its path.
func TestDetachedCreateHidesThePathOfAnUnreadableRegistryCLI(t *testing.T) {
	f := newDetachedLeftover(t, aiModeClaude)
	if err := os.WriteFile(f.store.Path(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	started := time.Now()
	out, err := exec.CommandContext(ctx, f.binary, f.args...).CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte(detachedOwnerRegistryUnreadable)) || bytes.Contains(out, []byte(filepath.Join(f.root, "state"))) || time.Since(started) > 8*time.Second {
		t.Errorf("after %s: %v\n%s", time.Since(started), err, out)
	}
}

func createWindowArgs(args []string) []string {
	for i := range args {
		if args[i] == "--window" {
			args[i+1] = "fresh"
			return append(args[:i:i], append([]string{"--create-window"}, args[i:]...)...)
		}
	}
	return args
}

type heldProviderStart struct {
	detachedLeftover
	binary, marker string
}

func (f detachedLeftover) holdProviderStart(t *testing.T) heldProviderStart {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(detachedLeftoverChildEnv, "1")
	hold := filepath.Join(f.root, holdProviderStartFile)
	if err = os.WriteFile(hold, nil, 0600); err != nil {
		t.Fatal(err)
	}
	return heldProviderStart{f, binary, hold + "-held"}
}

// owner is the PID of the owner whose provider start is held.
func (h heldProviderStart) owner(t *testing.T, ctx context.Context) int {
	t.Helper()
	var pid int
	processCLIUntil(t, ctx, func() bool {
		raw, err := os.ReadFile(h.marker)
		if err == nil {
			pid, err = strconv.Atoi(string(raw))
		}
		return err == nil
	})
	return pid
}

// during runs the public command and calls end once its provider start is held.
func (h heldProviderStart) during(t *testing.T, ctx context.Context, args []string, end func(caller *os.Process, owner int)) (string, error) {
	t.Helper()
	command := exec.CommandContext(ctx, h.binary, args...)
	var out bytes.Buffer
	command.Stdout, command.Stderr = &out, &out
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	}()
	end(command.Process, h.owner(t, ctx))
	err := command.Wait()
	waited = true
	return out.String(), err
}

func (h heldProviderStart) terminate(t *testing.T, ctx context.Context, args []string) (string, error) {
	t.Helper()
	return h.during(t, ctx, args, func(caller *os.Process, _ int) {
		if err := caller.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
	})
}

// expire creates as the public command does, with a shorter deadline.
func (h heldProviderStart) expire(t *testing.T, options processAgentCreateOptions) (string, error) {
	t.Helper()
	caller, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	request := processDetachedRequest{Options: options, Caller: caller, Output: cli.OutputModeDefault, RegistryPath: h.store.Path()}
	err = launchProcessDetached(ctx, h.binary, request, &createCommand{store: newResourceStore()}, &out, &out)
	if _, markerErr := os.Stat(h.marker); markerErr != nil {
		t.Fatalf("the deadline came before the provider started: %v", err)
	}
	return fmt.Sprintf("%s%v", &out, err), err
}
