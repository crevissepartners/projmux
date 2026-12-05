package projmux

import (
	"context"
	"errors"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// StopPreflightError carries what a refused PreflightStopAgentFromPrepared
// observed. Runtime is the owner runtime the classification reached, such as
// "unknown" or "offline", and "" when it refused before judging one. It is
// reached with errors.As from the returned Refusal.
type StopPreflightError struct {
	Runtime string
	cause   error
}

func (e *StopPreflightError) Error() string { return e.cause.Error() }
func (e *StopPreflightError) Unwrap() error { return e.cause }

// PreflightStopAgentFromPrepared reports, before anything is stopped, which
// Pane and process binding a process Agent holds and what its recorded owner
// is, with the classification `projmux delete agent` makes of a process Agent
// before it stops or removes it. It is that delete classification: StopAgent and
// `projmux agent stop` do not make it, and their behavior is unchanged.
//
// ref must be one exact uid reference, as for the delete. The Registry comes
// from the handle; the deferred claim, the retirement record and the kernel
// identity of the recorded owner and child are still read. It writes nothing
// and signals no process, and the answer is an observation: it does not hold the
// Agent, and it does not apply delete protection.
//
// A classification refusal is a Refusal with the delete's own token and text,
// process-delete-refused, process-host-unavailable or
// process-delete-stop-unconfirmed, with a zero preflight and a
// StopPreflightError carrying the observed runtime. Selector failures match the
// other resource reads, and a nil, zero or foreign-root handle is a
// CodePreparedSnapshotInvalid refusal.
func (c *Client) PreflightStopAgentFromPrepared(ctx context.Context, prepared *PreparedRegistrySnapshot, ref string) (core.ProcessStopPreflight, error) {
	var out core.ProcessStopPreflight
	if err := c.admitPreparedSessions(ctx, prepared); err != nil {
		return out, err
	}
	if ref == "" {
		return out, &Refusal{Code: CodeSelectorInvalid, message: "stop preflight requires one Agent reference"}
	}
	query, err := mutationQuery(core.KindAgent, ref, "", "", "PreflightStopAgent")
	if err != nil {
		return out, resourceRefusal(err)
	}
	if query.Agents[0].UID == "" {
		return out, stopPreflightRefusal(exactAgentDeleteRefusal())
	}
	resolution, err := resources.Resolve(prepared.registry, metadata.RuntimeObservation{}, nil, metadata.KindAgent, query)
	if err != nil {
		return out, resourceRefusal(err)
	}
	if err := resources.Enforce(selector.Target{Verb: selector.VerbDelete, Kind: metadata.KindAgent}, query, resolution); err != nil {
		return out, resourceRefusal(err)
	}
	target, err := mutationruntime.NewProcessAgentDeleter(c.preparedRoot()).Classify(prepared.registry, resolution.Matches[0].UID)
	if cancel := ctx.Err(); cancel != nil {
		return out, cancel
	}
	if err != nil {
		return out, stopPreflightRefusal(err)
	}
	out = core.ProcessStopPreflight{AgentUID: target.Agent, PaneUID: target.Pane, WindowUID: target.Window, Runtime: target.Runtime, Evidence: target.Evidence}
	if err := unregisterCopy(target.Binding, &out.Binding); err != nil {
		return core.ProcessStopPreflight{}, err
	}
	return out, nil
}

func stopPreflightRefusal(err error) error {
	code, observed := CodeDeleteRuntimeRefused, &StopPreflightError{cause: err}
	var failure *mutationruntime.ProcessDeleteError
	if errors.As(err, &failure) {
		code, observed.Runtime = Code(failure.Token), failure.Runtime
	}
	return &Refusal{Code: code, message: err.Error(), cause: observed}
}
