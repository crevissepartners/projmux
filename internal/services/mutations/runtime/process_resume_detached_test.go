package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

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
