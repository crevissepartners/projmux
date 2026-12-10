package usage

// display.go holds the rules that decide what the usage displays show: which
// saved snapshots the status bar HUD and the usage popup list, in what order,
// under which labels, and how old the cache is. Text layout and colors stay
// with the renderers.

import (
	"strconv"
	"strings"
	"time"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/usage"
)

// ErrorSummary compacts a usage load error for display. The limit is in bytes.
func ErrorSummary(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		return "unknown"
	}
	if len(msg) > 72 {
		return msg[:69] + "..."
	}
	return msg
}

// HUDVisibility answers whether the HUD shows a provider (window "") or one of
// its windows (the window's capability key).
type HUDVisibility func(provider aiprovider.ID, window string) bool

// HUDPreferences is the HUD visibility by lower-case usage model. A model
// absent from Providers or Windows is not filtered by that map; a window
// absent from a listed model's Windows is hidden.
type HUDPreferences struct {
	Providers map[string]bool
	Windows   map[string]map[usage.Window]bool
}

func capabilityModel(provider HUDProviderCapability) string {
	return strings.ToLower(strings.TrimSpace(provider.Model))
}

// DefaultHUDPreferences is the visibility when nothing is saved: every
// provider on and each window at its capability default.
func DefaultHUDPreferences() HUDPreferences {
	prefs := HUDPreferences{
		Providers: make(map[string]bool),
		Windows:   make(map[string]map[usage.Window]bool),
	}
	for _, provider := range HUDProviderCapabilities() {
		model := capabilityModel(provider)
		prefs.Providers[model] = true
		prefs.Windows[model] = make(map[usage.Window]bool, len(provider.Windows))
		for _, window := range provider.Windows {
			prefs.Windows[model][window.Window] = config.NormalizeStatusbarVisibility(string(window.DefaultVisibility)) == config.StatusbarVisibilityOn
		}
	}
	return prefs
}

// SavedHUDPreferences is the visibility saved in the Settings files below
// paths. A provider leaf that cannot be read leaves the provider on; a window
// leaf that cannot be read keeps its default.
func SavedHUDPreferences(paths config.Paths) HUDPreferences {
	prefs := DefaultHUDPreferences()
	for _, provider := range HUDProviderCapabilities() {
		model := capabilityModel(provider)
		providerState, err := config.LoadLayeredStatusbarVisibility(paths.StatusbarAgentUsageProviderVisibilityFile(string(provider.ID)), paths.StatusbarDefaultsFile(), config.StatusbarVisibilityOn)
		prefs.Providers[model] = err != nil || providerState.Effective == config.StatusbarVisibilityOn
		for _, window := range provider.Windows {
			state, err := config.LoadLayeredStatusbarVisibility(paths.StatusbarAgentUsageWindowVisibilityFile(string(provider.ID), window.Key), paths.StatusbarDefaultsFile(), window.DefaultVisibility)
			if err == nil {
				prefs.Windows[model][window.Window] = state.Effective == config.StatusbarVisibilityOn
			}
		}
	}
	return prefs
}

// HUDPreferencesFrom asks visible once per provider and once per window, in
// capability order.
func HUDPreferencesFrom(visible HUDVisibility) HUDPreferences {
	prefs := HUDPreferences{
		Providers: make(map[string]bool),
		Windows:   make(map[string]map[usage.Window]bool),
	}
	for _, provider := range HUDProviderCapabilities() {
		model := capabilityModel(provider)
		prefs.Providers[model] = visible(provider.ID, "")
		prefs.Windows[model] = make(map[usage.Window]bool, len(provider.Windows))
		for _, window := range provider.Windows {
			prefs.Windows[model][window.Window] = visible(provider.ID, window.Key)
		}
	}
	return prefs
}

// HUDSnapshots returns the windows the status bar HUD draws from snaps, in the
// order it draws them: the projected 5h and weekly windows under prefs, with
// placeholder rows dropped. It leaves snaps unchanged.
func HUDSnapshots(snaps []usage.Snapshot, prefs HUDPreferences) []usage.Snapshot {
	projected := FilterHUDProjection(ProjectHUDSnapshots(snaps), prefs)
	byKey := make(map[string]usage.Snapshot, len(projected))
	for _, s := range projected {
		byKey[s.Model+"\x00"+string(s.Window)] = s
	}
	out := make([]usage.Snapshot, 0, len(projected))
	for _, model := range HUDModelOrder(projected) {
		for _, window := range []usage.Window{usage.Window5h, usage.WindowWeekly} {
			if s, ok := byKey[model+"\x00"+string(window)]; ok && !IsHUDPlaceholder(s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// HUDModelOrder lists the models that have a drawable row, in HUD order:
// claude, then codex, then any other model as the sorted snapshots first name
// it.
func HUDModelOrder(snaps []usage.Snapshot) []string {
	seen := make(map[string]bool)
	order := make([]string, 0, 2)
	for _, s := range usage.SortedSnapshots(snaps) {
		if IsHUDPlaceholder(s) || seen[s.Model] {
			continue
		}
		seen[s.Model] = true
		order = append(order, s.Model)
	}
	out := make([]string, 0, len(order))
	listed := make(map[string]bool, 2)
	for _, model := range []string{"claude", "codex"} {
		if seen[model] {
			out = append(out, model)
			listed[model] = true
		}
	}
	for _, model := range order {
		if !listed[model] {
			out = append(out, model)
		}
	}
	return out
}

// IsHUDPlaceholder reports a row that stands for "no data" rather than a
// genuine 0%.
func IsHUDPlaceholder(s usage.Snapshot) bool {
	return s.Pct == 0 && s.ResetsAt.IsZero() && s.Limit == 0 && s.Window != usage.WindowContext && s.Window != usage.WindowQuota
}

// FilterHUDProjection drops the projected rows that prefs hides.
func FilterHUDProjection(projected []usage.Snapshot, prefs HUDPreferences) []usage.Snapshot {
	if len(projected) == 0 {
		return nil
	}
	out := make([]usage.Snapshot, 0, len(projected))
	for _, snapshot := range projected {
		model := strings.ToLower(strings.TrimSpace(snapshot.Model))
		if enabled, known := prefs.Providers[model]; known && !enabled {
			continue
		}
		if windows, known := prefs.Windows[model]; known {
			if enabled, supported := windows[snapshot.Window]; !supported || !enabled {
				continue
			}
		}
		out = append(out, snapshot)
	}
	return out
}

// ProjectHUDSnapshots derives the ambient HUD input without mutating the
// lossless snapshot/cache identity used by account-inspection surfaces. The
// explicit HUD capability seam admits Claude/Codex fixed 5h/weekly rows.
// Named quotas, context and providers without a declared capability (including
// cached rows from removed adapters) stay outside. A bucket does not exclude a
// row: each provider and window keeps one row, chosen among Codex buckets by
// preferHUDSnapshot, so an unfamiliar bucket is shown when it is the only one.
func ProjectHUDSnapshots(snaps []usage.Snapshot) []usage.Snapshot {
	projected := make([]usage.Snapshot, 0, len(snaps))
	direct := make(map[string]usage.Snapshot)
	key := func(snapshot usage.Snapshot) string {
		return strings.ToLower(strings.TrimSpace(snapshot.Model)) + "\x00" + string(snapshot.Window)
	}
	for _, snapshot := range snaps {
		if !directHUDWindowSupported(snapshot.Model, snapshot.Window) {
			continue
		}
		k := key(snapshot)
		current, exists := direct[k]
		if !exists || preferHUDSnapshot(snapshot, current) {
			direct[k] = snapshot
		}
	}
	for _, snapshot := range direct {
		projected = append(projected, snapshot)
	}
	return usage.SortedSnapshots(projected)
}

// preferHUDSnapshot makes multi-bucket Codex projection deterministic. The
// canonical codex bucket is the upstream historical view; an empty legacy
// bucket is next, then opaque buckets sort lexically. The CLI retains every
// bucket, so the selected HUD value/source always has one exact CLI row.
func preferHUDSnapshot(candidate, current usage.Snapshot) bool {
	if !strings.EqualFold(strings.TrimSpace(candidate.Model), "codex") {
		return false
	}
	rank := func(bucket string) int {
		switch bucket {
		case "codex":
			return 0
		case "":
			return 1
		default:
			return 2
		}
	}
	candidateRank, currentRank := rank(candidate.Bucket), rank(current.Bucket)
	if candidateRank != currentRank {
		return candidateRank < currentRank
	}
	return candidate.Bucket < current.Bucket
}

// directHUDWindowSupported is the source half of the explicit projection
// seam. Claude/Codex publish canonical fixed windows directly.
func directHUDWindowSupported(model string, window usage.Window) bool {
	for _, capability := range HUDProviderCapabilities() {
		if !strings.EqualFold(capability.Model, strings.TrimSpace(model)) {
			continue
		}
		for _, candidate := range capability.Windows {
			if candidate.Window == window {
				return true
			}
		}
	}
	return false
}

// CodexCompactQualifier is a closed presentation mapping. StaleReason wins
// because it describes the current freshness of a retained row. A rollout is
// called fallback when its closed fallback reason is present. Malformed,
// legacy, or future combinations use that same conservative fallback identity
// rather than masquerading as native or expanding the closed compact
// vocabulary; full surfaces retain the exact typed provenance.
func CodexCompactQualifier(snapshot usage.Snapshot) string {
	if snapshot.StaleReason != "" {
		return "stale"
	}
	if snapshot.Source == usage.SourceAppServer && snapshot.FallbackReason == "" {
		return ""
	}
	return "fallback"
}

// FallbackProvenance reports whether snapshot is the Codex fallback lane:
// exactly the rows CodexCompactQualifier classifies as fallback (rollout,
// blank, malformed, or future non-stale provenance). Non-Codex providers never
// carry it.
func FallbackProvenance(snapshot usage.Snapshot) bool {
	return strings.EqualFold(strings.TrimSpace(snapshot.Model), "codex") && CodexCompactQualifier(snapshot) == "fallback"
}

// SnapshotWindowLabel distinguishes fixed windows, conversation context, and
// opaque account-quota IDs without inventing a cadence alias for the latter.
func SnapshotWindowLabel(snapshot usage.Snapshot) string {
	if snapshot.Window == usage.WindowQuota {
		label := "quota/" + boundedOpaqueDisplayID(snapshot.Bucket, 24)
		if native := snapshot.RateLimit; native != nil && native.Label != nil && *native.Label != "" {
			label += " · " + boundedOpaqueDisplayID(*native.Label, 24)
		}
		if quota := snapshot.NamedQuota; quota != nil && quota.Scope != nil && quota.Scope.Model != nil {
			label += " · " + boundedOpaqueDisplayID(quota.Scope.Model.DisplayName, 24)
		}
		if quota := snapshot.NamedQuota; quota != nil && !quota.IsActive {
			label += " [inactive]"
		}
		return TruncateDisplayRunes(label, 72)
	}
	label := string(snapshot.Window)
	if snapshot.Bucket != "" {
		label += "/" + boundedOpaqueDisplayID(snapshot.Bucket, 24)
	}
	if native := snapshot.RateLimit; native != nil && native.Label != nil && *native.Label != "" {
		label += " · " + boundedOpaqueDisplayID(*native.Label, 24)
	}
	return TruncateDisplayRunes(label, 72)
}

func boundedOpaqueDisplayID(id string, maxRunes int) string {
	return TruncateDisplayRunes(bucketDisplayID(id), maxRunes)
}

// TruncateDisplayRunes cuts value to maxRunes runes, ending a cut value with
// an ellipsis.
func TruncateDisplayRunes(value string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	if maxRunes == 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}

// bucketDisplayID escapes control characters and quotes without changing the
// opaque ID stored in Snapshot.Bucket. Removing only the surrounding JSON
// quotes keeps ordinary IDs compact while keeping escaped and literal text
// distinct (newline -> `\n`, backslash+n -> `\\n`).
func bucketDisplayID(id string) string {
	quoted := strconv.QuoteToGraphic(id)
	if len(quoted) >= 2 {
		return strings.ReplaceAll(quoted[1:len(quoted)-1], "#", `\x23`)
	}
	return strings.ReplaceAll(quoted, "#", `\x23`)
}

// PopupSnapshots is the snapshots the usage popup lists, in its order.
func PopupSnapshots(snaps []usage.Snapshot) []usage.Snapshot {
	snaps = usage.SortedSnapshots(snaps)
	out := make([]usage.Snapshot, 0, len(snaps))
	for _, s := range snaps {
		if s.Window == usage.WindowContext {
			continue
		}
		// Inactive named quotas remain lossless in the cache and CLI surfaces,
		// but are not useful popup rows. Aggregate 5h/weekly snapshots have no
		// NamedQuota, so their zero-value IsActive cannot hide them here.
		if s.NamedQuota != nil && !s.NamedQuota.IsActive {
			continue
		}
		if s.Pct == 0 && s.ResetsAt.IsZero() && s.Limit == 0 && s.Window != usage.WindowQuota {
			continue
		}
		out = append(out, s)
	}
	return out
}

// The two places the cache's last sync time can come from.
const (
	SyncSourceLastCollect = "last collect"
	SyncSourceCacheMTime  = "cache mtime"
)

// CacheSync is when the cache was last synced and where that time comes from:
// the latest collection, else the cache file's modification time. Both are
// zero when neither is known.
func CacheSync(lastCollect map[string]time.Time, cacheMTime time.Time) (time.Time, string) {
	var latest time.Time
	for _, t := range lastCollect {
		if t.After(latest) {
			latest = t
		}
	}
	if !latest.IsZero() {
		return latest, SyncSourceLastCollect
	}
	if !cacheMTime.IsZero() {
		return cacheMTime, SyncSourceCacheMTime
	}
	return time.Time{}, ""
}

const syncStaleAfter = time.Minute

// SyncAge is how long ago last was at now; zero when either is unknown or last
// is in the future.
func SyncAge(last, now time.Time) time.Duration {
	if last.IsZero() || now.IsZero() {
		return 0
	}
	if last.After(now) {
		return 0
	}
	return now.Sub(last)
}

// SyncStale reports whether the usage popup dims the sync time as old.
func SyncStale(last, now time.Time) bool {
	return SyncAge(last, now) > syncStaleAfter
}

// UnsupportedLabel is the name shown for an enabled provider without usage
// support: its label, else its model.
func UnsupportedLabel(provider UnsupportedProvider) string {
	label := strings.TrimSpace(provider.Label)
	if label == "" {
		return provider.Model
	}
	return label
}
