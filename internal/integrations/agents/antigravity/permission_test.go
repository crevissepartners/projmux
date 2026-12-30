package antigravity

import (
	"encoding/json"
	"strings"
	"testing"
)

const permissionExample = `{"sessionId":"s","toolCall":{"toolCallId":"tool","title":"Run","rawInput":{"command":"echo ok"}},"options":[
{"optionId":"permanent","name":"Accept","kind":"allow_always"},
{"optionId":"no","name":"Allow","kind":"reject_once"},
{"optionId":"한 번","name":"Deny","kind":"allow_once"},
{"optionId":"never","name":"Reject","kind":"reject_always"}]}`

func TestPermissionChoices(t *testing.T) {
	p, ok := ParsePermission([]byte(permissionExample), "s")
	if !ok || p.Title != "Run" || p.ToolCallID != "tool" || !strings.Contains(string(p.ToolCall), "echo ok") {
		t.Fatal(p)
	}
	for allow, id := range map[bool]string{true: "한 번", false: "no"} {
		result, ok := p.SelectOnce(allow)
		data, err := json.Marshal(result)
		if !ok || err != nil || string(data) != `{"outcome":{"outcome":"selected","optionId":"`+id+`"}}` {
			t.Fatal(string(data), err)
		}
	}
	data, err := json.Marshal(CancelPermission())
	if err != nil || string(data) != `{"outcome":{"outcome":"cancelled"}}` {
		t.Fatal(string(data), err)
	}
}

func TestPermissionMissingChoice(t *testing.T) {
	for allow, kind := range map[bool]string{true: "allow_once", false: "reject_once"} {
		p, ok := ParsePermission([]byte(strings.Replace(permissionExample, kind, "other", 1)), "s")
		if !ok {
			t.Fatal(kind)
		}
		if result, ok := p.SelectOnce(allow); ok || result != CancelPermission() {
			t.Fatal(result)
		}
		if _, ok := p.SelectOnce(!allow); !ok {
			t.Fatal("lost opposite option")
		}
	}
}

func TestPermissionRefusesAmbiguity(t *testing.T) {
	for _, pair := range [][2]string{
		{`"sessionId":"s"`, `"sessionId":"foreign"`},
		{`"toolCallId":"tool"`, `"toolCallId":""`},
		{`"name":"Accept"`, `"name":null`},
		{`"optionId":"no"`, `"optionId":"permanent"`},
		{`"optionId":"no"`, `"optionId":"x","optionId":"no"`},
		{`"kind":"allow_once"`, `"Kind":"allow_always","kind":"allow_once"`},
		{`"kind":"allow_once"`, `"Kind":"allow_always","kind":"allow_once"`},
		{"allow_always", "allow_once"}, {"reject_always", "reject_once"},
		{`"rawInput":`, `"rawInput":{},"rawInput":`},
		{`"options":`, `"options":[],"other":`},
	} {
		if _, ok := ParsePermission([]byte(strings.Replace(permissionExample, pair[0], pair[1], 1)), "s"); ok {
			t.Fatal(pair)
		}
	}
}

func TestPermissionCaseSensitiveToolInput(t *testing.T) {
	raw := strings.Replace(permissionExample, `"command":"echo ok"`, `"http_proxy":"one","HTTP_PROXY":"two"`, 1)
	if _, ok := ParsePermission([]byte(raw), "s"); !ok {
		t.Fatal("distinct tool input keys rejected")
	}
}
