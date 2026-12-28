package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// processIdleReadLimit covers the owner's bounded wait on the message store.
const processIdleReadLimit = 3 * time.Second

// idleReport is the owner's judgment of its own provider. The host does not
// see the message store, so the owner counts the messages still on their way, to
// the Agent and from it.
func (s *claudeProcessService) idleReport(binding processhost.Binding) *processhost.IdleReport {
	held := -1
	if count, err := messagestore.NewBoundedWaitStore(filepath.Dir(filepath.Dir(s.registryPath))).KeepsAwake(binding.Agent, binding.Pane, binding.Generation, time.Now()); err == nil {
		held = count
	}
	report, err := s.handle.IdleReport(binding, held)
	if err != nil {
		return nil
	}
	return &report
}

// readResumedClaudeSchedules reads a resumed conversation's own schedules in
// the background, from the transcript the Registry recorded for it. A failure
// leaves the report unknown.
func readResumedClaudeSchedules(handle *processhost.Handle, registryPath, agentUID string) {
	registry, err := intmetadata.NewStore(registryPath).LoadDegradedReadOnlyReused()
	if err != nil {
		return
	}
	agent, found := registry.Agent(agentUID)
	if !found {
		return
	}
	path := claudeAgentTranscriptPath(*agent)
	if path == "" {
		return
	}
	go func() { _ = handle.ReadResumedSchedules(path) }()
}

// processIdleLookup asks the live owner of a process Agent's current
// activation what keeps it from sleeping. false means no owner answered it.
type processIdleLookup func(coremetadata.Registry, coremetadata.Pane) (processhost.IdleReport, bool)

func defaultProcessIdleLookup() processIdleLookup {
	return func(registry coremetadata.Registry, pane coremetadata.Pane) (processhost.IdleReport, bool) {
		paths, err := config.DefaultPathsFromEnv()
		activation := pane.Status.Activation.Process
		if err != nil || activation == nil {
			return processhost.IdleReport{}, false
		}
		binding := processSchemaBinding(activation.Binding)
		provider, request := aiModeClaude, any(claudeProcessCheck{Observe: &binding, Idle: true})
		if session := pane.Status.ProcessSession; session != nil && session.Provider == aiModeCodex {
			provider, request = aiModeCodex, codexProcessExchange{Observe: &binding, Idle: true}
		}
		socket := processHostSocket(provider, intmetadata.PathFor(paths.StateDir), pane.Metadata.UID, binding.Generation)
		identity, err := localipc.InspectOwnedSocket(socket)
		if err != nil {
			return processhost.IdleReport{}, false
		}
		ctx, cancel := context.WithTimeout(context.Background(), processIdleReadLimit)
		defer cancel()
		result, err := callProcessForeground(ctx, socket, identity, activation.HostProcess, request)
		// An owner built before this read answers without Idle.
		if err != nil || !result.Accepted || result.Observation == nil || result.Observation.Binding != binding || result.Observation.Idle == nil {
			return processhost.IdleReport{}, false
		}
		return *result.Observation.Idle, true
	}
}

// processIdleRows renders the report of a running process Agent.
func (c *describeCommand) processIdleRows(registry coremetadata.Registry, uid string) [][2]string {
	agent, ok := registry.Agent(uid)
	if !ok || agent.Spec.Provider != aiModeClaude && agent.Spec.Provider != aiModeCodex || c.processIdle == nil {
		return nil
	}
	pane, ok := registry.Pane(agent.Status.PaneRef)
	if !ok || pane.Spec.Runtime.EffectiveKind() != coremetadata.RuntimeProcess || pane.Status.Activation.Process == nil {
		return nil
	}
	report, ok := c.processIdle(registry, *pane)
	if !ok {
		return [][2]string{{"SleepBlockers", "unknown (the owner did not report)"}}
	}
	blockers := make([]string, 0, len(report.Blockers))
	for _, blocker := range report.Blockers {
		blockers = append(blockers, fmt.Sprintf("%s=%d", blocker.Kind, blocker.Count))
	}
	value := strings.Join(blockers, ", ")
	if value == "" {
		value = "none"
	}
	if report.Reason != "" {
		value += " (" + report.Reason + ")"
	}
	rows := [][2]string{{"SleepBlockers", value}}
	if !report.IdleSince.IsZero() {
		rows = append(rows, [2]string{"IdleSince", describeTimestamp(report.IdleSince)})
	}
	return rows
}
