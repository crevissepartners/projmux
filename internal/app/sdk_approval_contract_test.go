package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestApprovalSDKDecodedRequestsRequireOfferedDecisions(t *testing.T) {
	for _, tc := range []struct {
		name, method, fields, kind string
		rawIDs                     []string
		decisions                  []codexappserver.ApprovalDecision
		review                     core.OfferedDecision
	}{
		{"permissions-grant-turn", "item/permissions/requestApproval",
			`,"cwd":"/fixture","permissions":{"network":{"enabled":true}}`, "permissions",
			[]string{`"7"`}, []codexappserver.ApprovalDecision{"grant-turn"}, "grant-turn"},
		{"unsupported-permissions", "item/permissions/requestApproval",
			`,"cwd":"/fixture","permissions":{"futureCapability":true}`, "permissions",
			[]string{`7`}, nil, ""},
		{"permissions-without-cwd", "item/permissions/requestApproval",
			`,"permissions":{"network":{"enabled":true}}`, "permissions",
			[]string{`7`}, nil, ""},
		{"amendment-only", "item/commandExecution/requestApproval",
			`,"command":"true","availableDecisions":["acceptWithExecpolicyAmendment"]`, "command",
			[]string{`7`}, nil, ""},
		{"raw-id-collision", "item/fileChange/requestApproval", "", "file-change",
			[]string{`7`, `"7"`}, []codexappserver.ApprovalDecision{"accept", "decline", "cancel"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests []agentPendingApproval
			for _, rawID := range tc.rawIDs {
				n := codexappserver.Notification{
					Method: tc.method, RawRequestID: json.RawMessage(rawID), RequestID: "7",
					Params: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-1","itemId":"item-7","startedAtMs":1` + tc.fields + `}`),
				}
				e, recognized, err := codexappserver.DecodeApprovalEnvelope(n)
				if err != nil || !recognized || e.RawIDKey() != rawID || e.RequestID != "7" ||
					string(e.Kind) != tc.kind || !slices.Equal(e.Decisions, tc.decisions) {
					t.Fatalf("decoded request = %+v, recognized=%t, err=%v", e, recognized, err)
				}
				requests = append(requests, agentPendingApproval{
					RequestID: e.RequestID, Kind: e.Kind, ThreadID: e.ThreadID, TurnID: e.TurnID, ItemID: e.ItemID,
					Command: e.Command, RequestCWD: e.RequestCWD, Permissions: e.Permissions, Decisions: e.Decisions,
				})
			}
			f := newCodexPermissionFixture(t, config.AgentApprovalAnsweringProjmux, requests...)
			client := codexApprovalSDK(t, f)
			ctx := context.Background()
			list, err := client.ListApprovals(ctx, codexPermissionAgentRef)
			if err != nil || len(list.Requests) != len(tc.rawIDs) {
				t.Fatalf("pending list = %+v, err=%v", list, err)
			}
			for _, pending := range list.Requests {
				if pending.ID != "7" || pending.ToolName != tc.kind || pending.Answerable == nil ||
					*pending.Answerable || len(pending.Answers) != 0 {
					t.Fatalf("pending request = %+v", pending)
				}
			}
			code := projmux.CodePermissionDecisionUnavailable
			if len(tc.rawIDs) > 1 {
				code = projmux.CodePermissionNotPending
			}
			for _, allow := range []bool{true, false} {
				out, err := client.AnswerApproval(ctx, projmux.AnswerApprovalRequest{
					Agent: codexPermissionAgentRef, RequestID: "7", Allow: allow,
				})
				requireApprovalContractRefusal(t, err, code)
				if out != (core.ApprovalReceipt{}) || !strings.Contains(err.Error(), "approval review") {
					t.Fatalf("answer allow=%t: receipt=%+v, err=%v", allow, out, err)
				}
			}
			requireNoApprovalContractAudit(t, f.approvals)

			review := projmux.ReviewApprovalRequest{Agent: codexPermissionAgentRef, RequestID: "7", Decision: "accept"}
			if tc.kind == "permissions" && tc.review == "" {
				review.Decision = "grant-turn"
			}
			_, err = client.ReviewApproval(ctx, review)
			requireApprovalContractRefusal(t, err, code)
			if got := f.reviews(); len(got) != 0 {
				t.Fatalf("refused answer or unoffered review dispatched: %+v", got)
			}
			requireNoApprovalContractAudit(t, f.approvals)
			if tc.review == "" {
				return
			}
			review.Decision = tc.review
			out, err := client.ReviewApproval(ctx, review)
			got := f.reviews()
			if err != nil || out.RequestID != "7" || out.Decision != tc.review ||
				len(got) != 1 || got[0].RequestKey != "7" || got[0].Decision != string(tc.review) {
				t.Fatalf("offered review: receipt=%+v, dispatch=%+v, err=%v", out, got, err)
			}
			requireNoApprovalContractAudit(t, f.approvals)
		})
	}
}

func TestApprovalSDKStoredDecisionPreservesCallerAndFirstAnswer(t *testing.T) {
	for _, tc := range []struct {
		name, state, event string
		allow              bool
	}{
		{"allow-once", "allowed", "allowed", true},
		{"deny", "denied", "denied", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			reg, _ := sdkResourceFixture(t)
			a := &reg.Agents[0]
			a.Spec.Provider = "claude"
			a.Status.PaneRef = "pan-alpha-zsh"
			a.Status.Phase = metadata.PhaseOffline
			state := t.TempDir()
			st := agentapproval.NewStore(state)
			record, err := st.Create(agentapproval.Record{
				ID: "permission-0000000000000001", AgentUID: a.Metadata.UID, ToolName: "Bash",
				ToolInput: json.RawMessage(`{"command":"true"}`), Deadline: time.Now().Add(time.Hour),
			})
			if err != nil {
				t.Fatal(err)
			}
			const via = "fixture-client"
			request := projmux.AnswerApprovalRequest{Agent: "reader", RequestID: record.ID, Allow: tc.allow, Via: via}
			beforeRecord := readApprovalContractFile(t, st.Path())
			beforeAudit := readApprovalContractFile(t, st.AuditPath())
			off := approvalSDKClient(t, reg, state, config.AgentApprovalAnsweringClaude, nil)
			_, err = off.AnswerApproval(ctx, request)
			requireApprovalContractRefusal(t, err, projmux.CodePermissionAnsweringOff)
			if !bytes.Equal(beforeRecord, readApprovalContractFile(t, st.Path())) ||
				!bytes.Equal(beforeAudit, readApprovalContractFile(t, st.AuditPath())) {
				t.Fatal("policy refusal changed stored requests or audit")
			}
			waiting, ok, err := st.Get(record.ID)
			if err != nil || !ok || waiting.State != agentapproval.StateWaiting || waiting.Via != "" {
				t.Fatalf("after policy refusal: record=%+v, present=%t, err=%v", waiting, ok, err)
			}

			on := approvalSDKClient(t, reg, state, config.AgentApprovalAnsweringProjmux, nil)
			out, err := on.AnswerApproval(ctx, request)
			if err != nil || out.RequestID != record.ID || out.AgentUID != a.Metadata.UID || out.State != tc.state || out.Warning != "" {
				t.Fatalf("answer: receipt=%+v, err=%v", out, err)
			}
			settled, ok, err := st.Get(record.ID)
			if err != nil || !ok || string(settled.State) != tc.state || settled.Via != via {
				t.Fatalf("stored answer: record=%+v, present=%t, err=%v", settled, ok, err)
			}
			afterRecord := readApprovalContractFile(t, st.Path())
			afterAudit := readApprovalContractFile(t, st.AuditPath())
			line := approvalContractAuditAppend(t, beforeAudit, afterAudit)
			if line.Event != tc.event || line.Via != via || line.RequestID != record.ID ||
				line.AgentUID != a.Metadata.UID || line.DecidedAt.IsZero() || !line.DecidedAt.Equal(settled.UpdatedAt) {
				t.Fatalf("decision audit = %+v", line)
			}

			// A different caller trying the opposite decision cannot rewrite the
			// first answer. The Store only appends an audit of the refused attempt.
			request.Allow, request.Via = !tc.allow, "retry-client"
			_, err = on.AnswerApproval(ctx, request)
			requireApprovalContractRefusal(t, err, projmux.CodePermissionNotPending)
			if !bytes.Equal(afterRecord, readApprovalContractFile(t, st.Path())) {
				t.Fatal("retry changed stored requests")
			}
			line = approvalContractAuditAppend(t, afterAudit, readApprovalContractFile(t, st.AuditPath()))
			if line.Event != "refused" || line.Via != "retry-client" || line.RequestID != record.ID ||
				line.AgentUID != a.Metadata.UID || line.Reason != tc.state || !line.DecidedAt.IsZero() {
				t.Fatalf("retry audit = %+v", line)
			}
		})
	}
}

func requireApprovalContractRefusal(t *testing.T, err error, code projmux.Code) {
	t.Helper()
	var refusal *projmux.Refusal
	if !errors.As(err, &refusal) || refusal.Code != code {
		t.Fatalf("refusal = %v, want %q", err, code)
	}
}

func requireNoApprovalContractAudit(t *testing.T, st *agentapproval.Store) {
	t.Helper()
	if _, err := os.Stat(st.AuditPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no answer audit file, stat err=%v", err)
	}
}

func readApprovalContractFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func approvalContractAuditAppend(t *testing.T, before, after []byte) agentapproval.AuditLine {
	t.Helper()
	added, ok := bytes.CutPrefix(after, before)
	var line agentapproval.AuditLine
	if !ok || json.Unmarshal(added, &line) != nil {
		t.Fatalf("expected existing audit unchanged and exactly one appended record, suffix=%q", added)
	}
	return line
}
