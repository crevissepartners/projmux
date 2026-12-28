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

// closeRecord reports a question whose record was not closed, or an approval
// whose file could not be read to close it.
func (c *codexProcessControl) closeRecord(id string, r processhost.Request) error {
	if r.Kind == "question" {
		return closeSavedQuestion(c.questions, id, agentquestion.CloseReasonTurnEnded)
	}
	return closeSavedApproval(c.approvals, id)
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

// syncControls returns processRunEnded from its route check, which closes
// what the run asked. A check of a live run that could not be made changes
// nothing. Everything else that fails stays pending and undecided for the next
// synchronization, and is returned after the rest is synchronized.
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
		// An ended provider needs no route: its records are closed either way.
		if processhost.Unjudged(err) && (snap.State == "starting" || snap.State == "ready") {
			return notJudged(err)
		}
		snap.State = "unknown"
		captureErr := c.captureAsyncSnapshot(snap)
		if savedQuestionsRetryable(captureErr) {
			captureErr = nil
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
		return errors.Join(err, captureErr)
	}
	snap, err := e.handle.Observe(e.binding)
	if err != nil {
		return err
	}
	var retry savedControlsRetry
	retry.add(c.captureAsyncSnapshot(snap))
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
			if retry.add(c.create(id, r)) {
				continue
			}
			c.records[id] = r
		}

		if c.nativeQuestions[id] {
			continue
		}
		if err = c.answer(ctx, id, r); savedRecordGone(err) {
			// Any answer went with it: ask once more.
			err = c.create(id, r)
		}
		if errors.Is(err, processhost.ErrClosed) {
			return err
		}
		// A stale token judges only itself: the next synchronization's route
		// check judges the run.
		if !processRunEnded(err) {
			retry.add(err)
		}
	}
	for id, r := range c.records {
		if !pending[id] {
			if err := c.closeRecord(id, r); err != nil && !c.nativeQuestions[id] {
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
func (c *codexProcessControl) create(id string, r processhost.Request) error {
	var n codexappserver.Notification
	if json.Unmarshal(r.Input, &n) != nil {
		return errors.New("invalid codex process request")
	}
	created := c.now().UTC()
	e := c.endpoint
	if r.Kind == "question" {
		var params struct {
			Questions json.RawMessage `json:"questions"`
		}
		if json.Unmarshal(n.Params, &params) != nil {
			return errors.New("invalid codex question input")
		}
		return createSavedQuestion(c.questions, agentquestion.Record{ID: id, Provider: "codex", AgentUID: e.binding.Agent, PaneUID: e.binding.Pane, SessionID: r.Session, Generation: e.binding.Generation, RequestID: r.ID, Questions: params.Questions, CreatedAt: created, Deadline: created.Add(c.questionWindow)})
	}
	return createSavedApproval(c.approvals, agentapproval.Record{ID: id, AgentUID: e.binding.Agent, PaneUID: e.binding.Pane, SessionID: r.Session, ToolName: r.Tool, ToolInput: n.Params, CreatedAt: created, Deadline: created.Add(c.approvalWindow)})
}

// answer hands a settled record to the provider. A request without its record
// has no answer; savedRecordGone then reports the error.
func (c *codexProcessControl) answer(ctx context.Context, id string, r processhost.Request) error {
	e := c.endpoint
	observe := func() (processhost.Snapshot, error) { return e.handle.Observe(e.binding) }
	if r.Kind == "question" {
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
			selections, err := processCodexSelections(record)
			if err != nil {
				return err
			}
			return settleResponse(r, observe, e.handle.RespondQuestion(ctx, e.authority(), r, selections))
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
		return settleResponse(r, observe, e.handle.RespondApproval(ctx, e.authority(), r, decision))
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
