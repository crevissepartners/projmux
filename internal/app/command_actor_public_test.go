package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// The public read names the Agent the CLI records as the actor of its own
// stops, resumes and relaunches, for the same process in the same place. Both sides use their
// production sources: this test process, its real parents, and a `tmux` program
// that answers the one query about the ambient Pane.
func TestReadCommandActorEqualsCLIActor(t *testing.T) {
	const socket, serverPID = "/tmp/projmux-actor-test/s", "4321"
	parent, _, err := localipc.Process(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	type fixture struct {
		reg        coremetadata.Registry
		agent      string
		pane       string
		runtimeID  string
		tmuxAnswer []string
	}
	// inPane is a tmux Agent whose Pane process is panePID.
	inPane := func(t *testing.T, panePID int) fixture {
		fx := newCreatorFixture(t)
		return fixture{reg: fx.store.registry.Clone(), agent: fx.creatorAgent, pane: fx.creatorPane, runtimeID: fx.creatorID,
			tmuxAnswer: []string{socket, serverPID, fx.creatorID, fmt.Sprint(panePID), fx.creatorPane}}
	}
	// underProcess is a process Agent whose provider process is child.
	underProcess := func(t *testing.T, child coremetadata.ProcessIdentity) fixture {
		_, reg, _ := processCreatorFixture(t)
		pane := &reg.Panes[len(reg.Panes)-1]
		pane.Status.Activation.Process.Child = child
		pane.Status.ProcessSession.ResumeState = coremetadata.ProcessResumeUnknown
		return fixture{reg: reg, agent: pane.Metadata.OwnerUID(), pane: pane.Metadata.UID}
	}
	reused := parent
	reused.Start = "another-birth"
	for _, tc := range []struct {
		name  string
		build func(*testing.T) fixture
		env   func(fixture) map[string]string
		named bool
		basis string
	}{
		{name: "in the Agent's tmux Pane", named: true, basis: projmux.CommandActorPaneChain,
			build: func(t *testing.T) fixture { return inPane(t, os.Getppid()) }},
		{name: "below a process Agent", named: true, basis: projmux.CommandActorProcessChain,
			build: func(t *testing.T) fixture { return underProcess(t, parent) }},
		{name: "not an Agent", basis: projmux.CommandActorNoAgentAncestor,
			build: func(t *testing.T) fixture {
				return underProcess(t, coremetadata.ProcessIdentity{PID: 1 << 30, OwnerUID: parent.OwnerUID, Start: "elsewhere"})
			}},
		{name: "outside the Pane whose environment it carries", basis: creatorSkipNotPaneDescendant,
			build: func(t *testing.T) fixture { return inPane(t, 1<<30) }},
		{name: "another Pane at that id", basis: creatorSkipAnchorPaneMismatch,
			build: func(t *testing.T) fixture {
				f := inPane(t, os.Getppid())
				f.tmuxAnswer[4] = "pane-other"
				return f
			}},
		{name: "another server", basis: creatorSkipServerMismatch,
			build: func(t *testing.T) fixture {
				f := inPane(t, os.Getppid())
				f.tmuxAnswer[1] = "1"
				return f
			}},
		{name: "no server answers", basis: creatorSkipAnchorQueryFailed,
			build: func(t *testing.T) fixture {
				f := inPane(t, os.Getppid())
				f.tmuxAnswer = nil
				return f
			}},
		{name: "a reused provider pid", basis: string(coremetadata.ProcessChainSkipIdentityMismatch),
			build: func(t *testing.T) fixture { return underProcess(t, reused) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.build(t)
			root := t.TempDir()
			state, bin, calls := filepath.Join(root, "state"), filepath.Join(root, "bin"), filepath.Join(root, "calls")
			raw, err := json.Marshal(f.reg)
			if err != nil {
				t.Fatal(err)
			}
			answer := filepath.Join(root, "answer")
			if err := os.WriteFile(answer, []byte(strings.Join(f.tmuxAnswer, tmuxRowSep)+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			script := "#!/bin/sh\nprintf '%s ' \"$1\" \"$2\" \"$4\" >>'" + calls + "'\nexec /bin/cat '" + answer + "'\n"
			if f.tmuxAnswer == nil {
				script = "#!/bin/sh\nexit 1\n"
			}
			for path, data := range map[string][]byte{store.PathFor(state): raw, filepath.Join(bin, "tmux"): []byte(script)} {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", bin+":/usr/bin:/bin")
			t.Setenv("TMUX", "")
			t.Setenv("TMUX_PANE", "")
			if f.runtimeID != "" {
				t.Setenv("TMUX", socket+","+serverPID+",0")
				t.Setenv("TMUX_PANE", f.runtimeID)
			}
			// Options.SocketPath is another server: the caller's Pane is not there.
			client, err := projmux.NewClient(projmux.Options{ConfigDir: filepath.Join(root, "config"), StateDir: state, SocketPath: filepath.Join(root, "other.sock")})
			if err != nil {
				t.Fatal(err)
			}
			got, err := client.ReadCommandActor(t.Context(), projmux.CommandActorRequest{PID: os.Getpid(), LookupEnv: os.Getenv})
			if err != nil {
				t.Fatal(err)
			}
			loaded, err := store.NewStore(store.PathFor(state)).LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			cli := (&agentCommand{}).observeLifecycleActor(&loaded)
			if got != (core.RecordActor{AgentUID: cli.AgentUID, PaneUID: cli.PaneUID, Basis: cli.Basis}) {
				t.Fatalf("SDK %+v, CLI %+v", got, cli)
			}
			want := core.RecordActor{Basis: tc.basis}
			if tc.named {
				want.AgentUID, want.PaneUID = f.agent, f.pane
			}
			if got != want {
				t.Fatalf("actor = %+v, want %+v", got, want)
			}
			if asked, _ := os.ReadFile(calls); f.tmuxAnswer != nil && string(asked) != strings.Repeat("-S "+socket+" display-message ", 2) {
				t.Fatalf("tmux was asked %q", asked)
			}
			if after, err := os.ReadFile(store.PathFor(state)); err != nil || string(after) != string(raw) {
				t.Fatalf("the read changed the Registry: %v", err)
			}
		})
	}
}
