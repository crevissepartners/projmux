package projmux

import (
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// preparedReReadsOnOneChangedField prepares a handle, then lets the stat report
// the file's own identity with exactly one field changed. The handle must not
// be reused and the Registry must be read again; with no field changed it is
// reused without a read, so the single field is what made the difference.
func preparedReReadsOnOneChangedField(t *testing.T, change func(*store.RegistryFileIdentity)) {
	t.Helper()
	c, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	counts := countSnapshotReads(t, nil)
	first, reuse := mustPrepare(t, c, nil)
	if counts.loads != 1 || reuse.Identity == nil {
		t.Fatalf("first prepare: %+v %+v", counts, reuse)
	}

	if same, again := mustPrepare(t, c, first); same != first || !again.Reused || counts.loads != 1 {
		t.Fatalf("unchanged identity was read again: %+v %+v", counts, again)
	}

	real := statSnapshotRegistry
	statSnapshotRegistry = func(paths config.Paths) (store.RegistryFileIdentity, error) {
		counts.stats++
		identity, err := real(paths)
		change(&identity)
		return identity, err
	}
	t.Cleanup(func() { statSnapshotRegistry = real })

	next, refreshed := mustPrepare(t, c, first)
	if next == first || refreshed.Reused || counts.loads != 2 {
		t.Fatalf("one changed identity field reused the handle: same=%v %+v %+v", next == first, counts, refreshed)
	}
	// The new handle carries the identity the file now reports, not the old one.
	if refreshed.Identity != nil && *refreshed.Identity == *reuse.Identity {
		t.Fatalf("refreshed identity equals the old one: %+v", refreshed.Identity)
	}
}

func TestPreparedSnapshotReReadsWhenDeviceChanges(t *testing.T) {
	preparedReReadsOnOneChangedField(t, func(i *store.RegistryFileIdentity) { i.Device++ })
}

func TestPreparedSnapshotReReadsWhenInodeChanges(t *testing.T) {
	preparedReReadsOnOneChangedField(t, func(i *store.RegistryFileIdentity) { i.Inode++ })
}

func TestPreparedSnapshotReReadsWhenSizeChanges(t *testing.T) {
	preparedReReadsOnOneChangedField(t, func(i *store.RegistryFileIdentity) { i.Size++ })
}

func TestPreparedSnapshotReReadsWhenModTimeChanges(t *testing.T) {
	preparedReReadsOnOneChangedField(t, func(i *store.RegistryFileIdentity) { i.ModTimeNanoseconds++ })
}
