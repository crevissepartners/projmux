package projmux

import "github.com/crevissepartners/projmux/internal/core/profile"

// These are profile not-applied reasons in launch results, not error codes.
const (
	// ProfileNotAppliedCodexCommandRulesUnsupported is reported for profile
	// allow or deny rules that a Codex launch did not apply.
	ProfileNotAppliedCodexCommandRulesUnsupported = profile.NotAppliedCodexCommandRulesUnsupported
	// ProfileNotAppliedProviderOptionUnsupported is reported for profile model
	// or effort settings that the selected provider did not support.
	ProfileNotAppliedProviderOptionUnsupported = profile.NotAppliedProviderOptionUnsupported
)
