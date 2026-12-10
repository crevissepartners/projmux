package app

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// App.Run also runs pre-dispatch hook migration. Keep those reads inside
// scratch paths while the actual command uses the in-memory runtime seams.
func isolateCallerContextCLI(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("PROJMUX_STATE_DIR", filepath.Join(root, "state"))
	t.Setenv("PROJMUX_CWD", "")
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	t.Setenv(internalClaudeDialogueProfileEnv, "")
}

func setControlCallerFixtureAgentOffline(t *testing.T, store *fakeResourceStore) {
	t.Helper()
	agent, ok := store.registry.Agent("agt-home")
	if !ok {
		t.Fatal("missing ControlSession-owned Agent fixture")
	}
	agent.Status.Phase = coremetadata.PhaseOffline
	agent.Status.PaneRef = ""
	markPaneMissingRuntime(t, &store.registry, "pan-home-agent")
	if err := store.registry.Validate(); err != nil {
		t.Fatalf("invalid offline Agent fixture: %v", err)
	}
}

func TestCLIResumeExactAgentRequiresOwningProject(t *testing.T) {
	isolateCallerContextCLI(t)
	for _, tc := range []struct {
		name string
		uid  string
	}{
		{"control-session", "agt-home"},
		{"project", "agt-beta-codex"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeResourceStore(t)
			addControlReadRoot(t, store)
			setControlCallerFixtureAgentOffline(t, store)
			setFixtureSessionRef(t, store, tc.uid, resumeFixtureRef(resourceFixtureClock))
			tmux := newFakeTmux()
			agent, launcher, _, _ := newTestAgentResumeCommand(t, store, tmux)
			if tc.name == "project" {
				enablePinnedNativeResumeFixture(t, agent, store, tc.uid, launcher)
			}
			app := &App{
				agent:                  agent,
				lookupEnv:              func(string) string { return "" },
				questionOutboxRecovery: func([]string) {}, // No background owner in the fixture.
			}
			before := store.registry.Clone()
			stdout, stderr, err := runRoute(t, app, "agent", "resume", "uid:"+tc.uid)
			if tc.name == "control-session" {
				const want = "agent resume: window/home has no owning Project in the registry"
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("ControlSession resume: err=%v, want %q", err, want)
				}
				if stdout != "" || store.transactions != 0 || store.writes != 0 ||
					!reflect.DeepEqual(store.registry, before) || len(splitWindowCalls(tmux)) != 0 ||
					len(launcher.plans) != 0 || len(launcher.bound) != 0 {
					t.Fatalf("refused resume had effects: stdout=%q transactions=%d writes=%d registry changed=%t splits=%d plans=%d binds=%d",
						stdout, store.transactions, store.writes, !reflect.DeepEqual(store.registry, before),
						len(splitWindowCalls(tmux)), len(launcher.plans), len(launcher.bound))
				}
				return
			}
			if err != nil || stdout != "agent/codex resumed\n" {
				t.Fatalf("Project resume: stdout=%q stderr=%q err=%v", stdout, stderr, err)
			}
			resumed, ok := store.registry.Agent(tc.uid)
			if !ok || resumed.Status.Phase != coremetadata.PhaseRunning || store.transactions != 1 || store.writes != 1 {
				t.Fatalf("Project resume did not rebind the exact Agent: agent=%+v transactions=%d writes=%d", resumed, store.transactions, store.writes)
			}
			assertOnlyResumeLaunches(t, tmux, resumeFixtureConversation, 1)
		})
	}
}
