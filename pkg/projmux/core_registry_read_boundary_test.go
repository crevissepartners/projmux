package projmux

import (
	"errors"
	"reflect"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/resources"
)

func TestRegistryRootSeparatesValidationFromReadFailure(t *testing.T) {
	damaged := mutatedGraphFixture(t, func(r *metadata.Registry) {
		r.Panes[0].Metadata.OwnerRef = &metadata.OwnerRef{Kind: metadata.KindWindow, UID: "window-absent"}
	})
	for _, tc := range []struct {
		name          string
		raw           []byte
		strictCause   error
		degradedCause error
	}{
		{name: "valid", raw: graphFixtureRegistry(t)},
		{name: "dangling owner", raw: damaged, strictCause: metadata.ErrInvalidRegistry},
		{name: "malformed bytes", raw: []byte("{"), strictCause: store.ErrMalformedRegistry, degradedCause: store.ErrMalformedRegistry},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, root := snapshotClient(t, tc.raw)
			// This other client has a valid Registry. Neither an invalid graph
			// nor unreadable bytes may fall back to a different state root.
			other, _ := snapshotClient(t, graphFixtureRegistry(t))
			before := snapshotTree(t, root)
			s := store.NewDefaultStore(client.paths)
			strict, strictErr := s.LoadReadOnly()
			if !errors.Is(strictErr, tc.strictCause) {
				t.Fatalf("strict read = %v, want %v", strictErr, tc.strictCause)
			}
			degraded, degradedErr := s.LoadDegradedReadOnly()
			if !errors.Is(degradedErr, tc.degradedCause) {
				t.Fatalf("degraded read = %v, want %v", degradedErr, tc.degradedCause)
			}
			got, err := client.ReadDegradedRegistrySnapshot(t.Context())
			if tc.degradedCause != nil {
				var refusal *Refusal
				var failure *resources.Failure
				if !errors.As(err, &refusal) || refusal.Code != CodeRegistryUnavailable || !errors.As(err, &failure) || !errors.Is(err, tc.degradedCause) {
					t.Fatalf("loader failure lost its types or cause: %v", err)
				}
			} else {
				if err != nil || got.Degraded != (tc.strictCause != nil) || got.Snapshot.APIVersion != "projmux.io/v1alpha1" || got.Snapshot.SchemaVersion != 5 {
					t.Fatalf("wrong envelope or validation verdict: %+v / %v", got, err)
				}
				if len(got.Snapshot.Panes) != 2 || len(degraded.Panes) != 2 {
					t.Fatalf("degraded read lost rows: SDK=%d internal=%d", len(got.Snapshot.Panes), len(degraded.Panes))
				}
				if tc.strictCause != nil {
					if got.Reason != strictErr.Error() {
						t.Fatalf("validation reason %q, strict refusal %q", got.Reason, strictErr)
					}
					found := false
					for _, row := range got.Snapshot.Panes {
						if row.Metadata.UID == "pane-01" && row.Metadata.OwnerRef != nil && row.Metadata.OwnerRef.UID == "window-absent" {
							found = true
						}
					}
					if !found {
						t.Fatal("degraded snapshot repaired or hid the dangling owner")
					}
				} else if got.Reason != "" || !reflect.DeepEqual(strict, degraded) {
					t.Fatal("valid strict and degraded reads differed")
				}
			}
			ok, err := other.ReadDegradedRegistrySnapshot(t.Context())
			if err != nil || ok.Degraded || len(ok.Snapshot.Panes) != 2 {
				t.Fatalf("other state root affected: %+v / %v", ok, err)
			}
			if after := snapshotTree(t, root); !reflect.DeepEqual(after, before) {
				t.Fatal("a Registry read changed its state tree")
			}
		})
	}
}
