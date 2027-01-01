package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// The past conversation is read beside a running Agent and after it stopped.
func TestAntigravitySessionsCLIAndSDK(t *testing.T) {
	f := newProcessCreateCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	const id = "01234567-89ab-4def-8123-456789abcdef"
	script := patchFixture(t, agyOwnerFixture, "result={'protocolVersion':1}", "result={'protocolVersion':1,'agentCapabilities':{'loadSession':True}}")
	script = patchFixture(t, script, " elif method=='session/prompt':", ` elif method=='session/load':
  assert n['params']['sessionId']==sid
  for u in [dict(sessionUpdate='user_message_chunk',content=dict(type='text',text='do task')),
            dict(sessionUpdate='tool_call',toolCallId='t',title='ls',status='completed'),
            dict(sessionUpdate='agent_message_chunk',content=dict(type='text',text='done <ok>'))]:
   emit(method='session/update',params=dict(sessionId=sid,update=u))
  result={}
 elif method=='session/prompt':`)
	if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir})
	if err != nil {
		t.Fatal(err)
	}
	owner := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeAntigravity, "--profile", "none", "--", "do task"))
	run := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, f.binary, append([]string{"agent", "sessions"}, args...)...).CombinedOutput()
		return string(out), err
	}
	check := func() {
		t.Helper()
		out, err := run("list", owner.ref, "-o", "json")
		var list core.AgentSessionsList
		if err != nil || json.Unmarshal([]byte(out), &list) != nil || len(list.Sessions) != 1 || list.Sessions[0].SessionID != id || list.Sessions[0].Provider != aiModeAntigravity || list.Sessions[0].ProjectUID == "" {
			t.Fatal(out, err)
		}
		out, err = run("read", owner.ref, "-o", "json")
		var cli core.AgentConversation
		if err != nil || json.Unmarshal([]byte(out), &cli) != nil || cli.SessionID != id || len(cli.Updates) != 3 || cli.Omitted != 0 || !strings.Contains(string(cli.Updates[2]), "done <ok>") {
			t.Fatal(out, err)
		}
		sdk, err := client.ReadAgentConversation(ctx, projmux.ReadAgentConversationRequest{Agent: owner.ref, SessionID: id})
		same, marshalErr := json.Marshal(sdk)
		var fromCLI, fromSDK any
		if err != nil || marshalErr != nil || json.Unmarshal(same, &fromSDK) != nil || json.Unmarshal([]byte(out), &fromCLI) != nil || !reflect.DeepEqual(fromCLI, fromSDK) {
			t.Fatal(string(same), err)
		}
		out, err = run("read", owner.ref, "--session", id)
		if err != nil || !strings.HasPrefix(out, "[user]\ndo task\n\n[tool]\nls completed\n\n[agent]\ndone <ok>\n") {
			t.Fatalf("%q %v", out, err)
		}
	}
	processCLIUntil(t, ctx, func() bool { out, _ := run("list", owner.ref); return strings.Contains(out, id) })
	check()
	if out, err := run("read", owner.ref, "--session", "11234567-89ab-4def-8123-456789abcdef"); err == nil || !strings.Contains(out, string(projmux.CodeSessionsSessionNotFound)) {
		t.Fatal(out, err)
	}
	owner.shutdown(t)
	check()
	if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var refusal *projmux.Refusal
	if _, err := client.ReadAgentConversation(ctx, projmux.ReadAgentConversationRequest{Agent: owner.ref}); !errors.As(err, &refusal) || refusal.Code != projmux.CodeSessionsReadFailed {
		t.Fatal(err)
	}
}
