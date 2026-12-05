package app

import (
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// A caller built before the resume preparation requests were removed can still
// send one. The owner must refuse it instead of running an ordinary resume.
func TestDetachedResumeWireRefusesRetiredPreparationFields(t *testing.T) {
	base := processDetachedResumeRequest{Agent: "agent-a", Previous: coremetadata.ProcessBinding{AgentUID: "agent-a", PaneUID: "pane-a", Generation: "generation-a"}}
	if err := validateSDKProcessResumeWire(base); err != nil {
		t.Fatal("ordinary request refused", err)
	}
	for name, set := range map[string]func(*processDetachedResumeRequest){
		"prepare": func(r *processDetachedResumeRequest) { r.PreparationAction = "prepare" },
		"proof": func(r *processDetachedResumeRequest) {
			r.Preparation = &mutationruntime.ProcessResumePreparation{AgentUID: "agent-a", Binding: r.Previous}
		},
	} {
		t.Run(name, func(t *testing.T) {
			wire := base
			set(&wire)
			err := validateSDKProcessResumeWire(wire)
			if !IsUsageError(err) || err.Error() != "agent resume: invalid preparation request" {
				t.Fatalf("retired preparation field accepted: %v", err)
			}
		})
	}
}
