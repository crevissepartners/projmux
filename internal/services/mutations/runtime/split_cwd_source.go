package runtime

import (
	"path/filepath"
	"strings"

	"github.com/crevissepartners/projmux/internal/integrations/hooks"
)

// SplitCWDSource names where a new split's shell or Agent starts. It is launch
// data only: it never selects the owner Project, Window, anchor, or session.
type SplitCWDSource string

const (
	// SplitCWDFromProject starts every split in the owner Project root. It is
	// the default, and it issues no tmux command of its own.
	SplitCWDFromProject SplitCWDSource = "project"
	// SplitCWDFromPane starts a split in the active Pane's live directory while
	// that directory is inside the owner Project root.
	SplitCWDFromPane SplitCWDSource = "pane"
)

// ParseSplitCWDSource accepts exactly the two closed source names.
func ParseSplitCWDSource(raw string) (SplitCWDSource, bool) {
	switch source := SplitCWDSource(strings.TrimSpace(raw)); source {
	case SplitCWDFromProject, SplitCWDFromPane:
		return source, true
	default:
		return "", false
	}
}

// SplitCWDOrigin names which tier decided a UI split's start source. It is a
// display concern: only the UI surfaces (the Settings row) report it, and the
// CLI has no tier to report.
type SplitCWDOrigin string

const (
	// SplitCWDOriginFlag is an explicit per-call value.
	SplitCWDOriginFlag SplitCWDOrigin = "flag"
	// SplitCWDOriginProject is `[ai] split_cwd_from` in the owner Project
	// root's `.projmux/config.toml`.
	SplitCWDOriginProject SplitCWDOrigin = "project"
	// SplitCWDOriginGlobal is `[ai] split_cwd_from` in the global config.
	SplitCWDOriginGlobal SplitCWDOrigin = "global"
	// SplitCWDOriginDefault is the built-in fallback, `project`.
	SplitCWDOriginDefault SplitCWDOrigin = "default"
)

// SplitCWDResolution is a resolved UI split start source plus the tier that
// decided it.
type SplitCWDResolution struct {
	Source SplitCWDSource
	Origin SplitCWDOrigin
}

// SplitCWDConfig is how the tier chain reads its two config files. A nil
// GlobalPath skips the global tier.
type SplitCWDConfig struct {
	Project    func(path string) (hooks.ProjectConfig, error)
	Global     func(path string) (hooks.ProjectConfig, error)
	GlobalPath func() (string, error)
}

// ResolveSplitCWDSource picks a UI split's start source: an explicit per-call
// value, then `[ai] split_cwd_from` in the owner Project root's
// `.projmux/config.toml`, then the global config, then project. A tier whose
// value is missing, unknown, or unreadable is skipped.
func ResolveSplitCWDSource(flagValue, projectRoot string, config SplitCWDConfig) SplitCWDResolution {
	if source, ok := ParseSplitCWDSource(flagValue); ok {
		return SplitCWDResolution{Source: source, Origin: SplitCWDOriginFlag}
	}
	if root := strings.TrimSpace(projectRoot); root != "" {
		if cfg, err := config.Project(filepath.Join(root, ".projmux", "config.toml")); err == nil {
			if source, ok := ParseSplitCWDSource(cfg.AI.SplitCWDFrom); ok {
				return SplitCWDResolution{Source: source, Origin: SplitCWDOriginProject}
			}
		}
	}
	if config.GlobalPath != nil {
		if path, err := config.GlobalPath(); err == nil {
			if cfg, err := config.Global(path); err == nil {
				if source, ok := ParseSplitCWDSource(cfg.AI.SplitCWDFrom); ok {
					return SplitCWDResolution{Source: source, Origin: SplitCWDOriginGlobal}
				}
			}
		}
	}
	return SplitCWDResolution{Source: SplitCWDFromProject, Origin: SplitCWDOriginDefault}
}
