package usage

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// TestHistoryRestartKeepsMinuteDedupAndFilteredReadback requires a Store opened
// anew on the same directory, as a restarted writer opens it, to keep the
// one-sample-per-series-per-minute rule, to keep rows stored before a refused
// batch, and to answer filtered reads from them. The rule holds without the
// derived series index.
func TestHistoryRestartKeepsMinuteDedupAndFilteredReadback(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	batch := func(at time.Time, value float64) []MetricPoint {
		return []MetricPoint{
			{Name: "agent.live.count", Provider: "claude", Value: value, ObservedAt: at},
			{Name: "agent.live.count", Provider: "codex", Value: value, ObservedAt: at},
			{Name: "usage.percent", Provider: "codex", Window: "weekly", Bucket: "codex", Value: value, ObservedAt: at},
		}
	}
	appendAt := func(store *Store, at time.Time, value float64) {
		t.Helper()
		if err := store.AppendHistory(batch(at, value), at); err != nil {
			t.Fatal(err)
		}
	}
	read := func(filter HistoryFilter) []MetricPoint {
		t.Helper()
		// A fresh Store: nothing is answered from the writer's memory.
		points, err := NewStore(dir).ReadHistory(filter)
		if err != nil {
			t.Fatal(err)
		}
		return points
	}
	end := start.Add(3 * time.Minute)
	all := HistoryFilter{Now: end}

	first := NewStore(dir)
	appendAt(first, start, 1)
	appendAt(first, start.Add(20*time.Second), 2)
	if got := read(all); len(got) != 3 {
		t.Fatalf("rows within one minute: %+v", got)
	}

	appendAt(NewStore(dir), start.Add(time.Minute), 3)
	refused := batch(start.Add(2*time.Minute), 4)
	refused[2].Value = math.NaN()
	if err := NewStore(dir).AppendHistory(refused, start.Add(2*time.Minute)); err == nil {
		t.Fatal("a batch with an invalid point was accepted")
	}
	if got := read(all); len(got) != 6 {
		t.Fatalf("rows after a refused batch: %+v", got)
	}

	appendAt(NewStore(dir), start.Add(2*time.Minute), 5)
	saved := read(all)
	if len(saved) != 9 {
		t.Fatalf("rows after the next tick: %+v", saved)
	}
	appendAt(NewStore(dir), start.Add(2*time.Minute+30*time.Second), 6)
	if got := read(all); !reflect.DeepEqual(got, saved) {
		t.Fatalf("a restart inside the minute changed rows: %+v", got)
	}
	if err := os.Remove(filepath.Join(dir, historyIndexName)); err != nil {
		t.Fatal(err)
	}
	appendAt(NewStore(dir), start.Add(2*time.Minute+45*time.Second), 7)
	if got := read(all); !reflect.DeepEqual(got, saved) {
		t.Fatalf("a restart without the index changed rows: %+v", got)
	}

	for _, test := range []struct {
		name   string
		filter HistoryFilter
		values []float64
	}{
		{"provider", HistoryFilter{Provider: "codex"}, []float64{1, 1, 3, 3, 5, 5}},
		{"window", HistoryFilter{Window: "weekly"}, []float64{1, 3, 5}},
		{"metric", HistoryFilter{Metric: "agent.live.count"}, []float64{1, 1, 3, 3, 5, 5}},
		{"no-match", HistoryFilter{Provider: "claude", Metric: "usage.percent"}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.filter.Now = end
			var values []float64
			for _, point := range read(test.filter) {
				values = append(values, point.Value)
			}
			if !reflect.DeepEqual(values, test.values) {
				t.Fatalf("values %v, want %v", values, test.values)
			}
		})
	}
}
