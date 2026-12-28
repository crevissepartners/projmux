package usage

import (
	"errors"
	"strings"
	"time"

	"github.com/crevissepartners/projmux/internal/core/usage"
	claudeadapter "github.com/crevissepartners/projmux/internal/core/usage/adapters/claude"
	"github.com/crevissepartners/projmux/internal/diagnostics"
)

// journal.go records usage collection failures in the private operations
// journal, so a provider that stopped refreshing is discoverable after the
// fact through `projmux diagnostics log` rather than only in the moment the
// warning scrolled past on stderr. The CLI and the public SDK share it.
//
// What reaches the journal is bounded by construction: the provider name and
// a closed failure enum. The adapter's own warning text — which is bounded but
// still upstream-shaped — is deliberately NOT copied into the record.

// CollectOutcome is one journal row of a collection: a provider, the source
// whose data the user is left with, and a closed failure token.
type CollectOutcome struct {
	Provider diagnostics.Provider
	Source   diagnostics.UsageSource
	Failure  diagnostics.UsageFailure
}

// CollectErrorOutcomes names what failed in a Manager collect result: the
// state lock, the history write and each adapter, in that order. An error that
// is none of these, and a nil error, name nothing.
func CollectErrorOutcomes(collectErr error, snapshots []usage.Snapshot) []CollectOutcome {
	var outcomes []CollectOutcome
	if errors.Is(collectErr, usage.ErrStateLockTimeout) {
		outcomes = append(outcomes, CollectOutcome{Provider: diagnostics.ProviderProjmux, Failure: diagnostics.UsageFailureStateLockTimeout})
	}
	if errors.Is(collectErr, usage.ErrHistoryWrite) {
		outcomes = append(outcomes, CollectOutcome{Provider: diagnostics.ProviderProjmux, Failure: diagnostics.UsageFailureHistoryWrite})
	}
	for _, adapterErr := range usage.AdapterErrors(collectErr) {
		provider := DiagnosticsProvider(adapterErr.Model)
		failure := diagnostics.UsageFailureCollect
		source := diagnostics.UsageSource("")
		if adapterErr.Partial() {
			failure = diagnostics.UsageFailureRowsSkipped
		} else if provider == diagnostics.ProviderClaude {
			failure = ClaudeCollectFailure(adapterErr.Err)
		}
		if snapshot, ok := usageDiagnosticSnapshot(snapshots, adapterErr.Model); ok {
			if adapterErr.Partial() {
				source = usageDiagnosticsSource(snapshot.Source)
			}
			if snapshot.StaleReason != "" {
				source = diagnostics.UsageSourceLastKnownGood
				failure = usageDiagnosticsReason(snapshot.StaleReason)
			}
		}
		outcomes = append(outcomes, CollectOutcome{Provider: provider, Source: source, Failure: failure})
	}
	return outcomes
}

// RecordCollectDiagnostics attributes a Manager collect result to the
// adapters that failed and appends one row per (provider, failure) tuple.
// A result that timed out on the usage state lock or could not write the
// history also appends one projmux row, whether or not adapter failures came
// joined with it. A failure that is none of these, such as a snapshot save,
// appends one projmux refresh-failed row.
// A nil error records nothing: a successful collection produces zero rows,
// unless a snapshot says it fell back to a secondary source.
//
// recorder is only called when there is a row to write, and a nil result
// records nothing. Journal writes are best-effort and intentionally have no
// return value — a failing journal must not change the result of the caller.
func RecordCollectDiagnostics(recorder func() *diagnostics.UsageRecorder, collectErr error, snapshots []usage.Snapshot, started time.Time) {
	outcomes := CollectErrorOutcomes(collectErr, snapshots)
	if collectErr != nil && len(outcomes) == 0 {
		outcomes = append(outcomes, CollectOutcome{Provider: diagnostics.ProviderProjmux, Failure: diagnostics.UsageFailureRefresh})
	}
	seenFallback := map[string]bool{}
	for _, snapshot := range snapshots {
		model := strings.ToLower(strings.TrimSpace(snapshot.Model))
		if snapshot.FallbackReason == "" || snapshot.StaleReason != "" || seenFallback[model] {
			continue
		}
		seenFallback[model] = true
		outcomes = append(outcomes, CollectOutcome{
			Provider: DiagnosticsProvider(model), Source: diagnostics.UsageSourceRollout,
			Failure: usageDiagnosticsReason(snapshot.FallbackReason),
		})
	}
	if len(outcomes) == 0 {
		return
	}
	journal := recorder()
	if journal == nil {
		return
	}
	for _, outcome := range outcomes {
		journal.RecordCollectOutcome(outcome.Provider, outcome.Source, outcome.Failure, started)
	}
}

// ClaudeCollectFailures maps each closed Claude failure class onto its journal
// token. Collect attaches exactly one class to a failing return, so the order
// only matters if that ever stops being true.
var ClaudeCollectFailures = []struct {
	Class   error
	Failure diagnostics.UsageFailure
}{
	{claudeadapter.ErrCredentialsUnavailable, diagnostics.UsageFailureCredentialsUnavailable},
	{claudeadapter.ErrCredentialsTokenEmpty, diagnostics.UsageFailureCredentialsTokenEmpty},
	{claudeadapter.ErrAuthRejected, diagnostics.UsageFailureAuthRejected},
	{claudeadapter.ErrRateLimited, diagnostics.UsageFailureRateLimited},
	{claudeadapter.ErrHTTPStatus, diagnostics.UsageFailureHTTPStatus},
	{claudeadapter.ErrNetwork, diagnostics.UsageFailureNetwork},
	{claudeadapter.ErrResponseInvalid, diagnostics.UsageFailureResponseInvalid},
}

// ClaudeCollectFailure names why a whole Claude collection failed. It matches
// the adapter's failure classes with errors.Is only, never the message text;
// an error without a class keeps the generic collect-failed token.
func ClaudeCollectFailure(err error) diagnostics.UsageFailure {
	for _, entry := range ClaudeCollectFailures {
		if errors.Is(err, entry.Class) {
			return entry.Failure
		}
	}
	return diagnostics.UsageFailureCollect
}

func usageDiagnosticSnapshot(snapshots []usage.Snapshot, model string) (usage.Snapshot, bool) {
	for _, snapshot := range snapshots {
		if strings.EqualFold(strings.TrimSpace(snapshot.Model), strings.TrimSpace(model)) {
			return snapshot, true
		}
	}
	return usage.Snapshot{}, false
}

func usageDiagnosticsSource(source usage.SnapshotSource) diagnostics.UsageSource {
	switch source {
	case usage.SourceAppServer:
		return diagnostics.UsageSourceAppServer
	case usage.SourceRollout:
		return diagnostics.UsageSourceRollout
	default:
		return ""
	}
}

func usageDiagnosticsReason(reason usage.SnapshotReason) diagnostics.UsageFailure {
	switch reason {
	case usage.ReasonAppServerUnavailable:
		return diagnostics.UsageFailureAppServerUnavailable
	case usage.ReasonAppServerUnsupported:
		return diagnostics.UsageFailureAppServerUnsupported
	case usage.ReasonAccountUnsupported:
		return diagnostics.UsageFailureAccountUnsupported
	case usage.ReasonAppServerTimeout:
		return diagnostics.UsageFailureAppServerTimeout
	case usage.ReasonAppServerProtocol:
		return diagnostics.UsageFailureAppServerProtocol
	case usage.ReasonAppServerDisconnected:
		return diagnostics.UsageFailureAppServerDisconnected
	default:
		return diagnostics.UsageFailureCollect
	}
}

// DiagnosticsProvider projects an adapter name onto the closed journal
// provider enum. Anything unrecognised becomes ProviderOther so an adapter
// name can never become free-form journal content.
func DiagnosticsProvider(model string) diagnostics.Provider {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "claude":
		return diagnostics.ProviderClaude
	case "codex":
		return diagnostics.ProviderCodex
	case "antigravity":
		return diagnostics.ProviderAntigravity
	default:
		return diagnostics.ProviderOther
	}
}
