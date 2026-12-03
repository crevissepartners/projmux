package projmux

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/crevissepartners/projmux/internal/integrations/hooks"
	"github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// ResolveSplitCWDSource resolves where a UI split starts, as the command's UI
// split intents and the Settings row do: req.From, then `[ai] split_cwd_from`
// in `<ProjectRoot>/.projmux/config.toml`, then the global config of the paths
// NewClient captured, then project. A missing, unknown or unreadable value
// skips its tier, so no config content is an error. A Client without a resolved
// config directory skips the global tier. Reading the global config applies the
// command's permission repair to it; no content is written. A non-blank
// relative ProjectRoot is refused with CodeRuntimeRequestInvalid.
func (c *Client) ResolveSplitCWDSource(ctx context.Context, req core.SplitCWDSourceRequest) (core.SplitCWDResolution, error) {
	if err := ctx.Err(); err != nil {
		return core.SplitCWDResolution{}, err
	}
	if strings.TrimSpace(req.ProjectRoot) != "" && !filepath.IsAbs(req.ProjectRoot) {
		return core.SplitCWDResolution{}, &Refusal{Code: CodeRuntimeRequestInvalid, message: fmt.Sprintf("SplitCWDSourceRequest.ProjectRoot must be absolute, got %q", req.ProjectRoot)}
	}
	config := runtime.SplitCWDConfig{Project: hooks.LoadProjectConfigFile, Global: hooks.LoadGlobalConfig}
	if c.paths.ConfigDir != "" {
		config.GlobalPath = func() (string, error) { return c.paths.GlobalConfigFile(), nil }
	}
	resolved := runtime.ResolveSplitCWDSource(req.From, req.ProjectRoot, config)
	return core.SplitCWDResolution{Source: core.SplitCWDSource(resolved.Source), Origin: core.SplitCWDOrigin(resolved.Origin)}, nil
}
