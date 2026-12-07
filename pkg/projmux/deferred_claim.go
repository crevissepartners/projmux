package projmux

import (
	"context"
	"errors"
	"fmt"
	"strings"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// DeferredClaimRequest selects one Agent. Ref is a name or uid:<uid>; Project
// and Window scope it. Prepared, when set, is the Registry the Agent is
// resolved in, so a caller reading many Agents decodes the file once; it must
// come from a Client with the same state root. The claim is always read now.
type DeferredClaimRequest struct {
	Ref      string
	Project  string
	Window   string
	Prepared *PreparedRegistrySnapshot
}

// ReadDeferredClaimState observes one Agent's deferred first-input claim with
// the command's own claim reads. It takes no claim guard and writes nothing.
//
// An Agent without a recorded claim, including a tmux Agent, is a state with
// Present false, not a refusal. Selection failures refuse as the other exact
// Agent calls do. A damaged claim record is refused with
// CodeProcessResumeRefused and the command's message. Waiting is exactly
// Present, and Provider equal to the Agent's spec provider, and not
// StopRequested, and not Inflight, and Live, and RegistryMatch.
func (c *Client) ReadDeferredClaimState(ctx context.Context, req DeferredClaimRequest) (core.DeferredClaimState, error) {
	var out core.DeferredClaimState
	if err := ctx.Err(); err != nil {
		return out, err
	}
	query, err := deferredClaimQuery(req.Ref, req.Project, req.Window)
	if err != nil {
		return out, err
	}
	if c.pathsErr != nil {
		return out, resourceRefusal(c.pathsErr)
	}
	var reg metadata.Registry
	switch {
	case req.Prepared == nil:
		if reg, err = resources.Load(c.paths); err != nil {
			return out, resourceRefusal(err)
		}
	case !req.Prepared.valid():
		return out, &Refusal{Code: CodePreparedSnapshotInvalid, message: "prepared Registry snapshot was not prepared by PrepareRegistrySnapshot"}
	case req.Prepared.root != c.preparedRoot():
		return out, &Refusal{Code: CodePreparedSnapshotInvalid, message: "prepared Registry snapshot belongs to a different state root"}
	default:
		// Selection clones the Registry, so the shared handle is never written.
		reg = req.Prepared.registry
	}
	out, err = c.deferredClaimIn(reg, query)
	if err != nil {
		return core.DeferredClaimState{}, err
	}
	if err := ctx.Err(); err != nil {
		return core.DeferredClaimState{}, err
	}
	return out, nil
}

// deferredClaimIn reads the claim of the one Agent query selects in reg. A
// failure returns the zero state, with the refusals ReadDeferredClaimState
// documents.
func (c *Client) deferredClaimIn(reg metadata.Registry, query selector.Query) (core.DeferredClaimState, error) {
	return c.deferredClaimWith(reg, newClaimResolver(reg), query)
}

// newClaimResolver builds the selector a deferred claim read resolves its
// Agent with. It clones the Registry, so a read of several Agents builds it
// once; a test counts the builds through it.
var newClaimResolver = func(reg metadata.Registry) *selector.Resolver {
	return resources.NewResolver(reg, metadata.RuntimeObservation{}, nil)
}

// deferredClaimWith is deferredClaimIn with the selector already built over
// reg, so a batch read resolves every Ref with one.
func (c *Client) deferredClaimWith(reg metadata.Registry, resolver *selector.Resolver, query selector.Query) (core.DeferredClaimState, error) {
	var out core.DeferredClaimState
	resolution, err := resources.ResolveIn(resolver, metadata.KindAgent, query)
	if err == nil {
		err = resources.Enforce(selector.Target{Verb: selector.VerbReview, Kind: metadata.KindAgent}, query, resolution)
	}
	if err != nil {
		return core.DeferredClaimState{}, resourceRefusal(err)
	}
	uid := resolution.Matches[0].UID
	agent, found := reg.Agent(uid)
	if !found {
		return core.DeferredClaimState{}, fmt.Errorf("resolved uid %q is no longer in the registry", uid)
	}
	record, err := runtime.ReadDeferredClaim(runtime.DeferredClaimPath(store.PathFor(c.paths.StateDir), uid))
	if errors.Is(err, processhost.ErrResumeRefused) {
		return core.DeferredClaimState{}, &Refusal{Code: CodeProcessResumeRefused, AgentUID: uid, message: err.Error(), cause: err}
	}
	if err != nil {
		return core.DeferredClaimState{}, err
	}
	out.AgentUID = uid
	if record.Nonce != "" {
		out.Present = true
		out.Provider = record.Provider
		out.StopRequested = record.StopRequested
		out.Inflight = record.Inflight != ""
		out.Live = runtime.DeferredClaimLive(record)
		out.RegistryMatch = runtime.DeferredClaimMatches(record, reg, uid)
		out.Waiting = runtime.DeferredClaimWaiting(record, agent.Spec.Provider, out.Live, out.RegistryMatch)
	}
	return out, nil
}

// deferredClaimQuery turns one Ref with its Project and Window scope into the
// Agent query both claim reads select with, so a refused input is the same
// refusal in each.
func deferredClaimQuery(ref, project, window string) (selector.Query, error) {
	if strings.TrimSpace(ref) == "" {
		return selector.Query{}, &Refusal{Code: CodeSelectorInvalid, message: "DeferredClaimRequest.Ref must name one Agent"}
	}
	query, err := mutationQuery(core.KindAgent, ref, project, window, "DeferredClaimRequest")
	if err != nil {
		return selector.Query{}, resourceRefusal(err)
	}
	return query, nil
}
