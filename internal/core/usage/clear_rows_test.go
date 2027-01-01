package usage

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

type funcAdapter struct {
	name    string
	collect func(context.Context) ([]Snapshot, error)
}

func (a funcAdapter) Name() string                                    { return a.name }
func (a funcAdapter) Collect(ctx context.Context) ([]Snapshot, error) { return a.collect(ctx) }

// An error that wraps ErrClearRows removes only its own adapter's saved rows
// and adds nothing to the history; every other failure keeps the saved rows.
func TestCollectClearRowsDropsOnlyThatModel(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	store := NewStore(t.TempDir())
	if err := store.SaveState(State{Snapshots: []Snapshot{
		{Model: "cleared", Window: WindowWeekly, Pct: 10, UpdatedAt: now},
		{Model: "kept", Window: WindowWeekly, Pct: 20, UpdatedAt: now},
		{Model: "fresh", Window: WindowWeekly, Pct: 30, UpdatedAt: now},
	}}); err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry()
	for _, a := range []funcAdapter{
		{"cleared", func(context.Context) ([]Snapshot, error) { return nil, fmt.Errorf("unread: %w", ErrClearRows) }},
		{"kept", func(context.Context) ([]Snapshot, error) { return nil, errors.New("busy") }},
		{"fresh", func(context.Context) ([]Snapshot, error) {
			return []Snapshot{{Model: "fresh", Window: WindowWeekly, Pct: 31}}, nil
		}},
	} {
		if err := registry.Register(a); err != nil {
			t.Fatal(err)
		}
	}
	_, err := NewManager(registry, store, func() time.Time { return now }).Collect(context.Background())
	if failed := AdapterErrors(err); len(failed) != 2 || failed[0].Model != "cleared" || failed[1].Model != "kept" {
		t.Fatalf("failures = %v", err)
	}
	state, err := store.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, row := range state.Snapshots {
		got[row.Model] = row.Pct
	}
	if len(got) != 2 || got["kept"] != 20 || got["fresh"] != 31 {
		t.Fatalf("saved rows = %v", got)
	}
	points, err := store.ReadHistory(HistoryFilter{Now: now})
	if err != nil || len(points) != 1 || points[0].Provider != "fresh" {
		t.Fatalf("history = %+v, %v", points, err)
	}
}

// Adapters are walked at the same time, so a slow one does not use up the
// caller's deadline before the next one starts.
func TestCollectWalksAdaptersTogether(t *testing.T) {
	registry := NewRegistry()
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	for _, name := range []string{"first", "second"} {
		if err := registry.Register(funcAdapter{name, func(ctx context.Context) ([]Snapshot, error) {
			started <- struct{}{}
			select {
			case <-release:
				return []Snapshot{{Model: name, Window: WindowWeekly, Pct: 1}}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go func() {
		<-started
		<-started
		close(release)
	}()
	rows, err := NewManager(registry, NewStore(t.TempDir()), nil).Collect(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
}

// A collection that started first and ends last must not change what a later
// one saved meanwhile, whether that one read rows or removed them, nor move
// last_collect back.
func TestCollectKeepsTheLaterCollection(t *testing.T) {
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	later := start.Add(2 * time.Second)
	type answer struct {
		pct float64
		err error
	}
	for name, test := range map[string]struct {
		early, late answer
		want        []float64
	}{
		"early failure, late reading":      {answer{err: ErrClearRows}, answer{pct: 46}, []float64{46}},
		"early reading, late failure":      {answer{pct: 45}, answer{err: ErrClearRows}, nil},
		"early reading, late reading":      {answer{pct: 45}, answer{pct: 60}, []float64{60}},
		"early reading, late kept failure": {answer{pct: 45}, answer{err: errors.New("busy")}, []float64{45}},
	} {
		t.Run(name, func(t *testing.T) {
			store := NewStore(t.TempDir())
			clock := start
			collect := func(a answer, during func()) error {
				registry := NewRegistry()
				if err := registry.Register(funcAdapter{"sample", func(context.Context) ([]Snapshot, error) {
					during()
					if a.err != nil {
						return nil, a.err
					}
					return []Snapshot{{Model: "sample", Window: WindowWeekly, Pct: a.pct}}, nil
				}}); err != nil {
					t.Fatal(err)
				}
				_, err := NewManager(registry, store, func() time.Time { return clock }).Collect(context.Background())
				return err
			}
			err := collect(test.early, func() {
				clock = later
				if err := collect(test.late, func() {}); !errors.Is(err, test.late.err) {
					t.Errorf("late err = %v", err)
				}
			})
			if !errors.Is(err, test.early.err) {
				t.Fatalf("early err = %v", err)
			}
			state, err := store.LoadState()
			if err != nil {
				t.Fatal(err)
			}
			var got []float64
			for _, row := range state.Snapshots {
				got = append(got, row.Pct)
			}
			if !slices.Equal(got, test.want) || !state.LastCollect["sample"].Equal(later) {
				t.Fatalf("rows = %v, want %v; last_collect = %v", got, test.want, state.LastCollect)
			}
		})
	}
}

// After the clock is set back, the saved times are in the future. They must
// not hold back a new reading.
func TestCollectIgnoresFutureRowsFrom(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	store := NewStore(t.TempDir())
	future := map[string]time.Time{"sample": now.Add(24 * time.Hour)}
	if err := store.SaveState(State{LastCollect: future, RowsFrom: future}); err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry()
	if err := registry.Register(funcAdapter{"sample", func(context.Context) ([]Snapshot, error) {
		return []Snapshot{{Model: "sample", Window: WindowWeekly, Pct: 5}}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	rows, err := NewManager(registry, store, func() time.Time { return now }).Collect(context.Background())
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	state, err := store.LoadState()
	if err != nil || !state.LastCollect["sample"].Equal(now) || !state.RowsFrom["sample"].Equal(now) {
		t.Fatalf("state = %+v, %v", state, err)
	}
}
