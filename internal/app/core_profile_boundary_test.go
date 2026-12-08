package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/core/persona"
	"github.com/crevissepartners/projmux/internal/core/profile"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	"github.com/crevissepartners/projmux/pkg/projmux"
)

func TestProfileInstructionsReverseLookupReflectsRewrites(t *testing.T) {
	configDir, stateDir := t.TempDir(), t.TempDir()
	instructions := persona.NewStore(configDir, stateDir)
	for _, name := range []string{"first", "second", "unused"} {
		if _, err := instructions.Write(name, []byte("Fixture instructions.\n")); err != nil {
			t.Fatal(err)
		}
	}
	profiles := profile.NewStore(configDir, stateDir)
	write := func(name, target string) {
		t.Helper()
		if _, err := profiles.Write(name, []byte(fmt.Sprintf("instructions = %q\n", target))); err != nil {
			t.Fatal(err)
		}
	}
	assertUsers := func(target string, want ...string) {
		t.Helper()
		got, err := profiles.ProfilesUsingInstructions(target)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("profiles using %q = %v (%v), want %v", target, got, err, want)
		}
	}

	write("zeta", "first")
	write("alpha", "first")
	write("middle", "second")
	assertUsers("first", "alpha", "zeta")
	assertUsers("second", "middle")
	assertUsers("unused")

	write("alpha", "second")
	assertUsers("first", "zeta")
	assertUsers("second", "alpha", "middle")
	write("zeta", "second")
	assertUsers("first")
	assertUsers("second", "alpha", "middle", "zeta")
	assertUsers("unused")
}

func TestCodexPolicyMismatchReasonTextDoesNotConferTypedIdentity(t *testing.T) {
	cause := &codexappserver.PolicyMismatchError{Method: "thread/start"}
	typed := fmt.Errorf("create agent: %w", cause)
	textOnly := errors.New(typed.Error())
	if !strings.Contains(typed.Error(), projmux.CodexThreadPolicyMismatchReason) ||
		!errors.Is(typed, projmux.ErrCodexThreadPolicyMismatch) ||
		errors.Is(textOnly, projmux.ErrCodexThreadPolicyMismatch) {
		t.Fatalf("typed %v; text %v", typed, textOnly)
	}
	var mismatch *codexappserver.PolicyMismatchError
	if !errors.As(typed, &mismatch) || mismatch != cause || errors.As(textOnly, &mismatch) {
		t.Fatal("policy mismatch type should be recoverable only from the error chain")
	}
}
