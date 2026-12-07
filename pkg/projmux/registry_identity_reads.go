package projmux

import (
	"context"

	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// ReadRegistryFileIdentity returns the stat identity of the Registry file
// without opening, reading, locking or repairing it, so a caller can watch for
// a rewrite cheaply. Compare whole values: any atomic rewrite changes at least
// one field, and no single field is an identity on its own.
//
// A Registry file that does not exist, or cannot be stat'ed, is an error and
// never a zero identity; the error wraps the stat failure, so errors.Is
// reaches os.ErrNotExist. Cancellation is checked on entry and before
// returning success.
func (c *Client) ReadRegistryFileIdentity(ctx context.Context) (core.RegistryFileIdentity, error) {
	if err := ctx.Err(); err != nil {
		return core.RegistryFileIdentity{}, err
	}
	if c.pathsErr != nil {
		return core.RegistryFileIdentity{}, resourceRefusal(c.pathsErr)
	}
	identity, err := statSnapshotRegistry(c.paths)
	if err != nil {
		return core.RegistryFileIdentity{}, err
	}
	if err := ctx.Err(); err != nil {
		return core.RegistryFileIdentity{}, err
	}
	return publicRegistryFileIdentity(identity), nil
}

// ReadDegradedRegistrySnapshot reads the Registry once, read-only, and reports
// whether its rows pass the Registry's structural validation instead of
// refusing when they do not. The rows are the same ones ReadRegistrySnapshot
// returns for the same file state, with caller-owned values.
//
// Only a Registry that fails validation is degraded: malformed, unsupported
// or lost bytes are still refused as ReadRegistrySnapshot refuses them, with
// the registry-unavailable refusal and the loader's cause reachable through
// errors.Is and errors.As. A first-use missing file reads empty and valid.
// Nothing is locked, written or repaired. Cancellation is checked on entry and
// before returning success.
func (c *Client) ReadDegradedRegistrySnapshot(ctx context.Context) (core.DegradedRegistrySnapshot, error) {
	if err := ctx.Err(); err != nil {
		return core.DegradedRegistrySnapshot{}, err
	}
	if c.pathsErr != nil {
		return core.DegradedRegistrySnapshot{}, resourceRefusal(c.pathsErr)
	}
	registry, err := loadSnapshotRegistry(c.paths)
	if err != nil {
		return core.DegradedRegistrySnapshot{}, causalResourceRefusal(err)
	}
	snapshot, err := registrySnapshotRows(registry)
	if err != nil {
		return core.DegradedRegistrySnapshot{}, err
	}
	out := core.DegradedRegistrySnapshot{Snapshot: snapshot}
	if verr := registry.Validate(); verr != nil {
		out.Degraded = true
		out.Reason = verr.Error()
	}
	if err := ctx.Err(); err != nil {
		return core.DegradedRegistrySnapshot{}, err
	}
	return out, nil
}
