package antigravity

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FormInput accepts the flat qN / qN_other forms emitted by agy.
// Reject the whole request rather than dropping an unsupported constraint.
// Keep transport IDs and provider metadata out of the control token.
func FormInput(params json.RawMessage, session string) (json.RawMessage, bool) {
	const limit = 16 << 10
	if session == "" || len(params) > limit || !utf8.Valid(params) || !uniquePermissionKeys(json.NewDecoder(bytes.NewReader(params)), 0, "") {
		return nil, false
	}
	var req map[string]json.RawMessage
	var sid, mode, message, tool string
	if json.Unmarshal(params, &req) != nil || req["requestId"] != nil || req["url"] != nil || req["elicitationId"] != nil ||
		json.Unmarshal(req["sessionId"], &sid) != nil || sid != session ||
		json.Unmarshal(req["mode"], &mode) != nil || mode != "form" ||
		json.Unmarshal(req["message"], &message) != nil || strings.TrimSpace(message) == "" || strings.ContainsRune(message, utf8.RuneError) {
		return nil, false
	}
	if id := req["toolCallId"]; id != nil && !bytes.Equal(id, []byte("null")) && (json.Unmarshal(id, &tool) != nil || strings.TrimSpace(tool) == "") {
		return nil, false
	}
	form, ok := parseForm(message, req["requestedSchema"])
	if !ok {
		return nil, false
	}
	raw, err := json.Marshal(form)
	if err != nil || len(raw) > limit {
		return nil, false
	}
	return raw, true
}

// Form is the owner-local input. The provider's option values are not
// labels: retain both so an answer never depends on display text alone.
type Form struct {
	Message   string         `json:"message"`
	Questions []FormQuestion `json:"questions"`
}

type FormQuestion struct {
	FormField
	Choices []FormChoice `json:"choices,omitempty"`
	Multi   bool         `json:"multi,omitempty"`
	Other   *FormField   `json:"other,omitempty"`
}

type FormField struct {
	ID          string `json:"id"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type FormChoice struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type formObject map[string]any

func (obj formObject) only(keys ...string) bool {
	for key := range obj {
		if !slices.Contains(keys, key) {
			return false
		}
	}
	return true
}

func formText(value any) (string, bool) {
	s, ok := value.(string)
	return s, ok && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, utf8.RuneError)
}

func parseForm(message string, raw json.RawMessage) (Form, bool) {
	var schema formObject
	if json.Unmarshal(raw, &schema) != nil || schema["type"] != "object" || !schema.only("type", "properties", "required") {
		return Form{}, false
	}
	fields, ok := schema["properties"].(map[string]any)
	if !ok || len(fields) == 0 || len(fields) > 32 {
		return Form{}, false
	}
	required := map[string]bool{}
	if value, exists := schema["required"]; exists {
		names, ok := value.([]any)
		if !ok {
			return Form{}, false
		}
		for _, name := range names {
			id, ok := name.(string)
			if !ok || required[id] || fields[id] == nil {
				return Form{}, false
			}
			required[id] = true
		}
	}
	form := Form{Message: message}
	for n := 1; n <= 16 && len(fields) > 0; n++ {
		id := "q" + strconv.Itoa(n)
		q, ok := parseQuestion(id, fields[id])
		if !ok {
			return Form{}, false
		}
		q.Required = required[id]
		delete(fields, id)
		otherID := id + "_other"
		if value, exists := fields[otherID]; exists {
			other, ok := parseQuestion(otherID, value)
			if !ok || required[otherID] || q.Required || len(q.Choices) == 0 || len(other.Choices) != 0 {
				return Form{}, false
			}
			q.Other = &other.FormField
			delete(fields, otherID)
		}
		form.Questions = append(form.Questions, q)
	}
	return form, len(fields) == 0
}

func parseQuestion(id string, value any) (FormQuestion, bool) {
	obj, ok := value.(map[string]any)
	if !ok || !formObject(obj).only("type", "title", "description", "oneOf", "items") {
		return FormQuestion{}, false
	}
	q := FormQuestion{FormField: FormField{ID: id}}
	for key, out := range map[string]*string{"title": &q.Title, "description": &q.Description} {
		if v, exists := obj[key]; exists {
			if *out, ok = formText(v); !ok {
				return FormQuestion{}, false
			}
		}
	}
	options, one := obj["oneOf"]
	items, array := obj["items"]
	switch obj["type"] {
	case "string":
		if array {
			return FormQuestion{}, false
		}
		if !one {
			return q, true
		}
	case "array":
		list, ok := items.(map[string]any)
		if one || !ok || !formObject(list).only("anyOf") {
			return FormQuestion{}, false
		}
		q.Multi = true
		options = list["anyOf"]
	default:
		return FormQuestion{}, false
	}
	choices, ok := options.([]any)
	if !ok || len(choices) == 0 || len(choices) > 32 {
		return FormQuestion{}, false
	}
	labels, values := map[string]bool{}, map[string]bool{}
	for _, v := range choices {
		item, ok := v.(map[string]any)
		if !ok || !formObject(item).only("const", "title") {
			return FormQuestion{}, false
		}
		label, hasLabel := formText(item["title"])
		value, hasValue := formText(item["const"])
		if !hasLabel || !hasValue || labels[strings.TrimSpace(label)] || values[value] {
			return FormQuestion{}, false
		}
		labels[strings.TrimSpace(label)] = true
		values[value] = true
		q.Choices = append(q.Choices, FormChoice{Label: label, Value: value})
	}
	return q, true
}
