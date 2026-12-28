package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	localstate "github.com/crevissepartners/projmux/internal/state"
)

// Each failure to reach a waiting record or its sidecars says which file below
// the state directory failed, and why.
func TestDeferredFileFailuresCanHideTheStateDirectory(t *testing.T) {
	state := t.TempDir()
	missing := filepath.Join(state, "deferred-claims", "a.json")
	blocked := filepath.Join(state, "blocked", "a.json")
	if err := os.WriteFile(filepath.Dir(blocked), nil, 0600); err != nil {
		t.Fatal(err)
	}
	read := func(path string) error { _, err := ReadDeferredState(path, new(any)); return err }
	_, digest := deferredSnapshotDigest(blocked)
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"claim write": {WriteDeferredClaim(missing, DeferredClaimRecord{}), "open deferred-claims/.claim-"},
		"state write": {WriteDeferredState(blocked, 1), "mkdir blocked: not a directory"},
		"snapshot":    {digest, "lstat blocked/a.json: not a directory"},
		"state read":  {read(blocked), "lstat blocked/a.json: not a directory"},
		"state sync":  {SyncDeferredDirectory(missing), "open deferred-claims: no such file or directory"},
	} {
		var marked *localstate.FileError
		if !errors.As(tc.err, &marked) || !strings.Contains(tc.err.Error(), state) {
			t.Errorf("%s = %v", name, tc.err)
		} else if text := marked.WithoutDir(); strings.Contains(text, state) || !strings.Contains(text, tc.want) {
			t.Errorf("%s shows %q", name, text)
		}
	}
	if err := WriteDeferredState("", 1); err != ErrDeferredStateBound {
		t.Errorf("a refusal without a path = %v", err)
	}
}
