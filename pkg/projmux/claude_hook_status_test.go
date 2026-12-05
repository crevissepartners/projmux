package projmux_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// Each event is judged on its own: what refuses the preview, another event's
// shape or a broken catalog override, leaves the status known, and a read
// writes nothing.
func TestReadClaudeHookStatus(t *testing.T) {
	c, root, path := claudeHooksClient(t)
	ctx := context.Background()
	got, err := c.ReadClaudeHookStatus(ctx, core.ClaudeHookQuestion)
	want := core.ClaudeHookStatus{Event: core.ClaudeHookQuestion, State: core.ClaudeHookUnknown, Path: path, Reason: core.ClaudeHookSettingsMissing}
	if err != nil || got != want {
		t.Fatalf("missing file: %+v %v", got, err)
	}
	writeClaudeHooksSettings(t, path, `{"hooks":{"Stop":{},"PermissionRequest":[{"hooks":[{"type":"command","command":"x # projmux-managed:claude-permission:v1"}]}]}}`)
	writeClaudeHooksSettings(t, filepath.Join(root, "config", "ai-hooks.d", "claude.json"), "{")
	if _, err := c.PreviewClaudeHooks(ctx, core.ClaudeHooksRequest{}); err == nil {
		t.Fatal("fixture does not refuse the preview")
	}
	before := snapshotTree(t, root)
	for event, state := range map[core.ClaudeHookEvent]core.ClaudeHookState{core.ClaudeHookQuestion: core.ClaudeHookMissing, core.ClaudeHookPermission: core.ClaudeHookInstalled} {
		got, err := c.ReadClaudeHookStatus(ctx, event)
		if err != nil || got != (core.ClaudeHookStatus{Event: event, State: state, Path: path}) {
			t.Fatalf("%s: %+v %v", event, got, err)
		}
	}
	if !reflect.DeepEqual(before, snapshotTree(t, root)) {
		t.Fatal("status read changed files")
	}

	_, err = c.ReadClaudeHookStatus(ctx, "Stop")
	requireClaudeHooksRefusal(t, err, projmux.CodeClaudeHookEventInvalid)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := c.ReadClaudeHookStatus(canceled, core.ClaudeHookQuestion); !errors.Is(err, context.Canceled) || got != (core.ClaudeHookStatus{}) {
		t.Fatalf("canceled: %+v %v", got, err)
	}
}
