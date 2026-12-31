package app

import (
	"context"
	"errors"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// errAgyPeerOutcome is a write that failed after it may have reached agy. It is
// neither busy nor stale, so its message is never sent again.
var errAgyPeerOutcome = errors.New("agy peer message write outcome is unknown")

// receive delivers one stored peer message to this owner's ACP session. The
// store record, not the request, says who sent it and what it says.
func (o *agyOwner) receive(ctx context.Context, auth processhost.Authority, messageRef string) (codexProcessReceipt, error) {
	if messageRef == "" {
		return codexProcessReceipt{}, processhost.ErrStale
	}
	return o.messages.receiveInto(ctx, processPeerInbox{adapter: "antigravity-inbox", holdsBusy: true,
		target: o.messageRoute, source: o.messageSource,
		deliver: func(ctx context.Context, operation, content string, validate func(context.Context) error) (string, error) {
			if err := validate(ctx); err != nil {
				return "", err
			}
			d, err := o.handle.DeliverPeer(ctx, auth, operation, content)
			switch {
			case err != nil && d.WriteAttempted:
				return "", errAgyPeerOutcome
			case processhost.Unjudged(err):
				return "", processhost.ErrNotJudged
			case errors.Is(err, processhost.ErrClosed):
				return "", processhost.ErrStale
			case err != nil:
				return "", err
			case d.Mode == processhost.UserTurnSteer:
				return "host-turn-steered", nil
			}
			return "host-turn-accepted", nil
		}}, messageRef)
}

func (o *agyOwner) messageRoute(ctx context.Context, end coremessage.Route) (coremessage.Route, error) {
	if o.binding.Pane != end.PaneUID || o.binding.Generation != end.ActivationGeneration {
		return coremessage.Route{}, processhost.ErrStale
	}
	reg, err := intmetadata.NewStore(o.path).LoadDegradedReadOnlyReused()
	if err != nil {
		return coremessage.Route{}, err
	}
	var failed error
	route, reason := coremetadata.ResolveProcessAntigravityRoute(reg, o.binding.Agent, func(e coremetadata.AntigravityProcessRouteEvidence, b coremetadata.ProcessBinding) bool {
		if e.Process != o.child || e.HostProcess != o.host || b != metadataProcessBinding(o.binding) {
			return false
		}
		failed = o.handle.ValidateAuthority(ctx, processhost.Authority{Binding: o.binding, Session: e.SessionID, Connection: e.Connection})
		return failed == nil
	})
	if reason != "" {
		if processhost.Unjudged(failed) {
			return coremessage.Route{}, processhost.ErrNotJudged
		}
		return coremessage.Route{}, processhost.ErrStale
	}
	return publicMessageRoute(route), nil
}

func (o *agyOwner) messageSource(ctx context.Context, end coremessage.Route) (coremessage.Route, error) {
	if end.AgentUID == o.binding.Agent {
		// An Agent's own notice: this owner is the source's owner too.
		return o.messageRoute(ctx, end)
	}
	reg, err := intmetadata.NewStore(o.path).LoadDegradedReadOnly()
	if err != nil {
		return coremessage.Route{}, err
	}
	if messageRouteReplaced(reg, end) {
		return coremessage.Route{}, processhost.ErrStale
	}
	route, err := resolveCodexPeerSourceRoute(ctx, o.path, reg, end.AgentUID)
	if err != nil {
		return coremessage.Route{}, err
	}
	return publicMessageRoute(route), nil
}
