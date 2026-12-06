// Package operatorrequests queues operator messages for approval and sends
// each one once, after an approval.
//
// Creating a request sends nothing. The only path that sends is Approve, which
// the CLI does not expose: it is reached through the public SDK by a client
// that has confirmed a person approved. See docs/sdk.md.
package operatorrequests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	message "github.com/crevissepartners/projmux/internal/core/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/operatorrequest"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
)

// Client is the operator client name an approved request is sent under. It
// tells the receiving Agent the message was typed in the CLI and approved by a
// person in an approving client. The SDK does not check how that client
// confirmed the person; that is the caller's responsibility.
const Client = "cli-approved"

// DefaultTTL is how long a request waits for an approval by default.
const DefaultTTL = 10 * time.Minute

// Service is the request queue and its one send path.
type Service struct {
	Store *operatorrequest.Store
	// Send delivers one approved message through the operator send of the peer
	// message engine. Nil refuses every approval.
	Send func(context.Context, agentmessages.OperatorSendRequest) (agentmessages.Result, error)
	// ResolveTarget turns the caller's Agent reference into one Agent UID.
	ResolveTarget func(context.Context, string) (string, error)
	// Guard refuses a caller that runs under an Agent. Nil refuses every create.
	Guard func() error
	// Sleep waits between reads of Await. Nil uses a timer.
	Sleep func(context.Context, time.Duration) error
	// Now is the clock of Await's wait. Nil uses time.Now.
	Now func() time.Time
}

// CreateRequest is one operator message to queue.
type CreateRequest struct {
	Target    string
	Payload   string
	TTL       time.Duration
	Requester operatorrequest.Requester
}

// Create queues one request. The caller's lineage is judged first, then the
// target is resolved to one Agent; a refusal stores nothing.
func (s Service) Create(ctx context.Context, req CreateRequest) (operatorrequest.Record, error) {
	if err := ctx.Err(); err != nil {
		return operatorrequest.Record{}, err
	}
	if s.Guard == nil {
		return operatorrequest.Record{}, ErrCallerUnobservable
	}
	if err := s.Guard(); err != nil {
		return operatorrequest.Record{}, err
	}
	if strings.TrimSpace(req.Payload) == "" || strings.TrimSpace(req.Target) == "" {
		return operatorrequest.Record{}, errors.New("operator message requires a target and non-empty text")
	}
	// The limits of the message the approval will send, judged before a person
	// is asked: text the send would refuse is never queued.
	if len(req.Payload) > message.MaxPayloadBytes {
		return operatorrequest.Record{}, fmt.Errorf("operator message text is %d bytes; the limit is %d", len(req.Payload), message.MaxPayloadBytes)
	}
	if !utf8.ValidString(req.Payload) || strings.ContainsRune(req.Payload, '\x00') {
		return operatorrequest.Record{}, errors.New("operator message text must be valid UTF-8 without NUL")
	}
	if req.TTL <= 0 || req.TTL > message.MaxTTL {
		return operatorrequest.Record{}, fmt.Errorf("ttl must be greater than zero and at most %s", message.MaxTTL)
	}
	if s.ResolveTarget == nil {
		return operatorrequest.Record{}, errors.New("operator message target resolution is unavailable")
	}
	uid, err := s.ResolveTarget(ctx, req.Target)
	if err != nil {
		return operatorrequest.Record{}, err
	}
	return s.Store.Create(operatorrequest.NewRequest{Target: uid, Payload: req.Payload, TTL: req.TTL, Requester: req.Requester})
}

// Read is the one read of the queue. It returns every request, or the one named
// by id (ErrNotFound when absent), each judged against its deadline. The CLI's
// wait and the SDK's list both read through it.
func (s Service) Read(id string) ([]operatorrequest.Record, error) {
	if id == "" {
		return s.Store.List()
	}
	record, err := s.Store.Get(id)
	if err != nil {
		return nil, err
	}
	return []operatorrequest.Record{record}, nil
}

// Approved is the end of one approval.
type Approved struct {
	Record operatorrequest.Record
	Result agentmessages.Result
}

// Approve sends one request, once. It claims the request under the store lock
// (pending, before its deadline, body digest equal to bodySHA256), sends the
// message, and records the receipt. A send that fails is recorded as failed and
// never resent; a process cut off after the claim leaves the request
// delivering, which no later approval can claim.
func (s Service) Approve(ctx context.Context, id, bodySHA256 string) (Approved, error) {
	if err := ctx.Err(); err != nil {
		return Approved{}, err
	}
	if s.Send == nil {
		return Approved{}, operatorrequest.ErrUnavailable
	}
	claimed, err := s.Store.Claim(id, bodySHA256)
	if err != nil {
		return Approved{}, err
	}
	result, sendErr := s.Send(ctx, agentmessages.OperatorSendRequest{Client: Client, Target: "uid:" + claimed.Target,
		Payload: claimed.Payload, TTL: claimed.TTL})
	state, failure := operatorrequest.StateDelivered, ""
	if sendErr != nil {
		state, failure = operatorrequest.StateFailed, sendErr.Error()
	}
	var receipt json.RawMessage
	if result.Receipt.MessageRef != "" {
		if encoded, err := json.Marshal(result.Receipt); err == nil {
			receipt = encoded
		}
	}
	finished, finishErr := s.Store.Finish(id, state, receipt, result.ContentBytes, failure)
	if finishErr != nil {
		// The send already ran. Say so apart from a refusal before it.
		return Approved{Record: claimed, Result: result}, errors.Join(sendErr,
			fmt.Errorf("%w: %v", operatorrequest.ErrRecordFailed, finishErr))
	}
	return Approved{Record: finished, Result: result}, sendErr
}

// ReceiptOf decodes the receipt a finished request carries.
func ReceiptOf(record operatorrequest.Record) (agentmessages.Receipt, bool) {
	if len(record.Receipt) == 0 {
		return agentmessages.Receipt{}, false
	}
	var receipt agentmessages.Receipt
	if err := json.Unmarshal(record.Receipt, &receipt); err != nil || receipt.MessageRef == "" {
		return agentmessages.Receipt{}, false
	}
	return receipt, true
}

// Await reads request id until it is terminal or wait passes. It returns the
// last record read; a record that is still pending after wait is returned as is.
func (s Service) Await(ctx context.Context, id string, wait time.Duration) (operatorrequest.Record, error) {
	deadline := s.now().Add(wait)
	for {
		records, err := s.Read(id)
		if err != nil {
			return operatorrequest.Record{}, err
		}
		record := records[0]
		remaining := deadline.Sub(s.now())
		if record.State.Terminal() || remaining <= 0 {
			return record, nil
		}
		pause := min(remaining, 250*time.Millisecond)
		if err := s.sleep(ctx, pause); err != nil {
			return record, err
		}
	}
}

func (s Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s Service) sleep(ctx context.Context, d time.Duration) error {
	if s.Sleep != nil {
		return s.Sleep(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
