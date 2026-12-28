package runtime

import (
	"strings"
	"testing"
)

func TestMissingMarkerRecoveryQuotesTheSocketName(t *testing.T) {
	t.Parallel()

	for name, word := range map[string]string{
		"projmux":  "projmux",
		"work-2":   "work-2",
		"=work":    "'=work'",
		"my work":  "'my work'",
		"a;b":      "'a;b'",
		"$HOME":    "'$HOME'",
		"it's":     `'it'\''s'`,
		"a&&b|c*d": "'a&&b|c*d'",
	} {
		want := "recovery: run `projmux config apply --socket " + word + "`, then retry"
		if got := MissingRuntimeMutationMarker(name).Error(); !strings.HasSuffix(got, want) {
			t.Errorf("socket %q: %q does not end in %q", name, got, want)
		}
	}
}
