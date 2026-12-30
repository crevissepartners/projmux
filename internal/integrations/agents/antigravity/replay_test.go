package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestACPReplayBudget(t *testing.T) {
	for _, mode := range []string{"foreign", "agent", "method", "text", "overhead", "request", "after", "cancelled", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			c, s, read := fakeACP(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			finished := make(chan error, 1)
			go func() {
				defer c.stream.Close()
				finished <- c.Run(func(ACPEvent) error { return errors.New("unexpected replay delivery") })
			}()
			result := make(chan error, 1)
			go func() { result <- c.Call(ctx, "session/load", map[string]any{"sessionId": "a"}, nil) }()
			req := read()
			content := map[string]any{"type": "image", "mimeType": "image/png", "data": make([]byte, 5000)}
			params := map[string]any{"sessionId": "a", "update": map[string]any{"sessionUpdate": "user_message_chunk", "content": content}}
			frame := map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": params}
			switch mode {
			case "foreign":
				params["sessionId"] = "b"
			case "agent":
				params["update"].(map[string]any)["sessionUpdate"] = "agent_message_chunk"
			case "method":
				frame["method"] = "other"
			case "text":
				content["type"] = "text"
			case "overhead":
				params["extra"] = strings.Repeat("p", 4096)
			case "request":
				frame["id"] = 1
			case "invalid":
				content["data"] = strings.Repeat("!", 5000)
			case "after":
				fmt.Fprintf(s, "{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{}}\n", req.ID)
				if err := <-result; err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				cancel()
				if err := <-result; !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			}
			_ = json.NewEncoder(s).Encode(frame)
			if err := <-finished; !errors.Is(err, errProtocol) {
				t.Fatal(err)
			}
		})
	}
}
