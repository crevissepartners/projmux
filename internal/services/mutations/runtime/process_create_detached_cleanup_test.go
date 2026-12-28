package runtime

import (
	"errors"
	"strings"
	"testing"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// The caller of a failed detached create names a reservation that its ended
// owner left, whether the owner said which one it was or could not.
func TestDetachedCreateCleanupNamesAnUnstartedReservation(t *testing.T) {
	reg, _, pane := stopFixture()
	binding := processResumeHostBinding(pane.Status.ProcessSession.Binding)
	reg.Panes[0].Status.Activation = m.PaneActivation{}
	reg.Panes[0].Status.LastTermination = nil
	reg.Agents[0].Status.Phase = m.PhasePending
	name := reg.Agents[0].Metadata.Name
	owner := endedProcess(t)
	empty := m.Registry{}
	kept, _, _ := stopFixture()
	writeStopWait(&kept)
	kept.Agents[0].Status.Phase = m.PhaseOffline
	unreadable := errors.New("malformed /private/state/registry.json")
	lockWait := ProcessDetachedReply{Error: ProcessDetachedRegistryLockWait + ": lock on metadata/registry.json.lock"}
	bindingFailed := ProcessDetachedReply{Error: ProcessDetachedBindingFailed + ": permission denied"}
	for _, tc := range []struct {
		name         string
		ready, later ProcessDetachedReply
		reg, before  m.Registry
		request      string
		want         string
		found        processhost.Binding
		load         error
	}{
		{name: "kept with its Wait", later: ProcessDetachedReply{Error: "agent-protected", Binding: binding}, reg: kept, want: "it said: agent-protected", found: binding},
		{name: "refused, kept with its Wait", ready: ProcessDetachedReply{Error: "agent-protected", Binding: binding}, reg: kept, want: "remaining agent uid:" + binding.Agent, found: binding},
		{name: "unreadable", later: ProcessDetachedReply{Error: "canceled", Binding: binding}, load: unreadable, want: "remaining agent uid:" + binding.Agent, found: binding},
		{name: "unreadable, not named", load: unreadable, want: "the Registry cannot be read"},
		{name: "unreadable, refused before a reservation", ready: ProcessDetachedReply{Error: "refused"}, load: unreadable},
		{name: "named with the refusal", ready: ProcessDetachedReply{Error: "refused", Binding: binding}, reg: reg, want: "remaining agent uid:" + binding.Agent, found: binding},
		{name: "named afterwards", later: ProcessDetachedReply{Error: "canceled", Binding: binding}, reg: reg, want: "its owner has ended; it said: canceled", found: binding},
		{name: "named after a lock wait", ready: lockWait, later: ProcessDetachedReply{Error: "canceled", Binding: binding}, reg: reg, want: "remaining agent uid:" + binding.Agent, found: binding},
		{name: "rolled back", later: ProcessDetachedReply{Error: "canceled", Binding: binding}, reg: empty, found: binding},
		{name: "refused before a reservation", ready: ProcessDetachedReply{Error: "refused"}, reg: reg},
		{name: "not named", reg: reg, want: "possibly remaining agent uid:" + binding.Agent},
		{name: "not named, only a lock wait", ready: lockWait, reg: reg, request: name, want: "possibly remaining agent uid:" + binding.Agent},
		{name: "not named, only a failed binding", ready: bindingFailed, reg: reg, request: name, want: "possibly remaining agent uid:" + binding.Agent},
		{name: "not named, another name", reg: reg, request: name + "-other"},
		{name: "not named, there before", reg: reg, before: reg},
		{name: "not named, nothing there", reg: empty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			later := make(chan ProcessDetachedReply, 1)
			if tc.later.Error != "" {
				later <- tc.later
			}
			close(later)
			cleanup := DetachedCreateCleanup{Load: func() (m.Registry, error) { return tc.reg.Clone(), tc.load }, Before: tc.before, Name: tc.request}
			found, err := cleanup.Await(owner, tc.ready, later)
			if found != tc.found || (err == nil) != (tc.want == "") {
				t.Fatalf("found %+v, err = %v", found, err)
			}
			if err != nil && (!strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "/private/")) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
