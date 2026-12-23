package projmux

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func sharedAgentReads(r *AgentReads) agentReadSet {
	return agentReadSet{
		questions: r.ListQuestionsWithSource,
		approvals: r.ListApprovalsFileOnly,
		stored:    r.ReadStoredQuestions,
		one:       r.ReadStoredQuestion,
		snapshot:  r.ReadRegistrySnapshot,
	}
}

// readEveryAgent reads all Agents and one snapshot, at most limit at a time.
func (f *agentReadsFixture) readEveryAgent(t *testing.T, reads agentReadSet, limit int) [][]string {
	t.Helper()
	out := make([][]string, len(f.refs)+1)
	slots := make(chan struct{}, limit)
	var running sync.WaitGroup
	for i, ref := range f.refs {
		slots <- struct{}{}
		running.Add(1)
		go func() {
			defer running.Done()
			defer func() { <-slots }()
			out[i] = f.readAgent(t, reads, ref)
		}()
	}
	running.Wait()
	snapshot, err := reads.snapshot(context.Background())
	out[len(f.refs)] = []string{agentReadOutcome(t, snapshot, err)}
	return out
}

// One shared reader opens the Registry once for every read of 28 Agents, one at
// a time or eight at a time. The single reads of the same fixture open it 176
// times; TestSingleAgentReadsOpenTheRegistryPerRead holds that number.
func TestAgentReadsOpenRegistryOnce(t *testing.T) {
	f := newAgentReadsFixture(t)
	want := f.readEveryAgent(t, singleAgentReads(f.c), 1)
	if !strings.Contains(want[0][0], "native-pane-00") || !strings.Contains(want[0][1], "display fixture") {
		t.Fatalf("fixture reads are empty: %v", want[0])
	}
	for _, limit := range []int{1, 8} {
		reads := sharedAgentReads(f.c.NewAgentReads())
		var got [][]string
		opens := countRegistryOpens(t, f.path, func() { got = f.readEveryAgent(t, reads, limit) })
		if opens != 1 {
			t.Errorf("limit %d: the shared reader opened the Registry %d times, want 1", limit, opens)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("limit %d: shared reads differ from single reads", limit)
		}
	}

	// First reads that start together wait for one read of the file.
	load := loadAgentReadsRegistry
	t.Cleanup(func() { loadAgentReadsRegistry = load })
	var loads atomic.Int32
	var arrived sync.WaitGroup
	arrived.Add(8)
	loadAgentReadsRegistry = func(paths config.Paths) (m.Registry, bool, error) {
		loads.Add(1)
		// The read is made once every reader is about to read.
		arrived.Wait()
		return load(paths)
	}
	r := f.c.NewAgentReads()
	start := make(chan struct{})
	var readers sync.WaitGroup
	for range 8 {
		readers.Go(func() {
			<-start
			arrived.Done()
			if _, err := r.ReadRegistrySnapshot(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	opens := countRegistryOpens(t, f.path, func() { close(start); readers.Wait() })
	if opens != 1 || loads.Load() != 1 {
		t.Errorf("first reads together: %d opens, %d loads, want 1 and 1", opens, loads.Load())
	}
}

// addParityRows adds the rows a normal Agent list does not have: a
// ControlSession Agent, an unsupported provider, a name two Agents share and an
// answered secret question.
func (f *agentReadsFixture) addParityRows(t *testing.T) {
	t.Helper()
	r := &f.registry
	r.ControlSessions = []m.ControlSession{{APIVersion: m.APIVersion, Kind: m.KindControlSession, Metadata: m.ObjectMeta{UID: "control", Name: "home"}, Spec: m.ControlSessionSpec{Session: "home"}}}
	for uid, provider := range map[string]string{"ctl": "codex", "agy": "antigravity"} {
		window, pane := "win-"+uid, "pane-"+uid
		r.Windows = append(r.Windows, m.Window{APIVersion: m.APIVersion, Kind: m.KindWindow, Metadata: m.ObjectMeta{UID: window, Name: window, OwnerRef: &m.OwnerRef{Kind: m.KindControlSession, UID: "control"}}, Spec: m.WindowSpec{AnchorPaneRef: pane}})
		r.Panes = append(r.Panes, m.Pane{APIVersion: m.APIVersion, Kind: m.KindPane, Metadata: m.ObjectMeta{UID: pane, Name: pane, OwnerRef: &m.OwnerRef{Kind: m.KindAgent, UID: "agent-" + uid}}, Spec: m.PaneSpec{Role: m.PaneRoleAgent, Runtime: m.PaneRuntimeSpec{Kind: m.RuntimeTmux}}})
		r.Agents = append(r.Agents, m.Agent{APIVersion: m.APIVersion, Kind: m.KindAgent, Metadata: m.ObjectMeta{UID: "agent-" + uid, Name: "a-" + uid, OwnerRef: &m.OwnerRef{Kind: m.KindWindow, UID: window}}, Spec: m.AgentSpec{Provider: provider}, Status: m.AgentStatus{Phase: m.PhaseOffline, PaneRef: pane}})
	}
	shared, ok := r.Agent("agent-05")
	if !ok {
		t.Fatal("fixture Agent is missing")
	}
	shared.Metadata.Name = "a09"
	f.write(t, f.registry)
	questions := agentquestion.NewStore(f.c.paths.StateDir)
	secret, err := questions.Create(agentquestion.Record{ID: "question-0000000000000301", AgentUID: "agent-02", PaneUID: "pane-02", Generation: "old", Questions: json.RawMessage(`[{"id":"s1","question":"Token?","isSecret":true,"options":[{"label":"hidden"}]}]`), Deadline: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := questions.Answer(secret.ID, "agent-02", map[string]string{"Token?": "hidden"}); err != nil {
		t.Fatal(err)
	}
	f.question["uid:agent-02"] = secret.ID
}

// Every value, refusal code and refusal text of the shared reader is the one the
// Client method gives.
func TestAgentReadsMatchSingleReads(t *testing.T) {
	brokenFile := func(t *testing.T, path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("{ not a store"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	worlds := map[string]func(*testing.T, *agentReadsFixture){
		"rows": func(*testing.T, *agentReadsFixture) {},
		"broken question store": func(t *testing.T, f *agentReadsFixture) {
			questions := agentquestion.NewStore(f.c.paths.StateDir)
			for _, path := range []string{questions.Path(), questions.AsyncStore().Path(), questions.CLIAsyncStore().Path()} {
				brokenFile(t, path)
			}
		},
		"broken approval store": func(t *testing.T, f *agentReadsFixture) {
			brokenFile(t, agentapproval.NewStore(f.c.paths.StateDir).Path())
		},
		"missing registry": func(t *testing.T, f *agentReadsFixture) {
			if err := os.Remove(f.path); err != nil {
				t.Fatal(err)
			}
		},
		"broken registry": func(t *testing.T, f *agentReadsFixture) {
			f.writeBytes(t, []byte("{ not a registry"))
		},
	}
	for name, arrange := range worlds {
		t.Run(name, func(t *testing.T) {
			f := newAgentReadsFixture(t)
			f.addParityRows(t)
			arrange(t, f)
			refs := append(slices.Clone(f.refs), "uid:agent-ctl", "uid:agent-agy", "uid:agent-missing", "a09", "a02", "", "uid:")
			ctx := context.Background()
			single, shared := singleAgentReads(f.c), sharedAgentReads(f.c.NewAgentReads())
			for _, ref := range refs {
				want, got := f.readAgent(t, single, ref), f.readAgent(t, shared, ref)
				for i, read := range []string{"questions", "approvals", "stored", "one"} {
					if got[i] != want[i] {
						t.Errorf("%q %s:\n shared %s\n single %s", ref, read, got[i], want[i])
					}
				}
			}
			snapshot, err := single.snapshot(ctx)
			sharedSnapshot, sharedErr := shared.snapshot(ctx)
			if got, want := agentReadOutcome(t, sharedSnapshot, sharedErr), agentReadOutcome(t, snapshot, err); got != want {
				t.Errorf("snapshot:\n shared %s\n single %s", got, want)
			}
		})
	}
}

// The Registry is replaced just before the k-th time a read asks for it, for
// every k. The shared reader judges it as the single read does, and opens the
// file once, or twice when it had already read the file before the change.
func TestAgentReadsRegistryChangeAtEveryReadPoint(t *testing.T) {
	f := newAgentReadsFixture(t)
	type change struct {
		invalidates bool
		apply       func(*m.Registry, *m.Agent, *m.Pane)
	}
	changes := map[string]change{
		"pane": {true, func(_ *m.Registry, a *m.Agent, _ *m.Pane) { a.Status.PaneRef = "pane-01" }},
		"owner": {true, func(_ *m.Registry, a *m.Agent, _ *m.Pane) {
			a.Metadata.OwnerRef = &m.OwnerRef{Kind: m.KindWindow, UID: "win-01"}
		}},
		"provider": {true, func(_ *m.Registry, a *m.Agent, _ *m.Pane) {
			a.Spec.Provider = map[string]string{"claude": "codex", "codex": "claude"}[a.Spec.Provider]
		}},
		"phase":      {true, func(_ *m.Registry, a *m.Agent, _ *m.Pane) { a.Status.Phase = m.PhaseOffline }},
		"generation": {true, func(_ *m.Registry, _ *m.Agent, p *m.Pane) { p.Status.Activation.Generation = "gen-next" }},
		"conversation": {true, func(_ *m.Registry, _ *m.Agent, p *m.Pane) {
			p.Status.ProcessSession.ConnectionID = "replacement"
		}},
		"deleted": {true, func(r *m.Registry, a *m.Agent, _ *m.Pane) {
			uid := a.Metadata.UID
			r.Agents = slices.DeleteFunc(r.Agents, func(v m.Agent) bool { return v.Metadata.UID == uid })
		}},
		"unrelated agent": {false, func(r *m.Registry, _ *m.Agent, _ *m.Pane) {
			other, _ := r.Agent("agent-01")
			other.Metadata.Name = "renamed"
		}},
		"progress only": {false, func(_ *m.Registry, a *m.Agent, p *m.Pane) {
			a.Status.LastTransitionAt = time.Unix(1700000000, 0).UTC()
			p.Status.ProcessSession.TurnID = "turn-2"
		}},
	}
	// sites is how often one read of a running Agent asks for the Registry.
	sites := map[string]int{"questions": 5, "approvals": 1, "stored": 1, "one": 1, "snapshot": 1}
	ctx := context.Background()
	for _, index := range []string{"00", "04"} {
		ref, uid, pane := "uid:agent-"+index, "agent-"+index, "pane-"+index
		read := func(t *testing.T, reads agentReadSet, name string) string {
			switch name {
			case "questions":
				value, err := reads.questions(ctx, ref)
				return agentReadOutcome(t, value, err)
			case "approvals":
				value, err := reads.approvals(ctx, ref)
				return agentReadOutcome(t, value, err)
			case "stored":
				value, err := reads.stored(ctx, ref)
				return agentReadOutcome(t, value, err)
			case "one":
				value, err := reads.one(ctx, ref, f.question[ref])
				return agentReadOutcome(t, value, err)
			default:
				value, err := reads.snapshot(ctx)
				return agentReadOutcome(t, value, err)
			}
		}
		// run reads once while the file is replaced by next before the k-th ask.
		run := func(t *testing.T, shared bool, name string, k int, next []byte) (outcome string, asks, opens int) {
			t.Helper()
			f.write(t, f.registry)
			counted := func(load func() (m.Registry, error)) func() (m.Registry, error) {
				return func() (m.Registry, error) {
					asks++
					if asks == k {
						f.writeBytes(t, next)
					}
					return load()
				}
			}
			var reads agentReadSet
			if shared {
				r := f.c.NewAgentReads()
				r.client.loadRegistry = counted(r.client.loadRegistry)
				reads = sharedAgentReads(r)
			} else {
				c := *f.c
				c.loadRegistry = counted(func() (m.Registry, error) { return resources.Load(c.paths) })
				reads = singleAgentReads(&c)
			}
			opens = countRegistryOpens(t, f.path, func() { outcome = read(t, reads, name) })
			return outcome, asks, opens
		}
		for name, count := range sites {
			unchanged, asks, opens := run(t, true, name, 0, nil)
			if asks != count || opens != 1 {
				t.Fatalf("%s %s unchanged: %d asks, %d opens, want %d and 1", ref, name, asks, opens, count)
			}
			for label, c := range changes {
				registry := f.registry.Clone()
				agent, _ := registry.Agent(uid)
				row, _ := registry.Pane(pane)
				c.apply(&registry, agent, row)
				next, err := json.Marshal(registry)
				if err != nil {
					t.Fatal(err)
				}
				for k := 1; k <= count; k++ {
					want, _, _ := run(t, false, name, k, next)
					got, _, opens := run(t, true, name, k, next)
					if got != want {
						t.Errorf("%s %s %s at %d:\n shared %s\n single %s", ref, name, label, k, got, want)
					}
					if wantOpens := min(k, 2); opens != wantOpens {
						t.Errorf("%s %s %s at %d: %d opens, want %d", ref, name, label, k, opens, wantOpens)
					}
					if name != "questions" || k == 1 {
						continue
					}
					if c.invalidates && !strings.Contains(got, string(CodeQuestionStale)) {
						t.Errorf("%s %s at %d: a changed source was returned: %s", ref, label, k, got)
					}
					if !c.invalidates && got != unchanged {
						t.Errorf("%s %s at %d: an unrelated change altered the read: %s", ref, label, k, got)
					}
				}
			}
		}
	}
}

// Concurrent reads leave the shared Registry as the file reads.
func TestAgentReadsLeaveTheSharedRegistryUnchanged(t *testing.T) {
	f := newAgentReadsFixture(t)
	r := f.c.NewAgentReads()
	f.readEveryAgent(t, sharedAgentReads(r), 8)
	want, err := resources.Load(f.c.paths)
	if err != nil {
		t.Fatal(err)
	}
	if !r.held || !reflect.DeepEqual(r.registry, want) {
		t.Fatalf("shared Registry changed or was not held: held=%t", r.held)
	}
}

// A failed read is asked again, and a file that changes while it is read is not
// reused.
func TestAgentReadsReadAgainAfterAFailureOrAnUnstableStat(t *testing.T) {
	f := newAgentReadsFixture(t)
	r, ctx := f.c.NewAgentReads(), context.Background()
	f.writeBytes(t, []byte("{ not a registry"))
	if _, err := r.ReadRegistrySnapshot(ctx); err == nil || r.held {
		t.Fatalf("broken Registry: %v held=%t", err, r.held)
	}
	f.write(t, f.registry)
	if _, err := r.ReadRegistrySnapshot(ctx); err != nil || !r.held {
		t.Fatalf("repaired Registry: %v held=%t", err, r.held)
	}
	stat := statSnapshotRegistry
	t.Cleanup(func() { statSnapshotRegistry = stat })
	var stats uint64
	statSnapshotRegistry = func(paths config.Paths) (store.RegistryFileIdentity, error) {
		identity, err := stat(paths)
		stats++
		identity.Inode = stats
		return identity, err
	}
	opens := countRegistryOpens(t, f.path, func() {
		for range 2 {
			if _, err := r.ReadRegistrySnapshot(ctx); err != nil {
				t.Error(err)
			}
		}
	})
	if opens != 2 || r.held {
		t.Fatalf("unstable stat: %d opens, held=%t", opens, r.held)
	}
}

// Some files do not decide the read alone: an empty one is judged by the
// initialized marker, and a schema version 1 one by the directories it names.
// The second read of one shared reader still is the Client's.
func TestAgentReadsJudgeAgainWhatTheFileDoesNotDecide(t *testing.T) {
	type world struct {
		content func(root, cwd string) string
		change  func(t *testing.T, path, cwd string)
	}
	marker := func(t *testing.T, path, _ string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), "registry.initialized"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	version1 := func(root, cwd string) string {
		return `{"apiVersion":"projmux.io/v1alpha1","schemaVersion":1,"updatedAt":"2026-05-10T00:00:00Z",` +
			`"projects":[{"apiVersion":"projmux.io/v1alpha1","kind":"Project","metadata":{"uid":"proj","name":"old","createdAt":"2026-05-10T00:00:00Z"},"spec":{"root":"` + root + `","primaryWindowRef":"win"}}],` +
			`"windows":[{"apiVersion":"projmux.io/v1alpha1","kind":"Window","metadata":{"uid":"win","name":"shell","ownerRef":{"kind":"Project","uid":"proj"},"createdAt":"2026-05-10T00:00:00Z"},"spec":{"primaryPaneRef":"pane"}}],` +
			`"panes":[{"apiVersion":"projmux.io/v1alpha1","kind":"Pane","metadata":{"uid":"pane","name":"shell","ownerRef":{"kind":"Window","uid":"win"},"createdAt":"2026-05-10T00:00:00Z"},"spec":{"role":"shell","cwd":"` + cwd + `"}}],` +
			`"nameReservations":[{"kind":"Project","name":"old","uid":"proj"},{"scope":"proj","kind":"Window","name":"shell","uid":"win"},{"scope":"win","kind":"Pane","name":"shell","uid":"pane"}]}`
	}
	worlds := map[string]world{
		"empty file, then the marker": {func(string, string) string { return "" }, marker},
		"blank file, then the marker": {func(string, string) string { return " \n" }, marker},
		"version 1, then the Pane directory is gone": {version1, func(t *testing.T, _, cwd string) {
			t.Helper()
			if err := os.Remove(cwd); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for name, w := range worlds {
		t.Run(name, func(t *testing.T) {
			state, root, cwd := t.TempDir(), t.TempDir(), t.TempDir()
			c, err := NewClient(Options{ConfigDir: filepath.Join(state, "config"), StateDir: state, HomeDir: state})
			if err != nil {
				t.Fatal(err)
			}
			f := &agentReadsFixture{c: c, path: store.PathFor(state)}
			f.writeBytes(t, []byte(w.content(root, cwd)))
			r, ctx := c.NewAgentReads(), context.Background()
			read := func(snapshot func(context.Context) (core.RegistrySnapshot, error)) string {
				value, err := snapshot(ctx)
				return agentReadOutcome(t, value, err)
			}
			first := read(c.ReadRegistrySnapshot)
			if got := read(r.ReadRegistrySnapshot); got != first || strings.Contains(first, string(CodeRegistryUnavailable)) {
				t.Fatalf("first read:\n shared %s\n single %s", got, first)
			}
			w.change(t, f.path, cwd)
			want := read(c.ReadRegistrySnapshot)
			if want == first {
				t.Fatalf("the change did not alter the single read: %s", want)
			}
			if got := read(r.ReadRegistrySnapshot); got != want {
				t.Fatalf("second read:\n shared %s\n single %s", got, want)
			}
		})
	}
}
