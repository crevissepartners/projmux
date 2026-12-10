package app

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

func TestCLIDeletePlanAndChildReceiptText(t *testing.T) {
	reg := resourceFixtureRegistry(t)
	socket, err := resolveDeleteTarget("delete window", deleteSocketFlags{socket: "projmux"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                 string
		flags                resourceQueryFlags
		windows              windowLiveDeletePlan
		panes                paneLiveDeletePlan
		target               string
		dry, commit, receipt string
	}{
		{
			name:  "last live window",
			flags: resourceQueryFlags{kind: metadata.KindWindow, windows: repeatedFlag{"uid:win-alpha-main"}},
			windows: windowLiveDeletePlan{Targets: []windowLiveDeleteTarget{{
				UID: "win-alpha-main", WindowID: "@4", SessionID: "$2", SessionName: "alpha", RootKind: metadata.KindProject, RootUID: "prj-alpha", EndsSession: true,
			}}},
			target: "window/main uid=win-alpha-main owner=project/alpha\n" +
				"  cascade agent/codex uid=agt-alpha-codex\n  cascade pane/codex-pane uid=pan-alpha-codex\n" +
				"  cascade pane/zsh uid=pan-alpha-zsh\n  cascade pane/log uid=pan-alpha-log\n",
			dry: "  live would kill tmux window @4 session=alpha session-id=$2 socket=-L/projmux\n" +
				"  live cascade would end Project session alpha because its last live Window is deleted\n",
			commit: "  live killed tmux window @4 session=alpha session-id=$2 socket=-L/projmux\n" +
				"  live cascade ended Project session alpha because its last live Window is deleted\n",
			receipt: "runtime=stopped focus=unchanged projects=0 windows=1 panes=3 agents=1\n",
		},
		{
			name:    "no live window",
			flags:   resourceQueryFlags{kind: metadata.KindWindow, windows: repeatedFlag{"uid:win-alpha-review"}},
			target:  "window/review uid=win-alpha-review owner=project/alpha\n  cascade pane/review-zsh uid=pan-alpha-review\n",
			dry:     "  registry-only would delete this Window; no tmux Window would be killed on socket=-L/projmux\n",
			commit:  "  registry-only deleted this Window; no tmux Window was killed on socket=-L/projmux\n",
			receipt: "runtime=unchanged focus=unchanged projects=0 windows=1 panes=1 agents=0\n",
		},
		{
			name:  "replacement shell",
			flags: resourceQueryFlags{kind: metadata.KindPane, panes: repeatedFlag{"uid:pan-alpha-codex"}},
			panes: paneLiveDeletePlan{Targets: []paneLiveDeleteTarget{{
				ResourceUID: "pan-alpha-codex", PaneUID: "pan-alpha-codex", PaneID: "%7", WindowUID: "win-alpha-main",
				WindowID: "@4", SessionID: "$2", SessionName: "alpha", EndsWindow: true,
			}}},
			target: "pane/codex-pane uid=pan-alpha-codex owner=project/alpha window/main agent/codex\n",
			dry: "  live would kill tmux pane %7 pane-uid=pan-alpha-codex window=@4 session=alpha session-id=$2 socket=-L/projmux\n" +
				"  live lifecycle would create a replacement shell in Window @4 before its last prior Pane is deleted; Window uid=win-alpha-main and name are preserved\n",
			commit: "  live killed tmux pane %7 pane-uid=pan-alpha-codex window=@4 session=alpha session-id=$2 socket=-L/projmux\n" +
				"  live lifecycle created a replacement shell in Window @4 before its last prior Pane is deleted; Window uid=win-alpha-main and name are preserved\n",
			receipt: "runtime=stopped focus=unchanged projects=0 windows=0 panes=1 agents=0\n",
		},
		{
			name:  "registry only agent",
			flags: resourceQueryFlags{kind: metadata.KindAgent, agents: []string{"uid:agt-beta-codex"}},
			panes: paneLiveDeletePlan{RegistryOnly: []runtime.PaneRegistryOnlyDeleteTarget{{
				ResourceUID: "agt-beta-codex", Kind: "Agent", Evidence: "offline", WindowUID: "win-beta-main", RootKind: metadata.KindProject, RootUID: "prj-beta",
			}}},
			target:  "agent/codex uid=agt-beta-codex owner=project/beta window/main\n",
			dry:     "  registry-only would delete this Agent; no tmux Pane would be killed on socket=-L/projmux evidence=offline owner-window=win-beta-main root=project/prj-beta preserving owner and siblings\n",
			commit:  "  registry-only deleted this Agent; no tmux Pane was killed on socket=-L/projmux evidence=offline owner-window=win-beta-main root=project/prj-beta preserving owner and siblings\n",
			receipt: "runtime=unchanged focus=unchanged projects=0 windows=0 panes=0 agents=1\n",
		},
		{
			name:  "agent with live pane",
			flags: resourceQueryFlags{kind: metadata.KindAgent, agents: []string{"uid:agt-alpha-codex"}},
			panes: paneLiveDeletePlan{Targets: []paneLiveDeleteTarget{{
				ResourceUID: "agt-alpha-codex", PaneUID: "pan-alpha-codex", PaneID: "%7", WindowUID: "win-alpha-main",
				WindowID: "@4", SessionID: "$2", SessionName: "alpha",
			}}},
			target:  "agent/codex uid=agt-alpha-codex owner=project/alpha window/main\n  cascade pane/codex-pane uid=pan-alpha-codex\n",
			dry:     "  live would kill tmux pane %7 pane-uid=pan-alpha-codex window=@4 session=alpha session-id=$2 socket=-L/projmux\n",
			commit:  "  live killed tmux pane %7 pane-uid=pan-alpha-codex window=@4 session=alpha session-id=$2 socket=-L/projmux\n",
			receipt: "runtime=stopped focus=unchanged projects=0 windows=0 panes=1 agents=1\n",
		},
	} {
		for _, dry := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/dry=%t", tc.name, dry), func(t *testing.T) {
				kind := strings.ToLower(string(tc.flags.kind))
				resolved, err := tc.flags.resolve(selector.VerbDelete, false, reg)
				if err != nil {
					t.Fatal(err)
				}
				plan := buildDeletePlan(reg, tc.flags.kind, resolved)
				// The preview suite owns graph order. Here the same rows are
				// part of a byte-for-byte transcript, together with live text.
				n := strings.Count(tc.target, "  cascade ")
				noun := "resources"
				if n == 1 {
					noun = "resource"
				}
				verb, body := "would delete", tc.dry+"dry-run: nothing was deleted\n"
				if !dry {
					verb, body = "deleting", tc.commit
				}
				want := fmt.Sprintf("delete %s: %s 1 %s and %d descendant %s\n", kind, verb, kind, n, noun) + tc.target + body
				var got bytes.Buffer
				if err := writeDeletePlan(&got, "delete "+kind, plan, tc.windows, tc.panes, socket, dry, false); err != nil {
					t.Fatal(err)
				}
				if !dry {
					r := childDeleteReceipt(tc.flags.kind, plan, tc.windows, tc.panes, false)
					if err := r.WriteHuman(&got); err != nil {
						t.Fatal(err)
					}
					want += "receipt operation=delete." + kind + " identity=removed address=released topology=removed desired-state=removed " + tc.receipt
				}
				if got.String() != want {
					t.Fatalf("delete transcript:\n%s\nwant:\n%s", got.String(), want)
				}
			})
		}
	}
}

func TestCLIProtectedDeleteRefusalText(t *testing.T) {
	const want = `agent-protected: Agent "codex" uid=agt-alpha-codex is protected; remove protection with: projmux label agent uid:agt-alpha-codex projmux.io/protected-`
	for _, args := range [][]string{
		{"agent", "uid:agt-alpha-codex", "--socket", "projmux", "--yes"},
		{"window", "uid:win-alpha-main", "--project", "uid:prj-alpha", "--socket", "projmux", "--yes"},
	} {
		t.Run(args[0], func(t *testing.T) {
			store := newFakeResourceStore(t)
			a, _ := store.registry.Agent("agt-alpha-codex")
			a.Metadata.Labels[metadata.LabelProtected] = "true"
			stdout, _, err := runRoute(t, newTestDeleteCommand(store, false, false, nil), args...)
			if err == nil || err.Error() != want || stdout != "" {
				t.Fatalf("protected delete: stdout=%q err=%v; want empty stdout and %q", stdout, err, want)
			}
		})
	}
}
