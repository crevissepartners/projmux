package settings

import (
	"context"
	"errors"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
)

// A stored off must not be shown as the default when the file cannot be located.
func TestAgentIdleSleepWithoutConfigPathsReadsOff(t *testing.T) {
	s := Service{Paths: func() (config.Paths, error) { return config.Paths{}, errors.New("no home directory") }}
	got, err := s.Get(context.Background(), "agent-idle-sleep")
	if err != nil || got.SleepAfter != config.AgentIdleSleepOffWord {
		t.Fatalf("got %+v, %v", got, err)
	}
}
