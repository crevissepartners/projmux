package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// The prepared reads equal `get <kind> -o json` byte for byte, taking the rows
// from the handle and the contexts from a projector of the same Registry with
// the same empty observation the CLI is given here.
func TestPreparedResourceViewsSDKCLIParity(t *testing.T) {
	reg, c := sdkResourceFixture(t)
	ctx := context.Background()
	// A Pane has a context only from its command, a title or its Agent's topic;
	// give one a command so every kind compares a non-empty context.
	reg.Panes[0].Spec.Command = "/bin/zsh -l"
	raw, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.PathFor(filepath.Join(os.Getenv("XDG_STATE_HOME"), "projmux")), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	prepared, _, err := c.PrepareRegistrySnapshot(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := c.ResolveResourceGraphFromPrepared(ctx, prepared, projmux.PreparedGraphOverlay{})
	if err != nil {
		t.Fatal(err)
	}
	contexts := projmux.NewResourceContextProjector(graph)
	cli := func(args ...string) string {
		t.Helper()
		cmd := newGetCommand()
		cmd.reads = runtimeResourceReadLookup(newRuntimeDiagnosticsReader(nil))
		var out, stderr bytes.Buffer
		if err := cmd.Run(args, &out, &stderr); err != nil {
			t.Fatalf("get %v: %v", args, err)
		}
		return out.String()
	}
	compact := func(raw []byte) string {
		t.Helper()
		var b bytes.Buffer
		if err := json.Compact(&b, raw); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	for _, kind := range []core.Kind{core.KindProject, core.KindWindow, core.KindPane, core.KindAgent} {
		want := cli(strings.ToLower(string(kind))+"s", "-o", "json")
		var listed struct {
			Items []json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal([]byte(want), &listed); err != nil {
			t.Fatal(err)
		}
		if len(listed.Items) == 0 {
			t.Fatalf("fixture has no %s", kind)
		}
		var uids []string
		withContext := false
		for _, item := range listed.Items {
			var row struct {
				Metadata struct {
					UID string `json:"uid"`
				} `json:"metadata"`
				Context core.Context `json:"context"`
			}
			if err := json.Unmarshal(item, &row); err != nil {
				t.Fatal(err)
			}
			uids = append(uids, row.Metadata.UID)
			withContext = withContext || row.Context.Value != ""
		}
		if !withContext {
			t.Fatalf("fixture gives no %s a context value", kind)
		}
		list, err := c.ListResourceViewsFromPrepared(ctx, prepared, kind, uids, contexts)
		if err != nil {
			t.Fatal(err)
		}
		if got := sdkJSON(t, list); got != want {
			t.Fatalf("%s list bytes differ:\n%s\n%s", kind, want, got)
		}
		for i, uid := range uids {
			view, err := c.GetResourceViewFromPrepared(ctx, prepared, kind, uid, contexts)
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(view)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != compact(listed.Items[i]) {
				t.Fatalf("%s %s view bytes differ:\n%s\n%s", kind, uid, compact(listed.Items[i]), got)
			}
			// The singular `get pane` route prints the bare resource.
			if pane, ok := view.(core.PaneView); ok {
				if want, got := cli("pane", "--pane", "uid:"+uid, "-o", "json"), sdkJSON(t, pane.Pane); got != want {
					t.Fatalf("get pane %s bytes differ:\n%s\n%s", uid, want, got)
				}
			}
		}
		// A one-item list equals the CLI list narrowed to that resource.
		flag := "--" + strings.ToLower(string(kind))
		if kind != core.KindAgent {
			want = cli(strings.ToLower(string(kind))+"s", flag, "uid:"+uids[0], "-o", "json")
			list, err = c.ListResourceViewsFromPrepared(ctx, prepared, kind, uids[:1], contexts)
			if err != nil {
				t.Fatal(err)
			}
			if got := sdkJSON(t, list); got != want {
				t.Fatalf("%s single list bytes differ:\n%s\n%s", kind, want, got)
			}
		}
	}
}
