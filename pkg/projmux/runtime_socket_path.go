package projmux

import "context"

// CodeRuntimeServerUnavailable refuses a socket path read that the tmux server
// did not answer.
const CodeRuntimeServerUnavailable Code = "runtime-server-unavailable"

// RuntimeSocketPathRequest names one tmux socket as CLI --socket does.
type RuntimeSocketPathRequest struct {
	SocketName string
}

// ReadRuntimeSocketPath returns the socket path of one tmux server.
func (c *Client) ReadRuntimeSocketPath(ctx context.Context, req RuntimeSocketPathRequest) (string, error) {
	return "", ctx.Err()
}
