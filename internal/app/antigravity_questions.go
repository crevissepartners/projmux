package app

import (
	"context"
	"errors"
	"reflect"
	"sort"

	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// Called under c.mu. Anchor the deadline before touching disk, even when
// the first save fails. Never extend it by recreating a missing record.
func (c *agyProcessControl) syncForm(ctx context.Context, auth processhost.Authority, id string, r processhost.Request) error {
	want, ok := c.forms[id]
	if !ok {
		raw, err := processhost.AntigravityQuestionDisplay(r.Input)
		if err != nil {
			return c.handle.ExpireControl(ctx, auth, r)
		}
		now := c.now().UTC()
		want = agentquestion.Record{ID: id, Provider: aiModeAntigravity, AgentUID: c.binding.Agent, PaneUID: c.binding.Pane, Generation: c.binding.Generation, SessionID: r.Session, RequestID: r.ID, Questions: raw, CreatedAt: now, UpdatedAt: now, State: agentquestion.StateWaiting, Deadline: now.Add(c.questionWindow)}
		if c.forms == nil {
			c.forms = make(map[string]agentquestion.Record)
		}
		c.forms[id] = want
	}
	if !c.now().Before(want.Deadline) {
		return c.handle.ExpireControl(ctx, auth, r)
	}
	saved, found, err := c.questions.Get(id)
	if err != nil {
		return unreadableSaved(err)
	}
	if !found {
		return createSavedQuestion(c.questions, want)
	}
	// Reopening a definite non-write advances UpdatedAt, not the deadline.
	want.UpdatedAt = saved.UpdatedAt
	if !reflect.DeepEqual(saved, want) {
		return c.handle.ExpireControl(ctx, auth, r)
	}
	return nil
}

func (c *agyProcessControl) closeForms(pending map[string]bool) error {
	var retry savedControlsRetry
	for id := range c.forms {
		if !pending[id] && !retry.add(closeSavedQuestion(c.questions, id, agentquestion.CloseReasonTurnEnded)) {
			delete(c.forms, id)
		}
	}
	return retry.err()
}

// Serialize the direct claim, write and settlement with synchronization.
// A pending direct receipt must never look like a closed form to syncForm.
func (c *agyProcessControl) exactQuestions(ctx context.Context, q processQuestionRequest) ([]ExactProcessQuestion, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if q.Binding != c.binding {
		return nil, processhost.ErrStale
	}
	snap, err := c.handle.Observe(c.binding)
	if err != nil {
		return nil, err
	}
	auth := processhost.Authority{Binding: c.binding, Session: snap.Session, Connection: snap.Connection}
	if err := c.handle.ValidateAuthority(ctx, auth); err != nil {
		return nil, err
	}
	var views []ExactProcessQuestion
	var unreadable error
	for _, token := range snap.Pending {
		if token.Kind != "question" {
			continue
		}
		id := processControlID(c.binding, token)
		if !q.isList() && id != q.QuestionID {
			continue
		}
		if raw := q.agyToken; raw != nil && (raw.Authority != auth || !reflect.DeepEqual(raw.Token.request(), token) || raw.Turn != "" && raw.Turn != token.Turn) {
			return nil, processhost.ErrStale
		}
		// A request can precede the owner's next synchronization. Save it here
		// first, so a list never shows a form that cannot be answered yet.
		if err := c.syncForm(ctx, auth, id, token); q.isList() && savedQuestionsUnreadable(err) {
			unreadable = err
			continue
		} else if err != nil {
			return nil, err
		}
		want, ok := c.forms[id]
		if !ok {
			// It could not be displayed, so synchronization canceled it.
			if q.isList() {
				continue
			}
			return nil, processhost.ErrStale
		}
		saved, found, err := c.questions.Get(id)
		if err != nil {
			return nil, unreadableSaved(err)
		}
		if !found {
			return nil, processhost.ErrBusy
		}
		want.UpdatedAt = saved.UpdatedAt
		if !reflect.DeepEqual(saved, want) || !c.now().Before(want.Deadline) {
			if q.isList() {
				continue
			}
			return nil, processhost.ErrStale
		}
		prompts, err := saved.ParsedQuestions()
		if err != nil {
			return nil, err
		}
		if q.isList() {
			views = append(views, ExactProcessQuestion{QuestionID: id, Policy: "projmux", Delivery: "held-question", CanAnswer: true, CanDecline: true, Prompts: prompts, State: saved.State, Deadline: &saved.Deadline})
			continue
		}
		response, err := agyFormResponse(q, prompts, token)
		if err != nil {
			return nil, err
		}
		receipt, err := c.questions.BeginDirect(saved)
		if err != nil {
			return nil, err
		}
		err = c.handle.RespondControl(ctx, auth, token, response)
		settled := settleDirect(c.questions, receipt, token, func() (processhost.Snapshot, error) { return c.handle.Observe(c.binding) }, err)
		if errors.Is(err, processhost.ErrInvalidAnswer) {
			err = agentquestion.ErrInvalidAnswer
		}
		return nil, errors.Join(err, settled)
	}
	if !q.isList() {
		return nil, processhost.ErrStale
	}
	sort.Slice(views, func(i, j int) bool { return views[i].QuestionID < views[j].QuestionID })
	return views, unreadable
}

func agyFormResponse(q processQuestionRequest, prompts []agentquestion.Question, token processhost.Request) (processhost.Response, error) {
	invalid := processhost.Response{}
	var response processhost.Response
	switch {
	case q.agyToken != nil:
		r := q.agyToken
		if r.Decision != "" || r.Selections != nil || r.Prompt != "" || r.MessageRef != "" || r.Operation != "" || r.PauseGoal || r.Response.Allow {
			return invalid, agentquestion.ErrInvalidAnswer
		}
		response = r.Response
	case q.Action == "decline" && len(q.Selections) == 0:
		response.Deny = "decline"
	case q.Action != "":
		return invalid, agentquestion.ErrInvalidAnswer
	default:
		answers, err := agentquestion.BuildCodexAnswers(prompts, q.Selections)
		if err != nil {
			return invalid, err
		}
		for i, p := range prompts {
			s := q.Selections[i]
			if !s.HasText && s.Text != "" {
				return invalid, agentquestion.ErrInvalidAnswer
			}
			if s.HasText && p.IsOther {
				answers[p.ID+"_other"] = answers[p.ID]
				delete(answers, p.ID)
			}
		}
		response.Answers = answers
	}
	if response.Deny == "decline" && response.Answers == nil {
		return response, nil
	}
	if _, ok := antigravity.AcceptForm(token.Input, response.Answers); !ok || response.Deny != "" {
		return invalid, agentquestion.ErrInvalidAnswer
	}
	return response, nil
}
