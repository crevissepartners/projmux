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

// StopNowIfIdle stops this Claude provider for good if nothing but the blockers
// in accept keeps it awake, however recently it worked. The judgment and the
// closing of admission share one lock, so a turn is either seen here or refused
// as it is during any stop. A provider going to sleep is idle already. stopping
// runs once it is decided, before the provider is told. Work is a *NotIdleError,
// and nothing was changed.
//
// held counts as in IdleReport, and is called under that lock: counted earlier,
// a message accepted during a turn that then ends would be missed. It must be
// quick and must not call the host.
func (p *Handle) StopNowIfIdle(binding Binding, held func() int, accept []string, stopping func()) error {
	if binding != p.launch.Binding || p.adapter != nil {
		return ErrStale
	}
	durable, durableRead := durableCrons(p.launch.Command.Dir)
	p.mu.Lock()
	report := p.idleReportLocked(held(), durable, durableRead).accepting(accept)
	stop := p.closeIfIdleLocked(report)
	p.mu.Unlock()
	if !stop {
		return &NotIdleError{Report: report}
	}
	stopping()
	p.stopWithIntent(true)
	return nil
}

// closeIfIdleLocked closes admission as a stop does, without the promise to wake
// that a stop for sleep makes to whoever is refused.
func (p *Handle) closeIfIdleLocked(report IdleReport) bool {
	if p.sleeping && p.state == "stopping" {
		return true
	}
	if len(report.Blockers) > 0 {
		return false
	}
	p.state = "stopping"
	p.changedLocked()
	return true
}

// StopNowIfIdle is the Codex form of Handle.StopNowIfIdle. It holds provider
// control from the first read of the app-server until admission is closed.
func (c *CodexHandle) StopNowIfIdle(ctx context.Context, binding Binding, held func() int, accept []string, stopping func()) error {
	p := c.handle
	if binding != p.launch.Binding {
		return ErrStale
	}
	p.mu.Lock()
	stop := p.sleeping && p.state == "stopping"
	p.mu.Unlock()
	var report IdleReport
	if !stop {
		report = p.adapter.(*codexAdapter).checkIdle(ctx, held, accept, func(report IdleReport) {
			stop = p.closeIfIdleLocked(report)
		})
	}
	if !stop {
		return &NotIdleError{Report: report}
	}
	stopping()
	p.stopWithIntent(true)
	return nil
}
