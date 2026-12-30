package antigravity

import (
	"encoding/json"
	"strconv"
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

func TestFormQuestions(t *testing.T) {
	const input = `{"sessionId":"s","mode":"form","message":"Choose colors","requestedSchema":{"type":"object","required":["q3"],"properties":{
 "q3":{"type":"string","title":"Name"},
 "q2":{"type":"array","title":"Accent","items":{"anyOf":[{"const":"v2","title":"Blue"},{"const":"v1","title":"Red"}]}},
 "q1_other":{"type":"string","title":"Other","description":"New color"},
 "q1":{"type":"string","title":"Base","description":"Choose one","oneOf":[{"const":"r","title":"Red"}]}
 }}}`
	raw, ok := FormInput([]byte(input), "s")
	var f Form
	if !ok || json.Unmarshal(raw, &f) != nil || len(f.Questions) != 3 || f.Message != "Choose colors" {
		t.Fatal(string(raw))
	}
	first, second, last := f.Questions[0], f.Questions[1], f.Questions[2]
	if first.ID != "q1" || first.Title != "Base" || first.Description != "Choose one" || first.Multi || first.Other == nil || first.Other.ID != "q1_other" || first.Other.Description != "New color" || len(first.Choices) != 1 || first.Choices[0].Value != "r" {
		t.Fatal(first)
	}
	if second.ID != "q2" || !second.Multi || len(second.Choices) != 2 || second.Choices[0] != (FormChoice{Label: "Blue", Value: "v2"}) || second.Choices[1].Label != "Red" {
		t.Fatal(second)
	}
	if last.ID != "q3" || !last.Required || last.Multi || last.Other != nil || len(last.Choices) != 0 {
		t.Fatal(last)
	}
	for _, change := range [][2]string{
		{`"Choose colors"`, `"a\ud800"`},
		{`,"oneOf":[{"const":"r","title":"Red"}]`, ""},
		{`"title":"Other"`, `"title":"Other","oneOf":[{"const":"x","title":"X"}]`},
		{`"title":"Accent"`, `"title":"Accent","oneOf":[]`},
		{`"anyOf":`, `"unknown":true,"anyOf":`},
		{`"const":"r"`, `"const":"r","unknown":true`},
		{"q1_other", "q2_other_missing"}, {"q1_other", "q3_other"}, {"q2", "q02"}, {"q2", "q4"},
		{`"v2"`, `"v1"`}, {`"Blue"`, `" Red "`}, {`"Blue"`, `""`}, {`"v2"`, `null`},
		{`"const":"r"`, `"const":false`}, {`"const":"r"`, `"const":"\ud800"`},
		{`"title":"Name"`, `"title":"Name","format":"password"`},
		{`"q3"]`, `"q3","q3"]`}, {`"q3"]`, `"q1_other"]`}, {`"q3"]`, `"q1"]`}, {`"q3"]`, `"bad"]`},
		{`"array"`, `"string"`}, {`"anyOf"`, `"oneOf"`}, {`"oneOf"`, `"OneOf"`}, {`"string"`, `"number"`},
		{`[{"const":"r","title":"Red"}]`, `[]`}, {`"required"`, `"unknown"`},
	} {
		if _, ok := FormInput([]byte(strings.Replace(input, change[0], change[1], 1)), "s"); ok {
			t.Error(change)
		}
	}
}

func TestFormLimits(t *testing.T) {
	const start = `{"sessionId":"s","mode":"form","message":"Choose","requestedSchema":{"type":"object","properties":{`
	var fields, choices []string
	for i := 1; i <= 33; i++ {
		n := strconv.Itoa(i)
		fields = append(fields, `"q`+n+`":{"type":"string"}`)
		choices = append(choices, `{"const":"v`+n+`","title":"label`+n+`"}`)
	}
	for _, n := range []int{16, 17} {
		raw, ok := FormInput([]byte(start+strings.Join(fields[:n], ",")+`}}}`), "s")
		if ok != (n == 16) {
			t.Fatal(n)
		}
		if ok {
			var form Form
			if json.Unmarshal(raw, &form) != nil || len(form.Questions) != 16 || form.Questions[9].ID != "q10" {
				t.Fatal(form)
			}
		}
	}
	for _, n := range []int{32, 33} {
		if _, ok := FormInput([]byte(start+`"q1":{"type":"string","oneOf":[`+strings.Join(choices[:n], ",")+`]}}}}`), "s"); ok != (n == 32) {
			t.Fatal(n)
		}
	}
}
