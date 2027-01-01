package processhost

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// AcceptableBlockers are the blockers a conditional stop may be told to accept:
// what a stop loses but never ends by itself, so waiting does not help.
var AcceptableBlockers = []string{BlockerCron, BlockerSettings}

// NotIdleError refuses a conditional stop that stopped nothing. Report names
// what keeps the provider at work.
type NotIdleError struct{ Report IdleReport }

func (e *NotIdleError) Error() string {
	kinds := make([]string, 0, len(e.Report.Blockers))
	for _, blocker := range e.Report.Blockers {
		kinds = append(kinds, fmt.Sprintf("%s=%d", blocker.Kind, blocker.Count))
	}
	text := "the Agent is not idle and was not stopped: " + strings.Join(kinds, ", ")
	if e.Report.Reason != "" {
		text += " (" + e.Report.Reason + ")"
	}
	return text
}

func (e *NotIdleError) Unwrap() error { return ErrBusy }

// accepting drops the blockers named in accept, of those that may be.
func (r IdleReport) accepting(accept []string) IdleReport {
	if len(accept) > 0 {
		r.Blockers = slices.DeleteFunc(r.Blockers, func(b SleepBlocker) bool {
			return slices.Contains(AcceptableBlockers, b.Kind) && slices.Contains(accept, b.Kind)
		})
	}
	return r
}

// WaitingMessages counts the messages waiting for the Agent outside the host, as
// held of IdleReport does. It is called under the lock a conditional stop is
// decided under: counted earlier, a message accepted during a turn that then
// ends would be missed. So it must be quick and must not call the host. asleep
// tells that the provider is going to sleep.
type WaitingMessages func(asleep bool) int

// StopNowIfIdle stops this Claude provider for good if nothing but the blockers
// in accept keeps it awake, however recently it worked. The judgment and the
// closing of admission share one lock, so a turn is either seen here or refused
// as it is during any stop. A provider going to sleep is idle unless a message
// waits to wake it. stopping runs once it is decided, before the provider is
// told. Work is a *NotIdleError, and nothing was changed.
func (p *Handle) StopNowIfIdle(binding Binding, waiting WaitingMessages, accept []string, stopping func()) error {
	if binding != p.launch.Binding || p.adapter != nil {
		return ErrStale
	}
	durable, durableRead := durableCrons(p.launch.Command.Dir)
	p.mu.Lock()
	report, asleep := p.sleepReportLocked(waiting)
	if !asleep {
		report = p.idleReportLocked(waiting(false), durable, durableRead).accepting(accept)
	}
	stop := p.closeIfIdleLocked(report)
	p.mu.Unlock()
	return p.finishIdleStop(report, stop, stopping)
}

// sleepReportLocked judges a provider whose sleep is decided, "ready" until the
// stop for it begins: it was idle, so only a message can still need it. ok is
// false for any other.
func (p *Handle) sleepReportLocked(waiting WaitingMessages) (report IdleReport, ok bool) {
	if !p.sleeping || p.state != "stopping" && p.state != "ready" {
		return report, false
	}
	switch held := waiting(true); {
	case held < 0:
		report.Blockers = []SleepBlocker{{Kind: BlockerUnknown, Count: 1}}
		report.Reason = IdleReasonMessages
	case held > 0:
		report.Blockers = []SleepBlocker{{Kind: BlockerMessage, Count: held}}
	}
	return report, true
}

// closeIfIdleLocked closes admission as a stop does, without the promise to wake
// that a stop for sleep makes to whoever is refused.
func (p *Handle) closeIfIdleLocked(report IdleReport) bool {
	if len(report.Blockers) > 0 {
		return false
	}
	p.state = "stopping"
	p.changedLocked()
	return true
}

func (p *Handle) finishIdleStop(report IdleReport, stop bool, stopping func()) error {
	if !stop {
		return &NotIdleError{Report: report}
	}
	stopping()
	p.stopWithIntent(true)
	return nil
}

// StopNowIfIdle is the Codex form of Handle.StopNowIfIdle. It holds provider
// control from the first read of the app-server until admission is closed.
func (c *CodexHandle) StopNowIfIdle(ctx context.Context, binding Binding, waiting WaitingMessages, accept []string, stopping func()) error {
	p := c.handle
	if binding != p.launch.Binding {
		return ErrStale
	}
	var report IdleReport
	stop := false
	asleep := func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		sleep, ok := p.sleepReportLocked(waiting)
		if ok {
			report, stop = sleep, p.closeIfIdleLocked(sleep)
		}
		return ok
	}
	if !asleep() {
		report = p.adapter.(*codexAdapter).checkIdle(ctx, func() int { return waiting(false) }, accept, func(report IdleReport) {
			stop = p.closeIfIdleLocked(report)
		})
		// It may have begun to sleep before the check held provider control.
		if !stop {
			asleep()
		}
	}
	return p.finishIdleStop(report, stop, stopping)
}
