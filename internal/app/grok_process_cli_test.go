package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/persona"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// grokFixture follows Grok CLI 1.0.122: option names, rules in _meta, a
// sign-in error on session requests, extension notices, a reply to a request
// nobody made, a subagent's own session on the same stream, and a cancel
// answered by the prompt itself.
const grokFixture = `#!/usr/bin/env python3
import json,os,sys
assert sys.argv[1:]==['agent','--no-leader','stdio']
trace=TRACE
open(trace+'.env','w').write(json.dumps({k:v for k,v in os.environ.items() if 'GROK' in k or 'XAI' in k}))
sid='01a0b1c2-89ab-7def-8123-456789abcdef'
child='01a0b1c2-89ab-7def-8123-00000000c11d'
opts=[dict(id=k,type='select',currentValue=c,options=[dict(value=v,name=v.title()) for v in vs]) for k,c,vs in [('model','grok-4.5',['grok-4.6','grok-4.5']),('reasoning_effort','high',['high','medium','low'])]]
def emit(**args): print(json.dumps(dict(jsonrpc='2.0',**args)),flush=True)
def update(session,**u): emit(method='session/update',params=dict(sessionId=session,update=u))
def ask(session,i):
 emit(id=i,method='session/request_permission',params=dict(sessionId=session,toolCall=dict(toolCallId='call-%d'%i,title='Run step %d'%i,rawInput=dict(command='true')),options=[dict(optionId='allow-always',name='Always',kind='allow_always'),dict(optionId='allow-once',name='Yes',kind='allow_once'),dict(optionId='reject-once',name='No',kind='reject_once')]))
 answer=json.loads(next(sys.stdin));open(trace,'a').write(json.dumps(answer)+'\n')
 assert answer['id']==i
 return answer['result']['outcome']['optionId']
active=None
for line in sys.stdin:
 open(trace,'a').write(line)
 n=json.loads(line);method=n['method'];p=n.get('params',{})
 if method=='initialize':result={'protocolVersion':1,'agentCapabilities':{'loadSession':True,'promptCapabilities':{'image':True}},'authMethods':[{'id':'grok.com'}]}
 elif method in ('session/new','session/load'):
  emit(method='_x.ai/mcp/servers_updated',params={})
  if os.path.exists(trace+'.signed-out'):
   emit(id=n['id'],error=dict(code=-32000,message='Authentication required',data='no auth method id provided'));continue
  if method=='session/load':
   assert p['sessionId']==sid
   update(sid,sessionUpdate='user_message_chunk',content=dict(type='text',text='replayed'))
   result={'configOptions':opts}
  else:result={'sessionId':sid,'configOptions':opts}
 elif method=='session/set_config_option':
  next(o for o in opts if o['id']==p['configId'])['currentValue']=p['value']
  result={'configOptions':opts}
 elif method=='session/cancel':
  assert 'id' not in n and p['sessionId']==sid
  if active is not None:emit(id=active,result=dict(stopReason='cancelled'));active=None
  continue
 elif method=='session/prompt':
  assert p['sessionId']==sid
  emit(id='skills-reload',result=dict(result=dict(reloaded=1)))
  text=p['prompt'][0]['text']
  update(child,sessionUpdate='agent_message_chunk',content=dict(type='text',text='subagent words'))
  update(sid,sessionUpdate='tool_call',toolCallId='t1',title='List files',status='in_progress')
  if text.endswith('hold'):active=n['id'];continue
  if text.endswith('ask'):
   assert ask(sid,1)=='allow-once' and ask(child,2)=='reject-once'
  update(sid,sessionUpdate='tool_call_update',toolCallId='t1',status='completed')
  update(sid,sessionUpdate='agent_message_chunk',content=dict(type='text',text='answer'))
  result={'stopReason':'end_turn'}
 else:sys.exit(2)
 emit(id=n['id'],result=result)
`

func newGrokCLI(t *testing.T) processCreateCLI {
	t.Helper()
	f := newProcessCreateCLI(t)
	script := patchFixture(t, grokFixture, "TRACE", fmt.Sprintf("%q", f.trace))
	if err := os.WriteFile(filepath.Join(f.root, "grok"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return f
}

func grokSDK(t *testing.T, f processCreateCLI) (*projmux.Client, config.Paths) {
	t.Helper()
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	return client, paths
}

// grokFrames reads the client frames of one method.
func grokFrames(t *testing.T, f processCreateCLI, method string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(f.trace)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for line := range bytes.Lines(raw) {
		var frame struct {
			Method string
			Params map[string]any
		}
		if json.Unmarshal(line, &frame) == nil && frame.Method == method {
			out = append(out, frame.Params)
		}
	}
	return out
}

func grokRules(params map[string]any) string {
	meta, _ := params["_meta"].(map[string]any)
	rules, _ := meta["rules"].(string)
	return rules
}

func grokPrompt(params map[string]any) string {
	return params["prompt"].([]any)[0].(map[string]any)["text"].(string)
}

func TestGrokTurnCLI(t *testing.T) {
	f := newGrokCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	client, paths := grokSDK(t, f)
	if _, err := persona.NewDefaultStore(paths).Write("tone", []byte("answer in one line")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XAI_API_KEY", "made-up")
	t.Setenv("GROK_TELEMETRY_TRACE_UPLOAD", "false")
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", providerGrok, "--profile", "none", "--model", "grok-4.6", "--effort", "low", "--instructions", "tone", "--", "hold"))
	wait := func(active bool) coremetadata.ProcessSessionRecord {
		t.Helper()
		return awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
			return r.ConnectionID != "" && (r.TurnID != "") == active
		})
	}
	record := wait(true)
	env, err := os.ReadFile(f.trace + ".env")
	if want := `{"GROK_TELEMETRY_TRACE_UPLOAD": "false", "GROK_CLAUDE_HOOKS_ENABLED": "false"}`; err != nil || string(env) != want {
		t.Fatalf("environment: %v %s", err, env)
	}
	opened := grokFrames(t, f, "session/new")
	if len(opened) != 1 || !strings.Contains(grokRules(opened[0]), "answer in one line") || !strings.Contains(grokRules(opened[0]), first.ref) {
		t.Fatalf("instructions missing from the new session: %v", opened)
	}
	if rules := grokRules(opened[0]); strings.Contains(rules, "agent message send") || strings.Contains(rules, "AskUserQuestion") || !strings.Contains(rules, "projmux create agent") {
		t.Errorf("guidance names commands Grok lacks: %s", rules)
	}
	if got := fmt.Sprint(grokFrames(t, f, "session/set_config_option")); !strings.Contains(got, "configId:model") || !strings.Contains(got, "value:grok-4.6") || !strings.Contains(got, "configId:reasoning_effort") || !strings.Contains(got, "value:low") {
		t.Fatalf("settings: %s", got)
	}
	if got := grokPrompt(grokFrames(t, f, "session/prompt")[0]); got != "hold" {
		t.Fatalf("first prompt = %q", got)
	}
	// Input to a running turn is refused, not queued.
	for _, verb := range []string{"steer", "deliver"} {
		if out, err := exec.CommandContext(ctx, f.binary, "agent", "turn", verb, first.ref, "--", "more").CombinedOutput(); err == nil || !bytes.Contains(out, []byte("does not support")) {
			t.Errorf("%s: %v %s", verb, err, out)
		}
	}
	detachedResumeCLI(t, ctx, f, "agent", "turn", "interrupt", first.ref)
	wait(false)
	detachedResumeCLI(t, ctx, f, "agent", "turn", "start", first.ref, "--", "list files")
	live, err := client.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: first.ref})
	if err != nil {
		t.Fatal(err)
	}
	var events string
	processCLIUntil(t, ctx, func() bool {
		batch, err := client.ReadAgentProcessEvents(ctx, core.AgentProcessEventsRequest{Agent: first.ref, Binding: live.Binding})
		if err != nil {
			t.Fatal(err)
		}
		events = ""
		for _, e := range batch.Events {
			events += string(e.Payload) + "\n"
		}
		return strings.Contains(events, "end_turn")
	})
	for _, want := range []string{"cancelled", "List files", `"completed"`, "answer"} {
		if !strings.Contains(events, want) {
			t.Errorf("missing %s in %s", want, events)
		}
	}
	if strings.Contains(events, "subagent words") {
		t.Error("a subagent's own session reached the Agent's events")
	}
	for _, refused := range []struct {
		want string
		args []string
	}{
		{`capability message.send unsupported for provider "grok"`, []string{"agent", "message", "send", first.ref, "--source", first.ref, "--", "hello"}},
		{"question-provider-unsupported", []string{"agent", "question", "list", first.ref}},
		{"unknown agent integrate agent-kind: grok", []string{"agent", "integrate", "grok"}},
		{"sessions-provider-unsupported", []string{"agent", "sessions", "list", first.ref}},
	} {
		if out, err := exec.CommandContext(ctx, f.binary, refused.args...).CombinedOutput(); err == nil || !strings.Contains(string(out), refused.want) {
			t.Errorf("%v: %v %s", refused.args, err, out)
		}
	}
	image := filepath.Join(f.root, "one.gif")
	if err := os.WriteFile(image, []byte("GIF89a"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(ctx, f.binary, "agent", "turn", "start", first.ref, "--image", image, "--", "look").CombinedOutput(); err == nil || !bytes.Contains(out, []byte("--image requires an Antigravity process Agent")) {
		t.Errorf("image: %v %s", err, out)
	}
	snap, err := client.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: first.ref})
	if err != nil || !slices.Equal(snap.Actions, []string{"delete-stop", "interrupt", "respond", "stop", "turn", "validate"}) {
		t.Fatal(snap.Actions, err)
	}
	first.shutdown(t)
	reg := mustRegistry(t, f)
	agent, ok := reg.Agent(strings.TrimPrefix(first.ref, "uid:"))
	if !ok || agent.Spec.Provider != providerGrok || agent.Status.SessionRef == nil || agent.Status.SessionRef.Grok == nil || agent.Status.SessionRef.Grok.ConversationID != record.SessionID {
		t.Fatalf("recorded conversation: %+v", agent)
	}
}

func TestGrokRelaunchCLI(t *testing.T) {
	f := newGrokCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	_, paths := grokSDK(t, f)
	if _, err := persona.NewDefaultStore(paths).Write("revised", []byte("updated instructions")); err != nil {
		t.Fatal(err)
	}
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", providerGrok, "--profile", "none", "--", "initial"))
	old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" && r.TurnID == "" })
	first.shutdown(t)
	cleanupDetachedResume(t, f, first.ref)
	detachedResumeCLI(t, ctx, f, "agent", "resume", first.ref, "--detach")
	out := detachedResumeCLI(t, ctx, f, "agent", "relaunch", first.ref, "--yes", "--detach", "--model", "grok-4.6", "--effort", "medium", "--instructions", "revised", "--", "next task")
	if !bytes.Contains(out, []byte("foreground=detached")) {
		t.Fatal(string(out))
	}
	next := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool {
		return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != "" && r.TurnID == ""
	})
	if next.Binding.AgentUID != old.Binding.AgentUID || next.Binding.PaneUID != old.Binding.PaneUID || next.SessionID != old.SessionID {
		t.Fatal("identity changed")
	}
	loads := grokFrames(t, f, "session/load")
	if len(grokFrames(t, f, "session/new")) != 1 || len(loads) != 2 {
		t.Fatalf("loads = %v", loads)
	}
	// Grok ignores rules on load, so the new launch's first input carries them.
	if _, ok := loads[1]["_meta"]; ok {
		t.Fatalf("rules sent to a load: %v", loads[1])
	}
	var prompt string
	processCLIUntil(t, ctx, func() bool {
		prompts := grokFrames(t, f, "session/prompt")
		prompt = grokPrompt(prompts[len(prompts)-1])
		return strings.HasSuffix(prompt, "\n\nnext task")
	})
	if !strings.Contains(prompt, "updated instructions") {
		t.Fatalf("prompt = %q", prompt)
	}
	if out, err := exec.CommandContext(ctx, f.binary, "agent", "relaunch", first.ref, "--yes", "--host", "tmux").CombinedOutput(); err == nil || !bytes.Contains(out, []byte("nothing was changed")) {
		t.Fatalf("host change: %v %s", err, out)
	}
	detachedResumeCLI(t, ctx, f, "agent", "stop", first.ref)
	detachedResumeCLI(t, ctx, f, "delete", "pane", "uid:"+next.Binding.PaneUID, "--yes")
	if out, err := exec.CommandContext(ctx, f.binary, "agent", "resume", first.ref, "--wait-for-peer").CombinedOutput(); err == nil || !bytes.Contains(out, []byte("Grok does not support --wait-for-peer")) {
		t.Fatalf("wait for peer: %v %s", err, out)
	}
	reg := mustRegistry(t, f)
	if _, ok := reg.Pane(next.Binding.PaneUID); ok {
		t.Fatal("a refused resume restored the deleted Pane")
	}
}

func TestGrokApprovalsCLI(t *testing.T) {
	f := newGrokCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	client, _ := grokSDK(t, f)
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", providerGrok, "--profile", "none", "--", "ask"))
	for i, flag := range []string{"--allow", "--deny"} {
		var item core.ApprovalRequest
		processCLIUntil(t, ctx, func() bool {
			list, err := client.ListApprovals(ctx, first.ref)
			if err != nil || list.Provider != providerGrok || list.Answering != "projmux" {
				t.Fatal(list, err)
			}
			if len(list.Requests) != 1 {
				return false
			}
			item = list.Requests[0]
			return item.ToolName == fmt.Sprintf("Run step %d", i+1)
		})
		out := detachedResumeCLI(t, ctx, f, "agent", "approval", "list", first.ref)
		if !bytes.Contains(out, []byte(item.ID)) || !slices.Equal(item.Answers, []string{"allow", "deny"}) {
			t.Fatalf("list: %s %+v", out, item)
		}
		detachedResumeCLI(t, ctx, f, "agent", "approval", "answer", first.ref, item.ID, flag)
	}
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" && r.TurnID == "" })
	first.shutdown(t)
}

func TestGrokRefusalsCLI(t *testing.T) {
	f := newGrokCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	refused := func(want string, args ...string) {
		t.Helper()
		out, err := exec.CommandContext(ctx, f.binary, args...).CombinedOutput()
		if err == nil || !strings.Contains(string(out), want) {
			t.Errorf("%v: %v %s; want %q", args, err, out, want)
		}
		if reg := mustRegistry(t, f); slices.ContainsFunc(reg.Agents, func(a coremetadata.Agent) bool { return a.Status.Phase == coremetadata.PhaseRunning }) {
			t.Errorf("%v left a Running Agent", args)
		}
	}
	create := f.args("--provider", providerGrok, "--profile", "none")
	refused(`grok does not offer model "grok-9"; choose one of: grok-4.6, grok-4.5`, append(slices.Clone(create), "--model", "grok-9")...)
	refused(`grok does not offer effort "max"; choose one of: high, medium, low`, append(slices.Clone(create), "--effort", "max")...)
	refused("use --host process", "create", "agent", "--provider", providerGrok, "--host", "tmux", "--project", "uid:"+f.project, "--window", "uid:"+f.window)
	refused("use --host process", "create", "window", "--provider", providerGrok, "--host", "tmux", "--project", "uid:"+f.project)
	signedOut := f.trace + ".signed-out"
	if err := os.WriteFile(signedOut, nil, 0600); err != nil {
		t.Fatal(err)
	}
	refused("run `grok login`", create...)
	refused("run `grok login`", append(slices.Clone(create), "--detach")...)
	if err := os.Remove(filepath.Join(f.root, "grok")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", f.root+":/usr/bin:/bin")
	refused("selected runner is not installed: grok; install the Grok CLI", create...)
}

func TestGrokCapabilitiesCLI(t *testing.T) {
	f := newGrokCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	supported := []string{"mark-offline", "relaunch", "resume", "status.get", "status.set", "stop", "topic.clear", "topic.get", "topic.set", "turn.interrupt", "turn.start", "wait.idle"}
	read := func(args ...string) core.Capabilities {
		t.Helper()
		var out core.Capabilities
		if err := json.Unmarshal(detachedResumeCLI(t, ctx, f, append([]string{"agent", "capabilities", "-o", "json"}, args...)...), &out); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range out.Capabilities {
			if e.Mode != "unsupported" {
				got = append(got, e.Action)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, supported) {
			t.Errorf("%v supported = %v, want %v", args, got, supported)
		}
		return out
	}
	read("--provider", providerGrok)
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", providerGrok, "--profile", "none"))
	for _, e := range read(first.ref).Capabilities {
		if want, ok := map[string]bool{"stop": true, "turn.start": true, "relaunch": true, "wait.idle": true, "turn.interrupt": false}[e.Action]; ok && (e.Available == nil || *e.Available != want) {
			t.Errorf("running: %+v", e)
		}
	}
	first.shutdown(t)
}
