package app

import notificationService "github.com/crevissepartners/projmux/internal/services/notifications"

func notifyQueueEventProcessAlive(pid int) bool {
	return notificationService.ProcessAlive(pid)
}
