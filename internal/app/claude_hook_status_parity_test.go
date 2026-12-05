package app

import (
	"bytes"
	"context"
	"os"
	"testing"

	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// What `agent integrate claude` writes is what the SDK status reads.
func TestIntegrateClaudeAndSDKHookStatusAgree(t *testing.T) {
	home := t.TempDir()
	cmd := testAICommand(home)
	cmd.readFile = os.ReadFile
	client, err := projmux.NewClient(projmux.Options{HomeDir: home, ConfigDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	require := func(args []string, want core.ClaudeHookState) {
		t.Helper()
		if err := cmd.Run(args, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		for _, event := range []core.ClaudeHookEvent{core.ClaudeHookQuestion, core.ClaudeHookPermission} {
			got, err := client.ReadClaudeHookStatus(context.Background(), event)
			if err != nil || got.State != want {
				t.Fatalf("%v then %s: %+v %v, want %s", args, event, got, err, want)
			}
		}
	}
	require([]string{"integrate", "claude"}, core.ClaudeHookInstalled)
	require([]string{"integrate", "claude", "--remove"}, core.ClaudeHookMissing)
}
