package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

func fakeACP(t *testing.T) (*ACP, net.Conn, func() acpFrame) {
	t.Helper()
	client, server := net.Pipe()
	t.Cleanup(func() { server.Close(); client.Close() })
	if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := server.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(server)
	return NewACP(client, 4096), server, func() acpFrame {
		t.Helper()
		var f acpFrame
		if err := decoder.Decode(&f); err != nil {
			t.Fatal(err)
		}
		if f.Version != "2.0" {
			t.Fatal(f)
		}
		return f
	}
}

func TestACPStrayReply(t *testing.T) {
	for _, skip := range []bool{true, false} {
		c, s, _ := fakeACP(t)
		c.StrayReplies = skip
		done := make(chan error, 1)
		go func() { done <- c.Run(func(ACPEvent) error { return errors.New("event") }) }()
		if _, err := io.WriteString(s, `{"jsonrpc":"2.0","id":"skills-reload","result":{}}`+"\n"); err != nil {
			t.Fatal(err)
		}
		if skip {
			if _, err := io.WriteString(s, `{"jsonrpc":"2.0","method":"next"}`+"\n"); err != nil {
				t.Fatal(err)
			}
		}
		if err := <-done; errors.Is(err, errProtocol) == skip {
			t.Errorf("skip %t: %v", skip, err)
		}
	}
}

func TestACPInterleaved(t *testing.T) {
	c, s, read := fakeACP(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	var updates int
	go func() {
		finished <- c.Run(func(e ACPEvent) error {
			switch e.Method {
			case "session/update":
				updates++
				return nil
			case "session/request_permission":
				return c.Reply(ctx, e.ID, map[string]any{"outcome": map[string]string{"outcome": "cancelled"}})
			}
			return errProtocol
		})
	}()
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { _, err := c.Initialize(ctx, ClientCapabilities{}); first <- err }()
	init := read()
	var params struct {
		Version int `json:"protocolVersion"`
	}
	if init.Method != "initialize" || json.Unmarshal(init.Params, &params) != nil || params.Version != 1 {
		t.Fatal(init)
	}
	fmt.Fprintf(s, "{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"protocolVersion\":1}}\n", init.ID)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	go func() { first <- c.Call(ctx, "session/prompt", struct{}{}, nil) }()
	a := read()
	fmt.Fprintln(s, `{"jsonrpc":"2.0","method":"session/update","params":{}}`)
	fmt.Fprintln(s, `{"jsonrpc":"2.0","id":"p","method":"session/request_permission","params":{}}`)
	if reply := read(); string(reply.ID) != `"p"` || string(reply.Result) != `{"outcome":{"outcome":"cancelled"}}` {
		t.Fatal(reply)
	}
	go func() { second <- c.Call(ctx, "session/prompt", struct{}{}, nil) }()
	b := read()
	fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32000,"message":"secret"}}`+"\n", b.ID)
	if err := <-second; err == nil || err.Error() != "agy ACP error -32000" {
		t.Fatal(err)
	}
	fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,"result":{}}`+"\n", a.ID)
	s.Close()
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-finished; !errors.Is(err, io.EOF) || updates != 1 {
		t.Fatal(err, updates)
	}
}

func TestACPDisconnect(t *testing.T) {
	for _, frame := range []string{"", "bad", "{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{},\"error\":{\"code\":1}}"} {
		c, s, read := fakeACP(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		done := make(chan error, 1)
		go func() { done <- c.Run(func(ACPEvent) error { return errProtocol }) }()
		pending := make(chan error, 1)
		go func() { _, err := c.Initialize(ctx, ClientCapabilities{}); pending <- err }()
		read()
		if frame != "" {
			fmt.Fprintln(s, frame)
		}
		s.Close()
		if err := <-pending; !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(err)
		}
		if err := <-done; err == nil {
			t.Fatal("expected EOF or protocol failure")
		}
		cancel()
	}
}

func TestACPCancelAndUnknown(t *testing.T) {
	c, s, read := fakeACP(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- c.Run(func(e ACPEvent) error { return c.RejectUnknown(ctx, e.ID) }) }()
	fmt.Fprintln(s, `{"jsonrpc":"2.0","method":"unknown"}`)
	fmt.Fprintln(s, `{"jsonrpc":"2.0","method":"unknown","id":"abc"}`)
	var response struct {
		Version string `json:"jsonrpc"`
		ID      string
		Error   struct {
			Code    int
			Message string
		}
		Result json.RawMessage
	}
	if err := json.NewDecoder(s).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.Version != "2.0" || response.ID != "abc" || response.Error.Code != -32601 || response.Error.Message != "Method not found" || response.Result != nil {
		t.Fatal(response)
	}
	sent := make(chan error, 1)
	go func() { sent <- c.Notify(ctx, "session/cancel", map[string]string{"sessionId": "s"}) }()
	if f := read(); f.Method != "session/cancel" || f.ID != nil || string(f.Params) != `{"sessionId":"s"}` {
		t.Fatal(f)
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err := <-finished; !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
}
