package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/persona"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestStoredAgentRelaunchAndPersonaRefusalCauses(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	state := filepath.Join(home, "state")
	client, err := projmux.NewClient(projmux.Options{HomeDir: home, StateDir: state, ConfigDir: filepath.Join(home, "config"), SocketPath: filepath.Join(home, "unused.sock")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.CreateProject(ctx, core.CreateProjectRequest{Root: home, Name: "fixture"}); err != nil {
		t.Fatal(err)
	}
	reg := projectRegistry(t, state)
	uid := seedSDKResumeAgent(t, state, reg.Windows[0].Metadata.UID, aiModeClaude, home, coremetadata.PhaseOffline)
	ref := "uid:" + uid
	storage := intmetadata.NewStore(intmetadata.PathFor(state))
	read := func() []byte {
		t.Helper()
		raw, err := os.ReadFile(storage.Path())
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	if _, err = storage.Update(func(reg *coremetadata.Registry) error {
		a, _ := reg.Agent(uid)
		a.Status.SessionRef = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := read()
	_, err = client.AttachAgentPersona(ctx, core.AttachAgentPersonaRequest{Ref: ref, Persona: "no/name", DryRun: true})
	var refusal *projmux.Refusal
	var storeCause *persona.Error
	if !errors.As(err, &refusal) || !errors.As(refusal.Unwrap(), &storeCause) {
		t.Fatalf("actual persona store cause: %v", err)
	}
	if reason, ok := projmux.PersonaReason(refusal.Unwrap()); !ok || reason != "persona-name-invalid" {
		t.Fatalf("store reason = %q, %v", reason, ok)
	}
	_, err = client.DetachAgentPersona(ctx, core.DetachAgentPersonaRequest{Ref: ref, DryRun: true})
	var restartCause *mutationruntime.AgentPersonaRefusal
	if !errors.As(err, &refusal) || !errors.As(refusal.Unwrap(), &restartCause) || restartCause.Reason != "persona-no-conversation" {
		t.Fatalf("actual persona restart cause: %v", err)
	}
	if reason, ok := projmux.AgentPersonaRestartReason(refusal.Unwrap()); !ok || reason != "persona-no-conversation" {
		t.Fatalf("restart reason = %q, %v", reason, ok)
	}
	if !bytes.Equal(before, read()) {
		t.Fatal("persona refusals changed Registry")
	}

	if _, err = storage.Update(func(reg *coremetadata.Registry) error {
		a, _ := reg.Agent(uid)
		a.Spec.Provider = aiModeAntigravity
		a.Status.SessionRef = &coremetadata.AgentSessionRef{
			Provider: aiModeAntigravity,
			Antigravity: &coremetadata.AntigravitySessionRef{ConversationID: "other-provider-conversation"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before = read()
	result, err := client.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: ref, Effort: "max", Confirm: true})
	if !errors.As(err, &refusal) || refusal.Code != projmux.CodeRelaunchProviderUnsupported || result.SettingsApplication != nil {
		t.Fatalf("typed alternate-provider relaunch: %+v, %v", result, err)
	}
	if !bytes.Equal(before, read()) {
		t.Fatal("unsupported relaunch changed Registry")
	}
}

func TestResumeClaimReadbackKeepsExactBirthAndSelectionOrder(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	state := filepath.Join(root, "state")
	storage := intmetadata.NewStore(intmetadata.PathFor(state))
	fixture := processResumeQueryFixture(t)
	reg, err := storage.Update(func(r *coremetadata.Registry) error {
		*r = fixture.Clone()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	a := reg.Agents[0]
	p, _ := reg.Pane(a.Status.PaneRef)
	session := p.Status.ProcessSession
	birth, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: root, StateDir: state, ConfigDir: filepath.Join(root, "config")})
	if err != nil {
		t.Fatal(err)
	}
	prepared, _, err := client.PrepareRegistrySnapshot(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := mutationruntime.DeferredClaimPath(storage.Path(), a.Metadata.UID)
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	read := func(path string) []byte {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	before := read(storage.Path())
	for _, tc := range []struct {
		name            string
		live, same      bool
		edit            func(*mutationruntime.DeferredClaimRecord)
	}{
		{name: "current", live: true, same: true},
		{name: "absent PID", same: true, edit: func(r *mutationruntime.DeferredClaimRecord) { r.Process.PID = 1 << 30 }},
		{name: "same PID different birth", same: true, edit: func(r *mutationruntime.DeferredClaimRecord) { r.Process.Start += "-different" }},
		{name: "wrong generation", live: true, edit: func(r *mutationruntime.DeferredClaimRecord) { r.Binding.Generation += "-old" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := mutationruntime.DeferredClaimRecord{
				Version: 1, Agent: a.Metadata.UID, Binding: session.Binding, Provider: a.Spec.Provider,
				Session: session.SessionID, Thread: session.ThreadID, Process: birth, Nonce: "fixture",
			}
			if tc.edit != nil {
				tc.edit(&record)
			}
			if err := mutationruntime.WriteDeferredClaim(path, record); err != nil {
				t.Fatal(err)
			}
			claimBytes := read(path)
			req := projmux.DeferredClaimRequest{Ref: "uid:" + a.Metadata.UID, Prepared: prepared}
			got, err := client.ReadDeferredClaimState(ctx, req)
			if err != nil || got.AgentUID != a.Metadata.UID || !got.Present || got.Live != tc.live ||
				got.RegistryMatch != tc.same || got.Waiting != (tc.live && tc.same) {
				t.Fatalf("claim readback = %+v %v", got, err)
			}
			if !bytes.Equal(claimBytes, read(path)) || !bytes.Equal(before, read(storage.Path())) {
				t.Fatal("claim read changed durable evidence")
			}
		})
	}
	// A damaged claim at the missing UID cannot mask the selector refusal.
	missing := "agent-missing"
	missingPath := mutationruntime.DeferredClaimPath(storage.Path(), missing)
	if err = os.WriteFile(missingPath, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := client.ReadDeferredClaimState(ctx, projmux.DeferredClaimRequest{Ref: "uid:" + missing, Prepared: prepared})
	var refusal *projmux.Refusal
	if !errors.As(err, &refusal) || refusal.Code != projmux.CodeResourceNotFound || result != (core.DeferredClaimState{}) {
		t.Fatalf("claim opened before resolving missing Agent: %+v %v", result, err)
	}
	for _, name := range []string{path, missingPath} {
		if _, err = os.Lstat(name + ".lock"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("read acquired a claim guard: %v", err)
		}
	}
	if !bytes.Equal(before, read(storage.Path())) || string(read(missingPath)) != "{" {
		t.Fatal("refused claim read changed durable evidence")
	}
}

func TestPreparedProcessReadKeepsDamagedStoreCause(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "state")
	path := intmetadata.PathFor(state)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	raw := []byte("{")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	_, legacy := intmetadata.NewStore(path).LoadDegradedReadOnly()
	if legacy == nil {
		t.Fatal("legacy Store read accepted malformed bytes")
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: root, StateDir: state, ConfigDir: filepath.Join(root, "config")})
	if err != nil {
		t.Fatal(err)
	}
	prepared, _, err := client.PrepareRegistrySnapshot(t.Context(), nil)
	var refusal *projmux.Refusal
	if prepared != nil || !errors.As(err, &refusal) || refusal.Code != projmux.CodeRegistryUnavailable ||
		!errors.Is(err, intmetadata.ErrMalformedRegistry) || refusal.Unwrap().Error() != legacy.Error() {
		t.Fatalf("prepared read did not retain the actual Store error: %v; want %v", err, legacy)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, raw) {
		t.Fatalf("prepared refusal rewrote malformed Registry: %v", err)
	}
}
