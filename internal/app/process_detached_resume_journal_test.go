package app

import (
	"testing"

	"github.com/crevissepartners/projmux/internal/diagnostics"
)

// detachedRegistrationClassified reports whether a registration record may carry
// this classification: only a helper's ended-not-current names its proof.
func detachedRegistrationClassified(source, code, classification string) bool {
	if source != string(diagnostics.ClaudeRegistrationSourceHelper) ||
		code != "claude.registration."+string(diagnostics.ClaudeRegistrationEndedNotCurrent) {
		return false
	}
	switch diagnostics.ClaudeRegistrationEvidence(classification) {
	case diagnostics.ClaudeRegistrationEvidenceProviderProcess, diagnostics.ClaudeRegistrationEvidenceHostProcess,
		diagnostics.ClaudeRegistrationEvidenceLeaseSocket, diagnostics.ClaudeRegistrationEvidenceCoordinationSocket,
		diagnostics.ClaudeRegistrationEvidenceMessagingSocket, diagnostics.ClaudeRegistrationEvidenceHostSocket,
		diagnostics.ClaudeRegistrationEvidenceHostAnswer, diagnostics.ClaudeRegistrationEvidenceHostRegistration,
		diagnostics.ClaudeRegistrationEvidenceRegistryRoute:
		return true
	}
	return false
}

func TestDetachedJournalRegistrationClassification(t *testing.T) {
	const ended = "claude.registration.ended-not-current"
	for _, tc := range []struct {
		source, code, classification string
		want                         bool
	}{
		{"helper", ended, "provider-process", true},
		{"helper", ended, "registry-route", true},
		{"helper", ended, "", false},
		{"helper", ended, "lease-probe-stale", false},
		{"helper", "claude.registration.ended-context-done", "provider-process", false},
		{"helper", "claude.registration.ready", "provider-process", false},
		{"hook", ended, "provider-process", false},
	} {
		if got := detachedRegistrationClassified(tc.source, tc.code, tc.classification); got != tc.want {
			t.Errorf("%s %s %q = %v, want %v", tc.source, tc.code, tc.classification, got, tc.want)
		}
	}
}
