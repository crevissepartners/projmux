package app

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/core/aibadge"
	"github.com/crevissepartners/projmux/internal/core/notify"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// processCodexGoalPlay plays a script of the frames Codex sends around a goal.
// set and clear change the goal, end completes the open turn with that status,
// start is a turn Codex opens itself, and ask raises an approval and a question.
const processCodexGoalPlay = `def play(steps):
 global turn,current
 for step in steps.split():
  k,_,v=step.partition('=')
  if k=='set':notify('thread/goal/updated',{'threadId':'process-thread','turnId':None,'goal':{'objective':'o','status':v}})
  elif k=='clear':notify('thread/goal/cleared',{'threadId':'process-thread'})
  elif k=='end':notify('turn/completed',{'threadId':'process-thread','turn':{'id':current,'status':v}})
  elif k=='start':
   turn+=1;current='turn-'+str(turn)
   notify('turn/started',{'threadId':'process-thread','turn':{'id':current}})
  elif k=='ask':
   emit({'id':900,'method':'item/commandExecution/requestApproval','params':{'threadId':'process-thread','turnId':current,'itemId':'command','startedAtMs':1,'command':'echo fixture','cwd':'/fixture','availableDecisions':['accept','decline','cancel']}})
   emit({'id':'900','method':'item/tool/requestUserInput','params':{'threadId':'process-thread','turnId':current,'itemId':'question','isBlocking':True,'questions':[{'id':'q','question':'Color?','options':[{'label':'blue'},{'label':'red'}]}]}})
def complete():`

// processCodexGoalReplies answers goal requests as the objective says, without
// ever reporting the goal active: "lost" applies the set and does not reply to
// it, and "+before=" or "+after=" reports a stop around the read-back, which
// still reads the goal as it was. "quiet+before=" reports it before the set's
// reply. "burst" and "burst-lost" write the confirming reply, of the set or of
// the read-back, together with three whole turns behind it.
const processCodexGoalReplies = `  mode,_,when=(goal['objective'] if goal else '').partition('+')
  def report(status):
   if status=='cleared':notify('thread/goal/cleared',{'threadId':'process-thread'})
   else:notify('thread/goal/updated',{'threadId':'process-thread','turnId':None,'goal':{'objective':goal['objective'],'status':status}})
  def burst():
   global emit,current,turn
   send,frames=emit,[]
   emit=lambda n:frames.append(json.dumps(n))
   reply({'goal':goal});complete()
   for _ in range(2):
    turn+=1;current='turn-'+str(turn)
    notify('turn/started',{'threadId':'process-thread','turn':{'id':current}});complete()
   emit=send;print('\n'.join(frames),flush=True)
  if method=='thread/goal/set' and mode in ('lost','burst-lost'):pass
  elif mode in ('burst','burst-lost'):burst()
  else:
   if when.startswith('before=') and (method=='thread/goal/get' or mode=='quiet'):report(when[7:])
   reply({'goal':goal})
   if method=='thread/goal/get' and when.startswith('after='):report(when[6:])
`

// processCodexGoalNoticeProvider is the fixture that plays a "goal:" input,
// whether it starts a turn or steers one, and leaves a "/goal " turn open.
func processCodexGoalNoticeProvider(t *testing.T) string {
	t.Helper()
	script := patchFixture(t, processCodexProviderFixture, "def complete():", processCodexGoalPlay)
	script = patchFixture(t, script, "  if prompt=='controls' or prompt.startswith('{'):",
		"  if prompt.startswith('goal:'):play(prompt[5:])\n  elif prompt=='controls' or prompt.startswith('{'):")
	script = patchFixture(t, script, "  elif prompt!='hold':complete()", "  elif prompt!='hold' and not prompt.startswith('/goal '):complete()")
	script = patchFixture(t, script, " elif method=='turn/interrupt':",
		" elif method=='turn/steer':\n  reply({'turnId':current});play(n['params']['input'][0]['text'][5:])\n elif method=='turn/interrupt':")
	return patchFixture(t, script, "  reply({'goal':goal})\n", processCodexGoalReplies)
}

// processNoticeLog records each notice the first time it is pushed, so a replayed
// event that only replaces its own entry is not counted again.
type processNoticeLog struct {
	notifyStore
	ids, events []string
}

func (l *processNoticeLog) Push(in notify.PushInput) (notify.Notification, notify.PushResult, error) {
	if !slices.Contains(l.ids, in.ID) {
		l.ids = append(l.ids, in.ID)
		l.events = append(l.events, in.Metadata[notify.MetaEvent])
	}
	return l.notifyStore.Push(in)
}

type processCodexGoalAttention struct {
	f          *processCodexFixture
	store      *processAttentionStore
	queue      *notify.Store
	log        *processNoticeLog
	projection *processAttentionProjection
	sent       int
}

func newProcessCodexGoalAttention(t *testing.T) *processCodexGoalAttention {
	t.Helper()
	script := processCodexGoalNoticeProvider(t)
	f := newProcessCodexFixture(t, func(root, _ string, env []string) processhost.Command {
		return processhost.Command{Path: "python3", Args: []string{"-u", "-c", script}, Env: env, Dir: root}
	})
	s, q, p := newProcessAttentionFixture(t, f.root, f.endpoint.binding, "codex")
	log := &processNoticeLog{notifyStore: q}
	p.queue = log
	return &processCodexGoalAttention{f: f, store: s, queue: q, log: log, projection: p}
}

func (g *processCodexGoalAttention) count(t *testing.T, kind string) int {
	t.Helper()
	events, _, err := g.f.endpoint.handle.Events(g.f.endpoint.binding, 0)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, event := range events {
		if event.Kind == kind {
			n++
		}
	}
	return n
}

// run sends one script, waits for every frame it names, projects the events,
// and returns the notices they added.
func (g *processCodexGoalAttention) run(t *testing.T, script string) []string {
	t.Helper()
	before := len(g.log.events)
	results := g.count(t, "turn-result") + strings.Count(script, "end=")
	pending := 0
	if strings.Contains(script, "ask") {
		pending = 2
	}
	g.sent++
	g.f.turn(t, "goal-"+strings.Repeat("x", g.sent), "goal:"+script)
	g.f.wait(t, func(s processhost.Snapshot) bool {
		return len(s.Pending) == pending && g.count(t, "turn-result") == results
	})
	g.sync(t)
	return slices.Clone(g.log.events[before:])
}

// steer registers objective as a goal from an operator's input, then plays
// script into the turn that input left open and returns the notices added.
func (g *processCodexGoalAttention) steer(t *testing.T, objective, script string) []string {
	t.Helper()
	handle, authority := g.f.endpoint.handle, g.f.endpoint.authority()
	if err := handle.OperatorTurn(context.Background(), authority, "register", "/goal "+objective); err != nil {
		t.Fatal(err)
	}
	if _, err := handle.OperatorSteer(context.Background(), authority, "play", "goal:"+script); err != nil {
		t.Fatal(err)
	}
	g.f.wait(t, func(processhost.Snapshot) bool { return g.count(t, "turn-result") == strings.Count(script, "end=") })
	g.sync(t)
	return slices.Clone(g.log.events)
}

func (g *processCodexGoalAttention) sync(t *testing.T) {
	t.Helper()
	if err := g.projection.sync(g.f.endpoint.handle, g.f.endpoint.binding); err != nil {
		t.Fatal(err)
	}
}

func (g *processCodexGoalAttention) badge(t *testing.T) string {
	t.Helper()
	return attentionRecord(t, g.store, g.f.endpoint.binding.Pane).badge()
}

func (g *processCodexGoalAttention) entries(t *testing.T) []notify.Notification {
	t.Helper()
	entries, err := g.queue.List()
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestProcessAttentionCodexGoalTurnsNotifyOnce(t *testing.T) {
	g := newProcessCodexGoalAttention(t)
	if got := g.run(t, "end=completed"); !slices.Equal(got, []string{"turn-complete"}) {
		t.Fatalf("turn without a goal: %q", got)
	}
	earlier := g.entries(t)

	got := g.run(t, "set=active end=completed start end=completed")
	if len(got) != 0 || g.badge(t) != aibadge.InProgress {
		t.Fatalf("goal turns: notices %q, badge %q", got, g.badge(t))
	}
	// A turn the goal continues neither removes nor acknowledges a notice.
	if now := g.entries(t); !reflect.DeepEqual(now, earlier) {
		t.Fatalf("queue changed: %+v, was %+v", now, earlier)
	}
	got = g.run(t, "set=complete end=completed")
	if !slices.Equal(got, []string{"turn-complete"}) || g.badge(t) != aibadge.ResponseComplete {
		t.Fatalf("achieved goal: notices %q, badge %q", got, g.badge(t))
	}

	// Reading the same events again, with or without the cursor, adds nothing.
	seen := len(g.log.ids)
	g.sync(t)
	g.projection = &processAttentionProjection{store: g.store, queue: g.log}
	if err := g.store.update(func(records map[string]processAttentionRecord) error {
		r := records[g.f.endpoint.binding.Pane]
		r.Sequence = 0
		records[g.f.endpoint.binding.Pane] = r
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	g.sync(t)
	if len(g.log.ids) != seen || g.badge(t) != aibadge.ResponseComplete {
		t.Fatalf("replay: notices %q, badge %q", g.log.events, g.badge(t))
	}
}

func TestProcessAttentionCodexGoalStopsNotify(t *testing.T) {
	g := newProcessCodexGoalAttention(t)
	for _, tc := range []struct{ name, script, event string }{
		{"complete", "set=complete end=completed", "turn-complete"},
		{"blocked", "set=blocked end=failed", "stop-failure"},
		{"budget", "set=budgetLimited end=completed", "turn-complete"},
		{"usage", "set=usageLimited end=failed", "stop-failure"},
		{"paused", "set=paused end=completed", "turn-complete"},
		{"cleared", "clear end=completed", "turn-complete"},
		// The goal is still active here: these two ends notify anyway.
		{"interrupted", "end=interrupted", "turn-complete"},
		{"failed", "end=failed", "stop-failure"},
	} {
		if got := g.run(t, "set=active end=completed"); len(got) != 0 || g.badge(t) != aibadge.InProgress {
			t.Fatalf("%s: running goal: notices %q, badge %q", tc.name, got, g.badge(t))
		}
		got := g.run(t, tc.script)
		if !slices.Equal(got, []string{tc.event}) || g.badge(t) != aibadge.ResponseComplete {
			t.Fatalf("%s: notices %q, badge %q", tc.name, got, g.badge(t))
		}
	}
}

func TestProcessAttentionCodexGoalRequestsNotifyAtOnce(t *testing.T) {
	g := newProcessCodexGoalAttention(t)
	got := g.run(t, "set=active ask")
	slices.Sort(got)
	if !slices.Equal(got, []string{"permission", "question"}) {
		t.Fatalf("requests during a goal: %q", got)
	}
}

// A goal confirmed by a reply alone notifies once, and a stop reported around
// that reply, in either order, still notifies in its turn.
func TestProcessAttentionCodexGoalConfirmedByReply(t *testing.T) {
	const threeTurns = "end=completed start end=completed start set=complete end=completed"
	for _, tc := range []struct{ name, objective, script string }{
		{"set reply only", "quiet", threeTurns},
		{"read back", "lost", threeTurns},
		{"complete after the reply", "lost+after=complete", "end=completed"},
		{"cleared after the reply", "lost+after=cleared", "end=completed"},
		{"complete before the reply", "lost+before=complete", "end=completed"},
		{"cleared before the reply", "lost+before=cleared", "end=completed"},
		{"complete before the set reply", "quiet+before=complete", "end=completed"},
		{"cleared before the set reply", "quiet+before=cleared", "end=completed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newProcessCodexGoalAttention(t)
			got := g.steer(t, tc.objective, tc.script)
			if !slices.Equal(got, []string{"turn-complete"}) || g.badge(t) != aibadge.ResponseComplete {
				t.Fatalf("notices %q, badge %q", got, g.badge(t))
			}
		})
	}
}

// Turns that end right behind the confirming reply, in the same write, are read
// with the goal already known.
func TestProcessAttentionCodexGoalReplyBeforeQueuedTurns(t *testing.T) {
	for _, tc := range []struct{ name, objective string }{
		{"set reply", "burst"},
		{"read back", "burst-lost"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newProcessCodexGoalAttention(t)
			if err := g.f.endpoint.handle.OperatorTurn(context.Background(), g.f.endpoint.authority(), "register", "/goal "+tc.objective); err != nil {
				t.Fatal(err)
			}
			g.f.wait(t, func(processhost.Snapshot) bool { return g.count(t, "turn-result") == 3 })
			g.sync(t)
			if len(g.log.events) != 0 || g.badge(t) != aibadge.InProgress {
				t.Fatalf("queued goal turns: notices %q, badge %q", g.log.events, g.badge(t))
			}
			got := g.run(t, "set=complete end=completed")
			if !slices.Equal(got, []string{"turn-complete"}) || g.badge(t) != aibadge.ResponseComplete {
				t.Fatalf("achieved goal: notices %q, badge %q", got, g.badge(t))
			}
		})
	}
}
