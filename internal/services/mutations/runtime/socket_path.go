package runtime

import (
	"context"
	"strings"

	"github.com/crevissepartners/projmux/internal/core/resourcegraph"
)

// CommandRunner runs one tmux command and returns its output.
type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// SocketPathArgs is the tmux argv that asks the server on transport for its own
// socket path.
func SocketPathArgs(transport resourcegraph.Transport) []string {
	return append(transport.Args(), "display-message", "-p", "#{socket_path}")
}

// SocketPath returns the socket path of one present transport. A socket path
// transport is its own answer and no server is asked; a socket name is answered
// by the server itself, so a failed command is returned as the runner reports
// it. An empty path with a nil error means the server answered nothing.
func SocketPath(ctx context.Context, runner CommandRunner, transport resourcegraph.Transport) (string, error) {
	if transport.Kind == resourcegraph.TransportSocketPath {
		return transport.Value, nil
	}
	out, err := runner.Run(ctx, "tmux", SocketPathArgs(transport)...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
