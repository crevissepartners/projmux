package projmux

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

var preparedViewKinds = []core.Kind{core.KindProject, core.KindWindow, core.KindPane, core.KindAgent}

func preparedViewUIDs(t *testing.T, prepared *PreparedRegistrySnapshot, kind core.Kind) []string {
	t.Helper()
	rows := prepared.Snapshot()
	var uids []string
	switch kind {
	case core.KindProject:
		for _, r := range rows.Projects {
			uids = append(uids, r.Metadata.UID)
		}
	case core.KindWindow:
		for _, r := range rows.Windows {
			uids = append(uids, r.Metadata.UID)
		}
	case core.KindPane:
		for _, r := range rows.Panes {
			uids = append(uids, r.Metadata.UID)
		}
	case core.KindAgent:
		for _, r := range rows.Agents {
			uids = append(uids, r.Metadata.UID)
		}
	}
	if len(uids) == 0 {
		t.Fatalf("fixture has no %s", kind)
	}
	return uids
}

// After the handle is prepared, rewriting or removing the Registry file changes
// no result, and editing a returned value changes neither the next result nor
// the handle.
func TestPreparedResourceViewsReadOnlyTheHandle(t *testing.T) {
	c, paths := graphFixtureClient(t, graphFixtureRegistry(t))
	prepared, _ := mustPrepare(t, c, nil)
	ctx := context.Background()
	read := func() string {
		t.Helper()
		var all []any
		for _, kind := range preparedViewKinds {
			uids := preparedViewUIDs(t, prepared, kind)
			list, err := c.ListResourceViewsFromPrepared(ctx, prepared, kind, uids, ContextProjector{})
			if err != nil || len(list.Items) != len(uids) {
				t.Fatalf("%s list: %d items, %v", kind, len(list.Items), err)
			}
			view, err := c.GetResourceViewFromPrepared(ctx, prepared, kind, uids[0], ContextProjector{})
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, list, view)
		}
		raw, err := json.Marshal(all)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	before, rows := read(), prepared.Snapshot()
	path := store.PathFor(paths.StateDir)
	if err := os.WriteFile(path, []byte("not a registry"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != before {
		t.Fatalf("result changed after the Registry file was rewritten:\n%s\n%s", before, got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	view, err := c.GetResourceViewFromPrepared(ctx, prepared, core.KindProject, preparedViewUIDs(t, prepared, core.KindProject)[0], ContextProjector{})
	if err != nil {
		t.Fatal(err)
	}
	project := view.(core.ProjectView)
	if project.Context != (core.Context{}) {
		t.Fatalf("zero projector gave context %+v", project.Context)
	}
	project.Metadata.Labels = map[string]string{"changed": "yes"}
	project.Spec.Root = "changed"
	if got := read(); got != before || !reflect.DeepEqual(prepared.Snapshot(), rows) {
		t.Fatalf("result changed after the file was removed or a copy edited:\n%s\n%s", before, got)
	}
}

func TestPreparedResourceViewsOrderAndUnknownUIDs(t *testing.T) {
	c, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	prepared, _ := mustPrepare(t, c, nil)
	ctx := context.Background()
	known := preparedViewUIDs(t, prepared, core.KindPane)[0]
	window := preparedViewUIDs(t, prepared, core.KindWindow)[0]
	list, err := c.ListResourceViewsFromPrepared(ctx, prepared, core.KindPane, []string{"pane-missing", known, window, "", known}, ContextProjector{})
	if err != nil || list.Kind != "PaneList" || list.APIVersion != core.ResourceAPIVersion || len(list.Items) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	for _, item := range list.Items {
		if got := item.(core.PaneView).Metadata.UID; got != known {
			t.Fatalf("item uid %q, want %q", got, known)
		}
	}
	panes := preparedViewUIDs(t, prepared, core.KindPane)
	if len(panes) < 2 {
		t.Fatal("fixture shape changed: want two Panes")
	}
	list, err = c.ListResourceViewsFromPrepared(ctx, prepared, core.KindPane, []string{panes[1], panes[0]}, ContextProjector{})
	if err != nil || len(list.Items) != 2 || list.Items[0].(core.PaneView).Metadata.UID != panes[1] || list.Items[1].(core.PaneView).Metadata.UID != panes[0] {
		t.Fatalf("caller order lost: %+v, %v", list, err)
	}
	for _, uids := range [][]string{nil, {"pane-missing"}} {
		list, err = c.ListResourceViewsFromPrepared(ctx, prepared, core.KindPane, uids, ContextProjector{})
		if err != nil || list.Items == nil || len(list.Items) != 0 {
			t.Fatalf("empty list = %+v, %v", list, err)
		}
	}
	for _, uid := range []string{"pane-missing", window, ""} {
		view, err := c.GetResourceViewFromPrepared(ctx, prepared, core.KindPane, uid, ContextProjector{})
		var refusal *Refusal
		if view != nil || !errors.As(err, &refusal) || refusal.Code != CodeResourceNotFound {
			t.Fatalf("get %q = %v, %v", uid, view, err)
		}
	}
}

func TestPreparedResourceViewsRefusals(t *testing.T) {
	c, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	other, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	prepared, _ := mustPrepare(t, c, nil)
	foreign, _ := mustPrepare(t, other, nil)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		ctx    context.Context
		handle *PreparedRegistrySnapshot
		kind   core.Kind
		code   Code
	}{
		{"nil", ctx, nil, core.KindProject, CodePreparedSnapshotInvalid},
		{"zero", ctx, &PreparedRegistrySnapshot{}, core.KindProject, CodePreparedSnapshotInvalid},
		{"foreign-root", ctx, foreign, core.KindProject, CodePreparedSnapshotInvalid},
		{"kind", ctx, prepared, core.Kind("ControlSession"), CodeSelectorInvalid},
		{"canceled", canceled, prepared, core.KindProject, ""},
	} {
		view, getErr := c.GetResourceViewFromPrepared(tc.ctx, tc.handle, tc.kind, "uid", ContextProjector{})
		list, listErr := c.ListResourceViewsFromPrepared(tc.ctx, tc.handle, tc.kind, nil, ContextProjector{})
		if view != nil || !reflect.DeepEqual(list, core.ResourceList{}) {
			t.Fatalf("%s returned a result with a refusal: %v %+v", tc.name, view, list)
		}
		for _, err := range []error{getErr, listErr} {
			var refusal *Refusal
			if tc.code == "" {
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("%s: %v", tc.name, err)
				}
			} else if !errors.As(err, &refusal) || refusal.Code != tc.code {
				t.Fatalf("%s: %v, want %s", tc.name, err, tc.code)
			}
		}
	}
}
