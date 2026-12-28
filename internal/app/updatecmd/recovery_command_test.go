package updatecmd

import "testing"

func TestUpdateApplyRecoveryCommandQuotesTheSocketName(t *testing.T) {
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
		want := "projmux config apply --socket " + word
		if got := updateApplyRecoveryCommand(name); got != want {
			t.Errorf("socket %q: %q, want %q", name, got, want)
		}
	}
}
