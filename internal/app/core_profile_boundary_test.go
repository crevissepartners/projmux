package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	"github.com/crevissepartners/projmux/pkg/projmux"
)

func TestCodexPolicyMismatchReasonTextDoesNotConferTypedIdentity(t *testing.T) {
	cause := &codexappserver.PolicyMismatchError{Method: "thread/start"}
	typed := fmt.Errorf("create agent: %w", cause)
	textOnly := errors.New(typed.Error())
	if !strings.Contains(typed.Error(), projmux.CodexThreadPolicyMismatchReason) ||
		!errors.Is(typed, projmux.ErrCodexThreadPolicyMismatch) ||
		errors.Is(textOnly, projmux.ErrCodexThreadPolicyMismatch) {
		t.Fatalf("typed %v; text %v", typed, textOnly)
	}
	var mismatch *codexappserver.PolicyMismatchError
	if !errors.As(typed, &mismatch) || mismatch != cause || errors.As(textOnly, &mismatch) {
		t.Fatal("policy mismatch type should be recoverable only from the error chain")
	}
}
