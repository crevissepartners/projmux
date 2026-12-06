package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/operatorrequest"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
	"github.com/crevissepartners/projmux/internal/services/operatorrequests"
)

type operatorFixture struct {
	cmd      *agentCommand
	store    *operatorrequest.Store
	agentUID string
	// trace records every use of the peer message store; a queued operator
	// request must leave it empty.
	trace *[]string
	clock *operatorClock
}

type operatorClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *operatorClock) read() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *operatorClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newOperatorFixture(t *testing.T) *operatorFixture {
	t.Helper()
	h := newSessionRefHarness(t, aiModeClaude)
	active := insideTmux(h.paneUID, "")
	clock := &operatorClock{now: sessionRefObservedAt.Add(time.Minute)}
	var trace []string
	store := operatorrequest.NewStore(t.TempDir()).WithClock(clock.read)
	cmd := &agentCommand{
		activeTarget:     active.lookup,
		messagePaths:     agentMessagePaths{loadRegistry: func() (coremetadata.Registry, error) { return h.registry.Clone(), nil }},
		messageStore:     &traceMessageStore{trace: &trace, base: nil},
		messageRoute:     &traceMessageRouteResolver{trace: &trace},
		messageNow:       clock.read,
		messageSleep:     func(_ context.Context, d time.Duration) error { clock.advance(d); return nil },
		operatorRequests: store,
		operatorGuard:    func() error { return nil },
	}
	return &operatorFixture{cmd: cmd, store: store, agentUID: h.agentUID, trace: &trace, clock: clock}
}

func (f *operatorFixture) service(t *testing.T, send func(context.Context, agentmessages.OperatorSendRequest) (agentmessages.Result, error)) operatorrequests.Service {
	t.Helper()
	service, err := f.cmd.operatorRequestService()
	if err != nil {
		t.Fatal(err)
	}
	service.Send = send
	return service
}

func operatorDelivered(ref string) agentmessages.Result {
	origin, _ := coremessage.OperatorOrigin(operatorrequests.Client)
	return agentmessages.Result{ContentBytes: 99, Receipt: agentmessages.Receipt{Version: coremessage.Version, MessageRef: ref,
		ConversationRef: "conversation-1", Origin: origin,
		Delivery: coremessage.Delivery{MessageRef: ref, ConversationRef: "conversation-1", State: coremessage.StateDelivered}}}
}

func TestOperatorSendQueuesARequestAndSendsNothing(t *testing.T) {
	f := newOperatorFixture(t)
	stdout, _, err := runRoute(t, f.cmd, "message", "send", "uid:"+f.agentUID, "--operator", "--ttl", "5m", "--", "please look at this")
	if err != nil {
		t.Fatal(err)
	}
	records, err := f.store.List()
	if err != nil || len(records) != 1 {
		t.Fatalf("records = %+v %v", records, err)
	}
	record := records[0]
	want := record.ID + "\tpending\tapproval required in an approving client; nothing is sent before then\texpires=" +
		f.clock.read().Add(5*time.Minute).Format(time.RFC3339) + "\n"
	if stdout != want {
		t.Fatalf("stdout = %q, want %q", stdout, want)
	}
	if record.Target != f.agentUID || record.Payload != "please look at this" || record.TTL != 5*time.Minute ||
		record.BodySHA256 != operatorrequest.BodyDigest("please look at this") || record.Requester.PID != os.Getpid() {
		t.Fatalf("record = %+v", record)
	}
	if len(*f.trace) != 0 {
		t.Fatalf("queuing used the peer message path: %v", *f.trace)
	}
}

func TestOperatorSendFlagRulesAreUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"source":        {"message", "send", "uid:a", "--operator", "--source", "uid:b", "--", "hi"},
		"empty source":  {"message", "send", "uid:a", "--operator", "--source=", "--", "hi"},
		"empty reply":   {"message", "send", "uid:a", "--operator", "--reply-to=", "--", "hi"},
		"empty ref":     {"message", "send", "uid:a", "--operator", "--message-ref=", "--", "hi"},
		"zero wait":     {"message", "send", "uid:a", "--wait=0", "--", "hi"},
		"zero wait ttl": {"message", "send", "uid:a", "--wait=0s", "--ttl", "1m", "--", "hi"},
		"reply-to":      {"message", "send", "uid:a", "--operator", "--reply-to", "message-1", "--", "hi"},
		"message-ref":   {"message", "send", "uid:a", "--operator", "--message-ref", "message-1", "--", "hi"},
		"wait alone":    {"message", "send", "uid:a", "--wait", "1s", "--", "hi"},
		"negative wait": {"message", "send", "uid:a", "--operator", "--wait", "-1s", "--", "hi"},
		"ttl too long":  {"message", "send", "uid:a", "--operator", "--ttl", "25h", "--", "hi"},
		"empty text":    {"message", "send", "uid:a", "--operator", "--", " "},
	} {
		t.Run(name, func(t *testing.T) {
			f := newOperatorFixture(t)
			_, _, err := runRoute(t, f.cmd, args...)
			var usage *UsageError
			if !errors.As(err, &usage) {
				t.Fatalf("err = %v, want a usage error", err)
			}
			if records, _ := f.store.List(); len(records) != 0 {
				t.Fatalf("a refused call stored %d requests", len(records))
			}
			if len(*f.trace) != 0 {
				t.Fatalf("a refused call reached the peer message path: %v", *f.trace)
			}
		})
	}
}

func TestOperatorSendRefusalsQueueNothing(t *testing.T) {
	t.Run("caller under an Agent", func(t *testing.T) {
		f := newOperatorFixture(t)
		f.cmd.operatorGuard = func() error { return operatorrequests.ErrCallerInAgentLineage }
		_, _, err := runRoute(t, f.cmd, "message", "send", "uid:"+f.agentUID, "--operator", "--", "hi")
		if !errors.Is(err, operatorrequests.ErrCallerInAgentLineage) {
			t.Fatalf("err = %v", err)
		}
		if records, _ := f.store.List(); len(records) != 0 {
			t.Fatalf("stored %d requests", len(records))
		}
	})
	t.Run("caller lineage unreadable", func(t *testing.T) {
		f := newOperatorFixture(t)
		f.cmd.operatorGuard = func() error { return operatorrequests.ErrCallerUnobservable }
		if _, _, err := runRoute(t, f.cmd, "message", "send", "uid:"+f.agentUID, "--operator", "--", "hi"); !errors.Is(err, operatorrequests.ErrCallerUnobservable) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("unknown target", func(t *testing.T) {
		f := newOperatorFixture(t)
		if _, _, err := runRoute(t, f.cmd, "message", "send", "uid:agent-nobody", "--operator", "--", "hi"); err == nil {
			t.Fatal("an unknown target queued a request")
		}
		if records, _ := f.store.List(); len(records) != 0 {
			t.Fatalf("stored %d requests", len(records))
		}
	})
	t.Run("store unavailable", func(t *testing.T) {
		f := newOperatorFixture(t)
		f.cmd.operatorRequests = nil
		if _, _, err := runRoute(t, f.cmd, "message", "send", "uid:"+f.agentUID, "--operator", "--", "hi"); !errors.Is(err, operatorrequest.ErrUnavailable) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestOperatorSendWaitReadsTheRequestToItsEnd(t *testing.T) {
	t.Run("unapproved request expires with a nonzero exit", func(t *testing.T) {
		f := newOperatorFixture(t)
		stdout, _, err := runRoute(t, f.cmd, "message", "send", "uid:"+f.agentUID, "--operator", "--ttl", "10s", "--wait", "1m", "--", "hi")
		if err == nil {
			t.Fatal("an expired request exited zero")
		}
		records, _ := f.store.List()
		want := records[0].ID + "\texpired\texpired before any approval; nothing was sent\n"
		if len(records) != 1 || stdout != want {
			t.Fatalf("stdout = %q, want %q", stdout, want)
		}
		if len(*f.trace) != 0 {
			t.Fatalf("an expired request used the peer message path: %v", *f.trace)
		}
	})
	t.Run("wait ends before any approval", func(t *testing.T) {
		f := newOperatorFixture(t)
		stdout, _, err := runRoute(t, f.cmd, "message", "send", "uid:"+f.agentUID, "--operator", "--wait", "1s", "--", "hi")
		if err == nil || !strings.Contains(stdout, "\tpending\t") {
			t.Fatalf("stdout = %q err = %v; want a pending line and a nonzero exit", stdout, err)
		}
	})
	t.Run("approved request prints the stored receipt like a peer send", func(t *testing.T) {
		f := newOperatorFixture(t)
		var approveErr error
		f.cmd.messageSleep = func(_ context.Context, d time.Duration) error {
			if records, _ := f.store.List(); len(records) == 1 && records[0].State == operatorrequest.StatePending {
				_, approveErr = f.service(t, func(context.Context, agentmessages.OperatorSendRequest) (agentmessages.Result, error) {
					return operatorDelivered("message-1"), nil
				}).Approve(context.Background(), records[0].ID, records[0].BodySHA256)
			}
			f.clock.advance(d)
			return nil
		}
		stdout, _, err := runRoute(t, f.cmd, "message", "send", "uid:"+f.agentUID, "--operator", "--wait", "1m", "--", "hi")
		if err != nil || approveErr != nil {
			t.Fatalf("send err = %v, approve err = %v", err, approveErr)
		}
		var peer strings.Builder
		receipt := operatorDelivered("message-1")
		if err := writeAgentMessageReceiptText(&peer, receipt.Receipt, receipt.ContentBytes); err != nil {
			t.Fatal(err)
		}
		if stdout != peer.String() || !strings.Contains(stdout, "source=operator (cli-approved)") {
			t.Fatalf("stdout = %q, want the peer receipt line %q", stdout, peer.String())
		}
	})
	t.Run("wait ends while delivering and the one approval then succeeds", func(t *testing.T) {
		f := newOperatorFixture(t)
		var claimed operatorrequest.Record
		f.cmd.messageSleep = func(_ context.Context, d time.Duration) error {
			if records, _ := f.store.List(); claimed.ID == "" && len(records) == 1 && records[0].State == operatorrequest.StatePending {
				claimed, _ = f.store.Claim(records[0].ID, records[0].BodySHA256)
			}
			f.clock.advance(d)
			return nil
		}
		stdout, _, err := runRoute(t, f.cmd, "message", "send", "uid:"+f.agentUID, "--operator", "--wait", "1s", "--", "hi")
		if err == nil || !strings.Contains(stdout, "\tdelivering\tapproved, but the delivery result is unconfirmed") ||
			!strings.Contains(err.Error(), "unconfirmed") || strings.Contains(err.Error(), "not delivered") {
			t.Fatalf("stdout = %q err = %v", stdout, err)
		}
		receipt, _ := json.Marshal(operatorDelivered("message-1").Receipt)
		done, err := f.store.Finish(claimed.ID, operatorrequest.StateDelivered, receipt, 99, "")
		if err != nil || done.State != operatorrequest.StateDelivered {
			t.Fatalf("the original approval could not finish after the wait ended: %+v %v", done, err)
		}
	})
	t.Run("failed approval prints its failure with a nonzero exit", func(t *testing.T) {
		f := newOperatorFixture(t)
		f.cmd.messageSleep = func(_ context.Context, d time.Duration) error {
			if records, _ := f.store.List(); len(records) == 1 && records[0].State == operatorrequest.StatePending {
				_, _ = f.service(t, func(context.Context, agentmessages.OperatorSendRequest) (agentmessages.Result, error) {
					return agentmessages.Result{}, errors.New("target is not a Claude Agent")
				}).Approve(context.Background(), records[0].ID, records[0].BodySHA256)
			}
			f.clock.advance(d)
			return nil
		}
		stdout, _, err := runRoute(t, f.cmd, "message", "send", "uid:"+f.agentUID, "--operator", "--wait", "1m", "--", "hi")
		if err == nil || !strings.Contains(stdout, "\tfailed\ttarget is not a Claude Agent\n") {
			t.Fatalf("stdout = %q err = %v", stdout, err)
		}
	})
}

// The request path of the CLI is only a queue: the service it builds has no
// send, and no file of the command carries an approval call.
func TestCLIHasNoApprovalPath(t *testing.T) {
	f := newOperatorFixture(t)
	service, err := f.cmd.operatorRequestService()
	if err != nil {
		t.Fatal(err)
	}
	if service.Send != nil {
		t.Fatal("the CLI's request service can send")
	}
	record, err := service.Create(context.Background(), operatorrequests.CreateRequest{Target: "uid:" + f.agentUID, Payload: "hi", TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Approve(context.Background(), record.ID, record.BodySHA256); !errors.Is(err, operatorrequest.ErrUnavailable) {
		t.Fatalf("Approve through the CLI's service = %v, want ErrUnavailable", err)
	}
	if got, _ := f.store.Get(record.ID); got.State != operatorrequest.StatePending {
		t.Fatalf("state = %s, want pending", got.State)
	}
	source, err := os.ReadFile("agent_message_operator.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range []string{".Approve(", ".Claim(", ".Finish("} {
		if strings.Contains(string(source), call) {
			t.Errorf("the CLI's request path calls %s", call)
		}
	}
}
