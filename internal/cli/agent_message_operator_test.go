package cli

import (
	"strings"
	"testing"
)

// The CLI queues operator requests and has no way to approve one: the
// approval is reached only through the public SDK by a client that confirmed a
// person. This pins the command list and the help text.
func TestAgentMessageHasNoApprovalVerb(t *testing.T) {
	t.Parallel()
	_, route, ok := Resolve([]string{"agent", "message"})
	if !ok {
		t.Fatal("agent message route missing")
	}
	var children []string
	for _, child := range route.Children {
		children = append(children, child.Name)
	}
	if got := strings.Join(children, ","); got != "send,status,qualify" {
		t.Fatalf("agent message children = %s, want send,status,qualify", got)
	}
	for _, word := range []string{"approve", "reject", "operator-request"} {
		for _, spelling := range route.Usage {
			if strings.Contains(spelling, word) {
				t.Errorf("usage %q names %q", spelling, word)
			}
		}
	}
}

func TestAgentMessageSendUsageNamesTheOperatorForm(t *testing.T) {
	t.Parallel()
	const peer = "projmux agent message send <agent-ref> [--source <agent-ref>] [--message-ref <ref>] [--reply-to <ref>] [--ttl <duration>] -- <text>"
	const operator = "projmux agent message send <agent-ref> --operator [--ttl <duration>] [--wait <duration>] -- <text>"
	_, route, ok := Resolve([]string{"agent", "message", "send"})
	if !ok {
		t.Fatal("agent message send route missing")
	}
	if len(route.Usage) != 2 || route.Usage[0] != peer || route.Usage[1] != operator {
		t.Fatalf("usage = %q, want the unchanged peer form first and the operator form second", route.Usage)
	}
}
