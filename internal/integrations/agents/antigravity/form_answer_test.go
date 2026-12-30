package antigravity

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

func TestFormAnswer(t *testing.T) {
	input, ok := FormInput([]byte(`{"sessionId":"s","mode":"form","message":"Pick","requestedSchema":{"type":"object","properties":{
 "q1":{"type":"string","oneOf":[{"const":"r","title":"Red"},{"const":"b","title":"Blue"}]},
 "q1_other":{"type":"string"},
 "q2":{"type":"array","items":{"anyOf":[{"const":"a","title":"A"},{"const":"b","title":"B"}]}},
 "q3":{"type":"string"}}}}`), "s")
	if !ok {
		t.Fatal("fixture")
	}
	good := map[string]string{"q1": `["Blue"]`, "q2": `["B","A"]`, "q3": `[" name "]`}
	check := func(answers map[string]string, want string) {
		t.Helper()
		result, ok := AcceptForm(input, answers)
		raw, err := json.Marshal(result)
		if !ok || err != nil || string(raw) != want {
			t.Fatal(string(raw), err)
		}
	}
	check(good, `{"action":"accept","content":{"q1":"b","q2":["b","a"],"q3":" name "}}`)
	check(map[string]string{"q1_other": `["Blue"]`, "q2": `["A"]`, "q3": `["가"]`}, `{"action":"accept","content":{"q1_other":"Blue","q2":["a"],"q3":"가"}}`)
	for _, change := range [][2]string{
		{"q1", `["b"]`}, {"q1", `["Red","Blue"]`}, {"q1", `"Blue"`}, {"q1", `[null]`}, {"q1", `[]`},
		{"q2", `["A","A"]`}, {"q2", `["A","C"]`}, {"q2", `null`},
		{"q3", `["x","y"]`}, {"q3", `[" "]`}, {"q3", `["x\ud800"]`}, {"q3", `["` + strings.Repeat("x", 16<<10) + `"]`},
		{"q1_other", `["other"]`}, {"q4", `["x"]`},
	} {
		answers := maps.Clone(good)
		answers[change[0]] = change[1]
		if _, ok := AcceptForm(input, answers); ok {
			t.Error(change[0])
		}
	}
	delete(good, "q2")
	if _, ok := AcceptForm(input, good); ok {
		t.Fatal("missing answer")
	}
	good["q1_other"] = `["custom"]`
	if _, ok := AcceptForm(input, good); ok {
		t.Fatal("ambiguous answer")
	}
}
