package projmux

import (
	"context"

	"github.com/crevissepartners/projmux/internal/core/metadata"
	runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// The bases of ReadCommandActor that settle who ran a command. Every other
// Basis is the token of the check that stopped the judgment.
const (
	// CommandActorPaneChain: the process runs in the Agent's managed tmux Pane.
	CommandActorPaneChain = metadata.CreatorBasisPaneChain
	// CommandActorProcessChain: the process descends from the provider process
	// of a process Agent.
	CommandActorProcessChain = metadata.CreatorBasisProcessChain
	// CommandActorNoAgentAncestor: every ancestor was read and none is an
	// Agent's. It does not prove that a human ran the command.
	CommandActorNoAgentAncestor = runtime.ActorBasisNoAgentAncestor
)

// CommandActorRequest names the process to judge. The SDK reads neither its own
// pid nor its own environment here: a command passes os.Getpid() and os.Getenv.
type CommandActorRequest struct {
	// PID is the process whose caller is asked for. A PID that cannot be read
	// names no Agent.
	PID int
	// LookupEnv reads that process's environment ($TMUX and $TMUX_PANE). Nil is
	// an environment without them, so only the process chain is judged.
	LookupEnv func(string) string
}

// ReadCommandActor names the Agent that ran a command, by the judgment the CLI
// records as the actor of its own stops, resumes and relaunches: the tmux Pane the process runs in
// first, then its process ancestors. Both uids are set or both are empty, and
// Basis always says what was read. With no proven Agent it returns empty uids
// and no error: evidence that is missing or refused is a Basis, never a guess.
// The answer is provenance, not authentication.
//
// It writes nothing. It asks at most one question of the tmux server $TMUX
// names, never of Options.SocketPath, for a bounded time. An error means that
// the Registry could not be read or that ctx ended.
func (c *Client) ReadCommandActor(ctx context.Context, request CommandActorRequest) (core.RecordActor, error) {
	if err := ctx.Err(); err != nil {
		return core.RecordActor{}, err
	}
	if c.pathsErr != nil {
		return core.RecordActor{}, resourceRefusal(c.pathsErr)
	}
	registry, err := resources.Load(c.paths)
	if err != nil {
		return core.RecordActor{}, resourceRefusal(err)
	}
	actor := runtime.CommandActorSources{PID: request.PID, LookupEnv: request.LookupEnv}.Observe(ctx, &registry)
	if err := ctx.Err(); err != nil {
		return core.RecordActor{}, err
	}
	return publicRecordActor(actor), nil
}
