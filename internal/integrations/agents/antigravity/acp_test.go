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
	go func() { first <- c.Initialize(ctx) }()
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
		go func() { pending <- c.Initialize(ctx) }()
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
