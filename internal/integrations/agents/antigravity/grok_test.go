package antigravity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const grokOptions = `{"id":"model","type":"select","currentValue":"a","options":[{"value":"a"},{"value":"b"}]},{"id":"reasoning_effort","type":"select","currentValue":"%s","options":[{"value":"xhigh","name":"Extra High"},{"value":"low","name":"Low"}]}`

func TestGrokOpen(t *testing.T) {
	for _, tc := range []struct {
		name, loadID, effort, reply string
		want                        error
		text                        string
	}{
		{name: "new", effort: "xhigh"},
		{name: "load", loadID: testConversation, effort: "xhigh"},
		{name: "signed out", reply: `"error":{"code":-32000,"message":"Authentication required"}`, want: ErrGrokNotSignedIn, text: "grok login"},
		{name: "provider error", reply: `"error":{"code":-32603,"message":"private detail"}`, text: "grok refused the session"},
		{name: "invalid id", reply: `"result":{"sessionId":"invalid"}`, want: ErrInvalidResumeID, text: "invalid grok"},
		{name: "unoffered effort", effort: "max", want: ErrOptionUnavailable, text: `effort "max"; choose one of: xhigh, low`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, s, read := fakeACP(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			go c.Run(func(ACPEvent) error { return errProtocol })
			type outcome struct {
				session Session
				err     error
			}
			done := make(chan outcome, 1)
			go func() {
				session, err := c.Open(ctx, SessionConfig{Grok: true, Directory: t.TempDir(), LoadID: tc.loadID, Effort: tc.effort, Instructions: "rules text"})
				done <- outcome{session, err}
			}()
			fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true}}}`+"\n", read().ID)
			f := read()
			if sent := strings.Contains(string(f.Params), `"_meta":{"rules":"rules text"}`); sent != (tc.loadID == "") {
				t.Errorf("%s rules sent = %t", f.Method, sent)
			}
			if tc.reply != "" {
				fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,%s}`+"\n", f.ID, tc.reply)
			} else {
				fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"%s","configOptions":[%s]}}`+"\n", f.ID, testConversation, fmt.Sprintf(grokOptions, "low"))
			}
			if tc.text == "" {
				f = read()
				if f.Method != "session/set_config_option" || !strings.Contains(string(f.Params), `"configId":"reasoning_effort"`) || !strings.Contains(string(f.Params), `"value":"xhigh"`) {
					t.Errorf("%s %s", f.Method, f.Params)
				}
				fmt.Fprintf(s, `{"jsonrpc":"2.0","id":%s,"result":{"configOptions":[%s]}}`+"\n", f.ID, fmt.Sprintf(grokOptions, "xhigh"))
			}
			got := <-done
			if tc.text != "" {
				if got.err == nil || !strings.Contains(got.err.Error(), tc.text) || strings.Contains(got.err.Error(), "private") || strings.Contains(got.err.Error(), "agy") || (tc.want != nil && !errors.Is(got.err, tc.want)) {
					t.Fatalf("err = %v", got.err)
				}
				return
			}
			// A new session holds the rules; a loaded one needs them in its input.
			want := "task"
			if tc.loadID != "" {
				want = "rules text\n\ntask"
			}
			if got.err != nil || got.session.PromptText("task", true) != want {
				t.Fatalf("session = %+v, %v", got.session, got.err)
			}
		})
	}
}
