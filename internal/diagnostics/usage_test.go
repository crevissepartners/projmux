package diagnostics

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestUsageRecorderClosedOutcomeTable(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 8, 15, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		provider   Provider
		failure    UsageFailure
		wantLevel  string
		wantResult string
		wantKind   string
	}{
		{"claude hard failure", ProviderClaude, UsageFailureCollect, "error", "error", "runtime"},
		{"codex hard failure", ProviderCodex, UsageFailureCollect, "error", "error", "runtime"},
		{"antigravity rows skipped", ProviderAntigravity, UsageFailureRowsSkipped, "info", "success", ""},
		{"unknown provider projection", ProviderOther, UsageFailureRowsSkipped, "info", "success", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			writer := &recordingEventWriter{}
			recorder := NewUsageRecorder(writer, "usage-safe-run", "0.10.0", MuxBackend())
			recorder.now = func() time.Time { return now.Add(2 * time.Second) }
			recorder.RecordCollectFailure(test.provider, test.failure, now)

			events := writer.snapshot()
			if len(events) != 1 {
				t.Fatalf("events = %#v, want one", events)
			}
			event := events[0]
			if event.Component != "usage" || event.Event != "usage.collect.outcome" {
				t.Fatalf("event family = %q/%q", event.Component, event.Event)
			}
			if event.Provider != string(test.provider) || event.Failure != string(test.failure) {
				t.Fatalf("event tuple = %q/%q", event.Provider, event.Failure)
			}
			if event.Level != test.wantLevel || event.Result != test.wantResult || event.Kind != test.wantKind {
				t.Fatalf("event severity = %q/%q/%q, want %q/%q/%q", event.Level, event.Result, event.Kind, test.wantLevel, test.wantResult, test.wantKind)
			}
			if event.Message != "" || event.Code != "" || event.Operation != "" || event.Source != "" {
				t.Fatalf("event carried free-form or borrowed fields: %#v", event)
			}
			if event.DurationMS != 2000 {
				t.Fatalf("duration = %d, want 2000", event.DurationMS)
			}
			if _, err := sanitizeEvent(event, "/private/home"); err != nil {
				t.Fatalf("sanitizeEvent() error = %v", err)
			}
		})
	}
}

func TestUsageRecorderClosedSourceFallbackAndStaleReasons(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		source     UsageSource
		failure    UsageFailure
		wantLevel  string
		wantResult string
		wantKind   string
	}{
		{"rollout unsupported", UsageSourceRollout, UsageFailureAppServerUnsupported, "info", "success", ""},
		{"rollout api key", UsageSourceRollout, UsageFailureAccountUnsupported, "info", "success", ""},
		{"last known good disconnect", UsageSourceLastKnownGood, UsageFailureAppServerDisconnected, "error", "error", "runtime"},
		{"last known good timeout", UsageSourceLastKnownGood, UsageFailureAppServerTimeout, "error", "error", "runtime"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			writer := &recordingEventWriter{}
			recorder := NewUsageRecorder(writer, "usage-provenance", "0.10.0", MuxBackend())
			recorder.RecordCollectOutcome(ProviderCodex, test.source, test.failure, time.Now())
			events := writer.snapshot()
			if len(events) != 1 {
				t.Fatalf("events = %#v", events)
			}
			event := events[0]
			if event.Source != string(test.source) || event.Failure != string(test.failure) ||
				event.Level != test.wantLevel || event.Result != test.wantResult || event.Kind != test.wantKind {
				t.Fatalf("source-aware event = %#v", event)
			}
			if _, err := sanitizeEvent(event, "/private/home"); err != nil {
				t.Fatalf("closed usage event rejected: %v", err)
			}
		})
	}
}

// TestUsageRecorderClaudeWholeCollectFailureClasses pins each closed Claude
// whole-failure token: the same runtime error severity as collect-failed, a
// matching tuple, acceptance by the sanitizer and the store, and rejection of
// any variant with a source or an informational severity.
func TestUsageRecorderClaudeWholeCollectFailureClasses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		failure UsageFailure
		token   string
	}{
		{UsageFailureCredentialsUnavailable, "credentials-unavailable"},
		{UsageFailureCredentialsTokenEmpty, "credentials-token-empty"},
		{UsageFailureAuthRejected, "auth-rejected"},
		{UsageFailureRateLimited, "rate-limited"},
		{UsageFailureHTTPStatus, "http-status"},
		{UsageFailureNetwork, "network-error"},
		{UsageFailureResponseInvalid, "response-invalid"},
	}
	for _, test := range tests {
		t.Run(test.token, func(t *testing.T) {
			t.Parallel()
			if string(test.failure) != test.token {
				t.Fatalf("token = %q, want %q", test.failure, test.token)
			}
			if _, ok := allowedUsageFailures[test.token]; !ok {
				t.Fatalf("%q missing from allowedUsageFailures", test.token)
			}
			if !usageWholeCollectFailure(test.failure) {
				t.Fatalf("%q is not a whole collection failure", test.token)
			}

			writer := &recordingEventWriter{}
			recorder := NewUsageRecorder(writer, "usage-claude-class", "0.10.0", MuxBackend())
			recorder.RecordCollectOutcome(ProviderClaude, "", test.failure, time.Now())
			events := writer.snapshot()
			if len(events) != 1 {
				t.Fatalf("events = %#v, want one", events)
			}
			event := events[0]
			if event.Provider != string(ProviderClaude) || event.Failure != test.token || event.Source != "" ||
				event.Level != "error" || event.Result != "error" || event.Kind != "runtime" {
				t.Fatalf("classified event = %#v, want claude/%s error/error/runtime without source", event, test.token)
			}
			if !usageTupleMatches(event) {
				t.Fatalf("usageTupleMatches rejected %#v", event)
			}
			if _, err := sanitizeEvent(event, "/private/home"); err != nil {
				t.Fatalf("sanitizeEvent() error = %v", err)
			}

			store := NewStore(filepath.Join(t.TempDir(), "logs", LogFileName))
			if err := store.Append(event); err != nil {
				t.Fatalf("store append: %v", err)
			}
			stored, err := store.Read()
			if err != nil {
				t.Fatalf("store read: %v", err)
			}
			if len(stored) != 1 || stored[0].Failure != test.token || stored[0].Provider != string(ProviderClaude) ||
				stored[0].Level != "error" || stored[0].Result != "error" || stored[0].Kind != "runtime" || stored[0].Source != "" {
				t.Fatalf("store round trip = %#v", stored)
			}

			for name, mutate := range map[string]func(*Event){
				"informational severity": func(e *Event) { e.Level, e.Result, e.Kind = "info", "success", "" },
				"rollout source":         func(e *Event) { e.Source = string(UsageSourceRollout) },
				"last-known-good source": func(e *Event) { e.Source = string(UsageSourceLastKnownGood) },
				"free-form message":      func(e *Event) { e.Message = "claude: usage endpoint returned status 401" },
			} {
				variant := event
				mutate(&variant)
				if _, err := sanitizeEvent(variant, ""); err == nil {
					t.Fatalf("%s: sanitizeEvent accepted %#v", name, variant)
				}
			}
		})
	}
}

// TestUsageRecorderProjmuxFailuresAreRuntimeErrors pins the one tuple each
// failure projmux itself owns may take: projmux, no source, a runtime error. No
// adapter caused it, so no provider owns it, and the token is accepted with no
// other provider, source, or severity.
func TestUsageRecorderProjmuxFailuresAreRuntimeErrors(t *testing.T) {
	t.Parallel()

	for _, token := range []string{"state-lock-timeout", "history-write-failed", "refresh-failed"} {
		t.Run(token, func(t *testing.T) {
			t.Parallel()
			testUsageRecorderProjmuxFailure(t, token)
		})
	}
}

func testUsageRecorderProjmuxFailure(t *testing.T, token string) {
	t.Helper()
	if _, ok := allowedUsageFailures[token]; !ok {
		t.Fatalf("%q missing from allowedUsageFailures", token)
	}

	writer := &recordingEventWriter{}
	recorder := NewUsageRecorder(writer, "usage-state-lock", "0.10.0", MuxBackend())
	recorder.RecordCollectOutcome(ProviderProjmux, "", UsageFailure(token), time.Now())
	events := writer.snapshot()
	if len(events) != 1 {
		t.Fatalf("events = %#v, want one", events)
	}
	event := events[0]
	if event.Provider != string(ProviderProjmux) || event.Failure != token || event.Source != "" ||
		event.Level != "error" || event.Result != "error" || event.Kind != "runtime" {
		t.Fatalf("state lock event = %#v, want projmux/%s error/error/runtime without source", event, token)
	}
	if _, err := sanitizeEvent(event, "/private/home"); err != nil {
		t.Fatalf("sanitizeEvent() error = %v", err)
	}
	store := NewStore(filepath.Join(t.TempDir(), "logs", LogFileName))
	if err := store.Append(event); err != nil {
		t.Fatalf("store append: %v", err)
	}
	if stored, err := store.Read(); err != nil || len(stored) != 1 || stored[0].Provider != string(ProviderProjmux) || stored[0].Failure != token {
		t.Fatalf("store round trip = %#v, %v", stored, err)
	}

	for name, mutate := range map[string]func(*Event){
		"claude provider":        func(e *Event) { e.Provider = string(ProviderClaude) },
		"other provider":         func(e *Event) { e.Provider = string(ProviderOther) },
		"projmux collect-failed": func(e *Event) { e.Failure = string(UsageFailureCollect) },
		"projmux rows-skipped": func(e *Event) {
			e.Failure = string(UsageFailureRowsSkipped)
			e.Level, e.Result, e.Kind = "info", "success", ""
		},
		"projmux claude class":   func(e *Event) { e.Failure = string(UsageFailureAuthRejected) },
		"rollout source":         func(e *Event) { e.Source = string(UsageSourceRollout) },
		"last-known-good source": func(e *Event) { e.Source = string(UsageSourceLastKnownGood) },
		"informational severity": func(e *Event) { e.Level, e.Result, e.Kind = "info", "success", "" },
		"free-form message":      func(e *Event) { e.Message = "usage: timed out waiting for the snapshot state lock" },
	} {
		variant := event
		mutate(&variant)
		if _, err := sanitizeEvent(variant, ""); err == nil {
			t.Fatalf("%s: sanitizeEvent accepted %#v", name, variant)
		}
	}
}

// TestUsageEventShapeRejectsUnsafeVariants pins the closed schema: anything
// outside the (provider, failure) tuple, or a severity that does not match the
// failure class, is refused before it can be written.
func TestUsageEventShapeRejectsUnsafeVariants(t *testing.T) {
	t.Parallel()

	base := func() Event {
		return Event{
			At: "2026-08-15T09:00:00Z", Level: "error", Component: "usage", Event: "usage.collect.outcome",
			Result: "error", DurationMS: 1, RunID: "usage-safe-run", Version: "0.10.0", MuxBackend: "tmux",
			Kind: "runtime", Provider: string(ProviderClaude), Failure: string(UsageFailureCollect),
		}
	}
	if _, err := sanitizeEvent(base(), ""); err != nil {
		t.Fatalf("baseline usage event rejected: %v", err)
	}

	cases := map[string]func(*Event){
		"free-form message":     func(e *Event) { e.Message = "claude: 401 for token sk-ant-xyz" },
		"borrowed code":         func(e *Event) { e.Code = string(CodeSessionCreateFailed) },
		"borrowed operation":    func(e *Event) { e.Operation = string(OperationSessionCreate) },
		"borrowed source":       func(e *Event) { e.Source = string(ResourceSourceSampler) },
		"borrowed route":        func(e *Event) { e.Route = string(RouteQueue) },
		"borrowed ai kind":      func(e *Event) { e.AIKind = string(AIKindPayload) },
		"borrowed counts":       func(e *Event) { count := 1; e.ItemCount = &count },
		"unknown provider":      func(e *Event) { e.Provider = "future-provider" },
		"unknown failure":       func(e *Event) { e.Failure = "something-went-wrong" },
		"missing failure":       func(e *Event) { e.Failure = "" },
		"wrong component":       func(e *Event) { e.Component = "cli" },
		"hard failure as info":  func(e *Event) { e.Level, e.Result, e.Kind = "info", "success", "" },
		"partial as error":      func(e *Event) { e.Failure = string(UsageFailureRowsSkipped) },
		"ai provider not usage": func(e *Event) { e.Provider = string(ProviderTmuxBell) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			event := base()
			mutate(&event)
			if _, err := sanitizeEvent(event, ""); err == nil {
				t.Fatalf("sanitizeEvent accepted unsafe usage event: %#v", event)
			}
		})
	}
}

// TestUsageRecorderSuppressesRepeatedIdenticalTuples follows the notify/focus
// suppression contract: a persistent failure cannot fill the bounded journal,
// while a genuinely different tuple is still observable.
func TestUsageRecorderSuppressesRepeatedIdenticalTuples(t *testing.T) {
	t.Parallel()

	writer := &recordingEventWriter{}
	recorder := NewUsageRecorder(writer, "bounded-usage", "0.10.0", MuxBackend())
	for range 100 {
		recorder.RecordCollectFailure(ProviderClaude, UsageFailureCollect, time.Now())
	}
	if events := writer.snapshot(); len(events) != 1 {
		t.Fatalf("persistent failure events = %d, want one", len(events))
	}
	recorder.RecordCollectFailure(ProviderClaude, UsageFailureRowsSkipped, time.Now())
	recorder.RecordCollectFailure(ProviderCodex, UsageFailureCollect, time.Now())
	if events := writer.snapshot(); len(events) != 3 {
		t.Fatalf("distinct tuples = %d, want three total", len(events))
	}
}

// TestUsageRecorderAppendFailureIsBestEffort pins the lifecycle rule that a
// failing journal write never propagates into the observed command.
func TestUsageRecorderAppendFailureIsBestEffort(t *testing.T) {
	t.Parallel()

	writer := &recordingEventWriter{err: errors.New("journal unavailable")}
	recorder := NewUsageRecorder(writer, "failing-usage", "0.10.0", MuxBackend())
	recorder.RecordCollectFailure(ProviderClaude, UsageFailureCollect, time.Now())
	if events := writer.snapshot(); len(events) != 1 {
		t.Fatalf("append attempts = %d, want one", len(events))
	}

	var nilRecorder *UsageRecorder
	nilRecorder.RecordCollectFailure(ProviderClaude, UsageFailureCollect, time.Now())

	noWriter := NewUsageRecorder(nil, "no-writer", "0.10.0", MuxBackend())
	noWriter.RecordCollectFailure(ProviderCodex, UsageFailureCollect, time.Now())
}
