package projmux

import (
	"context"
	"fmt"
	"maps"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// GetAgentFromPrepared returns the Agent uid from a prepared Registry snapshot
// as a core.Agent, moved straight from the snapshot row without the internal
// copy and JSON round trip GetResourceViewFromPrepared uses.
//
// The result is the Agent GetResourceViewFromPrepared embeds in its view: an
// empty Workspace takes the root of the owning Project, the interaction is
// aged against the current time, and an empty activation state reads as not
// requested. A block that is zero after those rules, such as an unknown
// interaction or a not-requested activation with nothing else, is the zero
// value, as it is in that view.
//
// uid is an exact uid, never a name or a "uid:" ref. An unknown uid is a
// CodeResourceNotFound refusal, and a nil or zero handle, or one prepared by a
// Client with a different state root, CodePreparedSnapshotInvalid. The Registry
// file is not read again. The caller owns the result: it shares no map, slice
// or pointer with the handle or with another result.
func (c *Client) GetAgentFromPrepared(ctx context.Context, prepared *PreparedRegistrySnapshot, uid string) (core.Agent, error) {
	if err := c.admitPreparedSessions(ctx, prepared); err != nil {
		return core.Agent{}, err
	}
	agent, found := projectPreparedAgent(prepared, uid, time.Now())
	if !found {
		return core.Agent{}, &Refusal{Code: CodeResourceNotFound, message: fmt.Sprintf("prepared Registry snapshot has no agent with uid %q", uid)}
	}
	if err := ctx.Err(); err != nil {
		return core.Agent{}, err
	}
	return agent, nil
}

// ListAgentsFromPrepared returns the Agents named by uids, each as
// GetAgentFromPrepared returns it. Items keep the order of uids; a uid with no
// Agent is left out without an error, and a repeated uid repeats its item. No
// uids, or none found, gives an empty non-nil slice. Refusals and read
// guarantees are those of GetAgentFromPrepared.
func (c *Client) ListAgentsFromPrepared(ctx context.Context, prepared *PreparedRegistrySnapshot, uids []string) ([]core.Agent, error) {
	if err := c.admitPreparedSessions(ctx, prepared); err != nil {
		return nil, err
	}
	now := time.Now()
	// Start empty: uids may name few or no Agents, and a list sized by its
	// input would keep that much memory for a short result.
	out := make([]core.Agent, 0)
	for _, uid := range uids {
		if agent, found := projectPreparedAgent(prepared, uid, now); found {
			out = append(out, agent)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// projectPreparedAgent applies the read rules to a shallow copy of the row and
// moves it to the public form. The rules only set scalar fields, so the handle
// is never written.
func projectPreparedAgent(prepared *PreparedRegistrySnapshot, uid string, now time.Time) (core.Agent, bool) {
	return projectRegistryAgent(&prepared.registry, uid, now)
}

// projectRegistryAgent is projectPreparedAgent on a Registry value, with now
// supplied so a test can pin the interaction age.
func projectRegistryAgent(registry *metadata.Registry, uid string, now time.Time) (core.Agent, bool) {
	row, ok := registry.Agent(uid)
	if !ok {
		return core.Agent{}, false
	}
	agent := *row
	if agent.Spec.Workspace.IsZero() {
		if w, ok := registry.Window(agent.Metadata.OwnerUID()); ok {
			if p, ok := registry.Project(w.Metadata.OwnerUID()); ok {
				agent.Spec.Workspace.CWD = p.Spec.Root
			}
		}
	}
	agent.Status.Interaction = agent.EffectiveInteraction(now)
	if agent.Status.Activation.State == "" {
		agent.Status.Activation.State = metadata.ActivationNotRequested
	}
	return publicAgentFromRow(agent), true
}

// publicAgentFromRow builds the public Agent with fresh maps, slices and
// pointers. Blocks the existing resource projection leaves out of its JSON as
// zero (omitzero with IsZero) are the zero value here too.
func publicAgentFromRow(a metadata.Agent) core.Agent {
	out := core.Agent{
		APIVersion: a.APIVersion,
		Kind:       core.Kind(a.Kind),
		Metadata: core.ObjectMeta{
			UID:         a.Metadata.UID,
			Name:        a.Metadata.Name,
			Labels:      copyAgentStringMap(a.Metadata.Labels),
			Annotations: copyAgentStringMap(a.Metadata.Annotations),
			CreatedAt:   a.Metadata.CreatedAt,
		},
		Spec: core.AgentSpec{Provider: a.Spec.Provider},
		Status: core.AgentStatus{
			Phase:            core.AgentPhase(a.Status.Phase),
			PaneRef:          a.Status.PaneRef,
			SessionRef:       publicAgentSessionRef(a.Status.SessionRef),
			Reason:           a.Status.Reason,
			LastTermination:  publicAgentTermination(a.Status.LastTermination),
			LastTransitionAt: a.Status.LastTransitionAt,
		},
	}
	if o := a.Metadata.OwnerRef; o != nil {
		out.Metadata.OwnerRef = &core.OwnerRef{Kind: core.Kind(o.Kind), UID: o.UID}
	}
	if w := a.Spec.Workspace; !w.IsZero() {
		out.Spec.Workspace = core.AgentWorkspace{CWD: w.CWD, AdditionalWritableRoots: copyAgentStrings(w.AdditionalWritableRoots)}
	}
	if i := a.Status.Interaction; !i.IsZero() {
		out.Status.Interaction = core.AgentInteraction{Kind: core.AgentInteractionKind(i.Kind), ObservedAt: i.ObservedAt, Source: i.Source}
	}
	if v := a.Status.Activation; !v.IsZero() {
		out.Status.Activation = core.AgentActivation{State: core.AgentActivationState(v.State), ObservedAt: v.ObservedAt, Source: v.Source, Reason: v.Reason}
	}
	if p := a.Status.Progress; !p.IsZero() {
		out.Status.Progress = core.AgentProgress{
			TurnRef:         p.TurnRef,
			Activity:        core.AgentProgressActivity(p.Activity),
			PlanCompleted:   p.PlanCompleted,
			PlanInProgress:  p.PlanInProgress,
			PlanTotal:       p.PlanTotal,
			PlanTruncated:   p.PlanTruncated,
			ChangedFiles:    p.ChangedFiles,
			FilesTruncated:  p.FilesTruncated,
			ActiveItemCount: p.ActiveItemCount,
			StartedAt:       p.StartedAt,
			ObservedAt:      p.ObservedAt,
			Source:          p.Source,
		}
	}
	return out
}

func publicAgentSessionRef(r *metadata.AgentSessionRef) *core.AgentSessionRef {
	if r == nil {
		return nil
	}
	out := &core.AgentSessionRef{Provider: r.Provider, ObservedAt: r.ObservedAt}
	if c := r.Claude; c != nil {
		out.Claude = &core.ClaudeSessionRef{SessionID: c.SessionID, TranscriptPath: c.TranscriptPath}
	}
	if x := r.Codex; x != nil {
		codex := &core.CodexSessionRef{ThreadID: x.ThreadID, SessionID: x.SessionID, HasStartedTurn: x.HasStartedTurn}
		if e := x.Endpoint; e != nil {
			codex.Endpoint = &core.CodexEndpointRef{StateDomainID: e.StateDomainID, EndpointGenerationID: e.EndpointGenerationID}
		}
		if l := x.Lifecycle; l != nil {
			codex.Lifecycle = &core.CodexGenerationLifecycleRef{State: core.CodexGenerationState(l.State)}
			if op := l.Operation; op != nil {
				codex.Lifecycle.Operation = &core.CodexGenerationOperationRef{
					ID:       op.ID,
					Endpoint: core.CodexEndpointRef{StateDomainID: op.Endpoint.StateDomainID, EndpointGenerationID: op.Endpoint.EndpointGenerationID},
				}
			}
		}
		if h := x.HandoverResume; h != nil {
			codex.HandoverResume = &core.CodexHandoverResumeReceipt{
				OperationID:       h.OperationID,
				SuccessorEndpoint: core.CodexEndpointRef{StateDomainID: h.SuccessorEndpoint.StateDomainID, EndpointGenerationID: h.SuccessorEndpoint.EndpointGenerationID},
				AgentUID:          h.AgentUID,
				PaneUID:           h.PaneUID,
				PaneRuntimeID:     h.PaneRuntimeID,
				PaneGeneration:    h.PaneGeneration,
				ThreadID:          h.ThreadID,
			}
		}
		out.Codex = codex
	}
	if g := r.Antigravity; g != nil {
		out.Antigravity = &core.AntigravitySessionRef{ConversationID: g.ConversationID, TranscriptPath: g.TranscriptPath}
	}
	if g := r.Grok; g != nil {
		out.Grok = &core.GrokSessionRef{ConversationID: g.ConversationID}
	}
	return out
}

func publicAgentTermination(t *metadata.TerminationEvidence) *core.TerminationEvidence {
	if t == nil {
		return nil
	}
	out := &core.TerminationEvidence{
		Source:         core.TerminationSource(t.Source),
		Classification: core.TerminationClassification(t.Classification),
		ObservedAt:     t.ObservedAt,
		PaneUID:        t.PaneUID,
		AgentUID:       t.AgentUID,
		Generation:     t.Generation,
		Signal:         t.Signal,
		OperationID:    t.OperationID,
	}
	if t.ExitCode != nil {
		code := *t.ExitCode
		out.ExitCode = &code
	}
	return out
}

// copyAgentStringMap returns nil for an empty map, as the JSON encoding of an
// omitempty map does.
func copyAgentStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	maps.Copy(out, in)
	return out
}

func copyAgentStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	return append([]string(nil), in...)
}
