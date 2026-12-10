package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/cli"
	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/testutil/liveguard"
)

func newBoundaryDetachedFixture(t *testing.T, provider string) processCreateCLI {
	t.Helper()
	binary := sdkCreateBinary(t)
	root := shortTempDomain(t)
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	codexHome := filepath.Join(root, ".codex")
	if err := os.Mkdir(codexHome, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, ".claude"))
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	liveguard.MarkTest(t)
	python := filepath.Join(root, "provider.py")
	source := processClaudeProviderFixture
	if provider == aiModeCodex {
		source = patchFixture(t, processCodexProviderFixture, "import os,sys,json", "import os,sys,json,signal\nsignal.signal(signal.SIGTERM, lambda *_: sys.exit(0))")
		// Publish only after the provider actually consumed and completed
		// a turn/start. Keep the observed thread and payload, not a ready bit.
		source = patchFixture(t, source, "  elif prompt!='hold':complete()", `  elif prompt!='hold':
   complete()
   receipt=os.path.join(os.environ['HOME'],'completed-input')
   with open(receipt+'.tmp','w') as f:f.write(n['params']['threadId']+'\n'+current+'\n'+prompt+'\n')
   os.replace(receipt+'.tmp', receipt)`)
	}
	if err := os.WriteFile(python, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	wrapper := fmt.Sprintf("#!/bin/sh\nexport PMX_TEST_PROCESS_ROOT=%q PMX_TEST_PROCESS_BINARY=%q\nexec python3 -u %q\n", root, binary, python)
	if err := os.WriteFile(filepath.Join(root, provider), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	store := intmetadata.NewStore(intmetadata.PathFor(paths.StateDir))
	f := processCreateCLI{root: root, binary: binary, store: store}
	if _, err = store.Update(func(reg *coremetadata.Registry) error {
		m := intmetadata.DefaultMutator()
		p, err := m.RegisterProject(reg, coremetadata.RegisterProjectOptions{Root: root, DefaultShell: "/bin/sh", OperationID: "fixture-create"})
		if err == nil {
			f.project, f.window = p.Project.Metadata.UID, p.Windows[0].Metadata.UID
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

// Launch the actual detached owner directly so this test, unlike the
// intermediate launcher, retains the ability to reap that exact process.
func startBoundaryDetachedOwner(t *testing.T, ctx context.Context, f processCreateCLI, provider string) (processDetachedReply, <-chan error) {
	t.Helper()
	caller, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	req := processDetachedRequest{
		Options: processAgentCreateOptions{
			Project: selector.Ref{Kind: coremetadata.KindProject, UID: f.project},
			Window:  selector.Ref{Kind: coremetadata.KindWindow, UID: f.window},
			Name:    "owned", Provider: provider, Model: "stub-model", Effort: "low", Payload: []string{"initial task"},
		},
		Caller: caller, RegistryPath: f.store.Path(), Output: cli.OutputModeDefault,
	}
	payload, err := os.CreateTemp(f.root, "owner-request-")
	if err != nil {
		t.Fatal(err)
	}
	defer payload.Close()
	if err = os.Remove(payload.Name()); err != nil {
		t.Fatal(err)
	}
	if err = json.NewEncoder(payload).Encode(req); err != nil {
		t.Fatal(err)
	}
	if _, err = payload.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	syscall.CloseOnExec(pair[0])
	syscall.CloseOnExec(pair[1])
	parent := os.NewFile(uintptr(pair[0]), "test-handshake")
	child := os.NewFile(uintptr(pair[1]), "owner-handshake")
	defer child.Close()
	conn, err := net.FileConn(parent)
	_ = parent.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, f.binary, "internal", "process-agent-owner")
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	cmd.ExtraFiles = []*os.File{child, payload}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = child.Close()
	reaped := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		defer close(reaped)
		done <- cmd.Wait()
	}()
	t.Cleanup(func() {
		if ctx.Err() != nil {
			<-reaped // CommandContext has canceled the exact command.
			if stderr.Len() != 0 {
				t.Logf("owner stderr: %s", stderr.String())
			}
		}
	})
	dec := json.NewDecoder(conn)
	var identity, starting, ready processDetachedReply
	for _, reply := range []*processDetachedReply{&identity, &starting, &ready} {
		if err = dec.Decode(reply); err != nil || reply.Error != "" {
			t.Fatalf("detached owner handshake: %v %s", err, reply.Error)
		}
	}
	if identity.Owner.PID != cmd.Process.Pid || starting.Phase != "starting" || starting.Binding != ready.Binding || identity.Owner != ready.Owner || starting.Owner != ready.Owner {
		t.Fatalf("owner changed during startup: identity=%+v starting=%+v ready=%+v", identity.Owner, starting.Binding, ready.Binding)
	}
	if err = json.NewEncoder(conn).Encode("commit"); err != nil {
		t.Fatal(err)
	}
	var ack string
	if err = dec.Decode(&ack); err != nil || ack != "owned" {
		t.Fatalf("commit = %q, %v", ack, err)
	}
	return ready, done
}

func TestExternalDeleteReapsExactDetachedOwner(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := newBoundaryDetachedFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			ready, done := startBoundaryDetachedOwner(t, ctx, f, provider)
			b := ready.Binding
			// The owner commit is not a provider-readiness barrier. In the
			// Claude fixture the real SessionStart hook runs before the first
			// input is consumed. Prove the current child's registration and
			// completed first turn before asking the owner to stop.
			var reg coremetadata.Registry
			var err error
			processCLIUntil(t, ctx, func() bool {
				reg, err = f.store.LoadReadOnly()
				if err != nil {
					t.Fatal(err)
				}
				p, ok := reg.Pane(b.Pane)
				if !ok || p.Status.Activation.Process == nil || p.Status.ProcessSession == nil {
					return false
				}
				session, birth := p.Status.ProcessSession, p.Status.Activation.Process
				if birth.Binding != metadataProcessBinding(b) || birth.HostProcess != ready.Owner {
					t.Fatal("owner changed before provider readiness")
				}
				if provider == aiModeCodex {
					if session.ThreadID != "process-thread" {
						return false
					}
					raw, err := os.ReadFile(filepath.Join(f.root, "completed-input"))
					if errors.Is(err, os.ErrNotExist) {
						return false
					}
					if err != nil || string(raw) != "process-thread\nturn-1\ninitial task\n" {
						t.Fatalf("provider first turn completion = %q, %v", raw, err)
					}
				}
				view, observed := observeProcessHostOwnerContext(ctx, reg, f.store.Path(), *p)
				if !observed || view.Binding != b || view.State != "ready" || view.Turn || view.Exit != nil {
					return false
				}
				if provider == aiModeCodex {
					return true // The exact provider completion preceded this idle observation.
				}
				if session.SessionID != "process-session" || session.ConnectionID == "" {
					return false
				}
				socket := processClaudeHostSocket(f.store.Path(), b.Pane, b.Generation)
				identity, err := localipc.InspectOwnedSocket(socket)
				if err != nil {
					return false
				}
				request := claudeProcessCheck{Binding: b, Session: session.SessionID, Lookup: true}
				var registered claudeProcessCheckResult
				if err := localipc.ExchangeOwnedJSON(ctx, socket, identity, birth.HostProcess, request, &registered); err != nil {
					return false
				}
				return registered.Valid && registered.Binding == b && registered.Process == birth.Child &&
					registered.Registration != nil && registered.Registration.Ready &&
					registered.Registration.Authority.Process == birth.Child && registered.Registration.Authority.SessionID == session.SessionID
			})
			a, agentOK := reg.Agent(b.Agent)
			p, paneOK := reg.Pane(b.Pane)
			if !agentOK || !paneOK || a.Status.PaneRef != b.Pane || p.Metadata.OwnerUID() != b.Agent || p.Status.Activation.Process == nil {
				t.Fatal("detached owner did not commit a reciprocal Agent and Pane")
			}
			activation := p.Status.Activation.Process
			owner, ownerParent, err := localipc.Process(ready.Owner.PID)
			if err != nil || ownerParent != os.Getpid() || owner != ready.Owner || activation.HostProcess != owner || activation.Binding != metadataProcessBinding(b) {
				t.Fatalf("owner identity not pinned by Store and kernel: %+v %v", owner, err)
			}
			child, ppid, err := localipc.Process(activation.Child.PID)
			if err != nil || child != activation.Child || ppid <= 0 {
				t.Fatalf("child identity not pinned by Store and kernel: %+v parent=%d %v", child, ppid, err)
			}
			supervisor, supervisorParent, err := localipc.Process(ppid)
			if err != nil || !supervisor.Valid() || supervisorParent != owner.PID {
				t.Fatalf("provider parent is not supervised by the exact owner: %+v parent=%d %v", supervisor, supervisorParent, err)
			}
			socket := processClaudeHostSocket(f.store.Path(), b.Pane, b.Generation)
			if provider == aiModeCodex {
				socket = processCodexHostSocket(f.store.Path(), b.Pane, b.Generation)
			}
			if _, err = os.Stat(socket); err != nil {
				t.Fatalf("missing exact control socket before delete: %v", err)
			}

			req, err := newProcessAgentDeleteRequest(processAgentDeleteOptions{Agent: selector.Ref{UID: b.Agent, Raw: "uid:" + b.Agent}})
			if err != nil {
				t.Fatal(err)
			}
			result, err := deleteProcessAgent(ctx, req)
			if err != nil || result.Agent != b.Agent || result.Pane != b.Pane || result.Runtime != processDeleteRuntimeStopped ||
				result.DryRun || result.Evidence != "wait:normal exit=0" {
				t.Fatalf("exact delete = %+v, %v", result, err)
			}
			select {
			case err = <-done:
				if err != nil {
					t.Fatalf("same detached owner Wait: %v", err)
				}
			case <-ctx.Done():
				t.Fatal("same detached owner never completed")
			}
			for _, birth := range []coremetadata.ProcessIdentity{owner, supervisor, child} {
				now, _, readErr := localipc.Process(birth.PID)
				if (readErr == nil && now == birth) || (readErr != nil && !errors.Is(readErr, localipc.ErrProcessAbsent)) {
					t.Fatalf("could not prove retirement of %+v: %+v %v", birth, now, readErr)
				}
			}
			reg, err = f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := reg.Agent(b.Agent); ok {
				t.Fatal("deleted Agent remains on disk")
			}
			if _, ok := reg.Pane(b.Pane); ok {
				t.Fatal("deleted Pane remains on disk")
			}
			if _, err = os.Lstat(filepath.Dir(socket)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("exact generation left a control lease: %v", err)
			}
			path := filepath.Join(filepath.Dir(filepath.Dir(f.store.Path())), diagnostics.LogDirName, diagnostics.LogFileName)
			events, err := diagnostics.NewStore(path).Read()
			if err != nil {
				t.Fatal(err)
			}
			stops := 0
			for _, event := range events {
				if event.Level == "warn" || event.Level == "error" {
					t.Fatalf("unexpected diagnostic after exact delete: %+v", event)
				}
				if event.Event == "agent.owner.stop" && event.OwnerPID == owner.PID && event.AgentUID == b.Agent &&
					event.PaneUID == b.Pane && event.Generation == b.Generation && event.Code == "owner.stop."+string(diagnostics.OwnerStopControl) {
					stops++
				}
			}
			if stops != 1 {
				t.Fatalf("exact owner Stop journal events = %d, want one", stops)
			}
		})
	}
}
