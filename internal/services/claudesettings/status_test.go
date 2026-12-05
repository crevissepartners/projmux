package claudesettings

import (
	"errors"
	"io/fs"
	"testing"
)

func TestEventStatus(t *testing.T) {
	question := `{"matcher":"AskUserQuestion","hooks":[{"type":"command","command":"x # ` + QuestionManagedMarker + `"}]}`
	permission := `{"hooks":[{"type":"command","command":"x # ` + PermissionManagedMarker + `"}]}`
	cases := []struct {
		name, content, event string
		state                HookState
		reason               string
	}{
		{"blank", " \n", EventPreToolUse, HookMissing, ""},
		{"null", "null", EventPreToolUse, HookMissing, ""},
		{"empty object", "{}", EventPermissionRequest, HookMissing, ""},
		{"byte order mark", "\ufeff{}", EventPreToolUse, HookUnknown, ReasonSettingsInvalid},
		{"comment", "// c\n{}", EventPreToolUse, HookUnknown, ReasonSettingsInvalid},
		{"array", "[]", EventPreToolUse, HookUnknown, ReasonSettingsInvalid},
		{"hooks null", `{"hooks":null}`, EventPreToolUse, HookUnknown, ReasonHooksInvalid},
		{"hooks array", `{"hooks":[]}`, EventPreToolUse, HookUnknown, ReasonHooksInvalid},
		{"event object", `{"hooks":{"PreToolUse":{}}}`, EventPreToolUse, HookUnknown, ReasonEventNotArray},
		{"event null", `{"hooks":{"PreToolUse":null}}`, EventPreToolUse, HookMissing, ""},
		{"question", `{"hooks":{"PreToolUse":[` + question + `]}}`, EventPreToolUse, HookInstalled, ""},
		{"question under another matcher", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"` + QuestionManagedMarker + `"}]}]}}`, EventPreToolUse, HookMissing, ""},
		{"permission", `{"hooks":{"PermissionRequest":["skipped",` + permission + `]}}`, EventPermissionRequest, HookInstalled, ""},
		{"not a command hook", `{"hooks":{"PermissionRequest":[{"hooks":[{"type":"prompt","command":"` + PermissionManagedMarker + `"}]}]}}`, EventPermissionRequest, HookMissing, ""},
		{"other event malformed", `{"hooks":{"Stop":{},"PreToolUse":["x"],"PermissionRequest":[` + permission + `]}}`, EventPermissionRequest, HookInstalled, ""},
	}
	for _, c := range cases {
		state, reason := EventStatus("settings.json", c.event, func(string) ([]byte, error) { return []byte(c.content), nil })
		if state != c.state || reason != c.reason {
			t.Errorf("%s: %q %q, want %q %q", c.name, state, reason, c.state, c.reason)
		}
	}
	for err, want := range map[error]string{fs.ErrNotExist: ReasonSettingsMissing, errors.New("denied"): ReasonSettingsUnreadable} {
		state, reason := EventStatus("settings.json", EventPreToolUse, func(string) ([]byte, error) { return nil, err })
		if state != HookUnknown || reason != want {
			t.Errorf("%v: %q %q, want unknown %q", err, state, reason, want)
		}
	}
	if HasStatus("Stop") || !HasStatus(EventPreToolUse) || !HasStatus(EventPermissionRequest) {
		t.Fatal("events with a status")
	}
}
