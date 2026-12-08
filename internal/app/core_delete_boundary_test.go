package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/services/mutations"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestDeletePreviewOrderedCascadeFromRegistry(t *testing.T) {
	isolateBoundaryTmux(t)
	requireRealTmux(t)
	ordinary := resourceFixtureRegistry(t)
	fixture := realTmuxNameHandoffRegistry(t, t.TempDir(), "virtual", false)
	agentUID, paneUID := addVirtualLifecycleProcess(t, fixture)
	if err := fixture.mutator().DeletePane(&fixture.registry, "pan-name-handoff"); err != nil {
		t.Fatal(err)
	}
	retained, err := fixture.mutator().CreateAgent(&fixture.registry, "win-name-handoff",
		metadata.CreateAgentOptions{Name: "retained", Provider: "codex", Workspace: metadata.AgentWorkspace{CWD: fixture.registry.Projects[0].Spec.Root}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		reg  metadata.Registry
		kind core.Kind
		ref  string
		uid  string
		want []string
	}{
		{"ordinary leaf", ordinary, core.KindPane, "uid:pan-alpha-log", "pan-alpha-log", nil},
		{"ordinary window", ordinary, core.KindWindow, "main", "win-alpha-main",
			[]string{"agent/codex uid=agt-alpha-codex", "pane/codex-pane uid=pan-alpha-codex", "pane/zsh uid=pan-alpha-zsh", "pane/log uid=pan-alpha-log"}},
		{"project", ordinary, core.KindProject, "uid:prj-alpha", "prj-alpha",
			[]string{"window/main uid=win-alpha-main", "agent/codex uid=agt-alpha-codex", "pane/codex-pane uid=pan-alpha-codex", "pane/zsh uid=pan-alpha-zsh", "pane/log uid=pan-alpha-log", "window/review uid=win-alpha-review", "pane/review-zsh uid=pan-alpha-review"}},
		{"virtual last pane", fixture.registry, core.KindPane, "uid:" + paneUID, paneUID,
			[]string{"window/main uid=win-name-handoff", "agent/headless uid=" + agentUID, "agent/retained uid=" + retained.Metadata.UID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cliState, _, _ := renameState(t, tc.reg)
			sdkState, _, client := renameState(t, tc.reg)
			cliBefore, sdkBefore := projectRegistryBytes(t, cliState), projectRegistryBytes(t, sdkState)
			req := core.DeleteRequest{Kind: tc.kind, Ref: tc.ref, DryRun: true}
			if tc.name == "ordinary window" {
				req.Project = "alpha"
			}
			if tc.name == "ordinary leaf" || tc.name == "ordinary window" {
				req.SocketPath, _ = mixedDeleteTmux(t, tc.reg)
			}
			events, restore := observeBoundaryWriteLocks()
			defer restore()
			var out, stderr string
			var err error
			if tc.kind == core.KindProject {
				out, stderr, err = unregisterCLI(t, cliState, []string{req.Ref}, true, false)
			} else {
				out, stderr, err = sdkDeleteCLI(t, cliState, req)
			}
			if err != nil || stderr != "" {
				t.Fatalf("CLI dry run: %q %q %v", out, stderr, err)
			}
			var cliTargets, cliRows []string
			for line := range strings.SplitSeq(out, "\n") {
				trimmed := strings.TrimSpace(line)
				if row, ok := strings.CutPrefix(trimmed, "cascade "); ok {
					cliRows = append(cliRows, row)
					continue
				}
				fields := strings.Fields(line)
				if line == trimmed && len(fields) >= 2 && strings.HasPrefix(fields[1], "uid=") {
					kind, _, _ := strings.Cut(fields[0], "/")
					cliTargets = append(cliTargets, kind+" "+fields[1])
				}
			}
			wantTargets := []string{strings.ToLower(string(tc.kind)) + " uid=" + tc.uid}
			if !slices.Equal(cliTargets, wantTargets) || !slices.Equal(cliRows, tc.want) {
				t.Fatalf("CLI target/order: %q, want %v and %v", out, wantTargets, tc.want)
			}
			got, err := client.PreflightDelete(context.Background(), req)
			if err != nil || got.Committed || got.Plan.Kind != tc.kind || len(got.Plan.Targets) != 1 ||
				got.Plan.Targets[0].Kind != tc.kind || got.Plan.Targets[0].UID != tc.uid {
				t.Fatalf("SDK preflight: %+v %v", got, err)
			}
			var sdkRows []string
			for _, row := range got.Plan.Targets[0].Descendants {
				sdkRows = append(sdkRows, strings.ToLower(string(row.Kind))+"/"+row.Name+" uid="+row.UID)
			}
			if !slices.Equal(sdkRows, tc.want) || got.Plan.Cascades != len(tc.want) {
				t.Fatalf("SDK cascade=%v (%d), want %v", sdkRows, got.Plan.Cascades, tc.want)
			}
			if locks := events(); len(locks) != 0 || projectRegistryBytes(t, cliState) != cliBefore || projectRegistryBytes(t, sdkState) != sdkBefore {
				t.Fatalf("preview changed stored rows or attempted an exclusive Registry lock: %+v", locks)
			}
		})
	}
}

func TestProtectedCascadeAndPlainPaneUseStoredRows(t *testing.T) {
	isolateBoundaryTmux(t)
	requireRealTmux(t)
	reg, _ := deleteSDKFixture(t)
	const agentUID, paneUID = "agt-alpha-codex", "pan-alpha-codex"
	protectFixture(&reg, agentUID, "true")
	agent, _ := reg.Agent(agentUID)
	agent.Status.Phase, agent.Status.PaneRef = metadata.PhaseOffline, ""
	state, _, client := renameState(t, reg)
	socket, run := mixedDeleteTmux(t, reg)
	const format = "#{session_id}|#{window_id}|#{pane_id}|#{@projmux_pane_uid}"
	for _, afterPane := range []bool{false, true} {
		t.Run(map[bool]string{false: "before plain pane deletion", true: "after plain pane deletion"}[afterPane], func(t *testing.T) {
			if afterPane {
				_, stderr, err := sdkDeleteCLI(t, state, core.DeleteRequest{Kind: core.KindPane, Ref: "uid:" + paneUID, SocketPath: socket, Confirm: true})
				if err != nil || stderr != "" {
					t.Fatalf("plain Pane deletion: %s %v", stderr, err)
				}
				after := projectRegistry(t, state)
				a, ok := after.Agent(agentUID)
				if !ok || a.Metadata.Labels[metadata.LabelProtected] != "true" || a.Status.Phase != metadata.PhaseOffline || a.Status.PaneRef != "" {
					t.Fatalf("plain Pane deletion lost protection or failed to retire the pane binding: %+v", a)
				}
				if _, ok := after.Pane(paneUID); ok || strings.Contains(run("list-panes", "-a", "-F", format), paneUID) {
					t.Fatal("deleted Pane survived in Registry or tmux")
				}
			}
			before, runtime := projectRegistryBytes(t, state), run("list-panes", "-a", "-F", format)
			events, restore := observeBoundaryWriteLocks()
			defer restore()
			for _, target := range []struct {
				kind core.Kind
				uid  string
			}{{core.KindWindow, "win-alpha-main"}, {core.KindProject, "prj-alpha"}} {
				for _, dry := range []bool{true, false} {
					req := core.DeleteRequest{Kind: target.kind, Ref: "uid:" + target.uid, Confirm: !dry, DryRun: dry, SocketPath: socket}
					if target.kind == core.KindProject {
						_, _, err := unregisterCLI(t, state, []string{req.Ref}, dry, !dry)
						assertProtection(t, err, agentUID)
						_, err = client.UnregisterProject(context.Background(), core.UnregisterRequest{Ref: req.Ref, DryRun: dry, Confirm: !dry})
						assertBoundaryProtectionRefusal(t, err, agentUID)
					} else {
						_, _, err := sdkDeleteCLI(t, state, req)
						assertProtection(t, err, agentUID)
						_, err = client.Delete(context.Background(), req)
						assertBoundaryProtectionRefusal(t, err, agentUID)
					}
				}
			}
			if locks := events(); len(locks) != 0 || projectRegistryBytes(t, state) != before || run("list-panes", "-a", "-F", format) != runtime {
				t.Fatalf("protected cascade changed state or attempted an exclusive Registry lock: %+v", locks)
			}
		})
	}
}

func TestProtectedProcessPreflightDoesNotAdmitStoreWrites(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	fixture := realTmuxNameHandoffRegistry(t, t.TempDir(), "virtual", false)
	uid, pane := addVirtualLifecycleProcess(t, fixture)
	if err := fixture.mutator().DeletePane(&fixture.registry, "pan-name-handoff"); err != nil {
		t.Fatal(err)
	}
	protectFixture(&fixture.registry, uid, "true")
	state, _, client := renameState(t, fixture.registry)
	before := projectRegistryBytes(t, state)
	events, restore := observeBoundaryWriteLocks()
	defer restore()
	for _, target := range []struct {
		kind core.Kind
		uid  string
	}{{core.KindAgent, uid}, {core.KindPane, pane}, {core.KindWindow, "win-name-handoff"}} {
		req := core.DeleteRequest{Kind: target.kind, Ref: "uid:" + target.uid, Confirm: true, SocketPath: filepath.Join(t.TempDir(), "absent")}
		_, _, cliErr := sdkDeleteCLI(t, state, req)
		assertProtection(t, cliErr, uid)
		_, err := client.PreflightDelete(context.Background(), req)
		assertBoundaryProtectionRefusal(t, err, uid)
	}
	if locks := events(); len(locks) != 0 || projectRegistryBytes(t, state) != before {
		t.Fatalf("protected process preflight wrote or attempted an exclusive Registry lock: %+v", locks)
	}
}

func assertBoundaryProtectionRefusal(t *testing.T, err error, uid string) {
	t.Helper()
	var refusal *projmux.Refusal
	var failure *mutations.Failure
	if !errors.As(err, &refusal) || refusal.Code != projmux.CodeAgentProtected || refusal.AgentUID != uid ||
		!errors.As(err, &failure) || failure.AgentUID != uid || !strings.Contains(err.Error(), "uid:"+uid+" projmux.io/protected-") {
		t.Fatalf("SDK protection refusal for %s: %v", uid, err)
	}
}
