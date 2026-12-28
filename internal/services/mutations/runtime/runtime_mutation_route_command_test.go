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

func TestUnregisteredProjectRefusalQuotesTheRoot(t *testing.T) {
	t.Parallel()

	for root, want := range map[string]string{
		"/srv/alpha":         "`projmux create project --root /srv/alpha`",
		"/srv/my work/alpha": "`projmux create project --root '/srv/my work/alpha'`",
	} {
		create := &CreateExecution{Reconciler: &RegistryReconciler{DiscoverRoots: func() ([]string, error) { return []string{root}, nil }}}
		if err := create.UnregisteredProjectRefusal("alpha", nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("root %q: %v, want %s", root, err, want)
		}
	}
}
