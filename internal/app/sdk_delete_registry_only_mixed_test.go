package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/internal/integrations/tmuxopts"
	"github.com/crevissepartners/projmux/internal/services/mutations"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/testutil/liveguard"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const registryOnlyMixedAgent = "agt-alpha-codex"

// registryOnlyMixedRegistry gives the tmux Agent of deleteSDKFixture a second,
// process Pane and leaves it Offline with no paneRef and MissingRuntime on both
// Panes. No product path writes that condition on a process Pane; the Registry
// still validates it, and the CLI deletes such an Agent from the Registry only.
func registryOnlyMixedRegistry(t *testing.T) (metadata.Registry, string) {
	t.Helper()
	reg, _ := deleteSDKFixture(t)
	m := store.DefaultMutator()
	agent, _ := reg.Agent(registryOnlyMixedAgent)
	agent.Status.Phase, agent.Status.PaneRef = metadata.PhaseOffline, ""
	pane, err := m.AttachAgentPane(&reg, registryOnlyMixedAgent, metadata.BootstrapPane{CWD: "/srv/alpha"}, "op-mixed")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ReserveProcessBinding(&reg, metadata.ProcessBinding{HostInstanceID: "host-mixed", ProjectUID: "prj-alpha",
		WindowUID: "win-alpha-main", AgentUID: registryOnlyMixedAgent, PaneUID: pane.Metadata.UID,
		Generation: "gen-mixed", OperationID: "op-mixed"}); err != nil {
		t.Fatal(err)
	}
	agent, _ = reg.Agent(registryOnlyMixedAgent)
	agent.Status.Phase, agent.Status.PaneRef = metadata.PhaseOffline, ""
	for _, uid := range []string{"pan-alpha-codex", pane.Metadata.UID} {
		p, _ := reg.Pane(uid)
		p.Status.Conditions = []metadata.Condition{{Type: metadata.ConditionMissingRuntime, Status: metadata.ConditionTrue,
			Reason: metadata.ReasonRuntimeUnbound, FirstObservedAt: resourceFixtureClock, LastTransitionAt: resourceFixtureClock}}
	}
	if err := reg.Validate(); err != nil {
		t.Fatal(err)
	}
	return reg, pane.Metadata.UID
}

// recordedDeleteTmux puts a tmux on PATH that answers the reads a delete
// preflight makes and fails everything else, so no tmux server is contacted. It
// answers as an app server whose inventory is one Pane per mirror, each carrying
// that mirror as its Pane uid. It returns the socket path and a check that nothing but reads ran.
func recordedDeleteTmux(t *testing.T, mirrors ...string) (string, func()) {
	t.Helper()
	dir := t.TempDir()
	record, rows := filepath.Join(dir, "calls"), filepath.Join(dir, "rows")
	var inventory strings.Builder
	for i, mirror := range mirrors {
		window, project := "", ""
		if mirror != "" {
			window, project = "win-alpha-main", "prj-alpha"
		}
		row := []string{"$0", "alpha", "@0", "%" + strconv.Itoa(i), project, window, mirror}
		inventory.WriteString(strings.Join(row, mutationruntime.TmuxRowSep) + "\n")
	}
	if err := os.WriteFile(rows, []byte(inventory.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	// The client is run as "-S <socket> -u <command>". One invocation may join
	// several commands with a ";" argument; the format or option name is each
	// command's last argument.
	script := `#!/bin/sh
socket=
while [ $# -gt 0 ]; do
	case "$1" in
	-S) socket=$2; shift 2 ;;
	-u) shift ;;
	*) break ;;
	esac
done
[ -n "$socket" ] || exit 1
while [ $# -gt 0 ]; do
	command=$1
	printf '%s\n' "$command" >>'` + record + `'
	last=
	while [ $# -gt 0 ] && [ "$1" != ';' ]; do last=$1; shift; done
	[ $# -gt 0 ] && shift
	case "$command" in
	display-message)
		case "$last" in
		'#{socket_path}') printf '%s\n' "$socket" ;;
		'#{pid}') echo 4242 ;;
		*) printf '%s\n' "$last" ;;
		esac ;;
	show-options)
		case "$last" in
		'` + tmuxopts.AppGlobal + `') echo 1 ;;
		'` + runtimeMutationSocketNameOption + `') echo projmux ;;
		esac ;;
	list-panes) cat '` + rows + `' ;;
	*) exit 1 ;;
	esac
done
`
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, key := range []string{"TMUX", "TMUX_PANE", runtimeMutationAnchorPaneEnv} {
		t.Setenv(key, "")
	}
	return filepath.Join(dir, "s"), func() {
		t.Helper()
		data, err := os.ReadFile(record)
		if err != nil {
			t.Fatal(err)
		}
		for call := range strings.FieldsSeq(string(data)) {
			if call != "display-message" && call != "show-options" && call != "list-panes" {
				t.Fatalf("tmux ran %q", call)
			}
		}
	}
}

// An Offline or Failed Agent with no paneRef whose tmux and process Panes all
// carry MissingRuntime is deleted from the Registry only, by exact uid: the SDK
// plans and leaves what the CLI does. Every other mixed shape stays refused: with
// the CLI's own text where the shared preflight refuses it, and with the SDK's
// own where the preflight plans a live kill that the CLI would carry out.
func TestDeleteRegistryOnlyMixedAgentSDKCLIParity(t *testing.T) {
	liveguard.RequireActive(t)
	t.Setenv("HOME", t.TempDir())

	for _, phase := range []metadata.AgentPhase{metadata.PhaseOffline, metadata.PhaseFailed} {
		t.Run(string(phase), func(t *testing.T) {
			reg, processPane := registryOnlyMixedRegistry(t)
			agent, _ := reg.Agent(registryOnlyMixedAgent)
			agent.Status.Phase = phase
			socket, readOnly := recordedDeleteTmux(t, "")
			req := core.DeleteRequest{Kind: core.KindAgent, Ref: "uid:" + registryOnlyMixedAgent, SocketPath: socket}
			flags := resourceQueryFlags{kind: metadata.KindAgent, agents: []string{req.Ref}}
			resolution, err := flags.resolve(selector.VerbDelete, false, reg)
			if err != nil {
				t.Fatal(err)
			}
			plan := buildDeletePlan(reg, metadata.KindAgent, resolution)
			plan.ExactUID = true
			target, err := mutationruntime.ResolveDeleteTarget("delete agent", "", socket, nil)
			if err != nil {
				t.Fatal(err)
			}
			cliRuntime := &tmuxPaneDeleteRuntime{TmuxPaneDeleteRuntime: mutationruntime.TmuxPaneDeleteRuntime{Runner: tmux.ExecRunner{}, Getenv: func(string) string { return "" }}}
			cliRuntime.UseExactTarget(target)
			cliLive, err := cliRuntime.Preflight(context.Background(), reg, plan)
			if err != nil {
				t.Fatal(err)
			}
			if len(cliLive.RegistryOnly) != 1 || len(cliLive.Targets) != 0 {
				t.Fatalf("CLI plan is not Registry-only: %+v", cliLive)
			}

			var snapshots, receipts []string
			for _, sdk := range []bool{false, true} {
				state, _, client := renameState(t, reg)
				before, _ := os.ReadFile(store.PathFor(state))
				req.DryRun, req.Confirm = true, false
				if _, _, err := sdkDeleteCLI(t, state, req); err != nil {
					t.Fatalf("CLI dry run: %v", err)
				}
				preview, err := client.Delete(context.Background(), req)
				if err != nil || preview.Committed {
					t.Fatalf("SDK dry run: %+v %v", preview, err)
				}
				if sdkJSON(t, preview.RegistryOnly) != sdkJSON(t, cliLive.RegistryOnly) || len(preview.Panes) != 0 ||
					sdkJSON(t, preview.Plan) != sdkJSON(t, mutations.PreviewDelete(mutations.DeletePlan(plan))) {
					t.Fatalf("SDK/CLI dry-run plan differs: %s", sdkJSON(t, preview))
				}
				if after, _ := os.ReadFile(store.PathFor(state)); !bytes.Equal(before, after) {
					t.Fatal("dry run wrote")
				}
				req.DryRun, req.Confirm = false, true
				if sdk {
					result, err := client.Delete(context.Background(), req)
					if err != nil || !result.Committed {
						t.Fatalf("SDK: %+v %v", result, err)
					}
					receipts = append(receipts, sdkJSON(t, result.Receipt))
				} else {
					out, warnings, err := sdkDeleteCLI(t, state, req)
					if err != nil || warnings != "" {
						t.Fatalf("CLI: %s %s %v", out, warnings, err)
					}
					receipts = append(receipts, sdkJSON(t, childDeleteReceipt(metadata.KindAgent, plan, windowLiveDeletePlan{}, cliLive, false)))
				}
				after := projectRegistry(t, state)
				if err := after.Validate(); err != nil {
					t.Fatal(err)
				}
				if _, ok := after.Agent(registryOnlyMixedAgent); ok {
					t.Fatal("the Agent survived its delete")
				}
				for _, uid := range []string{"pan-alpha-codex", processPane} {
					if _, ok := after.Pane(uid); ok {
						t.Fatalf("Pane %s survived", uid)
					}
				}
				if len(after.Panes) != len(reg.Panes)-2 {
					t.Fatalf("another Pane was removed: %d of %d", len(after.Panes), len(reg.Panes))
				}
				data, _ := os.ReadFile(store.PathFor(state))
				record, err := os.ReadFile(filepath.Join(state, mutations.DeletionRecordsFile))
				if err != nil {
					t.Fatal(err)
				}
				snapshots = append(snapshots, normalizeProjectJSON(t, string(data), after)+normalizeDeletionRows(string(record)))
			}
			if snapshots[0] != snapshots[1] {
				t.Fatalf("SDK/CLI differs:\n%s\n%s", snapshots[0], snapshots[1])
			}
			if receipts[0] != receipts[1] {
				t.Fatalf("SDK/CLI receipt differs:\n%s\n%s", receipts[0], receipts[1])
			}
			readOnly()
		})
	}

	for _, tc := range []struct {
		name   string
		mirror string // the Pane uid a live tmux Pane carries
		byName bool
		change func(agent *metadata.Agent, tmuxPane, processPane *metadata.Pane)
	}{
		{name: "live-tmux-runtime", mirror: "pan-alpha-codex"},
		{name: "process-pane-not-missing", change: func(_ *metadata.Agent, _, p *metadata.Pane) { p.Status.Conditions = nil }},
		{name: "tmux-pane-not-missing", change: func(_ *metadata.Agent, p, _ *metadata.Pane) { p.Status.Conditions = nil }},
		{name: "pane-ref-set", change: func(a *metadata.Agent, _, _ *metadata.Pane) { a.Status.PaneRef = "pan-alpha-codex" }},
		{name: "pending", change: func(a *metadata.Agent, _, _ *metadata.Pane) { a.Status.Phase = metadata.PhasePending }},
		{name: "by-name", byName: true},
	} {
		t.Run("refused-"+tc.name, func(t *testing.T) {
			reg, processUID := registryOnlyMixedRegistry(t)
			if tc.change != nil {
				agent, _ := reg.Agent(registryOnlyMixedAgent)
				tmuxPane, _ := reg.Pane("pan-alpha-codex")
				processPane, _ := reg.Pane(processUID)
				tc.change(agent, tmuxPane, processPane)
				if err := reg.Validate(); err != nil {
					t.Fatal(err)
				}
			}
			socket, readOnly := recordedDeleteTmux(t, tc.mirror)
			req := core.DeleteRequest{Kind: core.KindAgent, Ref: "uid:" + registryOnlyMixedAgent, SocketPath: socket}
			if tc.byName {
				req.Ref = "codex"
			}
			state, _, client := renameState(t, reg)
			before, _ := os.ReadFile(store.PathFor(state))
			for _, dry := range []bool{true, false} {
				req.DryRun, req.Confirm = dry, !dry
				_, _, cliErr := sdkDeleteCLI(t, state, req)
				result, sdkErr := client.Delete(context.Background(), req)
				var refusal *projmux.Refusal
				if cliErr == nil || !errors.As(sdkErr, &refusal) || refusal.Code != projmux.CodeDeleteProcessUnsupported || result.Committed {
					t.Fatalf("dry=%v cli=%v sdk=%+v %v", dry, cliErr, result, sdkErr)
				}
				if cliErr.Error() != sdkErr.Error() {
					t.Fatalf("dry=%v SDK refusal text differs from the CLI:\ncli: %q\nsdk: %q", dry, cliErr.Error(), sdkErr.Error())
				}
				if after, _ := os.ReadFile(store.PathFor(state)); !bytes.Equal(before, after) {
					t.Fatal("a refused delete changed the Registry")
				}
			}
			readOnly()
		})
	}

	// Both Panes are live in tmux, so the preflight picks them to be killed
	// rather than the Registry-only delete. The CLI plans that; the SDK keeps
	// refusing the mix, so it gains no way to kill.
	t.Run("refused-both-panes-live", func(t *testing.T) {
		reg, processUID := registryOnlyMixedRegistry(t)
		socket, readOnly := recordedDeleteTmux(t, "pan-alpha-codex", processUID)
		req := core.DeleteRequest{Kind: core.KindAgent, Ref: "uid:" + registryOnlyMixedAgent, SocketPath: socket, DryRun: true}
		state, _, client := renameState(t, reg)
		before, _ := os.ReadFile(store.PathFor(state))
		if _, _, err := sdkDeleteCLI(t, state, req); err != nil {
			t.Fatalf("CLI dry run: %v", err)
		}
		for _, dry := range []bool{true, false} {
			req.DryRun, req.Confirm = dry, !dry
			result, err := client.Delete(context.Background(), req)
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || refusal.Code != projmux.CodeDeleteProcessUnsupported || result.Committed ||
				!strings.Contains(err.Error(), "mixes tmux and process resources") {
				t.Fatalf("dry=%v sdk=%+v %v", dry, result, err)
			}
			if after, _ := os.ReadFile(store.PathFor(state)); !bytes.Equal(before, after) {
				t.Fatal("a refused delete changed the Registry")
			}
		}
		readOnly()
	})
}
