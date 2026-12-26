package codexappserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"testing"
	"time"
)

// goalPeer answers the nth request with what frames returns for its id, in
// that order on the wire.
func goalPeer(t *testing.T, limit int, frames func(n int, id int64) []string) *Client {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	client := NewProcessClient(clientConn, limit)
	t.Cleanup(func() {
		_ = client.Close()
		_ = serverConn.Close()
	})
	go func() {
		reader := bufio.NewReader(serverConn)
		for n := 1; ; n++ {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return
			}
			var request struct {
				ID int64 `json:"id"`
			}
			if json.Unmarshal(line, &request) != nil {
				return
			}
			for _, frame := range frames(n, request.ID) {
				if _, err := serverConn.Write([]byte(frame + "\n")); err != nil {
					return
				}
			}
		}
	}()
	return client
}

func goalNote(method string) string {
	return fmt.Sprintf(`{"method":%q,"params":{}}`, method)
}

func goalReply(id int64) string {
	return fmt.Sprintf(`{"id":%d,"result":{"goal":{"objective":"o","status":"active"}}}`, id)
}

// notificationsUntil reads up to and including the one named last, naming a
// carried reply by its mark ahead of its carrier.
func notificationsUntil(t *testing.T, client *Client, last string) []string {
	t.Helper()
	var seen []string
	for {
		select {
		case n, ok := <-client.Notifications():
			if !ok {
				t.Fatalf("stream closed after %q", seen)
			}
			if n.Reply != nil {
				var reply struct {
					Goal ThreadGoal `json:"goal"`
				}
				if json.Unmarshal(n.Reply.Result, &reply) != nil || reply.Goal.Status != GoalStatusActive {
					t.Fatalf("marked reply: %s", n.Reply.Result)
				}
				// The reply reached the wire ahead of the message carrying it.
				seen = append(seen, fmt.Sprintf("mark-%d", n.Reply.Mark))
			}
			seen = append(seen, n.Method)
			if n.Method == last {
				return seen
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %q after %q", last, seen)
		}
	}
}

func TestMarkedReplyKeepsItsWirePosition(t *testing.T) {
	marked := []string{"before", "mark-7", "after"}
	unmarked := []string{"before", "after"}
	refusal := func(id int64) string {
		return fmt.Sprintf(`{"id":%d,"error":{"code":-32600,"message":"refused"}}`, id)
	}
	for _, tc := range []struct {
		name  string
		reply func(int64) string
		call  func(context.Context, *Client) error
		want  []string
	}{
		{"marked set", goalReply, func(ctx context.Context, c *Client) error {
			_, err := c.SetUserThreadGoal(ctx, "thread", "o", 7)
			return err
		}, marked},
		{"marked get", goalReply, func(ctx context.Context, c *Client) error {
			_, err := c.ConfirmThreadGoal(ctx, "thread", 7)
			return err
		}, marked},
		{"unmarked set", goalReply, func(ctx context.Context, c *Client) error {
			_, err := c.SetUserThreadGoal(ctx, "thread", "o", 0)
			return err
		}, unmarked},
		{"plain get", goalReply, func(ctx context.Context, c *Client) error {
			_, err := c.ThreadGoal(ctx, "thread")
			return err
		}, unmarked},
		{"pause", goalReply, func(ctx context.Context, c *Client) error {
			return c.PauseThreadGoal(ctx, "thread")
		}, unmarked},
		{"refused set", refusal, func(ctx context.Context, c *Client) error {
			if _, err := c.SetUserThreadGoal(ctx, "thread", "o", 7); !IsResponseError(err) {
				return fmt.Errorf("refused set: %w", err)
			}
			return nil
		}, unmarked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := goalPeer(t, 8, func(_ int, id int64) []string {
				return []string{goalNote("before"), tc.reply(id), goalNote("after")}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := tc.call(ctx, client); err != nil {
				t.Fatal(err)
			}
			if got := notificationsUntil(t, client, "after"); !slices.Equal(got, tc.want) {
				t.Fatalf("notifications %q, want %q", got, tc.want)
			}
		})
	}
}

// A server request leaves the process as its Notification's JSON.
func TestMarkedReplyStaysOutOfNotificationJSON(t *testing.T) {
	raw, err := json.Marshal(Notification{Method: "m", Params: json.RawMessage(`{}`), RequestID: "1", RawRequestID: json.RawMessage(`1`), Reply: &MarkedReply{Mark: 7}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"Method":"m","Params":{},"RequestID":"1","RawRequestID":1}`; string(raw) != want {
		t.Fatalf("notification JSON %s, want %s", raw, want)
	}
}

func TestCancelledMarkedRequestLeavesNoMark(t *testing.T) {
	read, release := make(chan struct{}), make(chan struct{})
	client := goalPeer(t, 8, func(_ int, id int64) []string {
		close(read)
		<-release
		return []string{goalReply(id), goalNote("after")}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := client.SetUserThreadGoal(ctx, "thread", "o", 7)
		done <- err
	}()
	<-read
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled set: %v", err)
	}
	close(release)
	if got := notificationsUntil(t, client, "after"); !slices.Equal(got, []string{"after"}) {
		t.Fatalf("notifications %q", got)
	}
}

// A marked reply takes no place in the backlog: it fills as it would without
// the mark, on either side of the reply.
func TestMarkedReplyTakesNoBacklogSlot(t *testing.T) {
	const limit = 4
	for _, behind := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(behind), func(t *testing.T) {
			client := goalPeer(t, limit, func(n int, id int64) []string {
				if n > 1 {
					return []string{goalReply(id)}
				}
				frames := slices.Repeat([]string{goalNote("before")}, limit-behind)
				frames = append(frames, goalReply(id))
				return append(frames, slices.Repeat([]string{goalNote("after")}, behind)...)
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := client.SetUserThreadGoal(ctx, "thread", "o", 7); err != nil {
				t.Fatal(err)
			}
			// Its reply is behind every frame above: the connection still answers.
			if _, err := client.ThreadGoal(ctx, "thread"); err != nil {
				t.Fatal(err)
			}
			if n := len(client.Notifications()); n != limit {
				t.Fatalf("%d notifications queued, want %d", n, limit)
			}
			for i := range limit {
				if n := <-client.Notifications(); (n.Reply != nil) != (i == limit-behind) {
					t.Fatalf("notification %d carries %v", i, n.Reply)
				}
			}
		})
	}
}
