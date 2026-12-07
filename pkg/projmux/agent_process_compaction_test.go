package projmux

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
)

func TestPublicProcessSnapshotCompaction(t *testing.T) {
	for _, tc := range []struct{ name, answer, want string }{
		{"compacting", `{"Provider":"claude","State":"ready","Compaction":{"startedAt":"2026-01-02T03:04:05Z"}}`, `"compaction":{"startedAt":"2026-01-02T03:04:05Z"}`},
		// The same answer an owner built before the field sends.
		{"not compacting or older owner", `{"Provider":"claude","State":"ready"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var view runtimeservice.ProcessHostObservation
			if err := json.Unmarshal([]byte(tc.answer), &view); err != nil {
				t.Fatal(err)
			}
			snapshot := agentProcessRead{}.snapshot(view, 0)
			encoded, err := json.Marshal(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if snapshot.Compaction != nil || strings.Contains(string(encoded), "compaction") {
					t.Fatalf("snapshot: %s", encoded)
				}
				return
			}
			if snapshot.Compaction == nil || !snapshot.Compaction.StartedAt.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) || !strings.Contains(string(encoded), tc.want) {
				t.Fatalf("snapshot: %s", encoded)
			}
			snapshot.Compaction.StartedAt = time.Time{}
			if view.Compaction.StartedAt.IsZero() {
				t.Fatal("Compaction shares the owner's value")
			}
		})
	}
}
