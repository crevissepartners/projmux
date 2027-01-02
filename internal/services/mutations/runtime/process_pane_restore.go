package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	m "github.com/crevissepartners/projmux/internal/core/metadata"
	metadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// DeletedProcessPane is what remains of the headless host of an Agent that
// holds no Pane row. An Agent with any Pane row has none: the Pane decides.
type DeletedProcessPane int

const (
	// DeletedProcessPaneNone is no evidence of a headless host.
	DeletedProcessPaneNone DeletedProcessPane = iota
	// DeletedProcessPaneRestorable is the retirement evidence of the Agent's
	// last termination: the process Pane row can be put back.
	DeletedProcessPaneRestorable
	// DeletedProcessPaneUnproven is only the deletion record. The Agent was
	// headless, so it is not started in tmux, and nothing proves enough to
	// restore it.
	DeletedProcessPaneUnproven
)

// ProjectDeletedProcessPane reads the evidence for agentUID and, when its Pane
// can be restored, returns reg with the row back. It writes nothing; reg is not
// changed. Any evidence that is missing, unreadable or does not pair with the
// Agent restores nothing. An Agent with a pending Codex host transfer is none:
// that journal owns its recovery, so no Pane is restored or refused for it.
func ProjectDeletedProcessPane(reg m.Registry, registryPath, agentUID string) (m.Registry, DeletedProcessPane) {
	agent, ok := reg.Agent(agentUID)
	if !ok || !aiprovider.HasProcessHost(agent.Spec.Provider) || len(reg.PanesOf(agentUID)) != 0 {
		return reg, DeletedProcessPaneNone
	}
	if agent.Spec.Provider == processProviderCodex && registryPath != "" {
		journal := CodexHostTransferPath(filepath.Dir(filepath.Dir(registryPath)), agentUID)
		if _, err := os.Lstat(journal); !errors.Is(err, os.ErrNotExist) {
			return reg, DeletedProcessPaneNone
		}
	}
	receipt := agent.Status.LastTermination
	if registryPath != "" && receipt != nil && receipt.AgentUID == agentUID && receipt.Source == m.TerminationSourceSupervisor {
		named := m.ProcessBinding{AgentUID: agentUID, Generation: receipt.Generation}
		if witness, err := readRetirementWitness(registryPath, named); err == nil && validRetirement(witness) && m.SameProcessWait(witness.Wait, receipt) {
			projected := reg.Clone()
			binding := witness.Activation.Binding
			if binding.AgentUID == agentUID && binding.Generation == receipt.Generation &&
				metadata.DefaultMutator().RestoreProcessPane(&projected, binding, DerivedAgentPaneName(agent.Metadata.Name)) == nil {
				return projected, DeletedProcessPaneRestorable
			}
		}
	}
	deleted := agent.Metadata.Annotations[m.AnnotationAgentProcessPane]
	if deleted != "" && (receipt == nil || receipt.PaneUID == deleted) {
		return reg, DeletedProcessPaneUnproven
	}
	return reg, DeletedProcessPaneNone
}

// RestoreDeletedProcessPane commits the projection of ProjectDeletedProcessPane
// in one Registry transaction. Only a direct resume or relaunch calls it, for an
// Agent it read as restorable. The evidence is judged again under the lock: the
// call succeeds when it restores the row or the Agent already holds its process
// Pane, as the second of two concurrent callers does, and otherwise refuses with
// DeletedProcessPaneRefusal, so the caller never goes on as for a tmux Agent.
// The returned Registry is the one the transaction holds, with that Pane: a
// caller decides from it and does not read the file again, where the row may
// already be gone.
// ctx bounds the wait for the lock; nothing is written once it has ended.
func RestoreDeletedProcessPane(ctx context.Context, registryPath, agentUID string) (m.Registry, error) {
	committed, _, err := metadata.NewStore(registryPath).UpdateConvergentContext(ctx, func(working *m.Registry) error {
		if projected, state := ProjectDeletedProcessPane(*working, registryPath, agentUID); state == DeletedProcessPaneRestorable {
			*working = projected
			return nil
		}
		if pane, ambiguous := ProcessAgentPane(*working, agentUID); pane != nil && !ambiguous {
			return nil
		}
		return DeletedProcessPaneRefusal(*working, agentUID)
	})
	return committed, err
}

// DeletedProcessPaneRefusal is the resume refusal of an Agent whose headless
// Pane was deleted and cannot be restored.
func DeletedProcessPaneRefusal(reg m.Registry, agentUID string) error {
	hint := ""
	if agent, ok := reg.Agent(agentUID); ok && (AgentInputFields{}).RequireTmuxProvider("", agent.Spec.Provider) == nil && agent.Status.SessionRef.ConversationID() != "" &&
		(agent.Status.Phase == m.PhaseOffline || agent.Status.Phase == m.PhaseFailed) {
		hint = fmt.Sprintf("; to start it in tmux instead: projmux agent relaunch uid:%s --host tmux", agentUID)
	}
	return fmt.Errorf("%s: %w: agent uid:%s lost its headless Pane and no retirement evidence pairs with its last termination%s",
		ProcessResumeNotResumable, processhost.ErrResumeRefused, agentUID, hint)
}
