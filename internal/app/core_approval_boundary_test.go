package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	intpicker "github.com/crevissepartners/projmux/internal/ui/picker"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestApprovalPickerSelectsExactRequestAndRejectsUnofferedDecision(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, tc := range []struct {
		name, decision string
	}{
		{"offered", "grant-turn"},
		{"unoffered", "accept"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCodexPermissionFixture(t, config.AgentApprovalAnsweringClaude, codexCommandApproval("7"), codexPermissionsApproval("9"))
			picker := &scriptedAgentControlPicker{answers: []intpicker.Result{{Value: "1"}, {Value: "decision:" + tc.decision}}}
			f.command.controlPicker = picker
			f.command.approvalStore = func() (*agentapproval.Store, error) {
				t.Fatal("interactive review opened the answer store")
				return nil, nil
			}
			out, _, err := runRoute(t, f.command, "approval", "review", codexPermissionAgentRef)
			if len(picker.rendered) != 2 {
				t.Fatalf("rendered %d pickers, want request and decision", len(picker.rendered))
			}
			requests := picker.rendered[0].Items
			if len(requests) != 2 || requests[1].Value != "1" || !strings.Contains(requests[1].Label, "request=9") {
				t.Fatalf("request picker: %+v", requests)
			}
			choices := picker.rendered[1].Items
			if !slices.ContainsFunc(choices, func(i intpicker.Item) bool { return i.Value == "decision:grant-turn" }) ||
				slices.ContainsFunc(choices, func(i intpicker.Item) bool { return i.Value == "decision:accept" }) {
				t.Fatalf("decision picker: %+v", choices)
			}
			if tc.name == "unoffered" {
				if err == nil || !strings.Contains(err.Error(), "selected approval decision is no longer available") ||
					out != "" || !slices.Equal(f.ops(), []string{agentControlOpApprovals}) {
					t.Fatalf("unoffered choice: output=%q err=%v calls=%v", out, err, f.ops())
				}
				return
			}
			if err != nil || out != "approval resolved request=\"9\" decision=\"grant-turn\"\n" ||
				!slices.Equal(f.ops(), []string{agentControlOpApprovals, agentControlOpReview}) ||
				f.calls[1].RequestKey != "9" || f.calls[1].Decision != "grant-turn" {
				t.Fatalf("offered choice: output=%q err=%v calls=%+v", out, err, f.calls)
			}
		})
	}
}

func TestStoredApprovalReadsPolicyFileAndRefusesCorruptSource(t *testing.T) {
	ctx := context.Background()
	reg, _ := sdkResourceFixture(t)
	a := &reg.Agents[0]
	a.Spec.Provider = "claude"
	paths := config.Paths{ConfigDir: t.TempDir(), StateDir: t.TempDir()}
	regPath := store.PathFor(paths.StateDir)
	if err := os.MkdirAll(filepath.Dir(regPath), 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(regPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	f := newCodexPermissionFixture(t, config.AgentApprovalAnsweringClaude)
	client, err := projmux.NewClient(projmux.Options{
		ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, HomeDir: t.TempDir(),
		SocketPath: filepath.Join(t.TempDir(), "absent.sock"), ApprovalControl: sdkApprovalControl{f, t},
	})
	if err != nil {
		t.Fatal(err)
	}
	st := agentapproval.NewStore(paths.StateDir)
	cmd := &agentCommand{
		loadRegistry: store.NewStore(regPath).LoadReadOnly,
		approvalStore: func() (*agentapproval.Store, error) {
			return st, nil
		},
		approvalAnswering: func() config.AgentApprovalAnswering { return claudePermissionAnsweringFromPaths(paths) },
		now:               time.Now,
	}
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	assertAbsent := func(path string) {
		t.Helper()
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected %s: %v", filepath.Base(path), err)
		}
	}
	const id = "permission-0000000000000001"
	const input = `{"command":"echo <fixture>"}`
	ref := "uid:" + a.Metadata.UID
	if _, err := st.Create(agentapproval.Record{ID: id, AgentUID: a.Metadata.UID, ToolName: "Bash", ToolInput: json.RawMessage(input), Deadline: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(st.Path() + ".flock"); err != nil {
		t.Fatal(err)
	}
	before := read(st.Path())
	auditBefore := read(st.AuditPath())
	answer := projmux.AnswerApprovalRequest{Agent: ref, RequestID: id, Allow: true}
	for _, policy := range []config.AgentApprovalAnswering{config.AgentApprovalAnsweringClaude, config.AgentApprovalAnsweringProjmux} {
		if err := config.SaveAgentApprovalAnsweringFile(paths.AgentApprovalAnsweringFile(), policy); err != nil {
			t.Fatal(err)
		}
		out, _, cliErr := runRoute(t, cmd, "approval", "list", ref, "-o", "json")
		list, sdkErr := client.ListApprovals(ctx, ref)
		if cliErr != nil || sdkErr != nil || list.Answering != string(policy) || list.AgentUID != a.Metadata.UID ||
			len(list.Requests) != 1 || list.Requests[0].ID != id || out != questionJSON(t, list) {
			t.Fatalf("policy %s: CLI %q (%v), SDK %+v (%v)", policy, out, cliErr, list, sdkErr)
		}
		if policy == config.AgentApprovalAnsweringClaude {
			_, _, cliErr = runRoute(t, cmd, "approval", "answer", ref, id, "--allow")
			_, sdkErr = client.AnswerApproval(ctx, answer)
			var refusal *projmux.Refusal
			if !errors.As(sdkErr, &refusal) || refusal.Code != projmux.CodePermissionAnsweringOff || !IsUsageError(cliErr) ||
				!strings.Contains(cliErr.Error(), string(refusal.Code)) {
				t.Fatalf("policy refusal: CLI %v SDK %v", cliErr, sdkErr)
			}
		}
		if read(st.Path()) != before || read(st.AuditPath()) != auditBefore {
			t.Fatal("read or policy refusal changed approval or audit bytes")
		}
		assertAbsent(st.Path() + ".flock")
	}
	const corrupt = "{broken"
	if err := os.WriteFile(st.Path(), []byte(corrupt), 0600); err != nil {
		t.Fatal(err)
	}
	out, _, cliErr := runRoute(t, cmd, "approval", "list", ref, "-o", "json")
	_, sdkErr := client.ListApprovalsWithOptions(ctx, ref, core.ApprovalListOptions{FileOnly: true})
	for _, err := range []error{cliErr, sdkErr} {
		if !errors.Is(err, agentapproval.ErrMalformedStore) || !strings.HasPrefix(err.Error(), "agent approval list:") {
			t.Fatalf("corrupt source: %v", err)
		}
	}
	if out != "" {
		t.Fatalf("corrupt source produced a CLI list: %q", out)
	}
	assertAbsent(st.Path() + ".flock")
	for _, invoke := range []func() error{
		func() error { _, _, err := runRoute(t, cmd, "approval", "answer", ref, id, "--allow"); return err },
		func() error { _, err := client.AnswerApproval(ctx, answer); return err },
	} {
		err := invoke()
		if !errors.Is(err, agentapproval.ErrMalformedStore) || !strings.HasPrefix(err.Error(), "agent approval answer:") {
			t.Fatalf("corrupt answer: %v", err)
		}
	}
	if read(st.Path()) != corrupt || read(st.AuditPath()) != auditBefore || len(f.calls) != 0 {
		t.Fatalf("corrupt approval source or audit changed, or native control was called: %v", f.ops())
	}
}
