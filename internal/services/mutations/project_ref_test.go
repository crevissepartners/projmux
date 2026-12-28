package mutations

import (
	"errors"
	"strings"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

func TestUnclaimedRootRefusalQuotesTheRoot(t *testing.T) {
	t.Parallel()

	load := func() (coremetadata.Registry, error) { return coremetadata.Registry{}, nil }
	usage := func(text string) error { return errors.New(text) }
	same := func(err error) error { return err }
	for root, word := range map[string]string{
		"/srv/alpha":   "/srv/alpha",
		"/srv/my work": "'/srv/my work'",
	} {
		_, err := ResolveProjectRef(load, "describe project", root, usage, same)
		if err == nil || !strings.HasSuffix(err.Error(), "`projmux create project --root "+word+"`") {
			t.Errorf("root %q: %v", root, err)
		}
	}
}
