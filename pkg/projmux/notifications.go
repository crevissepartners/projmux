package projmux

import (
	"context"
	"errors"
	"os"

	"github.com/crevissepartners/projmux/internal/core/notify"
	"github.com/crevissepartners/projmux/internal/services/notifications"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const (
	CodeNotificationNotFound          Code = "notification-not-found"
	CodeNotificationAckInvalid        Code = "notification-ack-invalid"
	CodeNotificationLimitInvalid      Code = "notification-limit-invalid"
	CodeNotificationSeverityInvalid   Code = "notification-severity-invalid"
	CodeNotificationSourceInvalid     Code = "notification-source-invalid"
	CodeNotificationEventsUnavailable Code = "notification-events-unavailable"
)

// ListNotifications reads the saved queue in store order, with CLI filters.
// It does not observe tmux attention, reconcile or project a sidebar.
func (c *Client) ListNotifications(ctx context.Context, f core.NotificationFilter) ([]core.Notification, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := notifications.Validate(notifications.FilterOptions(f)); err != nil {
		return nil, notificationRefusal(err)
	}
	if c.pathsErr != nil {
		return nil, c.pathsErr
	}
	entries, err := notifications.List(ctx, notify.NewDefaultStore(c.paths), notifications.FilterOptions(f))
	if err != nil {
		return nil, notificationRefusal(err)
	}
	var out []core.Notification
	if err := copyUsage(entries, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// AckNotifications removes one queued id or all entries, returning the count.
// The store lock and missing-id failure match notification ack. No live tmux
// state is changed. Once admitted, the store operation finishes atomically.
func (c *Client) AckNotifications(ctx context.Context, a core.NotificationAck) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if c.pathsErr != nil {
		return 0, c.pathsErr
	}
	n, err := notifications.Ack(ctx, notify.NewDefaultStore(c.paths), a.ID, a.All)
	return n, notificationRefusal(err)
}

// SubscribeNotificationChanges signals changes of the saved queue, from the
// same sockets the notify sidebar subscribes to. Subscribe first, then call
// ListNotifications, and list again after every signal: there is no initial
// signal and a signal carries no value.
//
// The channel holds one pending signal. A publish that reaches this subscriber
// leaves at least one signal pending or received; several publishes may be
// merged into one. A slow receiver never blocks a publisher. Delivery is best
// effort. Besides PublishNotificationChange, only the CLI paths that publish
// send a signal: a queue write that does not publish, such as AckNotifications
// or notification ack, sends nothing.
//
// Canceling ctx closes the channel and removes the socket; the channel also
// closes if the socket stops being readable. A subscription that is never
// canceled keeps its socket and goroutines until the process exits.
//
// The sockets live below the captured state dir. When that path is too long for
// a Unix socket, the temp dir NewClient captured, then a short per-user path
// below /tmp, is used instead; a later TMPDIR change is not seen, and a CLI run
// with another TMPDIR can then pick another dir. A ctx already canceled returns
// its error. A socket path too long everywhere, a dir that cannot be prepared or
// a socket that cannot be bound is a Refusal with
// CodeNotificationEventsUnavailable, wrapping the cause.
func (c *Client) SubscribeNotificationChanges(ctx context.Context) (<-chan struct{}, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.pathsErr != nil {
		return nil, c.pathsErr
	}
	changes, err := c.notificationEvents().Subscribe(ctx)
	if err != nil {
		return nil, notificationEventsRefusal(err)
	}
	return changes, nil
}

// PublishNotificationChange signals every subscriber of the saved queue, the
// CLI's and the SDK's, the way the CLI does after a queue change it publishes.
// The queue is not read or written, and no other SDK call publishes.
//
// Having no subscriber is not an error, and a socket that cannot be written is
// skipped as the CLI does. Sockets left by a process that no longer runs are
// removed.
//
// ctx is checked only before the publish starts: a ctx already canceled returns
// its error, and a started publish tries every socket, each write bounded by
// 20ms, without stopping on cancel. A socket path too long everywhere or a
// shared dir that fails the trust check is a Refusal with
// CodeNotificationEventsUnavailable, wrapping the cause. A dir below the state
// dir that cannot be used gives no signal and a nil error, as in the CLI.
func (c *Client) PublishNotificationChange(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.pathsErr != nil {
		return c.pathsErr
	}
	if err := c.notificationEvents().Publish(); err != nil {
		return notificationEventsRefusal(err)
	}
	return nil
}

func (c *Client) notificationEvents() notifications.EventTransport {
	return notifications.NewEventTransport(c.paths.StateDir, c.tempDir, os.Getuid())
}

func notificationEventsRefusal(err error) error {
	return &Refusal{Code: CodeNotificationEventsUnavailable, message: err.Error(), cause: err}
}

func notificationRefusal(err error) error {
	var input *notifications.InputError
	if errors.As(err, &input) {
		message := err.Error()
		switch Code(input.Code) {
		case CodeNotificationLimitInvalid:
			message = "NotificationFilter.Limit must be >= 0"
		case CodeNotificationAckInvalid:
			message = "NotificationAck requires a non-empty ID or All=true with an empty ID"
		}
		return &Refusal{Code: Code(input.Code), message: message}
	}
	if errors.Is(err, notify.ErrNotFound) {
		return &Refusal{Code: CodeNotificationNotFound, message: err.Error()}
	}
	return err
}
