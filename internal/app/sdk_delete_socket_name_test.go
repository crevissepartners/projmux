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
	"github.com/crevissepartners/projmux/internal/services/mutations"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/testutil/liveguard"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// absentServerTmux puts a tmux first on PATH that answers every call as an
// absent server and records its argv, so no real tmux socket is ever
// addressed. The returned function takes the calls recorded since the previous
// take.
func absentServerTmux(t *testing.T) func() []string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "calls")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'" + record + "'\necho 'no server running on /nonexistent/projmux' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, key := range []string{"TMUX", "TMUX_PANE", runtimeMutationAnchorPaneEnv} {
		t.Setenv(key, "")
	}
	taken := 0
	return func() []string {
		t.Helper()
		data, err := os.ReadFile(record)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		fresh := strings.TrimSpace(string(data[taken:]))
		taken = len(data)
		if fresh == "" {
			return nil
		}
		return strings.Split(fresh, "\n")
	}
}

// appSocketRoute is how a Window or Pane delete names the app socket.
const appSocketRoute = "-L projmux "

// requireSocketReads proves tmux was only observed, and only on route.
func requireSocketReads(t *testing.T, route string, calls []string) {
	t.Helper()
	if len(calls) == 0 {
		t.Fatal("no tmux observation was made")
	}
	for _, call := range calls {
		if !strings.HasPrefix(call, route) || !strings.Contains(call, " display-message ") && !strings.Contains(call, " list-windows ") {
			t.Fatalf("tmux calls, want only %q: %q", route, calls)
		}
	}
}

// socketPathRoute is the -S route of a socket name below the tmux socket
// directory of dir, which must exist.
func socketPathRoute(t *testing.T, dir, name string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return "-S " + resolved + "/tmux-" + strconv.Itoa(os.Getuid()) + "/" + name + " "
}

// With no tmux server, SocketName plans and executes what the CLI's
// --socket projmux does: a Window is deleted from the Registry only, and a Pane
// or Agent is refused because absence is no deletion authority for it.
func TestDeleteSocketNameSDKCLIParityWithoutServer(t *testing.T) {
	liveguard.RequireActive(t)
	take := absentServerTmux(t)

	t.Run("window", func(t *testing.T) {
		reg, uid := deleteSDKFixture(t)
		cliState, _, _ := renameState(t, reg)
		sdkState, _, client := renameState(t, reg)
		req := core.DeleteRequest{Kind: core.KindWindow, Ref: "uid:" + uid, SocketName: "projmux", DryRun: true}
		take()

		cliOut, warnings, err := sdkDeleteCLI(t, cliState, req)
		if err != nil || warnings != "" || !strings.Contains(cliOut, "registry-only would delete this Window; no tmux Window would be killed on socket=-L/projmux") {
			t.Fatalf("CLI dry run: %q %q %v", cliOut, warnings, err)
		}
		requireSocketReads(t, appSocketRoute, take())
		cliReq := req
		cliReq.DryRun, cliReq.Confirm = false, true
		cliResult, warnings, err := sdkDeleteCLI(t, cliState, cliReq)
		if err != nil || warnings != "" || !strings.Contains(cliResult, "registry-only deleted this Window; no tmux Window was killed on socket=-L/projmux") {
			t.Fatalf("CLI: %q %q %v", cliResult, warnings, err)
		}
		requireSocketReads(t, appSocketRoute, take())

		before, _ := os.ReadFile(store.PathFor(sdkState))
		preview, err := client.Delete(context.Background(), req)
		if err != nil || preview.Committed || len(preview.Windows)+len(preview.Panes)+len(preview.RegistryOnly)+len(preview.Processes) != 0 {
			t.Fatalf("SDK dry run: %+v %v", preview, err)
		}
		requireSocketReads(t, appSocketRoute, take())
		flags := resourceQueryFlags{kind: metadata.KindWindow, windows: repeatedFlag{req.Ref}}
		resolution, err := flags.resolve(selector.VerbDelete, false, reg)
		if err != nil {
			t.Fatal(err)
		}
		plan := buildDeletePlan(reg, metadata.KindWindow, resolution)
		plan.ExactUID = true
		if sdkJSON(t, preview.Plan) != sdkJSON(t, mutations.PreviewDelete(mutations.DeletePlan(plan))) {
			t.Fatal("preview differs")
		}
		for _, target := range preview.Plan.Targets {
			if !strings.Contains(cliOut, "uid="+target.UID) {
				t.Fatalf("CLI plan lacks %s: %q", target.UID, cliOut)
			}
			for _, descendant := range target.Descendants {
				if !strings.Contains(cliOut, "uid="+descendant.UID) {
					t.Fatalf("CLI plan lacks %s: %q", descendant.UID, cliOut)
				}
			}
		}
		if after, _ := os.ReadFile(store.PathFor(sdkState)); !bytes.Equal(before, after) {
			t.Fatal("dry run wrote")
		}

		// A named socket replaces Options.SocketPath, as an explicit CLI flag
		// replaces the inherited route.
		other, err := projmux.NewClient(projmux.Options{StateDir: sdkState, SocketPath: filepath.Join(t.TempDir(), "other")})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := other.Delete(context.Background(), req); err != nil {
			t.Fatalf("Options.SocketPath with SocketName: %v", err)
		}
		requireSocketReads(t, appSocketRoute, take())

		req.DryRun, req.Confirm = false, true
		result, err := client.Delete(context.Background(), req)
		if err != nil || !result.Committed || len(result.Windows)+len(result.Panes)+len(result.RegistryOnly)+len(result.Processes) != 0 {
			t.Fatalf("SDK: %+v %v", result, err)
		}
		requireSocketReads(t, appSocketRoute, take())
		if sdkJSON(t, result.Receipt) != sdkJSON(t, mutationruntime.ChildDeleteReceipt(metadata.KindWindow, plan, windowLiveDeletePlan{}, paneLiveDeletePlan{}, false)) {
			t.Fatal("receipts differ")
		}
		saved := projectRegistry(t, sdkState)
		if _, ok := saved.Window(uid); ok {
			t.Fatal("Window remains")
		}
		var snapshots []string
		for _, state := range []string{cliState, sdkState} {
			data, err := os.ReadFile(store.PathFor(state))
			if err != nil {
				t.Fatal(err)
			}
			record, err := os.ReadFile(filepath.Join(state, mutations.DeletionRecordsFile))
			if err != nil {
				t.Fatal(err)
			}
			snapshots = append(snapshots, normalizeProjectJSON(t, string(data), projectRegistry(t, state))+normalizeDeletionRows(string(record)))
		}
		if snapshots[0] != snapshots[1] {
			t.Fatalf("SDK/CLI snapshot differs:\n%s\n%s", snapshots[0], snapshots[1])
		}
	})

	for _, tc := range []struct {
		kind core.Kind
		ref  string
	}{{core.KindPane, "uid:pan-alpha-log"}, {core.KindAgent, "uid:agt-alpha-codex"}} {
		t.Run(strings.ToLower(string(tc.kind)), func(t *testing.T) {
			tmuxDir := t.TempDir()
			t.Setenv("TMUX_TMPDIR", tmuxDir)
			// The CLI names the socket; the SDK runs an Agent delete in its
			// captured environment and so addresses the same socket by path.
			sdkRoute := appSocketRoute
			if tc.kind == core.KindAgent {
				sdkRoute = socketPathRoute(t, tmuxDir, "projmux")
			}
			reg, _ := deleteSDKFixture(t)
			state, _, client := renameState(t, reg)
			req := core.DeleteRequest{Kind: tc.kind, Ref: tc.ref, SocketName: "projmux", Confirm: true}
			before, _ := os.ReadFile(store.PathFor(state))
			take()
			const absent = "delete pane: exact tmux socket is unavailable (no-server); absence is not Registry deletion authority and nothing was changed"
			_, _, cliErr := sdkDeleteCLI(t, state, req)
			if cliErr == nil || !strings.Contains(cliErr.Error(), absent) {
				t.Fatalf("CLI: %v", cliErr)
			}
			requireSocketReads(t, appSocketRoute, take())
			result, err := client.Delete(context.Background(), req)
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || refusal.Code != projmux.CodeDeleteRuntimeRefused || !strings.Contains(err.Error(), absent) || result.Committed {
				t.Fatalf("SDK: %+v %v", result, err)
			}
			requireSocketReads(t, sdkRoute, take())
			if after, _ := os.ReadFile(store.PathFor(state)); !bytes.Equal(before, after) {
				t.Fatal("refused delete wrote")
			}
		})
	}
}

func TestDeleteSocketNameSDKRouteRefusals(t *testing.T) {
	liveguard.RequireActive(t)
	take := absentServerTmux(t)
	reg, uid := deleteSDKFixture(t)
	state, _, client := renameState(t, reg)
	before, _ := os.ReadFile(store.PathFor(state))
	const exclusive = "DeleteRequest.SocketName and SocketPath are mutually exclusive"
	for _, tc := range []struct {
		name, path string
		code       projmux.Code
		message    string
	}{
		{"projmux", filepath.Join(t.TempDir(), "s"), projmux.CodeRuntimeRequestInvalid, exclusive},
		{"projmux", "relative", projmux.CodeRuntimeRequestInvalid, exclusive},
		// A blank name names no server, so nothing routes this request.
		{"  ", "", projmux.CodeDeleteTransportRequired, "DeleteRequest.SocketPath or Options.SocketPath is required"},
	} {
		result, err := client.Delete(context.Background(), core.DeleteRequest{Kind: core.KindWindow, Ref: "uid:" + uid, SocketName: tc.name, SocketPath: tc.path, Confirm: true})
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != tc.code || err.Error() != tc.message || result.Committed {
			t.Fatalf("%+v: %+v %v", tc, result, err)
		}
	}
	if after, _ := os.ReadFile(store.PathFor(state)); !bytes.Equal(before, after) {
		t.Fatal("refusal wrote")
	}
	if calls := take(); len(calls) != 0 {
		t.Fatalf("refusal reached tmux: %q", calls)
	}
}

// An Agent delete finds a socket name where tmux -L would with the TMUX_TMPDIR
// the Client captured, though it runs tmux without that variable.
func TestDeleteSocketNameSDKAgentSocketDirectory(t *testing.T) {
	liveguard.RequireActive(t)
	take := absentServerTmux(t)
	reg, _ := deleteSDKFixture(t)
	state, _, _ := renameState(t, reg)
	before, _ := os.ReadFile(store.PathFor(state))
	base := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(base, link); err != nil {
		t.Fatal(err)
	}
	const absent = "delete pane: exact tmux socket is unavailable (no-server)"
	request := func(name string) core.DeleteRequest {
		return core.DeleteRequest{Kind: core.KindAgent, Ref: "uid:agt-alpha-codex", SocketName: name, Confirm: true}
	}
	for _, tc := range []struct{ label, tmpdir, dir, name string }{
		{"TMUX_TMPDIR", base, base, "projmux"},
		{"symlinked TMUX_TMPDIR", link, base, "projmux"},
		{"empty TMUX_TMPDIR", "", "/tmp", "projmux"},
		{"absent TMUX_TMPDIR", filepath.Join(base, "absent"), "/tmp", "projmux"},
		{"nested name", base, base, "a/b"},
	} {
		t.Setenv("TMUX_TMPDIR", tc.tmpdir)
		_, _, cliErr := sdkDeleteCLI(t, state, request(tc.name))
		if cliErr == nil || !strings.Contains(cliErr.Error(), absent) {
			t.Fatalf("%s: CLI: %v", tc.label, cliErr)
		}
		requireSocketReads(t, "-L "+tc.name+" ", take())
		client := projectClient(t, state)
		_, err := client.Delete(context.Background(), request(tc.name))
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != projmux.CodeDeleteRuntimeRefused || !strings.Contains(err.Error(), absent) {
			t.Fatalf("%s: SDK: %v", tc.label, err)
		}
		requireSocketReads(t, socketPathRoute(t, tc.dir, tc.name), take())
	}

	// A change after NewClient does not move the Client's socket directory.
	t.Setenv("TMUX_TMPDIR", base)
	captured := projectClient(t, state)
	t.Setenv("TMUX_TMPDIR", t.TempDir())
	if _, err := captured.Delete(context.Background(), request("projmux")); err == nil || !strings.Contains(err.Error(), absent) {
		t.Fatalf("captured TMUX_TMPDIR: %v", err)
	}
	requireSocketReads(t, socketPathRoute(t, base, "projmux"), take())

	// The CLI refuses this name too, since no server answers there.
	t.Setenv("TMUX_TMPDIR", base)
	if _, _, cliErr := sdkDeleteCLI(t, state, request("../projmux")); cliErr == nil {
		t.Fatal("CLI accepted ../projmux")
	}
	take()
	_, err := captured.Delete(context.Background(), request("../projmux"))
	var refusal *projmux.Refusal
	if !errors.As(err, &refusal) || refusal.Code != projmux.CodeDeleteRuntimeRefused || err.Error() != "DeleteRequest.SocketName does not name a socket in the tmux socket directory" {
		t.Fatalf("SDK: %v", err)
	}
	if calls := take(); len(calls) != 0 {
		t.Fatalf("refusal reached tmux: %q", calls)
	}
	if after, _ := os.ReadFile(store.PathFor(state)); !bytes.Equal(before, after) {
		t.Fatal("refused delete wrote")
	}
}
