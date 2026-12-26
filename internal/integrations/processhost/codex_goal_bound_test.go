package processhost

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"
)

// A goal reply behind a full or nearly full notification backlog neither drops
// the connection nor is lost: the turn that ends behind it is continued.
func TestCodexGoalReplyAtTheNotificationBound(t *testing.T) {
	events := DefaultLimits().Events
	for _, queued := range []int{events - 1, events} {
		t.Run(fmt.Sprint(queued), func(t *testing.T) {
			p := &Handle{state: "ready", session: "thread", turn: "turn-1", host: &Host{limits: DefaultLimits()}}
			c := CodexConfig{}.newAdapter(p).(*codexAdapter)
			client, server := net.Pipe()
			c.attach(client)
			t.Cleanup(func() {
				_ = c.client.Close()
				_ = server.Close()
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			registered, sent := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(sent)
				line, err := bufio.NewReader(server).ReadBytes('\n')
				var request struct{ ID int64 }
				if err != nil || json.Unmarshal(line, &request) != nil {
					return
				}
				for range queued {
					fmt.Fprintln(server, `{"method":"thread/tokenUsage/updated","params":{"threadId":"thread"}}`)
				}
				fmt.Fprintf(server, "{\"id\":%d,\"result\":{\"goal\":{\"objective\":\"o\",\"status\":\"active\"}}}\n", request.ID)
				// A full backlog has no room for the turn end until it is drained.
				if queued == events {
					<-registered
				}
				fmt.Fprintln(server, `{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"turn-1","status":"completed"}}}`)
			}()
			go func() {
				defer close(registered)
				c.registerGoalLocked(ctx, "thread", "/goal o")
			}()
			// Below the bound the turn end is already queued when the reader
			// gets to the notifications.
			if queued < events {
				select {
				case <-sent:
					time.Sleep(50 * time.Millisecond)
				case <-ctx.Done():
					t.Fatal("the server did not finish writing")
				}
			}
			// The test stands in for the reader.
			select {
			case fence := <-c.notificationFence:
				closed, err := c.drainNotifications()
				close(fence)
				if err != nil || closed {
					t.Fatalf("drain: closed %t, %v", closed, err)
				}
			case <-ctx.Done():
				t.Fatal("registration did not flush")
			}
			<-registered
			result := func() *Event {
				p.mu.Lock()
				defer p.mu.Unlock()
				for _, event := range p.critical {
					if event.Kind == "turn-result" {
						return &event
					}
				}
				return nil
			}
			for result() == nil {
				select {
				case n, ok := <-c.client.Notifications():
					if !ok {
						t.Fatal("connection lost")
					}
					if err := c.consume(n); err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal("no turn result")
				}
			}
			if !result().GoalContinues {
				t.Fatal("the turn behind the goal reply is not continued")
			}
			// Nothing of the request stays once its reply is applied.
			p.mu.Lock()
			defer p.mu.Unlock()
			if c.goalAwaited != (codexGoalReply{}) {
				t.Fatalf("still awaiting: %+v", c.goalAwaited)
			}
		})
	}
}
