package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/internal/services/mutations"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/testutil/liveguard"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// absentServerTmux puts a tmux first on PATH that answers every call as an
// absent server and records its argv and TMUX_TMPDIR, so no real tmux socket is
// ever addressed. The returned functions take the argv lines, and the
// TMUX_TMPDIR values ("unset" without the variable), recorded since their
// previous take.
func absentServerTmux(t *testing.T) (calls, tmpdirs func() []string) {
	t.Helper()
	dir := t.TempDir()
	record, environment := filepath.Join(dir, "calls"), filepath.Join(dir, "tmpdirs")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'" + record + "'\nprintf '%s\\n' \"${TMUX_TMPDIR-unset}\" >>'" + environment + "'\necho 'no server running on /nonexistent/projmux' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, key := range []string{"TMUX", "TMUX_PANE", runtimeMutationAnchorPaneEnv} {
		t.Setenv(key, "")
	}
	taker := func(path string) func() []string {
		taken := 0
		return func() []string {
			t.Helper()
			data, err := os.ReadFile(path)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			fresh := strings.TrimSuffix(string(data[taken:]), "\n")
			more := len(data) > taken
			taken = len(data)
			if !more {
				return nil
			}
			return strings.Split(fresh, "\n")
		}
	}
	return taker(record), taker(environment)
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

// With no tmux server, SocketName plans and executes what the CLI's
// --socket projmux does: a Window is deleted from the Registry only, and a Pane
// or Agent is refused because absence is no deletion authority for it.
func TestDeleteSocketNameSDKCLIParityWithoutServer(t *testing.T) {
	liveguard.RequireActive(t)
	take, _ := absentServerTmux(t)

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
			requireSocketReads(t, appSocketRoute, take())
			if after, _ := os.ReadFile(store.PathFor(state)); !bytes.Equal(before, after) {
				t.Fatal("refused delete wrote")
			}
		})
	}
}

// With no tmux server, an Agent delete refusal of the SDK is the CLI's message
// byte for byte, including the tmux command that failed, and it carries the
// same typed no-server evidence.
func TestDeleteAgentSDKRefusalEqualsCLIWithoutServer(t *testing.T) {
	liveguard.RequireActive(t)
	take, _ := absentServerTmux(t)
	// The socket directory reaches tmux but is no part of either message.
	t.Setenv("TMUX_TMPDIR", t.TempDir())
	socket := filepath.Join(t.TempDir(), "s")
	for _, tc := range []struct {
		label, route, name, path string
	}{
		{"socket name", appSocketRoute, "projmux", ""},
		{"socket path", "-S " + socket + " ", "", socket},
	} {
		reg, _ := deleteSDKFixture(t)
		state, _, client := renameState(t, reg)
		req := core.DeleteRequest{Kind: core.KindAgent, Ref: "uid:agt-alpha-codex", SocketName: tc.name, SocketPath: tc.path, Confirm: true}
		before, _ := os.ReadFile(store.PathFor(state))
		take()
		_, _, cliErr := sdkDeleteCLI(t, state, req)
		head := "tmux " + tc.route + "display-message -p -F #{socket_path}: exit status 1: "
		if cliErr == nil || !strings.Contains(cliErr.Error(), head) {
			t.Fatalf("%s: CLI: %v", tc.label, cliErr)
		}
		requireSocketReads(t, tc.route, take())
		result, err := client.Delete(context.Background(), req)
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != projmux.CodeDeleteRuntimeRefused || result.Committed {
			t.Fatalf("%s: SDK: %+v %v", tc.label, result, err)
		}
		if err.Error() != cliErr.Error() {
			t.Fatalf("%s: refusal differs:\nSDK: %q\nCLI: %q", tc.label, err.Error(), cliErr.Error())
		}
		if !tmux.IsNoServerFailure(err) || !tmux.IsNoServerFailure(cliErr) {
			t.Fatalf("%s: no-server evidence: SDK %t CLI %t", tc.label, tmux.IsNoServerFailure(err), tmux.IsNoServerFailure(cliErr))
		}
		requireSocketReads(t, tc.route, take())
		if after, _ := os.ReadFile(store.PathFor(state)); !bytes.Equal(before, after) {
			t.Fatalf("%s: refused delete wrote", tc.label)
		}
	}
}

func TestDeleteSocketNameSDKRouteRefusals(t *testing.T) {
	liveguard.RequireActive(t)
	take, _ := absentServerTmux(t)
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

// An Agent delete leaves the socket name to tmux -L, as the CLI does, and runs
// tmux with the TMUX_TMPDIR the Client captured, or without the variable when
// that is empty.
func TestDeleteSocketNameSDKAgentSocketDirectory(t *testing.T) {
	liveguard.RequireActive(t)
	take, takeTmpdirs := absentServerTmux(t)
	reg, _ := deleteSDKFixture(t)
	state, _, _ := renameState(t, reg)
	before, _ := os.ReadFile(store.PathFor(state))
	base := t.TempDir()
	const absent = "delete pane: exact tmux socket is unavailable (no-server)"
	request := func(name string) core.DeleteRequest {
		return core.DeleteRequest{Kind: core.KindAgent, Ref: "uid:agt-alpha-codex", SocketName: name, Confirm: true}
	}
	requireSDK := func(label string, client *projmux.Client, name, tmpdir string) {
		t.Helper()
		take()
		takeTmpdirs()
		_, err := client.Delete(context.Background(), request(name))
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != projmux.CodeDeleteRuntimeRefused || !strings.Contains(err.Error(), absent) {
			t.Fatalf("%s: SDK: %v", label, err)
		}
		calls := take()
		requireSocketReads(t, "-L "+name+" ", calls)
		got := takeTmpdirs()
		if len(got) != len(calls) {
			t.Fatalf("%s: TMUX_TMPDIR of %d calls: %q", label, len(calls), got)
		}
		for _, value := range got {
			if value != tmpdir {
				t.Fatalf("%s: TMUX_TMPDIR = %q, want %q", label, value, tmpdir)
			}
		}
	}
	for _, tc := range []struct{ label, tmpdir, want, name string }{
		{"TMUX_TMPDIR", base, base, "projmux"},
		{"empty TMUX_TMPDIR", "", "unset", "projmux"},
		// tmux, not the SDK, judges a name as it does for the CLI.
		{"name with a parent directory", base, base, "../projmux"},
	} {
		t.Setenv("TMUX_TMPDIR", tc.tmpdir)
		take()
		_, _, cliErr := sdkDeleteCLI(t, state, request(tc.name))
		if cliErr == nil || !strings.Contains(cliErr.Error(), absent) {
			t.Fatalf("%s: CLI: %v", tc.label, cliErr)
		}
		requireSocketReads(t, "-L "+tc.name+" ", take())
		requireSDK(tc.label, projectClient(t, state), tc.name, tc.want)
	}

	// A change after NewClient does not move the Client's socket directory.
	t.Setenv("TMUX_TMPDIR", base)
	captured := projectClient(t, state)
	t.Setenv("TMUX_TMPDIR", t.TempDir())
	requireSDK("captured TMUX_TMPDIR", captured, "projmux", base)
	if after, _ := os.ReadFile(store.PathFor(state)); !bytes.Equal(before, after) {
		t.Fatal("refused delete wrote")
	}
}
