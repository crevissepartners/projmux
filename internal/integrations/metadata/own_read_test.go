package metadata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

var ownFixtureUIDs = OwnRecordUIDs{Project: "proj-own", Window: "win-own", Pane: "pane-own", Agent: "agent-own"}

// ownFixtureRegistry holds one set of own records and one of somebody else.
func ownFixtureRegistry() coremetadata.Registry {
	reg := coremetadata.NewRegistry()
	for _, who := range []string{"own", "other"} {
		owner := func(kind coremetadata.Kind, uid string) *coremetadata.OwnerRef {
			return &coremetadata.OwnerRef{Kind: kind, UID: uid + "-" + who}
		}
		reg.Projects = append(reg.Projects, coremetadata.Project{Metadata: coremetadata.ObjectMeta{UID: "proj-" + who, Name: "project-" + who}})
		reg.Windows = append(reg.Windows, coremetadata.Window{Metadata: coremetadata.ObjectMeta{UID: "win-" + who, Name: "window-" + who, OwnerRef: owner(coremetadata.KindProject, "proj")},
			Spec: coremetadata.WindowSpec{AnchorPaneRef: "pane-" + who}})
		reg.Panes = append(reg.Panes, coremetadata.Pane{Metadata: coremetadata.ObjectMeta{UID: "pane-" + who, Name: "shell-" + who, OwnerRef: owner(coremetadata.KindAgent, "agent")},
			Status: coremetadata.PaneStatus{Activation: coremetadata.PaneActivation{Generation: "generation-" + who}}})
		reg.Agents = append(reg.Agents, coremetadata.Agent{Metadata: coremetadata.ObjectMeta{UID: "agent-" + who, Name: "worker-" + who, OwnerRef: owner(coremetadata.KindWindow, "win")},
			Status: coremetadata.AgentStatus{Phase: coremetadata.PhaseRunning, PaneRef: "pane-" + who}})
	}
	return reg
}

// writeOwnFixture replaces the file in one rename, as a writer does.
func writeOwnFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path+".next", data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".next", path); err != nil {
		t.Fatal(err)
	}
}

func encodeOwnFixture(t *testing.T, mutate func(*coremetadata.Registry)) []byte {
	t.Helper()
	reg := ownFixtureRegistry()
	if mutate != nil {
		mutate(&reg)
	}
	data, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func ownFixtureStore(t *testing.T) (*Store, []byte) {
	t.Helper()
	store := NewStore(filepath.Join(t.TempDir(), "registry.json"))
	data := encodeOwnFixture(t, nil)
	writeOwnFixture(t, store.Path(), data)
	return store, data
}

// ownRecordsOf is what a plain read holds for the own records, and nothing else.
func ownRecordsOf(reg coremetadata.Registry) coremetadata.Registry {
	out := coremetadata.Registry{APIVersion: reg.APIVersion, SchemaVersion: reg.SchemaVersion, UpdatedAt: reg.UpdatedAt}
	if project, ok := reg.Project(ownFixtureUIDs.Project); ok {
		out.Projects = []coremetadata.Project{*project}
	}
	if window, ok := reg.Window(ownFixtureUIDs.Window); ok {
		out.Windows = []coremetadata.Window{*window}
	}
	if pane, ok := reg.Pane(ownFixtureUIDs.Pane); ok {
		out.Panes = []coremetadata.Pane{*pane}
	}
	if agent, ok := reg.Agent(ownFixtureUIDs.Agent); ok {
		out.Agents = []coremetadata.Agent{*agent}
	}
	return out
}

func loadOwnRecords(t *testing.T, store *Store, read *OwnRecordsRead) coremetadata.Registry {
	t.Helper()
	got, err := read.Load()
	if err != nil {
		t.Fatal(err)
	}
	// A second Store reads plainly and shares nothing with the reader.
	plain, err := NewStore(store.Path()).LoadDegradedReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	// UpdatedAt is not one of the own records: a kept answer may hold an older one.
	got.UpdatedAt = plain.UpdatedAt
	if want := ownRecordsOf(plain.Clone()); !reflect.DeepEqual(got, want) {
		t.Fatalf("own records = %+v, want %+v", got, want)
	}
	return got
}

func TestOwnRecordsReadDecodesOnlyWhenItsRecordsChange(t *testing.T) {
	t.Parallel()
	store, _ := ownFixtureStore(t)
	read := store.OwnRecords(ownFixtureUIDs)
	first := loadOwnRecords(t, store, read)
	// A caller changing its answer does not change the next one.
	first.Agents[0].Status.Phase = coremetadata.PhaseOffline
	for _, change := range []func(*coremetadata.Registry){
		func(reg *coremetadata.Registry) { reg.Agents[1].Status.Phase = coremetadata.PhaseOffline },
		func(reg *coremetadata.Registry) { reg.UpdatedAt = time.Unix(1, 0).UTC() },
		func(reg *coremetadata.Registry) { reg.Projects = reg.Projects[:1] },
	} {
		writeOwnFixture(t, store.Path(), encodeOwnFixture(t, change))
		decodes := countDecodes(t, store.Path())
		got, err := read.Load()
		if err != nil {
			t.Fatal(err)
		}
		if n := decodes.Load(); n != 0 {
			t.Fatalf("a change to other records decoded %d times", n)
		}
		if len(got.Projects) != 1 || len(got.Windows) != 1 || len(got.Panes) != 1 || len(got.Agents) != 1 ||
			got.ControlSessions != nil || got.NameReservations != nil || got.Agents[0].Status.Phase != coremetadata.PhaseRunning {
			t.Fatalf("own answer = %+v", got)
		}
	}
	writeOwnFixture(t, store.Path(), encodeOwnFixture(t, func(reg *coremetadata.Registry) { reg.Agents[0].Status.Phase = coremetadata.PhaseOffline }))
	decodes := countDecodes(t, store.Path())
	for range 3 {
		if _, err := read.Load(); err != nil {
			t.Fatal(err)
		}
	}
	if got := decodes.Load(); got != 1 {
		t.Fatalf("3 reads after an own change decoded %d times", got)
	}
}

// Every change to an own record, or to the version keys, is in the very next
// answer.
func TestOwnRecordsReadAnswersTheNextReadAfterAnOwnChange(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*coremetadata.Registry){
		"agent stopped": func(reg *coremetadata.Registry) { reg.Agents[0].Status.Phase = coremetadata.PhaseOffline },
		"pane replaced": func(reg *coremetadata.Registry) { reg.Agents[0].Status.PaneRef = "pane-next" },
		"generation replaced": func(reg *coremetadata.Registry) {
			reg.Panes[0].Status.Activation.Generation = "generation-next"
		},
		"registration replaced": func(reg *coremetadata.Registry) {
			reg.Panes[0].Status.Activation.Claude = &coremetadata.ClaudeActivationBinding{RegistrationGeneration: "next"}
		},
		"project changed": func(reg *coremetadata.Registry) { reg.Projects[0].Metadata.Name = "renamed" },
		"window changed":  func(reg *coremetadata.Registry) { reg.Windows[0].Metadata.OwnerRef.UID = "proj-other" },
		"api version":     func(reg *coremetadata.Registry) { reg.APIVersion = "projmux.io/next" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store, _ := ownFixtureStore(t)
			read := store.OwnRecords(ownFixtureUIDs)
			loadOwnRecords(t, store, read)
			writeOwnFixture(t, store.Path(), encodeOwnFixture(t, change))
			decodes := countDecodes(t, store.Path())
			if _, err := read.Load(); err != nil {
				t.Fatal(err)
			}
			if got := decodes.Load(); got != 1 {
				t.Fatalf("the read after the change decoded %d times", got)
			}
			loadOwnRecords(t, store, read)
		})
	}
	t.Run("same size and modification time", func(t *testing.T) {
		t.Parallel()
		store, data := ownFixtureStore(t)
		read := store.OwnRecords(ownFixtureUIDs)
		loadOwnRecords(t, store, read)
		before, err := os.Stat(store.Path())
		if err != nil {
			t.Fatal(err)
		}
		changed := bytes.Replace(data, []byte("generation-own"), []byte("generation-owm"), 1)
		if bytes.Equal(changed, data) {
			t.Fatal("nothing changed")
		}
		if err := os.WriteFile(store.Path(), changed, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(store.Path(), before.ModTime(), before.ModTime()); err != nil {
			t.Fatal(err)
		}
		if got := loadOwnRecords(t, store, read); got.Panes[0].Status.Activation.Generation != "generation-owm" {
			t.Fatalf("generation = %q", got.Panes[0].Status.Activation.Generation)
		}
	})
}

// Whenever the walk cannot be sure, the answer is the plain read's, and the
// kept decode is dropped.
func TestOwnRecordsReadFallsBackToTheWholeRead(t *testing.T) {
	t.Parallel()
	replace := func(old, new string) func(*testing.T, []byte) []byte {
		return func(t *testing.T, data []byte) []byte {
			t.Helper()
			changed := bytes.Replace(data, []byte(old), []byte(new), 1)
			if bytes.Equal(changed, data) {
				t.Fatalf("%q is not in the Registry", old)
			}
			return changed
		}
	}
	// without renames one own record, and only it.
	without := func(mutate func(*coremetadata.Registry)) func(*testing.T, []byte) []byte {
		return func(t *testing.T, _ []byte) []byte { return encodeOwnFixture(t, mutate) }
	}
	for name, damage := range map[string]func(*testing.T, []byte) []byte{
		"empty":            func(*testing.T, []byte) []byte { return nil },
		"blank":            func(*testing.T, []byte) []byte { return []byte(" \n") },
		"truncated":        func(_ *testing.T, data []byte) []byte { return data[:len(data)/2] },
		"trailing bytes":   func(_ *testing.T, data []byte) []byte { return append(bytes.Clone(data), "{}"...) },
		"syntax elsewhere": replace(`"project-other"`, `project-other`),
		"old schema":       replace(fmt.Sprintf(`"schemaVersion": %d`, coremetadata.SchemaVersion), fmt.Sprintf(`"schemaVersion": %d`, coremetadata.SchemaVersion-1)),
		"no own project":   without(func(reg *coremetadata.Registry) { reg.Projects = reg.Projects[1:] }),
		"no own window":    without(func(reg *coremetadata.Registry) { reg.Windows = reg.Windows[1:] }),
		"no own pane":      without(func(reg *coremetadata.Registry) { reg.Panes = reg.Panes[1:] }),
		"no own agent":     without(func(reg *coremetadata.Registry) { reg.Agents = reg.Agents[1:] }),
		"escaped own uid":  replace(`"uid": "win-own"`, `"uid": "win-\u006fwn"`),
		// The other Agent names the own UID as written, so the byte search finds
		// an element, but not the own record.
		"escaped own uid another record names": func(t *testing.T, _ []byte) []byte {
			data := encodeOwnFixture(t, func(reg *coremetadata.Registry) {
				reg.Agents[1].Metadata.Annotations = map[string]string{"creator": "agent-own"}
			})
			return replace(`"uid": "agent-own",`, `"uid": "agent-\u006fwn",`)(t, data)
		},
		// Only another record's "created by" mark still carries the own Agent UID.
		"own agent only named by another": without(func(reg *coremetadata.Registry) {
			reg.Agents[1].Metadata.Annotations = map[string]string{"creator": "agent-own"}
			reg.Agents = reg.Agents[1:]
		}),
		"repeated top-level key":         replace(`"agents": [`, `"agents": [], "agents": [`),
		"differently cased second key":   replace(`"agents": [`, `"Agents": [], "agents": [`),
		"differently cased only key":     replace(`"agents": [`, `"Agents": [`),
		"escaped top-level key":          replace(`"agents": [`, `"\u0061gents": [`),
		"list that is not an array":      replace(`"agents": [`, `"controlSessions": [], "agents": null, "unused": [`),
		"document that is not an object": func(_ *testing.T, data []byte) []byte { return append(append([]byte("["), data...), ']') },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store, data := ownFixtureStore(t)
			read := store.OwnRecords(ownFixtureUIDs)
			loadOwnRecords(t, store, read)
			writeOwnFixture(t, store.Path(), damage(t, data))
			for range 2 {
				got, gotErr := read.Load()
				want, wantErr := NewStore(store.Path()).LoadDegradedReadOnly()
				if fmt.Sprint(gotErr) != fmt.Sprint(wantErr) || !reflect.DeepEqual(got, want.Clone()) {
					t.Fatalf("answer = %+v, %v\nwant %+v, %v", got, gotErr, want, wantErr)
				}
			}
			writeOwnFixture(t, store.Path(), data)
			decodes := countDecodes(t, store.Path())
			loadOwnRecords(t, store, read)
			// The reader's decode and the plain read it is compared with.
			if got := decodes.Load(); got != 2 {
				t.Fatalf("the read after the fallback decoded %d times, want a new decode", got-1)
			}
		})
	}
	t.Run("missing file", func(t *testing.T) {
		t.Parallel()
		store, _ := ownFixtureStore(t)
		read := store.OwnRecords(ownFixtureUIDs)
		loadOwnRecords(t, store, read)
		if err := os.Remove(store.Path()); err != nil {
			t.Fatal(err)
		}
		got, gotErr := read.Load()
		want, wantErr := NewStore(store.Path()).LoadDegradedReadOnly()
		if fmt.Sprint(gotErr) != fmt.Sprint(wantErr) || !reflect.DeepEqual(got, want.Clone()) {
			t.Fatalf("answer = %+v, %v, want %+v, %v", got, gotErr, want, wantErr)
		}
	})
}

func TestOwnRecordsReadConcurrentWithWriters(t *testing.T) {
	t.Parallel()
	store, _ := ownFixtureStore(t)
	read := store.OwnRecords(ownFixtureUIDs)
	var documents [][]byte
	for _, phase := range []coremetadata.AgentPhase{coremetadata.PhaseRunning, coremetadata.PhaseOffline} {
		for _, other := range []string{"a", "b"} {
			documents = append(documents, encodeOwnFixture(t, func(reg *coremetadata.Registry) {
				reg.Agents[0].Status.Phase = phase
				reg.Projects[1].Metadata.Name = other
			}))
		}
	}
	var callers sync.WaitGroup
	for range 8 {
		callers.Go(func() {
			for range 100 {
				got, err := read.Load()
				if err != nil || len(got.Projects) != 1 || len(got.Agents) != 1 {
					t.Errorf("answer = %+v, %v", got, err)
					return
				}
				got.Agents[0].Status.Phase = ""
			}
		})
	}
	for i := range 100 {
		writeOwnFixture(t, store.Path(), documents[i%len(documents)])
	}
	callers.Wait()
}
