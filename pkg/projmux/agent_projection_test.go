package projmux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const agentProjectionRoot = "/srv/projection-root"

// agentProjectionRegistry holds one Project with a Root, its Window, and one
// Agent per case. Every case is chosen so the three read rules, or none of
// them, decide its result far from any time boundary.
func agentProjectionRegistry() (metadata.Registry, []string) {
	reg := metadata.NewRegistry()
	reg.Projects = []metadata.Project{{
		APIVersion: reg.APIVersion, Kind: metadata.KindProject,
		Metadata: metadata.ObjectMeta{UID: "project-p", Name: "p"},
		Spec:     metadata.ProjectSpec{Root: agentProjectionRoot},
	}}
	reg.Windows = []metadata.Window{{
		APIVersion: reg.APIVersion, Kind: metadata.KindWindow,
		Metadata: metadata.ObjectMeta{UID: "window-p", Name: "w", OwnerRef: &metadata.OwnerRef{Kind: metadata.KindProject, UID: "project-p"}},
	}}
	owner := &metadata.OwnerRef{Kind: metadata.KindWindow, UID: "window-p"}
	base := func(uid string) metadata.Agent {
		return metadata.Agent{
			APIVersion: reg.APIVersion, Kind: metadata.KindAgent,
			Metadata: metadata.ObjectMeta{UID: uid, Name: uid, OwnerRef: owner},
			Status:   metadata.AgentStatus{Phase: metadata.PhaseOffline},
		}
	}
	now := time.Now().UTC()
	var agents []metadata.Agent
	add := func(uid string, edit func(*metadata.Agent)) {
		a := base(uid)
		if edit != nil {
			edit(&a)
		}
		agents = append(agents, a)
	}
	add("agent-minimal", nil)
	add("agent-workspace-rule", func(a *metadata.Agent) {})
	add("agent-workspace-kept", func(a *metadata.Agent) {
		a.Spec.Workspace = metadata.AgentWorkspace{CWD: "/srv/own", AdditionalWritableRoots: []string{"/srv/extra"}}
	})
	add("agent-roots-only", func(a *metadata.Agent) {
		a.Spec.Workspace = metadata.AgentWorkspace{AdditionalWritableRoots: []string{"/srv/extra"}}
	})
	add("agent-interaction-fresh", func(a *metadata.Agent) {
		a.Status.Phase, a.Status.PaneRef = metadata.PhaseRunning, "pane-p"
		a.Status.Interaction = metadata.AgentInteraction{Kind: metadata.InteractionIdle, ObservedAt: now, Source: "hook"}
	})
	add("agent-interaction-stale", func(a *metadata.Agent) {
		a.Status.Phase, a.Status.PaneRef = metadata.PhaseRunning, "pane-p"
		a.Status.Interaction = metadata.AgentInteraction{Kind: metadata.InteractionIdle, ObservedAt: now.Add(-72 * time.Hour), Source: "hook"}
	})
	add("agent-activation-empty", func(a *metadata.Agent) {
		a.Status.Activation = metadata.AgentActivation{Source: "hook"}
	})
	add("agent-activation-kept", func(a *metadata.Agent) {
		a.Status.Activation = metadata.AgentActivation{State: metadata.ActivationPending, Reason: "r"}
	})
	add("agent-detached", func(a *metadata.Agent) {
		a.Metadata.OwnerRef = &metadata.OwnerRef{Kind: metadata.KindWindow, UID: "window-missing"}
	})
	add("agent-empty-containers", func(a *metadata.Agent) {
		a.Metadata.Labels = map[string]string{}
		a.Metadata.Annotations = map[string]string{}
		a.Spec.Workspace.AdditionalWritableRoots = []string{}
	})
	add("agent-full", func(a *metadata.Agent) {
		fillAgentProjectionFields(reflect.ValueOf(a).Elem())
		a.Metadata.UID, a.Metadata.Name = "agent-full", "agent-full"
		a.Metadata.OwnerRef = &metadata.OwnerRef{Kind: metadata.KindWindow, UID: "window-p"}
		a.Status.Phase, a.Status.PaneRef = metadata.PhaseRunning, "pane-p"
		a.Status.Interaction = metadata.AgentInteraction{Kind: metadata.InteractionIdle, ObservedAt: now, Source: "hook"}
		a.Status.Activation.State = metadata.ActivationPending
		a.Status.LastTermination.ObservedAt = now
		a.Status.LastTermination.ExitCode = new(int)
		*a.Status.LastTermination.ExitCode = 3
	})
	reg.Agents = agents
	uids := make([]string, 0, len(agents))
	for _, a := range agents {
		uids = append(uids, a.Metadata.UID)
	}
	return reg, uids
}

// The projection is the existing resource projection: the same core.Agent
// value, and the same JSON bytes as the internal Agent the shared reads return.
func TestPreparedAgentProjectionEqualsExistingResourceProjection(t *testing.T) {
	reg, uids := agentProjectionRegistry()
	for _, uid := range uids {
		want, found, err := lookupPublicResource(reg, metadata.KindAgent, uid)
		if err != nil || !found {
			t.Fatalf("%s existing projection: %v %v", uid, found, err)
		}
		got, ok := projectRegistryAgent(&reg, uid, time.Now())
		if !ok {
			t.Fatalf("%s: not found", uid)
		}
		if !reflect.DeepEqual(want, got) {
			t.Fatalf("%s differs:\nwant %+v\ngot  %+v", uid, want, got)
		}
		internal, _, _ := resources.ResourceFor(reg, metadata.KindAgent, uid)
		internalJSON, err := json.Marshal(internal)
		if err != nil {
			t.Fatal(err)
		}
		gotJSON, err := json.Marshal(got)
		if err != nil || !bytes.Equal(internalJSON, gotJSON) {
			t.Fatalf("%s JSON differs:\n%s\n%s\n%v", uid, internalJSON, gotJSON, err)
		}
	}
	// Each rule is exercised, not only agreed on.
	byUID := func(uid string) core.Agent {
		agent, ok := projectRegistryAgent(&reg, uid, time.Now())
		if !ok {
			t.Fatal(uid)
		}
		return agent
	}
	if got := byUID("agent-workspace-rule").Spec.Workspace.CWD; got != agentProjectionRoot {
		t.Fatalf("workspace rule: %q", got)
	}
	if got := byUID("agent-workspace-kept").Spec.Workspace.CWD; got != "/srv/own" {
		t.Fatalf("workspace kept: %q", got)
	}
	if got := byUID("agent-roots-only").Spec.Workspace.CWD; got != "" {
		t.Fatalf("roots-only workspace is not empty: %q", got)
	}
	if got := byUID("agent-detached").Spec.Workspace.CWD; got != "" {
		t.Fatalf("detached workspace: %q", got)
	}
	if got := byUID("agent-interaction-fresh").Status.Interaction.Kind; got != core.InteractionIdle {
		t.Fatalf("fresh interaction: %q", got)
	}
	if got := byUID("agent-interaction-stale").Status.Interaction; got.Kind != "" || got.Source != "" {
		t.Fatalf("stale interaction: %+v", got)
	}
	if got := byUID("agent-activation-empty").Status.Activation.State; got != core.ActivationNotRequested {
		t.Fatalf("activation rule: %q", got)
	}
	if got := byUID("agent-activation-kept").Status.Activation.State; got != core.ActivationPending {
		t.Fatalf("activation kept: %q", got)
	}
}

// The projection allocates less than the existing resource projection for the
// same Agent. Only the inequality is asserted.
func TestPreparedAgentProjectionAllocatesLessThanExistingResourceProjection(t *testing.T) {
	reg, _ := agentProjectionRegistry()
	const uid = "agent-full"
	now := time.Now()
	existing := testing.AllocsPerRun(20, func() {
		if _, found, err := lookupPublicResource(reg, metadata.KindAgent, uid); err != nil || !found {
			t.Fatal(found, err)
		}
	})
	direct := testing.AllocsPerRun(20, func() {
		if _, ok := projectRegistryAgent(&reg, uid, now); !ok {
			t.Fatal("not found")
		}
	})
	if direct >= existing {
		t.Fatalf("projection allocs %v, existing projection allocs %v", direct, existing)
	}
}

// A result owns its maps, slices and pointers: it shares none with the row or
// with another result, and changing it changes neither.
func TestPreparedAgentProjectionSharesNothing(t *testing.T) {
	reg, _ := agentProjectionRegistry()
	const uid = "agent-full"
	rowBefore, err := json.Marshal(reg.Agents)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := projectRegistryAgent(&reg, uid, time.Now())
	second, _ := projectRegistryAgent(&reg, uid, time.Now())
	if refs := agentProjectionSharedRefs(t, reflect.ValueOf(first), reflect.ValueOf(second), "agent"); refs == 0 {
		t.Fatal("fixture has no map, slice or pointer to compare")
	}
	pristine, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	first.Metadata.Labels["changed"] = "x"
	first.Metadata.Annotations["changed"] = "x"
	first.Metadata.OwnerRef.UID = "changed"
	first.Spec.Workspace.AdditionalWritableRoots[0] = "changed"
	first.Status.SessionRef.Claude.SessionID = "changed"
	first.Status.SessionRef.Codex.Endpoint.StateDomainID = "changed"
	first.Status.SessionRef.Codex.Lifecycle.Operation.ID = "changed"
	first.Status.SessionRef.Codex.HandoverResume.PaneUID = "changed"
	first.Status.SessionRef.Antigravity.ConversationID = "changed"
	*first.Status.LastTermination.ExitCode = 99
	again, _ := projectRegistryAgent(&reg, uid, time.Now())
	againJSON, err := json.Marshal(again)
	if err != nil || !bytes.Equal(pristine, againJSON) {
		t.Fatalf("a later projection changed:\n%s\n%s\n%v", pristine, againJSON, err)
	}
	if rowAfter, _ := json.Marshal(reg.Agents); !bytes.Equal(rowBefore, rowAfter) {
		t.Fatal("projecting or changing a result changed the row")
	}
}

// Every struct reachable from the internal and the public Agent has exactly
// these exported fields. A field added to either side fails here until the
// projection copies it.
func TestPreparedAgentProjectionFieldList(t *testing.T) {
	want := map[string][]string{
		"Agent":                       {"APIVersion", "Kind", "Metadata", "Spec", "Status"},
		"ObjectMeta":                  {"UID", "Name", "Labels", "Annotations", "OwnerRef", "CreatedAt"},
		"OwnerRef":                    {"Kind", "UID"},
		"AgentSpec":                   {"Provider", "Workspace"},
		"AgentWorkspace":              {"CWD", "AdditionalWritableRoots"},
		"AgentStatus":                 {"Phase", "PaneRef", "SessionRef", "Interaction", "Activation", "Progress", "Reason", "LastTermination", "LastTransitionAt"},
		"AgentInteraction":            {"Kind", "ObservedAt", "Source"},
		"AgentActivation":             {"State", "ObservedAt", "Source", "Reason"},
		"AgentProgress":               {"TurnRef", "Activity", "PlanCompleted", "PlanInProgress", "PlanTotal", "PlanTruncated", "ChangedFiles", "FilesTruncated", "ActiveItemCount", "StartedAt", "ObservedAt", "Source"},
		"AgentSessionRef":             {"Provider", "ObservedAt", "Claude", "Codex", "Antigravity"},
		"ClaudeSessionRef":            {"SessionID", "TranscriptPath"},
		"CodexSessionRef":             {"ThreadID", "SessionID", "HasStartedTurn", "Endpoint", "Lifecycle", "HandoverResume"},
		"CodexEndpointRef":            {"StateDomainID", "EndpointGenerationID"},
		"CodexGenerationLifecycleRef": {"State", "Operation"},
		"CodexGenerationOperationRef": {"ID", "Endpoint"},
		"CodexHandoverResumeReceipt":  {"OperationID", "SuccessorEndpoint", "AgentUID", "PaneUID", "PaneRuntimeID", "PaneGeneration", "ThreadID"},
		"AntigravitySessionRef":       {"ConversationID", "TranscriptPath"},
		"TerminationEvidence":         {"Source", "Classification", "ObservedAt", "PaneUID", "AgentUID", "Generation", "ExitCode", "Signal", "OperationID"},
	}
	for _, root := range []reflect.Type{reflect.TypeFor[metadata.Agent](), reflect.TypeFor[core.Agent]()} {
		seen := map[string][]string{}
		var walk func(reflect.Type)
		walk = func(typ reflect.Type) {
			switch typ.Kind() {
			case reflect.Pointer, reflect.Slice, reflect.Map:
				walk(typ.Elem())
			case reflect.Struct:
				if typ.PkgPath() == "time" {
					return
				}
				if _, done := seen[typ.Name()]; done {
					return
				}
				var names []string
				for i := range typ.NumField() {
					if f := typ.Field(i); f.IsExported() {
						names = append(names, f.Name)
						walk(f.Type)
					}
				}
				seen[typ.Name()] = names
			}
		}
		walk(root)
		if len(seen) != len(want) {
			t.Fatalf("%s reaches %d structs, list has %d", root, len(seen), len(want))
		}
		for name, fields := range want {
			if got, ok := seen[name]; !ok || !slices.Equal(got, fields) {
				t.Fatalf("%s: %s fields %v, list %v", root, name, got, fields)
			}
		}
	}
}

// The public reads agree with the resource view reads on a real prepared
// snapshot, and refuse as they do.
func TestGetAgentFromPreparedEqualsResourceView(t *testing.T) {
	c, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	prepared, _ := mustPrepare(t, c, nil)
	ctx := context.Background()
	uids := preparedViewUIDs(t, prepared, core.KindAgent)
	for _, uid := range uids {
		view, err := c.GetResourceViewFromPrepared(ctx, prepared, core.KindAgent, uid, ContextProjector{})
		if err != nil {
			t.Fatal(err)
		}
		want := view.(core.AgentView).Agent
		got, err := c.GetAgentFromPrepared(ctx, prepared, uid)
		if err != nil || !reflect.DeepEqual(want, got) {
			t.Fatalf("%s: %v\nwant %+v\ngot  %+v", uid, err, want, got)
		}
	}
	list, err := c.ListAgentsFromPrepared(ctx, prepared, append(slices.Clone(uids), "agent-unknown", uids[0]))
	if err != nil || len(list) != len(uids)+1 || !reflect.DeepEqual(list[len(uids)], list[0]) {
		t.Fatalf("list: %d items, %v", len(list), err)
	}
	empty, err := c.ListAgentsFromPrepared(ctx, prepared, nil)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty list: %#v %v", empty, err)
	}
}

func TestGetAgentFromPreparedRefusals(t *testing.T) {
	c, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	prepared, _ := mustPrepare(t, c, nil)
	other, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	foreign, _ := mustPrepare(t, other, nil)
	ctx := context.Background()
	same := func(name string, got, want error) {
		t.Helper()
		var g, w *Refusal
		if !errors.As(got, &g) || !errors.As(want, &w) || g.Code != w.Code || g.Error() != w.Error() {
			t.Fatalf("%s: got %v, want %v", name, got, want)
		}
	}
	_, want := c.GetResourceViewFromPrepared(ctx, nil, core.KindAgent, "x", ContextProjector{})
	_, got := c.GetAgentFromPrepared(ctx, nil, "x")
	same("nil handle", got, want)
	_, got = c.GetAgentFromPrepared(ctx, &PreparedRegistrySnapshot{}, "x")
	_, want = c.GetResourceViewFromPrepared(ctx, &PreparedRegistrySnapshot{}, core.KindAgent, "x", ContextProjector{})
	same("zero handle", got, want)
	_, got = c.GetAgentFromPrepared(ctx, foreign, "x")
	_, want = c.GetResourceViewFromPrepared(ctx, foreign, core.KindAgent, "x", ContextProjector{})
	same("foreign state root", got, want)
	_, got = c.GetAgentFromPrepared(ctx, prepared, "agent-unknown")
	_, want = c.GetResourceViewFromPrepared(ctx, prepared, core.KindAgent, "agent-unknown", ContextProjector{})
	same("unknown uid", got, want)
	if r := new(Refusal); !errors.As(got, &r) || r.Code != CodeResourceNotFound {
		t.Fatalf("unknown uid code: %v", got)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.GetAgentFromPrepared(canceled, prepared, preparedViewUIDs(t, prepared, core.KindAgent)[0]); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled get: %v", err)
	}
	if _, err := c.ListAgentsFromPrepared(canceled, prepared, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled list: %v", err)
	}
}

// fillAgentProjectionFields sets every exported field, through pointers, slices
// and maps, to a non-zero value.
func fillAgentProjectionFields(v reflect.Value) {
	if v.Type() == reflect.TypeFor[time.Time]() {
		v.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)))
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fillAgentProjectionFields(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Field(i).CanSet() {
				fillAgentProjectionFields(v.Field(i))
			}
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fillAgentProjectionFields(v.Index(0))
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		k, x := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fillAgentProjectionFields(k)
		fillAgentProjectionFields(x)
		v.SetMapIndex(k, x)
	case reflect.String:
		v.SetString("populated")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(7)
	}
}

// agentProjectionSharedRefs walks two equal values and fails when a non-nil
// pointer, slice or map of a is the same memory as in b. It returns how many
// references it compared.
func agentProjectionSharedRefs(t *testing.T, a, b reflect.Value, path string) int {
	t.Helper()
	if a.Type() == reflect.TypeFor[time.Time]() {
		return 0
	}
	n := 0
	switch a.Kind() {
	case reflect.Pointer:
		if a.IsNil() {
			return 0
		}
		if a.Pointer() == b.Pointer() {
			t.Fatalf("%s shares a pointer", path)
		}
		return 1 + agentProjectionSharedRefs(t, a.Elem(), b.Elem(), path)
	case reflect.Slice:
		if a.IsNil() {
			return 0
		}
		if a.Len() > 0 && a.Pointer() == b.Pointer() {
			t.Fatalf("%s shares a slice", path)
		}
		n++
		for i := range a.Len() {
			n += agentProjectionSharedRefs(t, a.Index(i), b.Index(i), path+"[]")
		}
	case reflect.Map:
		if a.IsNil() {
			return 0
		}
		if a.Pointer() == b.Pointer() {
			t.Fatalf("%s shares a map", path)
		}
		n++
		for iter := a.MapRange(); iter.Next(); {
			n += agentProjectionSharedRefs(t, iter.Value(), b.MapIndex(iter.Key()), path+"{}")
		}
	case reflect.Struct:
		for i := range a.NumField() {
			if a.Type().Field(i).IsExported() {
				n += agentProjectionSharedRefs(t, a.Field(i), b.Field(i), path+"."+a.Type().Field(i).Name)
			}
		}
	}
	return n
}
