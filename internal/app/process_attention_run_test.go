package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/crevissepartners/projmux/internal/core/aibadge"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/processattention"
)

func processAttentionOfRun(t *testing.T, s *processAttentionStore, b processhost.Binding) (processAttentionRecord, bool) {
	t.Helper()
	records, err := s.read()
	if err != nil {
		t.Fatal(err)
	}
	_, r, ok := findProcessAttention(records, b)
	return r, ok
}

// An owner of the run before may still write or clear after the next run
// started, whether or not that run could prove it ended.
func TestProcessAttentionLateWriteAndClearOfAnOlderRunLeaveTheNewRecord(t *testing.T) {
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		for _, proven := range []bool{false, true} {
			name := provider + map[bool]string{true: "/proven", false: "/unproven"}[proven]
			t.Run(name, func(t *testing.T) {
				old := processhost.Binding{Host: "host", Project: "project", Window: "window", Agent: "agent", Pane: "pane", Generation: "old", Operation: "old"}
				store, queue, oldOwner := newProcessAttentionFixture(t, t.TempDir(), old, provider)
				oldHost := newProcessAttentionRingHost(old)
				oldHost.snap.Provider = provider
				oldHost.finishTurn()
				if err := oldOwner.sync(oldHost, old); err != nil {
					t.Fatal(err)
				}
				seen, _ := processAttentionOfRun(t, store, old)

				next := old
				next.Host, next.Generation, next.Operation = "next-host", "next", "next"
				var ended []processhost.Binding
				if proven {
					ended = append(ended, old)
				}
				if err := store.activate(next, provider, ended...); err != nil {
					t.Fatal(err)
				}
				nextHost := newProcessAttentionRingHost(next)
				nextHost.snap.Provider = provider
				nextHost.ask("request")
				if err := (&processAttentionProjection{store: store, queue: queue}).sync(nextHost, next); err != nil {
					t.Fatal(err)
				}
				want := attentionRecord(t, store, next.Pane)
				if want.Binding != next || want.badge() != aibadge.InputRequired {
					t.Fatalf("new run's record: %+v", want)
				}
				unchanged := func(step string) {
					t.Helper()
					if got := attentionRecord(t, store, next.Pane); got.Sequence != want.Sequence || !got.sameMeaning(want) {
						t.Fatalf("%s changed the new record: %+v", step, got)
					}
				}

				err := store.clear(old, seen.Sequence)
				if proven != errors.Is(err, processhost.ErrStale) || (!proven && err != nil) {
					t.Fatal("late clear:", err)
				}
				unchanged("late clear")
				if proven {
					return // Its host is gone and cannot restore a dropped record.
				}
				oldHost.startTurn()
				if err := oldOwner.sync(oldHost, old); err != nil {
					t.Fatal("late write:", err)
				}
				unchanged("late write")
				if r, ok := processAttentionOfRun(t, store, old); !ok || r.Badge != aibadge.InProgress {
					t.Fatalf("older run lost its own record: %+v", r)
				}
			})
		}
	}
}

// earlierBuildUpdate is the whole-file write of a build that keys every record
// by Pane: it keeps what it decodes, and an activation drops each key that is
// not a Pane of the Registry.
func earlierBuildUpdate(t *testing.T, path string, reg coremetadata.Registry, change func(map[string]processattention.Record)) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var records map[string]processattention.Record
	if err = json.Unmarshal(data, &records); err != nil || records == nil {
		t.Fatal("an earlier build reads this file as damaged:", err)
	}
	for key := range records {
		if _, ok := reg.Pane(key); !ok {
			delete(records, key)
		}
	}
	change(records)
	if data, err = json.Marshal(records); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestProcessAttentionSharesTheFileWithAnEarlierBuild(t *testing.T) {
	reg, store, _, older := processAttentionOrphanFixture(t)
	current := older
	current.Host, current.Generation, current.Operation = "current-host", "current", "current"
	if err := store.activate(current, "codex"); err != nil {
		t.Fatal(err)
	}
	// The displaced run stays beside it; the record of an absent Pane does not.
	assertProcessAttentionPanes(t, store, "pane-01", "pane-02", processattention.Keys(older)[1])
	host := newProcessAttentionRingHost(current)
	host.snap.Provider = "codex"
	host.ask("request")
	queue := newProcessAttentionWritesFixture(t).queue
	owner := &processAttentionProjection{store: store, queue: queue}
	if err := owner.sync(host, current); err != nil {
		t.Fatal(err)
	}

	earlierBuildUpdate(t, store.path, reg, func(records map[string]processattention.Record) {
		if r := records[current.Pane]; r.Binding != current || r.Effective() != aibadge.InputRequired {
			t.Fatalf("an earlier build misses the current badge: %+v", r)
		}
		r := records["pane-01"]
		r.Badge = aibadge.ResponseComplete
		records["pane-01"] = r
	})
	if r, ok := processAttentionOfRun(t, store, current); !ok || r.badge() != aibadge.InputRequired {
		t.Fatalf("current badge lost: %+v", r)
	}
	if err := owner.sync(host, current); err != nil {
		t.Fatal(err)
	}
	if r := attentionRecord(t, store, "pane-01"); r.Badge != aibadge.ResponseComplete {
		t.Fatalf("badge of the earlier build lost: %+v", r)
	}

	// The displaced record went with that write. Its owner lost the Registry to
	// the current run, so it cannot write itself back in front of that one.
	oldHost := newProcessAttentionRingHost(older)
	oldHost.snap.Provider = "codex"
	oldHost.ask("older-request")
	superseded := processAttentionSupersededHost{oldHost}
	if err := (&processAttentionProjection{store: store, queue: queue}).sync(superseded, older); !errors.Is(err, processhost.ErrStale) {
		t.Fatal("superseded run restored its record:", err)
	}
	earlierBuildUpdate(t, store.path, reg, func(map[string]processattention.Record) {})
	if r := attentionRecord(t, store, current.Pane); r.Binding != current || r.badge() != aibadge.InputRequired {
		t.Fatalf("current badge lost: %+v", r)
	}
}

// processAttentionSupersededHost is refused by the Registry, as a real host is
// once it names another generation.
type processAttentionSupersededHost struct{ *processAttentionRingHost }

func (processAttentionSupersededHost) ValidateAuthority(context.Context, processhost.Authority) error {
	return processhost.ErrStale
}
