package runtime

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
)

// An owner built before PauseGoal reads a newer stop as the stop it knows, and
// a stop without the intent keeps the bytes an older client sends.
func TestProcessStopPauseGoalStaysCompatible(t *testing.T) {
	plain, err := json.Marshal(processStopEnvelope{Foreground: &processStopRequest{Action: "stop"}})
	if err != nil || bytes.Contains(plain, []byte("PauseGoal")) {
		t.Fatalf("plain stop: %s %v", plain, err)
	}
	explicit, err := json.Marshal(processStopEnvelope{Foreground: &processStopRequest{Action: "stop", PauseGoal: true}})
	if err != nil {
		t.Fatal(err)
	}
	var older struct {
		Foreground *struct{ Action, Operation, Prompt, Turn string }
	}
	if err := localipc.ReadJSON(bytes.NewReader(explicit), &older); err != nil || older.Foreground == nil || older.Foreground.Action != "stop" {
		t.Fatalf("older owner: %+v %v", older.Foreground, err)
	}
}
