package antigravity

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// FormInput checks the session-scoped envelope only. The owner must
// validate individual fields before presenting a form or accepting answers.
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
		json.Unmarshal(req["message"], &message) != nil || strings.TrimSpace(message) == "" {
		return nil, false
	}
	if id := req["toolCallId"]; id != nil && !bytes.Equal(id, []byte("null")) && (json.Unmarshal(id, &tool) != nil || strings.TrimSpace(tool) == "") {
		return nil, false
	}
	var schema, fields map[string]json.RawMessage
	var kind string
	if json.Unmarshal(req["requestedSchema"], &schema) != nil || json.Unmarshal(schema["type"], &kind) != nil || kind != "object" ||
		json.Unmarshal(schema["properties"], &fields) != nil || len(fields) == 0 || len(fields) > 32 {
		return nil, false
	}
	raw, err := json.Marshal(map[string]json.RawMessage{"message": req["message"], "requestedSchema": req["requestedSchema"]})
	if err != nil || len(raw) > limit {
		return nil, false
	}
	return raw, true
}
