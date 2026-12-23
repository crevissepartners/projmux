package metadata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// reusedFixture writes a committed Registry holding one Project and returns its
// Store and bytes.
func reusedFixture(t *testing.T) (*Store, []byte) {
	t.Helper()
	store := NewStore(filepath.Join(t.TempDir(), "registry.json"))
	root := t.TempDir()
	if _, err := store.Update(func(reg *coremetadata.Registry) error {
		_, err := DefaultMutator().RegisterProject(reg, coremetadata.RegisterProjectOptions{Name: "alpha", Root: root, OperationID: "op-seed"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	return store, data
}

func countDecodes(t *testing.T, path string) *atomic.Int64 {
	t.Helper()
	count := new(atomic.Int64)
	t.Cleanup(ObserveDecodes(func(decoded string) {
		if decoded == path {
			count.Add(1)
		}
	}))
	return count
}

// A rewrite that keeps size and modification time is seen by the next read.
func TestReusedReadSeesChangedBytesUnderSameSizeAndModTime(t *testing.T) {
	t.Parallel()
	for _, read := range []func(*Store) (coremetadata.Registry, error){(*Store).LoadReadOnlyReused, (*Store).LoadDegradedReadOnlyReused} {
		store, data := reusedFixture(t)
		decodes := countDecodes(t, store.Path())
		for range 3 {
			if _, err := read(store); err != nil {
				t.Fatal(err)
			}
		}
		if got := decodes.Load(); got != 1 {
			t.Fatalf("3 reads of an unchanged Registry decoded %d times", got)
		}
		info, err := os.Stat(store.Path())
		if err != nil {
			t.Fatal(err)
		}
		changed := bytes.ReplaceAll(data, []byte(`"alpha"`), []byte(`"bravo"`))
		if bytes.Equal(changed, data) || len(changed) != len(data) {
			t.Fatal("fixture rewrite did not keep the size")
		}
		if err := os.WriteFile(store.Path(), changed, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(store.Path(), time.Time{}, info.ModTime()); err != nil {
			t.Fatal(err)
		}
		reg, err := read(store)
		if err != nil || len(reg.Projects) != 1 || reg.Projects[0].Metadata.Name != "bravo" {
			t.Fatalf("read after the rewrite: %+v %v", reg.Projects, err)
		}
		if got := decodes.Load(); got != 2 {
			t.Fatalf("decodes after one change = %d, want 2", got)
		}
	}
}

// Each state answers exactly as the plain read does, both times it is asked,
// and leaves nothing that a later good Registry would be hidden behind.
func TestReusedReadJudgesEveryStateAsThePlainRead(t *testing.T) {
	t.Parallel()
	pairs := []struct {
		name          string
		plain, reused func(*Store) (coremetadata.Registry, error)
	}{
		{"validated", (*Store).LoadReadOnly, (*Store).LoadReadOnlyReused},
		{"degraded", (*Store).LoadDegradedReadOnly, (*Store).LoadDegradedReadOnlyReused},
	}
	// refused and degradedRefused say what the two plain reads must answer,
	// so a state that breaks nothing cannot pass by both reads agreeing.
	states := map[string]struct {
		breakRegistry            func(t *testing.T, store *Store, good []byte)
		refused, degradedRefused bool
	}{
		"missing after initialization": {refused: true, degradedRefused: true, breakRegistry: func(t *testing.T, store *Store, _ []byte) {
			if err := os.Remove(store.Path()); err != nil {
				t.Fatal(err)
			}
		}},
		"missing before initialization": {refused: false, degradedRefused: false, breakRegistry: func(t *testing.T, store *Store, _ []byte) {
			for _, path := range []string{store.Path(), store.markerPath} {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
		}},
		"empty": {refused: true, degradedRefused: true, breakRegistry: func(t *testing.T, store *Store, _ []byte) { writeReusedState(t, store, []byte(" \n")) }},
		"malformed": {refused: true, degradedRefused: true, breakRegistry: func(t *testing.T, store *Store, good []byte) {
			writeReusedState(t, store, good[:len(good)/2])
		}},
		"newer schema": {refused: true, degradedRefused: true, breakRegistry: func(t *testing.T, store *Store, good []byte) {
			writeReusedState(t, store, withSchemaVersion(t, good, coremetadata.SchemaVersion+1))
		}},
		"older schema": {refused: false, degradedRefused: false, breakRegistry: func(t *testing.T, store *Store, good []byte) {
			writeReusedState(t, store, withSchemaVersion(t, good, coremetadata.SchemaVersion-1))
		}},
		"invalid graph": {refused: true, degradedRefused: false, breakRegistry: func(t *testing.T, store *Store, good []byte) {
			writeInvalidGraph(t, store, good)
		}},
		"unreadable": {refused: true, degradedRefused: true, breakRegistry: func(t *testing.T, store *Store, _ []byte) {
			if os.Getuid() == 0 {
				t.Skip("root reads a mode 0 file")
			}
			if err := os.Chmod(store.Path(), 0); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for name, state := range states {
		for _, pair := range pairs {
			t.Run(name+"/"+pair.name, func(t *testing.T) {
				t.Parallel()
				store, good := reusedFixture(t)
				if _, err := pair.reused(store); err != nil {
					t.Fatal(err)
				}
				state.breakRegistry(t, store, good)
				want, wantErr := pair.plain(store)
				refused := state.refused
				if pair.name == "degraded" {
					refused = state.degradedRefused
				}
				if (wantErr != nil) != refused {
					t.Fatalf("plain read refused = %v, want %v: %v", wantErr != nil, refused, wantErr)
				}
				for attempt := range 2 {
					got, gotErr := pair.reused(store)
					if fmt.Sprint(gotErr) != fmt.Sprint(wantErr) || !reflect.DeepEqual(got.Projects, want.Projects) || got.SchemaVersion != want.SchemaVersion {
						t.Fatalf("attempt %d: reused = %+v, %v; plain = %+v, %v", attempt, got, gotErr, want, wantErr)
					}
				}
				_ = os.Remove(store.Path())
				writeReusedState(t, store, good)
				if reg, err := pair.reused(store); err != nil || len(reg.Projects) != 1 {
					t.Fatalf("read after the Registry was restored: %+v %v", reg.Projects, err)
				}
			})
		}
	}
}

// A content only the degraded read accepts stays refused by the validated read
// that shares its decode.
func TestReusedReadDegradedResultDoesNotPassValidation(t *testing.T) {
	t.Parallel()
	store, good := reusedFixture(t)
	writeInvalidGraph(t, store, good)
	if _, err := store.LoadDegradedReadOnlyReused(); err != nil {
		t.Fatalf("degraded read: %v", err)
	}
	for range 2 {
		if _, err := store.LoadReadOnlyReused(); err == nil {
			t.Fatal("validated read accepted an invalid Registry")
		}
	}
}

// writeInvalidGraph leaves a Window owned by a Project that does not exist: a
// content that decodes and that validation refuses.
func writeInvalidGraph(t *testing.T, store *Store, good []byte) {
	t.Helper()
	var reg coremetadata.Registry
	if err := json.Unmarshal(good, &reg); err != nil {
		t.Fatal(err)
	}
	if len(reg.Windows) == 0 || reg.Windows[0].Metadata.OwnerRef == nil {
		t.Fatalf("fixture has no owned Window: %+v", reg.Windows)
	}
	reg.Windows[0].Metadata.OwnerRef.UID = "proj-absent"
	data, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeReusedState(t, store, data)
	if _, err := store.LoadReadOnly(); err == nil {
		t.Fatal("fixture is valid: the plain validated read accepted it")
	}
}

func writeReusedState(t *testing.T, store *Store, data []byte) {
	t.Helper()
	if err := os.WriteFile(store.Path(), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func withSchemaVersion(t *testing.T, data []byte, version int) []byte {
	t.Helper()
	current := fmt.Appendf(nil, `"schemaVersion": %d`, coremetadata.SchemaVersion)
	if !bytes.Contains(data, current) {
		t.Fatalf("fixture has no %s", current)
	}
	return bytes.Replace(data, current, fmt.Appendf(nil, `"schemaVersion": %d`, version), 1)
}

// Readers change what they are handed while others read; no change is shared.
func TestReusedReadCopiesAreIndependentUnderConcurrency(t *testing.T) {
	t.Parallel()
	store, _ := reusedFixture(t)
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() {
			for range 20 {
				reg, err := store.LoadReadOnlyReused()
				if err != nil || len(reg.Projects) != 1 || reg.Projects[0].Metadata.Name != "alpha" {
					t.Errorf("read: %+v %v", reg.Projects, err)
					return
				}
				reg.Projects[0].Metadata.Name = "changed"
				reg.Projects = append(reg.Projects, reg.Projects[0])
			}
		})
	}
	wait.Wait()
}

// The copy a reused read hands out shares no memory with the kept decode, for
// every field the Registry type can hold. A field added without its Clone fails
// here.
func TestRegistryCloneSharesNoMemory(t *testing.T) {
	t.Parallel()
	var original coremetadata.Registry
	fillEveryField(reflect.ValueOf(&original).Elem(), 0)
	clone := original.Clone()
	if !reflect.DeepEqual(original, clone) {
		t.Fatal("clone differs from its original")
	}
	assertNoSharedMemory(t, "Registry", reflect.ValueOf(original), reflect.ValueOf(clone))
}

// fillEveryField gives every exported field a non-zero value, with one element
// in every slice and map.
func fillEveryField(value reflect.Value, depth int) {
	if depth > 20 {
		return
	}
	switch value.Kind() {
	case reflect.Pointer:
		value.Set(reflect.New(value.Type().Elem()))
		fillEveryField(value.Elem(), depth+1)
	case reflect.Slice:
		value.Set(reflect.MakeSlice(value.Type(), 1, 1))
		fillEveryField(value.Index(0), depth+1)
	case reflect.Map:
		value.Set(reflect.MakeMap(value.Type()))
		key, element := reflect.New(value.Type().Key()).Elem(), reflect.New(value.Type().Elem()).Elem()
		fillEveryField(key, depth+1)
		fillEveryField(element, depth+1)
		value.SetMapIndex(key, element)
	case reflect.Struct:
		for i := range value.NumField() {
			if value.Field(i).CanSet() {
				fillEveryField(value.Field(i), depth+1)
			}
		}
	case reflect.String:
		value.SetString("x")
	case reflect.Bool:
		value.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		value.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		value.SetUint(1)
	case reflect.Float32, reflect.Float64:
		value.SetFloat(1)
	}
}

func assertNoSharedMemory(t *testing.T, path string, original, clone reflect.Value) {
	t.Helper()
	switch original.Kind() {
	case reflect.Pointer:
		if original.IsNil() {
			return
		}
		if original.Pointer() == clone.Pointer() {
			t.Errorf("%s: clone shares the pointer", path)
			return
		}
		assertNoSharedMemory(t, path, original.Elem(), clone.Elem())
	case reflect.Slice:
		if original.Len() == 0 {
			return
		}
		if original.Pointer() == clone.Pointer() {
			t.Errorf("%s: clone shares the slice", path)
			return
		}
		for i := range original.Len() {
			assertNoSharedMemory(t, path+"[]", original.Index(i), clone.Index(i))
		}
	case reflect.Map:
		if original.Len() == 0 {
			return
		}
		if original.Pointer() == clone.Pointer() {
			t.Errorf("%s: clone shares the map", path)
		}
	case reflect.Struct:
		for i := range original.NumField() {
			// Unexported fields, as in time.Time, are immutable by contract.
			if original.Type().Field(i).IsExported() {
				assertNoSharedMemory(t, path+"."+original.Type().Field(i).Name, original.Field(i), clone.Field(i))
			}
		}
	}
}
