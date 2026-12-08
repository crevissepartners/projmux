package processhost

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestClaudeInitialHostTurnRefusesUntilBoundThenJoins(t *testing.T) {
	ctx := context.Background()
	p := start(t, testHost(t, nil), "normal")
	const initial, joinedOperation = "initial-host-turn", "next-local-operation"
	unbound := authority(p)
	if unbound.Session != "" {
		t.Fatalf("fixture already bound: %+v", unbound)
	}
	// The fixture consumes silent without emitting init. Only the explicit
	// provider frame below releases the bind barrier.
	if err := p.Turn(ctx, unbound, initial, "silent"); err != nil {
		t.Fatal(err)
	}
	before, err := p.Observe(binding())
	if err != nil || before.Session != "" || before.Turn != initial {
		t.Fatalf("unbound initial turn: %+v, %v", before, err)
	}
	if got, err := p.UserInput(ctx, unbound, joinedOperation, "joined-result"); got != (TurnAdmission{}) || !errors.Is(err, ErrBusy) || !errors.Is(err, ErrClaudeTurnNotOpen) {
		t.Fatalf("input before init: %+v, %v", got, err)
	}
	if after, err := p.Observe(binding()); err != nil || after.Sequence != before.Sequence || after.Turn != initial {
		t.Fatalf("busy input changed the stream: %+v, %v", after, err)
	}

	fixtureFrame(t, p, map[string]any{"type": "fixture-provider-turn", "shape": "open"})
	ready := observeUntil(t, p, func(s Snapshot) bool { return s.Session == "session" && turnOpen(p) })
	if ready.Turn != initial {
		t.Fatalf("init changed the host turn: %+v", ready)
	}
	got, err := p.UserInput(ctx, authority(p), joinedOperation, "joined-result")
	if err != nil || got != (TurnAdmission{Joined: true, Turn: initial, Origin: TurnOriginHost}) {
		t.Fatalf("input after init: %+v, %v", got, err)
	}
	// Only receipt of the joined input makes this fixture send a result.
	observeUntil(t, p, func(s Snapshot) bool { return s.Turn == "" && len(eventsOf(p, "turn-result")) == 1 })
	joined := eventsOf(p, "input-joined")
	submitted := eventsOf(p, "turn-submitted")
	results := eventsOf(p, "turn-result")
	if len(joined) != 1 || joined[0].Turn != initial || len(submitted) != 1 || submitted[0].Turn != initial ||
		len(results) != 1 || results[0].Turn != initial || len(eventsOf(p, "provider-turn-started")) != 0 {
		t.Fatalf("join started or completed an extra turn: joined=%+v submitted=%+v results=%+v", joined, submitted, results)
	}
	var receipt struct{ Operation string }
	if err := json.Unmarshal(joined[0].Raw, &receipt); err != nil || receipt.Operation != joinedOperation || receipt.Operation == joined[0].Turn {
		t.Fatalf("local operation not separate from the running turn: %+v, %v", receipt, err)
	}
}
