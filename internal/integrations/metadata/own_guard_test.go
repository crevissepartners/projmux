package metadata

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// ownGuardFixture is a Registry that passes validation: one Project's records
// are the guard's own and the other's are somebody else's.
type ownGuardFixture struct {
	store *Store
	own   OwnRecordUIDs
	data  []byte
}

func newOwnGuardFixture(t *testing.T) ownGuardFixture {
	t.Helper()
	store := NewStore(filepath.Join(t.TempDir(), "registry.json"))
	var own OwnRecordUIDs
	if _, err := store.Update(func(reg *coremetadata.Registry) error {
		mutator := DefaultMutator()
		mutator.DirExists = func(string) (bool, error) { return true, nil }
		for _, root := range []string{"/src/own", "/src/other"} {
			project, err := mutator.RegisterProject(reg, coremetadata.RegisterProjectOptions{Root: root, DefaultShell: "/bin/sh", OperationID: root})
			if err != nil {
				return err
			}
			agent, err := mutator.CreateAgent(reg, project.Windows[0].Metadata.UID, coremetadata.CreateAgentOptions{Provider: "claude",
				// An automatic name is the uid, which would write it a second time.
				Name: "worker", OperationID: root})
			if err != nil {
				return err
			}
			pane, err := mutator.AttachAgentPane(reg, agent.Metadata.UID, coremetadata.BootstrapPane{Command: "claude", CWD: root}, root)
			if err != nil {
				return err
			}
			if own.Agent == "" {
				own = OwnRecordUIDs{Project: project.Project.Metadata.UID, Window: project.Windows[0].Metadata.UID, Pane: pane.Metadata.UID, Agent: agent.Metadata.UID}
				continue
			}
			// The other Agent names the own one, as a record it created would.
			other, _ := reg.Agent(agent.Metadata.UID)
			other.Metadata.Annotations = map[string]string{"creator": own.Agent}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	return ownGuardFixture{store: store, own: own, data: data}
}

func (f ownGuardFixture) replaced(t *testing.T, old, new string) []byte {
	t.Helper()
	changed := bytes.Replace(f.data, []byte(old), []byte(new), 1)
	if bytes.Equal(changed, f.data) {
		t.Fatalf("%q is not in the Registry", old)
	}
	return changed
}

// elsewhere changes only the other Project's records, ownChange only the own.
func (f ownGuardFixture) elsewhere(t *testing.T) []byte {
	return f.replaced(t, `"/src/other"`, `"/src/other-moved"`)
}

func (f ownGuardFixture) ownChange(t *testing.T) []byte {
	return f.replaced(t, `"/src/own"`, `"/src/own-moved"`)
}

// whole is the product owner's judgment: the validating reuse read.
func (f ownGuardFixture) whole() bool {
	_, err := f.store.LoadReadOnlyReused()
	return err == nil
}

func TestOwnRecordsGuardKeepsWhatTheWholeCheckAccepted(t *testing.T) {
	t.Parallel()
	f := newOwnGuardFixture(t)
	guard := f.store.OwnRecordsGuard(f.own)
	if guard.Unchanged() {
		t.Fatal("nothing was accepted yet")
	}
	if !guard.CheckWhole(f.whole) || !guard.Unchanged() {
		t.Fatal("the accepted bytes were not kept")
	}
	decodes := countDecodes(t, f.store.Path())
	writeOwnFixture(t, f.store.Path(), f.elsewhere(t))
	if !guard.Unchanged() {
		t.Fatal("a change to other records moved the own records")
	}
	writeOwnFixture(t, f.store.Path(), f.ownChange(t))
	if guard.Unchanged() {
		t.Fatal("a change to the own records went unseen")
	}
	if got := decodes.Load(); got != 0 {
		t.Fatalf("Unchanged decoded %d times", got)
	}
	writeOwnFixture(t, f.store.Path(), f.data)
	guard.Forget()
	if guard.Unchanged() {
		t.Fatal("a forgotten digest still answered")
	}
}

func TestOwnRecordsGuardKeepsNothingItCannotVouchFor(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		// before is the file the check starts from, when not the fixture's.
		before func(*testing.T, ownGuardFixture) []byte
		check  func(*testing.T, ownGuardFixture) bool
		passed bool
	}{
		"refused": {check: func(_ *testing.T, f ownGuardFixture) bool { f.whole(); return false }},
		// The file holds the accepted bytes again afterwards, but the check
		// judged others, so the bytes read before it were not vouched for.
		"the check judged other bytes": {passed: true, check: func(t *testing.T, f ownGuardFixture) bool {
			writeOwnFixture(t, f.store.Path(), f.ownChange(t))
			passed := f.whole()
			writeOwnFixture(t, f.store.Path(), f.data)
			return passed
		}},
		// The check judged other bytes, and another caller then read the first
		// ones again, so the reuse decode is of them once more.
		"another caller read the bytes again": {passed: true, check: func(t *testing.T, f ownGuardFixture) bool {
			writeOwnFixture(t, f.store.Path(), f.ownChange(t))
			passed := f.whole()
			writeOwnFixture(t, f.store.Path(), f.data)
			return passed && f.whole()
		}},
		"the decode did not pass validation": {passed: true,
			before: func(t *testing.T, f ownGuardFixture) []byte { return f.replaced(t, `"/src/other"`, `"relative"`) },
			check: func(_ *testing.T, f ownGuardFixture) bool {
				_, err := f.store.LoadDegradedReadOnlyReused()
				return err == nil
			}},
		"an own uid written in a way the search misses": {passed: true,
			before: func(t *testing.T, f ownGuardFixture) []byte {
				// The other Agent names the uid as written; the own record does not.
				return f.replaced(t, `"uid": "`+f.own.Agent+`",`, `"uid": "\u0061`+f.own.Agent[1:]+`",`)
			},
			check: func(_ *testing.T, f ownGuardFixture) bool { return f.whole() }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newOwnGuardFixture(t)
			guard := f.store.OwnRecordsGuard(f.own)
			if !guard.CheckWhole(f.whole) {
				t.Fatal("the fixture does not pass the whole check")
			}
			if tc.before != nil {
				writeOwnFixture(t, f.store.Path(), tc.before(t, f))
			}
			if got := guard.CheckWhole(func() bool { return tc.check(t, f) }); got != tc.passed {
				t.Fatalf("CheckWhole = %v, want %v", got, tc.passed)
			}
			if guard.Unchanged() {
				t.Fatal("kept bytes nothing vouches for")
			}
		})
	}
}

func TestOwnRecordsGuardConcurrentWithWriters(t *testing.T) {
	t.Parallel()
	f := newOwnGuardFixture(t)
	guard := f.store.OwnRecordsGuard(f.own)
	documents := [][]byte{f.data, f.elsewhere(t), f.ownChange(t)}
	var callers sync.WaitGroup
	for range 8 {
		callers.Go(func() {
			for i := range 50 {
				if !guard.CheckWhole(f.whole) {
					t.Error("a valid Registry refused")
					return
				}
				guard.Unchanged()
				if i%10 == 0 {
					guard.Forget()
				}
			}
		})
	}
	for i := range 100 {
		writeOwnFixture(t, f.store.Path(), documents[i%len(documents)])
	}
	callers.Wait()
	writeOwnFixture(t, f.store.Path(), f.data)
	if !guard.CheckWhole(f.whole) || !guard.Unchanged() {
		t.Fatal("the settled bytes were not kept")
	}
}
