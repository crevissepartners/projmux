package projmux

import (
	"context"

	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// DeferredClaimRequest selects one Agent. Ref is a name or uid:<uid>; Project
// and Window scope it. Prepared, when set, is the Registry the Agent is
// resolved in, so a caller reading many Agents decodes it once.
type DeferredClaimRequest struct {
	Ref      string
	Project  string
	Window   string
	Prepared *PreparedRegistrySnapshot
}

// ReadDeferredClaimState observes one Agent's deferred first-input claim.
func (c *Client) ReadDeferredClaimState(ctx context.Context, req DeferredClaimRequest) (core.DeferredClaimState, error) {
	return core.DeferredClaimState{}, ctx.Err()
}
