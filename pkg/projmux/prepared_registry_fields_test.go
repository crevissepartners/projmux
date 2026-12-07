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
	// Both stats around the read agree, so the new handle carries exactly the
	// identity the file reports with that one field changed.
	want := *reuse.Identity
	changed := store.RegistryFileIdentity{Device: want.Device, Inode: want.Inode, Size: want.Size, ModTimeNanoseconds: want.ModTimeNanoseconds,
		ChangeTimeSeconds: want.ChangeTimeSeconds, ChangeTimeNanoseconds: want.ChangeTimeNanoseconds}
	change(&changed)
	if refreshed.Identity == nil || *refreshed.Identity != publicRegistryFileIdentity(changed) || *refreshed.Identity == want {
		t.Fatalf("refreshed identity %+v, want %+v (old %+v)", refreshed.Identity, publicRegistryFileIdentity(changed), want)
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

func TestPreparedSnapshotReReadsWhenChangeTimeSecondsChanges(t *testing.T) {
	preparedReReadsOnOneChangedField(t, func(i *store.RegistryFileIdentity) { i.ChangeTimeSeconds++ })
}

func TestPreparedSnapshotReReadsWhenChangeTimeNanosecondsChanges(t *testing.T) {
	preparedReReadsOnOneChangedField(t, func(i *store.RegistryFileIdentity) { i.ChangeTimeNanoseconds++ })
}
