package app

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/crevissepartners/projmux/internal/config"

	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/integrations/processquestions"
)

// claudeProcessControl projects stream tokens into the existing answer domains.
// Hooks never enter these stores for process launches. The caller supplies the
// existing configured windows; this seam neither selects policy nor opens UI.
type claudeProcessControl struct {
	attention                      *processAttentionProjection
	mu                             sync.Mutex
	handle                         *processhost.Handle
	binding                        processhost.Binding
	questions                      *agentquestion.Store
	approvals                      *agentapproval.Store
	questionWindow, approvalWindow time.Duration
	now                            func() time.Time
	records                        map[string]processhost.Request
	questionAnswering              func() config.AgentQuestionAnswering
	nativeQuestions                map[string]bool
}

// sync reconciles one bounded snapshot. All response writes go through the
// Handle's exact pending token, including concurrent callers and stale answers.
func (c *claudeProcessControl) sync(ctx context.Context) error {
	controlErr := c.syncControls(ctx)
	if c.handle == nil {
		return controlErr
	}
	// Durable attention writers must not hold up another control response.
	// Even a closed control authority still needs its terminal projection.
	attentionErr := c.attention.sync(c.handle, c.binding)
	if controlErr == nil {
		return attentionErr
	}
	if attentionErr == nil {
		return controlErr
	}
	return errors.Join(controlErr, attentionErr)
}

// syncControls returns processRunEnded from its authority check, which
// closes what the run asked. A check that could not be made changes nothing.
// Everything else that fails stays pending and undecided for the next
// synchronization, and is returned after the rest is synchronized.
func (c *claudeProcessControl) syncControls(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.handle == nil || c.questions == nil || c.approvals == nil || c.now == nil || c.questionWindow <= 0 || c.approvalWindow <= 0 {
		return errors.New("incomplete Claude process control")
	}
	snap, err := c.handle.Observe(c.binding)
	if err != nil {
		return err
	}
	authority := processhost.Authority{Binding: c.binding, Connection: snap.Connection, Session: snap.Session}
	if c.records == nil {
		c.records = make(map[string]processhost.Request)
	}
	if err = c.handle.ValidateAuthority(ctx, authority); processhost.Unjudged(err) {
		return notJudged(err)
	} else if err != nil {
		for id, request := range c.records {
			_ = c.closeRecord(id, request)
			_ = c.handle.Expire(authority, request)
			delete(c.records, id)
			delete(c.nativeQuestions, id)
		}
		return err
	}
	var retry savedControlsRetry
	pending := make(map[string]bool, len(snap.Pending))
	for _, request := range snap.Pending {
		id := processControlID(c.binding, request)
		pending[id] = true
		if _, known := c.records[id]; !known {
			if request.Kind == "question" && captureNativeQuestion(&c.nativeQuestions, id, c.questionAnswering) {
				c.records[id] = request
				continue
			}
			if retry.add(c.create(id, request)) {
				continue
			}
			c.records[id] = request
		}
		if c.nativeQuestions[id] {
			continue
		}
		if err = c.answer(ctx, authority, id, request); savedRecordGone(err) {
			// Any answer went with it: ask once more.
			err = c.create(id, request)
		}
		if errors.Is(err, processhost.ErrClosed) {
			return err
		}
		// A stale token judges only itself: the next synchronization's authority
		// check judges the run.
		if !processRunEnded(err) {
			retry.add(err)
		}
	}
	for id, request := range c.records {
		if !pending[id] || snap.State != "ready" {
			if err := c.closeRecord(id, request); err != nil && !c.nativeQuestions[id] {
				retry.add(err)
				continue
			}
			delete(c.records, id)
			delete(c.nativeQuestions, id)
		}
	}
	return retry.err()
}

// create saves a pending request as waiting for the operator.
func (c *claudeProcessControl) create(id string, request processhost.Request) error {
	created := c.now().UTC()
	if request.Kind == "question" {
		var input struct {
			Questions json.RawMessage `json:"questions"`
		}
		if json.Unmarshal(request.Input, &input) != nil {
			return errors.New("invalid Claude question input")
		}
		return createSavedQuestion(c.questions, agentquestion.Record{ID: id, AgentUID: c.binding.Agent, PaneUID: c.binding.Pane, SessionID: request.Session,
			Generation: c.binding.Generation, RequestID: request.ID, Questions: input.Questions, CreatedAt: created, Deadline: created.Add(c.questionWindow)})
	}
	return createSavedApproval(c.approvals, agentapproval.Record{ID: id, AgentUID: c.binding.Agent, PaneUID: c.binding.Pane, SessionID: request.Session,
		ToolName: request.Tool, ToolInput: request.Input, CreatedAt: created, Deadline: created.Add(c.approvalWindow)})
}

// answer hands a settled record to the provider. A request without its record
// has no answer; savedRecordGone then reports the error.
func (c *claudeProcessControl) answer(ctx context.Context, authority processhost.Authority, id string, request processhost.Request) error {
	if request.Kind == "question" {
		record, found, err := c.questions.Get(id)
		if err != nil {
			return &processquestions.UnreadableSavedError{Cause: err}
		}
		if !found {
			return agentquestion.ErrNotFound
		}
		if record.DirectPending() {
			return unreadableSaved(c.questions.ReopenDirect(record))
		}
		if record.State == agentquestion.StateAnswered {
			return c.respond(ctx, authority, request, processhost.Response{Answers: record.Answers})
		}
		if record.State.Terminal() {
			return c.handle.Expire(authority, request)
		}
		return nil
	}
	record, found, err := c.approvals.Get(id)
	if err != nil {
		return err
	}
	if !found {
		return agentapproval.ErrNotFound
	}
	switch record.State {
	case agentapproval.StateWaiting:
		return nil
	case agentapproval.StateAllowed:
		return c.respond(ctx, authority, request, processhost.Response{Allow: true})
	case agentapproval.StateDenied:
		return c.respond(ctx, authority, request, processhost.Response{Deny: claudePermissionDenyMessage})
	}
	return c.handle.Expire(authority, request)
}

func (c *claudeProcessControl) respond(ctx context.Context, authority processhost.Authority, request processhost.Request, response processhost.Response) error {
	return settleResponse(request, func() (processhost.Snapshot, error) { return c.handle.Observe(c.binding) }, c.handle.Respond(ctx, authority, request, response))
}

// closeRecord reports a question whose record was not closed, or an approval
// whose file could not be read to close it.
func (c *claudeProcessControl) closeRecord(id string, request processhost.Request) error {
	if request.Kind == "question" {
		return closeSavedQuestion(c.questions, id, agentquestion.CloseReasonHookCanceled)
	}
	return closeSavedApproval(c.approvals, id)
}
