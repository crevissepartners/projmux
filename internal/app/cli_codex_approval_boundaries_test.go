package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	intpicker "github.com/crevissepartners/projmux/internal/ui/picker"
)

func TestCLICodexApprovalListAndReviewUseRawRequestBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, id, method, fields string
		rawIDs                   []string
		kind                     string
		decisions                []string
		answerable               bool
		pick, refusal            string
	}{
		{
			name: "raw id collision", id: "7", method: "item/commandExecution/requestApproval",
			fields: `"command":"true","cwd":"/work"`, rawIDs: []string{`7`, `"7"`},
			kind: "command", decisions: []string{"accept", "decline", "cancel"},
			refusal: "normalized request id is ambiguous across raw scalar identities",
		},
		{
			name: "unique raw id", id: "7", method: "item/commandExecution/requestApproval",
			fields: `"command":"true","cwd":"/work"`, rawIDs: []string{`7`},
			kind: "command", decisions: []string{"accept", "decline", "cancel"}, answerable: true, pick: "accept",
		},
		{
			name: "macOS only", id: "permissions", method: "item/permissions/requestApproval",
			fields: `"cwd":"/work","permissions":{"macos":true}`, rawIDs: []string{`"permissions"`},
			kind: "permissions", pick: "grant-turn", refusal: "selected approval decision is no longer available",
		},
		{
			name: "supported permission", id: "permissions", method: "item/permissions/requestApproval",
			fields: `"cwd":"/work","permissions":{"network":{"enabled":true}}`, rawIDs: []string{`"permissions"`},
			kind: "permissions", decisions: []string{"grant-turn"}, pick: "grant-turn",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, epoch, wire := newCLIApprovalEpochFixture(t)
			for _, rawID := range tc.rawIDs {
				applyCLIApprovalNotification(t, epoch, tc.method, tc.id, rawID, tc.fields)
			}
			list := readCLIApprovalList(t, f)
			if len(list.Requests) != len(tc.rawIDs) {
				t.Fatalf("approval list = %+v, want %d rows", list.Requests, len(tc.rawIDs))
			}
			for _, row := range list.Requests {
				var details struct {
					Decisions []string `json:"decisions"`
				}
				if err := json.Unmarshal(row.ToolInput, &details); err != nil {
					t.Fatal(err)
				}
				if row.ID != tc.id || row.ToolName != tc.kind || row.Answerable == nil || *row.Answerable != tc.answerable ||
					(!tc.answerable && len(row.Answers) != 0) || !slices.Equal(details.Decisions, tc.decisions) {
					t.Fatalf("unexpected listed approval: %+v decisions=%v", row, details.Decisions)
				}
			}

			picker := &scriptedAgentControlPicker{}
			if tc.pick != "" {
				picker.answers = []intpicker.Result{{Value: "decision:" + tc.pick}}
			}
			f.command.controlPicker = picker
			out, _, err := runRoute(t, f.command, "approval", "review", codexPermissionAgentRef, "--request", tc.id)
			if tc.refusal != "" {
				if out != "" || err == nil || !strings.Contains(err.Error(), tc.refusal) ||
					!slices.Equal(f.ops(), []string{agentControlOpApprovals, agentControlOpApprovals}) || wire.writes() != 0 {
					t.Fatalf("refused review: stdout=%q err=%v operations=%v writes=%d", out, err, f.ops(), wire.writes())
				}
			} else if err != nil || !strings.Contains(out, `decision="`+tc.pick+`"`) ||
				!slices.Equal(f.ops(), []string{agentControlOpApprovals, agentControlOpApprovals, agentControlOpReview}) ||
				len(wire.responses) != 1 || string(wire.responses[0]) != tc.rawIDs[0] {
				t.Fatalf("accepted review: stdout=%q err=%v operations=%v raw responses=%q", out, err, f.ops(), wire.responses)
			}
			if tc.pick == "" {
				if len(picker.rendered) != 0 {
					t.Fatal("ambiguous id reached the decision picker")
				}
				return
			}
			if len(picker.rendered) != 1 {
				t.Fatalf("got %d decision pickers, want one", len(picker.rendered))
			}
			var offered []string
			for _, item := range picker.rendered[0].Items {
				if decision, ok := strings.CutPrefix(item.Value, "decision:"); ok {
					offered = append(offered, decision)
				}
			}
			if !slices.Equal(offered, tc.decisions) {
				t.Fatalf("decision picker offered %v, want %v", offered, tc.decisions)
			}
		})
	}
}

func TestCLICodexApprovalListProjections(t *testing.T) {
	t.Run("notification cwd reaches epoch", func(t *testing.T) {
		_, epoch, _ := newCLIApprovalEpochFixture(t)
		applyCLIApprovalNotification(t, epoch, "item/commandExecution/requestApproval", "7", `7`,
			`"command":"true","cwd":"/work/subdir"`)
		projected := epoch.Handle(context.Background(), agentControlRequest{
			Operation: agentControlOpApprovals, Identity: phase6CLIIdentity(), Epoch: "epoch-1",
		})
		if !projected.OK || len(projected.Approvals) != 1 {
			t.Fatalf("epoch approval list = %+v, want one approval", projected)
		}
		if got := projected.Approvals[0].CWD; got != "/work/subdir" {
			t.Fatalf("epoch approval cwd = %q, want /work/subdir", got)
		}
	})

	t.Run("macOS permissions have empty command fields", func(t *testing.T) {
		f, epoch, _ := newCLIApprovalEpochFixture(t)
		applyCLIApprovalNotification(t, epoch, "item/permissions/requestApproval", "odd-profile", `"odd-profile"`,
			`"cwd":"/work","command":"true","permissions":{"macos":true}`)
		list := readCLIApprovalList(t, f)
		if len(list.Requests) != 1 || list.Requests[0].ID != "odd-profile" || list.Requests[0].ToolName != "permissions" {
			t.Fatalf("approval list = %+v, want one macOS permissions row", list.Requests)
		}
		var details struct {
			CWD     string `json:"cwd"`
			Command string `json:"command"`
		}
		if err := json.Unmarshal(list.Requests[0].ToolInput, &details); err != nil {
			t.Fatal(err)
		}
		if details.CWD != "" || details.Command != "" {
			t.Fatalf("macOS permissions row cwd=%q command=%q, want both empty", details.CWD, details.Command)
		}
	})

	t.Run("mixed request order", func(t *testing.T) {
		f, epoch, _ := newCLIApprovalEpochFixture(t)
		applyCLIApprovalNotification(t, epoch, "item/permissions/requestApproval", "odd-profile", `"odd-profile"`,
			`"cwd":"/work","permissions":{"macos":true}`)
		applyCLIApprovalNotification(t, epoch, "item/commandExecution/requestApproval", "7", `7`,
			`"command":"true","cwd":"/work"`)
		applyCLIApprovalNotification(t, epoch, "item/commandExecution/requestApproval", "7", `"7"`,
			`"command":"true","cwd":"/work"`)
		var ids []string
		for _, row := range readCLIApprovalList(t, f).Requests {
			ids = append(ids, row.ID)
		}
		if want := []string{"7", "7", "odd-profile"}; !slices.Equal(ids, want) {
			t.Fatalf("approval list order = %q, want %q", ids, want)
		}
	})
}

func newCLIApprovalEpochFixture(t *testing.T) (*codexPermissionFixture, *codexControlEpoch, *fakeExactControlWire) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	f := newCodexPermissionFixture(t, config.AgentApprovalAnsweringProjmux)
	wire := &fakeExactControlWire{}
	identity := phase6CLIIdentity()
	epoch := newCodexControlEpoch(wire, identity, "epoch-1", codexappserver.LifecycleSnapshot{
		ThreadID: identity.ThreadID, ThreadState: codexappserver.ThreadStateWaitingOnApproval,
		TurnID: "turn-1", TurnState: codexappserver.TurnStateInProgress,
	}, func(got codexLifecycleIdentity) bool { return got == identity })
	// CLI list and review call the same epoch that decoded the notifications.
	f.command.controlCall = func(ctx context.Context, _ string, endpoint coremetadata.CodexEndpointRef, got codexLifecycleIdentity, req agentControlRequest) (agentControlResponse, error) {
		if !endpoint.Same(phase6CLIEndpoint()) || got != identity {
			t.Fatalf("unexpected control target: endpoint=%+v identity=%+v", endpoint, got)
		}
		f.calls = append(f.calls, req)
		return epoch.Handle(ctx, req), nil
	}
	return f, epoch, wire
}

func applyCLIApprovalNotification(t *testing.T, epoch *codexControlEpoch, method, id, rawID, fields string) {
	t.Helper()
	n := codexappserver.Notification{
		Method: method, RequestID: id, RawRequestID: json.RawMessage(rawID),
		Params: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-1","itemId":"item-1","startedAtMs":1,` + fields + `}`),
	}
	if err := epoch.ApplyNotification(n); err != nil {
		t.Fatal(err)
	}
}

func readCLIApprovalList(t *testing.T, f *codexPermissionFixture) agentPermissionList {
	t.Helper()
	stdout, stderr, err := runRoute(t, f.command, "approval", "list", codexPermissionAgentRef, "-o", "json")
	if err != nil {
		t.Fatalf("approval list: stderr=%q err=%v", stderr, err)
	}
	var list agentPermissionList
	if err := json.Unmarshal([]byte(stdout), &list); err != nil {
		t.Fatalf("decode approval list %q: %v", stdout, err)
	}
	return list
}
