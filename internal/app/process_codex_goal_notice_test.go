package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/core/aibadge"
	"github.com/crevissepartners/projmux/internal/core/notify"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// processCodexGoalNoticeProvider plays a "goal:" prompt as a script of the
// frames Codex sends around a goal. set and clear change the goal, end completes
// the open turn with that status, start is a turn Codex opens itself, and ask
// raises an approval and a question.
const processCodexGoalNoticeProvider = `  if prompt.startswith('goal:'):
   for step in prompt[5:].split():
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
  elif prompt=='controls' or prompt.startswith('{'):`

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
	script := patchFixture(t, processCodexProviderFixture, "  if prompt=='controls' or prompt.startswith('{'):", processCodexGoalNoticeProvider)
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
