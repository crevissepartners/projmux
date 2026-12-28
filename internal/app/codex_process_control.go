package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/crevissepartners/projmux/internal/config"

	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/integrations/processquestions"
)

// This bridge projects only the host's exact stream requests. Hooks never
// register requests; existing stores own answer windows and terminal states.
type codexProcessControl struct {
	attention                      *processAttentionProjection
	mu                             sync.Mutex
	endpoint                       *codexProcessEndpoint
	questions                      *agentquestion.Store
	approvals                      *agentapproval.Store
	questionWindow, approvalWindow time.Duration
	now                            func() time.Time
	records                        map[string]processhost.Request
	questionAnswering              func() config.AgentQuestionAnswering
	nativeQuestions                map[string]bool
}

// closeRecord reports a question whose record was not closed.
func (c *codexProcessControl) closeRecord(id string, r processhost.Request) error {
	if r.Kind == "question" {
		return closeSavedQuestion(c.questions, id, agentquestion.CloseReasonTurnEnded)
	}
	_, _ = c.approvals.Close(id, agentapproval.CloseReasonCanceled)
	return nil
}
func (c *codexProcessControl) sync(ctx context.Context) error {
	controlErr := c.syncControls(ctx)
	if c.endpoint == nil {
		return controlErr
	}
	// Durable attention writers must not hold up another control response.
	// Even a closed control authority still needs its terminal projection.
	attentionErr := c.attention.sync(c.endpoint.handle, c.endpoint.binding)
	if controlErr == nil {
		return attentionErr
	}
	if attentionErr == nil {
		return controlErr
	}
	return errors.Join(controlErr, attentionErr)
}

// syncControls returns a savedQuestionsRetryable error, after everything else is
// synchronized, when a saved question file cannot be read: its questions stay
// pending, unanswered and unexpired, for the next synchronization.
func (c *codexProcessControl) syncControls(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.endpoint == nil || c.questions == nil || c.approvals == nil || c.now == nil || c.questionWindow <= 0 || c.approvalWindow <= 0 {
		return errors.New("incomplete codex process control")
	}
	if c.records == nil {
		c.records = make(map[string]processhost.Request)
	}
	e := c.endpoint
	if _, err := e.route(ctx); err != nil {
		snap, observeErr := e.handle.Observe(e.binding)
		if observeErr != nil {
			return errors.Join(err, observeErr)
		}
		snap.State = "unknown"
		if captureErr := c.captureAsyncSnapshot(snap); captureErr != nil && !savedQuestionsUnreadable(captureErr) {
			return errors.Join(err, captureErr)
		}
		for id, r := range c.records {
			if r.Kind == "async-question" {
				delete(c.records, id)
				continue
			}
			_ = c.closeRecord(id, r)
			_ = e.handle.Expire(e.authority(), r)
			delete(c.records, id)
			delete(c.nativeQuestions, id)
		}
		return err
	}
	snap, err := e.handle.Observe(e.binding)
	if err != nil {
		return err
	}
	var retry error
	if err = c.captureAsyncSnapshot(snap); savedQuestionsUnreadable(err) {
		retry = err
	} else if err != nil {
		return err
	}
	pending := make(map[string]bool, len(snap.Pending))
	for id, r := range c.records {
		if r.Kind == "async-question" {
			pending[id] = true
		}
	}
	for _, r := range snap.Pending {
		id := processControlID(e.binding, r)
		pending[id] = true
		if _, known := c.records[id]; !known {
			if r.Kind == "question" && captureNativeQuestion(&c.nativeQuestions, id, c.questionAnswering) {
				c.records[id] = r
				continue
			}
			captured, createErr := c.create(id, r)
			if savedQuestionsUnreadable(createErr) {
				retry = createErr
				continue
			}
			if createErr != nil {
				return createErr
			}
			if !captured {
				continue
			}
			c.records[id] = r
		}

		if c.nativeQuestions[id] {
			continue
		}
		if err = c.answer(ctx, id, r); savedQuestionsUnreadable(err) {
			retry = err
		} else if err != nil && !errors.Is(err, processhost.ErrStale) {
			return err
		}
	}
	for id, r := range c.records {
		if !pending[id] {
			if err := c.closeRecord(id, r); err != nil && !c.nativeQuestions[id] {
				if !savedQuestionsRetryable(err) {
					return err
				}
				retry = err
				continue
			}
			delete(c.records, id)
			delete(c.nativeQuestions, id)
		}
	}
	return retry
}
func (c *codexProcessControl) create(id string, r processhost.Request) (bool, error) {
	var n codexappserver.Notification
	if json.Unmarshal(r.Input, &n) != nil {
		return false, errors.New("invalid codex process request")
	}
	created := c.now().UTC()
	e := c.endpoint
	if r.Kind == "question" {
		var params struct {
			Questions json.RawMessage `json:"questions"`
		}
		if json.Unmarshal(n.Params, &params) != nil {
			return false, errors.New("invalid codex question input")
		}
		_, err := c.questions.Create(agentquestion.Record{ID: id, Provider: "codex", AgentUID: e.binding.Agent, PaneUID: e.binding.Pane, SessionID: r.Session, Generation: e.binding.Generation, RequestID: r.ID, Questions: params.Questions, CreatedAt: created, Deadline: created.Add(c.questionWindow)})
		return err == nil, unreadableSaved(err)
	}
	_, err := c.approvals.Create(agentapproval.Record{ID: id, AgentUID: e.binding.Agent, PaneUID: e.binding.Pane, SessionID: r.Session, ToolName: r.Tool, ToolInput: n.Params, CreatedAt: created, Deadline: created.Add(c.approvalWindow)})
	if errors.Is(err, agentapproval.ErrCommittedNotSynced) {
		return true, nil
	}
	return err == nil, err
}
func (c *codexProcessControl) answer(ctx context.Context, id string, r processhost.Request) error {
	e := c.endpoint
	if r.Kind == "question" {
		record, found, err := c.questions.Get(id)
		if err != nil {
			return &processquestions.UnreadableSavedError{Cause: err}
		}
		if !found {
			return agentquestion.ErrNotFound
		}
		if record.State == agentquestion.StateAnswered {
			selections, err := processCodexSelections(record)
			if err != nil {
				return err
			}
			return e.handle.RespondQuestion(ctx, e.authority(), r, selections)
		}
		if record.State.Terminal() {
			return e.handle.Expire(e.authority(), r)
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
	if record.State == agentapproval.StateAllowed || record.State == agentapproval.StateDenied {
		var n codexappserver.Notification
		if err = json.Unmarshal(r.Input, &n); err != nil {
			return err
		}
		envelope, ok, err := codexappserver.DecodeApprovalEnvelope(n)
		if err != nil {
			return err
		}
		if !ok {
			return processhost.ErrStale
		}
		decision, ok := codexPermissionDecision(record.State == agentapproval.StateAllowed, envelope.Decisions)
		if !ok {
			return processhost.ErrStale
		}
		return e.handle.RespondApproval(ctx, e.authority(), r, decision)
	}
	if record.State != agentapproval.StateWaiting {
		return e.handle.Expire(e.authority(), r)
	}
	return nil
}
func processCodexSelections(record agentquestion.Record) (map[int]agentquestion.Selection, error) {
	questions, err := record.ParsedQuestions()
	if err != nil {
		return nil, err
	}
	selections := make(map[int]agentquestion.Selection, len(questions))
	for i, q := range questions {
		var values []string
		if json.Unmarshal([]byte(record.Answers[q.ID]), &values) != nil || len(values) == 0 {
			return nil, agentquestion.ErrInvalidAnswer
		}
		labels := len(q.Options) > 0 && slices.ContainsFunc(q.Options, func(o agentquestion.Option) bool { return o.Label == values[0] })
		if labels {
			selections[i] = agentquestion.Selection{Labels: values}
		} else if len(values) == 1 {
			selections[i] = agentquestion.Selection{Text: values[0], HasText: true}
		} else {
			return nil, agentquestion.ErrInvalidAnswer
		}
	}
	return selections, nil
}
