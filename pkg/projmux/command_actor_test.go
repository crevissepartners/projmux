package projmux

import (
	"context"
	"errors"
	"testing"

	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// What names no Agent is a Basis; only an unreadable Registry and an ended
// context are errors. The judgment itself is pinned equal to the CLI's by
// TestReadCommandActorEqualsCLIActor.
func TestReadCommandActorWithoutEvidence(t *testing.T) {
	client, _ := snapshotClient(t, graphFixtureRegistry(t))
	// A pid that cannot be read, and no environment at all.
	got, err := client.ReadCommandActor(t.Context(), CommandActorRequest{})
	if err != nil || got != (core.RecordActor{Basis: string(ProcessChainSkipUnobservable)}) {
		t.Fatalf("actor = %+v, %v", got, err)
	}

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := client.ReadCommandActor(canceled, CommandActorRequest{}); !errors.Is(err, context.Canceled) || got != (core.RecordActor{}) {
		t.Fatalf("canceled read = %+v, %v", got, err)
	}

	damaged, _ := snapshotClient(t, []byte("{"))
	var refusal *Refusal
	if got, err := damaged.ReadCommandActor(t.Context(), CommandActorRequest{}); !errors.As(err, &refusal) || refusal.Code != CodeRegistryUnavailable || got != (core.RecordActor{}) {
		t.Fatalf("damaged Registry = %+v, %v", got, err)
	}
}
