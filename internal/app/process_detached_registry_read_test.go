package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// A detached create or resume whose owner cannot read the Registry is told so
// by code. The first reply names no path of the owner's state directory.
func TestDetachedOwnerFirstReplyHidesTheRegistryPath(t *testing.T) {
	binary := sdkCreateBinary(t)
	caller, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	damages := map[string]func(path string) error{
		"malformed": func(path string) error { return os.WriteFile(path, []byte("{"), 0600) },
		"directory": func(path string) error { return os.Mkdir(path, 0700) },
		"lost": func(path string) error {
			return os.WriteFile(filepath.Join(filepath.Dir(path), "registry.initialized"), []byte("{}"), 0600)
		},
	}
	previous := coremetadata.ProcessBinding{AgentUID: "agent-source", PaneUID: "pane-source", Generation: "generation-source"}
	requests := map[string]struct {
		request processDetachedRequest
		code    string
	}{
		"create":          {processDetachedRequest{Options: processAgentCreateOptions{Provider: "claude", Project: selector.Ref{Kind: coremetadata.KindProject, UID: "proj-source"}}}, "create-execution-failed"},
		"resume":          {processDetachedRequest{Resume: &processDetachedResumeRequest{Agent: "agent-source", Previous: previous}}, "resume-execution-failed"},
		"resume for peer": {processDetachedRequest{Resume: &processDetachedResumeRequest{Agent: "agent-source", Previous: previous, WaitForPeer: true}}, "resume-execution-failed"},
	}
	for damage, apply := range damages {
		for name, tc := range requests {
			for _, sdk := range []bool{false, true} {
				label := name + " " + damage
				if sdk {
					label += " sdk"
				}
				t.Run(label, func(t *testing.T) {
					root := shortTempDomain(t)
					paths := config.Paths{ConfigDir: filepath.Join(root, "config", "projmux"), StateDir: filepath.Join(root, "state", "projmux")}
					t.Setenv("HOME", root)
					t.Setenv("XDG_CONFIG_HOME", filepath.Dir(paths.ConfigDir))
					t.Setenv("XDG_STATE_HOME", filepath.Dir(paths.StateDir))
					registry := intmetadata.PathFor(paths.StateDir)
					if err := errors.Join(os.MkdirAll(filepath.Dir(registry), 0700), apply(registry)); err != nil {
						t.Fatal(err)
					}
					request := tc.request
					request.Caller, request.RegistryPath = caller, registry
					launcher := mutationruntime.ProcessDetachedLauncher{Executable: binary, PayloadDir: root}
					if sdk {
						frozen := &mutationruntime.ProcessCreateContext{Paths: paths, HomeDir: root, Executable: binary, Environment: []string{"HOME=" + root, "XDG_CONFIG_HOME=" + filepath.Dir(paths.ConfigDir), "XDG_STATE_HOME=" + filepath.Dir(paths.StateDir), "PATH=" + os.Getenv("PATH")}}
						launcher.Environment = frozen.Environment
						if request.Resume != nil {
							request.ResumeContext = frozen
						} else {
							request.Context = frozen
						}
					}
					ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
					defer cancel()
					var output bytes.Buffer
					reply, err := launcher.Launch(ctx, request, &output, &output)
					if err == nil || err.Error() != "process-detached-registry-unreadable" || reply.ErrorCode != tc.code {
						t.Fatalf("caller read %v (code %q), want process-detached-registry-unreadable (%s)", err, reply.ErrorCode, tc.code)
					}
					if raw, _ := json.Marshal(reply); strings.Contains(string(raw), root) || output.Len() != 0 {
						t.Fatalf("reply = %s, output %q", raw, &output)
					}
				})
			}
		}
	}
}

// A Registry lost after the reservation fails a read of its own, and then the
// cleanup. The reply names no path and still says what remains.
func TestDetachedReplyHidesARegistryLostAfterReservation(t *testing.T) {
	root := t.TempDir()
	registry := intmetadata.PathFor(root)
	if err := errors.Join(os.MkdirAll(filepath.Dir(registry), 0700), os.WriteFile(filepath.Join(filepath.Dir(registry), "registry.initialized"), []byte("{}"), 0600)); err != nil {
		t.Fatal(err)
	}
	binding := processhost.Binding{Host: "op-new", Project: "proj-source", Window: "win-source", Agent: "agent-source", Pane: "pane-source", Generation: "generation-new", Operation: "op-new"}
	_, lost := captureManagedCodexBaseOwner(registry, binding)
	if !errors.Is(lost, intmetadata.ErrRegistryStateLost) {
		t.Fatalf("read = %v", lost)
	}
	owner := processAgentCreateResult{Binding: binding, Provider: aiModeCodex, registryPath: registry}
	resumed := processAgentResumeResult{Binding: binding, owner: owner, previousRecord: &coremetadata.ProcessSessionRecord{}}
	storage := intmetadata.NewStore(registry)
	command := &createCommand{store: &resourceStore{load: storage.LoadReadOnly, snapshot: storage.LoadReadOnly, update: storage.Update, mutator: intmetadata.DefaultMutator, stateDir: func() (string, error) { return root, nil }}}
	for name, failure := range map[string]error{
		"create": command.failProcessCreate(&owner, lost),
		"resume": resumed.fail(lost),
	} {
		text := detachedReplyText(failure)
		if !strings.Contains(failure.Error(), root) || strings.Contains(text, root) || !strings.Contains(text, "process-detached-registry-unreadable") || !strings.Contains(text, "agent-source") {
			t.Fatalf("%s reply = %q, failure = %q", name, text, failure)
		}
	}
}

// Only a failed read is replaced by its code. A change that was refused keeps
// its text, and so does a lock that cannot be opened, except for the directory.
func TestDetachedReplyKeepsOtherRegistryFailures(t *testing.T) {
	state := t.TempDir()
	storage := intmetadata.NewStore(intmetadata.PathFor(state))
	keep := func(*coremetadata.Registry) error { return nil }
	if _, err := storage.Update(keep); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("process creation scope changed during preparation")
	if _, err := storage.Update(func(*coremetadata.Registry) error { return refused }); err == nil || detachedReplyText(err) != refused.Error() {
		t.Fatalf("change = %v", err)
	}
	flock := storage.Path() + ".flock"
	if err := errors.Join(os.Remove(flock), os.Mkdir(flock, 0700)); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.LoadReadOnly(); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Update(keep); err == nil || detachedReplyText(err) != "metadata: open registry lock: open metadata/registry.json.flock: is a directory" || !strings.Contains(err.Error(), flock) {
		t.Fatalf("lock = %v", err)
	}
}

// The reservation refuses a Registry that reads but holds an invalid name. That
// is a usage error too, and its text still names the file.
func TestDetachedOwnerHidesAnInvalidRegistryPath(t *testing.T) {
	binary := sdkCreateBinary(t)
	caller, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	root := shortTempDomain(t)
	state, bin := filepath.Join(root, "state", "projmux"), filepath.Join(root, "bin")
	if err := errors.Join(os.Mkdir(bin, 0700), os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nexit 3\n"), 0700)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Dir(state))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	client, err := projmux.NewClient(projmux.Options{HomeDir: root, StateDir: state, ConfigDir: filepath.Join(root, "config", "projmux"), SocketPath: filepath.Join(root, "unused.sock")})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"target", "other-project"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := client.CreateProject(context.Background(), core.CreateProjectRequest{Root: filepath.Join(root, name), Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	registry := intmetadata.PathFor(state)
	raw, err := os.ReadFile(registry)
	if err != nil {
		t.Fatal(err)
	}
	damaged := bytes.ReplaceAll(raw, []byte(`"name": "other-project"`), []byte(`"name": "bad name"`))
	if bytes.Equal(raw, damaged) {
		t.Fatal("the fixture holds no name to damage")
	}
	if err := os.WriteFile(registry, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	request := processDetachedRequest{Caller: caller, RegistryPath: registry, Options: processAgentCreateOptions{Provider: "claude", Project: selector.Ref{Kind: coremetadata.KindProject, Name: "target"}, NewWindow: &coremetadata.BootstrapWindow{Name: "mywin"}}}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	var output bytes.Buffer
	reply, err := mutationruntime.ProcessDetachedLauncher{Executable: binary, PayloadDir: root}.Launch(ctx, request, &output, &output)
	if err == nil || err.Error() != "process-detached-registry-unreadable" || reply.ErrorCode != "create-request-invalid" {
		t.Fatalf("caller read %v (code %q)", err, reply.ErrorCode)
	}
}
