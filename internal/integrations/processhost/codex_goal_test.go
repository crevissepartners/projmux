package processhost

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type codexFixtureGoal struct {
	objective, status string
	open              bool // a turn is running
}

// answer serves one goal request and returns the turn it opened, if any.
func (g *codexFixtureGoal) answer(mode, method string, id, raw json.RawMessage, out *json.Encoder, emit func(string, any)) string {
	if strings.Contains(mode, "goals-silent") {
		return ""
	}
	if strings.Contains(mode, "goals-disabled") {
		_ = out.Encode(map[string]any{"id": id, "error": map[string]any{"code": -32600, "message": "goals feature is disabled"}})
		return ""
	}
	reply := func(result any) { _ = out.Encode(map[string]any{"id": id, "result": result}) }
	// A "+before=" or "+after=" suffix reports a stop around a reply that still
	// reads the goal as it was: the read-back's, or before an unannounced set's.
	report := func(when string) {
		switch _, status, _ := strings.Cut(mode, "+"+when+"="); status {
		case "":
		case "cleared":
			emit("thread/goal/cleared", map[string]any{"threadId": "thread"})
		default:
			emit("thread/goal/updated", map[string]any{"threadId": "thread", "turnId": nil, "goal": map[string]string{"objective": g.objective, "status": status}})
		}
	}
	if method == "thread/goal/get" {
		var goal any
		if g.status != "" {
			goal = map[string]string{"objective": g.objective, "status": g.status}
		}
		report("before")
		reply(map[string]any{"goal": goal})
		report("after")
		return ""
	}
	if strings.Contains(mode, "goals-set-dropped") {
		return ""
	}
	var p struct{ Objective, Status string }
	_ = json.Unmarshal(raw, &p)
	if p.Objective == "refused" {
		_ = out.Encode(map[string]any{"id": id, "error": map[string]any{"code": -32600, "message": "refused"}})
		return ""
	}
	if p.Objective != "" {
		g.objective = p.Objective
	}
	g.status = p.Status
	if strings.Contains(mode, "goals-reply-lost") {
		return ""
	}
	if !strings.Contains(mode, "goals-unannounced") {
		emit("thread/goal/updated", map[string]any{"threadId": "thread", "turnId": nil, "goal": map[string]string{"objective": g.objective, "status": g.status}})
	}
	opened := ""
	// Codex opens a turn itself for an active goal on an idle thread, and its
	// start can be on the wire before the reply.
	if g.status == "active" && !g.open {
		g.open, opened = true, "goal-turn"
		emit("turn/started", map[string]any{"threadId": "thread", "turn": map[string]string{"id": opened}})
	}
	report("before")
	reply(map[string]any{"goal": map[string]string{"objective": g.objective, "status": g.status}})
	return opened
}

type goalNotices struct {
	mu   sync.Mutex
	seen []string
}

func (n *goalNotices) add(operation GoalOperation, cause GoalCause) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.seen = append(n.seen, string(operation)+"."+string(cause))
}

func (n *goalNotices) all() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.seen)
}

func goalStart(t *testing.T, mode string) (*CodexHandle, string, *goalNotices) {
	t.Helper()
	host := testHost(t, func(_ *Transactions, l *Limits) { l.Startup = 10 * time.Second })
	log := filepath.Join(t.TempDir(), "wire.jsonl")
	cmd := fixtureCommand(mode)
	cmd.Env = append(cmd.Env, "PROCESSHOST_CODEX_LOG="+log)
	cmd.Dir = t.TempDir()
	notices := &goalNotices{}
	config := codexSettings()
	config.GoalNotice = notices.add
	c, err := host.StartCodex(context.Background(), Launch{Binding: binding(), Command: cmd}, config)
	if c != nil {
		t.Cleanup(func() { stopResume(t, c.handle) })
	}
	if err != nil {
		t.Fatal(err)
	}
	return c, log, notices
}

func goalSets(t *testing.T, log string) []map[string]any {
	t.Helper()
	var sets []map[string]any
	for _, msg := range codexWire(t, log) {
		if string(msg["method"]) != `"thread/goal/set"` {
			continue
		}
		var params map[string]any
		if err := json.Unmarshal(msg["params"], &params); err != nil {
			t.Fatal(err)
		}
		sets = append(sets, params)
	}
	return sets
}

func goalRequests(t *testing.T, log string) int {
	t.Helper()
	wire := codexWire(t, log)
	return countMethod(wire, "thread/goal/get") + countMethod(wire, "thread/goal/set")
}

func wantRegistered(t *testing.T, log, objective string) {
	t.Helper()
	sets := goalSets(t, log)
	want := map[string]any{"threadId": "thread", "objective": objective, "status": "active", "origin": "user"}
	if len(sets) != 1 || len(sets[0]) != len(want) {
		t.Fatalf("goal sets: %v", sets)
	}
	for key, value := range want {
		if sets[0][key] != value {
			t.Fatalf("goal %s: %v", key, sets[0])
		}
	}
}

func wireInputs(t *testing.T, log, method string) []string {
	t.Helper()
	var texts []string
	for _, msg := range codexWire(t, log) {
		if string(msg["method"]) != `"`+method+`"` {
			continue
		}
		var params struct {
			Input []struct{ Text string }
		}
		if err := json.Unmarshal(msg["params"], &params); err != nil {
			t.Fatal(err)
		}
		texts = append(texts, params.Input[0].Text)
	}
	return texts
}

func TestCodexOperatorInputRegistersGoal(t *testing.T) {
	const input = "  /goal \n ship the fix \n"
	for _, tc := range []struct {
		name, method string
		running      bool
		send         func(*CodexHandle, Authority) error
	}{
		{"turn", "turn/start", false, func(c *CodexHandle, a Authority) error {
			return c.OperatorTurn(context.Background(), a, "goal-input", input)
		}},
		{"deliver idle", "turn/start", false, func(c *CodexHandle, a Authority) error {
			_, err := c.OperatorDeliver(context.Background(), a, "goal-input", input)
			return err
		}},
		{"deliver running", "turn/steer", true, func(c *CodexHandle, a Authority) error {
			_, err := c.OperatorDeliver(context.Background(), a, "goal-input", input)
			return err
		}},
		{"steer", "turn/steer", true, func(c *CodexHandle, a Authority) error {
			_, err := c.OperatorSteer(context.Background(), a, "goal-input", input)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, log, notices := goalStart(t, "codex-goals")
			a := codexAuthority(c)
			if tc.running {
				if err := c.Turn(context.Background(), a, "first", "hold"); err != nil {
					t.Fatal(err)
				}
			}
			if err := tc.send(c, a); err != nil {
				t.Fatal(err)
			}
			wantRegistered(t, log, "ship the fix")
			if got := wireInputs(t, log, tc.method); len(got) != 1 || got[0] != input {
				t.Fatalf("input bytes: %q", got)
			}
			// An ended first turn is followed by the one the goal opens.
			want := "goal-turn"
			if tc.running {
				want = "turn-1"
			}
			// No wait: the goal's turn is known before the next input is admitted.
			s, err := c.Observe(binding())
			if err != nil || s.Turn != want || s.State != "ready" || len(notices.all()) != 0 {
				t.Fatalf("after registration: %+v %v %v", s, err, notices.all())
			}
		})
	}
}

func TestCodexGoalRegistrationIgnoresOtherInput(t *testing.T) {
	c, log, notices := goalStart(t, "codex-peer-goals")
	a := codexAuthority(c)
	deliver := func(operation, prompt string) {
		t.Helper()
		if _, err := c.OperatorDeliver(context.Background(), a, operation, prompt); err != nil {
			t.Fatal(err)
		}
		observeUntil(t, c.handle, func(s Snapshot) bool { return s.Turn == "" })
	}
	for i, prompt := range []string{"/goal", "/goal   ", "/goal clear", "/goal PAUSE", "/goal resume", "/goal edit", "/goals ship", "/goalship", "say /goal ship", "plain"} {
		deliver("plain-"+string(rune('a'+i)), prompt)
	}
	// Question answers and host moves use the plain methods; a peer has its own.
	if _, err := c.DeliverUserTurn(context.Background(), a, "answer", "/goal from an answer"); err != nil {
		t.Fatal(err)
	}
	observeUntil(t, c.handle, func(s Snapshot) bool { return s.Turn == "" })
	if err := c.Turn(context.Background(), a, "transfer", "/goal from a plain turn"); err != nil {
		t.Fatal(err)
	}
	observeUntil(t, c.handle, func(s Snapshot) bool { return s.Turn == "" })
	if _, err := c.DeliverPeerContext(context.Background(), a, "peer", "/goal from a peer", func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	observeUntil(t, c.handle, func(s Snapshot) bool { return s.Turn == "" })
	if n := goalRequests(t, log); n != 0 || len(notices.all()) != 0 {
		t.Fatalf("plain input made %d goal requests, notices %v", n, notices.all())
	}
	deliver("too-long", "/goal "+strings.Repeat("가", goalObjectiveLimit+1))
	if n := goalRequests(t, log); n != 0 || !slices.Equal(notices.all(), []string{"register.too-long"}) {
		t.Fatalf("over limit: %d requests, notices %v", n, notices.all())
	}
	// Registering opens the goal's own turn, which the fixture leaves running.
	if _, err := c.OperatorDeliver(context.Background(), a, "at-limit", "/goal "+strings.Repeat("가", goalObjectiveLimit)); err != nil {
		t.Fatal(err)
	}
	observeUntil(t, c.handle, func(s Snapshot) bool { return s.Turn == "goal-turn" })
	wantRegistered(t, log, strings.Repeat("가", goalObjectiveLimit))
}

func TestCodexGoalRegistrationFailureKeepsInput(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		gets       int
		notices    []string
	}{
		{"feature off", "codex-goals-disabled", 0, []string{"register.refused"}},
		{"method unknown", "codex-normal", 0, []string{"register.refused"}},
		{"no reply, not applied", "codex-goals-set-dropped", 1, []string{"register.no-reply"}},
		{"no reply, applied", "codex-goals-reply-lost", 1, nil},
		{"nothing answers", "codex-goals-silent", 1, []string{"register.no-reply"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, log, notices := goalStart(t, tc.mode)
			a := codexAuthority(c)
			d, err := c.OperatorDeliver(context.Background(), a, "goal-input", "/goal hold")
			if err != nil || d.Mode != UserTurnStart || d.TurnID != "turn-1" {
				t.Fatalf("delivery: %+v %v", d, err)
			}
			wire := codexWire(t, log)
			if countMethod(wire, "turn/start") != 1 || countMethod(wire, "thread/goal/set") != 1 || countMethod(wire, "thread/goal/get") != tc.gets {
				t.Fatalf("wire: start %d set %d get %d", countMethod(wire, "turn/start"), countMethod(wire, "thread/goal/set"), countMethod(wire, "thread/goal/get"))
			}
			if !slices.Equal(notices.all(), tc.notices) {
				t.Fatalf("notices: %v", notices.all())
			}
			if err := c.Interrupt(context.Background(), a, "turn-1"); err != nil {
				t.Fatalf("owner after failed registration: %v", err)
			}
		})
	}
}

// A set whose reply is lost is confirmed only by an active goal: the same words
// on a paused or finished goal do not show that the set landed.
func TestCodexGoalConfirmationNeedsActiveGoal(t *testing.T) {
	for _, tc := range []struct {
		status  string
		notices []string
	}{
		{"active", nil},
		{"paused", []string{"register.no-reply"}},
		{"complete", []string{"register.no-reply"}},
	} {
		t.Run(tc.status, func(t *testing.T) {
			c, log, notices := goalStart(t, "codex-goals-set-dropped:"+tc.status)
			if _, err := c.OperatorDeliver(context.Background(), codexAuthority(c), "goal-input", "/goal seeded"); err != nil {
				t.Fatal(err)
			}
			wire := codexWire(t, log)
			if countMethod(wire, "thread/goal/set") != 1 || countMethod(wire, "thread/goal/get") != 1 {
				t.Fatalf("wire: set %d get %d", countMethod(wire, "thread/goal/set"), countMethod(wire, "thread/goal/get"))
			}
			if !slices.Equal(notices.all(), tc.notices) {
				t.Fatalf("notices: %v", notices.all())
			}
		})
	}
}

// A goal confirmed by a reply alone marks its turn results, and a stop reported
// around that reply wins over it in either order.
func TestCodexConfirmedGoalMarksTurnResults(t *testing.T) {
	// The third turn ends after the goal was reported complete.
	const threeTurns = "steps:end start end start goal=complete end"
	for _, tc := range []struct {
		name, mode, steps string
		want              []bool
	}{
		{"read back", "codex-goals-reply-lost", threeTurns, []bool{true, true, false}},
		{"set reply only", "codex-goals-unannounced", threeTurns, []bool{true, true, false}},
		{"complete after the reply", "codex-goals-reply-lost+after=complete", "steps:end", []bool{false}},
		{"cleared after the reply", "codex-goals-reply-lost+after=cleared", "steps:end", []bool{false}},
		{"complete before the reply", "codex-goals-reply-lost+before=complete", "steps:end", []bool{false}},
		{"cleared before the reply", "codex-goals-reply-lost+before=cleared", "steps:end", []bool{false}},
		{"complete before the set reply", "codex-goals-unannounced+before=complete", "steps:end", []bool{false}},
		{"cleared before the set reply", "codex-goals-unannounced+before=cleared", "steps:end", []bool{false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _, notices := goalStart(t, tc.mode)
			a := codexAuthority(c)
			if err := c.OperatorTurn(context.Background(), a, "goal-input", "/goal hold"); err != nil {
				t.Fatal(err)
			}
			if len(notices.all()) != 0 {
				t.Fatalf("notices: %v", notices.all())
			}
			if _, err := c.OperatorSteer(context.Background(), a, "finish", tc.steps); err != nil {
				t.Fatal(err)
			}
			var got []bool
			observeUntil(t, c.handle, func(Snapshot) bool {
				events, _, err := c.Events(binding(), 0)
				if err != nil {
					t.Fatal(err)
				}
				got = nil
				for _, event := range events {
					if event.Kind == "turn-result" {
						got = append(got, event.GoalContinues)
					}
					// A marked reply stays inside the adapter: no event carries a
					// goal reply's result, a goal that names no thread beside it.
					var params map[string]json.RawMessage
					if event.Kind == "provider-event" && json.Unmarshal(event.Raw, &params) == nil &&
						params["goal"] != nil && params["threadId"] == nil {
						t.Fatalf("goal reply as an event: %s", event.Raw)
					}
				}
				return len(got) == len(tc.want)
			})
			if !slices.Equal(got, tc.want) {
				t.Fatalf("continued turns: %v, want %v", got, tc.want)
			}
		})
	}
}

// A second registration with no message since the first one's reply leaves the
// first goal known when it is refused, and continues for itself when it is not.
func TestCodexSecondGoalKeepsTheFirstReply(t *testing.T) {
	for _, tc := range []struct {
		name, second string
		notices      []string
	}{
		{"refused", "refused", []string{"register.refused"}},
		{"accepted", "other", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, log, notices := goalStart(t, "codex-goals-unannounced")
			a := codexAuthority(c)
			if err := c.OperatorTurn(context.Background(), a, "goal-input", "/goal hold"); err != nil {
				t.Fatal(err)
			}
			if _, err := c.OperatorSteer(context.Background(), a, "second-goal", "/goal "+tc.second); err != nil {
				t.Fatal(err)
			}
			if sets := goalSets(t, log); len(sets) != 2 || !slices.Equal(notices.all(), tc.notices) {
				t.Fatalf("sets %v notices %v", sets, notices.all())
			}
			if _, err := c.OperatorSteer(context.Background(), a, "finish", "steps:end start goal=complete end"); err != nil {
				t.Fatal(err)
			}
			var got []bool
			observeUntil(t, c.handle, func(Snapshot) bool {
				events, _, err := c.Events(binding(), 0)
				if err != nil {
					t.Fatal(err)
				}
				got = nil
				for _, event := range events {
					if event.Kind == "turn-result" {
						got = append(got, event.GoalContinues)
					}
				}
				return len(got) == 2
			})
			if !slices.Equal(got, []bool{true, false}) {
				t.Fatalf("continued turns: %v", got)
			}
		})
	}
}

// A resumed thread with a goal reports it before its first turn, so that turn is
// already marked as continued.
func TestCodexResumedGoalMarksFirstTurnResult(t *testing.T) {
	for _, tc := range []struct {
		status    string
		continues bool
	}{
		{"active", true},
		{"paused", false},
	} {
		t.Run(tc.status, func(t *testing.T) {
			old, launch, _ := codexStart(t, testHost(t, nil), "codex-resumed-goal-"+tc.status)
			prior, err := old.Observe(launch.Binding)
			if err != nil {
				t.Fatal(err)
			}
			record := savedRecord(t, "codex", prior)
			stopResume(t, old.handle)
			h := testHost(t, nil)
			launch.Binding = resumedBinding()
			launch.Binding.Host = h.instance
			c, err := h.ResumeCodex(context.Background(), launch, codexSettings(), record)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { stopResume(t, c.handle) })
			var result *Event
			waitResume(t, c.handle, func(Snapshot) bool {
				events, _, err := c.Events(launch.Binding, 0)
				if err != nil {
					t.Fatal(err)
				}
				for _, event := range events {
					if event.Kind == "turn-result" {
						result = &event
					}
				}
				return result != nil
			})
			if result.GoalContinues != tc.continues {
				t.Fatalf("goal %s: continues %t", tc.status, result.GoalContinues)
			}
		})
	}
}

func TestCodexPauseGoalOnlyWhileActive(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		sets       int
		notices    []string
	}{
		{"active", "codex-goals:active", 1, nil},
		{"none", "codex-goals", 0, nil},
		{"complete", "codex-goals:complete", 0, nil},
		{"paused", "codex-goals:paused", 0, nil},
		{"no reply", "codex-goals-silent:active", 0, []string{"pause.no-reply"}},
		{"refused", "codex-goals-disabled:active", 0, []string{"pause.refused"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, log, notices := goalStart(t, tc.mode)
			started := time.Now()
			c.PauseGoal(context.Background(), codexAuthority(c))
			if elapsed := time.Since(started); elapsed > goalPauseTimeout+2*time.Second {
				t.Fatalf("pause held the stop for %s", elapsed)
			}
			sets := goalSets(t, log)
			if len(sets) != tc.sets || !slices.Equal(notices.all(), tc.notices) {
				t.Fatalf("sets %v notices %v", sets, notices.all())
			}
			if tc.sets == 1 && (len(sets[0]) != 3 || sets[0]["status"] != "paused" || sets[0]["origin"] != "automatic") {
				t.Fatalf("pause params: %v", sets[0])
			}
		})
	}
}

func TestCodexPauseGoalRefusesStaleAuthority(t *testing.T) {
	c, log, _ := goalStart(t, "codex-goals:active")
	a := codexAuthority(c)
	a.Session = "another"
	c.PauseGoal(context.Background(), a)
	if n := goalRequests(t, log); n != 0 {
		t.Fatalf("stale pause made %d requests", n)
	}
}

func TestCodexInterruptPausesActiveGoal(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		refused    bool
		sets       int
	}{
		{"accepted", "codex-goals:active", false, 1},
		{"refused", "codex-interrupt-refusal-goals:active", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, log, _ := goalStart(t, tc.mode)
			a := codexAuthority(c)
			if err := c.Turn(context.Background(), a, "first", "hold"); err != nil {
				t.Fatal(err)
			}
			err := c.Interrupt(context.Background(), a, "turn-1")
			if (err != nil) != tc.refused {
				t.Fatalf("interrupt: %v", err)
			}
			if sets := goalSets(t, log); len(sets) != tc.sets || (tc.sets == 1 && sets[0]["status"] != "paused") {
				t.Fatalf("sets: %v", sets)
			}
			if tc.refused && goalRequests(t, log) != 0 {
				t.Fatal("refused interrupt read the goal")
			}
		})
	}
}

func TestCodexGoalRequestsRaceControl(t *testing.T) {
	c, _, _ := goalStart(t, "codex-goals")
	a := codexAuthority(c)
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = c.OperatorDeliver(context.Background(), a, "goal-input", "/goal hold") })
	wg.Go(func() { c.PauseGoal(context.Background(), a) })
	wg.Go(func() { _, _ = c.OperatorDeliver(context.Background(), a, "more", "/goal again") })
	wg.Go(func() { _, _ = c.Observe(binding()) })
	wg.Wait()
	if s, err := c.Observe(binding()); err != nil || s.State != "ready" {
		t.Fatalf("after concurrent control: %+v %v", s, err)
	}
}
