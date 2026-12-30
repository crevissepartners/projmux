package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
)

const agyOwnerFixture = `#!/usr/bin/env python3
import json,sys
assert sys.argv[1:]==['acp']
sid='01234567-89ab-4def-8123-456789abcdef'
def emit(**args): print(json.dumps(dict(jsonrpc='2.0',**args)),flush=True)
for line in sys.stdin:
 n=json.loads(line)
 method=n['method']
 if method=='initialize': result={'protocolVersion':1}
 elif method=='session/new':result={'sessionId':sid}
 elif method=='session/prompt':
  assert n['params']['sessionId']==sid
  text=n['params']['prompt'][0]['text']
  emit(method='session/update',params=dict(sessionId=sid,update=dict(sessionUpdate='agent_message_chunk',content=dict(type='text',text=text))))
  if text=='hold':continue
  result={'stopReason':'end_turn'}
 else: sys.exit(2)
 emit(id=n['id'],result=result)
`

func TestAntigravityOwner(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	root := codexHostMoveFixtureShortState(t, shortTempDomain(t))
	path := intmetadata.PathFor(filepath.Join(root, "state", "projmux"))
	store := intmetadata.NewStore(path)
	reg, uid, paneID := processDeleteFixture(t, aiModeAntigravity)
	pane, _ := reg.Pane(paneID)
	b := processSchemaBinding(pane.Status.ProcessSession.Binding)
	pane.Status.Activation = coremetadata.PaneActivation{}
	agent, _ := reg.Agent(uid)
	agent.Status.Phase = coremetadata.PhasePending
	if _, err := store.Update(func(r *coremetadata.Registry) error { *r = reg.Clone(); return nil }); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(root, "agy")
	if err := os.WriteFile(exe, []byte(agyOwnerFixture), 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + root, "PATH=" + os.Getenv("PATH"), "PMX_TEST_PROCESS_CODEX_CHILD=1", "GORACE=atexit_sleep_ms=0"}
	supervisor := processhost.Command{Path: os.Args[0], Args: []string{"internal", "codex-process-test-supervisor"}, Env: env}
	host, err := processhost.NewHost(b.Host, supervisor, (&createCommand{}).processCreateTransactions(path), processhost.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	launch := processhost.Launch{Binding: b, Command: processhost.AntigravityCommand(exe, root, env)}
	handle, err := startProcessAntigravity(ctx, host, launch, processhost.AntigravityConfig{Instructions: "profile"}, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = handle.Stop(b); _, _ = handle.Wait(ctx, b) }()
	current, err := store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	activation, _, ok := current.CurrentProcessActivation(metadataProcessBinding(b))
	if !ok {
		t.Fatal("missing activation")
	}
	observer := runtimeservice.ProcessObserver{Ctx: ctx, Binding: b, Registry: current, RegistryPath: path}
	if snap, err := observer.Observe(b); err != nil || snap.State != "ready" {
		t.Fatal(snap, err)
	}
	socket := processHostSocket(aiModeAntigravity, path, b.Pane, b.Generation)
	inode, err := localipc.InspectOwnedSocket(socket)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := handle.Observe(b)
	auth := processhost.Authority{Binding: b, Session: snap.Session, Connection: snap.Connection}
	call := func(action, op, text string, a processhost.Authority) processForegroundResult {
		t.Helper()
		req := processHostRequest(aiModeAntigravity, nil, &processForegroundRequest{Authority: a, Action: action, Operation: op, Prompt: text})
		res, err := callProcessForeground(ctx, socket, inode, activation.HostProcess, req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	bad := auth
	bad.Binding.Generation = "foreign"
	if !call("stop", "", "", bad).Stale {
		t.Fatal("stale stop accepted")
	}
	bad = auth
	bad.Session = "foreign"
	if !call("turn", "first", "wrong", bad).Stale {
		t.Fatal("stale turn accepted")
	}
	if err := handle.Turn(ctx, auth, "oversized", strings.Repeat("a", 1<<20)); err == nil {
		t.Fatal("accepted oversized input")
	}
	for _, item := range []struct{ op, text string }{{"first", "task"}, {"second", "next"}} {
		if !call("turn", item.op, item.text, auth).Accepted {
			t.Fatal(item)
		}
		for {
			changed, err := handle.Changed(b)
			if err != nil {
				t.Fatal(err)
			}
			s, err := handle.Observe(b)
			if err != nil || s.State != "ready" {
				t.Fatal(s, err)
			}
			if s.Turn == "" {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-changed:
			}
		}
	}
	batch, err := observer.ReadProcessHostEvents(0)
	if err != nil {
		t.Fatal(err)
	}
	var updates []string
	var results int
	for _, e := range batch.Events {
		if e.Kind == "provider-event" {
			updates = append(updates, string(e.Raw))
		}
		if e.Kind == "turn-result" {
			results++
			if results != len(updates) {
				t.Fatal("event ordering")
			}
		}
	}
	if len(updates) != 2 || results != 2 || !strings.Contains(updates[0], `profile\n\ntask`) || strings.Contains(updates[1], "profile") || !strings.Contains(updates[1], "next") {
		t.Fatal(updates, results)
	}
	if !call("turn", "second", "duplicate", auth).Stale || !call("turn", "third", "hold", auth).Accepted || !call("turn", "fourth", "busy", auth).Busy {
		t.Fatal("wrong admission")
	}
	active, _ := current.Agent(b.Agent)
	if err := mutationruntime.CallProcessAgentStop(ctx, path, current, *active); err != nil {
		t.Fatal("stop refused", err)
	}
	end, err := handle.Wait(ctx, b)
	if err != nil || end.Exit == nil || end.Failure != "" {
		t.Fatal(end, err)
	}
	if _, err := os.Stat(socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("lease remains", err)
	}
}
