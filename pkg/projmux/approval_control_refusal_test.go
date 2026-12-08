package projmux

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/integrations/agentcontrol"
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
