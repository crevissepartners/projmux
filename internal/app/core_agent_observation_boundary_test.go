package app

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/resourcegraph"
	"github.com/crevissepartners/projmux/internal/core/selector"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/resources"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
)

func TestPersistedProcessObservationAndAdmissionUseCurrentGeneration(t *testing.T) {
	raw, err := os.ReadFile("../core/metadata/testdata/registry-v5-process.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	path := store.PathFor(t.TempDir())
	registry := store.NewStore(path)
	outsideRoot := t.TempDir()
	var owner processHostObservation
	if _, err := registry.Update(func(r *metadata.Registry) error {
		if err := json.Unmarshal(raw, r); err != nil {
			return err
		}
		agent, ok := r.Agent("agent-01")
		if !ok {
			t.Fatal("fixture missing owner")
		}
		agent.Metadata.Annotations = map[string]string{metadata.AnnotationAgentTopic: "fixture topic"}
		pane, ok := r.Pane("pane-02")
		if !ok || pane.Status.Activation.Process == nil {
			t.Fatal("fixture missing process activation")
		}
		activation := pane.Status.Activation.Process
		activation.HostProcess.OwnerUID = uint32(os.Getuid())
		activation.Child.OwnerUID = uint32(os.Getuid())
		owner = processHostObservation{
			Binding: processSchemaBinding(activation.Binding), Provider: agent.Spec.Provider,
			Host: activation.HostProcess, Child: activation.Child, State: "ready",
		}
		// The Project and Window selectors must each exclude an Agent
		// and its Pane. Another Project deliberately reuses the Window
		// name, whereas the sibling Window is in the selected Project.
		return seedObservationSelectorOutsideScope(r, outsideRoot)
	}); err != nil {
		t.Fatal(err)
	}
	exitCode := 7
	for _, tc := range []struct {
		name, generation string
		status           resourcegraph.Status
	}{
		{"exact Wait", "gen-one", resourcegraph.StatusOffline},
		{"old generation Wait", "gen-old", resourcegraph.StatusUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := registry.Update(func(r *metadata.Registry) error {
				pane, _ := r.Pane("pane-02")
				pane.Status.LastTermination = &metadata.TerminationEvidence{
					Source: metadata.TerminationSourceSupervisor, Classification: metadata.ClassifyProcessExit(exitCode, ""),
					ObservedAt: time.Unix(1730000000, 0).UTC(), PaneUID: "pane-02", AgentUID: "agent-01",
					Generation: tc.generation, OperationID: "op-one", ExitCode: &exitCode,
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			reg, err := registry.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			pane, ok := reg.Pane("pane-02")
			if !ok || pane.Status.LastTermination == nil || pane.Status.LastTermination.Generation != tc.generation {
				t.Fatalf("persisted Wait missing: %+v", pane)
			}
			if !processObservationOwnership(reg, owner.Binding, owner) {
				t.Fatal("current owner not recognized after readback")
			}
			wrongOwner := owner
			wrongOwner.Child.Start = "other-child-birth"
			if processObservationOwnership(reg, owner.Binding, wrongOwner) {
				t.Fatal("another child birth passed ownership")
			}
			// The exact Wait needs no owner endpoint; an old Wait cannot use
			// it either because the fixture's isolated root has no endpoint.
			inventory := runtimeservice.ObserveRegistryProcesses(t.Context(), reg, path, nil)
			key := resourcegraph.ProcessKey{Host: "host-one", Pane: "pane-02", Generation: "gen-one"}
			want := resourcegraph.ProcessInventory{
				Declared: []resourcegraph.ProcessKey{key},
				Observed: []resourcegraph.ProcessObservation{{Key: key, Status: tc.status}},
			}
			if !reflect.DeepEqual(inventory, want) {
				t.Fatalf("inventory = %+v, want %+v", inventory, want)
			}
			graph := resourcegraph.Resolve(reg, resourcegraph.Inventory{Processes: inventory})
			panes, agents := 0, 0
			for _, node := range graph.Panes {
				if node.Pane.Metadata.UID == "pane-02" && node.Status == tc.status && node.Process != nil && *node.Process == key {
					panes++
				}
			}
			for _, node := range graph.Agents {
				if node.Agent.Metadata.UID == "agent-01" && node.Status == tc.status && node.Process != nil && *node.Process == key {
					agents++
				}
			}
			if panes != 1 || agents != 1 {
				t.Fatalf("exact Pane and Agent graph projections = %d, %d", panes, agents)
			}
			snapshot := resources.BuildSnapshot(reg, resourcegraph.Inventory{Processes: inventory})
			project, err := selector.ParseRef(metadata.KindProject, "uid:project-01")
			if err != nil {
				t.Fatal(err)
			}
			window, err := selector.ParseRef(metadata.KindWindow, "window-01")
			if err != nil {
				t.Fatal(err)
			}
			query := selector.Query{Project: &project, Windows: []selector.Ref{window}}
			resolver := selector.NewObservedWithContext(reg, snapshot.Runtime, snapshot.Contexts)
			selectedPanes, err := resolver.ResolvePanes(query)
			if err != nil {
				t.Fatal(err)
			}
			if got := selectedPanes.UIDs(); !slices.Equal(slices.Sorted(slices.Values(got)), []string{"pane-01", "pane-02"}) {
				t.Fatalf("scoped Pane UIDs = %v, want only pane-01 and pane-02", got)
			}
			matches := 0
			for _, match := range selectedPanes.Matches {
				if match.UID == "pane-02" && string(match.Status) == string(tc.status) {
					matches++
				}
			}
			if matches != 1 {
				t.Fatalf("scoped process Pane = %+v, want %s", selectedPanes.Matches, tc.status)
			}
			selectedAgents, err := resolver.ResolveAgents(query)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(selectedAgents.UIDs(), []string{"agent-01"}) || string(selectedAgents.Matches[0].Status) != string(tc.status) {
				t.Fatalf("scoped process Agent = %+v, want %s", selectedAgents.Matches, tc.status)
			}
			match := selectedAgents.Matches[0]
			contextJSON, err := json.Marshal(match.Context)
			if err != nil || string(contextJSON) != `{"value":"fixture topic","source":"agent-topic","observed":false}` ||
				match.Owner.String() != "project/alpha window/window-01" {
				t.Fatalf("scoped owner/context = %s / %s / %v", match.Owner, contextJSON, err)
			}
			if got, err := inventory.AdmitProcess(*pane, resourcegraph.ProcessTurn); got != (resourcegraph.ProcessKey{}) || err == nil || !strings.HasPrefix(err.Error(), "process-host-unavailable: ") {
				t.Fatalf("%s admission = %+v / %v, want zero key and host-unavailable", tc.status, got, err)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(after, before) {
				t.Fatalf("observation or admission changed persisted Registry: %v", err)
			}
		})
	}
}

func seedObservationSelectorOutsideScope(r *metadata.Registry, outsideRoot string) error {
	mutator := store.DefaultMutator()
	sibling, _, err := mutator.AddWindow(r, "project-01", metadata.BootstrapWindow{Name: "sibling"}, "/bin/sh", "fixture-sibling")
	if err != nil {
		return err
	}
	outside, err := mutator.RegisterProject(r, metadata.RegisterProjectOptions{
		Root: outsideRoot, Name: "outside", OperationID: "fixture-outside",
		Topology: []metadata.BootstrapWindow{{Name: "window-01"}},
	})
	if err != nil {
		return err
	}
	for _, entry := range []struct{ window, name string }{
		{sibling.Metadata.UID, "sibling-agent"},
		{outside.Windows[0].Metadata.UID, "outside-agent"},
	} {
		agent, err := mutator.CreateAgent(r, entry.window, metadata.CreateAgentOptions{
			Name: entry.name, Provider: "claude", OperationID: "fixture-" + entry.name,
		})
		if err != nil {
			return err
		}
		if _, err := mutator.AttachAgentPane(r, agent.Metadata.UID, metadata.BootstrapPane{Name: entry.name + "-pane"}, "fixture-"+entry.name+"-pane"); err != nil {
			return err
		}
	}
	return nil
}
