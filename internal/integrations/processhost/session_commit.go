package processhost

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// A session binding that proved nothing is tried again after commitRetryMin,
// doubling up to commitRetryMax.
const (
	commitRetryMin = 100 * time.Millisecond
	commitRetryMax = time.Second
)

// sessionCommit is a session binding that is being written.
type sessionCommit struct {
	session string
	cancel  context.CancelFunc
}

// commitSessionLocked binds session through Transactions.Commit and reports
// whether the launch may become ready. Only a refusal ends the provider: a
// Commit that fails with ErrNotJudged says nothing about this run and is tried
// again, one at a time, until it succeeds, is refused, or the launch ends. A
// launch that ends first keeps the session, which the provider did open, and
// reports false without an error; only the end of ctx itself is an error.
//
// p.mu is released while Commit runs and between tries, so that Stop, Observe
// and hooks never wait for the Registry; state stays "starting", which admits
// no answer. unjudged, when set, runs once under p.mu after the first failure.
func (p *Handle) commitSessionLocked(ctx context.Context, session string, unjudged func() error) (bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p.committing = &sessionCommit{session: session, cancel: cancel}
	defer func() { p.committing = nil }()
	for wait := commitRetryMin; ; wait = min(2*wait, commitRetryMax) {
		p.mu.Unlock()
		err := p.host.tx.Commit(ctx, p.launch.Binding, session)
		p.mu.Lock()
		if err == nil {
			p.session = session
			return p.state == "starting", nil
		}
		if ctx.Err() == nil && !errors.Is(err, ErrNotJudged) {
			return false, fmt.Errorf("binding CAS: %w", err)
		}
		if ctx.Err() == nil && unjudged != nil {
			if err := unjudged(); err != nil {
				return false, err
			}
			unjudged = nil
		}
		if p.state == "starting" && ctx.Err() == nil {
			p.mu.Unlock()
			timer := time.NewTimer(wait)
			exited := false
			select {
			case <-timer.C:
			case <-ctx.Done():
			case <-p.statusDone:
				exited = true
			}
			timer.Stop()
			p.mu.Lock()
			if !exited && ctx.Err() == nil {
				continue
			}
		}
		p.session = session
		// Stop cancels ctx after it has left "starting".
		if p.state == "starting" && ctx.Err() != nil {
			return false, fmt.Errorf("binding CAS: %w: %w", ctx.Err(), err)
		}
		return false, nil
	}
}
