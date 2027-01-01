package usage

import (
	"context"
	"errors"
	"fmt"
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

// A collection that started first and fails last must not remove what a later
// one read meanwhile, nor move last_collect back.
func TestCollectClearRowsKeepsANewerReading(t *testing.T) {
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	store := NewStore(t.TempDir())
	manager := func(at time.Time, collect func(context.Context) ([]Snapshot, error)) *Manager {
		registry := NewRegistry()
		if err := registry.Register(funcAdapter{"sample", collect}); err != nil {
			t.Fatal(err)
		}
		return NewManager(registry, store, func() time.Time { return at })
	}
	later := start.Add(2 * time.Second)
	slow := manager(start, func(ctx context.Context) ([]Snapshot, error) {
		if _, err := manager(later, func(context.Context) ([]Snapshot, error) {
			return []Snapshot{{Model: "sample", Window: WindowWeekly, Pct: 46}}, nil
		}).Collect(ctx); err != nil {
			t.Error(err)
		}
		return nil, ErrClearRows
	})
	if _, err := slow.Collect(context.Background()); !errors.Is(err, ErrClearRows) {
		t.Fatalf("err = %v", err)
	}
	state, err := store.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Snapshots) != 1 || state.Snapshots[0].Pct != 46 || !state.LastCollect["sample"].Equal(later) {
		t.Fatalf("state = %+v", state)
	}
}
