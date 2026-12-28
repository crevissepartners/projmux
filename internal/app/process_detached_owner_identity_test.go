package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// The launcher's end gives the owner another parent, and no process can be
// identified across that change. So the owner names itself only after it, no
// matter how late the launcher ends.
func TestDetachedOwnerNamesItselfAfterItsLauncherEnded(t *testing.T) {
	binary := sdkCreateBinary(t)
	root := shortTempDomain(t)
	t.Setenv("HOME", root)
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	parentFile := filepath.Join(root, "launcher-pid")
	launcher := filepath.Join(root, "late-launcher")
	script := fmt.Sprintf("#!/bin/sh\necho $$ >%q\n%s=$$ %q internal process-agent-owner &\nexec 3>&-\nsleep 0.5\n", parentFile, detachedLauncherPIDEnv, binary)
	if err := os.WriteFile(launcher, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	caller, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	begun := time.Now()
	// The wrong Registry ends this owner right after its identity.
	l := mutationruntime.ProcessDetachedLauncher{Executable: launcher, PayloadDir: root}
	reply, err := l.Launch(ctx, processDetachedRequest{Caller: caller, RegistryPath: filepath.Join(root, "other")}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || strings.Contains(err.Error(), "identity-handshake-failed") || !reply.Owner.Valid() {
		t.Fatalf("owner identity: %+v %v", reply, err)
	}
	if waited := time.Since(begun); waited < 500*time.Millisecond {
		t.Fatalf("owner named itself %v after a launcher that lives 500ms began", waited)
	}
	raw, err := os.ReadFile(parentFile)
	if err != nil || strings.TrimSpace(string(raw)) == fmt.Sprint(reply.Owner.PID) {
		t.Fatalf("launcher did not stay between caller and owner: %q %v", raw, err)
	}
}

func TestDetachedOwnerIdentityWaitsForItsLauncher(t *testing.T) {
	self := coremetadata.ProcessIdentity{PID: os.Getpid(), OwnerUID: 1000, Start: "birth"}
	unavailable := errors.New("process identity unavailable")
	for _, tc := range []struct {
		name           string
		launcher, ends int // the launcher is the parent for this many looks
		readErr        error
		want           string
		reads          int
	}{
		{name: "launcher already gone", launcher: 7, reads: 1},
		{name: "launcher ends later", launcher: 7, ends: 3, reads: 1},
		{name: "no launcher named", ends: 1 << 30, reads: 1},
		{name: "identity unreadable", launcher: 7, readErr: unavailable, want: unavailable.Error(), reads: 1},
		{name: "launcher never ends", launcher: 7, ends: 1 << 30, want: "process-detached-launcher-still-running: pid 7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			looks, reads := 0, 0
			parent := func() int {
				looks++
				if looks <= tc.ends {
					return 7
				}
				return 1
			}
			read := func(pid int) (coremetadata.ProcessIdentity, int, error) {
				reads++
				if tc.launcher != 0 && looks <= tc.ends {
					t.Error("identity read before the launcher ended")
				}
				return self, 1, tc.readErr
			}
			identity, err := detachedOwnerIdentity(tc.launcher, parent, read, 50*time.Millisecond)
			if tc.want == "" {
				if err != nil || identity != self {
					t.Fatalf("identity = %+v %v", identity, err)
				}
			} else if err == nil || err.Error() != tc.want {
				t.Fatalf("refusal = %v, want %s", err, tc.want)
			}
			if reads != tc.reads {
				t.Fatalf("identity reads = %d, want %d", reads, tc.reads)
			}
		})
	}
}

// Whatever ends a launcher or owner before the owner has named itself reaches
// the caller once, as the first and only frame.
func TestDetachedStartSendsWhyItEndedBeforeAnIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, route, want string
		closedPayload     bool
	}{
		{name: "launcher without a request", route: "process-agent-launch", closedPayload: true, want: "file already closed"},
		{name: "owner without a request", route: "process-agent-owner", closedPayload: true, want: "file already closed"},
		// The writable handshake is a pipe, so no connection can be made of it.
		{name: "owner without a connection", route: "process-agent-owner", want: "getsockopt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, err := os.CreateTemp(t.TempDir(), "request")
			if err != nil {
				t.Fatal(err)
			}
			if tc.closedPayload {
				_ = payload.Close()
			}
			caller, handshake, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer caller.Close()
			failure := runProcessDetachedRoute(tc.route, handshake, payload, nil, nil)
			if failure == nil || !strings.Contains(failure.Error(), tc.want) {
				t.Fatalf("failure = %v, want %q", failure, tc.want)
			}
			sent, err := io.ReadAll(caller)
			if err != nil {
				t.Fatal(err)
			}
			var reply processDetachedReply
			if err := json.Unmarshal(sent, &reply); err != nil || reply.Error != failure.Error() || reply.Owner.Valid() {
				t.Fatalf("caller read %q (%v), want %v", sent, err, failure)
			}
		})
	}
}
