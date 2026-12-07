package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
)

func TestProcessHostObservationCarriesCompaction(t *testing.T) {
	started := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, compaction := range []*processhost.Compaction{nil, {StartedAt: started}} {
		view := newProcessHostObservation(processhost.Binding{}, coremetadata.ProcessIdentity{}, coremetadata.ProcessIdentity{}, processhost.Snapshot{Compaction: compaction}, nil)
		encoded, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		var read runtimeservice.ProcessHostObservation
		if err := json.Unmarshal(encoded, &read); err != nil {
			t.Fatal(err)
		}
		if compaction == nil {
			if read.Compaction != nil || strings.Contains(string(encoded), "Compaction") {
				t.Fatalf("idle answer: %s", encoded)
			}
			continue
		}
		if read.Compaction == nil || !read.Compaction.StartedAt.Equal(started) {
			t.Fatalf("compacting answer: %s", encoded)
		}
	}
}
