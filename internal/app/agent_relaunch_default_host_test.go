package app

import (
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

func relaunchDefaultHostFixture(t *testing.T, kind coremetadata.RuntimeKind, host config.AgentHost) (*agentCommand, coremetadata.Registry, coremetadata.Agent, string) {
	t.Helper()
	reg, _, paneUID := processInventoryFixture(t)
	pane, _ := reg.Pane(paneUID)
	pane.Spec.Runtime.Kind = kind
	agent, _ := reg.Agent(pane.Metadata.OwnerUID())
	command := New().agent
	home, state := t.TempDir(), t.TempDir()
	command.store.stateDir = func() (string, error) { return state, nil }
	command.loadRegistry = func() (coremetadata.Registry, error) { return reg, nil }
	command.rebind.create.homeDir = func() (string, error) { return home, nil }
	command.rebind.create.lookupEnv = func(string) string { return "" }
	paths, err := savedSettingsPaths(command.rebind.create.homeDir, command.rebind.create.lookupEnv)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		if err := config.SaveAgentDefaultHostFile(paths.AgentDefaultHostFile(), host); err != nil {
			t.Fatal(err)
		}
	}
	return command, reg, agent.Clone(), paths.AgentDefaultHostFile()
}

// Only a process Agent relaunched without --detach or --host follows config
// agent-host=process.
func TestRelaunchDetachesByDefault(t *testing.T) {
	for _, host := range []config.AgentHost{"", config.AgentHostTmux, config.AgentHostProcess} {
		for _, kind := range []coremetadata.RuntimeKind{coremetadata.RuntimeTmux, coremetadata.RuntimeProcess} {
			command, reg, agent, _ := relaunchDefaultHostFixture(t, kind, host)
			for _, flags := range [][]string{nil, {"--yes", "--dry-run"}, {"--detach"}, {"--detach=false"}, {"--host", "process"}, {"--host", "tmux"}} {
				request, err := parseAgentRelaunchArgs(append([]string{"uid:" + agent.Metadata.UID}, flags...), io.Discard)
				if err != nil {
					t.Fatal(err)
				}
				lifetimeGiven := request.detachSet || request.host != ""
				want := host == config.AgentHostProcess && kind == coremetadata.RuntimeProcess && !lifetimeGiven
				got, err := command.relaunchDetachesByDefault(reg, agent, request)
				if err != nil || got != want {
					t.Errorf("default=%q pane=%q %v: detach=%v err=%v, want %v", host, kind, flags, got, err, want)
				}
			}
		}
	}
}

// A default that cannot be read refuses before anything changes, and an
// explicit choice never reads it.
func TestRelaunchRefusesUnreadableDefaultHost(t *testing.T) {
	command, reg, agent, path := relaunchDefaultHostFixture(t, coremetadata.RuntimeProcess, config.AgentHostProcess)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	before := reg.Clone()
	err := command.runRelaunch([]string{"uid:" + agent.Metadata.UID, "--yes"}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "read agent default host file") || !strings.Contains(err.Error(), "nothing was changed") || !reflect.DeepEqual(reg, before) {
		t.Fatalf("err=%v", err)
	}
	if detach, err := command.relaunchDetachesByDefault(reg, agent, agentRelaunchRequest{detachSet: true}); err != nil || detach {
		t.Fatal(detach, err)
	}
}
