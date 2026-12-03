package projmux

import (
	"context"

	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// ResolveSplitCWDSource resolves where a UI split starts.
func (c *Client) ResolveSplitCWDSource(ctx context.Context, req core.SplitCWDSourceRequest) (core.SplitCWDResolution, error) {
	return core.SplitCWDResolution{}, ctx.Err()
}
