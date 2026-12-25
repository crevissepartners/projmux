package app

import (
	"os"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// A process Agent's own creations are process-hosted whatever the saved default
// is; an explicit --host and every other caller keep their rules.
func TestCreateHostFollowsAProcessAgentCaller(t *testing.T) {
	for _, test := range []struct {
		name, saved, host string
		unrelated         bool
		operator          string
		wantHost          string
		wantDetach        bool
	}{
		{name: "process caller over a tmux default", saved: "tmux", wantHost: "process", wantDetach: true},
		{name: "process caller with --host tmux", saved: "tmux", host: "tmux", wantHost: "tmux"},
		{name: "person or tmux Agent, tmux default", saved: "tmux", unrelated: true, wantHost: "tmux"},
		{name: "person or tmux Agent, process default", saved: "process", unrelated: true, wantHost: "process", wantDetach: true},
		{name: "operator client", saved: "tmux", operator: "ui", wantHost: "tmux"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, reg, child := processCreatorFixture(t)
			home := t.TempDir()
			c.homeDir = func() (string, error) { return home, nil }
			paths, err := savedSettingsPaths(c.homeDir, c.lookupEnv)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.MkdirAll(paths.ConfigDir, 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(paths.AgentDefaultHostFile(), []byte(test.saved+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			c.store.load = func() (coremetadata.Registry, error) { return reg, nil }
			if test.unrelated {
				c.processCreatorAncestors = func() ([]coremetadata.ProcessIdentity, error) {
					return []coremetadata.ProcessIdentity{{PID: 90001, OwnerUID: child.OwnerUID, Start: "shell"}}, nil
				}
			}
			if test.operator != "" {
				if err = c.recordOperatorCreator(test.operator); err != nil {
					t.Fatal(err)
				}
			}
			flags := resourceCreateFlags{host: test.host, hostSet: test.host != ""}
			if flags.host == "" {
				flags.host = string(config.AgentHostTmux)
			}
			if err = c.resolveNewAgentHost(canonicalCreateAgent, &flags); err != nil {
				t.Fatal(err)
			}
			if flags.host != test.wantHost || flags.detach != test.wantDetach {
				t.Fatalf("host %q detach %t, want %q %t", flags.host, flags.detach, test.wantHost, test.wantDetach)
			}
		})
	}
}
