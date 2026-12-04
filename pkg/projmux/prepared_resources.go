package projmux

import (
	"context"
	"fmt"
	"strings"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// GetResourceViewFromPrepared returns the resource uid of kind from a prepared
// Registry snapshot with its context: a core.ProjectView, core.WindowView,
// core.PaneView or core.AgentView. The view encodes to the bytes of the same
// item in `get <kind> -o json`, and its embedded resource is the value
// GetResource returns.
//
// uid is an exact uid, never a name or a "uid:" ref. contexts supplies the
// context; a resource it does not know, and the zero ContextProjector, give the
// zero context. The rows come from the handle only: the Registry file is not
// read again and no runtime is observed. An Agent's interaction is aged
// against the current time, as the CLI ages it. An unknown uid is a
// CodeResourceNotFound refusal, an unsupported kind CodeSelectorInvalid, and a
// nil or zero handle, or one prepared by a Client with a different state root,
// CodePreparedSnapshotInvalid. The caller owns the result.
func (c *Client) GetResourceViewFromPrepared(ctx context.Context, prepared *PreparedRegistrySnapshot, kind core.Kind, uid string, contexts ContextProjector) (core.Resource, error) {
	if err := c.admitPreparedResources(ctx, prepared, kind); err != nil {
		return nil, err
	}
	view, found, err := preparedResourceView(prepared, kind, uid, contexts)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, &Refusal{Code: CodeResourceNotFound, message: fmt.Sprintf("prepared Registry snapshot has no %s with uid %q", strings.ToLower(string(kind)), uid)}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return view, nil
}

// ListResourceViewsFromPrepared returns the resources of kind named by uids as
// the list envelope of `get <kind> -o json`. Each item is the view
// GetResourceViewFromPrepared returns.
//
// Items keep the order of uids, so a caller that wants the bytes of a CLI list
// passes that list's order. A uid with no row of kind is left out without an
// error, and a repeated uid repeats its item. No uids, or none found, gives
// empty non-nil Items. Scopes, names and label selectors are not resolved here.
// Refusals other than the unknown uid, and the read guarantees, are those of
// GetResourceViewFromPrepared.
func (c *Client) ListResourceViewsFromPrepared(ctx context.Context, prepared *PreparedRegistrySnapshot, kind core.Kind, uids []string, contexts ContextProjector) (core.ResourceList, error) {
	if err := c.admitPreparedResources(ctx, prepared, kind); err != nil {
		return core.ResourceList{}, err
	}
	out := core.ResourceList{APIVersion: metadata.APIVersion, Kind: string(kind) + "List", Items: make([]core.Resource, 0, len(uids))}
	for _, uid := range uids {
		view, found, err := preparedResourceView(prepared, kind, uid, contexts)
		if err != nil {
			return core.ResourceList{}, err
		}
		if found {
			out.Items = append(out.Items, view)
		}
	}
	if err := ctx.Err(); err != nil {
		return core.ResourceList{}, err
	}
	return out, nil
}

// admitPreparedResources applies the prepared-snapshot entry checks, then the
// kind check.
func (c *Client) admitPreparedResources(ctx context.Context, prepared *PreparedRegistrySnapshot, kind core.Kind) error {
	if err := c.admitPreparedSessions(ctx, prepared); err != nil {
		return err
	}
	if !readKind(kind) {
		return &Refusal{Code: CodeSelectorInvalid, message: fmt.Sprintf("unsupported resource kind %q", kind)}
	}
	return nil
}

// preparedResourceView reads one row of the handle. The handle is never
// written: the shared projection returns its own copy.
func preparedResourceView(prepared *PreparedRegistrySnapshot, kind core.Kind, uid string, contexts ContextProjector) (core.Resource, bool, error) {
	resource, found, err := lookupPublicResource(prepared.registry, metadata.Kind(kind), uid)
	if err != nil || !found {
		return nil, false, err
	}
	got := contexts.For(kind, uid)
	return resourceView(resource, core.Context{Value: got.Value, Source: string(got.Source), Observed: got.Observed}), true, nil
}
