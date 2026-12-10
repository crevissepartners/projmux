package projmux_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/profile"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// TestProfileCodesAreProducedWithTheirTypedReason requires every public profile
// refusal code that mirrors a profile reason to be returned by a real public
// call, and the code to be that reason. Where the profile store refuses the same
// input itself, its typed error carries the same reason.
func TestProfileCodesAreProducedWithTheirTypedReason(t *testing.T) {
	ctx := context.Background()
	type fixture struct {
		client *projmux.Client
		dir    string
		store  profile.Store
	}
	write := func(t *testing.T, f fixture, name, content string) {
		t.Helper()
		if _, err := f.client.WriteProfile(ctx, name, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	// refusedWrite refuses one write through the client and the store.
	refusedWrite := func(name, content string) func(*testing.T, fixture) (error, error) {
		return func(t *testing.T, f fixture) (error, error) {
			_, sdkErr := f.client.WriteProfile(ctx, name, []byte(content))
			_, storeErr := f.store.Write(name, []byte(content))
			return sdkErr, storeErr
		}
	}
	for _, test := range []struct {
		code    projmux.Code
		reason  string
		produce func(*testing.T, fixture) (sdkErr, storeErr error)
	}{
		{projmux.CodeProfileNameInvalid, profile.ReasonNameInvalid, refusedWrite("bad/name", "")},
		{projmux.CodeProfileNameReserved, profile.ReasonNameReserved, refusedWrite("none", "")},
		{projmux.CodeProfileTooLarge, profile.ReasonTooLarge, refusedWrite("big", strings.Repeat("x", profile.MaxSize+1))},
		{projmux.CodeProfileSyntaxInvalid, profile.ReasonSyntax, refusedWrite("syntax", "model =")},
		{projmux.CodeProfileKeyUnknown, profile.ReasonKeyUnknown, refusedWrite("key", "unknown = \"x\"")},
		{projmux.CodeProfileTableUnknown, profile.ReasonTableUnknown, refusedWrite("table", "[unknown]")},
		{projmux.CodeProfileValueInvalid, profile.ReasonValueInvalid, refusedWrite("value", "effort = \"bad\"")},
		{projmux.CodeProfileInstructionsNotFound, profile.ReasonInstructionsNotFound, refusedWrite("instructions", "instructions = \"absent\"")},
		{projmux.CodeProfileRoleDuplicate, profile.ReasonRoleDuplicate, refusedWrite("duplicate", "roles = [\"a\",\"a\"]")},
		{projmux.CodeProfileProviderUnknown, profile.ReasonProviderUnknown, refusedWrite("provider", "provider = \"bad\"")},
		{projmux.CodeProfileRoleClaimed, profile.ReasonRoleClaimed, func(t *testing.T, f fixture) (error, error) {
			write(t, f, "holder", "roles = [\"shared\"]")
			return refusedWrite("other", "roles = [\"shared\"]")(t, f)
		}},
		{projmux.CodeProfileScopeChanged, profile.ReasonScopeChanged, func(t *testing.T, f fixture) (error, error) {
			write(t, f, "scoped", "")
			return refusedWrite("scoped", "project = \"proj-aaaaaaaaaaaaaaaaaaaaaaaaaa\"")(t, f)
		}},
		{projmux.CodeProfileNotFound, profile.ReasonNotFound, func(t *testing.T, f fixture) (error, error) {
			_, sdkErr := f.client.ReadProfile(ctx, "absent")
			_, storeErr := f.store.Load("absent")
			return sdkErr, storeErr
		}},
		{projmux.CodeInstructionsInUse, profile.ReasonInstructionsInUse, func(t *testing.T, f fixture) (error, error) {
			if _, err := f.client.WriteInstructions(ctx, "reviewer", []byte("Review carefully.\n")); err != nil {
				t.Fatal(err)
			}
			write(t, f, "guard", "instructions = \"reviewer\"")
			// The store only lists the users; the delete is what refuses.
			return f.client.DeleteInstructions(ctx, "reviewer"), nil
		}},
		{projmux.CodeProfileRoleProfileInvalid, profile.ReasonRoleProfileInvalid, func(t *testing.T, f fixture) (error, error) {
			// A file that parses but names missing instructions is invalid
			// and still holds its role. A write refuses it, so it is placed
			// by hand.
			profiles := filepath.Join(f.dir, "profiles")
			if err := os.MkdirAll(profiles, 0o700); err != nil {
				t.Fatal(err)
			}
			broken := []byte("roles = [\"broken-role\"]\ninstructions = \"absent\"\n")
			if err := os.WriteFile(filepath.Join(profiles, "broken.toml"), broken, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := f.client.CreateProject(ctx, core.CreateProjectRequest{Root: t.TempDir(), Name: "sample"}); err != nil {
				t.Fatal(err)
			}
			_, sdkErr := f.client.PreflightCreateAgent(ctx, core.CreateAgentRequest{Project: "sample", Provider: "claude", Labels: []string{"role=broken-role"}})
			_, storeErr := f.store.RoleProfile("broken-role")
			return sdkErr, storeErr
		}},
	} {
		t.Run(test.reason, func(t *testing.T) {
			if string(test.code) != test.reason {
				t.Fatalf("public code %q, profile reason %q", test.code, test.reason)
			}
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			// The socket is absent, so any tmux use would fail.
			client, err := projmux.NewClient(projmux.Options{ConfigDir: dir, StateDir: t.TempDir(), HomeDir: t.TempDir(), ProjmuxExecutable: executable, SocketPath: filepath.Join(t.TempDir(), "absent")})
			if err != nil {
				t.Fatal(err)
			}
			sdkErr, storeErr := test.produce(t, fixture{client, dir, profile.NewDefaultStore(config.Paths{ConfigDir: dir})})
			var refusal *projmux.Refusal
			if !errors.As(sdkErr, &refusal) || refusal.Code != test.code {
				t.Fatalf("public call: %#v %v, want %s", refusal, sdkErr, test.code)
			}
			if test.reason != profile.ReasonInstructionsInUse && profile.ReasonOf(storeErr) != test.reason {
				t.Fatalf("store reason %q: %v, want %s", profile.ReasonOf(storeErr), storeErr, test.reason)
			}
		})
	}
}
