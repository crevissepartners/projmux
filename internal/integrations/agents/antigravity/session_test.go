package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

const testConversation = "00000000-0000-4000-8000-000000000001"

func TestACPOpen(t *testing.T) {
	const model = `{"id":"model","type":"select","currentValue":"m2","options":[{"group":"g","options":[{"value":"m1"},{"value":"m2"}]}]}`
	const effort = `{"id":"thought_level","type":"select","currentValue":"%s","options":[{"value":"lo","name":"Low"},{"value":"ex","name":"Extra"}]}`
	for _, load := range []bool{false, true} {
		t.Run(fmt.Sprintf("load=%t", load), func(t *testing.T) {
			cfg := SessionConfig{Directory: t.TempDir(), Model: "m2", Effort: "xhigh", Instructions: "private instructions"}
			if load {
				cfg.LoadID = testConversation
			}
			c, s, read := fakeACP(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			go c.Run(func(ACPEvent) error { return errProtocol })
			type outcome struct {
				session Session
				err     error
			}
			done := make(chan outcome, 1)
			go func() { session, err := c.Open(ctx, cfg); done <- outcome{session, err} }()
			exchange := func(method string, expected map[string]any, result string) {
				t.Helper()
				f := read()
				params, _ := json.Marshal(expected)
				if f.Method != method || string(f.Params) != string(params) {
					t.Fatalf("%s: %s %s", method, f.Method, f.Params)
				}
				fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", f.ID, result)
			}
			exchange("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": struct{}{}}, `{"protocolVersion":1,"agentCapabilities":{"loadSession":true,"promptCapabilities":{"image":true}},"authMethods":[{"id":"oauth-personal"}]}`)
			params := map[string]any{"cwd": cfg.Directory, "mcpServers": []any{}}
			method := "session/new"
			id := `"sessionId":"` + testConversation + `",`
			if load {
				method = "session/load"
				params["sessionId"] = testConversation
				id = ""
			}
			exchange(method, params, `{`+id+`"configOptions":[{"id":"model","type":"select","currentValue":"m1","options":[{"value":"m1"},{"value":"m2"}]}]}`)
			for _, change := range []struct{ id, value, current string }{{"model", "m2", "lo"}, {"thought_level", "ex", "ex"}} {
				exchange("session/set_config_option", map[string]any{"sessionId": testConversation, "configId": change.id, "value": change.value}, `{"configOptions":[`+model+","+fmt.Sprintf(effort, change.current)+`]}`)
			}
			got := <-done
			session := got.session
			if got.err != nil || session.ID != testConversation || !session.Server.Capabilities.Prompt.Image || len(session.Server.AuthMethods) != 1 || session.Server.AuthMethods[0].ID != "oauth-personal" {
				t.Fatalf("open: %v", got.err)
			}
			if session.PromptText("task", true) != "private instructions\n\ntask" || session.PromptText("next", false) != "next" {
				t.Fatal("instructions must only prefix the first input")
			}
		})
	}
}

func TestACPOpenRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, loadID, reply string
		want                error
	}{
		{"unsupported load", testConversation, "", ErrLoadUnsupported},
		{"missing ID", "", "{}", ErrInvalidResumeID},
		{"wrong session", testConversation, `{"sessionId":"00000000-0000-4000-8000-000000000002"}`, errProtocol},
		{"unknown model", "", `{"sessionId":"` + testConversation + `"}`, ErrOptionUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, s, read := fakeACP(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			go c.Run(func(ACPEvent) error { return errProtocol })
			done := make(chan error, 1)
			cfg := SessionConfig{Directory: t.TempDir(), LoadID: tc.loadID, Model: "missing"}
			go func() { _, err := c.Open(ctx, cfg); done <- err }()
			fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":%t}}}`+"\n", read().ID, tc.reply != "")
			if tc.reply != "" {
				fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", read().ID, tc.reply)
			}
			if err := <-done; !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestACPRelativeDirectory(t *testing.T) {
	c, _, _ := fakeACP(t)
	if _, err := c.Open(t.Context(), SessionConfig{Directory: "."}); !errors.Is(err, errProtocol) {
		t.Fatal(err)
	}
}

func TestACPUnconfirmedOptions(t *testing.T) {
	const before = `{"id":"model","type":"select","currentValue":"m1","options":[{"value":"m1"},{"value":"m2"}]}`
	const after = `{"id":"model","type":"select","currentValue":"m2","options":[{"value":"m1"},{"value":"m2"}]}`
	const low = `{"id":"thought_level","type":"select","currentValue":"low","options":[{"value":"low"},{"value":"high"}]}`
	const high = `{"id":"thought_level","type":"select","currentValue":"high","options":[{"value":"low"},{"value":"high"}]}`
	for _, tc := range []struct {
		name, effort string
		updates      []string
	}{
		{"ignored model", "", []string{before}},
		{"missing effort", "high", []string{after}},
		{"reverted model", "high", []string{after + "," + low, before + "," + high}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, s, read := fakeACP(t)
			go c.Run(func(ACPEvent) error { return errProtocol })
			cfg := SessionConfig{Directory: t.TempDir(), Model: "m2", Effort: tc.effort}
			done := make(chan error, 1)
			go func() { _, err := c.Open(t.Context(), cfg); done <- err }()
			fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1}}`+"\n", read().ID)
			fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"%s","configOptions":[%s]}}`+"\n", read().ID, testConversation, before)
			for _, update := range tc.updates {
				f := read()
				if f.Method != "session/set_config_option" {
					t.Fatal(f.Method)
				}
				fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,"result":{"configOptions":[%s]}}`+"\n", f.ID, update)
			}
			if err := <-done; !errors.Is(err, ErrOptionUnavailable) {
				t.Fatal(err)
			}
		})
	}
}
