package antigravity

import (
	"strings"
	"testing"
)

func TestFormInput(t *testing.T) {
	const good = `{"sessionId":"s","mode":"form","toolCallId":"tool","message":"Pick","requestedSchema":{"type":"object","properties":{"q1":{"type":"string","oneOf":[{"const":"r","title":"Red"}]},"q1_other":{"type":"string"}}}}`
	if _, ok := FormInput([]byte(strings.Replace(good, `"tool"`, "null", 1)), "s"); !ok {
		t.Fatal("null toolCallId")
	}
	if _, ok := FormInput([]byte(`{"sessionId":"s","mode":"form","message":"Pick","requestedSchema":{"type":"object","properties":{}}}`), "s"); ok {
		t.Fatal("empty properties")
	}
	raw, ok := FormInput([]byte(good), "s")
	if !ok || strings.Contains(string(raw), "toolCallId") || !strings.Contains(string(raw), "q1_other") {
		t.Fatal(string(raw))
	}
	for _, change := range [][2]string{
		{`"s"`, `"other"`}, {`"form"`, `"url"`}, {`"tool"`, `""`}, {`"Pick"`, `" "`},
		{`"object"`, `"array"`}, {`"q1_other"`, `"q1"`}, {`"properties"`, `"missing"`},
		{`"mode"`, `"requestId":7,"mode"`}, {`"mode"`, `"url":"https://example.org","mode"`},
		{"Pick", strings.Repeat("<", 3000)}, {"Pick", strings.Repeat("x", 16<<10)},
	} {
		if _, ok := FormInput([]byte(strings.Replace(good, change[0], change[1], 1)), "s"); ok {
			t.Fatal(change[0])
		}
	}
}
