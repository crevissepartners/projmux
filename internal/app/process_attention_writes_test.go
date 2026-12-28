package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/aibadge"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/notify"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// processAttentionRingHost answers Events as Handle.Events does: a bounded
// event ring whose dropped events are reported by one stream-gap marker.
type processAttentionRingHost struct {
	events  []processhost.Event
	dropped uint64
	snap    processhost.Snapshot
}

func newProcessAttentionRingHost(b processhost.Binding) *processAttentionRingHost {
	return &processAttentionRingHost{snap: processhost.Snapshot{Binding: b, Provider: "claude", State: "ready"}}
}

func (h *processAttentionRingHost) emit(event processhost.Event) {
	h.snap.Sequence++
	event.Sequence, event.Binding = h.snap.Sequence, h.snap.Binding
	h.events = append(h.events, event)
	if extra := len(h.events) - processhost.DefaultLimits().Events; extra > 0 {
		h.dropped = h.events[extra-1].Sequence
		h.events = h.events[extra:]
	}
}

// output is stream traffic that carries no attention meaning.
func (h *processAttentionRingHost) output(n int) {
	for range n {
		h.emit(processhost.Event{Kind: "provider-output"})
	}
}

func (h *processAttentionRingHost) startTurn() {
	h.snap.Turn = "turn"
	h.emit(processhost.Event{Kind: "turn-submitted"})
}

func (h *processAttentionRingHost) finishTurn() {
	h.snap.Turn = ""
	h.emit(processhost.Event{Kind: "turn-result", Raw: []byte(`{"subtype":"success"}`)})
}

func (h *processAttentionRingHost) ask(id string) {
	request := processhost.Request{ID: id, Kind: "question"}
	h.snap.Pending = append(h.snap.Pending, request)
	h.emit(processhost.Event{Kind: "control-pending", Request: &request})
}

func (h *processAttentionRingHost) Events(b processhost.Binding, after uint64) ([]processhost.Event, processhost.Snapshot, error) {
	if b != h.snap.Binding {
		return nil, processhost.Snapshot{}, processhost.ErrStale
	}
	var out []processhost.Event
	if h.dropped > after {
		out = append(out, processhost.Event{Binding: b, Sequence: h.dropped, Kind: "stream-gap"})
	}
	for _, event := range h.events {
		if event.Sequence > after {
			out = append(out, event)
		}
	}
	snap := h.snap
	snap.Pending = append([]processhost.Request(nil), h.snap.Pending...)
	return out, snap, nil
}

func (h *processAttentionRingHost) ValidateAuthority(context.Context, processhost.Authority) error {
	return nil
}

type processAttentionWritesFixture struct {
	t          *testing.T
	binding    processhost.Binding
	host       *processAttentionRingHost
	store      *processAttentionStore
	queue      *notify.Store
	projection *processAttentionProjection
}

func newProcessAttentionWritesFixture(t *testing.T) *processAttentionWritesFixture {
	t.Helper()
	root := t.TempDir()
	b := processhost.Binding{Host: "host", Project: "project", Window: "window", Agent: "agent", Pane: "pane", Generation: "generation", Operation: "operation"}
	s, q, p := newProcessAttentionFixture(t, filepath.Join(root, "state"), b, "claude")
	return &processAttentionWritesFixture{t: t, binding: b, host: newProcessAttentionRingHost(b), store: s, queue: q, projection: p}
}

// replaced runs change and reports whether it replaced the store file. Each
// write renames a new file over the old one, so identity tells them apart.
func replacedProcessAttention(t *testing.T, path string, change func()) bool {
	t.Helper()
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	change()
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return !os.SameFile(before, after)
}

func (f *processAttentionWritesFixture) sync() bool {
	f.t.Helper()
	return replacedProcessAttention(f.t, f.store.path, func() {
		if err := f.projection.sync(f.host, f.binding); err != nil {
			f.t.Fatal(err)
		}
	})
}

func (f *processAttentionWritesFixture) record() processAttentionRecord {
	f.t.Helper()
	return attentionRecord(f.t, f.store, f.binding.Pane)
}

func (f *processAttentionWritesFixture) notices(event string) int {
	f.t.Helper()
	entries, err := f.queue.List()
	if err != nil {
		f.t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		if entry.Metadata[notify.MetaEvent] == event {
			count++
		}
	}
	return count
}

func TestProcessAttentionSequenceOnlyEventsDoNotWrite(t *testing.T) {
	f := newProcessAttentionWritesFixture(t)
	f.host.startTurn()
	if !f.sync() || f.record().Badge != aibadge.InProgress {
		t.Fatalf("turn start not written: %+v", f.record())
	}
	writes := 0
	for range 50 {
		f.host.output(2)
		if f.sync() {
			writes++
		}
	}
	if writes != 0 {
		t.Fatalf("meaningless events replaced the store %d times", writes)
	}
	f.host.ask("request")
	if !f.sync() || f.record().badge() != aibadge.InputRequired || f.record().Sequence != f.host.snap.Sequence {
		t.Fatalf("question not written at once: %+v", f.record())
	}
	f.host.output(2)
	if f.sync() {
		t.Fatal("pending question rewritten without a change")
	}
	request := f.host.snap.Pending[0]
	f.host.snap.Pending = nil
	f.host.emit(processhost.Event{Kind: "control-answered", Request: &request})
	if !f.sync() || len(f.record().Pending) != 0 {
		t.Fatalf("answer not written at once: %+v", f.record())
	}
	f.host.emit(processhost.Event{Kind: "async-question"})
	if !f.sync() || f.record().Sequence != f.host.snap.Sequence {
		t.Fatalf("notified event not written: %+v", f.record())
	}
}

func TestProcessAttentionStreamLongerThanRingRaisesNoGap(t *testing.T) {
	f := newProcessAttentionWritesFixture(t)
	f.host.startTurn()
	f.sync()
	const batches, size = 100, 10
	writes := 0
	for range batches {
		f.host.output(size)
		if f.sync() {
			writes++
		}
	}
	if f.host.dropped == 0 {
		t.Fatal("stream never outgrew the ring")
	}
	if limit := batches * size / (processhost.DefaultLimits().Events / 2); writes > limit {
		t.Fatalf("writes=%d, want at most %d", writes, limit)
	}
	// An owner that has only the file to read from still finds every event.
	f.projection = &processAttentionProjection{store: f.store, queue: f.queue}
	f.sync()
	f.host.finishTurn()
	f.sync()
	if f.notices("stop-failure") != 0 || f.notices("turn-complete") != 1 {
		t.Fatalf("notices: gap=%d complete=%d", f.notices("stop-failure"), f.notices("turn-complete"))
	}
}

// A real gap is still an error: the skipped writes must not hide it.
func TestProcessAttentionOverrunBetweenSyncsStillReportsGap(t *testing.T) {
	f := newProcessAttentionWritesFixture(t)
	f.host.startTurn()
	f.sync()
	f.host.output(2 * processhost.DefaultLimits().Events)
	if !f.sync() || f.notices("stop-failure") != 1 {
		t.Fatalf("gap lost: %+v", f.record())
	}
}

func TestProcessAttentionFailedSaveReplaysFromReadPosition(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("directory permissions do not stop root")
	}
	f := newProcessAttentionWritesFixture(t)
	f.host.startTurn()
	f.sync()
	f.host.output(5)
	f.sync()
	f.host.ask("request")
	// The notice commits, then the store directory refuses the new file.
	dir := filepath.Dir(f.store.path)
	queue := &attentionRetryQueue{Store: f.queue, afterPush: func() {
		if err := os.Chmod(dir, 0500); err != nil {
			t.Error(err)
		}
	}}
	f.projection.queue = queue
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	err := f.projection.sync(f.host, f.binding)
	var write processAttentionWriteError
	if !errors.As(err, &write) {
		t.Fatalf("save failure: %v", err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if len(f.record().Pending) != 0 {
		t.Fatalf("failed save committed: %+v", f.record())
	}
	if !f.sync() || f.record().badge() != aibadge.InputRequired || f.notices("question") != 1 {
		t.Fatalf("notice not replayed once: %+v questions=%d", f.record(), f.notices("question"))
	}
}

func TestProcessAttentionClearSurvivesSkippedWrites(t *testing.T) {
	f := newProcessAttentionWritesFixture(t)
	f.host.startTurn()
	f.sync()
	f.host.finishTurn()
	f.sync()
	read := f.record().Sequence
	f.host.output(5)
	if f.sync() {
		t.Fatal("output after completion replaced the store")
	}
	// Another process consumes the completion between two synchronizations.
	if err := f.store.clear(f.binding, read); err != nil {
		t.Fatal(err)
	}
	f.host.output(5)
	if f.sync() || f.record().Badge != "" || f.notices("turn-complete") != 1 {
		t.Fatalf("consumed completion returned: %+v", f.record())
	}
	// A question that arrives after the reading fences the older clear.
	f.host.startTurn()
	f.sync()
	read = f.record().Sequence
	f.host.ask("request")
	f.sync()
	if err := f.store.clear(f.binding, read); !errors.Is(err, processhost.ErrStale) {
		t.Fatalf("stale clear: %v", err)
	}
}

func TestProcessAttentionClearWithoutCompletionDoesNotWrite(t *testing.T) {
	f := newProcessAttentionWritesFixture(t)
	f.host.startTurn()
	f.sync()
	if replacedProcessAttention(t, f.store.path, func() {
		if err := f.store.clear(f.binding, f.record().Sequence); err != nil {
			t.Fatal(err)
		}
	}) {
		t.Fatal("clear without a completion replaced the store")
	}
}

// Another writer of the same file, an older build included, rewrites all of it
// with the records it read; neither side loses or repeats a notice.
func TestProcessAttentionAlternatingWritersKeepNotices(t *testing.T) {
	f := newProcessAttentionWritesFixture(t)
	other := f.binding
	other.Pane, other.Generation = "other-pane", "other-generation"
	if err := f.store.activate(other, "claude"); err != nil {
		t.Fatal(err)
	}
	f.host.startTurn()
	f.sync()
	// Few enough events that the file may lag the host throughout.
	for i := range 10 {
		if err := f.store.update(func(records map[string]processAttentionRecord) error {
			r := records[other.Pane]
			r.Sequence = uint64(i + 1)
			records[other.Pane] = r
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		f.host.output(10)
		if f.sync() {
			t.Fatal("output replaced the store after another writer")
		}
	}
	f.host.finishTurn()
	f.sync()
	f.sync()
	if f.notices("stop-failure") != 0 || f.notices("turn-complete") != 1 || attentionRecord(t, f.store, other.Pane).Sequence != 10 {
		t.Fatalf("alternating writers: gap=%d complete=%d", f.notices("stop-failure"), f.notices("turn-complete"))
	}
}

// The read position belongs to one binding's record. A missing record is
// rebuilt from the start of the host's events.
func TestProcessAttentionMissingRecordRebuildsFromStart(t *testing.T) {
	f := newProcessAttentionWritesFixture(t)
	f.host.startTurn()
	f.sync()
	f.host.finishTurn()
	f.sync()
	f.host.output(5)
	f.sync()
	if err := f.store.update(func(records map[string]processAttentionRecord) error {
		delete(records, f.binding.Pane)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !f.sync() || f.record().Badge != aibadge.ResponseComplete || f.record().NoticeSequence == 0 || f.notices("turn-complete") != 1 {
		t.Fatalf("rebuild: %+v", f.record())
	}
}

func TestProcessAttentionNextGenerationReadsItsOwnPosition(t *testing.T) {
	f := newProcessAttentionWritesFixture(t)
	f.host.startTurn()
	f.sync()
	f.host.output(20)
	f.sync()
	previous := f.binding
	f.binding.Generation, f.binding.Operation = "next", "next-operation"
	if err := f.store.activate(f.binding, "claude", previous); err != nil {
		t.Fatal(err)
	}
	f.host = newProcessAttentionRingHost(f.binding)
	f.host.ask("request")
	if !f.sync() || f.record().badge() != aibadge.InputRequired || f.notices("question") != 1 {
		t.Fatalf("next generation: %+v", f.record())
	}
}

// processAttentionGatedHost records where each Events call reads from and
// holds the first call, and with it the writer lock, until released.
type processAttentionGatedHost struct {
	*processAttentionRingHost
	afters           []uint64
	entered, release chan struct{}
}

func (h *processAttentionGatedHost) Events(b processhost.Binding, after uint64) ([]processhost.Event, processhost.Snapshot, error) {
	h.afters = append(h.afters, after)
	if len(h.afters) == 1 {
		close(h.entered)
		<-h.release
	}
	return h.processAttentionRingHost.Events(b, after)
}

func TestProcessAttentionOverlappingSyncsContinueFromEachOther(t *testing.T) {
	for _, tc := range []struct {
		name      string
		happens   func(*processAttentionRingHost)
		questions int
	}{
		{name: "written", happens: func(h *processAttentionRingHost) { h.ask("request") }, questions: 1},
		{name: "skipped", happens: func(h *processAttentionRingHost) { h.output(5) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newProcessAttentionWritesFixture(t)
			f.host.startTurn()
			f.sync()
			f.host.output(5)
			f.sync()
			read := f.host.snap.Sequence
			tc.happens(f.host)
			host := &processAttentionGatedHost{processAttentionRingHost: f.host, entered: make(chan struct{}), release: make(chan struct{})}
			contended := make(chan struct{}, 1)
			f.store.afterContendedLock = func() { contended <- struct{}{} }
			done := make(chan error, 2)
			wait := func(signal <-chan struct{}, what string) {
				t.Helper()
				select {
				case <-signal:
				case <-time.After(10 * time.Second):
					close(host.release)
					t.Fatal(what)
				}
			}
			go func() { done <- f.projection.sync(host, f.binding) }()
			wait(host.entered, "first synchronization did not read the host")
			go func() { done <- f.projection.sync(host, f.binding) }()
			// The second caller reaches the store lock while the first holds it.
			wait(contended, "second synchronization did not contend for the store lock")
			close(host.release)
			for range 2 {
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			}
			if want := []uint64{read, f.host.snap.Sequence}; !slices.Equal(host.afters, want) {
				t.Fatalf("read positions=%v, want %v", host.afters, want)
			}
			if f.notices("question") != tc.questions || f.notices("stop-failure") != 0 {
				t.Fatalf("notices: questions=%d gap=%d", f.notices("question"), f.notices("stop-failure"))
			}
		})
	}
}

// processAttentionOrphanFixture holds one record for each Pane of the Registry
// and one for a Pane the Registry does not have.
func processAttentionOrphanFixture(t *testing.T) (coremetadata.Registry, *processAttentionStore, string, processhost.Binding) {
	t.Helper()
	reg, store, path := processAttentionWiringFixtureMode(t, true)
	pane, _ := reg.Pane("pane-02")
	b := processSchemaBinding(pane.Status.Activation.Process.Binding)
	for _, id := range []string{"pane-01", "pane-gone"} {
		if _, ok := reg.Pane(id); ok != (id == "pane-01") {
			t.Fatalf("fixture Pane %s presence=%v", id, ok)
		}
		if err := store.update(func(records map[string]processAttentionRecord) error {
			records[id] = processAttentionRecord{Binding: processhost.Binding{Pane: id, Host: "host", Generation: "old"}, Provider: "codex", Terminal: true}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	return reg, store, path, b
}

func assertProcessAttentionPanes(t *testing.T, store *processAttentionStore, want ...string) {
	t.Helper()
	records, err := store.read()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != len(want) {
		t.Fatalf("records=%v, want %v", records, want)
	}
	for _, pane := range want {
		if _, ok := records[pane]; !ok {
			t.Fatalf("record %s removed", pane)
		}
	}
}

func TestProcessAttentionActivateRemovesRecordsOfAbsentPanes(t *testing.T) {
	for _, next := range []bool{false, true} {
		_, store, path, b := processAttentionOrphanFixture(t)
		if _, err := intmetadata.NewStore(path).LoadReadOnly(); err != nil {
			t.Fatal(err)
		}
		var ended []processhost.Binding
		if next {
			ended = append(ended, b)
			b.Generation = "next"
		}
		if err := store.activate(b, "codex", ended...); err != nil {
			t.Fatal(err)
		}
		assertProcessAttentionPanes(t, store, "pane-01", "pane-02")
		if replacedProcessAttention(t, store.path, func() {
			if err := store.activate(b, "codex", ended...); err != nil {
				t.Fatal(err)
			}
		}) {
			t.Fatal("repeated activation replaced the store")
		}
	}
}

func TestProcessAttentionActivateKeepsRecordsWithoutASoundRegistry(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spoil func(*testing.T, coremetadata.Registry, string)
	}{
		{"missing", func(t *testing.T, _ coremetadata.Registry, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}},
		{"empty", func(t *testing.T, _ coremetadata.Registry, path string) {
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{"damaged", func(t *testing.T, _ coremetadata.Registry, path string) {
			if err := os.WriteFile(path, []byte(`{"schemaVersion":5,`), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{"older-schema", func(t *testing.T, _ coremetadata.Registry, path string) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			changed := bytes.Replace(raw, []byte(`"schemaVersion":5`), []byte(`"schemaVersion":4`), 1)
			if bytes.Equal(raw, changed) {
				t.Fatal("schema marker not found")
			}
			if err = os.WriteFile(path, changed, 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{"invalid", func(t *testing.T, reg coremetadata.Registry, path string) {
			reg.Panes = append(reg.Panes, reg.Panes[0])
			writeProcessAttentionRegistry(t, path, reg)
			decoded, decided, err := intmetadata.NewStore(path).LoadDegradedReadOnlyDecided()
			if err != nil || !decided || decoded.Validate() == nil {
				t.Fatalf("fixture is not a decodable invalid Registry: decided=%v err=%v", decided, err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg, store, path, b := processAttentionOrphanFixture(t)
			tc.spoil(t, reg, path)
			if err := store.activate(b, "codex"); err != nil {
				t.Fatal(err)
			}
			assertProcessAttentionPanes(t, store, "pane-01", "pane-02", "pane-gone")
		})
	}
}
