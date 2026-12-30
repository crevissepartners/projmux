package antigravity

import (
	"encoding/json"
	"unicode/utf8"
)

// FormResult never carries content for a decline or cancellation.
type FormResult struct {
	Action  string         `json:"action"`
	Content map[string]any `json:"content,omitempty"`
}

// AcceptForm maps one JSON array of display labels or text per question
// to ACP content. Only the host's retained FormInput may supply the schema.
// The optional companion uses its own key even if its text matches a label.
func AcceptForm(input json.RawMessage, answers map[string]string) (FormResult, bool) {
	var form Form
	if json.Unmarshal(input, &form) != nil || len(form.Questions) == 0 || len(answers) != len(form.Questions) {
		return FormResult{}, false
	}
	content := make(map[string]any, len(answers))
	budget := 16 << 10
	for _, q := range form.Questions {
		key := q.ID
		raw, present := answers[key]
		if q.Other != nil {
			if other, ok := answers[q.Other.ID]; ok {
				if present {
					return FormResult{}, false
				}
				key, raw = q.Other.ID, other
			}
		}
		budget -= len(raw)
		var labels []string
		if budget < 0 || !utf8.ValidString(raw) || json.Unmarshal([]byte(raw), &labels) != nil || len(labels) == 0 {
			return FormResult{}, false
		}
		if key != q.ID || len(q.Choices) == 0 {
			if len(labels) != 1 {
				return FormResult{}, false
			}
			text, ok := formText(labels[0])
			if !ok {
				return FormResult{}, false
			}
			content[key] = text
			continue
		}
		if (!q.Multi && len(labels) != 1) || len(labels) > len(q.Choices) {
			return FormResult{}, false
		}
		offered := make(map[string]string, len(q.Choices))
		for _, choice := range q.Choices {
			offered[choice.Label] = choice.Value
		}
		values := make([]string, len(labels))
		for i, label := range labels {
			value, ok := offered[label]
			if !ok {
				return FormResult{}, false
			}
			values[i] = value
			delete(offered, label)
		}
		if q.Multi {
			content[key] = values
		} else {
			content[key] = values[0]
		}
	}
	return FormResult{Action: "accept", Content: content}, true
}
