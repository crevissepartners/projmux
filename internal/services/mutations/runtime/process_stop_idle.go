package runtime

import (
	"path/filepath"
	"time"

	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// ProcessIdleStop is the condition of a stop that must not cut any work. Accept
// names blockers, of processhost.AcceptableBlockers, that do not keep the Agent.
type ProcessIdleStop struct{ Accept []string }

// processIdleStoreWait bounds the wait for the message store under the guard.
const processIdleStoreWait = 500 * time.Millisecond

// claimIdle refuses to end a waiting claim that has input to wake for. The
// caller holds the claim guard, under which input is recorded and a wake begins.
func (s *ProcessAgentStopper) claimIdle(uid string, record DeferredClaimRecord) error {
	store := messagestore.NewBoundedWaitStore(filepath.Dir(filepath.Dir(s.RegistryPath))).WithLockWait(processIdleStoreWait)
	waiting, err := store.Unsettled(uid, time.Now())
	var input *DeferredUserInput
	if err == nil {
		input, err = ReadDeferredInput(s.RegistryPath, uid)
	}
	if err != nil {
		return &processhost.NotIdleError{Report: processhost.IdleReport{Blockers: []processhost.SleepBlocker{{Kind: processhost.BlockerUnknown, Count: 1}}, Reason: processhost.IdleReasonMessages}}
	}
	if input != nil && input.Phase != "settled" && input.Nonce == record.Nonce {
		waiting++
	}
	if waiting == 0 && record.Inflight != "" {
		waiting = 1
	}
	if waiting == 0 {
		return nil
	}
	return &processhost.NotIdleError{Report: processhost.IdleReport{Blockers: []processhost.SleepBlocker{{Kind: processhost.BlockerMessage, Count: waiting}}}}
}
