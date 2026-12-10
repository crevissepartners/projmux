package app

import (
	"reflect"
	"strings"
	"testing"

	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/tmuxopts"
)

func TestRenameWithoutActiveTargetRequiresExplicitSelector(t *testing.T) {
	t.Parallel()
	if newRenameCommand().activeTarget == nil {
		t.Fatal("CLI active target lookup missing")
	}
	for _, kind := range []string{"project", "window", "pane", "agent"} {
		t.Run(kind, func(t *testing.T) {
			store := newFakeResourceStore(t)
			before := store.registry.Clone()
			active := insideTmux("pan-alpha-zsh", "win-alpha-main")
			cmd := newTestRenameCommandWithActiveTarget(store, active)
			cmd.withoutActiveTarget()
			stdout, _, err := runRoute(t, cmd, kind, "--name", "renamed")
			if err == nil || !IsUsageError(err) || stdout != "" {
				t.Fatalf("empty selector = stdout %q err %v", stdout, err)
			}
			if active.calls != 0 || store.writes != 0 || !reflect.DeepEqual(store.registry, before) {
				t.Fatalf("refusal consulted ambient target or wrote: calls=%d writes=%d", active.calls, store.writes)
			}
		})
	}
}

func TestRenameWithoutActiveTargetUsesExactUIDAcrossManagedRoots(t *testing.T) {
	isolateCallerContextCLI(t)
	for _, row := range []struct{ kind, uid string }{
		{"window", "win-home"}, {"pane", "pan-home-shell"}, {"agent", "agt-home"},
	} {
		t.Run(row.kind, func(t *testing.T) {
			store := newFakeResourceStore(t)
			addControlReadRoot(t, store)
			app, tmux, paneLookups := callerContextRenameApp(store, true)
			args := []string{"rename", row.kind, "uid:" + row.uid, "--name", "renamed"}
			before := store.registry.Clone()
			stdout, _, err := runRoute(t, app, args...)
			if stdout != "" || !IsUsageError(err) || !strings.Contains(err.Error(), "matched no ") ||
				*paneLookups == 0 || len(tmux.calls) == 0 || store.transactions != 0 ||
				store.writes != 0 || !reflect.DeepEqual(store.registry, before) {
				t.Fatalf("active context did not narrow the exact target: stdout=%q err=%v pane lookups=%d tmux=%v transactions=%d writes=%d",
					stdout, err, *paneLookups, tmux.calls, store.transactions, store.writes)
			}

			*paneLookups, tmux.calls = 0, nil
			app.rename.withoutActiveTarget()
			stdout, _, err = runRoute(t, app, args...)
			if err != nil || !strings.Contains(stdout, "receipt operation=rename."+row.kind) {
				t.Fatalf("exact UID = stdout %q err %v", stdout, err)
			}
			_, meta, ok := resourceFor(store.registry, resourceKindTokens[row.kind], row.uid)
			if !ok || meta.Name != "renamed" || *paneLookups != 0 || len(tmux.calls) != 0 || store.writes != 1 {
				t.Fatalf("rename = meta %+v pane lookups=%d tmux=%v writes=%d", meta, *paneLookups, tmux.calls, store.writes)
			}
		})
	}
}

func TestCLIRenameControlOwnedAgentHonorsProjectCallerScope(t *testing.T) {
	isolateCallerContextCLI(t)
	args := []string{"rename", "agent", "uid:agt-home", "--name", "renamed", "--window", "uid:win-home"}
	store := newFakeResourceStore(t)
	addControlReadRoot(t, store)
	setControlCallerFixtureAgentOffline(t, store)

	inside, tmux, paneLookups := callerContextRenameApp(store, true)
	before := store.registry.Clone()
	stdout, _, err := runRoute(t, inside, args...)
	if !IsUsageError(err) || !strings.Contains(err.Error(), "agent uid:agt-home matched no agents") {
		t.Fatalf("rename inside a Project Pane: err=%v, want Agent no-match usage", err)
	}
	if stdout != "" || *paneLookups == 0 || len(tmux.calls) == 0 || store.transactions != 0 ||
		store.writes != 0 || !reflect.DeepEqual(store.registry, before) {
		t.Fatalf("inside refusal: stdout=%q pane lookups=%d tmux=%v transactions=%d writes=%d registry changed=%t",
			stdout, *paneLookups, tmux.calls, store.transactions, store.writes, !reflect.DeepEqual(store.registry, before))
	}

	outside, tmux, _ := callerContextRenameApp(store, false)
	if _, stderr, err := runRoute(t, outside, args...); err != nil {
		t.Fatalf("same rename outside tmux: stderr=%q err=%v", stderr, err)
	}
	agent, ok := store.registry.Agent("agt-home")
	if !ok || agent.Metadata.Name != "renamed" || agent.Metadata.OwnerUID() != "win-home" || len(tmux.calls) != 0 {
		t.Fatalf("outside rename readback: agent=%+v tmux=%v", agent, tmux.calls)
	}
}

func callerContextRenameApp(store *fakeResourceStore, inside bool) (*App, *activeTargetTmuxRunner, *int) {
	const paneID = "%46"
	env := map[string]string{}
	if inside {
		env["TMUX"] = "/fixture/tmux.sock,123,0"
		env["TMUX_PANE"] = paneID
	}
	tmux := &activeTargetTmuxRunner{replies: map[string]string{
		"display-message -p -t " + paneID + " -F #{" + tmuxopts.WindowUID + "}": "win-alpha-main",
		"display-message -p -t " + paneID + " -F #{" + tmuxopts.PaneUID + "}":   "pan-alpha-zsh",
	}}
	paneLookups := 0
	lookup := func(key string) string {
		if key == "TMUX_PANE" {
			paneLookups++
		}
		return env[key]
	}
	cmd := newTestRenameCommandWithActiveTarget(store, outsideTmux())
	cmd.activeTarget = tmuxActiveTargetLookup(lookup, intmetadata.NewMirror(tmux))
	return &App{rename: cmd, lookupEnv: lookup}, tmux, &paneLookups
}

func TestRenameWithoutActiveTargetPreservesExplicitScopeRefusals(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"agent", "uid:missing", "--name", "renamed"},
		{"agent", "uid:agt-home", "--project", "uid:prj-alpha", "--name", "renamed"},
		{"agent", "codex", "--name", "renamed"},
	} {
		t.Run(args[1]+args[2], func(t *testing.T) {
			store := newFakeResourceStore(t)
			addControlReadRoot(t, store)
			before := store.registry.Clone()
			active := insideTmux("pan-alpha-zsh", "win-alpha-main")
			cmd := newTestRenameCommandWithActiveTarget(store, active)
			cmd.withoutActiveTarget()
			stdout, _, err := runRoute(t, cmd, args...)
			if err == nil || !IsUsageError(err) || stdout != "" {
				t.Fatalf("explicit refusal = stdout %q err %v", stdout, err)
			}
			if active.calls != 0 || store.writes != 0 || !reflect.DeepEqual(store.registry, before) {
				t.Fatalf("refusal consulted ambient target or wrote: calls=%d writes=%d", active.calls, store.writes)
			}
		})
	}
}
