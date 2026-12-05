package claudesettings

// HookState says whether the settings hold an event's managed entry.
type HookState string

const (
	HookInstalled HookState = "installed"
	HookMissing   HookState = "missing"
	HookUnknown   HookState = "unknown"
)

// The closed set of reasons a state is HookUnknown.
const (
	ReasonSettingsMissing    = "settings-missing"
	ReasonSettingsUnreadable = "settings-unreadable"
	ReasonSettingsInvalid    = "settings-invalid"
	ReasonHooksInvalid       = "hooks-invalid"
	ReasonEventNotArray      = "event-not-array"
)

// statusEntries is what integration writes for each event with a status: the
// marker its command carries and, when not empty, the entry's matcher.
var statusEntries = map[string]struct{ marker, matcher string }{
	EventPreToolUse:        {QuestionManagedMarker, QuestionHookMatcher},
	EventPermissionRequest: {PermissionManagedMarker, ""},
}

// HasStatus reports whether EventStatus judges event.
func HasStatus(event string) bool {
	_, ok := statusEntries[event]
	return ok
}

// EventStatus reads the settings file at path and judges event's managed
// entry only: other events' shapes and the hook catalog are not looked at.
// reason is set only with HookUnknown. event must satisfy HasStatus.
func EventStatus(path, event string, readFile func(string) ([]byte, error)) (state HookState, reason string) {
	want := statusEntries[event]
	content, exists, err := ReadState(path, readFile)
	if err != nil {
		return HookUnknown, ReasonSettingsUnreadable
	}
	if !exists {
		return HookUnknown, ReasonSettingsMissing
	}
	settings, err := ParseSettings(content, path)
	if err != nil {
		return HookUnknown, ReasonSettingsInvalid
	}
	hooks, err := SettingsHooks(settings, false)
	if err != nil {
		return HookUnknown, ReasonHooksInvalid
	}
	entries, ok := hooks[event].([]any)
	if hooks[event] != nil && !ok {
		return HookUnknown, ReasonEventNotArray
	}
	for _, entryValue := range entries {
		entry, _ := entryValue.(map[string]any)
		if want.matcher != "" && entry["matcher"] != want.matcher {
			continue
		}
		commands, _ := entry["hooks"].([]any)
		for _, hookValue := range commands {
			if hook, _ := hookValue.(map[string]any); isManagedCommand(hook, want.marker) {
				return HookInstalled, ""
			}
		}
	}
	return HookMissing, ""
}
