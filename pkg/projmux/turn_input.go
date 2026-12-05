package projmux

import (
	runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// CodeTurnInputTooLarge refuses a turn input that does not fit the control
// frame of a process Agent's owner host.
const CodeTurnInputTooLarge Code = runtime.ProcessTurnInputTooLarge

// CheckTurnInput reports whether text fits the control frame of one turn input
// to the process Agent agentUID as the handle records it. action is "start",
// "steer" or "deliver". The frame is the one StartTurn, SteerTurn, DeliverTurn
// and `projmux agent turn` send, routing fields and JSON escaping included, and
// it is measured with the encoder that sends it.
//
// It judges size only and reads no file: nil does not mean that the Agent, its
// provider or its state admits the turn. A blank text, empty or whitespace
// only, is not refused here, while a send refuses it with
// CodeTurnInvalidInput. An input over the limit is a
// CodeTurnInputTooLarge refusal, an unknown action CodeTurnInvalidInput, an
// unknown Agent CodeResourceNotFound, an Agent without a current process
// activation CodeTurnStale, and a handle that was not prepared
// CodePreparedSnapshotInvalid.
func (p *PreparedRegistrySnapshot) CheckTurnInput(agentUID, action, text string) error {
	if !p.valid() {
		return &Refusal{Code: CodePreparedSnapshotInvalid, message: "CheckTurnInput requires a prepared Registry snapshot"}
	}
	agent, found := p.registry.Agent(agentUID)
	if !found {
		return &Refusal{Code: CodeResourceNotFound, message: "no Agent with uid " + agentUID}
	}
	return turnRefusal(runtime.CheckProcessTurnInput(p.registry, *agent, action, text), core.TurnResult{AgentUID: agentUID})
}

// CheckNewAgentTurnInput reports whether text would fit the control frame of a
// first turn start to a process Agent that does not exist yet. It applies the
// CheckTurnInput rule with the widest binding a create makes and the longest
// session id a host accepts, so a text it admits fits that first input of any
// Agent created afterwards.
//
// It does not judge the create: CreateAgent and `projmux create agent` write
// their first message to the provider without this frame and accept longer
// ones, within the provider frame limit. It reads nothing and judges size only,
// so a blank text is not refused here. A text over the limit is a
// CodeTurnInputTooLarge refusal.
func CheckNewAgentTurnInput(text string) error {
	return turnRefusal(runtime.CheckNewProcessAgentTurnInput(text), core.TurnResult{})
}
