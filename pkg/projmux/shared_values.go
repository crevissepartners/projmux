package projmux

import (
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
)

// Refusal tokens of the process host, the same text the CLI starts its refusal
// with.
const (
	// CodeProcessDeleteStopUnconfirmed is the delete refusal of a process Agent
	// whose Stop has no exact Wait receipt.
	CodeProcessDeleteStopUnconfirmed Code = mutationruntime.ProcessDeleteStopUnconfirmed
	// CodeProjectStopAgentsStillRunning is the Project stop refusal that names
	// process Agents which did not stop.
	CodeProjectStopAgentsStillRunning Code = mutationruntime.ProjectStopAgentsStillRunning
	// CodeProcessResumeNotResumable refuses a process Agent that has nothing to
	// resume.
	CodeProcessResumeNotResumable Code = mutationruntime.ProcessResumeNotResumable
	// CodeProcessResumeOwned refuses a process Agent that already has a live
	// owner.
	CodeProcessResumeOwned Code = mutationruntime.ProcessResumeOwned
	// CodeProcessResumeRefused refuses a process resume whose recorded state does
	// not admit it.
	CodeProcessResumeRefused Code = mutationruntime.ProcessResumeRefused
)

// ProcessObservationReadLimit is the budget a Registry process inventory
// observation gives each owner once its probe has a slot. The caller's deadline
// or the one for the whole inventory can shorten it. ReadAgentProcess has its
// own, separate budget.
const ProcessObservationReadLimit = runtimeservice.ProcessObservationReadLimit

const (
	// DefaultAppSocketName is the tmux socket name of the projmux app server.
	DefaultAppSocketName = mutationruntime.DefaultAppSocket
	// RuntimeAnchorPaneEnv is the name of the environment variable that carries
	// the runtime mutation anchor Pane. The SDK does not read it.
	RuntimeAnchorPaneEnv = mutationruntime.RuntimeMutationAnchorPaneEnv
)
