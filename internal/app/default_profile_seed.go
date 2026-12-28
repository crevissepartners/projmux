package app

import (
	"fmt"
	"io"
	"time"

	"github.com/crevissepartners/projmux/internal/core/profile"
)

// seedDefaultProfile creates the Default Agent profile on a first install. It
// runs where an install first reaches projmux: `config apply`, which
// `make install` and `projmux update apply` end in, and `projmux shell`, the
// first command after an npm or go install, which run no projmux command of
// their own. profile.Store.SeedDefault decides, once, whether to write.
//
// It writes at most one line to out and never fails its caller: no other step
// depends on the file. Without an injected home resolver it does nothing, so a
// partially constructed command never falls back to the real home directory.
func seedDefaultProfile(homeDir func() (string, error), lookupEnv func(string) string, out io.Writer) {
	if homeDir == nil || lookupEnv == nil || out == nil {
		return
	}
	paths, err := configPaths(homeDir, lookupEnv)
	created := ""
	if err == nil {
		created, err = profile.NewDefaultStore(paths).SeedDefault(paths.DefaultProfileSeedStateFile(), time.Now())
	}
	switch {
	case err != nil:
		fmt.Fprintln(out, "create default Agent profile: failed ("+err.Error()+")")
	case created != "":
		fmt.Fprintln(out, "created default Agent profile "+created)
	}
}
