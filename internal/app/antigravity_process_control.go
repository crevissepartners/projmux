package app

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// The owner is the only bridge from a saved operator decision to ACP.
// Never reconstruct the live control token from the saved display.
type agyProcessControl struct {
	mu             sync.Mutex
	handle         *processhost.AntigravityHandle
	binding        processhost.Binding
	store          *agentapproval.Store
	window         time.Duration
	now            func() time.Time
	records        map[string]agentapproval.Record
	questions      *agentquestion.Store
	questionWindow time.Duration
	forms          map[string]agentquestion.Record
}

func (c *agyProcessControl) syncControls(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	snap, err := c.handle.Observe(c.binding)
	if err != nil {
		if processRunEnded(err) {
			_ = c.closeForms(nil)
		}
		return err
	}
	auth := processhost.Authority{Binding: c.binding, Connection: snap.Connection, Session: snap.Session}
	if err = c.handle.ValidateAuthority(ctx, auth); err != nil {
		if processRunEnded(err) {
			_ = c.closeForms(nil)
			for id := range c.records {
				_ = closeSavedApproval(c.store, id)
			}
		}
		return err
	}
	if c.records == nil {
		c.records = make(map[string]agentapproval.Record)
	}
	var retry savedControlsRetry
	pending := make(map[string]bool, len(snap.Pending))
	for _, r := range snap.Pending {
		if r.Kind == "question" && c.questions != nil {
			id := processControlID(c.binding, r)
			pending[id] = true
			err := c.syncForm(ctx, auth, id, r)
			if !processRunEnded(err) {
				retry.add(err)
			}
			continue
		}
		if r.Kind != "permission" {
			continue
		}
		id := processControlID(c.binding, r)
		pending[id] = true
		if _, ok := c.records[id]; !ok {
			now := c.now().UTC()
			c.records[id] = agentapproval.Record{ID: id, AgentUID: c.binding.Agent, PaneUID: c.binding.Pane, SessionID: r.Session, ToolName: r.Tool, ToolInput: r.Input, CreatedAt: now, Deadline: now.Add(c.window)}
		}
		err = c.reconcile(ctx, auth, r, c.records[id])
		// A consumed token can disappear between Observe and delivery.
		// Only a failed authority check can declare the entire run stale.
		if processRunEnded(err) && errors.Is(err, processhost.ErrClosed) {
			return err
		}
		if !processRunEnded(err) {
			retry.add(err)
		}
	}
	for id := range c.records {
		if !pending[id] && !retry.add(closeSavedApproval(c.store, id)) {
			delete(c.records, id)
		}
	}
	retry.add(c.closeForms(pending))
	return retry.err()
}

func (c *agyProcessControl) reconcile(ctx context.Context, auth processhost.Authority, r processhost.Request, want agentapproval.Record) error {
	saved, found, err := c.store.Get(want.ID)
	if err != nil {
		if !c.now().Before(want.Deadline) {
			return errors.Join(err, c.handle.ExpireControl(ctx, auth, r))
		}
		return err
	}
	if !found {
		// A removed record must not restart the original approval window.
		if !c.now().Before(want.Deadline) {
			return c.handle.ExpireControl(ctx, auth, r)
		}
		return createSavedApproval(c.store, want)
	}
	if saved.AgentUID != want.AgentUID || saved.PaneUID != want.PaneUID || saved.SessionID != want.SessionID || saved.ToolName != want.ToolName || !bytes.Equal(saved.ToolInput, want.ToolInput) || !saved.CreatedAt.Equal(want.CreatedAt) || !saved.Deadline.Equal(want.Deadline) {
		return c.handle.ExpireControl(ctx, auth, r)
	}
	switch saved.State {
	case agentapproval.StateWaiting:
		return nil
	case agentapproval.StateAllowed:
		err = c.handle.RespondControl(ctx, auth, r, processhost.Response{Allow: true})
	case agentapproval.StateDenied:
		err = c.handle.RespondControl(ctx, auth, r, processhost.Response{Deny: "reject_once"})
	default:
		return c.handle.ExpireControl(ctx, auth, r)
	}
	// A saved answer outside the offered set cannot be delivered. Only
	// cancel if the very same token is still pending; never substitute an option.
	if processRunEnded(err) && errors.Is(err, processhost.ErrStale) {
		return c.handle.ExpireControl(ctx, auth, r)
	}
	return err
}
