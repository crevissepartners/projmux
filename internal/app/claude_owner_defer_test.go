package app

import (
	"context"
	"path/filepath"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// productProcessOwnerCheck is the Current check the product's owner runs.
func productProcessOwnerCheck(path string) func(context.Context, processhost.Binding) error {
	return (&createCommand{}).processCreateTransactions(path).Current
}

// The owner answers the helper's plain check and lookup without decoding the
// Registry while a change leaves this Agent's own records alone.
func TestClaudeProcessOwnerDefersAChangeToOtherRecords(t *testing.T) {
	f := newProcessClaudeFixtureWithOwnerCheck(t, nil, "", shortTempDomain(t), productProcessOwnerCheck)
	proof := f.proof(t)
	if _, err := f.store.Update(func(reg *coremetadata.Registry) error {
		mutator := intmetadata.DefaultMutator()
		mutator.DirExists = func(string) (bool, error) { return true, nil }
		_, err := mutator.RegisterProject(reg, coremetadata.RegisterProjectOptions{Root: filepath.Join(t.TempDir(), "elsewhere"), DefaultShell: "/bin/sh", OperationID: "somebody-else"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// The live owner and this one have both judged the Registry as it now is.
	if checkClaudeProcessHost(proof, false) != nil {
		t.Fatal("the owner refused the current Registry")
	}
	owner := &claudeProcessService{handle: f.handle, binding: f.binding, registryPath: f.path}
	answer := func() {
		t.Helper()
		for _, operation := range []string{"check", "lookup"} {
			if err := owner.checkHook(context.Background(), operation, f.binding, proof.Process.PID, proof.Session); err != nil {
				t.Fatalf("%s refused: %v", operation, err)
			}
		}
	}
	answer()
	decodes := countRegistryDecodes(t, f.path)
	for _, mark := range []string{"first", "second", "third"} {
		rewriteClaudeDeliveryRegistry(t, f.path, func(reg *coremetadata.Registry) {
			for i := range reg.Projects {
				if reg.Projects[i].Metadata.UID != f.binding.Project {
					reg.Projects[i].Metadata.Annotations = map[string]string{"mark": mark}
				}
			}
		})
		answer()
	}
	if got := decodes.Load(); got != 0 {
		t.Fatalf("changes to other records decoded the Registry %d times", got)
	}
}
