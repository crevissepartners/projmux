package projmux

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	message "github.com/crevissepartners/projmux/internal/core/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/operatorrequest"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
	"github.com/crevissepartners/projmux/internal/services/operatorrequests"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// Codes of the operator request refusals. Each one sends nothing, except
// CodeOperatorRequestRecordFailed, which follows a send.
const (
	// CodeOperatorRequestNotFound is the refusal for an ID no request has.
	CodeOperatorRequestNotFound Code = "operator-request-not-found"
	// CodeOperatorRequestNotPending is the refusal for a request that is not
	// waiting: already approved, delivered or failed. An approval is used once.
	CodeOperatorRequestNotPending Code = "operator-request-not-pending"
	// CodeOperatorRequestExpired is the refusal for a request whose deadline
	// passed before the approval.
	CodeOperatorRequestExpired Code = "operator-request-expired"
	// CodeOperatorRequestBodyMismatch is the refusal for an approval whose body
	// digest differs from the stored body.
	CodeOperatorRequestBodyMismatch Code = "operator-request-body-mismatch"
	// CodeOperatorRequestStoreUnavailable is the refusal when the request store
	// cannot be read, locked or written before anything was sent.
	CodeOperatorRequestStoreUnavailable Code = "operator-request-store-unavailable"
	// CodeOperatorRequestRecordFailed is the error after the send ran when the
	// request's result could not be recorded. When the result's Receipt has a
	// MessageRef, the message may have been sent: never queue the same message
	// again on this code alone, and read an uncertain outcome with
	// MessageStatus. Without one the send ended before it had a receipt, and
	// there is no ref to read. The request stays delivering and is never
	// claimed again.
	CodeOperatorRequestRecordFailed Code = "operator-request-record-failed"
)

// OperatorRequestState is the lifecycle position of one operator request.
type OperatorRequestState string

// The states of an operator request. Pending becomes delivering when an
// approval claims it; delivering ends as delivered or failed. A request nobody
// approved in time reads as expired. Delivering is never claimed again, so a
// send cut short is not repeated under the same ID. Its outcome is unconfirmed,
// and a new request for the same text may deliver it twice; read MessageStatus
// only when a message ref is known.
const (
	OperatorRequestPending    OperatorRequestState = "pending"
	OperatorRequestDelivering OperatorRequestState = "delivering"
	OperatorRequestDelivered  OperatorRequestState = "delivered"
	OperatorRequestFailed     OperatorRequestState = "failed"
	OperatorRequestExpired    OperatorRequestState = "expired"
)

// OperatorRequester is evidence about the process that queued a request. It
// proves nothing about who the person is.
type OperatorRequester struct {
	PID   int
	Start string
	TTY   string
}

// OperatorRequest is one operator message waiting for, or past, an approval.
// Payload is the full body a person approves; BodySHA256 is its SHA-256 in
// hex, the value ApproveOperatorRequest checks.
type OperatorRequest struct {
	ID         string
	Target     string
	Payload    string
	BodySHA256 string
	TTL        time.Duration
	CreatedAt  time.Time
	ExpiresAt  time.Time
	Requester  OperatorRequester
	State      OperatorRequestState
	// Receipt is the receipt of the send an approval made; nil before that.
	Receipt *core.MessageReceipt
	Failure string
}

// ListOperatorRequests reads every operator request, oldest first, each judged
// against its deadline: a pending request past it reads as expired. Reading
// changes nothing.
func (c *Client) ListOperatorRequests(ctx context.Context) ([]OperatorRequest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.pathsErr != nil {
		return nil, resourceRefusal(c.pathsErr)
	}
	records, err := c.operatorRequests().Read("")
	if err != nil {
		return nil, operatorRequestRefusal(err, OperatorMessageResult{})
	}
	out := make([]OperatorRequest, len(records))
	for i, record := range records {
		out[i] = publicOperatorRequest(record)
	}
	return out, nil
}

// ApproveOperatorRequestRequest names the request a person approved and the
// body they saw.
type ApproveOperatorRequestRequest struct {
	ID string
	// BodySHA256 is the SHA-256 in hex of the body the approver was shown. A
	// request whose stored body has another digest is not sent.
	BodySHA256 string
}

// ApproveOperatorRequest sends one operator request, once, after a person
// approved it. The caller is a client that has confirmed that person, for
// example one signed in with a browser session; the SDK does not authenticate
// anyone, and the CLI has no approve command.
//
// It sends only a request that is pending, not past its deadline, and whose
// stored body has the digest in BodySHA256. The request is claimed under the
// store lock before anything is sent, so a second approval, a late approval and
// a changed body each send nothing. The message is sent as SendOperatorMessage
// would send it, under the operator client "cli-approved", and the request
// keeps the receipt. When the error is not nil and the result's Receipt has a
// MessageRef, the message was accepted and is never resent.
func (c *Client) ApproveOperatorRequest(ctx context.Context, req ApproveOperatorRequestRequest) (OperatorMessageResult, error) {
	if err := ctx.Err(); err != nil {
		return OperatorMessageResult{}, err
	}
	if strings.TrimSpace(req.ID) == "" || strings.TrimSpace(req.BodySHA256) == "" {
		return OperatorMessageResult{}, &Refusal{Code: CodeMessageInvalidInput, message: "ApproveOperatorRequest requires an ID and a BodySHA256"}
	}
	if c.pathsErr != nil {
		return OperatorMessageResult{}, resourceRefusal(c.pathsErr)
	}
	if c.projmuxExecutable != "" && !filepath.IsAbs(c.projmuxExecutable) {
		return OperatorMessageResult{}, &Refusal{Code: CodeMessageInvalidInput, message: "ProjmuxExecutable must be absolute"}
	}
	service := c.operatorRequests()
	service.Send = c.peerMessages().SendOperator
	approved, err := service.Approve(ctx, req.ID, req.BodySHA256)
	out := OperatorMessageResult{Receipt: publicMessageReceipt(approved.Result.Receipt), ContentBytes: approved.Result.ContentBytes}
	if out.Receipt.MessageRef != "" {
		out.Action = agentmessages.ReceiptAction(approved.Result.Receipt, approved.Result.ContentBytes)
	}
	return out, operatorRequestRefusal(err, out)
}

func (c *Client) operatorRequests() operatorrequests.Service {
	return operatorrequests.Service{Store: operatorrequest.NewStore(c.paths.StateDir)}
}

func publicOperatorRequest(record operatorrequest.Record) OperatorRequest {
	out := OperatorRequest{ID: record.ID, Target: record.Target, Payload: record.Payload, BodySHA256: record.BodySHA256,
		TTL: record.TTL, CreatedAt: record.CreatedAt, ExpiresAt: record.ExpiresAt,
		Requester: OperatorRequester{PID: record.Requester.PID, Start: record.Requester.Start, TTY: record.Requester.TTY},
		State:     OperatorRequestState(record.State), Failure: record.Failure}
	if receipt, ok := operatorrequests.ReceiptOf(record); ok {
		public := publicMessageReceipt(receipt)
		out.Receipt = &public
	}
	return out
}

// operatorRequestRefusal classifies one approval or read error. A request store
// refusal keeps its closed reason; anything else is a message refusal.
func operatorRequestRefusal(err error, result OperatorMessageResult) error {
	if err == nil {
		return nil
	}
	for _, known := range []struct {
		err  error
		code Code
	}{
		{operatorrequest.ErrRecordFailed, CodeOperatorRequestRecordFailed},
		{operatorrequest.ErrNotFound, CodeOperatorRequestNotFound},
		{operatorrequest.ErrNotPending, CodeOperatorRequestNotPending},
		{operatorrequest.ErrExpired, CodeOperatorRequestExpired},
		{operatorrequest.ErrBodyMismatch, CodeOperatorRequestBodyMismatch},
		{operatorrequest.ErrUnavailable, CodeOperatorRequestStoreUnavailable},
	} {
		if errors.Is(err, known.err) {
			return &Refusal{Code: known.code, message: err.Error(), cause: err}
		}
	}
	if result.Receipt.MessageRef == "" && errors.Is(err, message.ErrOperatorOriginTargetNotClaude) {
		return &Refusal{Code: CodeOperatorOriginTargetNotClaude, message: err.Error(), cause: err}
	}
	return messageRefusal(err, result.Receipt)
}
