package operatorrequests

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	message "github.com/crevissepartners/projmux/internal/core/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/operatorrequest"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
)

var serviceEpoch = time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) read() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// sends counts calls of the fake send and keeps the last request.
type sends struct {
	calls atomic.Int32
	last  agentmessages.OperatorSendRequest
	mu    sync.Mutex
	// result and err are what the fake send returns.
	result agentmessages.Result
	err    error
}

func (s *sends) send(_ context.Context, req agentmessages.OperatorSendRequest) (agentmessages.Result, error) {
	s.calls.Add(1)
	s.mu.Lock()
	s.last = req
	s.mu.Unlock()
	return s.result, s.err
}

func deliveredReceipt(ref string) agentmessages.Result {
	origin, _ := message.OperatorOrigin(Client)
	return agentmessages.Result{ContentBytes: 321, Receipt: agentmessages.Receipt{Version: message.Version, MessageRef: ref,
		ConversationRef: "conversation-1", Origin: origin,
		Delivery: message.Delivery{MessageRef: ref, ConversationRef: "conversation-1", State: message.StateDelivered}}}
}

func newService(t *testing.T) (Service, *clock, *sends) {
	t.Helper()
	c := &clock{now: serviceEpoch}
	fake := &sends{result: deliveredReceipt("message-1")}
	return Service{
		Store:         operatorrequest.NewStore(t.TempDir()).WithClock(c.read),
		Send:          fake.send,
		ResolveTarget: func(_ context.Context, ref string) (string, error) { return "agent-" + ref, nil },
		Guard:         func() error { return nil },
		Now:           c.read,
		Sleep:         func(_ context.Context, d time.Duration) error { c.advance(d); return nil },
	}, c, fake
}

func queue(t *testing.T, s Service, text string) operatorrequest.Record {
	t.Helper()
	record, err := s.Create(context.Background(), CreateRequest{Target: "one", Payload: text, TTL: DefaultTTL})
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func TestCreateQueuesWithoutSending(t *testing.T) {
	t.Parallel()
	s, _, fake := newService(t)
	record := queue(t, s, "hello")
	if record.State != operatorrequest.StatePending || record.Target != "agent-one" || record.Payload != "hello" {
		t.Fatalf("record = %+v", record)
	}
	if fake.calls.Load() != 0 {
		t.Fatal("Create sent a message")
	}
}

func TestCreateRefusalsStoreNothing(t *testing.T) {
	t.Parallel()
	guardErr := ErrCallerInAgentLineage
	for name, test := range map[string]struct {
		edit func(*Service)
		req  CreateRequest
		want error
	}{
		"agent lineage": {edit: func(s *Service) { s.Guard = func() error { return guardErr } }, req: CreateRequest{Target: "one", Payload: "x", TTL: DefaultTTL}, want: guardErr},
		"no guard":      {edit: func(s *Service) { s.Guard = nil }, req: CreateRequest{Target: "one", Payload: "x", TTL: DefaultTTL}, want: ErrCallerUnobservable},
		"target not found": {edit: func(s *Service) {
			s.ResolveTarget = func(context.Context, string) (string, error) { return "", errors.New("no such agent") }
		}, req: CreateRequest{Target: "one", Payload: "x", TTL: DefaultTTL}},
		"empty text":     {req: CreateRequest{Target: "one", Payload: "  ", TTL: DefaultTTL}},
		"ttl zero":       {req: CreateRequest{Target: "one", Payload: "x"}},
		"ttl over a day": {req: CreateRequest{Target: "one", Payload: "x", TTL: message.MaxTTL + time.Second}},
		"text too large": {req: CreateRequest{Target: "one", Payload: string(make([]byte, message.MaxPayloadBytes+1)), TTL: DefaultTTL}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _, fake := newService(t)
			if test.edit != nil {
				test.edit(&s)
			}
			_, err := s.Create(context.Background(), test.req)
			if err == nil || (test.want != nil && !errors.Is(err, test.want)) {
				t.Fatalf("Create = %v, want a refusal (%v)", err, test.want)
			}
			if records, readErr := s.Read(""); readErr != nil || len(records) != 0 || fake.calls.Load() != 0 {
				t.Fatalf("a refusal stored %d records and sent %d (%v)", len(records), fake.calls.Load(), readErr)
			}
		})
	}
}

func TestApproveSendsOnceUnderTheApprovedClient(t *testing.T) {
	t.Parallel()
	s, _, fake := newService(t)
	record := queue(t, s, "hello")
	approved, err := s.Approve(context.Background(), record.ID, record.BodySHA256)
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls.Load() != 1 || fake.last.Client != "cli-approved" || fake.last.Target != "uid:agent-one" ||
		fake.last.Payload != "hello" || fake.last.TTL != DefaultTTL {
		t.Fatalf("send = %d %+v", fake.calls.Load(), fake.last)
	}
	if approved.Record.State != operatorrequest.StateDelivered || approved.Result.Receipt.MessageRef != "message-1" {
		t.Fatalf("approved = %+v", approved)
	}
	stored, ok := ReceiptOf(approved.Record)
	if !ok || stored.MessageRef != "message-1" || approved.Record.ContentBytes != 321 || stored.Origin.Client != Client {
		t.Fatalf("stored receipt = %+v ok=%v bytes=%d", stored, ok, approved.Record.ContentBytes)
	}
}

func TestClosedFailuresSendNothing(t *testing.T) {
	t.Parallel()
	t.Run("late approval", func(t *testing.T) {
		t.Parallel()
		s, c, fake := newService(t)
		record := queue(t, s, "hello")
		c.advance(DefaultTTL)
		if _, err := s.Approve(context.Background(), record.ID, record.BodySHA256); !errors.Is(err, operatorrequest.ErrExpired) {
			t.Fatalf("Approve = %v, want ErrExpired", err)
		}
		if fake.calls.Load() != 0 {
			t.Fatal("a late approval sent")
		}
	})
	t.Run("digest of another body", func(t *testing.T) {
		t.Parallel()
		s, _, fake := newService(t)
		record := queue(t, s, "hello")
		if _, err := s.Approve(context.Background(), record.ID, operatorrequest.BodyDigest("hello!")); !errors.Is(err, operatorrequest.ErrBodyMismatch) {
			t.Fatalf("Approve = %v, want ErrBodyMismatch", err)
		}
		if fake.calls.Load() != 0 {
			t.Fatal("a mismatched body sent")
		}
	})
	t.Run("second approval", func(t *testing.T) {
		t.Parallel()
		s, _, fake := newService(t)
		record := queue(t, s, "hello")
		if _, err := s.Approve(context.Background(), record.ID, record.BodySHA256); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Approve(context.Background(), record.ID, record.BodySHA256); !errors.Is(err, operatorrequest.ErrNotPending) {
			t.Fatalf("second Approve = %v, want ErrNotPending", err)
		}
		if fake.calls.Load() != 1 {
			t.Fatalf("sent %d times, want 1", fake.calls.Load())
		}
	})
	t.Run("unknown request", func(t *testing.T) {
		t.Parallel()
		s, _, fake := newService(t)
		if _, err := s.Approve(context.Background(), "operator-request-none", "x"); !errors.Is(err, operatorrequest.ErrNotFound) || fake.calls.Load() != 0 {
			t.Fatalf("Approve = %v, sent %d", err, fake.calls.Load())
		}
	})
	t.Run("no send wired", func(t *testing.T) {
		t.Parallel()
		s, _, _ := newService(t)
		record := queue(t, s, "hello")
		s.Send = nil
		if _, err := s.Approve(context.Background(), record.ID, record.BodySHA256); !errors.Is(err, operatorrequest.ErrUnavailable) {
			t.Fatalf("Approve = %v, want ErrUnavailable", err)
		}
		if got, _ := s.Read(record.ID); got[0].State != operatorrequest.StatePending {
			t.Fatalf("state = %s, want pending", got[0].State)
		}
	})
	t.Run("store unreadable", func(t *testing.T) {
		t.Parallel()
		s, _, fake := newService(t)
		record := queue(t, s, "hello")
		s.Store = operatorrequest.NewStoreAt(s.Store.Path() + "/not-a-directory/requests.json")
		if _, err := s.Approve(context.Background(), record.ID, record.BodySHA256); err == nil || fake.calls.Load() != 0 {
			t.Fatalf("Approve = %v, sent %d", err, fake.calls.Load())
		}
	})
}

func TestFailedSendIsRecordedAndNeverResent(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		result agentmessages.Result
		want   string
	}{
		"target gone or not Claude": {want: "target is not a Claude Agent"},
		"accepted then undelivered": {result: func() agentmessages.Result {
			r := deliveredReceipt("message-9")
			r.Receipt.Delivery.State, r.Receipt.Delivery.Reason = message.StateFailed, "provider refused"
			return r
		}(), want: "provider refused"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _, fake := newService(t)
			fake.err, fake.result = errors.New(test.want), test.result
			record := queue(t, s, "hello")
			approved, err := s.Approve(context.Background(), record.ID, record.BodySHA256)
			if err == nil || approved.Record.State != operatorrequest.StateFailed || approved.Record.Failure != test.want {
				t.Fatalf("Approve = %+v %v", approved, err)
			}
			if _, err := s.Approve(context.Background(), record.ID, record.BodySHA256); !errors.Is(err, operatorrequest.ErrNotPending) {
				t.Fatalf("approval after a failure = %v, want ErrNotPending", err)
			}
			if fake.calls.Load() != 1 {
				t.Fatalf("sent %d times, want 1", fake.calls.Load())
			}
		})
	}
}

func TestSendCutShortLeavesTheRequestDelivering(t *testing.T) {
	t.Parallel()
	s, _, fake := newService(t)
	record := queue(t, s, "hello")
	// The process ends after the claim: only the claim step ran.
	if _, err := s.Store.Claim(record.ID, record.BodySHA256); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(context.Background(), record.ID, record.BodySHA256); !errors.Is(err, operatorrequest.ErrNotPending) {
		t.Fatalf("approval of a delivering request = %v, want ErrNotPending", err)
	}
	if got, _ := s.Read(record.ID); got[0].State != operatorrequest.StateDelivering || fake.calls.Load() != 0 {
		t.Fatalf("state = %s, sent %d", got[0].State, fake.calls.Load())
	}
}

func TestConcurrentApprovalsSendOnce(t *testing.T) {
	t.Parallel()
	s, _, fake := newService(t)
	record := queue(t, s, "hello")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, _ = s.Approve(context.Background(), record.ID, record.BodySHA256)
		})
	}
	wg.Wait()
	if fake.calls.Load() != 1 {
		t.Fatalf("sent %d times, want 1", fake.calls.Load())
	}
}

func TestAwaitReadsUntilTheRequestEnds(t *testing.T) {
	t.Parallel()
	t.Run("unapproved request expires", func(t *testing.T) {
		t.Parallel()
		s, _, _ := newService(t)
		record, err := s.Create(context.Background(), CreateRequest{Target: "one", Payload: "x", TTL: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.Await(context.Background(), record.ID, time.Minute)
		if err != nil || got.State != operatorrequest.StateExpired {
			t.Fatalf("Await = %+v %v", got, err)
		}
	})
	t.Run("wait ends first", func(t *testing.T) {
		t.Parallel()
		s, _, _ := newService(t)
		record := queue(t, s, "x")
		got, err := s.Await(context.Background(), record.ID, 2*time.Second)
		if err != nil || got.State != operatorrequest.StatePending {
			t.Fatalf("Await = %+v %v", got, err)
		}
	})
	t.Run("approval during the wait", func(t *testing.T) {
		t.Parallel()
		s, c, _ := newService(t)
		record := queue(t, s, "x")
		var once sync.Once
		s.Sleep = func(_ context.Context, d time.Duration) error {
			once.Do(func() { _, _ = s.Approve(context.Background(), record.ID, record.BodySHA256) })
			c.advance(d)
			return nil
		}
		got, err := s.Await(context.Background(), record.ID, time.Minute)
		if err != nil || got.State != operatorrequest.StateDelivered {
			t.Fatalf("Await = %+v %v", got, err)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		t.Parallel()
		s, _, _ := newService(t)
		record := queue(t, s, "x")
		ctx, cancel := context.WithCancel(context.Background())
		s.Sleep = func(ctx context.Context, _ time.Duration) error { cancel(); return ctx.Err() }
		if _, err := s.Await(ctx, record.ID, time.Minute); !errors.Is(err, context.Canceled) {
			t.Fatalf("Await = %v, want context.Canceled", err)
		}
	})
	t.Run("unknown request", func(t *testing.T) {
		t.Parallel()
		s, _, _ := newService(t)
		if _, err := s.Await(context.Background(), "operator-request-none", time.Second); !errors.Is(err, operatorrequest.ErrNotFound) {
			t.Fatalf("Await = %v", err)
		}
	})
}

func TestReadNamesOneRequestOrAll(t *testing.T) {
	t.Parallel()
	s, _, _ := newService(t)
	first, second := queue(t, s, "a"), queue(t, s, "b")
	all, err := s.Read("")
	if err != nil || len(all) != 2 || all[0].ID != first.ID || all[1].ID != second.ID {
		t.Fatalf("Read(all) = %+v %v", all, err)
	}
	one, err := s.Read(second.ID)
	if err != nil || len(one) != 1 || one[0].ID != second.ID {
		t.Fatalf("Read(one) = %+v %v", one, err)
	}
}

// A send that ran but whose result cannot be recorded is told apart from a
// refusal before the send: the result keeps the receipt, the error names the
// record failure, and the request is never sent again.
func TestRecordFailureAfterASendKeepsTheReceiptAndNeverResends(t *testing.T) {
	t.Parallel()
	s, _, fake := newService(t)
	record := queue(t, s, "hello")
	send := s.Send
	s.Send = func(ctx context.Context, req agentmessages.OperatorSendRequest) (agentmessages.Result, error) {
		result, err := send(ctx, req)
		// The store file becomes unreadable between the claim and the record.
		if writeErr := os.WriteFile(s.Store.Path(), []byte("{"), 0o600); writeErr != nil {
			t.Error(writeErr)
		}
		return result, err
	}
	approved, err := s.Approve(context.Background(), record.ID, record.BodySHA256)
	if !errors.Is(err, operatorrequest.ErrRecordFailed) {
		t.Fatalf("Approve = %v, want ErrRecordFailed", err)
	}
	if errors.Is(err, operatorrequest.ErrUnavailable) {
		t.Fatalf("a record failure after a send reads as a refusal before it: %v", err)
	}
	if approved.Result.Receipt.MessageRef != "message-1" || fake.calls.Load() != 1 {
		t.Fatalf("result = %+v, sends = %d; want the receipt and one send", approved.Result.Receipt, fake.calls.Load())
	}
	if _, err := s.Approve(context.Background(), record.ID, record.BodySHA256); !errors.Is(err, operatorrequest.ErrUnavailable) || fake.calls.Load() != 1 {
		t.Fatalf("second Approve = %v, sends = %d; want a store refusal and no resend", err, fake.calls.Load())
	}
}

func TestCreateRefusesTextTheSendWouldRefuse(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		text   string
		stored bool
	}{
		{"4096 bytes", strings.Repeat("a", message.MaxPayloadBytes), true},
		{"4097 bytes", strings.Repeat("a", message.MaxPayloadBytes+1), false},
		{"4096 bytes of runes", strings.Repeat("\u00e9", message.MaxPayloadBytes/2), true},
		{"4098 bytes of runes", strings.Repeat("\u00e9", message.MaxPayloadBytes/2+1), false},
		{"invalid UTF-8", "a\xffb", false},
		{"NUL rune", "a\x00b", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s, _, _ := newService(t)
			_, err := s.Create(context.Background(), CreateRequest{Target: "one", Payload: test.text, TTL: DefaultTTL})
			records, _ := s.Read("")
			if (err == nil) != test.stored || (len(records) == 1) != test.stored {
				t.Fatalf("Create = %v with %d stored; want stored=%v", err, len(records), test.stored)
			}
		})
	}
}
