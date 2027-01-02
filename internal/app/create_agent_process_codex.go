package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/config"
	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/notify"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/version"
)

type processCodexCommandPlanner interface {
	PlanProcessCodexCommand(coremetadata.AgentWorkspace) (processhost.Command, error)
}

// Publish exact owned birth before provider initialization can fail. This lets
// the shared creator persist actual Wait and dispose its reservation on failure.
func processCodexCreateSpawn(path string, binding processhost.Binding) *processhost.SpawnCallback {
	return &processhost.SpawnCallback{Publish: func(ctx context.Context, handle *processhost.Handle) error {
		snapshot, err := handle.Observe(binding)
		if err != nil {
			return err
		}
		child, supervisor, err := localipc.Process(snapshot.PID)
		if err != nil {
			return err
		}
		_, hostPID, err := localipc.Process(supervisor)
		if err != nil || hostPID != os.Getpid() {
			return processhost.ErrStale
		}
		host, _, err := localipc.Process(hostPID)
		if err != nil {
			return err
		}
		activation := coremetadata.ProcessActivation{Binding: metadataProcessBinding(binding), HostProcess: host, Child: child}
		return recordProcessChild(ctx, path, activation)
	}}
}

// Settings ride the typed thread/start request; no CLI conversation, daemon,
// broker or fallback endpoint is started by this planner.
func (c *aiCommand) PlanProcessCodexCommand(workspace coremetadata.AgentWorkspace) (processhost.Command, error) {
	path := c.findAgentBinary(aiModeCodex)
	if path == "" {
		return processhost.Command{}, fmt.Errorf("%s", c.missingAgentRunnerMessage(aiModeCodex))
	}
	return processhost.CodexCommand(path, workspace.CWD, c.processCreateEnvironment(), nil)
}

func (c *createCommand) prepareProcessCodexLaunch(plan *processAgentCreatePlan) error {
	planner, ok := c.agents.(processCodexCommandPlanner)
	if !ok {
		return errors.New("process Codex launcher is not configured")
	}
	command, err := planner.PlanProcessCodexCommand(plan.workspace)
	plan.command = command
	return err
}

func processCodexCreateConfig(plan processAgentCreatePlan, agent string) processhost.CodexConfig {
	flags := plan.flags
	base := flags.agentGuidance.codexDeveloperInstructions(agent, flags.projectLinks.developerInstructions(flags.personaLaunch.content))
	if base == "" {
		base = "\n"
	}
	return processhost.CodexConfig{Version: version.String(), Roots: plan.workspace.AdditionalWritableRoots,
		Settings: codexappserver.ThreadSettings{Model: flags.model, Effort: flags.effort, Policy: flags.profileLaunch.codexPolicy, ManagedInstructions: &codexappserver.ManagedInstructions{Base: base}}}
}

type processCreateControl struct {
	sync, syncControls func(context.Context) error
	attention          *processAttentionProjection
}

func (c *createCommand) newProcessCreateControl(result processAgentCreateResult) (processCreateControl, error) {
	if aiprovider.IsACP(result.Provider) {
		if h, ok := result.Handle.(*processhost.AntigravityHandle); ok && (h.PermissionsEnabled() || h.QuestionsEnabled()) {
			paths, err := c.processCreatePaths()
			if err != nil {
				return processCreateControl{}, err
			}
			paths.StateDir = filepath.Dir(filepath.Dir(result.registryPath))
			control := &agyProcessControl{handle: h, binding: result.Binding, store: agentapproval.NewStore(paths.StateDir), window: c.processCreateApprovalWindow(paths), now: time.Now}
			if h.QuestionsEnabled() {
				control.questions = agentquestion.NewAntigravityStore(paths.StateDir)
				control.questionWindow = c.processCreateQuestionWindow(paths)
			}
			attention := newProcessAttentionStore(paths.StateDir)
			if err = attention.activate(result.Binding, result.Provider, result.endedAttention...); err != nil {
				return processCreateControl{}, err
			}
			if control.questions != nil {
				processQuestionCallbacks.Store(result.Binding, processQuestionCallback(control.exactQuestions))
			}
			projection := &processAttentionProjection{store: attention, queue: notify.NewDefaultStore(paths)}
			return processCreateControl{syncControls: control.syncControls, attention: projection, sync: func(ctx context.Context) error {
				return errors.Join(control.syncControls(ctx), projection.sync(h, result.Binding))
			}}, nil
		}
		noop := func(context.Context) error { return nil }
		return processCreateControl{sync: noop, syncControls: noop}, nil
	}
	if result.Provider != aiModeCodex {
		control, err := c.newProcessClaudeControl(result)
		if err != nil {
			return processCreateControl{}, err
		}
		return processCreateControl{sync: control.sync, syncControls: control.syncControls, attention: control.attention}, nil
	}
	if result.codexEndpoint == nil {
		return processCreateControl{}, errors.New("process Codex endpoint is unavailable")
	}
	paths, err := c.processCreatePaths()
	if err != nil {
		return processCreateControl{}, err
	}
	paths.StateDir = filepath.Dir(filepath.Dir(result.registryPath))
	endpoint := result.codexEndpoint
	endpoint.messages.Store(&codexProcessMessages{store: messagestore.NewStore(paths.StateDir), endpoints: map[string]*codexProcessEndpoint{result.Binding.Agent: endpoint}, resolveSource: func(ctx context.Context, uid string) (coremessage.Route, error) {
		reg, err := intmetadata.NewStore(result.registryPath).LoadDegradedReadOnly()
		if err != nil {
			return coremessage.Route{}, err
		}
		agent, found := reg.Agent(uid)
		if !found {
			return coremessage.Route{}, processhost.ErrStale
		}
		route, err := (liveAgentMessageRouteResolver{registryPath: result.registryPath}).Resolve(reg, *agent)
		if err != nil {
			return coremessage.Route{}, err
		}
		return publicMessageRoute(route), nil
	}})
	attention := newProcessAttentionStore(paths.StateDir)
	if err = attention.activate(result.Binding, aiModeCodex, result.endedAttention...); err != nil {
		return processCreateControl{}, err
	}
	control := &codexProcessControl{questionAnswering: func() config.AgentQuestionAnswering { return questionAnsweringFromPaths(paths) }, endpoint: result.codexEndpoint, questions: agentquestion.NewStore(paths.StateDir), approvals: agentapproval.NewStore(paths.StateDir), now: time.Now,
		questionWindow: c.processCreateQuestionWindow(paths),
		approvalWindow: c.processCreateApprovalWindow(paths),
		attention:      &processAttentionProjection{store: attention, queue: notify.NewDefaultStore(paths)}}
	processQuestionCallbacks.Store(result.Binding, processQuestionCallback(control.exactQuestions))
	return processCreateControl{sync: control.sync, syncControls: control.syncControls, attention: control.attention}, nil
}
