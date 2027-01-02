package metadata

import (
	"maps"
	"strings"

	"github.com/crevissepartners/projmux/internal/aiprovider"
)

// AnnotationAgentProcessPane records on an Agent the uid of the process Pane
// row that was deleted while the Agent held no other Pane. The Pane row is the
// only other record of the execution host, so without this an Agent whose Pane
// is gone reads as a tmux Agent. A Pane row, whatever its host, always wins:
// attaching one removes the record. An annotation is kept by builds that do not
// know it, which a new struct field would not be.
const AnnotationAgentProcessPane = "projmux.io/process-pane"

// recordDeletedProcessPane runs after pane left the Registry.
func (r *Registry) recordDeletedProcessPane(pane Pane) {
	if pane.Spec.Runtime.EffectiveKind() != RuntimeProcess || pane.Metadata.OwnerRef == nil || pane.Metadata.OwnerRef.Kind != KindAgent {
		return
	}
	agent, ok := r.Agent(pane.Metadata.OwnerRef.UID)
	if !ok || len(r.PanesOf(agent.Metadata.UID)) != 0 {
		return
	}
	annotations := maps.Clone(agent.Metadata.Annotations)
	if annotations == nil {
		annotations = map[string]string{}
	}
	annotations[AnnotationAgentProcessPane] = pane.Metadata.UID
	agent.Metadata.Annotations = annotations
}

func clearDeletedProcessPane(agent *Agent) {
	if _, ok := agent.Metadata.Annotations[AnnotationAgentProcessPane]; !ok {
		return
	}
	annotations := maps.Clone(agent.Metadata.Annotations)
	delete(annotations, AnnotationAgentProcessPane)
	if len(annotations) == 0 {
		annotations = nil
	}
	agent.Metadata.Annotations = annotations
}

// RestoreProcessPane puts back the Offline process Pane row of an Agent that
// holds none, under its original uid and retired binding. The caller proves the
// binding and receipt from the retirement evidence of that generation; this
// writer checks that they are the Agent's last termination and that the Agent's
// owner chain is still the one they name. The conversation is the Agent's own
// recorded one: without it the row is restored but cannot be resumed. name is
// the wanted Pane name; a taken or empty one falls back to the uid.
func (m Mutator) RestoreProcessPane(reg *Registry, binding ProcessBinding, name string) error {
	const op = "restore process pane"
	agent, ok := reg.Agent(binding.AgentUID)
	if !ok || !processProvider(agent.Spec.Provider) || agent.Status.PaneRef != "" ||
		agent.Status.Phase == PhaseRunning || agent.Status.Phase == PhasePending || len(reg.PanesOf(binding.AgentUID)) != 0 {
		return stateErr(op, ErrInvalidRegistry, "agent does not await its retired process Pane")
	}
	receipt := agent.Status.LastTermination
	if !MatchesProcessWait(binding, receipt) {
		return stateErr(op, ErrInvalidRegistry, "the retired binding is not the Agent's last termination")
	}
	if _, taken := reg.Pane(binding.PaneUID); taken {
		return stateErr(op, ErrInvalidRegistry, "the retired Pane uid is in use")
	}
	next := reg.Clone()
	now := m.clock()().UTC()
	pane := Pane{
		APIVersion: APIVersion,
		Kind:       KindPane,
		Metadata: ObjectMeta{
			UID:       binding.PaneUID,
			OwnerRef:  &OwnerRef{Kind: KindAgent, UID: binding.AgentUID},
			CreatedAt: now,
		},
		Spec: PaneSpec{Role: PaneRoleAgent, CWD: agent.Spec.Workspace.CWD, Runtime: PaneRuntimeSpec{Kind: RuntimeProcess}},
	}
	record := &ProcessSessionRecord{Provider: agent.Spec.Provider, Binding: binding, ResumeState: ProcessResumeUnknown}
	if ref := agent.Status.SessionRef; ref != nil && ref.Provider == agent.Spec.Provider {
		if ref.Provider == "claude" && ref.Claude != nil {
			record.SessionID = strings.TrimSpace(ref.Claude.SessionID)
		}
		if ref.Provider == "antigravity" && ref.Antigravity != nil && aiprovider.ValidAntigravityConversationID(ref.Antigravity.ConversationID) {
			record.SessionID = ref.Antigravity.ConversationID
		}
		if ref.Provider == "grok" && ref.Grok != nil && aiprovider.ValidAntigravityConversationID(ref.Grok.ConversationID) {
			record.SessionID = ref.Grok.ConversationID
		}
		if ref.Provider == "codex" && ref.Codex != nil {
			record.ThreadID = strings.TrimSpace(ref.Codex.ThreadID)
		}
	}
	if processResumableConversation(record) {
		record.ConnectionID = binding.OperationID
		record.ResumeState = ProcessResumable
	}
	pane.Status.ProcessSession = record
	pane.Status.LastTermination = receipt.Clone()
	if name == "" || next.reserveExplicitName(op, binding.AgentUID, KindPane, name, binding.PaneUID) != nil {
		if err := next.reserveExplicitName(op, binding.AgentUID, KindPane, binding.PaneUID, binding.PaneUID); err != nil {
			return err
		}
		name = binding.PaneUID
	}
	pane.Metadata.Name = name
	next.Panes = append(next.Panes, pane)
	// A retired process Agent keeps pointing at its Pane row.
	restored, _ := next.Agent(binding.AgentUID)
	restored.Status.PaneRef = binding.PaneUID
	if !next.validProcessBinding(pane, binding) {
		return stateErr(op, ErrInvalidRegistry, "the retired owner chain changed")
	}
	clearDeletedProcessPane(restored)
	return m.commitProcessRegistry(reg, next)
}
