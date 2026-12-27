package config

import (
	"os"
	"path/filepath"
	"strings"
)

// ExperimentalClaudeIdleHelperFileName opts in to the experimental idle helper.
// It is its own file because an older projmux refuses a whole config.toml for
// one section it does not know, and never looks at a file it does not know.
const ExperimentalClaudeIdleHelperFileName = "experimental-claude-idle-helper"

func (p Paths) ExperimentalClaudeIdleHelperFile() string {
	return filepath.Join(p.ConfigDir, ExperimentalClaudeIdleHelperFileName)
}

// ExperimentalClaudeIdleHelperEnabled reports whether the file at path says
// `on`. Anything else, a file that cannot be read included, is off.
func ExperimentalClaudeIdleHelperEnabled(path string) bool {
	// #nosec G304 -- path is the resolved projmux configuration file supplied by the caller.
	content, err := os.ReadFile(path)
	return err == nil && strings.EqualFold(strings.TrimSpace(string(content)), "on")
}
