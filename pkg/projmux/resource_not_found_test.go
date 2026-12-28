package projmux_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// Every public call that names a missing resource answers IsResourceNotFound,
// whichever step noticed it, and a refusal of another kind does not.
func TestMissingResourceIsRecognizedAsNotFound(t *testing.T) {
	ctx := context.Background()
	c, err := projmux.NewClient(projmux.Options{StateDir: t.TempDir(), ConfigDir: t.TempDir(), HomeDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	project, err := c.CreateProject(ctx, core.CreateProjectRequest{Root: t.TempDir(), Name: "sample"})
	if err != nil {
		t.Fatal(err)
	}
	get := func(kind core.Kind, value string) func() error {
		return func() error {
			_, err := c.GetResource(ctx, core.Ref{Kind: kind, Value: value})
			return err
		}
	}
	for name, call := range map[string]func() error{
		"get project": get(core.KindProject, "uid:absent"),
		"get window":  get(core.KindWindow, "uid:absent"),
		"get pane":    get(core.KindPane, "uid:absent"),
		"get agent":   get(core.KindAgent, "uid:absent"),
		"get by name": get(core.KindProject, "absent"),
		"list in project": func() error {
			_, err := c.ListResources(ctx, core.KindWindow, projmux.ResourceSelector{Project: "uid:absent"})
			return err
		},
		"questions": func() error {
			_, err := c.ReadStoredQuestions(ctx, "uid:absent")
			return err
		},
		"stop agent": func() error {
			_, err := c.StopAgent(ctx, core.StopAgentRequest{Ref: "uid:absent"})
			return err
		},
		"stop project": func() error {
			_, err := c.StopProject(ctx, core.StopProjectRequest{Ref: "uid:absent"})
			return err
		},
		"resume agent": func() error {
			_, err := c.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:absent"})
			return err
		},
		"delete": func() error {
			_, err := c.Delete(ctx, core.DeleteRequest{Kind: core.KindAgent, Ref: "uid:absent"})
			return err
		},
	} {
		err := call()
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != projmux.CodeResourceNotFound {
			t.Errorf("%s: %v is not a resource-not-found refusal", name, err)
			continue
		}
		if !projmux.IsResourceNotFound(err) || !projmux.IsResourceNotFound(fmt.Errorf("read: %w", err)) ||
			!projmux.IsResourceNotFound(errors.Join(errors.New("other"), err)) {
			t.Errorf("%s: IsResourceNotFound does not recognize %v", name, err)
		}
		if projmux.IsResourceNameConflict(err) || projmux.IsResourceNameInvalid(err) {
			t.Errorf("%s reads as a name refusal: %v", name, err)
		}
	}
	for name, call := range map[string]func() error{
		"malformed ref":    get(core.KindProject, "uid:"),
		"unsupported kind": get("Session", "uid:absent"),
		"found":            get(core.KindProject, "uid:"+project.Project.Metadata.UID),
	} {
		if err := call(); projmux.IsResourceNotFound(err) || (err == nil) != (name == "found") {
			t.Errorf("%s reads as not found: %v", name, err)
		}
	}
}
