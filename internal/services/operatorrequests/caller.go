package operatorrequests

import (
	"errors"
	"fmt"
	"slices"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/core/metadata"
)

// Closed refusal reasons of the caller check. Neither stores a request.
var (
	// ErrCallerInAgentLineage means an ancestor of the caller is an Agent
	// process or a provider process.
	ErrCallerInAgentLineage = errors.New("operator-request-caller-in-agent-lineage")
	// ErrCallerUnobservable means the caller's ancestry could not be read to the
	// end. A partial chain is not evidence of who is calling.
	ErrCallerUnobservable = errors.New("operator-request-caller-unobservable")
)

// CallerCheck judges whether the caller runs under an Agent. It is an early
// refusal, not a boundary: a process can rename itself, and a caller that
// detaches from its parent (a double fork, a service manager) leaves its
// ancestry. The approval path is the real gate.
type CallerCheck struct {
	// PID is the caller's process id.
	PID int
	// Ancestry reads PID and its ancestors, nearest first, and reports whether
	// the walk reached the end of the chain. A chain cut at the walk's bound is
	// not complete and is refused.
	Ancestry func(pid int) (chain []metadata.ProcessIdentity, ended bool, err error)
	// Name reads the short process name of one pid.
	Name func(pid int) (string, error)
	// Registry loads the Agent-owned processes. A load failure refuses.
	Registry func() (metadata.Registry, error)
	// Providers are the provider process names; nil uses the provider registry.
	Providers []string
}

// ProviderNames lists the process names of every known provider.
func ProviderNames() []string {
	var names []string
	for _, provider := range aiprovider.All() {
		if provider.BinaryName != "" {
			names = append(names, provider.BinaryName)
		}
	}
	return names
}

// Check returns nil only when the whole ancestry was read and none of it is an
// Agent process or a provider process. A projmux shell Pane without an Agent
// owner passes: its processes are not Agent processes.
func (c CallerCheck) Check() error {
	if c.Ancestry == nil || c.Name == nil || c.Registry == nil {
		return ErrCallerUnobservable
	}
	chain, ended, err := c.Ancestry(c.PID)
	if err != nil || len(chain) == 0 || !ended {
		return fmt.Errorf("%w: ancestry of pid %d is unreadable", ErrCallerUnobservable, c.PID)
	}
	registry, err := c.Registry()
	if err != nil {
		return fmt.Errorf("%w: the Agent registry is unreadable", ErrCallerUnobservable)
	}
	owned := agentProcesses(registry)
	providers := c.Providers
	if providers == nil {
		providers = ProviderNames()
	}
	for _, process := range chain {
		if slices.Contains(owned, process) {
			return fmt.Errorf("%w: pid %d belongs to a managed Agent", ErrCallerInAgentLineage, process.PID)
		}
		name, err := c.Name(process.PID)
		if err != nil {
			return fmt.Errorf("%w: the name of pid %d is unreadable", ErrCallerUnobservable, process.PID)
		}
		if slices.Contains(providers, name) {
			return fmt.Errorf("%w: pid %d is a %s process", ErrCallerInAgentLineage, process.PID, name)
		}
	}
	return nil
}

// agentProcesses lists the host and child process identities of every Pane an
// Agent owns. A Pane with no Agent owner contributes none.
func agentProcesses(registry metadata.Registry) []metadata.ProcessIdentity {
	var out []metadata.ProcessIdentity
	for _, pane := range registry.Panes {
		if pane.Metadata.OwnerRef == nil || pane.Metadata.OwnerRef.Kind != metadata.KindAgent || pane.Status.Activation.Process == nil {
			continue
		}
		process := pane.Status.Activation.Process
		out = append(out, process.HostProcess, process.Child)
	}
	return out
}
