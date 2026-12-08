package projmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/integrations/agentcontrol"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

type approvalRefusalControl struct{ err error }

func (c approvalRefusalControl) ListApprovals(context.Context, string) ([]core.PendingApproval, error) {
	return nil, c.err
}

func (approvalRefusalControl) ReviewApproval(context.Context, string, string, core.OfferedDecision) error {
	panic("list must not submit a decision")
}

func TestApprovalControlRefusalAtSDKBoundary(t *testing.T) {
	fixture, _, agent := approvalShapeFixture(t, "codex", config.AgentApprovalAnsweringProjmux)
	root := t.TempDir()
	const unknownCode = "fixture-unlisted-code"
	const unknownMessage = "fixture unlisted detail"
	unknown := &agentcontrol.Refusal{Code: unknownCode, Message: unknownMessage}
	known := &agentcontrol.Refusal{Code: "stale-epoch", Message: "fixture known detail"}
	for _, tc := range []struct {
		name        string
		input       error
		code        Code
		wantMessage string
	}{
		{"unknown", unknown, CodePermissionControlUnavailable, ""},
		{"unknown wrapped", fmt.Errorf("fixture wrapper: %w", unknown), CodePermissionControlUnavailable, ""},
		{"known", known, CodeControlStaleEpoch, "agent approval list: fixture known detail (stale-epoch)"},
		{"known wrapped", fmt.Errorf("fixture wrapper: %w", known), CodeControlStaleEpoch, "agent approval list: fixture wrapper: fixture known detail (stale-epoch)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, err := NewClient(Options{
				HomeDir: root, ConfigDir: fixture.paths.ConfigDir, StateDir: fixture.paths.StateDir,
				SocketPath: filepath.Join(root, "absent.sock"), ApprovalControl: approvalRefusalControl{err: tc.input},
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.ListApprovals(context.Background(), "uid:"+agent)
			var refusal *Refusal
			if !errors.As(err, &refusal) || refusal.Code != tc.code {
				t.Fatalf("got %v, want typed refusal %q", err, tc.code)
			}
			message := err.Error()
			if tc.wantMessage != "" {
				if message != tc.wantMessage {
					t.Errorf("public error = %q, want %q", message, tc.wantMessage)
				}
				return
			}
			for _, detail := range []string{unknownCode, unknownMessage} {
				if strings.Contains(message, detail) {
					t.Errorf("public error %q exposes %q", message, detail)
				}
			}
			if message == "" {
				t.Error("expected a public error message")
			}
		})
	}
}

type answerRefusalControl struct {
	listErr, reviewErr error
	reviews            int
}

func (c *answerRefusalControl) ListApprovals(context.Context, string) ([]core.PendingApproval, error) {
	if c.listErr != nil {
		return nil, c.listErr
	}
	return []core.PendingApproval{{RequestID: "fixture", Decisions: []core.OfferedDecision{"accept"}}}, nil
}

func (c *answerRefusalControl) ReviewApproval(context.Context, string, string, core.OfferedDecision) error {
	c.reviews++
	return c.reviewErr
}

func TestAnswerApprovalControlRefusalPreservesDeliveryWarning(t *testing.T) {
	const unknownCode = "fixture-answer-code"
	const unknownMessage = "fixture answer detail"
	const wrapper = "fixture wrapper"
	const warning = "; the decision may or may not have reached Codex"
	// An injected warning-shaped suffix must not turn a pre-dispatch refusal
	// into the SDK's trusted post-dispatch warning.
	unknown := fmt.Errorf("%s: %w%s", wrapper, &agentcontrol.Refusal{Code: unknownCode, Message: unknownMessage}, warning)
	known := &agentcontrol.Refusal{Code: "stale-epoch", Message: "fixture known detail"}
	for _, tc := range []struct {
		name        string
		listErr     error
		reviewErr   error
		code        Code
		wantMessage string
		wantReviews int
	}{
		{"before dispatch", unknown, nil, CodePermissionControlUnavailable, "permission control unavailable", 0},
		{"after dispatch", nil, unknown, CodePermissionControlUnavailable, "permission control unavailable" + warning, 1},
		{"known after dispatch", nil, known, CodeControlStaleEpoch, "agent approval answer: fixture known detail (stale-epoch)" + warning, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture, _, agent := approvalShapeFixture(t, "codex", config.AgentApprovalAnsweringProjmux)
			root := t.TempDir()
			control := &answerRefusalControl{listErr: tc.listErr, reviewErr: tc.reviewErr}
			client, err := NewClient(Options{
				HomeDir: root, ConfigDir: fixture.paths.ConfigDir, StateDir: fixture.paths.StateDir,
				SocketPath: filepath.Join(root, "absent.sock"), ApprovalControl: control,
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.AnswerApproval(context.Background(), AnswerApprovalRequest{Agent: "uid:" + agent, RequestID: "fixture", Allow: true})
			var refusal *Refusal
			if !errors.As(err, &refusal) || refusal.Code != tc.code {
				t.Fatalf("got %v, want typed refusal %q", err, tc.code)
			}
			if got := err.Error(); got != tc.wantMessage {
				t.Errorf("public error = %q, want %q", got, tc.wantMessage)
			}
			if tc.code == CodePermissionControlUnavailable {
				for _, detail := range []string{unknownCode, unknownMessage, wrapper} {
					if strings.Contains(err.Error(), detail) {
						t.Errorf("public error %q exposes %q", err.Error(), detail)
					}
				}
			}
			audit, readErr := os.ReadFile(agentapproval.NewStore(fixture.paths.StateDir).AuditPath())
			if readErr != nil && !(tc.wantReviews == 0 && errors.Is(readErr, os.ErrNotExist)) {
				t.Fatal(readErr)
			}
			if lines := strings.Count(string(audit), "\n"); control.reviews != tc.wantReviews || lines != tc.wantReviews {
				t.Errorf("got %d dispatches and %d audit rows, want %d each", control.reviews, lines, tc.wantReviews)
			}
		})
	}
}
