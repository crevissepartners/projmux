package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// An owner that has named itself and then ends before its first reply tells
// the caller why, as one fixed code that carries no value of the request.
func TestDetachedOwnerSendsWhyItEndedBeforeItsFirstReply(t *testing.T) {
	binary := sdkCreateBinary(t)
	root := shortTempDomain(t)
	t.Setenv("HOME", root)
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	const secret = "private-value"
	registry := intmetadata.PathFor(filepath.Join(root, "state", "projmux"))
	other := filepath.Join(root, secret, "registry.json")
	caller, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	stranger := caller
	stranger.Start = secret
	frozen := &mutationruntime.ProcessCreateContext{Executable: filepath.Join(root, secret), HomeDir: root}
	source := coremetadata.Agent{Metadata: coremetadata.ObjectMeta{UID: "agent-source"}}
	resume := &processDetachedResumeRequest{Agent: "agent-source", Prompt: mutationruntime.ProcessResumeFirstFrame{Kind: secret}}
	relaunch := &processDetachedRelaunchRequest{Args: []string{"--" + secret}, Source: source}
	otherTarget := &processDetachedRelaunchRequest{Args: []string{"uid:" + secret, "--detach"}, Source: source}

	type start struct {
		name, want string
		request    any
	}
	starts := []start{
		{"create options", "process-detached-create-request-invalid", processDetachedRequest{Caller: caller, RegistryPath: registry, Options: processAgentCreateOptions{Provider: secret}}},
		{"resume request", "process-detached-resume-request-invalid", processDetachedRequest{Caller: caller, RegistryPath: registry, Resume: resume}},
		{"relaunch arguments", "process-detached-relaunch-request-invalid", processDetachedRequest{Caller: caller, RegistryPath: registry, Relaunch: relaunch}},
		{"relaunch of another Agent", "process-detached-relaunch-request-invalid", processDetachedRequest{Caller: caller, RegistryPath: registry, Relaunch: otherTarget}},
		{"relaunch beside resume", "process-detached-relaunch-request-invalid", processDetachedRequest{Caller: caller, RegistryPath: registry, Resume: resume, Relaunch: relaunch}},
		{"create context", "process-detached-context-invalid", processDetachedRequest{Caller: caller, RegistryPath: registry, Context: frozen}},
		{"resume context", "process-detached-context-invalid", processDetachedRequest{Caller: caller, RegistryPath: registry, Resume: resume, ResumeContext: frozen}},
		{"relaunch context", "process-detached-context-invalid", processDetachedRequest{Caller: caller, RegistryPath: registry, Relaunch: relaunch, RelaunchContext: frozen}},
		{"create context beside resume", "process-detached-context-create-only", processDetachedRequest{Caller: caller, RegistryPath: registry, Resume: resume, Context: frozen}},
		{"unreadable", "process-detached-request-unreadable", map[string]string{secret: secret}},
	}
	for name, wire := range map[string]processDetachedRequest{"create": {}, "resume": {Resume: resume}, "relaunch": {Relaunch: relaunch}} {
		wire.Caller, wire.RegistryPath = stranger, registry
		starts = append(starts, start{name + " caller", "process-detached-caller-identity-invalid", wire})
		wire.Caller, wire.RegistryPath = caller, other
		starts = append(starts, start{name + " registry", "process-detached-registry-mismatch", wire})
	}
	for _, tc := range starts {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			var output bytes.Buffer
			reply, err := mutationruntime.ProcessDetachedLauncher{Executable: binary, PayloadDir: root}.Launch(ctx, tc.request, &output, &output)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("caller read %v, want %s", err, tc.want)
			}
			if raw, _ := json.Marshal(reply); strings.Contains(string(raw), secret) || !reply.Owner.Valid() || reply.Binding.Agent != "" || output.Len() != 0 {
				t.Fatalf("reply = %s, output %q", raw, &output)
			}
		})
	}
	if _, err := os.Stat(registry); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused start wrote the Registry: %v", err)
	}
}

// Only the first reply is owed: a failure without a code of its own still says
// so without its text, and one the owner has already answered is not repeated.
func TestDetachedOwnerFirstReplyIsSentOnce(t *testing.T) {
	owner := coremetadata.ProcessIdentity{PID: 42, OwnerUID: 1000, Start: "birth"}
	private := errors.New("open /private/registry.json")
	for _, tc := range []struct {
		name     string
		answered bool
		failure  error
		want     string
	}{
		{name: "code", failure: detachedOwnerRegistryUnreadable.because(private), want: "process-detached-registry-unreadable"},
		{name: "no code", failure: private, want: "process-detached-owner-start-failed"},
		{name: "already answered", answered: true, failure: private},
		{name: "no failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent bytes.Buffer
			replies := &detachedOwnerReplies{Writer: &sent}
			if tc.answered {
				if _, err := replies.Write([]byte("{}\n")); err != nil {
					t.Fatal(err)
				}
				sent.Reset()
			}
			replies.finish(owner, tc.failure)
			if tc.want == "" {
				if sent.Len() != 0 {
					t.Fatalf("sent %q", &sent)
				}
				return
			}
			var reply processDetachedReply
			if err := json.Unmarshal(sent.Bytes(), &reply); err != nil || reply.Error != tc.want || reply.Owner != owner {
				t.Fatalf("sent %q (%v), want %s", &sent, err, tc.want)
			}
		})
	}
}

// The owner keeps the whole failure for itself; the caller gets the code, once.
func TestDetachedOwnerRouteKeepsItsOwnFailure(t *testing.T) {
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	file := os.NewFile(uintptr(pair[0]), "caller")
	conn, err := net.FileConn(file)
	_ = file.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	payload, err := os.CreateTemp(t.TempDir(), "request")
	if err != nil {
		t.Fatal(err)
	}
	failure := runProcessDetachedRoute("process-agent-owner", os.NewFile(uintptr(pair[1]), "owner"), payload, nil, nil)
	if !errors.Is(failure, detachedOwnerRequestUnreadable) || !errors.Is(failure, io.EOF) {
		t.Fatalf("failure = %v", failure)
	}
	decoder := json.NewDecoder(conn)
	var named, refused processDetachedReply
	if err := errors.Join(decoder.Decode(&named), decoder.Decode(&refused)); err != nil {
		t.Fatal(err)
	}
	if !named.Owner.Valid() || named.Error != "" || refused.Owner != named.Owner || refused.Error != "process-detached-request-unreadable" {
		t.Fatalf("frames = %+v, %+v", named, refused)
	}
	if err := decoder.Decode(&refused); !errors.Is(err, io.EOF) {
		t.Fatalf("a third frame: %+v %v", refused, err)
	}
}
