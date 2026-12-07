package projmux

import (
	"context"
	"strings"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// DeferredClaimsRequest selects several Agents for one batch read. Refs are
// names or uid:<uid>; Project and Window scope every one of them exactly as
// DeferredClaimRequest does. Prepared, when set, is the Registry the Agents
// are resolved in; it must come from a Client with the same state root. The
// claims are always read now.
type DeferredClaimsRequest struct {
	Refs     []string
	Project  string
	Window   string
	Prepared *PreparedRegistrySnapshot
}

// DeferredClaimResult is the outcome for the Agent at the same index of
// DeferredClaimsRequest.Refs. Exactly one of State and Err is meaningful: Err
// is the refusal or error ReadDeferredClaimState returns for that Ref, and State
// is then the zero value.
type DeferredClaimResult struct {
	Ref   string
	State core.DeferredClaimState
	Err   error
}

// ReadDeferredClaimStates observes the deferred first-input claim of every
// Agent in req.Refs with one Registry read, instead of one read per Agent.
// Each result equals what ReadDeferredClaimState returns for that Ref with the
// same Project and Window, error included, so one Agent's missing, ambiguous
// or damaged claim does not hide the others. Results keep the order of
// req.Refs; an empty Refs returns an empty slice and reads nothing.
//
// The Registry is read once when Prepared is nil and not at all when it is
// set. Claim records are read on every call, with no claim guard, and nothing
// is written. A call-level failure returns no results: a blank Ref, an
// invalid Project or Window, an unusable Client or handle (the refusals
// ReadDeferredClaimState gives for them), a Registry that cannot be read, or
// cancellation, which is checked on entry and before returning success.
func (c *Client) ReadDeferredClaimStates(ctx context.Context, req DeferredClaimsRequest) ([]DeferredClaimResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	queries := make([]selector.Query, len(req.Refs))
	for i, ref := range req.Refs {
		if strings.TrimSpace(ref) == "" {
			return nil, &Refusal{Code: CodeSelectorInvalid, message: "DeferredClaimsRequest.Refs must each name one Agent"}
		}
		query, err := mutationQuery(core.KindAgent, ref, req.Project, req.Window, "DeferredClaimsRequest")
		if err != nil {
			return nil, resourceRefusal(err)
		}
		queries[i] = query
	}
	if c.pathsErr != nil {
		return nil, resourceRefusal(c.pathsErr)
	}
	results := make([]DeferredClaimResult, len(req.Refs))
	if len(req.Refs) == 0 {
		return results, nil
	}
	var reg metadata.Registry
	switch {
	case req.Prepared == nil:
		var err error
		if reg, err = loadSnapshotRegistry(c.paths); err != nil {
			return nil, resourceRefusal(err)
		}
	case !req.Prepared.valid():
		return nil, &Refusal{Code: CodePreparedSnapshotInvalid, message: "prepared Registry snapshot was not prepared by PrepareRegistrySnapshot"}
	case req.Prepared.root != c.preparedRoot():
		return nil, &Refusal{Code: CodePreparedSnapshotInvalid, message: "prepared Registry snapshot belongs to a different state root"}
	default:
		// Selection clones the Registry, so the shared handle is never written.
		reg = req.Prepared.registry
	}
	for i, query := range queries {
		state, err := c.deferredClaimIn(reg, query)
		results[i] = DeferredClaimResult{Ref: req.Refs[i], State: state, Err: err}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}
