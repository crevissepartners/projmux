package projmux_test

import (
	"testing"

	"github.com/crevissepartners/projmux/internal/core/profile"
	"github.com/crevissepartners/projmux/pkg/projmux"
)

func TestProfileNotAppliedReasons(t *testing.T) {
	for _, tt := range []struct {
		public   string
		internal string
		want     string
	}{
		{projmux.ProfileNotAppliedCodexCommandRulesUnsupported, profile.NotAppliedCodexCommandRulesUnsupported, "codex-command-rules-unsupported"},
		{projmux.ProfileNotAppliedProviderOptionUnsupported, profile.NotAppliedProviderOptionUnsupported, "provider-option-unsupported"},
	} {
		if tt.public != tt.want || tt.internal != tt.want {
			t.Errorf("not-applied reason = %q (public), %q (internal); want %q", tt.public, tt.internal, tt.want)
		}
	}
}
