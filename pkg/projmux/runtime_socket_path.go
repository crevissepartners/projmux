package projmux

import (
	"context"
	"errors"
	"strings"

	"github.com/crevissepartners/projmux/internal/core/resourcegraph"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	runtimeservice "github.com/crevissepartners/projmux/internal/services/runtime"
)

// CodeRuntimeServerUnavailable refuses a socket path read that the tmux server
// did not answer: no server on the socket, a failed tmux command, or an empty
// answer. The message is the tmux command's own failure, as the command reports
// it, and the failure stays reachable through errors.Unwrap.
const CodeRuntimeServerUnavailable Code = "runtime-server-unavailable"

// RuntimeSocketPathRequest names one tmux socket as CLI --socket does. A blank
// SocketName uses the Client's route: Options.SocketPath, else the app socket.
type RuntimeSocketPathRequest struct {
	SocketName string
}

// ReadRuntimeSocketPath returns the socket path of one tmux server. A named
// socket and the app socket are answered by the running server's own
// socket_path, below the TMUX_TMPDIR NewClient captured; it starts no server.
// On a Client with Options.SocketPath, a request without SocketName returns
// that value without asking any server, so it does not prove a server runs.
func (c *Client) ReadRuntimeSocketPath(ctx context.Context, req RuntimeSocketPathRequest) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	transport := c.transport
	if name := strings.TrimSpace(req.SocketName); name != "" {
		named, err := runtimeservice.ResolveTransport(resourcegraph.TransportRequest{SocketName: name})
		if err != nil {
			return "", &Refusal{Code: CodeRuntimeRequestInvalid, message: err.Error(), cause: err}
		}
		transport = named
	}
	path, err := mutationruntime.SocketPath(ctx, cliTmuxRunner{frozenTurnRunner{c}}, transport)
	if err == nil && path != "" {
		return path, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err == nil {
		err = errors.New("tmux " + strings.Join(mutationruntime.SocketPathArgs(transport), " ") + ": empty socket path")
	}
	return "", &Refusal{Code: CodeRuntimeServerUnavailable, message: err.Error(), cause: err}
}
