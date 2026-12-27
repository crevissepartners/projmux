package app

import (
	"strconv"
	"testing"
	"time"
)

// TEMPORARY, never merged: repeat the claude peer order scenario until the job
// time limit is near, to collect the step that refuses a handoff.
func TestDetachedProcessPeerOrderRepeatTemporary(t *testing.T) {
	deadline, bounded := t.Deadline()
	if !bounded {
		t.Skip("no test time limit")
	}
	runs, failed := 0, 0
	for runs < 400 && time.Until(deadline) > 45*time.Second {
		runs++
		if !t.Run(strconv.Itoa(runs), func(t *testing.T) { peerOrderScenario(t, "claude") }) {
			failed++
		}
		t.Logf("PEER_ORDER_REPEAT runs=%d failed=%d", runs, failed)
	}
}
