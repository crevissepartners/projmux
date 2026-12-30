package app

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"

	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// Save display text once. Only the live host may map labels to ACP values.
func agyQuestionDisplay(input json.RawMessage) (json.RawMessage, error) {
	var form antigravity.Form
	if json.Unmarshal(input, &form) != nil {
		return nil, agentquestion.ErrInvalidQuestions
	}
	prompts := make([]agentquestion.Question, 0, len(form.Questions))
	for i, q := range form.Questions {
		parts := []string{}
		if i == 0 {
			parts = append(parts, form.Message)
		}
		parts = append(parts, q.Title, q.Description)
		if q.Other != nil {
			parts = append(parts, q.Other.Title, q.Other.Description)
		}
		text := strings.TrimSpace(strings.Join(parts, "\n"))
		if text == "" {
			text = q.ID
		}
		prompt := agentquestion.Question{ID: q.ID, Question: text, MultiSelect: q.Multi, IsOther: q.Other != nil}
		for _, choice := range q.Choices {
			prompt.Options = append(prompt.Options, agentquestion.Option{Label: choice.Label})
		}
		prompts = append(prompts, prompt)
	}
	raw, err := json.Marshal(prompts)
	if err != nil {
		return nil, err
	}
	_, err = agentquestion.ParseCodexQuestions(raw)
	return raw, err
}

// Called under c.mu. Anchor the deadline before touching disk, even when
// the first save fails. Never extend it by recreating a missing record.
func (c *agyProcessControl) syncForm(ctx context.Context, auth processhost.Authority, id string, r processhost.Request) error {
	want, ok := c.forms[id]
	if !ok {
		raw, err := agyQuestionDisplay(r.Input)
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
