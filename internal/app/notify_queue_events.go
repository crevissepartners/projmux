package app

import (
	"context"
	"os"

	"github.com/crevissepartners/projmux/internal/config"
	notificationService "github.com/crevissepartners/projmux/internal/services/notifications"
)

type notifyQueueRefreshEvents interface {
	Publish() error
	Subscribe(context.Context) (<-chan struct{}, error)
}

func (c *aiCommand) publishNotifyQueueRefreshBestEffort() {
	if c == nil {
		return
	}
	events := c.events
	if events == nil {
		paths, err := config.DefaultPathsFromEnv()
		if err != nil {
			return
		}
		events = newNotifyQueueRefreshTransport(paths.StateDir)
	}
	_ = events.Publish()
}

func newNotifyQueueRefreshTransport(stateDir string) notificationService.EventTransport {
	return notificationService.NewEventTransport(stateDir, os.TempDir(), os.Getuid())
}
