package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/diagnostics"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

// capturedEvidence keeps the lines a failure path would print.
type capturedEvidence struct {
	testing.TB
	lines []string
}

func (c *capturedEvidence) Helper()                 {}
func (c *capturedEvidence) Log(args ...any)         { c.lines = append(c.lines, fmt.Sprint(args...)) }
func (c *capturedEvidence) Logf(f string, a ...any) { c.lines = append(c.lines, fmt.Sprintf(f, a...)) }
func (c *capturedEvidence) output() string          { return strings.Join(c.lines, "\n") }

const (
	evidenceSource = "agent-source234"
	evidenceTarget = "agent-target234"
	evidencePaneID = "pane-target234"
)

// Each refusing step the product records must reach the failure log of the
// peer order test, written here by the product recorder into a real journal.
func TestDetachedPeerEvidencePrintsTheRefusingStep(t *testing.T) {
	t.Parallel()
	for _, stage := range []diagnostics.ClaudeHandoffRouteStage{
		diagnostics.ClaudeHandoffStageLeasePeerClosed, diagnostics.ClaudeHandoffStageRegistryUnreadable,
		diagnostics.ClaudeHandoffStageStoreRefused, diagnostics.ClaudeHandoffStageTargetNotCurrent,
		diagnostics.ClaudeHandoffStageReservationRefused, diagnostics.ClaudeHandoffStageProviderSocketStale,
		diagnostics.ClaudeHandoffStageProviderDialRefused, diagnostics.ClaudeHandoffStageProviderPeerMismatch,
		diagnostics.ClaudeHandoffStageDeadlinePassed,
	} {
		root := t.TempDir()
		store := intmetadata.NewStore(filepath.Join(root, "metadata", "registry.json"))
		journal := diagnostics.NewStore(filepath.Join(root, "logs", "operations.jsonl"))
		recorder := diagnostics.NewLifecycleRecorder(journal, "helper-run", "1.0.0", "tmux").ClaudeRegistration()
		recorder.Record(diagnostics.ClaudeRegistrationRecord{Source: diagnostics.ClaudeRegistrationSourceHelper,
			Reason: diagnostics.ClaudeRegistrationReady, Duration: time.Millisecond, AgentUID: evidenceTarget, PaneUID: evidencePaneID})
		recorder.RecordHandoffRoute(diagnostics.ClaudeHandoffRouteRecord{Side: diagnostics.ClaudeHandoffTargetUnproven,
			Peer: diagnostics.ClaudeHandoffPeerProcessClaude, AgentUID: evidenceTarget, Stage: stage})
		captured := &capturedEvidence{TB: t}
		logDetachedPeerPrewriteFailure(captured, processCreateCLI{store: store}, []byte(`{}`), "detached-third", evidenceSource, evidenceTarget, evidencePaneID)
		if got := captured.output(); !strings.Contains(got, `"Stage":"`+string(stage)+`"`) {
			t.Errorf("%s is not in the failure log: %s", stage, got)
		}
	}
}

// A line a reader cannot admit is counted by a closed reason. The rows before
// and after it stay, and nothing of the line is printed.
func TestClaudeEvidenceReadersKeepRowsBesideUnreadableLines(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "logs", "operations.jsonl")
	recorder := diagnostics.NewLifecycleRecorder(diagnostics.NewStore(path), "helper-run", "1.0.0", "tmux").ClaudeRegistration()
	recorder.Record(diagnostics.ClaudeRegistrationRecord{Source: diagnostics.ClaudeRegistrationSourceHelper,
		Reason: diagnostics.ClaudeRegistrationReady, Duration: time.Millisecond, AgentUID: evidenceTarget, PaneUID: evidencePaneID})
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The recorder never writes a wrongly paired proof, so two are made from
	// its records: an unregistered name on ended-not-current, and a registered
	// name on a reason that carries none.
	otherPath := filepath.Join(t.TempDir(), "logs", "operations.jsonl")
	diagnostics.NewLifecycleRecorder(diagnostics.NewStore(otherPath), "helper-run", "1.0.0", "tmux").ClaudeRegistration().Record(
		diagnostics.ClaudeRegistrationRecord{Source: diagnostics.ClaudeRegistrationSourceHelper,
			Reason: diagnostics.ClaudeRegistrationEndedNotCurrent, Evidence: diagnostics.ClaudeRegistrationEvidenceLeaseSocket,
			AgentUID: evidenceTarget, PaneUID: evidencePaneID})
	ended, err := os.ReadFile(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	unregisteredProof := strings.Replace(string(ended), `"lease-socket"`, `"private-proof"`, 1)
	proofOnReady := strings.Replace(string(good), "{", `{"classification":"lease-socket",`, 1)
	if unregisteredProof == string(ended) || proofOnReady == string(good) {
		t.Fatal("a wrongly paired record was not made")
	}
	bad := unregisteredProof + proofOnReady + "private-text\n" +
		`{"private-field":"private-text"}` + "\n" +
		`{"at":"private-text","at":"private-text"}` + "\n" +
		`{"at":null}` + "\n" +
		strings.Replace(string(good), "claude.registration.ready", "private-text", 1)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(bad); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	recorder.Record(diagnostics.ClaudeRegistrationRecord{Source: diagnostics.ClaudeRegistrationSourceHelper,
		Reason: diagnostics.ClaudeRegistrationEndedNotCurrent, Evidence: diagnostics.ClaudeRegistrationEvidenceLeaseSocket,
		AgentUID: evidenceTarget, PaneUID: evidencePaneID})
	file, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(`{"at":"private-text`); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}

	peer := &capturedEvidence{TB: t}
	store := intmetadata.NewStore(filepath.Join(root, "metadata", "registry.json"))
	logDetachedPeerPrewriteFailure(peer, processCreateCLI{store: store}, []byte(`{}`), "detached-third", evidenceSource, evidenceTarget, evidencePaneID)
	registration := &capturedEvidence{TB: t}
	logClaudeFailureRegistration(registration, path, before, evidenceTarget, evidencePaneID, time.Now(), time.Time{})

	for _, check := range []struct {
		name, output string
		want         []string
	}{
		{"peer", peer.output(), []string{`"Journal":"partial"`, `"Records":2`, `"Matched":2`, `"Code":"claude.registration.ready"`, `"Stage":"lease-socket"`,
			`"not-json-object":1`, `"unknown-field":1`, `"duplicate-field":1`, `"null-field":1`, `"record-refused: invalid claude registration code":1`, `"record-refused: invalid claude registration evidence":2`, `"unterminated-line":1`}},
		{"registration", registration.output(), []string{"state=partial records=2 matched=2", "code=claude.registration.ready proof=absent",
			"code=claude.registration.ended-not-current proof=lease-socket", "not-json-object:1", "unterminated-line:1"}},
	} {
		for _, want := range check.want {
			if !strings.Contains(check.output, want) {
				t.Errorf("%s reader does not print %s: %s", check.name, want, check.output)
			}
		}
		if strings.Contains(check.output, "private-") {
			t.Errorf("%s reader printed line content: %s", check.name, check.output)
		}
	}
}
