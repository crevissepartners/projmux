package antigravity

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Permission is a session/request_permission with unambiguous one-shot
// choices. Keep the original tool update for the approval display.
type Permission struct {
	ToolCall          json.RawMessage
	ToolCallID, Title string
	allow, reject     string
}

// ParsePermission checks the session but does not grant authority to answer.
// The owner still has to fence the RPC ID, generation and live turn.
func ParsePermission(params json.RawMessage, session string) (Permission, bool) {
	var req struct {
		Session string          `json:"sessionId"`
		Tool    json.RawMessage `json:"toolCall"`
		Options []struct {
			ID   string `json:"optionId"`
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"options"`
	}
	var tool struct {
		ID    string `json:"toolCallId"`
		Title string `json:"title"`
	}
	if session == "" || !utf8.Valid(params) || !uniquePermissionKeys(json.NewDecoder(bytes.NewReader(params)), 0, "params") ||
		json.Unmarshal(params, &req) != nil || req.Session != session || json.Unmarshal(req.Tool, &tool) != nil || strings.TrimSpace(tool.ID) == "" {
		return Permission{}, false
	}
	p := Permission{ToolCall: req.Tool, ToolCallID: tool.ID, Title: tool.Title}
	seen := make(map[string]bool)
	for _, opt := range req.Options {
		if strings.ContainsRune(opt.ID, utf8.RuneError) || strings.TrimSpace(opt.ID) == "" || strings.TrimSpace(opt.Name) == "" || strings.TrimSpace(opt.Kind) == "" || seen[opt.ID] {
			return Permission{}, false
		}
		seen[opt.ID] = true
		switch opt.Kind {
		case "allow_once":
			if p.allow != "" {
				return Permission{}, false
			}
			p.allow = opt.ID
		case "reject_once":
			if p.reject != "" {
				return Permission{}, false
			}
			p.reject = opt.ID
		}
	}
	if p.allow == "" && p.reject == "" {
		return Permission{}, false
	}
	return p, true
}

// encoding/json accepts duplicate members and case aliases in structs.
// Refuse ambiguous instructions before decoding even nested tool inputs.
func uniquePermissionKeys(d *json.Decoder, depth int, scope string) bool {
	if depth > 64 {
		return false
	}
	d.UseNumber()
	t, err := d.Token()
	if err != nil {
		return false
	}
	if t != json.Delim('{') && t != json.Delim('[') {
		return true
	}
	seen := make(map[string]bool)
	for d.More() {
		childScope := ""
		if scope == "options" && t == json.Delim('[') {
			childScope = "option"
		}
		if t == json.Delim('{') {
			key, err := d.Token()
			name, ok := key.(string)
			if err != nil || !ok {
				return false
			}
			// Only typed fields have encoding/json's case folding.
			// Nested tool arguments are opaque, case-sensitive data.
			var fields []string
			switch scope {
			case "params":
				fields = []string{"sessionId", "toolCall", "options"}
			case "toolCall":
				fields = []string{"toolCallId", "title"}
			case "option":
				fields = []string{"optionId", "name", "kind"}
			}
			for _, field := range fields {
				if strings.EqualFold(name, field) {
					name = field
					childScope = field
					break
				}
			}
			if seen[name] {
				return false
			}
			seen[name] = true
		}
		if !uniquePermissionKeys(d, depth+1, childScope) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

type PermissionResult struct {
	Outcome struct {
		Outcome  string `json:"outcome"`
		OptionID string `json:"optionId,omitempty"`
	} `json:"outcome"`
}

func CancelPermission() PermissionResult {
	var result PermissionResult
	result.Outcome.Outcome = "cancelled"
	return result
}

// SelectOnce never falls back to a persistent grant or denial.
func (p Permission) SelectOnce(allow bool) (PermissionResult, bool) {
	id := p.reject
	if allow {
		id = p.allow
	}
	if id == "" {
		return CancelPermission(), false
	}
	var result PermissionResult
	result.Outcome.Outcome = "selected"
	result.Outcome.OptionID = id
	return result, true
}
