package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/agentguidance"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/notify"
	"github.com/crevissepartners/projmux/internal/core/persona"
	"github.com/crevissepartners/projmux/internal/core/profile"
	"github.com/crevissepartners/projmux/internal/core/projectlinks"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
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
	t.Run("text", func(t *testing.T) { testAntigravityOwner(t, false) })
	t.Run("images", func(t *testing.T) { testAntigravityOwner(t, true) })
}

type agyAuthorityProbe struct{}

func testAntigravityOwner(t *testing.T, images bool) {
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
	script := patchFixture(t, agyOwnerFixture, "  if text=='hold':continue", `  if text=='hold':
   emit(method='elicitation/create',id=702,params=dict(sessionId=sid,mode='form',message='Name?',requestedSchema=dict(type='object',properties=dict(q1=dict(type='string')))))
   continue
  if text in ('accept-form','other-form','decline-form','expire-form'):
   options=[{'title':'Blue','const':'b'},{'title':'Red','const':'r'}]
   fields=dict(q1=dict(type='string',oneOf=options),q1_other=dict(type='string'),q2=dict(type='array',items=dict(anyOf=options)))
   emit(method='elicitation/create',id=701,params=dict(sessionId=sid,mode='form',message='Colors?',requestedSchema=dict(type='object',properties=fields)))
   answer=json.loads(next(sys.stdin))
   expected={'accept-form':dict(action='accept',content=dict(q1='r',q2=['b','r'])),
             'other-form':dict(action='accept',content=dict(q1_other='Red',q2=['r'])),
             'decline-form':dict(action='decline'),'expire-form':dict(action='cancel')}
   assert answer['id']==701 and answer['result']==expected[text]
  if text in ('oversize','escaped'):
   title='A'*40000 if text=='oversize' else '<'*6000
   emit(method='session/request_permission',id='private-id',params=dict(sessionId=sid,toolCall=dict(toolCallId='private-tool',title=title),options=[dict(optionId='deny',name='Deny',kind='reject_once')]))
   answer=json.loads(next(sys.stdin))
   assert answer['id']=='private-id' and answer['result']==dict(outcome=dict(outcome='cancelled'))
  if text in ('expire','closed','mismatch','gone','unoffered'):
   emit(method='session/request_permission',id='same-id',params=dict(sessionId=sid,toolCall=dict(toolCallId='edit',title='   ' if text=='closed' else 'Demo'),options=[dict(optionId='allow-now',name='Once',kind='allow_once')]))
   if text!='gone':
    answer=json.loads(next(sys.stdin))
    assert answer['id']=='same-id' and answer['result']==dict(outcome=dict(outcome='cancelled'))
   else:
    assert json.loads(next(sys.stdin))['method']=='session/cancel'
    assert json.loads(next(sys.stdin))['result']==dict(outcome=dict(outcome='cancelled'))
  if text in ('allow','deny'):
   options=[dict(optionId='forever',name='Allow',kind='allow_always'),dict(optionId='deny-now',name='Deny',kind='reject_once')]
   if text=='allow': options.append(dict(optionId='allow-now',name='Once',kind='allow_once'))
   emit(method='session/request_permission',id='same-id',params=dict(sessionId=sid,toolCall=dict(toolCallId='edit',title='A'*28000 if text=='allow' else '<'*5000,rawInput=dict(path='demo')),options=options))
   answer=json.loads(next(sys.stdin))
   assert answer['id']=='same-id' and answer['result']==dict(outcome=dict(outcome='selected',optionId=text+'-now'))`)
	if images {
		script = patchFixture(t, script, "{'protocolVersion':1}", "{'protocolVersion':1,'agentCapabilities':{'promptCapabilities':{'image':True}}}")
		script = patchFixture(t, script, "for line in sys.stdin:", `import os,time,base64
while True:
 line=sys.stdin.buffer.readline(131072)
 if not line:break
 if not line.endswith(b'\n'):
  open("receiving","w").close()
  while not os.path.exists("continue"):time.sleep(.005)
  line+=sys.stdin.buffer.readline()`)
		script = patchFixture(t, script, "  text=n", `  blocks=n['params']['prompt']
  assert len(blocks)==3 and blocks[0]['text']=='profile\n\nlook'
  assert base64.b64decode(blocks[1]['data'])==b'GIF89a'+bytes(1<<20)
  assert base64.b64decode(blocks[2]['data'])==b'\xff\xd8\xff'
  open('verified','w').close()
  text=n`)
	}
	if err := os.WriteFile(exe, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + root, "PATH=" + os.Getenv("PATH"), "PMX_TEST_PROCESS_CODEX_CHILD=1", "GORACE=atexit_sleep_ms=0"}
	supervisor := processhost.Command{Path: os.Args[0], Args: []string{"internal", "codex-process-test-supervisor"}, Env: env}
	tx := (&createCommand{}).processCreateTransactions(path)
	currentCheck := tx.Current
	tx.Current = func(ctx context.Context, binding processhost.Binding) error {
		if n, ok := ctx.Value(agyAuthorityProbe{}).(*int); ok {
			*n++
			if *n == 2 {
				return processhost.ErrNotJudged
			}
		}
		return currentCheck(ctx, binding)
	}
	host, err := processhost.NewHost(b.Host, supervisor, tx, processhost.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	launch := processhost.Launch{Binding: b, Command: processhost.AntigravityCommand(exe, root, env)}
	handle, err := startProcessAntigravity(ctx, host, launch, processhost.AntigravityConfig{Instructions: "profile", Permissions: !images, Questions: !images}, path, nil)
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
	if snap, err := observer.ObserveHostView(b, activation, aiModeAntigravity); err != nil || snap.State != "ready" || slices.Contains(snap.Actions, "respond") == images {
		t.Fatal(snap, err)
	}
	if images {
		socket := processHostSocket(aiModeAntigravity, path, b.Pane, b.Generation)
		inode, err := localipc.InspectOwnedSocket(socket)
		if err != nil {
			t.Fatal(err)
		}
		denied, err := callProcessForeground(ctx, socket, inode, activation.HostProcess, processHostRequest(aiModeAntigravity, nil, &processForegroundRequest{Authority: processhost.Authority{Binding: b, Session: "01234567-89ab-4def-8123-456789abcdef", Connection: b.Operation}, Action: "respond"}))
		if err != nil || !denied.Unsupported {
			t.Fatal(denied, err)
		}
		var stalled []*net.UnixConn
		for range 4 {
			conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: socket, Net: "unix"})
			if err != nil {
				t.Fatal(err)
			}
			stalled = append(stalled, conn)
			defer conn.Close()
			if _, err := conn.Write([]byte{0}); err != nil {
				t.Fatal(err)
			}
		}
		start := time.Now()
		if _, err := observer.Observe(b); err != nil || time.Since(start) > 2*time.Second {
			t.Fatal("observation blocked by incomplete image requests", err)
		}
		for _, conn := range stalled {
			_ = conn.CloseWrite()
			_ = conn.SetReadDeadline(time.Now().Add(time.Second))
			var reply processForegroundResult
			if err := localipc.ReadJSON(conn, &reply); err == nil && !reply.Busy {
				t.Fatal("truncated request accepted")
			}
		}
		active, _ := current.Agent(b.Agent)
		call := func(data [][]byte) (mutationruntime.TurnResult, error) {
			return mutationruntime.CallProcessTurn(ctx, path, store.LoadReadOnly, current, *active, mutationruntime.TurnRequest{Action: "start", Text: "look", Images: data})
		}
		if out, err := call([][]byte{[]byte("not image")}); err == nil || out.Accepted || out.OutcomeUnknown {
			t.Fatal(out, err)
		}
		done := make(chan error, 1)
		go func() {
			out, err := call([][]byte{append([]byte("GIF89a"), make([]byte, 1<<20)...), {255, 216, 255}})
			if err == nil && !out.Accepted {
				err = errors.New("image prompt not accepted")
			}
			done <- err
		}()
		processCLIUntil(t, ctx, func() bool {
			if _, err := os.Stat(filepath.Join(root, "receiving")); err == nil {
				return true
			}
			select {
			case err := <-done:
				t.Fatal("early return", err)
			default:
			}
			return false
		})
		if snap, err := observer.Observe(b); err != nil || snap.Turn != "" || snap.State != "ready" {
			t.Fatal(snap, err)
		}
		if out, err := call([][]byte{[]byte("GIF89a")}); !errors.Is(err, processhost.ErrBusy) || out.Accepted || out.OutcomeUnknown {
			t.Fatal("concurrent image", out, err)
		}
		if err := os.WriteFile(filepath.Join(root, "continue"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		processCLIUntil(t, ctx, func() bool { _, err := os.Stat(filepath.Join(root, "verified")); return err == nil })
		return
	}
	target, _ := current.Agent(b.Agent)
	refused, refusal := mutationruntime.CallProcessTurn(ctx, path, store.LoadReadOnly, current, *target, mutationruntime.TurnRequest{Action: "start", Text: "never", Images: [][]byte{[]byte("GIF89a")}})
	var failure *mutationruntime.TurnFailure
	if !errors.As(refusal, &failure) || failure.Code != "turn-provider-unsupported" || refused.Accepted || refused.OutcomeUnknown {
		t.Fatal(refused, refusal)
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
	var previous processForegroundRequest
	for _, decision := range []string{"allow", "deny"} {
		if !call("turn", decision, decision, auth).Accepted {
			t.Fatal("start", decision)
		}
		var pending processhost.Request
		processCLIUntil(t, ctx, func() bool {
			s, err := handle.Observe(b)
			if err != nil || s.State != "ready" {
				t.Fatal(s, err)
			}
			if len(s.Pending) != 1 {
				return false
			}
			pending = s.Pending[0]
			events, err := observer.ReadProcessHostEvents(s.Sequence - 1)
			if err != nil || len(events.Events) != 1 || !reflect.DeepEqual(events.Events[0].Request, &pending) {
				t.Fatal("permission event missing or truncated", err)
			}
			return true
		})
		title := strings.Repeat("A", 28000)
		if decision == "deny" {
			title = strings.Repeat("<", 5000)
		}
		var content struct{ ToolCall struct{ Title string } }
		if json.Unmarshal(pending.Input, &content) != nil || content.ToolCall.Title != title {
			t.Fatal("missing full tool title")
		}
		answer := func(r processForegroundRequest) processForegroundResult {
			t.Helper()
			out, err := callProcessForeground(ctx, socket, inode, activation.HostProcess, processHostRequest(aiModeAntigravity, nil, &r))
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		req := processForegroundRequest{Authority: auth, Action: "respond", Token: processForegroundToken{Request: pending, Input: pending.Input}, Response: processhost.Response{Allow: true}}
		for _, change := range []func(*processForegroundRequest){
			func(r *processForegroundRequest) { r.Authority.Binding.Generation = "stale" },
			func(r *processForegroundRequest) { r.Authority.Connection = "other" },
			func(r *processForegroundRequest) { r.Authority.Session = "other" },
			func(r *processForegroundRequest) { r.Token.Turn = "other" },
			func(r *processForegroundRequest) { r.Token.ID = "same-id" },
			func(r *processForegroundRequest) { r.Token.Input = []byte("{}") },
			func(r *processForegroundRequest) { r.Response.Deny = "conflict" },
			func(r *processForegroundRequest) { r.Response.Allow = false },
		} {
			wrong := req
			change(&wrong)
			if !answer(wrong).Stale {
				t.Fatal("accepted invalid answer")
			}
		}
		if decision == "deny" {
			if !answer(previous).Stale || !answer(req).Stale {
				t.Fatal("accepted prior token or persistent grant")
			}
			req.Response = processhost.Response{Deny: "no"}
		}
		if !answer(req).Accepted || !answer(req).Stale {
			t.Fatal("wrong answer admission", decision)
		}
		previous = req
		processCLIUntil(t, ctx, func() bool {
			s, err := handle.Observe(b)
			if err != nil || s.State != "ready" {
				t.Fatal(s, err)
			}
			return s.Turn == "" && len(s.Pending) == 0
		})
	}
	formNow := time.Now().UTC()
	formClock := func() time.Time { return formNow }
	formStore := agentquestion.NewAntigravityStore(root).WithClock(formClock)
	forms := &agyProcessControl{handle: handle, binding: b, questions: formStore, questionWindow: time.Minute, now: formClock}
	processQuestionCallbacks.Store(b, processQuestionCallback(forms.exactQuestions))
	for _, op := range []string{"accept-form", "other-form", "decline-form", "expire-form"} {
		if !call("turn", op, op, auth).Accepted {
			t.Fatal(op)
		}
		var token processhost.Request
		processCLIUntil(t, ctx, func() bool {
			snap, err := handle.Observe(b)
			if err != nil || snap.State != "ready" {
				t.Fatal(snap, err)
			}
			if len(snap.Pending) != 1 {
				return false
			}
			token = snap.Pending[0]
			return true
		})
		if token.Kind != "question" || token.Turn != op {
			t.Fatal(token)
		}
		if err := forms.syncControls(ctx); err != nil {
			t.Fatal(err)
		}
		id := processControlID(b, token)
		saved, found, err := formStore.Get(id)
		if err != nil || !found || saved.Provider != aiModeAntigravity || saved.State != agentquestion.StateWaiting || saved.RequestID != token.ID || !saved.Deadline.Equal(formNow.Add(time.Minute)) {
			t.Fatal("missing saved form", saved, err)
		}
		prompts, err := saved.ParsedQuestions()
		if err != nil || len(prompts) != 2 || !prompts[0].IsOther || prompts[0].Question != "Colors?" || !prompts[1].MultiSelect || len(prompts[1].Options) != 2 || prompts[1].Options[0].Label != "Blue" || bytes.Contains(saved.Questions, []byte(`"b"`)) {
			t.Fatal(prompts, err)
		}
		if op == "accept-form" {
			receipt, err := formStore.BeginDirect(saved)
			if err != nil {
				t.Fatal(err)
			}
			formNow = formNow.Add(time.Second)
			if err := formStore.ReopenDirect(receipt); err != nil {
				t.Fatal(err)
			}
		}
		if err := forms.syncControls(ctx); err != nil {
			t.Fatal(err)
		}
		req := processForegroundRequest{Authority: auth, Action: "respond", Token: processForegroundToken{Request: token, Input: token.Input}, Response: processhost.Response{Answers: map[string]string{"q1": `["Red"]`, "q2": `["Blue","Red"]`}}}
		answer := func(r processForegroundRequest) processForegroundResult {
			t.Helper()
			out, err := callProcessForeground(ctx, socket, inode, activation.HostProcess, processHostRequest(aiModeAntigravity, nil, &r))
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		for _, change := range []func(*processForegroundRequest){
			func(r *processForegroundRequest) { r.Authority.Binding.Generation = "old" },
			func(r *processForegroundRequest) { r.Authority.Session = "other" },
			func(r *processForegroundRequest) { r.Token.Turn = "old" },
			func(r *processForegroundRequest) { r.Token.Kind = "permission" },
			func(r *processForegroundRequest) { r.Token.Input = []byte("{}") },
		} {
			wrong := req
			change(&wrong)
			if got := answer(wrong); !got.Stale || got.InvalidAnswer || got.Accepted {
				t.Fatal("expected stale question", op, got)
			}
		}
		for _, response := range []processhost.Response{
			{},
			{Allow: true, Answers: req.Response.Answers},
			{Deny: "decline", Answers: req.Response.Answers},
			{Deny: "no"},
			{Answers: map[string]string{"q1": `["r"]`, "q2": `["Blue"]`}},
		} {
			wrong := req
			wrong.Response = response
			if got := answer(wrong); !got.InvalidAnswer || got.Stale || got.Accepted || got.Busy || got.Closed || got.Unjudged || got.Unsupported {
				t.Fatal("expected invalid answer", op, got)
			}
		}
		for _, change := range []func(*processForegroundRequest){
			func(r *processForegroundRequest) { r.Selections = map[int]agentquestion.Selection{} },
			func(r *processForegroundRequest) { r.Decision = "allow" },
			func(r *processForegroundRequest) { r.Prompt = "mixed" },
		} {
			bad := req
			change(&bad)
			if got := answer(bad); !got.InvalidAnswer || got.Stale || got.Accepted {
				t.Fatal("mixed question", got)
			}
		}
		switch op {
		case "other-form":
			req.Response.Answers = map[string]string{"q1_other": `["Red"]`, "q2": `["Red"]`}
		case "decline-form":
			req.Response = processhost.Response{Deny: "decline"}
		}
		if op == "expire-form" {
			formNow = formNow.Add(30 * time.Second)
			if err := os.Rename(formStore.Path(), formStore.Path()+".old"); err != nil {
				t.Fatal(err)
			}
			if err := forms.syncControls(ctx); err != nil {
				t.Fatal(err)
			}
			again, found, err := formStore.Get(id)
			if err != nil || !found || !reflect.DeepEqual(again, saved) {
				t.Fatal("deadline reset", again, err)
			}
			if err := os.WriteFile(formStore.Path(), []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := forms.syncControls(ctx); !savedQuestionsUnreadable(err) {
				t.Fatal("missing store failure", err)
			}
			formNow = saved.Deadline
			if err := forms.syncControls(ctx); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(formStore.Path()+".old", formStore.Path()); err != nil {
				t.Fatal(err)
			}
		} else if !answer(req).Accepted {
			t.Fatal(op)
		}
		if got := answer(req); !got.Stale || got.InvalidAnswer || got.Accepted {
			t.Fatal("expected stale replay", got)
		}
		processCLIUntil(t, ctx, func() bool {
			snap, err := handle.Observe(b)
			if err != nil || snap.State != "ready" {
				t.Fatal(snap, err)
			}
			return snap.Turn == "" && len(snap.Pending) == 0
		})
		if err := forms.syncControls(ctx); err != nil {
			t.Fatal(err)
		}
		closed, found, err := formStore.Get(id)
		if err != nil || (op != "expire-form" && (!found || closed.State != agentquestion.StateClosed || closed.Disposition != string(agentquestion.CloseReasonAnsweredDirect))) || len(forms.forms) != 0 {
			t.Fatal("unclosed form", closed, err)
		}
	}
	for _, tc := range []struct{ text, reason string }{
		{"oversize", "permission request exceeds 32 KiB"},
		{"escaped", "permission request exceeds 32 KiB after encoding"},
	} {
		before, err := handle.Observe(b)
		if err != nil || !call("turn", tc.text, tc.text, auth).Accepted {
			t.Fatal(tc.text, err)
		}
		processCLIUntil(t, ctx, func() bool {
			batch, err := observer.ReadProcessHostEvents(before.Sequence)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, e := range batch.Events {
				if e.Request != nil {
					t.Fatal("oversized permission retained")
				}
				if e.Kind == "permission-rejected" {
					found = string(e.Raw) == `{"reason":"`+tc.reason+`"}`
				}
				if e.Kind == "turn-result" {
					if !found {
						t.Fatal("missing or unsafe rejection reason", tc.text)
					}
					return true
				}
			}
			return false
		})
	}
	owner := testAgySavedApprovals(t, ctx, path, handle, auth)
	questions := agentquestion.NewAntigravityStore(filepath.Dir(filepath.Dir(path)))
	ask := func(q processQuestionRequest) processForegroundResult {
		t.Helper()
		q.Binding = b
		out, err := callProcessForeground(ctx, socket, inode, activation.HostProcess, claudeProcessCheck{Questions: &q})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	pendingForm := func() string {
		t.Helper()
		processCLIUntil(t, ctx, func() bool {
			snap, err := handle.Observe(b)
			if err != nil || snap.State != "ready" {
				t.Fatal(snap, err)
			}
			return len(snap.Pending) == 1
		})
		if err := owner.syncControls(ctx); err != nil {
			t.Fatal(err)
		}
		out := ask(processQuestionRequest{})
		if !out.Accepted || len(out.Questions) != 1 || !out.Questions[0].CanAnswer || !out.Questions[0].CanDecline {
			t.Fatal(out)
		}
		return out.Questions[0].QuestionID
	}
	for _, op := range []string{"accept-form", "other-form", "decline-form"} {
		if !call("turn", "saved-"+op, op, auth).Accepted {
			t.Fatal(op)
		}
		id := pendingForm()
		before, found, err := questions.Get(id)
		if err != nil || !found {
			t.Fatal(err)
		}
		q := processQuestionRequest{QuestionID: id, Selections: map[int]agentquestion.Selection{0: {Labels: []string{"Blue", "Red"}}, 1: {Labels: []string{"Blue", "Red"}}}}
		if got := ask(q); !got.InvalidAnswer || got.Accepted || got.Stale {
			t.Fatal(got)
		}
		for _, bad := range []processQuestionRequest{{QuestionID: id}, {QuestionID: id, Action: "decline", Selections: q.Selections}, {QuestionID: id, Action: "unknown", Selections: q.Selections}} {
			if got := ask(bad); !got.InvalidAnswer || got.Accepted || got.Stale {
				t.Fatal(got)
			}
		}
		if after, _, err := questions.Get(id); err != nil || !reflect.DeepEqual(after, before) {
			t.Fatal("invalid answer changed saved record", after, err)
		}
		switch op {
		case "accept-form":
			q.Selections[0] = agentquestion.Selection{Labels: []string{"Red"}}
		case "other-form":
			q.Selections[0] = agentquestion.Selection{HasText: true, Text: "Red"}
			q.Selections[1] = agentquestion.Selection{Labels: []string{"Red"}}
		case "decline-form":
			q.Action = "decline"
			q.Selections = nil
		}
		if got := ask(q); !got.Accepted {
			t.Fatal(op, got)
		}
		if got := ask(q); !got.Stale || got.Accepted {
			t.Fatal("replayed", got)
		}
		processCLIUntil(t, ctx, func() bool {
			snap, err := handle.Observe(b)
			if err != nil || snap.State != "ready" {
				t.Fatal(snap, err)
			}
			return snap.Turn == ""
		})
		if err := owner.syncControls(ctx); err != nil {
			t.Fatal(err)
		}
		if after, _, err := questions.Get(id); err != nil || after.State != agentquestion.StateClosed || len(after.Answers) != 0 {
			t.Fatal(after, err)
		}
	}
	if !call("turn", "second", "duplicate", auth).Stale || !call("turn", "third", "hold", auth).Accepted || !call("turn", "fourth", "busy", auth).Busy {
		t.Fatal("wrong admission")
	}
	for _, wrong := range []processhost.Authority{bad, auth} {
		turn := "third"
		if wrong == auth {
			turn = "second"
		}
		if err := handle.Interrupt(ctx, wrong, turn); !errors.Is(err, processhost.ErrStale) {
			t.Fatalf("foreign interrupt: %v", err)
		}
	}
	stopID := pendingForm()
	active, _ := current.Agent(b.Agent)
	if err := mutationruntime.CallProcessAgentStop(ctx, path, current, *active); err != nil {
		t.Fatal("stop refused", err)
	}
	end, err := handle.Wait(ctx, b)
	if err != nil || end.Exit == nil || end.Failure != "" {
		t.Fatal(end, err)
	}
	_ = owner.syncControls(ctx)
	if stopped, found, err := questions.Get(stopID); err != nil || !found || stopped.State != agentquestion.StateClosed || stopped.Disposition != string(agentquestion.CloseReasonTurnEnded) {
		t.Fatal("pending after stop", stopped, err)
	}
	if _, ok := processQuestionCallbacks.Load(b); ok {
		t.Fatal("callback still installed")
	}
	if _, err := os.Stat(socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("lease remains", err)
	}
}

func TestAntigravityCreateCLI(t *testing.T) {
	for _, mode := range []string{"foreground", "detach", "inferred"} {
		t.Run(mode, func(t *testing.T) {
			detach := mode != "foreground"
			f := newProcessCreateCLI(t)
			fixture := patchFixture(t, agyOwnerFixture, " n=json.loads(line)", " open("+fmt.Sprintf("%q", f.trace)+",'a').write(line)\n n=json.loads(line)")
			if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(fixture), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			args := []string{"create", "agent", "--provider", "antigravity", "--host", "process", "--project", "uid:" + f.project, "--window", "uid:" + f.window}
			if mode == "inferred" {
				path := filepath.Join(f.root, "config", "projmux", "agent-default-host")
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("process"), 0600); err != nil {
					t.Fatal(err)
				}
				args = []string{"create", "antigravity", "-p", "uid:" + f.project, "-w", "uid:" + f.window, "--", "initial task"}
			} else if detach {
				args = append(args, "--detach", "--", "initial task")
			}
			cmd := exec.CommandContext(ctx, f.binary, args...)
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			waited := false
			defer func() {
				_ = in.Close()
				if !waited {
					_ = cmd.Wait()
				}
			}()
			line, err := bufio.NewReader(out).ReadString('\n')
			if err != nil {
				_ = in.Close()
				_ = cmd.Wait()
				waited = true
				t.Fatalf("startup: %v %s", err, stderr.String())
			}
			ref := strings.Fields(line)[1]
			stop := func() error {
				output, err := exec.CommandContext(ctx, f.binary, "agent", "stop", ref).CombinedOutput()
				if err != nil {
					return fmt.Errorf("%w: %s", err, output)
				}
				return nil
			}
			stopped := false
			defer func() {
				if !stopped {
					_ = stop()
				}
			}()
			if detach {
				err = cmd.Wait()
				waited = true
				if err != nil || !strings.Contains(line, "foreground=detached") {
					t.Fatalf("detach: %v %s %s", err, line, stderr.String())
				}
			} else {
				output, err := exec.CommandContext(ctx, f.binary, "agent", "turn", "start", ref, "--", "initial task").CombinedOutput()
				if err != nil {
					t.Fatalf("turn: %v %s", err, output)
				}
			}
			for {
				raw, _ := os.ReadFile(f.trace)
				if bytes.Contains(raw, []byte("initial task")) && bytes.Contains(raw, []byte(ref)) {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatalf("missing prompt or identity: %s", raw)
				case <-time.After(10 * time.Millisecond):
				}
			}
			if err := stop(); err != nil {
				t.Fatal(err)
			}
			stopped = true
			if !waited {
				_ = cmd.Wait()
				waited = true
			}
			reg, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			agent, ok := reg.Agent(strings.TrimPrefix(ref, "uid:"))
			if !ok || agent.Status.Phase != coremetadata.PhaseOffline || agent.Status.LastTermination == nil || agent.Status.SessionRef == nil || agent.Status.SessionRef.Antigravity == nil || agent.Status.SessionRef.Antigravity.ConversationID != "01234567-89ab-4def-8123-456789abcdef" {
				t.Fatalf("retirement: %+v", agent)
			}
		})
	}
}

func TestAntigravityUnreadableProjectCLI(t *testing.T) {
	for _, kind := range []string{"links", "guidance"} {
		t.Run(kind, func(t *testing.T) {
			f := newProcessCreateCLI(t)
			if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(agyOwnerFixture), 0700); err != nil {
				t.Fatal(err)
			}
			paths, err := config.DefaultPathsFromEnv()
			if err != nil {
				t.Fatal(err)
			}
			var path string
			if kind == "links" {
				path, err = projectlinks.NewDefaultStore(paths).Path(f.project)
			} else {
				path, err = agentguidance.NewDefaultProjectStore(paths).Path(f.project)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, f.binary, "create", "antigravity", "--host", "process", "--project", "uid:"+f.project, "--window", "uid:"+f.window).CombinedOutput()
			if err == nil || !bytes.Contains(out, []byte("cannot load Antigravity guidance")) {
				t.Fatalf("%v: %s", err, out)
			}
			reg, err := f.store.LoadReadOnly()
			if err != nil || len(reg.Agents) != 0 {
				t.Fatal("unexpected registry change", err)
			}
		})
	}
}

func TestAntigravityResumeCLI(t *testing.T) {
	f := newProcessCreateCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	fixture := patchFixture(t, agyOwnerFixture, " n=json.loads(line)", " open("+fmt.Sprintf("%q", f.trace)+",'a').write(line)\n n=json.loads(line)")
	install := func(script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	install(fixture)
	first := startResumeCLIInvocation(t, ctx, f, []string{"create", "antigravity", "--host", "process", "-p", "uid:" + f.project, "-w", "uid:" + f.window})
	first.shutdown(t)
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	resume := []string{"agent", "resume", first.ref}
	for _, extra := range [][]string{{"--wait-for-peer"}, {"--wait-for-peer", "--detach"}} {
		out, err := exec.CommandContext(ctx, f.binary, append(resume, extra...)...).CombinedOutput()
		if err == nil || !bytes.Contains(out, []byte("Antigravity does not support --wait-for-peer")) || bytes.Contains(out, []byte("foreground=claimed")) {
			t.Fatalf("unexpected claim %v: %v %s", extra, err, out)
		}
	}
	if out, err := exec.CommandContext(ctx, f.binary, resume...).CombinedOutput(); err == nil || ctx.Err() != nil {
		t.Fatalf("load not advertised: %v %s", err, out)
	}
	fixture = patchFixture(t, fixture, "result={'protocolVersion':1}", `result={'protocolVersion':1,'agentCapabilities':{'loadSession':True}}
 elif method=='session/load':
  assert n['params']['sessionId']==sid
  opt=dict(id='model',type='select',currentValue='base',options=[dict(value='gemini-3',name='Gemini')])
  result={'configOptions':[opt]}
 elif method=='session/set_config_option':
  assert n['params']['value']=='gemini-3'
  opt['currentValue']='gemini-3'
  result={'configOptions':[opt]}`)
	install(fixture)
	next := startResumeCLIInvocation(t, ctx, f, append(resume, "--model", "gemini-3", "--", "resume task"))
	if next.ref != first.ref {
		t.Fatal("changed Agent")
	}
	current := awaitProcessResumeRecord(t, ctx, f, next.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" && r.TurnID == "" })
	if current.Binding.Generation == old.Binding.Generation || current.Binding.PaneUID != old.Binding.PaneUID || current.SessionID != old.SessionID || current.History == nil {
		t.Fatalf("wrong resume: %+v", current)
	}
	next.shutdown(t)
	if out, err := exec.CommandContext(ctx, f.binary, append(resume, "--detach")...).CombinedOutput(); err != nil {
		t.Fatalf("detach: %v %s", err, out)
	}
	defer func() {
		if out, err := exec.CommandContext(ctx, f.binary, "agent", "stop", first.ref).CombinedOutput(); err != nil {
			t.Errorf("stop: %v %s", err, out)
		}
	}()
	if out, err := exec.CommandContext(ctx, f.binary, "agent", "turn", "start", first.ref, "--", "later task").CombinedOutput(); err != nil {
		t.Fatalf("start: %v %s", err, out)
	}
	for {
		raw, _ := os.ReadFile(f.trace)
		if bytes.Contains(raw, []byte("later task")) {
			if bytes.Count(raw, []byte("session/new")) != 1 || bytes.Count(raw, []byte("session/load")) != 2 || bytes.Count(raw, []byte("session/set_config_option")) != 2 || bytes.Count(raw, []byte("session/prompt")) != 2 || !bytes.Contains(raw, []byte("resume task")) || bytes.Count(raw, []byte(first.ref)) < 4 {
				t.Fatalf("wrong wire: %s", raw)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("missing prompt")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestAntigravityResumeSDK(t *testing.T) {
	f := newProcessCreateCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	fixture := patchFixture(t, agyOwnerFixture, "result={'protocolVersion':1}", `result={'protocolVersion':1,'agentCapabilities':{'loadSession':True}}
 elif method=='session/load':
  assert n['params']['sessionId']==sid
  result={}`)
	fixture = patchFixture(t, fixture, " n=json.loads(line)", " open("+fmt.Sprintf("%q", f.trace)+",'a').write(line)\n n=json.loads(line)")
	if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	write := func(body string) {
		t.Helper()
		if _, err := profile.NewDefaultStore(paths).Write("review", []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := persona.NewDefaultStore(paths).Write("initial", []byte("previous instructions")); err != nil {
		t.Fatal(err)
	}
	write("provider = \"antigravity\"\ninstructions = \"initial\"\n")
	first := startResumeCLIInvocation(t, ctx, f, []string{"create", "agent", "--profile", "review", "--host", "process", "-p", "uid:" + f.project, "-w", "uid:" + f.window})
	first.shutdown(t)
	req := core.ResumeAgentRequest{Ref: first.ref, Detach: true, Prompt: "check again"}
	for _, body := range []string{"provider = \"claude\"\n", "[permissions]\ndeny = [\"Edit\"]\n"} {
		write(body)
		if _, err := client.ResumeAgent(ctx, req); err == nil {
			t.Fatal("unsafe profile accepted")
		}
	}
	if _, err := persona.NewDefaultStore(paths).Write("edited", []byte("updated instructions")); err != nil {
		t.Fatal(err)
	}
	write("instructions = \"edited\"\n")
	if _, err := client.ResumeAgent(ctx, req); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if out, err := exec.CommandContext(ctx, f.binary, "agent", "stop", first.ref).CombinedOutput(); err != nil {
			t.Errorf("stop: %v %s", err, out)
		}
	}()
	for {
		raw, _ := os.ReadFile(f.trace)
		if bytes.Contains(raw, []byte("check again")) {
			if bytes.Count(raw, []byte("session/load")) != 1 || !bytes.Contains(raw, []byte("updated instructions")) {
				t.Fatalf("loads=%d updated=%t", bytes.Count(raw, []byte("session/load")), bytes.Contains(raw, []byte("updated instructions")))
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("missing prompt")
		case <-time.After(10 * time.Millisecond):
		}
	}
	processCLIUntil(t, ctx, func() bool {
		state, err := client.ReadProcessAttention(ctx, core.ProcessAttentionRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return state.Agents[strings.TrimPrefix(first.ref, "uid:")] == core.ProcessAttentionResponseComplete
	})
	records, err := newProcessAttentionStore(paths.StateDir).read()
	if err != nil || len(records) != 1 {
		t.Fatalf("expected only the resumed run, got %d records: %v", len(records), err)
	}

}

func antigravityRelaunchFixture(t *testing.T) processCreateCLI {
	t.Helper()
	f := newProcessCreateCLI(t)
	fixture := patchFixture(t, agyOwnerFixture, " n=json.loads(line)", " open("+fmt.Sprintf("%q", f.trace)+",'a').write(line)\n n=json.loads(line)")
	fixture = patchFixture(t, fixture, "result={'protocolVersion':1}", "result={'protocolVersion':1,'agentCapabilities':{'loadSession':True}}")
	fixture = patchFixture(t, fixture, " elif method=='session/new':result={'sessionId':sid}", ` elif method in ('session/new','session/load'):
  if method=='session/load': assert n['params']['sessionId']==sid
  opts=[dict(id=k,type='select',currentValue='base',options=[dict(value=v,name=v) for v in vs]) for k,vs in [('model',['stub-model','new-model']),('thought_level',['low','high'])]]
  result={'configOptions':opts}
  if method=='session/new': result['sessionId']=sid
 elif method=='session/set_config_option':
  next(x for x in opts if x['id']==n['params']['configId'])['currentValue']=n['params']['value']
  result={'configOptions':opts}`)
	if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestAntigravityRelaunch(t *testing.T) {
	for _, mode := range []string{"default", "sdk", "lost"} {
		t.Run(mode, func(t *testing.T) {
			f := antigravityRelaunchFixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			var ref string
			var old coremetadata.ProcessSessionRecord
			if mode == "lost" {
				ref, _, old = recordedLostHostCLI(t, ctx, f, aiModeAntigravity)
			} else {
				args := f.args("--provider", aiModeAntigravity, "--profile", "none", "--model", "stub-model")
				if mode == "default" {
					args = append(args, "--", "initial")
				}
				first := startResumeCLIInvocation(t, ctx, f, args)
				ref = first.ref
				if mode == "default" {
					awaitDetachedRelaunchInitialConversation(t, ctx, f, ref)
				}
				old = awaitProcessResumeRecord(t, ctx, f, ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" })
			}
			cleanupDetachedResume(t, f, ref)
			paths, err := config.DefaultPathsFromEnv()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := persona.NewDefaultStore(paths).Write("revised", []byte("updated instructions")); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(paths.ConfigDir, "agent-default-host"), []byte("process"), 0600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.CommandContext(ctx, f.binary, "agent", "relaunch", ref, "--profile", "missing", "--yes").CombinedOutput(); err == nil || !bytes.Contains(out, []byte("missing")) {
				t.Fatalf("invalid profile: %v %s", err, out)
			}
			args := []string{"agent", "relaunch", ref, "--yes", "--model", "new-model", "--effort", "high", "--instructions", "revised"}
			if out, err := exec.CommandContext(ctx, f.binary, append(args, "--dry-run")...).CombinedOutput(); err != nil {
				t.Fatalf("preview: %v %s", err, out)
			}
			reg := mustRegistry(t, f)
			pane, _ := reg.Pane(old.Binding.PaneUID)
			if pane.Status.Activation.Process == nil || pane.Status.ProcessSession.Binding != old.Binding {
				t.Fatal("preview or invalid profile retired generation")
			}
			if mode == "sdk" {
				client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
				if err != nil {
					t.Fatal(err)
				}
				instructions := "revised"
				if _, err := client.RelaunchAgent(ctx, core.RelaunchAgentRequest{Ref: ref, Confirm: true, Detach: true, Model: "new-model", Effort: "high", Instructions: &instructions, Prompt: "next task"}); err != nil {
					t.Fatal(err)
				}
			} else {
				out := detachedResumeCLI(t, ctx, f, append(args, "--", "next task")...)
				if !bytes.Contains(out, []byte("foreground=detached")) {
					t.Fatal(string(out))
				}
			}
			next := awaitProcessResumeRecord(t, ctx, f, ref, func(r *coremetadata.ProcessSessionRecord) bool {
				return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != ""
			})
			if next.Binding.AgentUID != old.Binding.AgentUID || next.Binding.PaneUID != old.Binding.PaneUID || next.SessionID != old.SessionID {
				t.Fatal("identity changed")
			}
			processCLIUntil(t, ctx, func() bool {
				raw, _ := os.ReadFile(f.trace)
				return bytes.Contains(raw, []byte("next task")) && bytes.Contains(raw, []byte("updated instructions")) && bytes.Contains(raw, []byte("new-model")) && bytes.Contains(raw, []byte("high")) && bytes.Count(raw, []byte("session/load")) == 1
			})
			detachedResumeCLI(t, ctx, f, "agent", "stop", ref)
		})
	}
}

func TestAntigravityRelaunchSettings(t *testing.T) {
	f := antigravityRelaunchFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeAntigravity, "--profile", "none", "--model", "stub-model"))
	first.shutdown(t)
	cleanupDetachedResume(t, f, first.ref)
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := persona.NewDefaultStore(paths).Write("revised", []byte("updated instructions")); err != nil {
		t.Fatal(err)
	}
	out := detachedResumeCLI(t, ctx, f, "agent", "relaunch", first.ref, "--detach", "--model", "new-model", "--instructions", "revised")
	if !bytes.Contains(out, []byte("instructions await first input")) || bytes.Contains(out, []byte("settings are recorded and not yet applied")) {
		t.Errorf("notice: %s", out)
	}
	preview := detachedResumeCLI(t, ctx, f, "agent", "relaunch", first.ref, "--dry-run", "-o", "json")
	var plan struct {
		Current core.AgentLaunchSettings `json:"currentSettings"`
		New     core.AgentLaunchSettings `json:"newSettings"`
		Reasons []string                 `json:"relaunchReasons"`
	}
	if err := json.Unmarshal(preview, &plan); err != nil {
		t.Fatalf("%v: %s", err, preview)
	}
	check := func(result core.ReadAgentSettingsResult, err error) {
		t.Helper()
		if err != nil || len(result.Agents) != 1 {
			t.Fatalf("read settings: %v %+v", err, result)
		}
		a := result.Agents[0]
		if !a.Layered || a.New.Model.Value != "new-model" || a.New.Instructions.Value != "revised" || a.Current != plan.Current || a.New != plan.New || !slices.Equal(a.Reasons, plan.Reasons) {
			t.Errorf("settings differ: %+v vs %+v", a, plan)
		}
	}
	req := core.ReadAgentSettingsRequest{AgentUIDs: []string{strings.TrimPrefix(first.ref, "uid:")}}
	check(client.ReadAgentSettings(ctx, req))
	snap, err := client.ReadRegistrySnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	check(client.ReadAgentDisplaySettingsFromSnapshot(ctx, snap, req))
	store := persona.NewDefaultStore(paths)
	if err := store.Delete("revised"); err != nil {
		t.Fatal(err)
	}
	display, err := client.ReadAgentDisplaySettingsFromSnapshot(ctx, snap, req)
	if err != nil || len(display.Agents) != 1 {
		t.Fatalf("display: %v %+v", err, display)
	}
	if a := display.Agents[0]; !a.Layered || a.Unavailable != "" || a.Cacheable || a.Current != plan.Current || a.New.Model.Value != "new-model" {
		t.Errorf("display with missing instructions: %+v", a)
	}
	strict, err := client.ReadAgentSettings(ctx, req)
	if err != nil || len(strict.Agents) != 1 || strict.Agents[0].Unavailable != "relaunch-no-conversation" {
		t.Errorf("strict with missing instructions: %v %+v", err, strict)
	}
	if _, err := store.Write("revised", []byte("updated instructions")); err != nil {
		t.Fatal(err)
	}
	out, err = exec.CommandContext(ctx, f.binary, "agent", "relaunch", first.ref, "--yes", "--detach", "--model", "unsupported-model").CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("recover with: projmux agent resume "+first.ref+" --detach")) || bytes.Contains(out, []byte("--model unsupported-model")) || bytes.Contains(out, []byte("retry the detached relaunch")) || bytes.Contains(out, []byte("foreground owner remains required")) {
		t.Errorf("recovery: %v %s", err, out)
	}
	detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--detach")
	detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
}

func TestAntigravityCapabilitiesCLI(t *testing.T) {
	f := antigravityRelaunchFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeAntigravity, "--profile", "none"))
	check := func(running bool) {
		t.Helper()
		raw := detachedResumeCLI(t, ctx, f, "agent", "capabilities", first.ref, "-o", "json")
		var cli core.Capabilities
		if err := json.Unmarshal(raw, &cli); err != nil {
			t.Fatal(err)
		}
		sdk, err := client.Capabilities(ctx, projmux.CapabilitiesRequest{Agent: first.ref})
		if err != nil || !reflect.DeepEqual(cli, sdk) || cli.Runtime == nil || cli.Runtime.LiveVerified {
			t.Fatalf("CLI/SDK mismatch: %v %s", err, raw)
		}
		want := map[string]bool{"stop": true, "relaunch": true, "turn.start": running, "mark-offline": running}
		for _, e := range cli.Capabilities {
			if v, ok := want[e.Action]; ok {
				if e.Available == nil || *e.Available != v || e.Mode == "unsupported" {
					t.Errorf("running=%t %+v", running, e)
				}
				delete(want, e.Action)
			}
		}
		if len(want) > 0 {
			t.Fatal(want)
		}
	}
	check(true)
	first.shutdown(t)
	check(false)
}

// Exercise the public reader while a tool is still running. The fixture
// cannot finish the turn until the SDK has seen the first updates.
func TestAntigravityLiveEventsSDK(t *testing.T) {
	f := newProcessCreateCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	gate := filepath.Join(f.root, "continue-tool")
	script := patchFixture(t, agyOwnerFixture, "  text=n['params']['prompt'][0]['text']", fmt.Sprintf(`  import os,time
  def update(variant,**kw):
   emit(method='session/update',params=dict(sessionId=sid,update=dict(sessionUpdate=variant,**kw)))
  update('agent_thought_chunk',content=dict(type='text',text='plan'))
  update('agent_message_chunk',content=dict(type='text',text='시작 <&>'))
  update('tool_call',toolCallId='t1',title='read',kind='read',status='in_progress')
  while not os.path.exists(%q):time.sleep(.01)
  update('tool_call_update',toolCallId='t1',rawOutput='x'*70000)
  update('tool_call_update',toolCallId='t1',status='completed',content=[dict(type='content',content=dict(type='text',text='ok'))])
  text='done'`, gate))
	if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeAntigravity, "--profile", "none", "--", "do task"))
	snap, err := client.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: first.ref})
	if err != nil || !snap.Running || snap.Provider != aiModeAntigravity {
		t.Fatal(snap, err)
	}
	req := core.AgentProcessEventsRequest{Agent: first.ref, Binding: snap.Binding, Wait: time.Second}
	wrong := req
	wrong.Binding.Generation = "other"
	if _, err := client.ReadAgentProcessEvents(ctx, wrong); !errors.Is(err, projmux.ErrProcessStale) {
		t.Fatalf("foreign binding: %v", err)
	}
	var got []string
	for !slices.Contains(got, "end_turn") {
		batch, err := client.ReadAgentProcessEvents(ctx, req)
		if err != nil || batch.Gap || batch.Terminal || batch.Binding != snap.Binding {
			t.Fatal(batch, err)
		}
		for _, e := range batch.Events {
			if e.Sequence <= req.After {
				t.Fatal("cursor repeated", e.Sequence)
			}
			req.After = e.Sequence
			if slices.Contains(batch.Omitted, e.Sequence) {
				if len(e.Payload) != 0 || e.Kind != "provider-event" {
					t.Fatal("bad omission")
				}
				got = append(got, "omitted")
				continue
			}
			switch e.Kind {
			case "ready", "turn-started":
				got = append(got, e.Kind)
			case "provider-event":
				var u struct {
					SessionUpdate, ToolCallID, Status, Title string
					Content                                  json.RawMessage
				}
				if err := json.Unmarshal(e.Payload, &u); err != nil {
					t.Fatal(err)
				}
				switch u.SessionUpdate {
				case "agent_message_chunk", "agent_thought_chunk":
					var block struct{ Type, Text string }
					if err := json.Unmarshal(u.Content, &block); err != nil || block.Type != "text" {
						t.Fatal(err)
					}
					got = append(got, u.SessionUpdate+":"+block.Text)
				case "tool_call":
					if !batch.Snapshot.Running || u.Title != "read" {
						t.Fatal("not live", u)
					}
					got = append(got, u.ToolCallID+":"+u.Status)
					if err := os.WriteFile(gate, nil, 0600); err != nil {
						t.Fatal(err)
					}
				case "tool_call_update":
					if !bytes.Contains(u.Content, []byte(`"ok"`)) {
						t.Fatal("missing tool result")
					}
					got = append(got, u.ToolCallID+":"+u.Status)
				default:
					t.Fatal(u.SessionUpdate)
				}
			case "turn-result":
				var end struct{ StopReason string }
				if err := json.Unmarshal(e.Payload, &end); err != nil || batch.Snapshot.Running {
					t.Fatal(err)
				}
				got = append(got, end.StopReason)
			default:
				t.Fatal(e.Kind)
			}
		}
		if req.After != batch.Next {
			t.Fatal("cursor", batch.Next, req.After)
		}
	}
	if !slices.Equal(got, []string{"ready", "turn-started", "agent_thought_chunk:plan", "agent_message_chunk:시작 <&>", "t1:in_progress", "omitted", "t1:completed", "agent_message_chunk:done", "end_turn"}) {
		t.Fatal(got)
	}
	first.shutdown(t)
	batch, err := client.ReadAgentProcessEvents(ctx, req)
	if err != nil || !batch.Terminal || batch.Snapshot.Exit == nil {
		t.Fatal(batch, err)
	}
}

func TestAntigravityInterrupt(t *testing.T) {
	f := newProcessCreateCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	gate := filepath.Join(f.root, "allow-end")
	script := patchFixture(t, agyOwnerFixture, " elif method=='session/prompt':", fmt.Sprintf(` elif method=='session/cancel':
  import os,time
  assert 'id' not in n and n['params']=={'sessionId':sid}
  emit(method='session/update',params=dict(sessionId=sid,update=dict(sessionUpdate='agent_message_chunk',content=dict(type='text',text='finishing'))))
  while not os.path.exists(%q): time.sleep(.01)
  emit(id=active,result=dict(stopReason='cancelled'))
  active=None
  continue
 elif method=='session/prompt':
  if n['params']['prompt'][0]['text'].endswith('hold'):
   active=n['id']
   continue`, gate))
	script = patchFixture(t, script, " n=json.loads(line)", " open("+fmt.Sprintf("%q", f.trace)+",'a').write(line)\n n=json.loads(line)")
	if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeAntigravity, "--profile", "none", "--", "hold"))
	wait := func(active bool) coremetadata.ProcessSessionRecord {
		t.Helper()
		return awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return (r.TurnID != "") == active })
	}
	initial := wait(true)
	req := core.TurnRequest{Ref: first.ref, Generation: initial.Binding.Generation}
	if _, err := client.InterruptTurn(ctx, core.TurnRequest{Ref: first.ref, Generation: "stale"}); err == nil {
		t.Fatal("accepted stale generation")
	}
	detachedResumeCLI(t, ctx, f, "agent", "turn", "interrupt", first.ref)
	if _, err := client.InterruptTurn(ctx, req); err == nil {
		t.Fatal("accepted duplicate interrupt")
	}
	if _, err := client.SteerTurn(ctx, core.TurnRequest{Ref: first.ref, Text: "late"}); err == nil {
		t.Fatal("steer during cancellation")
	}
	if _, err := client.StartTurn(ctx, core.TurnRequest{Ref: first.ref, Text: "premature"}); err == nil {
		t.Fatal("released turn before cancelled")
	}
	snap, err := client.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: first.ref})
	if err != nil || !snap.Running || !slices.Contains(snap.Actions, "interrupt") {
		t.Fatal(snap, err)
	}
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	wait(false)
	if _, err := client.InterruptTurn(ctx, req); err == nil {
		t.Fatal("accepted idle interrupt")
	}
	batch, err := client.ReadAgentProcessEvents(ctx, core.AgentProcessEventsRequest{Agent: first.ref, Binding: snap.Binding})
	if err != nil {
		t.Fatal(err)
	}
	events := batch.Events
	if len(events) < 2 || !bytes.Contains(events[len(events)-2].Payload, []byte("finishing")) || !bytes.Contains(events[len(events)-1].Payload, []byte("cancelled")) {
		t.Fatal(events)
	}
	detachedResumeCLI(t, ctx, f, "agent", "turn", "start", first.ref, "--", "next hold")
	second := wait(true)
	if second.TurnID == initial.TurnID || second.Binding != initial.Binding || second.SessionID != initial.SessionID {
		t.Fatal("wrong turn identity")
	}
	if result, err := client.InterruptTurn(ctx, req); err != nil || !result.Accepted || !result.Process {
		t.Fatal(result, err)
	}
	wait(false)
	detachedResumeCLI(t, ctx, f, "agent", "turn", "start", first.ref, "--", "continue task")
	processCLIUntil(t, ctx, func() bool { raw, _ := os.ReadFile(f.trace); return bytes.Contains(raw, []byte("continue task")) })
	wait(false)
	first.shutdown(t)
	raw, err := os.ReadFile(f.trace)
	if err != nil || bytes.Count(raw, []byte("session/cancel")) != 2 || bytes.Count(raw, []byte("session/prompt")) != 3 {
		t.Fatalf("wrong prompt or cancellation count: %v", err)
	}
	for line := range bytes.Lines(raw) {
		if bytes.Contains(line, []byte(`"method":"session/prompt"`)) && !bytes.Contains(line, []byte(first.ref)) {
			t.Fatal("guidance lost after cancelled prompt")
		}
	}
}

func TestAntigravitySteering(t *testing.T) {
	f := newProcessCreateCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	gate := filepath.Join(f.root, "allow-end")
	script := patchFixture(t, agyOwnerFixture, "  if text=='hold':continue", fmt.Sprintf(`  if text.endswith('hold'):
   active=n['id']
   continue
  if text=='reject':
   emit(id=n['id'],error=dict(code=-32000,message='secret'))
   continue
  if text=='finish':
   import os,time
   emit(id=active,result=dict(stopReason='end_turn'))
   emit(method='session/update',params=dict(sessionId=sid,update=dict(sessionUpdate='agent_message_chunk',content=dict(type='text',text='draining'))))
   while not os.path.exists(%q): time.sleep(.01)
   result=dict(stopReason='end_turn')
  elif text=='last':
   emit(id=active,result=dict(stopReason='end_turn'))`, gate))
	script = patchFixture(t, script, "{'protocolVersion':1}", "{'protocolVersion':1,'agentCapabilities':{'promptCapabilities':{'image':True}}}")
	script = patchFixture(t, script, " n=json.loads(line)", " open("+fmt.Sprintf("%q", f.trace)+",'a').write(line)\n n=json.loads(line)")
	if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeAntigravity, "--profile", "none", "--", "hold"))
	wait := func(active bool) coremetadata.ProcessSessionRecord {
		t.Helper()
		return awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return (r.TurnID != "") == active })
	}
	initial := wait(true)
	req := core.TurnRequest{Ref: first.ref, Generation: initial.Binding.Generation, Text: "reject"}
	req.Images = &core.TurnImages{[]byte("GIF89a")}
	bad := req
	bad.Generation = "stale"
	if result, err := client.SteerTurn(ctx, bad); err == nil || result.Accepted || result.OutcomeUnknown {
		t.Fatal(result, err)
	}
	if result, err := client.InterruptTurn(ctx, core.TurnRequest{Ref: first.ref, Images: req.Images}); err == nil || result.Accepted || result.OutcomeUnknown {
		t.Fatal(result, err)
	}
	r, err := client.SteerTurn(ctx, req)
	if err != nil || !r.Accepted || r.Mode != "steer" || r.Acceptance != "host" || r.Delivery != "unconfirmed" || r.TurnID != initial.TurnID {
		t.Fatal(r, err)
	}
	image := filepath.Join(f.root, "screen shot.gif")
	if err := os.WriteFile(image, []byte("GIF89a"), 0600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(f.root, "other.jpg")
	if err := os.WriteFile(other, []byte{255, 216, 255}, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{f.root, filepath.Join(f.root, "missing"), filepath.Join(f.root, "agy")} {
		cmd := exec.CommandContext(ctx, f.binary, "agent", "turn", "deliver", first.ref, "--image", image, "--image", path, "--", "never")
		if _, err := cmd.CombinedOutput(); err == nil {
			t.Fatal("accepted invalid image", path)
		}
	}
	out := detachedResumeCLI(t, ctx, f, "agent", "turn", "deliver", first.ref, "--image", image, "--image", other, "--", "finish")
	if !bytes.Contains(out, []byte("turn="+safeApprovalDetail(initial.TurnID)+" mode=steer acceptance=host delivery=unconfirmed")) {
		t.Fatal(string(out))
	}
	snap, err := client.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: first.ref})
	if err != nil {
		t.Fatal(err)
	}
	batchReq := core.AgentProcessEventsRequest{Agent: first.ref, Binding: snap.Binding}
	processCLIUntil(t, ctx, func() bool {
		batch, err := client.ReadAgentProcessEvents(ctx, batchReq)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range batch.Events {
			if bytes.Contains(e.Payload, []byte("draining")) {
				return true
			}
		}
		return false
	})
	if _, err := client.SteerTurn(ctx, req); err == nil {
		t.Fatal("steered after primary response")
	}
	if _, err := client.StartTurn(ctx, req); err == nil {
		t.Fatal("started while draining")
	}
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	wait(false)
	batch, err := client.ReadAgentProcessEvents(ctx, batchReq)
	if err != nil {
		t.Fatal(err)
	}
	var replies, results int
	for _, e := range batch.Events {
		if e.Kind == "steer-result" {
			replies++
			if replies == 1 && (!bytes.Contains(e.Payload, []byte(r.Operation)) || !bytes.Contains(e.Payload, []byte("-32000")) || bytes.Contains(e.Payload, []byte("secret"))) {
				t.Fatal(string(e.Payload))
			}
		}
		if e.Kind == "turn-result" {
			results++
			if replies != 2 {
				t.Fatal("early end")
			}
		}
	}
	if replies != 2 || results != 1 {
		t.Fatal(batch.Events)
	}
	if _, err := client.SteerTurn(ctx, req); err == nil {
		t.Fatal("idle steer")
	}
	req.Text = "second hold"
	r, err = client.DeliverTurn(ctx, req)
	if err != nil || r.Mode != "start" || r.TurnID == initial.TurnID || r.TurnID != wait(true).TurnID {
		t.Fatal(r, err)
	}
	out = detachedResumeCLI(t, ctx, f, "agent", "turn", "steer", first.ref, "--image", image, "--", "last")
	if !bytes.Contains(out, []byte("turn="+safeApprovalDetail(r.TurnID)+" acceptance=host delivery=unconfirmed")) {
		t.Fatal(string(out))
	}
	wait(false)
	req.Text = "check"
	bad = req
	for _, images := range []*core.TurnImages{{}, {[]byte("invalid")}} {
		bad.Images = images
		var refusal *projmux.Refusal
		if result, err := client.StartTurn(ctx, bad); !errors.As(err, &refusal) || refusal.Code != projmux.CodeTurnInvalidInput || result.Accepted || result.OutcomeUnknown {
			t.Fatal(result, err)
		}
	}
	if result, err := client.StartTurn(ctx, req); err != nil || !result.Accepted {
		t.Fatal(result, err)
	}
	wait(false)
	cmd := exec.CommandContext(ctx, f.binary, "agent", "turn", "start", first.ref, "--image", filepath.Base(image), "--", "--image")
	cmd.Dir = f.root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	wait(false)
	first.shutdown(t)
	raw, err := os.ReadFile(f.trace)
	for line := range bytes.Lines(raw) {
		if bytes.Contains(line, []byte("/9j/")) {
			if !bytes.Contains(line, []byte(`"text":"finish"`)) || !bytes.Contains(line, []byte("R0lGODlh")) || bytes.Index(line, []byte("R0lGODlh")) > bytes.Index(line, []byte("/9j/")) {
				t.Fatal("deliver images out of order")
			}
		}
	}
	if err != nil || bytes.Count(raw, []byte("session/prompt")) != 7 || bytes.Count(raw, []byte("R0lGODlh")) != 6 || bytes.Count(raw, []byte("/9j/")) != 1 || !bytes.Contains(raw, []byte(`"text":"--image"`)) {
		t.Fatal("unexpected prompt count", err)
	}
}

func testAgySavedApprovals(t *testing.T, ctx context.Context, path string, h *processhost.AntigravityHandle, auth processhost.Authority) processCreateControl {
	t.Helper()
	b := auth.Binding
	dir := filepath.Dir(filepath.Dir(path))
	store := agentapproval.NewStore(dir)
	creator := &createCommand{processCreateContext: &mutationruntime.ProcessCreateContext{Paths: config.Paths{StateDir: dir}}}
	owner, err := creator.newProcessCreateControl(processAgentCreateResult{Provider: aiModeAntigravity, Binding: b, Handle: h, registryPath: path})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, text := range []string{"allow", "deny", "expire", "closed", "mismatch", "gone", "unoffered"} {
		syncControls := owner.syncControls
		if text == "expire" {
			now := time.Now().UTC()
			clock := func() time.Time { return now }
			c := &agyProcessControl{handle: h, binding: b, store: store.WithClock(clock), window: time.Minute, now: clock}
			syncControls = func(ctx context.Context) error {
				err := c.syncControls(ctx)
				if len(c.records) > 0 {
					now = now.Add(time.Minute)
				}
				return err
			}
		}
		if err := h.Turn(ctx, auth, "saved-"+text, text); err != nil {
			t.Fatal(text, err)
		}
		var req processhost.Request
		processCLIUntil(t, ctx, func() bool {
			s, err := h.Observe(b)
			if err != nil || s.State != "ready" {
				t.Fatal(text, s.State, err)
			}
			if len(s.Pending) == 0 {
				return false
			}
			req = s.Pending[0]
			return true
		})
		if err := syncControls(ctx); err != nil {
			t.Fatal(text, err)
		}
		id := processControlID(b, req)
		record, found, err := store.Get(id)
		if ids[id] || err != nil || !found || record.State != agentapproval.StateWaiting || !bytes.Equal(record.ToolInput, req.Input) {
			t.Fatal(text, record.State, err)
		}
		ids[id] = true
		switch text {
		case "allow", "deny":
			_, err = store.Answer(id, b.Agent, text == "allow", agentapproval.ViaCLI)
		case "closed":
			if record.ToolName != "edit" {
				t.Fatal("missing fallback label", record.ToolName)
			}
			_, err = store.Close(id, agentapproval.CloseReasonCanceled)
		case "mismatch":
			data, readErr := os.ReadFile(store.Path())
			if readErr != nil {
				t.Fatal(readErr)
			}
			data = bytes.ReplaceAll(data, []byte("Demo"), []byte("Changed"))
			if err := os.WriteFile(store.Path(), data, 0600); err != nil {
				t.Fatal(err)
			}
			_, err = store.Answer(id, b.Agent, true, agentapproval.ViaCLI)
		case "unoffered":
			_, err = store.Answer(id, b.Agent, false, agentapproval.ViaCLI)
		case "gone":
			err = h.Interrupt(ctx, auth, req.Turn)
		}
		if err != nil {
			t.Fatal(text, err)
		}
		if text == "allow" {
			// ValidateAuthority succeeds but admission of the saved decision cannot be judged.
			probe := context.WithValue(ctx, agyAuthorityProbe{}, new(int))
			if err := syncControls(probe); !errors.Is(err, processhost.ErrNotJudged) {
				t.Fatal("lost authority check failure", err)
			}
			if s, err := h.Observe(b); err != nil || len(s.Pending) != 1 {
				t.Fatal("decision consumed without authority", err)
			}
		}
		processCLIUntil(t, ctx, func() bool {
			if err := syncControls(ctx); err != nil {
				t.Fatal(text, err)
			}
			s, err := h.Observe(b)
			if err != nil || s.State != "ready" {
				t.Fatal(text, s.State, err)
			}
			return s.Turn == "" && len(s.Pending) == 0
		})
		if err := syncControls(ctx); err != nil {
			t.Fatal(text, err)
		}
		if text == "gone" {
			saved, ok, err := store.Get(id)
			if !ok || err != nil || saved.State != agentapproval.StateClosed {
				t.Fatal(saved.State, err)
			}
		}
	}
	return owner
}

func TestAntigravityApprovalsCLIAndSDK(t *testing.T) {
	f := newProcessCreateCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	script := patchFixture(t, agyOwnerFixture, "  if text=='hold':continue", fmt.Sprintf(`  for i in [0,1]:
   options=[dict(optionId='permanent',kind='allow_always',name='Allow'),dict(optionId='no',kind='reject_once',name='Reject')]
   if i==0:options.append(dict(optionId='yes',kind='allow_once',name='Once'))
   emit(method='session/request_permission',id=i+10,params=dict(sessionId=sid,toolCall=dict(toolCallId='tool',title='Edit '+str(i)),options=options))
   answer=json.loads(next(sys.stdin))
   assert answer['id']==i+10 and answer['result']==dict(outcome=dict(outcome='selected',optionId=['yes','no'][i]))
  open(%q,'w').close()`, f.trace))
	if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeAntigravity, "--profile", "none", "--", "do task"))
	run := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, f.binary, append([]string{"agent", "approval"}, args...)...).CombinedOutput()
		return string(out), err
	}
	uid := strings.TrimPrefix(first.ref, "uid:")
	waitBadge := func(want core.ProcessAttentionBadge, n int) {
		t.Helper()
		processCLIUntil(t, ctx, func() bool {
			state, err := client.ReadProcessAttention(ctx, core.ProcessAttentionRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if state.Agents[uid] != want {
				return false
			}
			entries, err := notify.NewDefaultStore(paths).List()
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, entry := range entries {
				if entry.Metadata[notify.MetaAgentUID] == uid && entry.Metadata[notify.MetaEvent] == "permission" {
					count++
					if entry.Metadata[notify.MetaAgent] != aiModeAntigravity || entry.Severity != notify.SeverityCritical || strings.Contains(fmt.Sprint(entry), "Edit ") {
						t.Fatal(entry)
					}
				}
			}
			return count == n
		})
	}
	for i := range 2 {
		var item core.ApprovalRequest
		processCLIUntil(t, ctx, func() bool {
			list, err := client.ListApprovals(ctx, first.ref)
			if err != nil || list.Provider != aiModeAntigravity || list.Answering != "projmux" {
				t.Fatal(list, err)
			}
			if len(list.Requests) == 0 {
				return false
			}
			item = list.Requests[0]
			return item.ToolName == fmt.Sprintf("Edit %d", i)
		})
		waitBadge(core.ProcessAttentionApprovalRequired, i+1)
		out, err := run("list", first.ref, "-o", "json")
		var list core.ApprovalList
		if err != nil || json.Unmarshal([]byte(out), &list) != nil || len(list.Requests) != 1 || list.Requests[0].ID != item.ID || item.Answerable == nil || !*item.Answerable || item.DenyDecision != "reject_once" {
			t.Fatal(out, err)
		}
		out, err = run("list", first.ref)
		if err != nil || !strings.Contains(out, "deny: reject_once") || strings.Contains(out, "Claude") || strings.Contains(out, "approval review") {
			t.Fatal(out, err)
		}
		req := projmux.AnswerApprovalRequest{Agent: first.ref, RequestID: item.ID}
		if i == 0 {
			if !slices.Equal(item.Answers, []string{"allow", "deny"}) {
				t.Fatal(item)
			}
			if out, err := run("answer", first.ref, item.ID, "--allow"); err != nil || !strings.Contains(out, "allowed") {
				t.Fatal(out, err)
			}
			if _, err := client.AnswerApproval(ctx, req); err == nil {
				t.Fatal("accepted duplicate")
			}
		} else {
			if !slices.Equal(item.Answers, []string{"deny"}) {
				t.Fatal(item)
			}
			if out, err := run("answer", first.ref, item.ID, "--allow"); err == nil || !strings.Contains(out, "permission-decision-unavailable") {
				t.Fatal(out, err)
			}
			if receipt, err := client.AnswerApproval(ctx, req); err != nil || receipt.State != "denied" {
				t.Fatal(receipt, err)
			}
		}
	}
	processCLIUntil(t, ctx, func() bool { _, err := os.Stat(f.trace); return err == nil })
	waitBadge(core.ProcessAttentionResponseComplete, 2)
	first.shutdown(t)
}

func TestAntigravityApprovalTextEscapesControls(t *testing.T) {
	const title = "edit\u202e\u009b31m\U000e0001파일"
	raw, err := json.Marshal(map[string]string{"path": title})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := writeAgentPermissionList(&out, agentPermissionList{Provider: aiModeAntigravity, Requests: []agentPermissionRecord{{ToolName: title, ToolInput: raw}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(out.String(), "\u202e\u009b\U000e0001") {
		t.Fatalf("unsafe controls: %q", out.String())
	}
	_, rest, ok := strings.Cut(out.String(), "  input: ")
	input, _, _ := strings.Cut(rest, "\n")
	var decoded map[string]string
	if !ok || json.Unmarshal([]byte(input), &decoded) != nil || decoded["path"] != title {
		t.Fatalf("lost input: %q", input)
	}
}
