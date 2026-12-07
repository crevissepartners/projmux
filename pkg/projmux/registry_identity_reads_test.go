package projmux

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// The identity read stats the file and opens nothing: the loader is never
// called, the same file gives the same value, a rewrite gives another, and the
// value is the one the prepared snapshot and the internal store report.
func TestReadRegistryFileIdentityStatsWithoutReading(t *testing.T) {
	ctx := context.Background()
	raw := graphFixtureRegistry(t)
	c, paths := graphFixtureClient(t, raw)
	path := store.PathFor(paths.StateDir)

	load := loadSnapshotRegistry
	loadSnapshotRegistry = func(config.Paths) (metadata.Registry, error) {
		t.Error("identity read loaded the Registry")
		return metadata.Registry{}, errors.New("forbidden")
	}
	t.Cleanup(func() { loadSnapshotRegistry = load })
	// A file that cannot be decoded still has an identity: nothing is parsed.
	garbled := []byte("{ not a registry")
	if err := os.WriteFile(path, garbled, 0644); err != nil {
		t.Fatal(err)
	}

	first, err := c.ReadRegistryFileIdentity(ctx)
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.ReadRegistryFileIdentity(ctx)
	if err != nil || second != first {
		t.Fatalf("same file: %+v %+v %v", first, second, err)
	}
	want, err := store.NewDefaultStore(paths).RegistryFileIdentity()
	if err != nil || first != publicRegistryFileIdentity(want) {
		t.Fatalf("identity %+v, store %+v %v", first, want, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(garbled) {
		t.Fatalf("identity read changed the file: %q %v", got, err)
	}

	replaceRegistryFile(t, path, garbled)
	changed, err := c.ReadRegistryFileIdentity(ctx)
	if err != nil || changed == first {
		t.Fatalf("rewritten file: %+v %+v %v", first, changed, err)
	}

	// The prepared snapshot's identity for a readable file is this value.
	loadSnapshotRegistry = load
	replaceRegistryFile(t, path, raw)
	_, reuse := mustPrepare(t, c, nil)
	got, err := c.ReadRegistryFileIdentity(ctx)
	if err != nil || reuse.Identity == nil || got != *reuse.Identity {
		t.Fatalf("prepared identity %+v, read %+v %v", reuse.Identity, got, err)
	}
}

// A missing file is an error that reaches os.ErrNotExist, never a zero value; a
// canceled context is refused before any stat.
func TestReadRegistryFileIdentityMissingAndCanceled(t *testing.T) {
	c, _ := graphFixtureClient(t, nil)
	if got, err := c.ReadRegistryFileIdentity(context.Background()); !errors.Is(err, os.ErrNotExist) || got != (core.RegistryFileIdentity{}) {
		t.Fatalf("missing file: %+v %v", got, err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.ReadRegistryFileIdentity(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
}

// A Registry that decodes but fails validation reads as rows plus a verdict
// instead of an error; the rows equal ReadRegistrySnapshot's, and a valid or
// first-use missing Registry is not degraded.
func TestReadDegradedRegistrySnapshotDamagedFixture(t *testing.T) {
	ctx := context.Background()
	damaged := mutatedGraphFixture(t, func(r *metadata.Registry) {
		r.Panes[0].Metadata.OwnerRef = &metadata.OwnerRef{Kind: metadata.KindWindow, UID: "window-absent"}
	})
	c, paths := graphFixtureClient(t, damaged)
	registry, err := resources.Load(paths)
	if err != nil {
		t.Fatal(err)
	}
	wantReason := registry.Validate()
	if wantReason == nil {
		t.Fatal("fixture must fail validation")
	}
	before, err := os.ReadFile(store.PathFor(paths.StateDir))
	if err != nil {
		t.Fatal(err)
	}

	got, err := c.ReadDegradedRegistrySnapshot(ctx)
	if err != nil {
		t.Fatalf("damaged Registry refused: %v", err)
	}
	plain, err := c.ReadRegistrySnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Degraded || got.Reason != wantReason.Error() || !reflect.DeepEqual(got.Snapshot, plain) {
		t.Fatalf("degraded read: degraded=%v reason=%q", got.Degraded, got.Reason)
	}
	if after, err := os.ReadFile(store.PathFor(paths.StateDir)); err != nil || string(after) != string(before) {
		t.Fatalf("read changed the file: %v", err)
	}

	valid, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	if ok, err := valid.ReadDegradedRegistrySnapshot(ctx); err != nil || ok.Degraded || ok.Reason != "" || len(ok.Snapshot.Panes) == 0 {
		t.Fatalf("valid Registry: %+v %v", ok, err)
	}
	empty, _ := graphFixtureClient(t, nil)
	if first, err := empty.ReadDegradedRegistrySnapshot(ctx); err != nil || first.Degraded {
		t.Fatalf("first use: %+v %v", first, err)
	}
}

// Malformed bytes are still refused, as ReadRegistrySnapshot refuses them.
func TestReadDegradedRegistrySnapshotMalformedStillRefused(t *testing.T) {
	c, _ := graphFixtureClient(t, []byte("{ not a registry"))
	_, err := c.ReadDegradedRegistrySnapshot(context.Background())
	_, plainErr := c.ReadRegistrySnapshot(context.Background())
	var refusal *Refusal
	if !errors.As(err, &refusal) || plainErr == nil || err.Error() != plainErr.Error() {
		t.Fatalf("malformed: %v, plain %v", err, plainErr)
	}
}

// The Registry path getter is the path the internal store reads for the same
// directories, and it only computes it.
func TestPathsRegistryFileEqualsInternal(t *testing.T) {
	for _, dirs := range []Paths{
		{ConfigDir: "/cfg/projmux", StateDir: "/state/projmux"},
		{ConfigDir: "/cfg//nested/../projmux/", StateDir: "/state/projmux/"},
		{ConfigDir: "relative/config", StateDir: "relative/state"},
		{},
	} {
		inner := config.Paths{ConfigDir: dirs.ConfigDir, StateDir: dirs.StateDir}
		if got, want := dirs.RegistryFile(), store.NewDefaultStore(inner).Path(); got != want {
			t.Errorf("%+v: %q, store %q", dirs, got, want)
		}
	}
	_, paths := graphFixtureClient(t, graphFixtureRegistry(t))
	public := Paths{ConfigDir: paths.ConfigDir, StateDir: paths.StateDir}
	if _, err := os.Stat(public.RegistryFile()); err != nil {
		t.Fatalf("registry file %q: %v", public.RegistryFile(), err)
	}
}
