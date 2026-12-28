package projmux

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/persona"
	"github.com/crevissepartners/projmux/internal/core/profile"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/services/mutations"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// resourceKindReads pairs each public resource error read with the internal
// cause it must agree with.
var resourceKindReads = []struct {
	name     string
	sentinel error
	read     func(error) bool
}{
	{"not found", metadata.ErrNotFound, IsResourceNotFound},
	{"name conflict", metadata.ErrNameConflict, IsResourceNameConflict},
	{"name invalid", metadata.ErrInvalidName, IsResourceNameInvalid},
}

// TestResourceErrorKindReadsEqualErrorsIs checks each public read against
// errors.Is on the internal cause for a bare cause, a wrapped one, a Refusal
// that carries it, one that does not, a join and no error at all.
func TestResourceErrorKindReadsEqualErrorsIs(t *testing.T) {
	for _, kind := range resourceKindReads {
		shapes := map[string]error{
			"bare":                   kind.sentinel,
			"wrapped":                fmt.Errorf("rename: %w", kind.sentinel),
			"refusal with cause":     &Refusal{Code: CodeResourceNotFound, message: "m", cause: kind.sentinel},
			"refusal without cause":  &Refusal{Code: CodeResourceNotFound, message: "m"},
			"joined":                 errors.Join(errors.New("other"), kind.sentinel),
			"nil":                    nil,
			"unrelated":              errors.New("resource not found"),
			"other sentinel":         metadata.ErrInvalidLabel,
			"refusal over unrelated": &Refusal{Code: CodeResourceNotFound, message: "m", cause: errors.New("x")},
		}
		for shape, err := range shapes {
			if got, want := kind.read(err), errors.Is(err, kind.sentinel); got != want {
				t.Errorf("%s / %s: public read %v, errors.Is %v", kind.name, shape, got, want)
			}
		}
		for _, other := range resourceKindReads {
			if other.name != kind.name && other.read(kind.sentinel) {
				t.Errorf("%s read accepts the %s cause", other.name, kind.name)
			}
		}
	}
}

// TestPublicMutationErrorShapesForResourceKinds pins what the public mutation
// paths return for each resource cause: a bare cause, a Refusal that carries it,
// or a Refusal with its Code only. The public reads see the cause in the first
// two shapes, exactly as errors.Is does. A Refusal with its Code only is
// recognized for not found and for no other kind.
func TestPublicMutationErrorShapesForResourceKinds(t *testing.T) {
	reg := metadata.NewRegistry()
	for _, kind := range []metadata.Kind{metadata.KindWindow, metadata.KindPane, metadata.KindAgent} {
		err := renameTargetAllowed(reg, kind, "missing")
		var r *Refusal
		if err != metadata.ErrNotFound || errors.As(err, &r) || !IsResourceNotFound(err) {
			t.Errorf("rename target check of a missing %s is not the bare cause: %T %v", kind, err, err)
		}
	}
	if err := renameTargetAllowed(reg, metadata.KindProject, "missing"); err != nil {
		t.Errorf("rename target check of a Project changed: %v", err)
	}

	codes := []struct {
		sentinel error
		code     Code
	}{
		{metadata.ErrNotFound, CodeResourceNotFound},
		{metadata.ErrNameConflict, CodeResourceNameConflict},
		{metadata.ErrInvalidName, CodeResourceNameInvalid},
	}
	for _, c := range codes {
		// Rename commit failures keep the cause.
		err := renameRefusal(c.sentinel)
		var r *Refusal
		if !errors.As(err, &r) || r.Code != c.code || !errors.Is(err, c.sentinel) {
			t.Errorf("renameRefusal(%v): %T %v", c.sentinel, err, err)
		}
		// CreateProject refusals carry the Code only.
		err = projectRefusal(c.sentinel)
		r = nil
		if !errors.As(err, &r) || r.Code != c.code || errors.Unwrap(err) != nil || errors.Is(err, c.sentinel) != (c.code == CodeResourceNotFound) {
			t.Errorf("projectRefusal(%v): %T %v", c.sentinel, err, err)
		}
		// Window, Pane and Agent creation keep the cause under a Failure.
		failure := &mutations.Failure{Code: string(c.code), Cause: c.sentinel}
		err = createRefusal(failure, "CreateWindowRequest")
		r = nil
		if !errors.As(err, &r) || r.Code != c.code || !errors.Is(err, c.sentinel) {
			t.Errorf("createRefusal(%v): %T %v", c.sentinel, err, err)
		}
	}
	// A selector that matches nothing is a Refusal with its Code only.
	err := resourceRefusal(&selector.SelectorError{Op: "resolve agent", Detail: "no match", Kind: metadata.KindAgent, Want: selector.CardinalityExactOne, Got: 0})
	var r *Refusal
	if !errors.As(err, &r) || r.Code != CodeResourceNotFound || errors.Unwrap(err) != nil || !IsResourceNotFound(err) || IsUsageError(err) {
		t.Errorf("resourceRefusal of an empty selection: %T %v", err, err)
	}
	// A cause the classifier does not know passes through unchanged.
	if err := resourceRefusal(metadata.ErrNotFound); err != metadata.ErrNotFound {
		t.Errorf("resourceRefusal changed a bare cause: %v", err)
	}
}

// personaReasonInternal is the read the CLI makes: the store refusal token, or
// the restart-specific refusal token.
func personaReasonInternal(err error) (string, bool) {
	if reason := persona.ReasonOf(err); reason != "" {
		return reason, true
	}
	var restart *mutationruntime.AgentPersonaRefusal
	if errors.As(err, &restart) {
		return restart.Reason, true
	}
	return "", false
}

// TestPersonaAndProfileReasonsEqualInternalReads compares the public reads with
// the internal ones on what each public path returns for the same cause.
func TestPersonaAndProfileReasonsEqualInternalReads(t *testing.T) {
	store := &persona.Error{Reason: persona.ReasonNotFound, Name: "reviewer", Detail: "does not exist"}
	invalid := &persona.Error{Reason: persona.ReasonNameInvalid, Name: ".x", Detail: "bad"}
	busy := &mutationruntime.AgentPersonaRefusal{Reason: "persona-agent-busy"}
	scope := &profile.Error{Reason: profile.ReasonOutOfScope, Name: "p", Detail: "is out of scope"}
	causes := []struct {
		name      string
		cause     error
		persona   string
		personaOK bool
		profile   string
		profileOK bool
	}{
		{"persona store refusal", store, persona.ReasonNotFound, true, "", false},
		{"persona name refusal", invalid, persona.ReasonNameInvalid, true, "", false},
		{"restart refusal", busy, "persona-agent-busy", true, "", false},
		{"profile refusal", scope, "", false, profile.ReasonOutOfScope, true},
		{"unrelated", errors.New("boom"), "", false, "", false},
		{"profile restore failure", &profile.RestoreError{Name: "p", BackupPath: "/backup", WriteError: &profile.Error{Reason: profile.ReasonInstructionsNotFound, Name: "p", Detail: "does not exist"}, RestoreError: errors.New("restore failed")}, "", false, profile.ReasonInstructionsNotFound, true},
		{"profile restore failure from I/O errors", &profile.RestoreError{Name: "p", BackupPath: "/backup", WriteError: &fs.PathError{Op: "write", Path: "/p.toml", Err: errors.New("disk full")}, RestoreError: &os.LinkError{Op: "link", Old: "/backup", New: "/p.toml", Err: errors.New("denied")}}, "", false, "", false},
		{"profile resume unavailable", &mutationruntime.ProfileResumeError{Name: "p", Reason: "profile-not-found", Detail: "gone"}, "", false, "", false},
	}
	paths := []struct {
		name string
		wrap func(error) error
	}{
		{"create", func(c error) error {
			return createRefusal(&mutationruntime.AgentCreateRefusal{Reason: "create-agent-refused", Message: "m", Cause: c}, "CreateAgentRequest")
		}},
		{"create without refusal type", func(c error) error { return createRefusal(c, "CreateAgentRequest") }},
		{"relaunch", func(c error) error { return relaunchRefusal(fmt.Errorf("relaunch: %w", c)) }},
		{"resume", func(c error) error { return resumeRefusal(fmt.Errorf("resume: %w", c)) }},
		{"delete", func(c error) error { return deleteRefusal(CodeDeleteExecutionFailed, c) }},
		{"stop", func(c error) error { return stopAgentRefusal(c, core.StopAgentResult{AgentUID: "agent-a"}) }},
		{"persona attach and detach", personaSDKRefusal},
	}
	for _, p := range paths {
		for _, c := range causes {
			got := p.wrap(c.cause)
			if got == nil {
				t.Fatalf("%s / %s: no error", p.name, c.name)
			}
			wantReason, wantOK := personaReasonInternal(got)
			reason, ok := PersonaReason(got)
			if reason != wantReason || ok != wantOK {
				t.Errorf("%s / %s: PersonaReason %q %v, internal %q %v", p.name, c.name, reason, ok, wantReason, wantOK)
			}
			if reason != c.persona || ok != c.personaOK {
				t.Errorf("%s / %s: PersonaReason %q %v, want %q %v", p.name, c.name, reason, ok, c.persona, c.personaOK)
			}
			reason, ok = ProfileReason(got)
			if want := profile.ReasonOf(got); reason != want || ok != (want != "") {
				t.Errorf("%s / %s: ProfileReason %q %v, internal %q", p.name, c.name, reason, ok, want)
			}
			if reason != c.profile || ok != c.profileOK {
				t.Errorf("%s / %s: ProfileReason %q %v, want %q %v", p.name, c.name, reason, ok, c.profile, c.profileOK)
			}
		}
	}
	if reason, ok := PersonaReason(nil); reason != "" || ok {
		t.Errorf("PersonaReason(nil) = %q %v", reason, ok)
	}
	if reason, ok := ProfileReason(nil); reason != "" || ok {
		t.Errorf("ProfileReason(nil) = %q %v", reason, ok)
	}
}

// TestPersonaAndProfileReasonPathsWithoutCause pins the paths that return the
// token as Code only: the reads see nothing there, as the internal reads do.
func TestPersonaAndProfileReasonPathsWithoutCause(t *testing.T) {
	err := refusal(&persona.Error{Reason: persona.ReasonNotFound, Name: "reviewer", Detail: "does not exist"})
	var r *Refusal
	if !errors.As(err, &r) || r.Code != CodeNotFound {
		t.Fatalf("instructions refusal: %T %v", err, err)
	}
	if reason, ok := PersonaReason(err); ok || reason != "" || persona.ReasonOf(err) != "" {
		t.Errorf("instructions refusal exposes a token: %q %v", reason, ok)
	}
	err = profileRefusal(&profile.Error{Reason: profile.ReasonNotFound, Name: "p", Detail: "does not exist"})
	r = nil
	if !errors.As(err, &r) || r.Code != Code(profile.ReasonNotFound) {
		t.Fatalf("profile refusal: %T %v", err, err)
	}
	if reason, ok := ProfileReason(err); ok || reason != "" || profile.ReasonOf(err) != "" {
		t.Errorf("profile refusal exposes a token: %q %v", reason, ok)
	}
}

// TestProcessDeleteRefusalOfEqualsTypedRefusal checks the public read against
// the Token and Runtime of the typed refusal on every path that returns it.
func TestProcessDeleteRefusalOfEqualsTypedRefusal(t *testing.T) {
	typed := []*mutationruntime.ProcessDeleteError{
		mutationruntime.ProcessDeleteRefusal("process-host-unavailable", "running", "owner host did not accept Stop: %w", errors.New("busy")),
		mutationruntime.ProcessDeleteRefusal("process-delete-refused", "", "delete agent requires one exact uid: Agent reference"),
		{Token: mutationruntime.ProcessDeleteStopUnconfirmed, Runtime: "offline", Cause: errors.New("no Wait receipt")},
	}
	paths := []struct {
		name string
		wrap func(error) error
	}{
		{"delete", func(c error) error { return deleteRefusal(CodeDeleteExecutionFailed, c) }},
		{"stop", func(c error) error { return stopAgentRefusal(c, core.StopAgentResult{AgentUID: "agent-a"}) }},
		{"stop preflight", stopPreflightRefusal},
		{"wrapped", func(c error) error { return fmt.Errorf("delete: %w", c) }},
		{"bare", func(c error) error { return c }},
	}
	for _, p := range paths {
		for _, want := range typed {
			err := p.wrap(want)
			var internal *mutationruntime.ProcessDeleteError
			if !errors.As(err, &internal) || internal != want {
				t.Fatalf("%s: the typed refusal is not in the chain: %T %v", p.name, err, err)
			}
			token, runtime, ok := ProcessDeleteRefusalOf(err)
			if !ok || token != internal.Token || runtime != internal.Runtime {
				t.Errorf("%s: ProcessDeleteRefusalOf %q %q %v, typed %q %q", p.name, token, runtime, ok, internal.Token, internal.Runtime)
			}
		}
	}
	for _, err := range []error{nil, errors.New("boom"), &Refusal{Code: CodeDeleteExecutionFailed, message: "m"}} {
		if token, runtime, ok := ProcessDeleteRefusalOf(err); ok || token != "" || runtime != "" {
			t.Errorf("ProcessDeleteRefusalOf(%v) = %q %q %v", err, token, runtime, ok)
		}
	}
}

// TestProfileReasonFollowsTypedCausesOnly pins the two profile shapes that read
// differently at the outer Code and in the chain: a failed restore carries its
// own Code and the inner write refusal, and a resume of a missing profile has no
// profile refusal in its chain.
func TestProfileReasonFollowsTypedCausesOnly(t *testing.T) {
	inner := &profile.Error{Reason: profile.ReasonInstructionsNotFound, Name: "p", Detail: "does not exist"}
	err := profileRefusal(&profile.RestoreError{Name: "p", BackupPath: "/backup", WriteError: inner, RestoreError: errors.New("restore failed")})
	var r *Refusal
	if !errors.As(err, &r) || r.Code != CodeProfileRestoreFailed {
		t.Fatalf("restore failure outer refusal: %T %v", err, err)
	}
	if reason, ok := ProfileReason(err); !ok || reason != profile.ReasonInstructionsNotFound || reason != profile.ReasonOf(err) {
		t.Errorf("restore failure ProfileReason %q %v", reason, ok)
	}
	pathErr := &fs.PathError{Op: "write", Path: "/p.toml", Err: errors.New("disk full")}
	linkErr := &os.LinkError{Op: "link", Old: "/backup", New: "/p.toml", Err: errors.New("denied")}
	err = profileRefusal(&profile.RestoreError{Name: "p", BackupPath: "/backup", WriteError: pathErr, RestoreError: linkErr})
	r = nil
	if !errors.As(err, &r) || r.Code != CodeProfileRestoreFailed {
		t.Fatalf("I/O restore failure outer refusal: %T %v", err, err)
	}
	if reason, ok := ProfileReason(err); ok || reason != "" || profile.ReasonOf(err) != "" {
		t.Errorf("I/O restore failure ProfileReason %q %v", reason, ok)
	}
	if !errors.Is(err, pathErr) || !errors.Is(err, linkErr) {
		t.Errorf("I/O restore failure lost a cause: %v", err)
	}
	err = resumeRefusal(&mutationruntime.ProfileResumeError{Name: "p", Reason: "profile-not-found", Detail: "gone"})
	r = nil
	if !errors.As(err, &r) || r.Code != CodeProfileResumeUnavailable {
		t.Fatalf("resume refusal: %T %v", err, err)
	}
	if reason, ok := ProfileReason(err); ok || reason != "" || profile.ReasonOf(err) != "" {
		t.Errorf("resume ProfileReason %q %v", reason, ok)
	}
}

// TestPersonaReasonPrefersStoreRefusalInEitherJoinOrder joins a persona store
// refusal, a restart refusal and a profile refusal as siblings. PersonaReason
// reports the store token in either order, and both persona and profile reads
// can be true for one error.
func TestPersonaReasonPrefersStoreRefusalInEitherJoinOrder(t *testing.T) {
	store := &persona.Error{Reason: persona.ReasonNotFound, Name: "reviewer", Detail: "does not exist"}
	restart := &mutationruntime.AgentPersonaRefusal{Reason: "persona-agent-busy"}
	scope := &profile.Error{Reason: profile.ReasonOutOfScope, Name: "p", Detail: "is out of scope"}
	for name, err := range map[string]error{
		"store first":   errors.Join(store, restart, scope),
		"restart first": errors.Join(restart, store, scope),
	} {
		if reason, ok := PersonaReason(err); !ok || reason != persona.ReasonNotFound {
			t.Errorf("%s: PersonaReason %q %v", name, reason, ok)
		}
		if reason, ok := ProfileReason(err); !ok || reason != profile.ReasonOutOfScope {
			t.Errorf("%s: ProfileReason %q %v", name, reason, ok)
		}
	}
	if reason, ok := PersonaReason(errors.Join(restart, scope)); !ok || reason != "persona-agent-busy" {
		t.Errorf("restart with a profile refusal: PersonaReason %q %v", reason, ok)
	}
}

// TestCreateInputNameRefusalKeepsNoCause calls the public create methods, the tmux and process Agent paths among them, with a
// name the input check refuses. The refusal has the Code and no cause, so the
// resource error reads see nothing.
func TestCreateInputNameRefusalKeepsNoCause(t *testing.T) {
	c, err := NewClient(Options{StateDir: t.TempDir(), ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, windowErr := c.CreateWindow(ctx, core.CreateWindowRequest{Project: "uid:project-example", Name: "."})
	_, paneErr := c.CreatePane(ctx, core.CreatePaneRequest{Project: "uid:project-example", Window: "uid:window-example", Name: "."})
	_, agentErr := c.CreateAgent(ctx, core.CreateAgentRequest{Project: "uid:project-example", Window: "uid:window-example", Name: "."})
	_, processErr := c.CreateAgent(ctx, core.CreateAgentRequest{Project: "uid:project-example", Host: "process", Detach: true, Name: "."})
	for name, err := range map[string]error{"CreateWindow": windowErr, "CreatePane": paneErr, "CreateAgent": agentErr, "CreateAgent process": processErr} {
		var r *Refusal
		if !errors.As(err, &r) || r.Code != CodeResourceNameInvalid {
			t.Errorf("%s: %T %v", name, err, err)
			continue
		}
		if errors.Unwrap(err) != nil || IsResourceNameInvalid(err) {
			t.Errorf("%s: the name refusal keeps a cause", name)
		}
	}
}

func TestAgentPersonaRestartReason(t *testing.T) {
	selfTarget := mutationruntime.PersonaTokens("persona").SelfTarget
	restart := &mutationruntime.AgentPersonaRefusal{Reason: selfTarget}
	busy := &mutationruntime.AgentPersonaRefusal{Reason: string(CodePersonaAgentBusy)}
	empty := &mutationruntime.AgentPersonaRefusal{}
	store := &persona.Error{Reason: persona.ReasonNotFound}
	sameTokenStore := &persona.Error{Reason: selfTarget}
	for _, tt := range []struct {
		name         string
		err          error
		reason       string
		found        bool
		legacyReason string
	}{
		{name: "nil"},
		{name: "message only", err: errors.New(selfTarget)},
		{name: "code only", err: &Refusal{Code: CodePersonaSelfTarget}},
		{name: "store only with same token", err: sameTokenStore, legacyReason: selfTarget},
		{name: "bare restart", err: restart, reason: selfTarget, found: true, legacyReason: selfTarget},
		{name: "wrapped restart", err: fmt.Errorf("attach: %w", restart), reason: selfTarget, found: true, legacyReason: selfTarget},
		{name: "SDK Refusal cause", err: &Refusal{Code: CodePersonaSelfTarget, cause: restart}, reason: selfTarget, found: true, legacyReason: selfTarget},
		{name: "store before restart", err: errors.Join(store, restart), reason: selfTarget, found: true, legacyReason: store.Reason},
		{name: "restart before store", err: errors.Join(restart, store), reason: selfTarget, found: true, legacyReason: store.Reason},
		{name: "store with same token before restart", err: errors.Join(sameTokenStore, restart), reason: selfTarget, found: true, legacyReason: selfTarget},
		{name: "first restart in join", err: errors.Join(fmt.Errorf("attach: %w", restart), busy), reason: selfTarget, found: true, legacyReason: selfTarget},
		{name: "reversed restart join", err: errors.Join(busy, restart), reason: busy.Reason, found: true, legacyReason: busy.Reason},
		{name: "empty restart", err: empty, found: true},
		{name: "empty first restart with later nonempty restart", err: errors.Join(empty, busy), found: true},
		{name: "store and empty first restart", err: errors.Join(store, empty, busy), found: true, legacyReason: store.Reason},
		{name: "empty first store falls back to restart", err: errors.Join(&persona.Error{}, store, restart), reason: selfTarget, found: true, legacyReason: selfTarget},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if reason, found := AgentPersonaRestartReason(tt.err); reason != tt.reason || found != tt.found {
				t.Errorf("AgentPersonaRestartReason = (%q, %v), want (%q, %v)", reason, found, tt.reason, tt.found)
			}
			if reason, found := PersonaReason(tt.err); reason != tt.legacyReason || found != (tt.legacyReason != "") {
				t.Errorf("PersonaReason = (%q, %v), want (%q, %v)", reason, found, tt.legacyReason, tt.legacyReason != "")
			}
		})
	}
}

func TestCodePersonaSelfTarget(t *testing.T) {
	const code Code = CodePersonaSelfTarget
	if code != "persona-self-target" || string(code) != mutationruntime.PersonaTokens("persona").SelfTarget {
		t.Errorf("CodePersonaSelfTarget = %q, want the runtime self-target token %q", code, mutationruntime.PersonaTokens("persona").SelfTarget)
	}
}

func TestAgentPersonaRestartReasonTypedNil(t *testing.T) {
	var missing *mutationruntime.AgentPersonaRefusal
	restart := &mutationruntime.AgentPersonaRefusal{Reason: string(CodePersonaAgentBusy)}
	for _, err := range []error{missing, errors.Join(missing, restart)} {
		if reason, found := AgentPersonaRestartReason(err); reason != "" || found {
			t.Errorf("AgentPersonaRestartReason with a typed nil first match = (%q, %v), want (%q, false)", reason, found, "")
		}
	}
}
