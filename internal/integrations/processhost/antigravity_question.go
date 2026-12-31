package processhost

import (
	"encoding/json"
	"strings"

	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
)

// AntigravityQuestionDisplay projects only display text. IsOther already says
// free text is taken, so the companion field's own words are left out.
// Only the live host may map labels to ACP values.
func AntigravityQuestionDisplay(input json.RawMessage) (json.RawMessage, error) {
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
