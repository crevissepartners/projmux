package app

import (
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDetachedProcessRelaunchFixturePhysicalPaths(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Fatal(err)
	}
	got := hostMoveFixturePhysicalDir(t, filepath.Join(alias, "tmux"))
	want, err := filepath.EvalSymlinks(filepath.Join(real, "tmux"))
	if err != nil || got != want {
		t.Fatalf("planned socket root %q differs from physical %q: %v", got, want, err)
	}
}

func TestDetachedProcessRelaunchFixtureControlPathBound(t *testing.T) {
	before := os.Getenv("TMPDIR")
	long := filepath.Join(t.TempDir(), strings.Repeat("x", 100))
	if err := os.Mkdir(long, 0700); err != nil {
		t.Fatal(err)
	}
	roots := []string{long, os.TempDir(), repoRootForGate(t)}
	first := codexHostMoveFixtureShortState(t, roots...)
	second := codexHostMoveFixtureShortState(t, roots...)
	if first == second {
		t.Fatal("fixture shared an existing state directory")
	}
	for _, root := range []string{first, second} {
		path, err := agentControlSocketPath(filepath.Join(root, "projmux"), phase6CLIEndpoint(), phase6Identity())
		if err != nil {
			t.Fatalf("fixture still exceeds native control bound: %s: %v", root, err)
		}
		if len(path) > agentControlMaxSocketLen {
			t.Fatal("control path exceeds public bound", path)
		}
		info, err := os.Stat(root)
		if err != nil || info.Mode().Perm() != 0700 {
			t.Fatalf("private directory: %v %v", info, err)
		}
	}
	if os.Getenv("TMPDIR") != before {
		t.Fatal("fixture changed TMPDIR")
	}
}

func TestDetachedRelaunchRecoveryPreservesDestinationContract(t *testing.T) {
	reg := coremetadata.Registry{}
	target := coremetadata.Agent{}
	target.Metadata.UID, target.Metadata.Name, target.Spec.Provider = "agt-source", "source", aiModeClaude
	request := agentRelaunchRequest{detach: true, host: "process", model: "new-model"}
	recovery := tmuxTransferRecovery(reg, target, request)
	if strings.Contains(recovery, "--detach") || strings.Contains(recovery, "--host process") || strings.Contains(recovery, "--model") {
		t.Fatal("tmux recovery retained target-only options", recovery)
	}
	retry := relaunchRecoveryCommand(reg, target, request)
	if !strings.Contains(retry, "agent relaunch") || !strings.Contains(retry, "--detach") || !strings.Contains(retry, "--host process") {
		t.Fatal("detached retry lost lifetime/destination", retry)
	}
}

// Only a confirmed relaunch may overlap a turn record, and nothing but the turn
// and its pending controls may differ.
func TestRelaunchSourceRecordEqualIgnoresOnlyAConfirmedTurn(t *testing.T) {
	candidates := listResumableProcessAgents(processResumeQueryFixture(t), processResumeFilter{})
	if len(candidates) != 1 {
		t.Fatal("fixture candidate missing")
	}
	base := candidates[0].Record.Clone()
	base.History = &coremetadata.ProcessResumeHistory{Binding: base.Binding, SessionID: base.SessionID}
	for _, tc := range []struct {
		name      string
		change    func(*coremetadata.ProcessSessionRecord)
		confirmed bool
	}{
		{"turn", func(r *coremetadata.ProcessSessionRecord) { r.TurnID += "-later" }, true},
		{"turn-ended", func(r *coremetadata.ProcessSessionRecord) { r.TurnID, r.Pending = "", nil }, true},
		{"pending", func(r *coremetadata.ProcessSessionRecord) {
			r.Pending = append(r.Pending, coremetadata.ProcessRecordedControl{ID: "later"})
		}, true},
		{"generation", func(r *coremetadata.ProcessSessionRecord) { r.Binding.Generation += "-later" }, false},
		{"operation", func(r *coremetadata.ProcessSessionRecord) { r.Binding.OperationID += "-later" }, false},
		{"provider", func(r *coremetadata.ProcessSessionRecord) { r.Provider = "codex" }, false},
		{"session", func(r *coremetadata.ProcessSessionRecord) { r.SessionID += "-later" }, false},
		{"thread", func(r *coremetadata.ProcessSessionRecord) { r.ThreadID = "later" }, false},
		{"connection", func(r *coremetadata.ProcessSessionRecord) { r.ConnectionID += "-later" }, false},
		{"resume-state", func(r *coremetadata.ProcessSessionRecord) { r.ResumeState = coremetadata.ProcessResumeUnknown }, false},
		{"history", func(r *coremetadata.ProcessSessionRecord) { r.History.InterruptedTurnID = "later" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current, planned := base.Clone(), base.Clone()
			tc.change(current)
			changed := current.Clone()
			if relaunchSourceRecordEqual(current, planned, false) {
				t.Fatal("unconfirmed relaunch accepted a changed record")
			}
			if got := relaunchSourceRecordEqual(current, planned, true); got != tc.confirmed {
				t.Fatalf("confirmed relaunch accepted=%t, want %t", got, tc.confirmed)
			}
			if !reflect.DeepEqual(current, changed) || !reflect.DeepEqual(planned, base) {
				t.Fatal("comparison mutated a record")
			}
		})
	}
	for _, confirmed := range []bool{false, true} {
		if !relaunchSourceRecordEqual(base, base.Clone(), confirmed) || !relaunchSourceRecordEqual(nil, nil, confirmed) || relaunchSourceRecordEqual(nil, base, confirmed) || relaunchSourceRecordEqual(base, nil, confirmed) {
			t.Fatal("equivalence of unchanged or absent records changed")
		}
	}
}
