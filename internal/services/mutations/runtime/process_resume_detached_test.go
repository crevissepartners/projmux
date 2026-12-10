package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

func TestDetachedResumeExplicitZeroOwnerUID(t *testing.T) {
	// Use a recorded root identity without starting any privileged process.
	owner := m.ProcessIdentity{PID: 42, Start: "boot:birth", OwnerUID: 0}
	for _, tc := range []struct {
		name, frame string
		matches     bool
	}{
		{name: "explicit-zero", frame: `{"Owner":{"pid":42,"start":"boot:birth","ownerUID":0}}`, matches: true},
		{name: "omitted", frame: `{"Owner":{"pid":42,"start":"boot:birth"}}`},
		{name: "null", frame: `{"Owner":{"pid":42,"start":"boot:birth","ownerUID":null}}`},
		{name: "mismatch", frame: `{"Owner":{"pid":42,"start":"boot:birth","ownerUID":1}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := detachedReplyExplicitOwnerMatches(json.RawMessage(tc.frame), owner); got != tc.matches {
				t.Fatalf("explicit owner match=%t, want %t", got, tc.matches)
			}
		})
	}
}

func TestDetachedResumeWireSelectsCleanupPath(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PMX_TEST_RESUME_WIRE_EXEC", exe)
	launcher := filepath.Join(t.TempDir(), "launcher")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\nexec \"$PMX_TEST_RESUME_WIRE_EXEC\" -test.run '^TestDetachedResumeWireFixture$'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"exact", "missing-owner", "partial-owner", "invalid-frame", "lost", "late"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("PMX_TEST_RESUME_WIRE_MODE", mode)
			reg, _, pane := stopFixture()
			request := ProcessDetachedResumeRequest{Agent: pane.Metadata.OwnerUID(), Previous: pane.Status.ProcessSession.Binding}
			var called, readRegistry bool
			l := ProcessDetachedLauncher{Executable: launcher, Cleanup: func(owner m.ProcessIdentity, reply ProcessDetachedReply) error {
				called = true
				if !owner.Valid() || reply.Owner != owner {
					t.Errorf("lost the existing failure owner: reply=%+v handshake=%+v", reply.Owner, owner)
				}
				ctx, cancel := context.WithCancel(context.Background())
				cancel() // Observe the first path even if the fixture owner is still retiring.
				_, err := awaitDetachedProcessResumeCleanup(ctx, func() (m.Registry, error) {
					readRegistry = true
					return reg, nil
				}, "", request, owner, reply)
				return err
			}}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, err := l.Launch(ctx, ProcessDetachedResumeEnvelope{Resume: &request}, io.Discard, io.Discard)
			wantErr := "refused fixture"
			if mode == "lost" || mode == "invalid-frame" {
				wantErr = "process-detached-startup-handshake-failed"
			}
			if err == nil || !strings.Contains(err.Error(), wantErr) || !called || readRegistry != (mode != "exact") {
				t.Fatalf("wire refusal: cleanup called=%t, Registry wait path=%t, error=%v", called, readRegistry, err)
			}
		})
	}
}

// The shell wrapper starts the test binary as the launcher. Like the real
// launcher, it hands both descriptors to a separate, fixture-only owner.
func TestDetachedResumeWireFixture(t *testing.T) {
	mode := os.Getenv("PMX_TEST_RESUME_WIRE_MODE")
	if mode == "" {
		return
	}
	handshake, payload := os.NewFile(3, "handshake"), os.NewFile(4, "payload")
	defer handshake.Close()
	defer payload.Close()
	if os.Getenv("PMX_TEST_RESUME_WIRE_OWNER") == "" {
		cmd := exec.Command(os.Getenv("PMX_TEST_RESUME_WIRE_EXEC"), "-test.run", "^TestDetachedResumeWireFixture$")
		cmd.Env = append(os.Environ(), "PMX_TEST_RESUME_WIRE_OWNER=1")
		cmd.ExtraFiles = []*os.File{handshake, payload}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Process.Release(); err != nil {
			t.Fatal(err)
		}
		return
	}
	var wire ProcessDetachedResumeEnvelope
	if err := json.NewDecoder(payload).Decode(&wire); err != nil {
		t.Fatal(err)
	}
	conn, err := net.FileConn(handshake)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	owner, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(conn)
	if err := enc.Encode(ProcessDetachedReply{Owner: owner}); err != nil {
		t.Fatal(err)
	}
	binding := processResumeHostBinding(wire.Resume.Previous)
	switch mode {
	case "lost":
		// Supply EOF without retiring until the caller finishes its identity check.
		if err := conn.(*net.UnixConn).CloseWrite(); err != nil {
			t.Fatal(err)
		}
	case "exact", "missing-owner", "partial-owner", "invalid-frame", "late":
		if mode == "late" {
			if err := enc.Encode(ProcessDetachedReply{Owner: owner, Binding: binding, Phase: "starting"}); err != nil {
				t.Fatal(err)
			}
		}
		reply := map[string]any{"Binding": binding, "Phase": ProcessDetachedResumeRefusedBeforeReservation, "Error": "refused fixture", "ErrorCode": ProcessResumeRefused}
		switch mode {
		case "missing-owner":
		case "partial-owner":
			reply["Owner"] = map[string]int{"pid": owner.PID}
		case "invalid-frame":
			reply["Stdout"] = []string{"invalid type"}
			reply["Owner"] = owner
		default:
			reply["Owner"] = owner
		}
		if err := enc.Encode(reply); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unknown fixture mode %q", mode)
	}
	_, _ = io.Copy(io.Discard, conn)
}

func TestDetachedResumeRefusalCleanupWaitPath(t *testing.T) {
	original, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	// A different birth identity at this PID proves the rejected owner is gone.
	exited := original
	exited.Start += "-exited"
	for _, tc := range []struct {
		name         string
		alter        func(*ProcessDetachedReply)
		owner        m.ProcessIdentity
		wantRegistry bool
		fails        bool
	}{
		{name: "refused-and-exited", owner: exited},
		{name: "refusal-with-zero-binding", owner: exited, alter: func(r *ProcessDetachedReply) { r.Binding = processhost.Binding{} }},
		{name: "refused-but-owner-still-alive", owner: original, fails: true},
		{name: "legacy-or-ambiguous", owner: exited, alter: func(r *ProcessDetachedReply) { r.Phase = "" }, wantRegistry: true, fails: true},
		{name: "different-owner", owner: exited, alter: func(r *ProcessDetachedReply) { r.Owner.Start += "-other" }, wantRegistry: true, fails: true},
		{name: "different-generation", owner: exited, alter: func(r *ProcessDetachedReply) { r.Binding.Generation = "other" }, wantRegistry: true, fails: true},
		{name: "reply-with-claim", owner: exited, alter: func(r *ProcessDetachedReply) { r.Claim = []byte("{}") }, wantRegistry: true, fails: true},
		{name: "missing-refusal", owner: exited, alter: func(r *ProcessDetachedReply) { r.Error = "" }, wantRegistry: true, fails: true},
		{name: "incomplete-or-late-reply", owner: exited, alter: func(r *ProcessDetachedReply) { r.initialResumeRefusal = false }, wantRegistry: true, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg, _, pane := stopFixture()
			reg.Panes[0].Status.Activation.Process.HostProcess = original
			before := reg.Clone()
			request := ProcessDetachedResumeRequest{Agent: pane.Metadata.OwnerUID(), Previous: pane.Status.ProcessSession.Binding}
			refusal := ProcessDetachedReply{
				initialResumeRefusal: true,
				Owner:                tc.owner, Binding: processResumeHostBinding(request.Previous),
				Phase: ProcessDetachedResumeRefusedBeforeReservation, ErrorCode: ProcessResumeRefused,
				Error: ProcessResumeOwned + ": " + processhost.ErrResumeRefused.Error(),
			}
			if tc.alter != nil {
				tc.alter(&refusal)
			}
			// Cancel up front: the initial observation runs, but no polling
			// or wall-clock timeout is needed to distinguish the paths.
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			readRegistry := false
			binding, err := awaitDetachedProcessResumeCleanup(ctx, func() (m.Registry, error) {
				readRegistry = true
				return reg, nil
			}, "", request, tc.owner, refusal)
			if readRegistry != tc.wantRegistry {
				t.Errorf("entered Registry wait path = %t, want %t", readRegistry, tc.wantRegistry)
			}
			if tc.fails {
				if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "process-detached-cleanup-unconfirmed") {
					t.Errorf("expected cleanup-unconfirmed, got %v", err)
				}
			} else if err != nil {
				t.Errorf("settled refusal should preserve the original error without a cleanup error: %v", err)
			}
			current, _, identityErr := localipc.Process(original.PID)
			if binding != refusal.Binding || !reflect.DeepEqual(reg, before) || identityErr != nil || current != original {
				t.Fatal("refusal changed the binding, Registry/conversation, or original owner")
			}
		})
	}
}

func TestDetachedResumeCleanupRecoversOnlyExactOwner(t *testing.T) {
	for _, kind := range []string{"matching-retirement", "different-owner", "missing-retirement", "different-pane", "different-Wait"} {
		t.Run(kind, func(t *testing.T) {
			reg, _, pane := stopFixture()
			activation := *pane.Status.Activation.Process
			// A mismatched kernel start proves this historical test identity is absent.
			owner := m.ProcessIdentity{PID: os.Getpid(), OwnerUID: uint32(os.Getuid()), Start: "retired-test-owner"}
			activation.HostProcess = owner
			previous := activation.Binding
			previous.Generation, previous.OperationID, previous.HostInstanceID = "previous-generation", "previous-op", "previous-host"
			request := ProcessDetachedResumeRequest{Agent: previous.AgentUID, Previous: previous}
			writeStopWait(&reg)
			path := filepath.Join(t.TempDir(), "metadata", "registry.json")
			if kind != "missing-retirement" {
				if err := WriteProcessRetirement(path, activation, reg.Panes[0].Status.LastTermination); err != nil {
					t.Fatal(err)
				}
			}
			switch kind {
			case "different-owner":
				owner.Start = "another-retired-owner"
			case "different-pane":
				request.Previous.PaneUID = "another-pane"
			case "different-Wait":
				wait := reg.Panes[0].Status.LastTermination.Clone()
				wait.ObservedAt = wait.ObservedAt.Add(time.Second)
				reg.Panes[0].Status.LastTermination = wait
				reg.Agents[0].Status.LastTermination = wait.Clone()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
			defer cancel()
			binding, err := awaitDetachedProcessResumeCleanup(ctx, func() (m.Registry, error) { return reg.Clone(), nil }, path, request, owner, ProcessDetachedReply{})
			if kind == "matching-retirement" {
				if err != nil || binding != processResumeHostBinding(activation.Binding) {
					t.Fatalf("exact retirement not recovered: %+v %v", binding, err)
				}
			} else if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "process-detached-cleanup-unconfirmed") || binding != (processhost.Binding{}) {
				t.Fatalf("unproved generation accepted: %+v %v", binding, err)
			}
		})
	}
}
