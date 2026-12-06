package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/agents/operatorrequest"
	"github.com/crevissepartners/projmux/internal/services/operatorrequests"
)

// operatorApprovalHint tells a person where the approval happens. The CLI has
// no approval verb: a request waits for an approving client, and an unapproved
// request expires without sending anything.
const operatorApprovalHint = "approval required in an approving client; nothing is sent before then"

// runOperatorMessage queues one operator message and, with wait, reads the
// request to its end. It never sends: the send happens only on an approval,
// which this command cannot give.
func (c *agentCommand) runOperatorMessage(ctx context.Context, spelling, target, text string, ttl, wait time.Duration, stdout io.Writer) error {
	service, err := c.operatorRequestService()
	if err != nil {
		return fmt.Errorf("%s: %w", spelling, err)
	}
	record, err := service.Create(ctx, operatorrequests.CreateRequest{Target: target, Payload: text, TTL: ttl, Requester: c.operatorRequester()})
	if err != nil {
		return fmt.Errorf("%s: %w", spelling, err)
	}
	if wait <= 0 {
		_, err := fmt.Fprintf(stdout, "%s\t%s\t%s\texpires=%s\n", record.ID, record.State, operatorApprovalHint,
			record.ExpiresAt.Format(time.RFC3339))
		return err
	}
	final, err := service.Await(ctx, record.ID, wait)
	if err != nil {
		return fmt.Errorf("%s: %w", spelling, err)
	}
	return writeOperatorRequestEnd(spelling, final, stdout)
}

// writeOperatorRequestEnd prints the last state a request was read in. A
// request that reached a send prints its stored receipt through the same
// writer a peer send uses; every state other than delivered exits nonzero.
func writeOperatorRequestEnd(spelling string, record operatorrequest.Record, stdout io.Writer) error {
	if receipt, ok := operatorrequests.ReceiptOf(record); ok {
		if err := writeAgentMessageReceiptText(stdout, receipt, record.ContentBytes); err != nil {
			return err
		}
		if record.State == operatorrequest.StateFailed || agentMessageUndelivered(receipt.Delivery) {
			return fmt.Errorf("%s: operator message not delivered: request=%s state=%s reason=%s", spelling,
				record.ID, receipt.Delivery.State, receipt.Delivery.Reason)
		}
		return nil
	}
	detail := operatorApprovalHint
	switch record.State {
	case operatorrequest.StateExpired:
		detail = "expired before any approval; nothing was sent"
	case operatorrequest.StateFailed:
		detail = record.Failure
	case operatorrequest.StateDelivering:
		detail = "approved, but the delivery result is unconfirmed; the same request is never sent again"
	}
	if _, err := fmt.Fprintf(stdout, "%s\t%s\t%s\n", record.ID, record.State, detail); err != nil {
		return err
	}
	if record.State == operatorrequest.StateDelivered {
		return nil
	}
	if record.State == operatorrequest.StateDelivering {
		return fmt.Errorf("%s: operator message approved but delivery result unconfirmed: request=%s state=%s; the same request is not sent again, and a new request may deliver the text twice",
			spelling, record.ID, record.State)
	}
	return fmt.Errorf("%s: operator message not delivered: request=%s state=%s", spelling, record.ID, record.State)
}

// operatorRequestService builds the queue for this command. Its send is nil:
// the CLI queues requests and never approves one.
func (c *agentCommand) operatorRequestService() (operatorrequests.Service, error) {
	if c == nil || c.operatorRequests == nil {
		return operatorrequests.Service{}, operatorrequest.ErrUnavailable
	}
	guard := c.operatorGuard
	if guard == nil {
		guard = operatorrequests.CallerCheck{PID: os.Getpid(), Ancestry: localipc.ProcessAncestryEnded,
			Name: localipc.ProcessName, Registry: c.readMessageRegistry}.Check
	}
	return operatorrequests.Service{
		Store: c.operatorRequests,
		Guard: guard,
		ResolveTarget: func(_ context.Context, ref string) (string, error) {
			registry, err := c.readMessageRegistry()
			if err != nil {
				return "", MapMetadataError(err)
			}
			agent, err := c.resolveMessageAgent(registry, ref, "agent message send")
			if err != nil {
				return "", err
			}
			return agent.Metadata.UID, nil
		},
		Sleep: c.messageSleep,
		Now:   c.messageClock,
	}, nil
}

// operatorRequester records who queued the request, as evidence for the
// approver. It proves nothing about who the person is.
func (c *agentCommand) operatorRequester() operatorrequest.Requester {
	requester := operatorrequest.Requester{PID: os.Getpid()}
	if identity, _, err := localipc.Process(requester.PID); err == nil {
		requester.Start = identity.Start
	}
	if link, err := os.Readlink("/proc/self/fd/0"); err == nil && strings.HasPrefix(link, "/dev/") {
		requester.TTY = link
	}
	return requester
}
