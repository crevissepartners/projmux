package projmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/operatorrequest"
)

func queueOperatorRequest(t *testing.T, client *Client, target, payload string, ttl time.Duration, now time.Time) operatorrequest.Record {
	t.Helper()
	store := operatorrequest.NewStore(client.paths.StateDir).WithClock(func() time.Time { return now })
	record, err := store.Create(operatorrequest.NewRequest{Target: target, Payload: payload, TTL: ttl,
		Requester: operatorrequest.Requester{PID: 7, Start: "linux:boot:1", TTY: "/dev/pts/1"}})
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func wantRefusal(t *testing.T, err error, code Code) {
	t.Helper()
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Code != code {
		t.Fatalf("err = %v, want a refusal with code %s", err, code)
	}
}

func TestListOperatorRequestsReadsTheQueueWithoutChangingIt(t *testing.T) {
	client, _, uid, _ := sdkStopFixture(t)
	if requests, err := client.ListOperatorRequests(context.Background()); err != nil || len(requests) != 0 {
		t.Fatalf("empty queue: %+v %v", requests, err)
	}
	now := time.Now().UTC()
	pending := queueOperatorRequest(t, client, uid, "look at this", time.Hour, now)
	expired := queueOperatorRequest(t, client, uid, "late", time.Minute, now.Add(-time.Hour))
	before, err := os.ReadFile(operatorrequest.NewStore(client.paths.StateDir).Path())
	if err != nil {
		t.Fatal(err)
	}
	requests, err := client.ListOperatorRequests(context.Background())
	if err != nil || len(requests) != 2 {
		t.Fatalf("List = %+v %v", requests, err)
	}
	got := requests[0]
	if got.ID != pending.ID || got.State != OperatorRequestPending || got.Target != uid || got.Payload != "look at this" ||
		got.BodySHA256 != operatorrequest.BodyDigest("look at this") || got.TTL != time.Hour ||
		got.Requester != (OperatorRequester{PID: 7, Start: "linux:boot:1", TTY: "/dev/pts/1"}) || got.Receipt != nil {
		t.Fatalf("pending request = %+v", got)
	}
	if requests[1].ID != expired.ID || requests[1].State != OperatorRequestExpired {
		t.Fatalf("a pending request past its deadline reads as %+v", requests[1])
	}
	after, _ := os.ReadFile(operatorrequest.NewStore(client.paths.StateDir).Path())
	if string(before) != string(after) {
		t.Fatal("ListOperatorRequests wrote the store")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.ListOperatorRequests(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled List = %v", err)
	}
}

func TestApproveOperatorRequestRefusalsSendNothing(t *testing.T) {
	client, _, uid, _ := sdkStopFixture(t)
	now := time.Now().UTC()
	record := queueOperatorRequest(t, client, uid, "hello", time.Hour, now)
	late := queueOperatorRequest(t, client, uid, "late", time.Minute, now.Add(-time.Hour))
	messages := filepath.Join(client.paths.StateDir, "agent-messages")

	for name, test := range map[string]struct {
		req  ApproveOperatorRequestRequest
		code Code
	}{
		"no id":           {ApproveOperatorRequestRequest{BodySHA256: record.BodySHA256}, CodeMessageInvalidInput},
		"no digest":       {ApproveOperatorRequestRequest{ID: record.ID}, CodeMessageInvalidInput},
		"unknown request": {ApproveOperatorRequestRequest{ID: "operator-request-none", BodySHA256: record.BodySHA256}, CodeOperatorRequestNotFound},
		"another body":    {ApproveOperatorRequestRequest{ID: record.ID, BodySHA256: operatorrequest.BodyDigest("hello!")}, CodeOperatorRequestBodyMismatch},
		"late approval":   {ApproveOperatorRequestRequest{ID: late.ID, BodySHA256: late.BodySHA256}, CodeOperatorRequestExpired},
	} {
		t.Run(name, func(t *testing.T) {
			result, err := client.ApproveOperatorRequest(context.Background(), test.req)
			wantRefusal(t, err, test.code)
			if result != (OperatorMessageResult{}) {
				t.Fatalf("result = %+v", result)
			}
			if _, err := os.Stat(messages); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a refused approval wrote a message: %v", err)
			}
		})
	}
	requests, _ := client.ListOperatorRequests(context.Background())
	if requests[0].State != OperatorRequestPending {
		t.Fatalf("the request is %s after refused approvals, want pending", requests[0].State)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.ApproveOperatorRequest(ctx, ApproveOperatorRequestRequest{ID: record.ID, BodySHA256: record.BodySHA256}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled approval = %v", err)
	}
}

// A request whose target is not a Claude Agent is claimed once and fails with
// the operator send's own refusal; nothing is accepted and it is not retried.
func TestApproveOperatorRequestFailsOnceForANonClaudeTarget(t *testing.T) {
	client, _, uid, _ := sdkStopFixture(t)
	record := queueOperatorRequest(t, client, uid, "hello", time.Hour, time.Now().UTC())
	req := ApproveOperatorRequestRequest{ID: record.ID, BodySHA256: record.BodySHA256}
	result, err := client.ApproveOperatorRequest(context.Background(), req)
	wantRefusal(t, err, CodeOperatorOriginTargetNotClaude)
	if !errors.Is(err, ErrOperatorOriginTargetNotClaude) || result != (OperatorMessageResult{}) {
		t.Fatalf("result = %+v err = %v", result, err)
	}
	requests, _ := client.ListOperatorRequests(context.Background())
	if len(requests) != 1 || requests[0].State != OperatorRequestFailed || requests[0].Failure == "" || requests[0].Receipt != nil {
		t.Fatalf("requests = %+v", requests)
	}
	_, err = client.ApproveOperatorRequest(context.Background(), req)
	wantRefusal(t, err, CodeOperatorRequestNotPending)
	if _, err := os.Stat(filepath.Join(client.paths.StateDir, "agent-messages")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("message acceptance effect: %v", err)
	}
}

func TestOperatorRequestCodesAreTheStoreReasons(t *testing.T) {
	for code, reason := range map[Code]error{
		CodeOperatorRequestNotFound:         operatorrequest.ErrNotFound,
		CodeOperatorRequestNotPending:       operatorrequest.ErrNotPending,
		CodeOperatorRequestExpired:          operatorrequest.ErrExpired,
		CodeOperatorRequestBodyMismatch:     operatorrequest.ErrBodyMismatch,
		CodeOperatorRequestStoreUnavailable: operatorrequest.ErrUnavailable,
		CodeOperatorRequestRecordFailed:     operatorrequest.ErrRecordFailed,
	} {
		if string(code) != reason.Error() {
			t.Errorf("%s != %s", code, reason)
		}
		wantRefusal(t, operatorRequestRefusal(reason, OperatorMessageResult{}), code)
	}
}
