package app

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestAgentProtectionWriteAdmissionFailureIsNotRetried(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	state, _, client := renameState(t, protectionFixture(t, true))
	path := store.PathFor(state)
	// A directory where Store opens its persistent flock descriptor lets read
	// selection succeed but deterministically refuses write admission.
	if err := os.Mkdir(path+".flock", 0700); err != nil {
		t.Fatal(err)
	}
	before := projectRegistryBytes(t, state)
	events, restore := observeBoundaryWriteLocks()
	defer restore()
	const uid = "agt-alpha-codex"
	result, err := client.SetAgentProtection(context.Background(), core.SetAgentProtectionRequest{Ref: "uid:" + uid, Protected: true})
	var refusal *projmux.Refusal
	var pathErr *os.PathError
	if !errors.As(err, &refusal) || refusal.Code != projmux.CodeRegistryUnavailable ||
		!errors.As(err, &pathErr) || pathErr.Path != path+".flock" || !reflect.DeepEqual(result, core.SetAgentProtectionResult{}) {
		t.Fatalf("write admission: %+v %v", result, err)
	}
	if got := events(); len(got) != 1 || got[0].Outcome != store.LockOutcomeAcquireFailed || got[0].Held != 0 {
		t.Fatalf("want one failed Store admission, no retry: %+v", got)
	}
	if projectRegistryBytes(t, state) != before {
		t.Fatal("failed protection write changed Registry bytes")
	}
	after, err := store.NewStore(path).LoadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	a, ok := after.Agent(uid)
	if !ok {
		t.Fatal("failed protection write removed Agent")
	}
	if _, marked := a.Metadata.Labels[metadata.LabelProtected]; marked {
		t.Fatal("failed protection write committed a protection label")
	}
	if _, err := os.Stat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed admission left a compatibility lock marker: %v", err)
	}
}
