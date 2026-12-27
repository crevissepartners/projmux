package app

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"strings"

	"github.com/crevissepartners/projmux/internal/diagnostics"
)

// claudeEvidenceRecords returns, in file order, every record of a journal that
// the product's own decoder admits. A line it cannot admit is counted under a
// closed reason and never hides the others. No line content reaches a reason.
func claudeEvidenceRecords(data []byte) (events []diagnostics.Event, skipped map[string]int) {
	skipped = map[string]int{}
	knownKeys := map[string]bool{}
	eventType := reflect.TypeFor[diagnostics.Event]()
	for i := 0; i < eventType.NumField(); i++ {
		key, _, _ := strings.Cut(eventType.Field(i).Tag.Get("json"), ",")
		if key != "" && key != "-" {
			knownKeys[key] = true
		}
	}
	for line := range bytes.SplitAfterSeq(data, []byte("\n")) {
		switch {
		case len(line) == 0:
		case line[len(line)-1] != '\n':
			skipped["unterminated-line"]++
		default:
			event, reason := claudeEvidenceRecord(line[:len(line)-1], knownKeys)
			if reason != "" {
				skipped[reason]++
				continue
			}
			events = append(events, event)
		}
	}
	return events, skipped
}

// claudeEvidenceRecord decodes one line. The decoder alone would take unknown,
// duplicate, and null fields, so the line's fields are checked first.
func claudeEvidenceRecord(line []byte, knownKeys map[string]bool) (diagnostics.Event, string) {
	fields := json.NewDecoder(bytes.NewReader(line))
	opening, err := fields.Token()
	if err != nil || opening != json.Delim('{') {
		return diagnostics.Event{}, "not-json-object"
	}
	keys := map[string]bool{}
	for fields.More() {
		key, err := fields.Token()
		name, named := key.(string)
		var value json.RawMessage
		switch {
		case err != nil || !named:
			return diagnostics.Event{}, "not-json-object"
		case !knownKeys[name]:
			return diagnostics.Event{}, "unknown-field"
		case keys[name]:
			return diagnostics.Event{}, "duplicate-field"
		case fields.Decode(&value) != nil:
			return diagnostics.Event{}, "not-json-object"
		case bytes.Equal(bytes.TrimSpace(value), []byte("null")):
			return diagnostics.Event{}, "null-field"
		}
		keys[name] = true
	}
	ending, err := fields.Token()
	if err != nil || ending != json.Delim('}') || fields.Decode(new(any)) != io.EOF {
		return diagnostics.Event{}, "not-json-object"
	}
	var raw diagnostics.Event
	if json.Unmarshal(line, &raw) != nil {
		return diagnostics.Event{}, "field-type-mismatch"
	}
	event, err := diagnostics.DecodeRecord(line, "", nil)
	switch {
	case err == nil:
		return event, ""
	// These two families refuse with fixed messages that quote no value, so the
	// message itself names the refusing check.
	case raw.Event == "agent.claude.registration" || raw.Event == "agent.message.claude-handoff-route":
		return diagnostics.Event{}, "record-refused: " + err.Error()
	default:
		return diagnostics.Event{}, "record-refused"
	}
}
