package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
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

// A transaction hides only a failure to read. What its change refused, and who
// holds the lock, still reach the caller.
func TestDetachedOwnerRegistryUpdateHidesOnlyAFailedRead(t *testing.T) {
	refused := errors.New("process creation scope changed during preparation")
	unread := errors.New("open /private/registry.json")
	locked := fmt.Errorf("metadata: %w; holder: pid 42", intmetadata.ErrLockTimeout)
	for _, tc := range []struct {
		name          string
		before, after error
		want          string
	}{
		{name: "read", before: unread, want: "process-detached-registry-unreadable"},
		{name: "lock", before: locked, want: locked.Error()},
		{name: "change", after: refused, want: refused.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := &createCommand{store: &resourceStore{update: func(change func(*coremetadata.Registry) error) (coremetadata.Registry, error) {
				if tc.before != nil {
					return coremetadata.Registry{}, tc.before
				}
				return coremetadata.Registry{}, change(&coremetadata.Registry{})
			}}}
			hideDetachedRegistryReads(command, nil)
			_, err := command.store.update(func(*coremetadata.Registry) error { return tc.after })
			if err == nil || err.Error() != tc.want || !(errors.Is(err, tc.before) || errors.Is(err, tc.after)) {
				t.Fatalf("update failed with %v, want %s", err, tc.want)
			}
		})
	}
}
