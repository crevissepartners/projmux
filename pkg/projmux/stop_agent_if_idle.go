package projmux

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const (
	// CodeStopAgentNotIdle means the Agent had work and was not stopped. The
	// result's Blockers name it.
	CodeStopAgentNotIdle Code = "stop-agent-not-idle"
	// CodeStopAgentIfIdleUnsupported means the Agent's owner cannot stop it only
	// while idle, and it was not stopped: an Antigravity or Grok owner, or one built
	// before this request, which a relaunch replaces.
	CodeStopAgentIfIdleUnsupported Code = "stop-agent-if-idle-unsupported"
)

// StopAgentIfIdle is StopAgent for an Agent that is idle. The Agent's owner
// judges that and stops its provider in one step: a turn that began before is
// seen and keeps the Agent running, and one sent after is refused, so none is
// cut. A turn the provider opens by itself counts once the provider reports it.
//
// An Agent that is not idle is a CodeStopAgentNotIdle refusal, with the result's
// Blockers, and nothing was changed. Idle is what SleepBlockers of `projmux
// describe agent` judges, however recently the Agent worked. A sleeping Agent,
// or one waiting for its first input, is idle unless input for it waits. An
// owner that does not know the request refuses it with
// CodeStopAgentIfIdleUnsupported; it is never sent an unconditional stop.
// Everything else is as in StopAgent, the uncertain outcomes included.
func (c *Client) StopAgentIfIdle(ctx context.Context, req core.StopAgentIfIdleRequest) (core.StopAgentIfIdleResult, error) {
	var result core.StopAgentIfIdleResult
	if err := ctx.Err(); err != nil {
		return result, err
	}
	condition := &mutationruntime.ProcessIdleStop{}
	for _, kind := range req.Accept {
		if !slices.Contains(processhost.AcceptableBlockers, string(kind)) {
			return result, &Refusal{Code: CodeRuntimeRequestInvalid, Field: "StopAgentIfIdleRequest.Accept", message: fmt.Sprintf("StopAgentIfIdleRequest.Accept takes only cron and settings, not %q", kind)}
		}
		condition.Accept = append(condition.Accept, string(kind))
	}
	var err error
	result.StopAgentResult, err = c.stopAgent(ctx, core.StopAgentRequest{Ref: req.Ref, Project: req.Project, Window: req.Window, Binding: req.Binding}, "StopAgentIfIdleRequest", condition)
	var notIdle *processhost.NotIdleError
	switch {
	case errors.As(err, &notIdle):
		for _, blocker := range notIdle.Report.Blockers {
			result.Blockers = append(result.Blockers, core.AgentIdleBlocker{Kind: core.AgentIdleBlockerKind(blocker.Kind), Count: blocker.Count})
		}
		result.BlockerReason = notIdle.Report.Reason
		err = &Refusal{Code: CodeStopAgentNotIdle, AgentUID: result.AgentUID, message: notIdle.Error(), cause: err}
	case errors.Is(err, mutationruntime.ErrProcessStopUnsupported):
		err = &Refusal{Code: CodeStopAgentIfIdleUnsupported, AgentUID: result.AgentUID, message: err.Error(), cause: err}
	}
	return result, err
}
