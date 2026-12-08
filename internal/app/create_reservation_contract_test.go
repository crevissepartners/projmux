package app

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

func TestProcessCreateCommitsReservationAndCreator(t *testing.T) {
	for _, windowMode := range []string{"existing-window", "new-window"} {
		for _, creatorMode := range []string{"explicit", "operator", "no-provenance"} {
			t.Run(windowMode+"/"+creatorMode, func(t *testing.T) {
				ctx := context.Background()
				path := filepath.Join(t.TempDir(), "registry.json")
				store := intmetadata.NewStore(path)
				mutator := intmetadata.DefaultMutator()
				root := t.TempDir()
				var seed metadata.RegisterProjectResult
				var creator metadata.Agent
				reg, _, err := store.UpdateConvergent(func(reg *metadata.Registry) error {
					var err error
					seed, err = mutator.RegisterProject(reg, metadata.RegisterProjectOptions{
						Root: root, Name: "sample", Topology: []metadata.BootstrapWindow{{Name: "main"}},
					})
					if err != nil {
						return err
					}
					creator, err = mutator.CreateAgent(reg, seed.Windows[0].Metadata.UID, metadata.CreateAgentOptions{
						Name: "requester", Provider: "claude", Workspace: metadata.AgentWorkspace{CWD: root},
					})
					return err
				})
				if err != nil {
					t.Fatal(err)
				}

				runtime := newFakeTmux()
				command := newCreateCommandOn(runtime, func(string) string { return "" })
				command.lookupEnv = func(key string) string {
					t.Fatalf("read ambient creator environment: %s", key)
					return ""
				}
				command.store = &resourceStore{
					update: func(fn func(*metadata.Registry) error) (metadata.Registry, error) {
						committed, changed, err := store.UpdateConvergent(fn)
						if err == nil && !changed {
							t.Fatal("reservation did not commit")
						}
						return committed, err
					},
					mutator: intmetadata.DefaultMutator,
				}
				command.withoutCreatorProvenance()
				command.processCreatorAncestors = func() ([]metadata.ProcessIdentity, error) {
					t.Fatal("observed ambient creator ancestry")
					return nil, nil
				}

				projectUID := seed.Project.Metadata.UID
				existingUID := seed.Windows[0].Metadata.UID
				opts := processAgentCreateOptions{
					Project:  selector.Ref{Kind: metadata.KindProject, UID: projectUID},
					Provider: aiModeClaude, Name: "worker",
				}
				newWindow := windowMode == "new-window"
				if newWindow {
					opts.NewWindow = &metadata.BootstrapWindow{Name: "fresh"}
				} else {
					opts.Window = selector.Ref{Kind: metadata.KindWindow, UID: existingUID}
				}
				var creatorKeys map[string]string
				switch creatorMode {
				case "explicit":
					opts.Creator = creator.Metadata.UID
					creatorKeys = map[string]string{
						metadata.AnnotationCreatorBasis: metadata.CreatorBasisExplicit,
						metadata.AnnotationCreatorAgent: opts.Creator,
					}
				case "operator":
					// A valid declaration is not trusted as Agent provenance when
					// this invocation has an explicit operator-client basis.
					opts.Creator = creator.Metadata.UID
					const client = "fixture-client"
					if err := command.recordOperatorCreator(client); err != nil {
						t.Fatal(err)
					}
					creatorKeys = map[string]string{
						metadata.AnnotationCreatorBasis:  metadata.CreatorBasisOperator,
						metadata.AnnotationCreatorClient: client,
					}
				}

				project, window, err := resolveProcessCreateScope(reg, opts)
				if err != nil {
					t.Fatal(err)
				}
				const operation, generation = "op-reservation", "gen-reservation"
				plan := processAgentCreatePlan{project: project, window: window, workspace: metadata.AgentWorkspace{CWD: root}}
				result, err := command.reserveProcessAgent(ctx, plan, opts, operation, generation)
				if err != nil {
					t.Fatal(err)
				}
				if len(runtime.calls) != 0 {
					t.Fatalf("reservation called tmux: %v", runtime.calls)
				}

				committed, err := intmetadata.NewStore(path).LoadReadOnly()
				if err != nil {
					t.Fatal(err)
				}
				windows := committed.WindowsOf(projectUID)
				windowUID := existingUID
				if newWindow {
					if len(windows) != 2 {
						t.Fatalf("got %d committed Windows, want 2", len(windows))
					}
					for _, w := range windows {
						if w.Metadata.Name == opts.NewWindow.Name {
							windowUID = w.Metadata.UID
						}
					}
					if windowUID == existingUID {
						t.Fatal("the requested Window was not committed")
					}
				} else if len(windows) != 1 {
					t.Fatalf("existing Window create changed the Window count to %d", len(windows))
				}
				w, windowOK := committed.Window(windowUID)
				a, agentOK := committed.Agent(result.Created.uid)
				p, paneOK := committed.Pane(result.Binding.Pane)
				if !windowOK || !agentOK || !paneOK {
					t.Fatalf("committed resources missing: Window=%t Agent=%t Pane=%t", windowOK, agentOK, paneOK)
				}
				if w.Metadata.OwnerRef == nil || *w.Metadata.OwnerRef != (metadata.OwnerRef{Kind: metadata.KindProject, UID: projectUID}) ||
					a.Metadata.OwnerRef == nil || *a.Metadata.OwnerRef != (metadata.OwnerRef{Kind: metadata.KindWindow, UID: windowUID}) ||
					p.Metadata.OwnerRef == nil || *p.Metadata.OwnerRef != (metadata.OwnerRef{Kind: metadata.KindAgent, UID: a.Metadata.UID}) ||
					a.Status.PaneRef != p.Metadata.UID || a.Metadata.Name != opts.Name {
					t.Fatalf("incorrect committed ownership: Window=%+v Agent=%+v Pane=%+v", w, a, p)
				}
				want := processhost.Binding{Host: operation, Project: projectUID, Window: windowUID, Agent: a.Metadata.UID, Pane: p.Metadata.UID, Generation: generation, Operation: operation}
				if result.Binding != want || result.Created.windowUID != windowUID || result.createdWindow != newWindow {
					t.Fatalf("incorrect reservation result: %+v, want binding %+v", result, want)
				}
				wantSession := metadata.ProcessSessionRecord{
					Provider: "claude", ResumeState: metadata.ProcessResumeUnknown,
					Binding: metadata.ProcessBinding{HostInstanceID: operation, ProjectUID: projectUID, WindowUID: windowUID,
						AgentUID: a.Metadata.UID, PaneUID: p.Metadata.UID, Generation: generation, OperationID: operation},
				}
				if !reflect.DeepEqual(p.Status.ProcessSession, &wantSession) ||
					p.Spec.Runtime.EffectiveKind() != metadata.RuntimeProcess || !p.Status.Activation.IsZero() ||
					a.Status.Phase != metadata.PhasePending || a.Status.SessionRef != nil {
					t.Fatalf("incorrect stored reservation: Pane=%+v Agent=%+v", p, a)
				}
				if newWindow && (!committed.IsVirtualWindow(windowUID) || w.Spec.AnchorPaneRef != p.Metadata.UID || w.Spec.DefaultShellPaneRef != "") {
					t.Fatalf("new Window did not anchor on its process reservation: %+v", w)
				}
				assertCreatorRecord(t, *a, *p, creatorKeys)
			})
		}
	}
}
